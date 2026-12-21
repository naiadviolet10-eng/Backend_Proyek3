package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Aktivitas struct {
	Ikon       string
	Judul      string
	Keterangan string
	Waktu      string
}

type Ringkasan struct {
	TotalBahan        int
	TotalResep        int
	TotalMenu         int
	TotalPengguna     int
	MenuTanpaGizi     int // menu yang kandungan gizinya belum diisi admin
	MenuTanpaGambar   int // menu yang belum memiliki foto
	BahanTanpaGizi    int // bahan pangan yang kandungan gizinya belum diisi
	BahanTanpaGambar  int // bahan pangan yang belum memiliki foto
	BahanTanpaHarga   int // bahan pangan yang harga rata-rata per kg belum diisi
	MenuUmum          int
	MenuIbuHamil      int
	MenuIbuMenyusui   int
	MenuBalita        int
	BahanDigunakan    string
	BahanTerbuang     string
	EfisiensiBahan    string
	EfisiensiBar      string
	TotalPenghematan  string
	BahanDimanfaatkan string
	Aktivitas         []Aktivitas
}

// Dipanggil langsung dari template: {{.PerluPerhatian}}
func (r Ringkasan) PerluPerhatian() int {
	return r.MenuTanpaGizi + r.MenuTanpaGambar + r.BahanTanpaGizi + r.BahanTanpaGambar + r.BahanTanpaHarga
}

// HELPER

// Mencatat aktivitas admin beserta username pelakunya. Kegagalan hanya dicatat
// di log, supaya proses utama (simpan/hapus data) tidak ikut gagal.
func catatAktivitasPelaku(ctx context.Context, admin, jenis, aksi, nama string) {
	if nama == "" {
		nama = "(tanpa nama)"
	}
	admin = strings.TrimSpace(admin)
	_, err := db.Exec(ctx,
		`INSERT INTO aktivitas (jenis, aksi, nama, admin_username) VALUES ($1,$2,$3,$4)`,
		jenis, aksi, nama, admin)
	if err != nil {
		log.Println("Gagal mencatat aktivitas:", err)
	}
}

// catatAktivitas mempertahankan kompatibilitas pemanggil lama tanpa http.Request.
func catatAktivitas(ctx context.Context, jenis, aksi, nama string) {
	catatAktivitasPelaku(ctx, "", jenis, aksi, nama)
}

// catatAktivitasAdmin mencatat aksi admin beserta identitas login pada request.
func catatAktivitasAdmin(r *http.Request, jenis, aksi, nama string) {
	catatAktivitasPelaku(r.Context(), adminDariRequest(r), jenis, aksi, nama)
}

func hitung(ctx context.Context, query string) int {
	var n int
	if err := db.QueryRow(ctx, query).Scan(&n); err != nil {
		log.Println("Gagal menghitung ringkasan dashboard:", err)
		return 0
	}
	return n
}

func waktuLalu(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "Baru saja"
	case d < time.Hour:
		return fmt.Sprintf("%d menit lalu", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d jam lalu", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d hari lalu", int(d.Hours()/24))
	default:
		return t.Format("02-01-2006")
	}
}

// Ikon dan teks untuk tiap jenis aktivitas beserta identitas pelaku
func tampilanAktivitas(jenis, aksi, nama, admin string) (ikon, judul, ket string) {
	objek := map[string]string{
		"bahan":  "Bahan pangan",
		"menu":   "Menu",
		"resep":  "Resep",
		"profil": "Profil admin",
	}[jenis]
	ikon = map[string]string{
		"bahan":  "🌿",
		"menu":   "🍽️",
		"resep":  "🍲",
		"profil": "👤",
	}[jenis]
	if objek == "" {
		objek, ikon = jenis, "📌"
	}

	pelaku := "Admin"
	if strings.TrimSpace(admin) != "" {
		pelaku = "@" + strings.TrimSpace(admin)
	}

	switch aksi {
	case "tambah":
		return ikon, objek + " ditambahkan", fmt.Sprintf("%s menambahkan \"%s\"", pelaku, nama)
	case "ubah":
		return ikon, objek + " diperbarui", fmt.Sprintf("%s memperbarui \"%s\"", pelaku, nama)
	case "hapus":
		return "🗑️", objek + " dihapus", fmt.Sprintf("%s menghapus \"%s\"", pelaku, nama)
	case "password":
		return "🔐", "Password akun diperbarui", fmt.Sprintf("%s mengubah password akun", pelaku)
	}
	return ikon, objek, fmt.Sprintf("%s: %s", pelaku, nama)
}

// RINGKASAN DASHBOARD

func dbRingkasan(ctx context.Context) Ringkasan {
	var r Ringkasan

	r.TotalBahan = hitung(ctx, `SELECT count(*) FROM ingredients_master`)
	r.TotalResep = hitung(ctx, `SELECT count(*) FROM resep`) + hitung(ctx, `SELECT count(*) FROM public.resep_tersimpan`)
	r.TotalMenu = hitung(ctx, `SELECT count(*) FROM menu`)
	r.TotalPengguna = hitung(ctx, `SELECT count(*) FROM public.users`)

	r.MenuTanpaGizi = hitung(ctx, `
		SELECT count(*) FROM menu
		WHERE COALESCE(kalori, 0) <= 0`)

	r.MenuTanpaGambar = hitung(ctx, `
		SELECT count(*) FROM menu
		WHERE COALESCE(gambar_url, '') = ''
		  AND (gambar IS NULL OR COALESCE(gambar_content_type, '') = '')`)

	r.BahanTanpaGizi = hitung(ctx, `
		SELECT count(*) FROM ingredients_master
		WHERE COALESCE(calories_per_100g, 0) <= 0
		  AND COALESCE(protein_g, 0) <= 0
		  AND COALESCE(fat_g, 0) <= 0
		  AND COALESCE(carbs_g, 0) <= 0`)

	r.BahanTanpaGambar = hitung(ctx, `
		SELECT count(*) FROM ingredients_master
		WHERE COALESCE(BTRIM(image_path), '') = ''`)

	r.BahanTanpaHarga = hitung(ctx, `
		SELECT count(*) FROM ingredients_master
		WHERE COALESCE(harga_per_kg, 0) <= 0`)

	if perKelompok, err := dbHitungMenu(ctx); err == nil {
		r.MenuUmum = perKelompok["Umum"]
		r.MenuIbuHamil = perKelompok["Ibu Hamil"]
		r.MenuIbuMenyusui = perKelompok["Ibu Menyusui"]
		r.MenuBalita = perKelompok["Balita"]
	}

	digunakanKg, terbuangKg, penghematanRp := hitungFoodWasteDanPenghematan(ctx)
	_, efisiensi, barWidth := hitungMetrikWaste(digunakanKg, terbuangKg)
	r.BahanDigunakan = formatAngkaRapi(digunakanKg, 2)
	r.BahanTerbuang = formatAngkaRapi(terbuangKg, 2)
	r.EfisiensiBahan = formatAngkaRapi(efisiensi, 1)
	r.EfisiensiBar = formatAngkaRapi(barWidth, 1)
	r.TotalPenghematan = formatRupiah(penghematanRp)
	r.BahanDimanfaatkan = r.BahanDigunakan

	r.Aktivitas = dbAktivitas(ctx)
	return r
}

type barisAktivitas struct {
	a Aktivitas
	t time.Time
}

func dbAktivitas(ctx context.Context) []Aktivitas {
	var semua []barisAktivitas

	// 1) Catatan aktivitas admin (tambah, ubah, hapus)
	rows, err := db.Query(ctx, `
		SELECT jenis, aksi, nama, COALESCE(admin_username,''), created_at
		FROM aktivitas ORDER BY created_at DESC LIMIT 8`)
	if err != nil {
		log.Println("Gagal membaca aktivitas:", err)
	} else {
		for rows.Next() {
			var jenis, aksi, nama, adminUser string
			var t time.Time
			if err := rows.Scan(&jenis, &aksi, &nama, &adminUser, &t); err != nil {
				break
			}
			ikon, judul, ket := tampilanAktivitas(jenis, aksi, nama, adminUser)
			semua = append(semua, barisAktivitas{
				a: Aktivitas{Ikon: ikon, Judul: judul, Keterangan: ket, Waktu: waktuLalu(t)},
				t: t,
			})
		}
		rows.Close()
	}

	// 2) Resep dari tabel resep (tambah manual)
	rr, err := db.Query(ctx, `SELECT nama, created_at FROM resep ORDER BY created_at DESC LIMIT 8`)
	if err != nil {
		log.Println("Gagal membaca resep terbaru:", err)
	} else {
		for rr.Next() {
			var nama string
			var t time.Time
			if err := rr.Scan(&nama, &t); err != nil {
				break
			}
			semua = append(semua, barisAktivitas{
				a: Aktivitas{
					Ikon:       "🍲",
					Judul:      "Resep baru ditambahkan",
					Keterangan: fmt.Sprintf("Resep \"%s\" ditambahkan", nama),
					Waktu:      waktuLalu(t),
				},
				t: t,
			})
		}
		rr.Close()
	}

	// 3) Resep yang disimpan dari hasil AI Racik (tabel resep_tersimpan)
	rAI, errAI := db.Query(ctx, `SELECT nama_resep, created_at FROM public.resep_tersimpan ORDER BY created_at DESC LIMIT 8`)
	if errAI != nil {
		log.Println("Gagal membaca resep tersimpan AI:", errAI)
	} else {
		for rAI.Next() {
			var nama string
			var t time.Time
			if err := rAI.Scan(&nama, &t); err != nil {
				break
			}
			semua = append(semua, barisAktivitas{
				a: Aktivitas{
					Ikon:       "🤖",
					Judul:      "Resep AI disimpan",
					Keterangan: fmt.Sprintf("Resep \"%s\" disimpan dari Racik AI", nama),
					Waktu:      waktuLalu(t),
				},
				t: t,
			})
		}
		rAI.Close()
	}

	// Gabung dan urutkan dari yang terbaru, ambil 6
	sort.Slice(semua, func(i, j int) bool { return semua[i].t.After(semua[j].t) })
	if len(semua) > 6 {
		semua = semua[:6]
	}

	hasil := make([]Aktivitas, 0, len(semua))
	for _, b := range semua {
		hasil = append(hasil, b.a)
	}
	return hasil
}

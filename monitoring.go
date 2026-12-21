package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// =====================================================================
// MODEL DATA MONITORING
// =====================================================================

type UserMonitoringRow struct {
	ID          string
	Initial     string
	Nama        string
	Email       string
	UsiaLabel   string
	Kalori      string
	Protein     string
	Karbohidrat string
	Lemak       string
	StatusGizi  string
	StatusClass string
	Kesimpulan  string
	Rekomendasi string
}

type DataMonitoring struct {
	AdminNama         string
	AdminInisial      string
	AdminAdaFoto      bool
	AdminFotoVer      int64
	TotalPengguna     int
	TotalResep        int
	TotalBahan        int
	TotalMenu         int
	Users             []UserMonitoringRow
	BahanDigunakan    string
	BahanTerbuang     string
	PersentaseWaste   string
	EfisiensiBahan    string
	EfisiensiBar      string
	TotalPenghematan  string
	BahanDimanfaatkan string
	Periode           string
}

type infoHargaBahan struct {
	Kategori   string
	HargaPerKg float64
}

type rincianMasakJSON struct {
	Deducted []itemRincianMasak `json:"deducted"`
	Removed  []itemRincianMasak `json:"removed"`
}

type itemRincianMasak struct {
	Ingredient string  `json:"ingredient"`
	Used       float64 `json:"used"`
	Unit       string  `json:"unit"`
}

type ringkasanMakanUser struct {
	HariLog int
	Kalori  float64
	Protein float64
	Karbo   float64
	Lemak   float64
}

type ringkasanAnakUser struct {
	Nama         string
	Gender       string
	TanggalLahir string
	AdaUkur      bool
	BeratKg      float64
	TinggiCm     float64
	LingkarKplCm float64
	TanggalUkur  string
}

type ringkasanHamilUser struct {
	HPHT   string
	Status string
}

// =====================================================================
// HELPER HARGA, KONVERSI, & FORMAT
// =====================================================================

// hargaKategoriDefault mengembalikan estimasi harga rata-rata per kg (Rupiah)
// berdasarkan nama kategori bila admin belum mengisi harga_per_kg pada bahan.
func hargaKategoriDefault(kategori string) float64 {
	k := strings.ToLower(strings.TrimSpace(kategori))
	switch {
	case strings.Contains(k, "hewani") || strings.Contains(k, "daging") || strings.Contains(k, "ayam") || strings.Contains(k, "unggas"):
		return 60000
	case strings.Contains(k, "ikan") || strings.Contains(k, "seafood") || strings.Contains(k, "laut"):
		return 50000
	case strings.Contains(k, "bumbu") || strings.Contains(k, "rempah"):
		return 35000
	case strings.Contains(k, "telur") || strings.Contains(k, "susu") || strings.Contains(k, "dairy"):
		return 30000
	case strings.Contains(k, "minyak") || strings.Contains(k, "lemak"):
		return 25000
	case strings.Contains(k, "nabati") || strings.Contains(k, "kacang") || strings.Contains(k, "buah"):
		return 20000
	case strings.Contains(k, "sayur") || strings.Contains(k, "karbo") || strings.Contains(k, "pokok") || strings.Contains(k, "beras") || strings.Contains(k, "umbi"):
		return 15000
	default:
		return 20000
	}
}

// hargaBahanPerKg memakai harga_per_kg spesifik bahan bila > 0,
// dan fallback ke rata-rata kategori bila belum diisi admin.
func hargaBahanPerKg(info infoHargaBahan) float64 {
	if info.HargaPerKg > 0 {
		return info.HargaPerKg
	}
	return hargaKategoriDefault(info.Kategori)
}

// hitungMetrikWaste menghitung persentase food waste, efisiensi bahan (%),
// serta nilai clamp 0..100 untuk progress bar CSS.
func hitungMetrikWaste(digunakanKg, terbuangKg float64) (persenWaste, efisiensi, barWidth float64) {
	total := digunakanKg + terbuangKg
	if total <= 0 {
		return 0, 0, 0
	}
	persenWaste = math.Round((terbuangKg/total)*1000) / 10
	efisiensi = math.Round((digunakanKg/total)*1000) / 10
	barWidth = math.Max(0, math.Min(100, efisiensi))
	return persenWaste, efisiensi, barWidth
}

func formatAngkaRapi(v float64, desimal int) string {
	faktor := math.Pow(10, float64(desimal))
	bulat := math.Round(v*faktor) / faktor
	if bulat == math.Trunc(bulat) {
		return strconv.FormatInt(int64(bulat), 10)
	}
	s := strconv.FormatFloat(bulat, 'f', desimal, 64)
	s = strings.TrimRight(s, "0")
	return strings.TrimRight(s, ".")
}

func formatRupiah(nilai float64) string {
	n := int64(math.Round(math.Max(0, nilai)))
	if n == 0 {
		return "0"
	}
	s := strconv.FormatInt(n, 10)
	var bagian []string
	for len(s) > 3 {
		bagian = append([]string{s[len(s)-3:]}, bagian...)
		s = s[:len(s)-3]
	}
	bagian = append([]string{s}, bagian...)
	return strings.Join(bagian, ".")
}

func inisialNama(nama string) string {
	nama = strings.TrimSpace(nama)
	if nama == "" {
		return "U"
	}
	r := []rune(nama)
	return strings.ToUpper(string(r[0]))
}

// =====================================================================
// QUERY & AGREGASI MONITORING
// =====================================================================

func muatPetaHargaBahan(ctx context.Context) map[string]infoHargaBahan {
	peta := make(map[string]infoHargaBahan)
	rows, err := db.Query(ctx, `
		SELECT LOWER(BTRIM(m.name)), COALESCE(c.name, ''), COALESCE(m.harga_per_kg, 0)::float8
		FROM ingredients_master m
		LEFT JOIN ingredient_categories c ON c.id = m.category_id`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca peta harga bahan:", err)
		return peta
	}
	defer rows.Close()

	for rows.Next() {
		var nama, kat string
		var harga float64
		if err := rows.Scan(&nama, &kat, &harga); err != nil {
			continue
		}
		peta[nama] = infoHargaBahan{Kategori: kat, HargaPerKg: harga}
	}
	return peta
}

func hitungFoodWasteDanPenghematan(ctx context.Context) (digunakanKg, terbuangKg, penghematanRp float64) {
	petaHarga := muatPetaHargaBahan(ctx)

	// 1. Bahan digunakan & penghematan dari cooking_logs (30 hari terakhir)
	rowsMasak, err := db.Query(ctx, `
		SELECT rincian::text
		FROM cooking_logs
		WHERE cooked_at >= now() - interval '30 days'`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca cooking_logs:", err)
	} else {
		defer rowsMasak.Close()
		for rowsMasak.Next() {
			var raw string
			if err := rowsMasak.Scan(&raw); err != nil {
				continue
			}
			var r rincianMasakJSON
			if err := json.Unmarshal([]byte(raw), &r); err != nil {
				continue
			}
			semuaItem := append(r.Deducted, r.Removed...)
			for _, it := range semuaItem {
				if it.Used <= 0 {
					continue
				}
				kg := keKgEstimasi(it.Used, it.Unit)
				if kg <= 0 {
					continue
				}
				digunakanKg += kg
				info := petaHarga[strings.ToLower(strings.TrimSpace(it.Ingredient))]
				penghematanRp += kg * hargaBahanPerKg(info)
			}
		}
	}

	// 2. Bahan terbuang dari waste_log (30 hari terakhir)
	rowsWaste, err := db.Query(ctx, `
		SELECT COALESCE(jumlah, 0)::float8, COALESCE(satuan, '')
		FROM waste_log
		WHERE dihapus_pada >= now() - interval '30 days'`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca waste_log:", err)
	} else {
		defer rowsWaste.Close()
		for rowsWaste.Next() {
			var jumlah float64
			var satuan string
			if err := rowsWaste.Scan(&jumlah, &satuan); err != nil {
				continue
			}
			terbuangKg += keKgEstimasi(jumlah, satuan)
		}
	}

	// 3. Ditambah stok yang saat ini sudah kedaluwarsa di kulkas user
	rowsExp, err := db.Query(ctx, `
		SELECT COALESCE(jumlah::float8, 0), COALESCE(satuan, '')
		FROM stok
		WHERE tanggal_kadaluarsa IS NOT NULL
		  AND tanggal_kadaluarsa < CURRENT_DATE`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca stok expired:", err)
	} else {
		defer rowsExp.Close()
		for rowsExp.Next() {
			var jumlah float64
			var satuan string
			if err := rowsExp.Scan(&jumlah, &satuan); err != nil {
				continue
			}
			terbuangKg += keKgEstimasi(jumlah, satuan)
		}
	}

	return digunakanKg, terbuangKg, penghematanRp
}

func muatRingkasanMakanUser(ctx context.Context) map[string]ringkasanMakanUser {
	hasil := make(map[string]ringkasanMakanUser)
	rows, err := db.Query(ctx, `
		WITH gabungan AS (
			SELECT c.user_id, fl.tanggal_konsumsi,
			       COALESCE(fl.kalori_kcal, 0)::float8 AS kal,
			       COALESCE(fl.protein_g, 0)::float8 AS pro,
			       COALESCE(fl.karbohidrat_g, 0)::float8 AS karbo,
			       COALESCE(fl.lemak_g, 0)::float8 AS lemak
			FROM food_logs fl
			JOIN children_profiles c ON c.id = fl.child_id
			WHERE fl.tanggal_konsumsi >= CURRENT_DATE - INTERVAL '30 days'
			UNION ALL
			SELECT mp.user_id, mfl.tanggal_konsumsi,
			       COALESCE(mfl.kalori_kcal, 0)::float8 AS kal,
			       COALESCE(mfl.protein_g, 0)::float8 AS pro,
			       COALESCE(mfl.karbohidrat_g, 0)::float8 AS karbo,
			       COALESCE(mfl.lemak_g, 0)::float8 AS lemak
			FROM maternal_food_logs mfl
			JOIN pregnancies p ON p.id = mfl.pregnancy_id
			JOIN maternal_profiles mp ON mp.id = p.mother_id
			WHERE mfl.tanggal_konsumsi >= CURRENT_DATE - INTERVAL '30 days'
		),
		harian AS (
			SELECT user_id, tanggal_konsumsi,
			       SUM(kal) AS kal, SUM(pro) AS pro, SUM(karbo) AS karbo, SUM(lemak) AS lemak
			FROM gabungan
			GROUP BY user_id, tanggal_konsumsi
		)
		SELECT user_id::text, COUNT(*)::int,
		       AVG(kal)::float8, AVG(pro)::float8, AVG(karbo)::float8, AVG(lemak)::float8
		FROM harian
		GROUP BY user_id`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca ringkasan makan:", err)
		return hasil
	}
	defer rows.Close()

	for rows.Next() {
		var uid string
		var r ringkasanMakanUser
		if err := rows.Scan(&uid, &r.HariLog, &r.Kalori, &r.Protein, &r.Karbo, &r.Lemak); err != nil {
			continue
		}
		hasil[uid] = r
	}
	return hasil
}

func muatRingkasanAnakUser(ctx context.Context) map[string]ringkasanAnakUser {
	hasil := make(map[string]ringkasanAnakUser)
	rows, err := db.Query(ctx, `
		SELECT DISTINCT ON (c.user_id)
		       c.user_id::text,
		       c.nama,
		       COALESCE(c.jenis_kelamin, 'Laki-laki'),
		       COALESCE(c.tanggal_lahir::text, ''),
		       (gr.id IS NOT NULL),
		       COALESCE(gr.berat_kg::float8, 0),
		       COALESCE(gr.panjang_tinggi_cm::float8, 0),
		       COALESCE(gr.lingkar_kepala_cm::float8, 0),
		       COALESCE(gr.tanggal_pengukuran::text, '')
		FROM children_profiles c
		LEFT JOIN LATERAL (
			SELECT g.id, g.berat_kg, g.panjang_tinggi_cm, g.lingkar_kepala_cm, g.tanggal_pengukuran
			FROM growth_records g
			WHERE g.child_id = c.id
			ORDER BY g.tanggal_pengukuran DESC, g.created_at DESC
			LIMIT 1
		) gr ON TRUE
		ORDER BY c.user_id, (gr.id IS NOT NULL) DESC, c.created_at ASC`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca ringkasan anak:", err)
		return hasil
	}
	defer rows.Close()

	for rows.Next() {
		var uid string
		var a ringkasanAnakUser
		if err := rows.Scan(
			&uid, &a.Nama, &a.Gender, &a.TanggalLahir,
			&a.AdaUkur, &a.BeratKg, &a.TinggiCm, &a.LingkarKplCm, &a.TanggalUkur,
		); err != nil {
			continue
		}
		hasil[uid] = a
	}
	return hasil
}

func muatRingkasanHamilUser(ctx context.Context) map[string]ringkasanHamilUser {
	hasil := make(map[string]ringkasanHamilUser)
	rows, err := db.Query(ctx, `
		SELECT DISTINCT ON (mp.user_id)
		       mp.user_id::text, COALESCE(p.hpht::text, ''), COALESCE(p.status, '')
		FROM pregnancies p
		JOIN maternal_profiles mp ON mp.id = p.mother_id
		ORDER BY mp.user_id, (p.status = 'hamil') DESC, p.created_at DESC`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca ringkasan kehamilan:", err)
		return hasil
	}
	defer rows.Close()

	for rows.Next() {
		var uid string
		var h ringkasanHamilUser
		if err := rows.Scan(&uid, &h.HPHT, &h.Status); err != nil {
			continue
		}
		hasil[uid] = h
	}
	return hasil
}

// evaluasiBarisUser menyusun label usia/profil, status gizi, kesimpulan, dan rekomendasi
// berdasarkan gabungan food_logs, maternal_food_logs, children_profiles, growth_records, dan pregnancies.
func evaluasiBarisUser(id, nama, email string, makan ringkasanMakanUser, anak *ringkasanAnakUser, hamil *ringkasanHamilUser) UserMonitoringRow {
	baris := UserMonitoringRow{
		ID:          id,
		Initial:     inisialNama(nama),
		Nama:        nama,
		Email:       email,
		UsiaLabel:   "Umum",
		Kalori:      formatAngkaRapi(makan.Kalori, 0),
		Protein:     formatAngkaRapi(makan.Protein, 1),
		Karbohidrat: formatAngkaRapi(makan.Karbo, 1),
		Lemak:       formatAngkaRapi(makan.Lemak, 1),
		StatusGizi:  "Belum Ada Data",
		StatusClass: "muted",
	}

	// 1. Jika memiliki profil anak & pengukuran pertumbuhan (growth_records)
	if anak != nil {
		usiaBln := 0
		if anak.TanggalLahir != "" {
			if hari, ok := umurHari(anak.TanggalLahir); ok && hari >= 0 {
				usiaBln = hari / 30
				if usiaBln >= 24 {
					baris.UsiaLabel = fmt.Sprintf("Anak · %d thn", usiaBln/12)
				} else {
					baris.UsiaLabel = fmt.Sprintf("Anak · %d bln", usiaBln)
				}
			} else {
				baris.UsiaLabel = "Profil Anak"
			}
		} else {
			baris.UsiaLabel = "Profil Anak"
		}

		if anak.AdaUkur && anak.TanggalLahir != "" {
			tLahir, errL := time.Parse("2006-01-02", anak.TanggalLahir)
			tUkur, errU := time.Parse("2006-01-02", anak.TanggalUkur)
			if errL == nil && errU == nil && !tUkur.Before(tLahir) {
				usiaHari := int(tUkur.Sub(tLahir).Hours() / 24)
				gender := genderDariDB(anak.Gender)
				measure := "berbaring"
				if usiaHari >= 730 {
					measure = "berdiri"
				}
				who := kalkulatorWHOGo(InputPertumbuhan{
					BeratKg:         anak.BeratKg,
					PanjangTinggiCm: anak.TinggiCm,
					LingkarKepalaCm: anak.LingkarKplCm,
				}, usiaHari, gender, measure)

				kesimpulanWHO := buatKesimpulan(who.Zlen, who.Zwfl, who.Zwei)
				adaMasalah := (who.Zlen != nil && *who.Zlen < -2) ||
					(who.Zwfl != nil && *who.Zwfl < -2) ||
					(who.Zwei != nil && *who.Zwei < -2)
				adaRisiko := (who.Zwfl != nil && *who.Zwfl > 2) ||
					(who.Zwei != nil && *who.Zwei > 2)

				switch {
				case adaMasalah:
					baris.StatusGizi = "Perlu Perhatian"
					baris.StatusClass = "danger"
				case adaRisiko:
					baris.StatusGizi = "Risiko Berlebih"
					baris.StatusClass = "warning"
				default:
					baris.StatusGizi = "Normal"
					baris.StatusClass = "normal"
				}

				if makan.HariLog > 0 {
					baris.Kesimpulan = fmt.Sprintf("%s (%s): %s. Rata-rata asupan %s kkal dan %s g protein/hari (%d hari tercatat).",
						anak.Nama, baris.UsiaLabel, kesimpulanWHO, baris.Kalori, baris.Protein, makan.HariLog)
				} else {
					baris.Kesimpulan = fmt.Sprintf("%s (%s): %s. Belum ada catatan makan dalam 30 hari terakhir.",
						anak.Nama, baris.UsiaLabel, kesimpulanWHO)
				}

				if adaMasalah {
					baris.Rekomendasi = "Tingkatkan asupan protein hewani (telur, ikan, ayam), zat besi, dan seng melalui menu kategori Balita serta pantau pengukuran tiap bulan."
				} else if makan.HariLog == 0 {
					baris.Rekomendasi = "Arahkan pengguna untuk rutin mencatat makanan harian di aplikasi agar kecukupan gizi mikro dan makro terpantau."
				} else {
					baris.Rekomendasi = "Pertahankan pola makan gizi seimbang dan lanjutkan pemantauan tinggi serta berat badan anak setiap bulan."
				}
				return baris
			}
		}
	}

	// 2. Jika sedang hamil aktif di tabel pregnancies
	if hamil != nil && hamil.Status == "hamil" {
		minggu := 0
		if tHPHT, err := time.Parse("2006-01-02", hamil.HPHT); err == nil {
			hari := int(time.Since(tHPHT).Hours() / 24)
			if hari > 0 {
				minggu = hari / 7
			}
		}
		if minggu > 0 {
			baris.UsiaLabel = fmt.Sprintf("Ibu Hamil · %d mg", minggu)
		} else {
			baris.UsiaLabel = "Ibu Hamil"
		}

		if makan.HariLog == 0 {
			baris.StatusGizi = "Belum Ada Log"
			baris.StatusClass = "muted"
			baris.Kesimpulan = fmt.Sprintf("Sedang dalam masa kehamilan (%s), namun belum ada catatan makan maternal dalam 30 hari terakhir.", baris.UsiaLabel)
			baris.Rekomendasi = "Sarankan ibu rutin mencatat asupan harian dan memilih menu kategori Ibu Hamil kaya zat besi serta asam folat."
			return baris
		}

		if makan.Kalori < 1500 || makan.Protein < 45 {
			baris.StatusGizi = "Asupan Kurang"
			baris.StatusClass = "warning"
			baris.Kesimpulan = fmt.Sprintf("Asupan rata-rata ibu hamil %s kkal dan %s g protein/hari masih di bawah kebutuhan harian kehamilan.", baris.Kalori, baris.Protein)
			baris.Rekomendasi = "Tambahkan porsi protein hewani, sayuran hijau, dan menu khusus Ibu Hamil untuk mencegah anemia dan mendukung tumbuh kembang janin."
		} else {
			baris.StatusGizi = "Normal"
			baris.StatusClass = "normal"
			baris.Kesimpulan = fmt.Sprintf("Asupan harian kehamilan cukup baik (%s kkal, %s g protein/hari dari %d hari tercatat).", baris.Kalori, baris.Protein, makan.HariLog)
			baris.Rekomendasi = "Pertahankan variasi menu Ibu Hamil dengan cukup cairan, zat besi, dan kalsium."
		}
		return baris
	}

	// 3. Fallback: berdasarkan food_logs bila ada (tanpa data pengukuran growth_records)
	if makan.HariLog > 0 {
		if makan.Kalori < 900 || makan.Protein < 20 {
			baris.StatusGizi = "Perlu Pemantauan"
			baris.StatusClass = "warning"
			baris.Kesimpulan = fmt.Sprintf("Rata-rata asupan tercatat %s kkal dan %s g protein/hari (%d hari). Asupan tergolong rendah.", baris.Kalori, baris.Protein, makan.HariLog)
			baris.Rekomendasi = "Tambahkan variasi protein dan karbohidrat kompleks serta lengkapi data pengukuran pertumbuhan anak di aplikasi."
		} else {
			baris.StatusGizi = "Normal"
			baris.StatusClass = "normal"
			baris.Kesimpulan = fmt.Sprintf("Rata-rata asupan tercatat %s kkal dan %s g protein/hari dalam %d hari terakhir.", baris.Kalori, baris.Protein, makan.HariLog)
			baris.Rekomendasi = "Pertahankan pola makan teratur dan optimalkan pemanfaatan stok kulkas sebelum mendekati tanggal kedaluwarsa."
		}
		return baris
	}

	baris.Kesimpulan = "Pengguna belum memiliki catatan konsumsi makan atau pengukuran pertumbuhan dalam 30 hari terakhir."
	baris.Rekomendasi = "Dorong pengguna melengkapi profil keluarga/anak dan mulai mencatat stok serta log makan harian."
	return baris
}

func bangunDataMonitoring(ctx context.Context, adminUsername string) DataMonitoring {
	info := ambilInfoAdmin(ctx, adminUsername)

	data := DataMonitoring{
		AdminNama:     info.Nama,
		AdminInisial:  info.Inisial,
		AdminAdaFoto:  info.AdaFoto,
		AdminFotoVer:  info.FotoVer,
		TotalPengguna: hitung(ctx, `SELECT count(*) FROM public.users`),
		TotalResep:    hitung(ctx, `SELECT count(*) FROM resep`) + hitung(ctx, `SELECT count(*) FROM resep_tersimpan`),
		TotalBahan:    hitung(ctx, `SELECT count(*) FROM ingredients_master`),
		TotalMenu:     hitung(ctx, `SELECT count(*) FROM menu`),
		Periode:       "30 Hari Terakhir",
	}

	makanPerUser := muatRingkasanMakanUser(ctx)
	anakPerUser := muatRingkasanAnakUser(ctx)
	hamilPerUser := muatRingkasanHamilUser(ctx)

	rows, err := db.Query(ctx, `
		SELECT id::text,
		       COALESCE(NULLIF(BTRIM(nama), ''), NULLIF(SPLIT_PART(email, '@', 1), ''), 'Pengguna'),
		       COALESCE(email, '')
		FROM public.users
		ORDER BY COALESCE(NULLIF(BTRIM(nama), ''), email, id::text) ASC
		LIMIT 100`)
	if err != nil {
		log.Println("[Monitoring] Gagal membaca daftar pengguna:", err)
	} else {
		defer rows.Close()
		for rows.Next() {
			var uid, nama, email string
			if err := rows.Scan(&uid, &nama, &email); err != nil {
				continue
			}
			var anakPtr *ringkasanAnakUser
			if a, ok := anakPerUser[uid]; ok {
				anakPtr = &a
			}
			var hamilPtr *ringkasanHamilUser
			if h, ok := hamilPerUser[uid]; ok {
				hamilPtr = &h
			}
			data.Users = append(data.Users, evaluasiBarisUser(uid, nama, email, makanPerUser[uid], anakPtr, hamilPtr))
		}
	}

	digunakanKg, terbuangKg, penghematanRp := hitungFoodWasteDanPenghematan(ctx)
	persenWaste, efisiensi, barWidth := hitungMetrikWaste(digunakanKg, terbuangKg)

	data.BahanDigunakan = formatAngkaRapi(digunakanKg, 2)
	data.BahanTerbuang = formatAngkaRapi(terbuangKg, 2)
	data.PersentaseWaste = formatAngkaRapi(persenWaste, 1)
	data.EfisiensiBahan = formatAngkaRapi(efisiensi, 1)
	data.EfisiensiBar = formatAngkaRapi(barWidth, 1)
	data.TotalPenghematan = formatRupiah(penghematanRp)
	data.BahanDimanfaatkan = data.BahanDigunakan

	return data
}

// =====================================================================
// HALAMAN MONITORING
// =====================================================================

func monitoringPage(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/monitoring.html")
	if err != nil {
		log.Printf("ERROR template monitoring: %v", err)
		http.Error(w, "Halaman monitoring sedang tidak tersedia", http.StatusInternalServerError)
		return
	}

	sess, _ := store.Get(r, "session")
	adminUser, _ := sess.Values["username"].(string)

	data := bangunDataMonitoring(r.Context(), adminUser)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("ERROR execute monitoring: %v", err)
		http.Error(w, "Gagal menampilkan halaman monitoring", http.StatusInternalServerError)
	}
}

package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"

	"strings"
	"time"
)

// =========================
// KELOMPOK MENU
// =========================

var daftarKelompok = []string{"Umum", "Ibu Hamil", "Ibu Menyusui", "Balita"}

func kelompokValid(k string) bool {
	for _, x := range daftarKelompok {
		if x == k {
			return true
		}
	}
	return false
}

// =========================
// STRUKTUR DATA MENU
// =========================

// Tipe lama dipertahankan agar kode lain yang masih memakai struktur ini
// tetap dapat dikompilasi. Form Menu Sehat Keluarga tidak lagi mengelola bahan.
type BahanMenu struct {
	BahanID int     `json:"bahan_id"`
	Jumlah  float64 `json:"jumlah"`
}

// Menu menyimpan informasi menu dan kandungan gizi per porsi.
type Menu struct {
	ID                int         `json:"id"`
	Nama              string      `json:"nama"`
	Deskripsi         string      `json:"deskripsi"`
	Kelompok          string      `json:"kelompok"`
	SasaranDetail     string      `json:"sasaran_detail"`
	Porsi             int         `json:"porsi"`
	Isi               []BahanMenu `json:"isi,omitempty"` // tidak digunakan oleh CRUD menu baru
	Kalori            float64     `json:"kalori"`
	Protein           float64     `json:"protein"`
	Lemak             float64     `json:"lemak"`
	Karbohidrat       float64     `json:"karbohidrat"`
	ZatBesi           float64     `json:"zat_besi"`
	Seng              float64     `json:"seng"`
	VitaminA          float64     `json:"vitamin_a"`
	VitaminC          float64     `json:"vitamin_c"`
	Gambar            []byte      `json:"-"`
	GambarContentType string      `json:"-"`
	GambarURL         string      `json:"-"`
	ImageURL          *string     `json:"image_url,omitempty"`
}

// PunyaGambar bernilai true bila menu memiliki URL Supabase atau data BYTEA.
func (m Menu) PunyaGambar() bool {
	return strings.TrimSpace(m.GambarURL) != "" || m.GambarContentType != ""
}

// SumberGambarAdmin mengembalikan URL gambar menu untuk template admin panel.
func (m Menu) SumberGambarAdmin() string {
	if u := strings.TrimSpace(m.GambarURL); u != "" {
		return u
	}
	if m.GambarContentType != "" {
		return fmt.Sprintf("/menu/%d/gambar", m.ID)
	}
	return ""
}

// MenuView mempertahankan bentuk data tampilan lama agar template menu
// tetap dapat memakai .Total dan .PerPorsi. Keduanya berisi gizi per porsi.
type MenuView struct {
	Menu
	Bahan    []BarisBahanMenu `json:"bahan"`
	Total    Gizi             `json:"total"`
	PerPorsi Gizi             `json:"per_porsi"`
	Resep    []ResepRingkas   `json:"resep"`
	Sukses   string           `json:"-"`
}

type BarisBahanMenu struct {
	Nama   string  `json:"nama"`
	Jumlah float64 `json:"jumlah"`
	Gizi   Gizi    `json:"gizi"`
}

// Resep AI yang menempel ke sebuah menu (hanya untuk ditampilkan)
type ResepRingkas struct {
	ID   int    `json:"id"`
	Nama string `json:"nama"`
}

// MenuHarianItem adalah satu slot makan dalam menu harian.
type MenuHarianItem struct {
	WaktuMakan string   `json:"waktu_makan"`
	Menu       MenuView `json:"menu"`
}

// MenuHarianResponse adalah response endpoint menu harian.
type MenuHarianResponse struct {
	Tanggal    string           `json:"tanggal"`
	Kategori   string           `json:"kategori"`
	MenuHarian []MenuHarianItem `json:"menu_harian"`
}

type FormMenu struct {
	Judul          string
	Action         string
	Menu           Menu
	DaftarKelompok []string
}

// Mengubah nilai gizi yang tersimpan pada menu menjadi bentuk Gizi
// yang dipakai oleh template dan API.
func giziMenu(m Menu) Gizi {
	return Gizi{
		Kalori: m.Kalori, Protein: m.Protein, Lemak: m.Lemak,
		Karbohidrat: m.Karbohidrat, ZatBesi: m.ZatBesi, Seng: m.Seng,
		VitaminA: m.VitaminA, VitaminC: m.VitaminC,
	}
}

// Kandungan gizi tidak lagi dihitung dari bahan. Nilainya dibaca langsung
// dari tabel menu dan sudah dinyatakan per porsi.
func hitungMenu(m Menu, _ map[int]Bahan, resep []ResepRingkas) MenuView {
	gizi := giziMenu(m)
	return MenuView{
		Menu:     m,
		Bahan:    make([]BarisBahanMenu, 0),
		Total:    gizi,
		PerPorsi: gizi,
		Resep:    resep,
	}
}

// Menyiapkan perhitungan semua resep (resep hanya dibaca)
func muatResepView(r *http.Request) (map[int]ResepView, []Resep, error) {
	ctx := r.Context()
	daftar, err := dbSemuaResep(ctx)
	if err != nil {
		return nil, nil, err
	}
	bahan, err := dbSemuaBahan(ctx)
	if err != nil {
		return nil, nil, err
	}
	peta := petaBahan(bahan)
	hasil := make(map[int]ResepView, len(daftar))
	for _, rs := range daftar {
		hasil[rs.ID] = hitungView(rs, peta)
	}
	return hasil, daftar, nil
}

func bacaFormMenu(r *http.Request) (Menu, string) {
	if err := r.ParseMultipartForm(6 << 20); err != nil {
		if err == http.ErrNotMultipart {
			return Menu{}, "Form harus menggunakan multipart/form-data"
		}
		return Menu{}, "Form tidak valid: " + err.Error()
	}

	nama := strings.TrimSpace(r.FormValue("nama"))
	if nama == "" {
		return Menu{}, "Nama menu wajib diisi"
	}

	kelompok := strings.TrimSpace(r.FormValue("kelompok"))
	if !kelompokValid(kelompok) {
		return Menu{}, "Kelompok menu tidak valid"
	}

	porsi, err := strconv.Atoi(strings.TrimSpace(r.FormValue("porsi")))
	if err != nil || porsi < 1 {
		return Menu{}, "Jumlah porsi minimal 1"
	}

	bacaGizi := func(field string, wajib bool) (float64, string) {
		nilai := strings.TrimSpace(r.FormValue(field))
		if nilai == "" {
			if wajib {
				return 0, "Kandungan " + field + " wajib diisi"
			}
			return 0, ""
		}
		angka, err := strconv.ParseFloat(nilai, 64)
		if err != nil || angka < 0 {
			return 0, "Nilai " + field + " harus berupa angka dan tidak boleh negatif"
		}
		return angka, ""
	}

	kalori, pesan := bacaGizi("kalori", true)
	if pesan != "" {
		return Menu{}, pesan
	}
	protein, pesan := bacaGizi("protein", true)
	if pesan != "" {
		return Menu{}, pesan
	}
	lemak, pesan := bacaGizi("lemak", true)
	if pesan != "" {
		return Menu{}, pesan
	}
	karbohidrat, pesan := bacaGizi("karbohidrat", true)
	if pesan != "" {
		return Menu{}, pesan
	}
	zatBesi, pesan := bacaGizi("zat_besi", false)
	if pesan != "" {
		return Menu{}, pesan
	}
	seng, pesan := bacaGizi("seng", false)
	if pesan != "" {
		return Menu{}, pesan
	}
	vitaminA, pesan := bacaGizi("vitamin_a", false)
	if pesan != "" {
		return Menu{}, pesan
	}
	vitaminC, pesan := bacaGizi("vitamin_c", false)
	if pesan != "" {
		return Menu{}, pesan
	}

	// Gambar opsional, maksimum 5 MB.
	var gambar []byte
	var gambarContentType, gambarURL string
	file, _, err := r.FormFile("gambar")
	if err == nil {
		defer file.Close()
		isi, err := io.ReadAll(io.LimitReader(file, (5<<20)+1))
		if err != nil {
			return Menu{}, "Gagal membaca gambar: " + err.Error()
		}
		if len(isi) > 5<<20 {
			return Menu{}, "Ukuran gambar maksimal 5 MB"
		}
		if len(isi) > 0 {
			gambarContentType = http.DetectContentType(isi)
			switch gambarContentType {
			case "image/jpeg", "image/png", "image/webp", "image/gif":
			default:
				return Menu{}, "Format gambar harus JPG, PNG, WEBP, atau GIF"
			}
			gambar = isi
			if os.Getenv("SUPABASE_URL") != "" && os.Getenv("SUPABASE_SERVICE_KEY") != "" {
				urlPublik, errUp := uploadGambarKeBucket(gambar, gambarContentType, bucketMenuSupabase)
				if errUp != nil {
					log.Printf("[Menu] Upload ke Supabase bucket %q gagal (fallback BYTEA DB): %v", bucketMenuSupabase, errUp)
				} else {
					gambarURL = urlPublik
				}
			}
		}
	} else if err != http.ErrMissingFile {
		return Menu{}, "Gagal menerima gambar: " + err.Error()
	}

	return Menu{
		Nama:              nama,
		Deskripsi:         strings.TrimSpace(r.FormValue("deskripsi")),
		Kelompok:          kelompok,
		SasaranDetail:     strings.TrimSpace(r.FormValue("sasaran_detail")),
		Porsi:             porsi,
		Kalori:            kalori,
		Protein:           protein,
		Lemak:             lemak,
		Karbohidrat:       karbohidrat,
		ZatBesi:           zatBesi,
		Seng:              seng,
		VitaminA:          vitaminA,
		VitaminC:          vitaminC,
		Gambar:            gambar,
		GambarContentType: gambarContentType,
		GambarURL:         gambarURL,
	}, ""
}

func tampilkanFormMenu(w http.ResponseWriter, r *http.Request, data FormMenu) {
	data.DaftarKelompok = daftarKelompok
	renderResep(w, "form_menu.html", data)
}

// pilihMenuHarian memilih tiga menu berbeda untuk satu tanggal.
// Pemilihan bersifat deterministik: kategori + tanggal + daftar ID yang sama
// akan menghasilkan pilihan yang sama meskipun endpoint dipanggil berulang.
// Minimal harus tersedia tiga menu pada kategori tersebut.
func pilihMenuHarian(daftar []Menu, tanggal time.Time) ([]Menu, bool) {
	if len(daftar) < 3 {
		return nil, false
	}

	// Salin slice agar pengurutan tidak mengubah slice milik pemanggil.
	menuTersedia := append([]Menu(nil), daftar...)
	sort.Slice(menuTersedia, func(i, j int) bool {
		return menuTersedia[i].ID < menuTersedia[j].ID
	})

	// Gunakan hari kalender WIB (tanggal sudah dinormalisasi oleh handler).
	tanggalUTC := time.Date(tanggal.Year(), tanggal.Month(), tanggal.Day(), 0, 0, 0, 0, time.UTC)
	hariKe := tanggalUTC.Unix() / 86400
	jumlahMenu := int64(len(menuTersedia))
	offset := int((hariKe%jumlahMenu + jumlahMenu) % jumlahMenu)

	hasil := make([]Menu, 3)
	for i := 0; i < 3; i++ {
		posisi := (offset + i) % len(menuTersedia)
		hasil[i] = menuTersedia[posisi]
	}
	return hasil, true
}

func kirimErrorJSON(w http.ResponseWriter, status int, pesan string) {
	kirimJSON(w, status, map[string]string{"error": pesan})
}

// =========================
// HANDLER
// =========================

// GET /api/menu-harian?kategori=Ibu%20Hamil
// GET /api/menu-harian?kategori=Balita&tanggal=2026-11-26
func menuHarianAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		kirimErrorJSON(w, http.StatusMethodNotAllowed, "Method tidak diizinkan")
		return
	}

	kelompok := strings.TrimSpace(r.URL.Query().Get("kategori"))
	if kelompok == "Bebas" {
		kelompok = "Umum"
	}
	if !kelompokValid(kelompok) || kelompok == "" {
		kirimErrorJSON(w, http.StatusBadRequest, "Kategori wajib diisi: Umum, Ibu Hamil, Ibu Menyusui, atau Balita")
		return
	}

	zonaWIB := time.FixedZone("WIB", 7*60*60)
	tanggal := time.Now().In(zonaWIB)
	if input := strings.TrimSpace(r.URL.Query().Get("tanggal")); input != "" {
		parsed, err := time.ParseInLocation("2006-01-02", input, zonaWIB)
		if err != nil {
			kirimErrorJSON(w, http.StatusBadRequest, "Format tanggal harus YYYY-MM-DD")
			return
		}
		tanggal = parsed
	}

	// Data menu beserta kandungan gizinya dibaca langsung dari tabel menu.
	daftar, err := dbSemuaMenu(r.Context(), kelompok)
	if err != nil {
		kirimErrorJSON(w, http.StatusInternalServerError, "Gagal mengambil data menu")
		return
	}

	terpilih, cukup := pilihMenuHarian(daftar, tanggal)
	if !cukup {
		kirimErrorJSON(w, http.StatusUnprocessableEntity, "Menu kategori ini belum mencukupi. Tambahkan minimal 3 menu.")
		return
	}

	waktuMakan := []string{"Sarapan", "Makan Siang", "Makan Malam"}
	hasil := make([]MenuHarianItem, 0, 3)
	for i, m := range terpilih {
		view := hitungMenu(m, nil, nil)
		view.ImageURL = urlGambarMenu(r, m)
		view.Resep = make([]ResepRingkas, 0)
		hasil = append(hasil, MenuHarianItem{
			WaktuMakan: waktuMakan[i],
			Menu:       view,
		})
	}

	kirimJSON(w, http.StatusOK, MenuHarianResponse{
		Tanggal:    tanggal.Format("2006-01-02"),
		Kategori:   kelompok,
		MenuHarian: hasil,
	})
}

// Halaman gabungan: daftar menu (filter kelompok) + semua resep (hanya dilihat)
// /menu  atau  /menu?kelompok=Ibu%20Hamil
func menuListPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	kelompok := r.URL.Query().Get("kelompok")
	if !kelompokValid(kelompok) {
		kelompok = "" // tampilkan semua
	}

	daftar, err := dbSemuaMenu(ctx, kelompok)
	if err != nil {
		galat(w, "Gagal membaca data menu", err)
		return
	}
	hitung, err := dbHitungMenu(ctx)
	if err != nil {
		galat(w, "Gagal menghitung menu per kelompok", err)
		return
	}
	perResep, perMenu, err := muatTautan(r)
	if err != nil {
		galat(w, "Gagal membaca resep per menu", err)
		return
	}

	menus := make([]MenuView, 0, len(daftar))
	for _, m := range daftar {
		menus = append(menus, hitungMenu(m, nil, perMenu[m.ID]))
	}

	petaResep, daftarResep, err := muatResepView(r)
	if err != nil {
		galat(w, "Gagal membaca data resep", err)
		return
	}
	reseps := make([]ResepView, 0, len(daftarResep))
	for _, rs := range daftarResep {
		rv := petaResep[rs.ID]
		if t, ada := perResep[rs.ID]; ada {
			rv.MenuID = t.MenuID
			rv.MenuNama = t.MenuNama
		}
		reseps = append(reseps, rv)
	}
	reseps = append(reseps, muatSemuaResepAI(ctx)...)

	renderResep(w, "menu.html", struct {
		Kelompok    string
		Hitung      map[string]int
		DaftarMenu  []MenuView
		DaftarResep []ResepView
		Sukses      string
	}{kelompok, hitung, menus, reseps, ambilFlashSukses(w, r)})
}

func tambahMenuPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
		m, pesan := bacaFormMenu(r)
		if pesan != "" {
			http.Error(w, pesan, http.StatusBadRequest)
			return
		}
		if err := dbTambahMenu(r.Context(), m); err != nil {
			hapusFileGambar(m.GambarURL)
			galat(w, "Gagal menyimpan menu", err)
			return
		}
		catatAktivitasAdmin(r, "menu", "tambah", m.Nama)
		setFlashSukses(w, r, pesanKonfirmasiAdmin(r, fmt.Sprintf("Menu \"%s\" berhasil ditambahkan", m.Nama)))
		http.Redirect(w, r, "/menu?kelompok="+m.Kelompok, http.StatusSeeOther)
		return
	}

	// kelompok awal diambil dari ?kelompok= (kartu yang sedang dipilih)
	kelompok := r.URL.Query().Get("kelompok")
	if !kelompokValid(kelompok) {
		kelompok = "Umum"
	}

	tampilkanFormMenu(w, r, FormMenu{
		Judul:  "Tambah Menu",
		Action: "/menu/tambah",
		Menu:   Menu{Kelompok: kelompok, Porsi: 1},
	})
}

// /menu/{id}  /menu/{id}/edit  /menu/{id}/hapus
func aksiMenuPage(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/menu/"), "/")
	bagian := strings.Split(path, "/")

	id, err := strconv.Atoi(bagian[0])
	if err != nil || len(bagian) > 2 {
		http.NotFound(w, r)
		return
	}

	if len(bagian) == 1 {
		detailMenu(w, r, id)
		return
	}

	if len(bagian) == 2 && bagian[1] == "gambar" {
		gambarMenu(w, r, id)
		return
	}

	switch bagian[1] {
	case "edit":
		editMenu(w, r, id)
	case "hapus":
		hapusMenu(w, r, id)
	default:
		http.NotFound(w, r)
	}
}

// GET /menu/{id}/gambar menampilkan gambar dari kolom BYTEA.
func gambarMenu(w http.ResponseWriter, r *http.Request, id int) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method tidak diizinkan", http.StatusMethodNotAllowed)
		return
	}
	gambar, contentType, err := dbMenuGambarByID(r.Context(), id)
	if err != nil {
		if tidakAda(err) {
			http.NotFound(w, r)
			return
		}
		galat(w, "Gagal membaca gambar menu", err)
		return
	}
	if len(gambar) == 0 {
		if m, errMenu := dbMenuByID(r.Context(), id); errMenu == nil && strings.TrimSpace(m.GambarURL) != "" {
			http.Redirect(w, r, m.GambarURL, http.StatusTemporaryRedirect)
			return
		}
		http.NotFound(w, r)
		return
	}
	if contentType == "" {
		contentType = http.DetectContentType(gambar)
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(gambar)
}

func detailMenu(w http.ResponseWriter, r *http.Request, id int) {
	ctx := r.Context()

	m, err := dbMenuByID(ctx, id)
	if err != nil {
		if tidakAda(err) {
			http.NotFound(w, r)
			return
		}
		galat(w, "Gagal membaca menu", err)
		return
	}
	_, perMenu, err := muatTautan(r)
	if err != nil {
		galat(w, "Gagal membaca resep menu", err)
		return
	}

	mv := hitungMenu(m, nil, perMenu[m.ID])
	mv.Sukses = ambilFlashSukses(w, r)
	renderResep(w, "detail_menu.html", mv)
}

func editMenu(w http.ResponseWriter, r *http.Request, id int) {
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
		baru, pesan := bacaFormMenu(r)
		if pesan != "" {
			http.Error(w, pesan, http.StatusBadRequest)
			return
		}
		baru.ID = id
		var lama Menu
		if baru.GambarURL != "" {
			lama, _ = dbMenuByID(r.Context(), id)
		}
		if err := dbUbahMenu(r.Context(), baru); err != nil {
			if baru.GambarURL != "" {
				hapusFileGambar(baru.GambarURL)
			}
			if tidakAda(err) {
				http.NotFound(w, r)
				return
			}
			galat(w, "Gagal menyimpan perubahan menu", err)
			return
		}
		if baru.GambarURL != "" && lama.GambarURL != "" && lama.GambarURL != baru.GambarURL {
			hapusFileGambar(lama.GambarURL)
		}
		catatAktivitasAdmin(r, "menu", "ubah", baru.Nama)
		setFlashSukses(w, r, pesanKonfirmasiAdmin(r, fmt.Sprintf("Perubahan menu \"%s\" berhasil disimpan", baru.Nama)))
		http.Redirect(w, r, "/menu?kelompok="+baru.Kelompok, http.StatusSeeOther)
		return
	}

	m, err := dbMenuByID(r.Context(), id)
	if err != nil {
		if tidakAda(err) {
			http.NotFound(w, r)
			return
		}
		galat(w, "Gagal membaca menu", err)
		return
	}

	tampilkanFormMenu(w, r, FormMenu{
		Judul:  "Edit Menu",
		Action: fmt.Sprintf("/menu/%d/edit", id),
		Menu:   m,
	})
}

func hapusMenu(w http.ResponseWriter, r *http.Request, id int) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/menu", http.StatusSeeOther)
		return
	}
	lama, _ := dbMenuByID(r.Context(), id)
	if err := dbHapusMenu(r.Context(), id); err != nil {
		galat(w, "Gagal menghapus menu", err)
		return
	}
	hapusFileGambar(lama.GambarURL)
	catatAktivitasAdmin(r, "menu", "hapus", lama.Nama)
	setFlashSukses(w, r, pesanKonfirmasiAdmin(r, fmt.Sprintf("Menu \"%s\" berhasil dihapus", lama.Nama)))
	http.Redirect(w, r, "/menu", http.StatusSeeOther)
}

// =========================
// TAUTAN RESEP <-> MENU (hanya baca)
// =========================

// Mengembalikan resep per resep_id (untuk kolom "Untuk Menu")
// dan daftar resep per menu_id (untuk bagian "Resep dari AI").
func muatTautan(r *http.Request) (map[int]ResepTaut, map[int][]ResepRingkas, error) {
	daftar, err := dbResepTaut(r.Context())
	if err != nil {
		return nil, nil, err
	}
	perResep := make(map[int]ResepTaut, len(daftar))
	perMenu := make(map[int][]ResepRingkas)
	for _, t := range daftar {
		perResep[t.ResepID] = t
		perMenu[t.MenuID] = append(perMenu[t.MenuID], ResepRingkas{ID: t.ResepID, Nama: t.Nama})
	}
	return perResep, perMenu, nil
}
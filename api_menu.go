package main

import (
	"net/http"
	"strconv"
	"strings"
)

// =====================================================================
// MODEL JSON API MENU UNTUK FRONTEND
// =====================================================================

type menuGiziJSON struct {
	Kalori      float64 `json:"kalori"`
	Protein     float64 `json:"protein"`
	Lemak       float64 `json:"lemak"`
	Karbohidrat float64 `json:"karbohidrat"`
	ZatBesi     float64 `json:"zat_besi"`
	Seng        float64 `json:"seng"`
	VitaminA    float64 `json:"vitamin_a"`
	VitaminC    float64 `json:"vitamin_c"`
}

type menuBahanJSON struct {
	BahanID   int          `json:"bahan_id"`
	NamaBahan string       `json:"nama_bahan"`
	JumlahG   float64      `json:"jumlah_g"`
	Gizi      menuGiziJSON `json:"gizi"`
}

type menuResepRingkasJSON struct {
	ID   int    `json:"id"`
	Nama string `json:"nama"`
}

type menuJSON struct {
	ID            int                    `json:"id"`
	Nama          string                 `json:"nama"`
	Deskripsi     string                 `json:"deskripsi"`
	Kelompok      string                 `json:"kelompok"`
	SasaranDetail string                 `json:"sasaran_detail"`
	Porsi         int                    `json:"porsi"`
	ImageURL      *string                `json:"image_url"`
	Bahan         []menuBahanJSON        `json:"bahan"`
	GiziTotal     menuGiziJSON           `json:"gizi_total"`
	GiziPerPorsi  menuGiziJSON           `json:"gizi_per_porsi"`
	Resep         []menuResepRingkasJSON `json:"resep"`
}

// urlGambarMenu mengembalikan URL publik gambar menu (prioritas URL Supabase Storage,
// fallback ke endpoint /api/menus/{id}/gambar bila masih tersimpan sebagai BYTEA).
func urlGambarMenu(r *http.Request, m Menu) *string {
	if u := strings.TrimSpace(m.GambarURL); u != "" {
		return &u
	}
	if m.GambarContentType == "" || m.ID <= 0 {
		return nil
	}
	rel := "/api/menus/" + strconv.Itoa(m.ID) + "/gambar"
	if base := dasarURLPublik(r); base != "" {
		u := base + rel
		return &u
	}
	return &rel
}

func konversiGiziMenu(g Gizi) menuGiziJSON {
	return menuGiziJSON{
		Kalori:      g.Kalori,
		Protein:     g.Protein,
		Lemak:       g.Lemak,
		Karbohidrat: g.Karbohidrat,
		ZatBesi:     g.ZatBesi,
		Seng:        g.Seng,
		VitaminA:    g.VitaminA,
		VitaminC:    g.VitaminC,
	}
}

func bangunMenuJSON(r *http.Request, mv MenuView, isi []BahanMenu) menuJSON {
	bahanList := make([]menuBahanJSON, 0, len(mv.Bahan))
	for i, b := range mv.Bahan {
		bahanID := 0
		if i < len(isi) {
			bahanID = isi[i].BahanID
		}
		bahanList = append(bahanList, menuBahanJSON{
			BahanID:   bahanID,
			NamaBahan: b.Nama,
			JumlahG:   b.Jumlah,
			Gizi:      konversiGiziMenu(b.Gizi),
		})
	}

	resepList := make([]menuResepRingkasJSON, 0, len(mv.Resep))
	for _, rs := range mv.Resep {
		resepList = append(resepList, menuResepRingkasJSON{
			ID:   rs.ID,
			Nama: rs.Nama,
		})
	}

	return menuJSON{
		ID:            mv.ID,
		Nama:          mv.Nama,
		Deskripsi:     mv.Deskripsi,
		Kelompok:      mv.Kelompok,
		SasaranDetail: mv.SasaranDetail,
		Porsi:         mv.Porsi,
		ImageURL:      urlGambarMenu(r, mv.Menu),
		Bahan:         bahanList,
		GiziTotal:     konversiGiziMenu(mv.Total),
		GiziPerPorsi:  konversiGiziMenu(mv.PerPorsi),
		Resep:         resepList,
	}
}

// =====================================================================
// HANDLER ENDPOINT MENU
// =====================================================================

// GET /api/menus atau GET /api/menu?kelompok=&q=
// Mengembalikan daftar menu lengkap beserta bahan, perhitungan gizi, dan resep tertaut.
func apiDaftarMenu(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	kelompok := strings.TrimSpace(r.URL.Query().Get("kelompok"))
	if kelompok != "" && !kelompokValid(kelompok) {
		kirimValidasi(w, "Kelompok menu tidak valid", "kelompok", "Pilih Umum, Ibu Hamil, Ibu Menyusui, atau Balita")
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	bahan, err := dbSemuaBahan(ctx)
	if err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca data bahan")
		return
	}
	peta := petaBahan(bahan)

	daftar, err := dbSemuaMenu(ctx, kelompok)
	if err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca data menu")
		return
	}

	_, perMenu, err := muatTautan(r)
	if err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca tautan resep menu")
		return
	}

	hasil := make([]menuJSON, 0, len(daftar))
	for _, m := range daftar {
		if q != "" && !strings.Contains(strings.ToLower(m.Nama), q) &&
			!strings.Contains(strings.ToLower(m.Deskripsi), q) {
			continue
		}
		mv := hitungMenu(m, peta, perMenu[m.ID])
		hasil = append(hasil, bangunMenuJSON(r, mv, m.Isi))
	}

	kirimData(w, hasil)
}

// GET /api/menus/{id} atau GET /api/menu/{id}
// Mengembalikan detail satu menu beserta bahan, gizi per porsi, dan resep tertaut.
func apiDetailMenu(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		kirimPesan(w, http.StatusNotFound, "Menu tidak ditemukan")
		return
	}

	m, err := dbMenuByID(ctx, id)
	if err != nil {
		if tidakAda(err) {
			kirimPesan(w, http.StatusNotFound, "Menu tidak ditemukan")
			return
		}
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca detail menu")
		return
	}

	bahan, err := dbSemuaBahan(ctx)
	if err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca data bahan")
		return
	}

	_, perMenu, err := muatTautan(r)
	if err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca tautan resep menu")
		return
	}

	mv := hitungMenu(m, petaBahan(bahan), perMenu[m.ID])
	kirimData(w, bangunMenuJSON(r, mv, m.Isi))
}

// GET /api/menus/{id}/gambar atau /api/menu/{id}/gambar
// Endpoint publik untuk menampilkan gambar menu ke frontend.
func apiGambarMenu(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	gambarMenu(w, r, id)
}

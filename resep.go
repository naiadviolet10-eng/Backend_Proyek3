package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
)

// =====================================================
// MODEL RESEP DAN GIZI
// =====================================================

type Gizi struct {
	Kalori      float64
	Protein     float64
	Lemak       float64
	Karbohidrat float64
	Serat       float64
	Gula        float64
	Natrium     float64
	Kolesterol  float64
	ZatBesi     float64
	Seng        float64
	VitaminA    float64
	VitaminC    float64
}

type Resep struct {
	ID        int
	Nama      string
	Deskripsi string
	Porsi     int
	Langkah   string
	Bahan     []BahanResep
}

type BahanResep struct {
	BahanID int
	Jumlah  float64
}

type BarisBahan struct {
	Nama   string
	Jumlah float64
	Satuan string
	Gram   float64
}

type ResepView struct {
	Resep
	Baris     []BarisBahan
	Total     Gizi
	PerPorsi  Gizi
	Alergen   []string
	MenuID    int    // 0 jika resep belum menempel ke menu
	MenuNama  string // nama menu tempat resep ini menempel
	DetailURL string
	Tag       string
	ReadOnly  bool
	Sukses    string
}

// Pilihan bahan di dropdown form
type BahanOpsi struct {
	ID    int
	Label string
}

type FormResep struct {
	Judul  string
	Action string
	Resep  Resep
	Opsi   []BahanOpsi
}

// =====================================================
// TEMPLATE
// =====================================================

var funcsResep = template.FuncMap{
	"inc": func(i int) int {
		return i + 1
	},
	"f1": func(n float64) string {
		return strconv.FormatFloat(n, 'f', 1, 64)
	},
	"angka": func(n float64) string {
		return strconv.FormatFloat(n, 'f', -1, 64)
	},
}

func renderResep(w http.ResponseWriter, namaTemplate string, data any) {
	t, err := template.New(namaTemplate).
		Funcs(funcsResep).
		ParseFiles("templates/" + namaTemplate)
	if err != nil {
		galat(w, "Halaman resep sedang tidak tersedia", err)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, namaTemplate, data); err != nil {
		galat(w, "Gagal menampilkan halaman resep", err)
	}
}

// =====================================================
// DATA BAHAN DAN HITUNG GIZI
// =====================================================

func petaBahan(daftar []Bahan) map[int]Bahan {
	hasil := make(map[int]Bahan, len(daftar))
	for _, bahan := range daftar {
		hasil[bahan.ID] = bahan
	}
	return hasil
}

// Jangan mendefinisikan tambahGizi di sini karena fungsi
// dengan nama tersebut sudah ada di menu.go.
func hitungView(r Resep, bahanMap map[int]Bahan) ResepView {
	view := ResepView{
		Resep:     r,
		Baris:     make([]BarisBahan, 0, len(r.Bahan)),
		Alergen:   []string{},
		DetailURL: fmt.Sprintf("/resep/%d", r.ID),
	}

	for _, item := range r.Bahan {
		bahan, ditemukan := bahanMap[item.BahanID]
		if !ditemukan {
			continue
		}

		view.Baris = append(view.Baris, BarisBahan{
			Nama:   bahan.NamaBahan,
			Jumlah: item.Jumlah,
			Satuan: bahan.Satuan,
			Gram:   item.Jumlah,
		})

		// Data gizi bahan saat ini diasumsikan per 100 gram.
		faktor := item.Jumlah / 100.0

		view.Total.Kalori += bahan.Kalori * faktor
		view.Total.Protein += bahan.Protein * faktor
		view.Total.Lemak += bahan.Lemak * faktor
		view.Total.Karbohidrat += bahan.Karbohidrat * faktor
		view.Total.ZatBesi += bahan.ZatBesi * faktor
		view.Total.Seng += bahan.Seng * faktor
		view.Total.VitaminA += bahan.VitaminA * faktor
		view.Total.VitaminC += bahan.VitaminC * faktor
	}

	porsi := r.Porsi
	if porsi < 1 {
		porsi = 1
	}

	view.PerPorsi = Gizi{
		Kalori:      view.Total.Kalori / float64(porsi),
		Protein:     view.Total.Protein / float64(porsi),
		Lemak:       view.Total.Lemak / float64(porsi),
		Karbohidrat: view.Total.Karbohidrat / float64(porsi),
		Serat:       view.Total.Serat / float64(porsi),
		Gula:        view.Total.Gula / float64(porsi),
		Natrium:     view.Total.Natrium / float64(porsi),
		Kolesterol:  view.Total.Kolesterol / float64(porsi),
		ZatBesi:     view.Total.ZatBesi / float64(porsi),
		Seng:        view.Total.Seng / float64(porsi),
		VitaminA:    view.Total.VitaminA / float64(porsi),
		VitaminC:    view.Total.VitaminC / float64(porsi),
	}

	return view
}

// uraiResepAIView membentuk ResepView dari satu baris tabel resep_tersimpan
// beserta fallback ke JSON data_resep untuk baris lama.
func uraiResepAIView(id int64, nama, deskripsi string, porsi int, bahanRaw, langkahRaw, nutrisiRaw, dataResepRaw string) ResepView {
	var dr map[string]any
	_ = json.Unmarshal([]byte(dataResepRaw), &dr)

	if strings.TrimSpace(nama) == "" && dr != nil {
		nama = teksNilai(dr["nama_resep"])
	}
	if strings.TrimSpace(nama) == "" {
		nama = "Resep AI"
	}
	if strings.TrimSpace(deskripsi) == "" && dr != nil {
		deskripsi = teksNilai(dr["deskripsi"])
	}
	if porsi < 1 && dr != nil {
		porsi = int(angka(dr["porsi"]))
	}
	if porsi < 1 {
		porsi = 1
	}

	bahanList := uraiBahan(bahanRaw)
	if len(bahanList) == 0 && dr != nil {
		bahanList = uraiBahanDariAny(dr["bahan"])
	}
	baris := make([]BarisBahan, 0, len(bahanList))
	for _, b := range bahanList {
		baris = append(baris, BarisBahan{
			Nama:   b.IngredientName,
			Jumlah: b.Quantity,
			Satuan: b.Unit,
			Gram:   keKgEstimasi(b.Quantity, b.Unit) * 1000,
		})
	}

	langkahList := uraiLangkah(langkahRaw)
	if len(langkahList) == 0 && dr != nil {
		langkahList = uraiLangkahDariAny(dr["langkah"])
	}

	var nutMap map[string]any
	_ = json.Unmarshal([]byte(nutrisiRaw), &nutMap)
	if len(nutMap) == 0 && dr != nil {
		if nm, ok := dr["nutrisi"].(map[string]any); ok {
			nutMap = nm
		}
	}

	perPorsi := Gizi{}
	if nutMap != nil {
		perPorsi = Gizi{
			Kalori:      angka(nutMap["kalori"]),
			Protein:     angka(nutMap["protein"]),
			Lemak:       angka(nutMap["lemak"]),
			Karbohidrat: angka(nutMap["karbohidrat"]),
			Serat:       angka(nutMap["serat"]),
		}
	}
	total := Gizi{
		Kalori:      perPorsi.Kalori * float64(porsi),
		Protein:     perPorsi.Protein * float64(porsi),
		Lemak:       perPorsi.Lemak * float64(porsi),
		Karbohidrat: perPorsi.Karbohidrat * float64(porsi),
		Serat:       perPorsi.Serat * float64(porsi),
	}

	tag := "Racik AI"
	if dr != nil {
		if t := strings.TrimSpace(teksNilai(dr["tag"])); t != "" {
			tag = "Racik AI · " + t
		}
	}

	return ResepView{
		Resep: Resep{
			ID:        int(id),
			Nama:      nama,
			Deskripsi: deskripsi,
			Porsi:     porsi,
			Langkah:   strings.Join(langkahList, "\n"),
		},
		Baris:     baris,
		Total:     total,
		PerPorsi:  perPorsi,
		Alergen:   []string{},
		DetailURL: fmt.Sprintf("/resep/ai-%d", id),
		Tag:       tag,
		ReadOnly:  true,
	}
}

func muatSemuaResepAI(ctx context.Context) []ResepView {
	rows, err := db.Query(ctx, `
		SELECT id, COALESCE(nama_resep,''), COALESCE(deskripsi,''), COALESCE(porsi, 0),
		       COALESCE(bahan::text,'[]'), COALESCE(langkah::text,'[]'),
		       COALESCE(nutrisi::text,'{}'), COALESCE(data_resep::text,'{}')
		FROM public.resep_tersimpan
		ORDER BY created_at DESC
		LIMIT 100`)
	if err != nil {
		log.Println("Gagal membaca resep_tersimpan AI:", err)
		return nil
	}
	defer rows.Close()

	var hasil []ResepView
	for rows.Next() {
		var id int64
		var porsi int
		var nama, desk, bahanRaw, langkahRaw, nutrisiRaw, dataRaw string
		if err := rows.Scan(&id, &nama, &desk, &porsi, &bahanRaw, &langkahRaw, &nutrisiRaw, &dataRaw); err != nil {
			continue
		}
		hasil = append(hasil, uraiResepAIView(id, nama, desk, porsi, bahanRaw, langkahRaw, nutrisiRaw, dataRaw))
	}
	return hasil
}

// =====================================================
// FORM RESEP
// =====================================================

func bacaFormResep(r *http.Request) (Resep, string) {
	if err := r.ParseForm(); err != nil {
		return Resep{}, "Data formulir tidak dapat dibaca."
	}

	nama := strings.TrimSpace(r.FormValue("nama"))
	deskripsi := strings.TrimSpace(r.FormValue("deskripsi"))
	langkah := strings.TrimSpace(r.FormValue("langkah"))

	if nama == "" {
		return Resep{}, "Nama resep wajib diisi."
	}

	porsi, err := strconv.Atoi(r.FormValue("porsi"))
	if err != nil || porsi < 1 {
		return Resep{}, "Jumlah porsi harus berupa angka minimal 1."
	}

	ids := r.Form["bahan_id"]
	jumlahs := r.Form["jumlah"]

	if len(ids) != len(jumlahs) {
		return Resep{}, "Data bahan dan jumlah tidak sesuai."
	}

	resep := Resep{
		Nama:      nama,
		Deskripsi: deskripsi,
		Porsi:     porsi,
		Langkah:   langkah,
		Bahan:     []BahanResep{},
	}

	for i := range ids {
		idText := strings.TrimSpace(ids[i])
		jumlahText := strings.TrimSpace(jumlahs[i])

		if idText == "" && jumlahText == "" {
			continue
		}

		id, errID := strconv.Atoi(idText)
		jumlah, errJumlah := strconv.ParseFloat(jumlahText, 64)

		if errID != nil || id < 1 {
			return Resep{}, fmt.Sprintf("Bahan pada baris %d tidak valid.", i+1)
		}
		if errJumlah != nil || jumlah <= 0 {
			return Resep{}, fmt.Sprintf("Jumlah bahan pada baris %d harus lebih dari 0.", i+1)
		}

		resep.Bahan = append(resep.Bahan, BahanResep{
			BahanID: id,
			Jumlah:  jumlah,
		})
	}

	if len(resep.Bahan) == 0 {
		return Resep{}, "Tambahkan minimal satu bahan ke resep."
	}

	return resep, ""
}

func tampilkanFormResep(
	w http.ResponseWriter,
	judul string,
	action string,
	resep Resep,
) {
	daftarBahan, err := dbSemuaBahan(context.Background())
	if err != nil {
		galat(w, "Gagal mengambil data bahan", err)
		return
	}

	opsi := make([]BahanOpsi, 0, len(daftarBahan))
	for _, bahan := range daftarBahan {
		opsi = append(opsi, BahanOpsi{
			ID:    bahan.ID,
			Label: fmt.Sprintf("%s (%s)", bahan.NamaBahan, bahan.Satuan),
		})
	}

	renderResep(w, "form_resep.html", FormResep{
		Judul:  judul,
		Action: action,
		Resep:  resep,
		Opsi:   opsi,
	})
}

// =====================================================
// DAFTAR RESEP
// =====================================================

func resepListPage(w http.ResponseWriter, r *http.Request) {
	daftar, err := dbSemuaResep(context.Background())
	if err != nil {
		galat(w, "Gagal mengambil data resep", err)
		return
	}
	perResep, _, err := muatTautan(r)
	if err != nil {
		galat(w, "Gagal membaca menu resep", err)
		return
	}

	daftarBahan, err := dbSemuaBahan(context.Background())
	if err != nil {
		galat(w, "Gagal mengambil data bahan", err)
		return
	}

	bahanMap := petaBahan(daftarBahan)
	views := make([]ResepView, 0, len(daftar))

	for _, rs := range daftar {
		v := hitungView(rs, bahanMap)
		if t, ada := perResep[rs.ID]; ada {
			v.MenuID = t.MenuID
			v.MenuNama = t.MenuNama
		}
		views = append(views, v)
	}

	renderResep(w, "resep.html", views)
}

// =====================================================
// TAMBAH RESEP
// =====================================================

func tambahResepPage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		resep, pesan := bacaFormResep(r)
		if pesan != "" {
			http.Error(w, pesan, http.StatusBadRequest)
			return
		}

		if err := dbTambahResep(context.Background(), resep); err != nil {
			galat(w, "Gagal menyimpan resep", err)
			return
		}

		catatAktivitasAdmin(r, "resep", "tambah", resep.Nama)
		setFlashSukses(w, r, pesanKonfirmasiAdmin(r, fmt.Sprintf("Resep \"%s\" berhasil ditambahkan", resep.Nama)))
		http.Redirect(w, r, "/resep", http.StatusSeeOther)
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "Metode tidak diizinkan.", http.StatusMethodNotAllowed)
		return
	}

	tampilkanFormResep(w, "Tambah Resep", "/resep/tambah", Resep{Porsi: 1})
}

// =====================================================
// DETAIL, EDIT, HAPUS
// =====================================================

func aksiResepPage(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/resep/"), "/")
	bagian := strings.Split(path, "/")

	if len(bagian) == 0 || bagian[0] == "" {
		http.NotFound(w, r)
		return
	}

	if len(bagian) == 1 && strings.HasPrefix(bagian[0], "ai-") {
		aiID, err := strconv.ParseInt(strings.TrimPrefix(bagian[0], "ai-"), 10, 64)
		if err != nil || aiID < 1 {
			http.NotFound(w, r)
			return
		}
		detailResepAI(w, r, aiID)
		return
	}

	id, err := strconv.Atoi(bagian[0])
	if err != nil || id < 1 || len(bagian) > 2 {
		http.NotFound(w, r)
		return
	}

	if len(bagian) == 1 {
		detailResep(w, r, id)
		return
	}

	switch bagian[1] {
	case "edit":
		editResep(w, r, id)
	case "hapus":
		hapusResep(w, r, id)
	default:
		http.NotFound(w, r)
	}
}

func detailResep(w http.ResponseWriter, r *http.Request, id int) {
	resep, err := dbResepByID(context.Background(), id)
	if err != nil {
		http.Error(w, "Resep tidak ditemukan atau gagal dibaca.", http.StatusNotFound)
		return
	}

	daftarBahan, err := dbSemuaBahan(context.Background())
	if err != nil {
		galat(w, "Gagal mengambil data bahan", err)
		return
	}
	perResep, _, err := muatTautan(r)
	if err != nil {
		galat(w, "Gagal membaca menu resep", err)
		return
	}

	v := hitungView(resep, petaBahan(daftarBahan))
	if t, ada := perResep[id]; ada {
		v.MenuID = t.MenuID
		v.MenuNama = t.MenuNama
	}
	v.Sukses = ambilFlashSukses(w, r)
	renderResep(w, "detail_resep.html", v)
}

func detailResepAI(w http.ResponseWriter, r *http.Request, id int64) {
	var porsi int
	var nama, desk, bahanRaw, langkahRaw, nutrisiRaw, dataRaw string
	err := db.QueryRow(r.Context(), `
		SELECT COALESCE(nama_resep,''), COALESCE(deskripsi,''), COALESCE(porsi, 0),
		       COALESCE(bahan::text,'[]'), COALESCE(langkah::text,'[]'),
		       COALESCE(nutrisi::text,'{}'), COALESCE(data_resep::text,'{}')
		FROM public.resep_tersimpan
		WHERE id = $1`, id).
		Scan(&nama, &desk, &porsi, &bahanRaw, &langkahRaw, &nutrisiRaw, &dataRaw)
	if err != nil {
		http.Error(w, "Resep AI tidak ditemukan.", http.StatusNotFound)
		return
	}
	v := uraiResepAIView(id, nama, desk, porsi, bahanRaw, langkahRaw, nutrisiRaw, dataRaw)
	renderResep(w, "detail_resep.html", v)
}

func editResep(w http.ResponseWriter, r *http.Request, id int) {
	resep, err := dbResepByID(context.Background(), id)
	if err != nil {
		http.Error(w, "Resep tidak ditemukan.", http.StatusNotFound)
		return
	}

	if r.Method == http.MethodGet {
		tampilkanFormResep(
			w,
			"Edit Resep",
			fmt.Sprintf("/resep/%d/edit", id),
			resep,
		)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Metode tidak diizinkan.", http.StatusMethodNotAllowed)
		return
	}

	resepBaru, pesan := bacaFormResep(r)
	if pesan != "" {
		http.Error(w, pesan, http.StatusBadRequest)
		return
	}

	resepBaru.ID = id

	if err := dbUbahResep(context.Background(), resepBaru); err != nil {
		galat(w, "Gagal mengubah resep", err)
		return
	}

	catatAktivitasAdmin(r, "resep", "ubah", resepBaru.Nama)
	setFlashSukses(w, r, pesanKonfirmasiAdmin(r, fmt.Sprintf("Perubahan resep \"%s\" berhasil disimpan", resepBaru.Nama)))
	http.Redirect(w, r, fmt.Sprintf("/resep/%d", id), http.StatusSeeOther)
}

func hapusResep(w http.ResponseWriter, r *http.Request, id int) {
	if r.Method != http.MethodPost {
		http.Error(w, "Gunakan metode POST untuk menghapus resep.", http.StatusMethodNotAllowed)
		return
	}

	lama, _ := dbResepByID(context.Background(), id)
	if err := dbHapusResep(context.Background(), id); err != nil {
		galat(w, "Gagal menghapus resep", err)
		return
	}

	catatAktivitasAdmin(r, "resep", "hapus", lama.Nama)
	setFlashSukses(w, r, pesanKonfirmasiAdmin(r, fmt.Sprintf("Resep \"%s\" berhasil dihapus", lama.Nama)))
	http.Redirect(w, r, "/resep", http.StatusSeeOther)
}

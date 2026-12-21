package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestKeKgEstimasi(t *testing.T) {
	kasus := []struct {
		nama   string
		jumlah float64
		satuan string
		mau    float64
	}{
		{"gram ke kg", 500, "gram", 0.5},
		{"kg langsung", 1.25, "kg", 1.25},
		{"ml ke kg", 250, "ml", 0.25},
		{"sdm ke kg", 2, "sdm", 0.03},
		{"butir estimasi", 2, "butir", 0.11},
		{"nol atau negatif", -1, "kg", 0},
	}

	for _, k := range kasus {
		t.Run(k.nama, func(t *testing.T) {
			got := keKgEstimasi(k.jumlah, k.satuan)
			if math.Abs(got-k.mau) > 1e-6 {
				t.Fatalf("keKgEstimasi(%v, %q) = %v, mau %v", k.jumlah, k.satuan, got, k.mau)
			}
		})
	}
}

func TestHargaBahanPerKg(t *testing.T) {
	// Harga spesifik dari database harus mengalahkan harga default kategori
	if got := hargaBahanPerKg(infoHargaBahan{Kategori: "Sayuran", HargaPerKg: 28000}); got != 28000 {
		t.Fatalf("harga spesifik = %v, mau 28000", got)
	}
	// Jika harga_per_kg = 0, pakai estimasi rata-rata kategori
	if got := hargaBahanPerKg(infoHargaBahan{Kategori: "Protein Hewani", HargaPerKg: 0}); got != 60000 {
		t.Fatalf("fallback protein hewani = %v, mau 60000", got)
	}
	if got := hargaBahanPerKg(infoHargaBahan{Kategori: "Sayuran", HargaPerKg: 0}); got != 15000 {
		t.Fatalf("fallback sayuran = %v, mau 15000", got)
	}
	if got := hargaBahanPerKg(infoHargaBahan{Kategori: "", HargaPerKg: 0}); got != 20000 {
		t.Fatalf("fallback default = %v, mau 20000", got)
	}
}

func TestHitungMetrikWaste(t *testing.T) {
	w, e, b := hitungMetrikWaste(0, 0)
	if w != 0 || e != 0 || b != 0 {
		t.Fatalf("kosong = (%v, %v, %v), mau (0, 0, 0)", w, e, b)
	}

	w, e, b = hitungMetrikWaste(3, 1)
	if w != 25 || e != 75 || b != 75 {
		t.Fatalf("3kg pakai 1kg buang = (%v, %v, %v), mau (25, 75, 75)", w, e, b)
	}
}

func TestFormatRupiah(t *testing.T) {
	if got := formatRupiah(0); got != "0" {
		t.Fatalf("0 -> %q", got)
	}
	if got := formatRupiah(150000); got != "150.000" {
		t.Fatalf("150000 -> %q", got)
	}
	if got := formatRupiah(2345678.4); got != "2.345.678" {
		t.Fatalf("2345678.4 -> %q", got)
	}
}

func TestEvaluasiBarisUser(t *testing.T) {
	// 1. User belum punya profil & log makan
	kosong := evaluasiBarisUser("u1", "Budi", "budi@test.com", ringkasanMakanUser{}, nil, nil)
	if kosong.UsiaLabel != "Umum" || kosong.StatusClass != "muted" {
		t.Fatalf("user kosong = (%q, %q)", kosong.UsiaLabel, kosong.StatusClass)
	}

	// 2. Ibu hamil dengan log makan cukup
	hamil := evaluasiBarisUser("u2", "Sari", "sari@test.com",
		ringkasanMakanUser{HariLog: 4, Kalori: 2100, Protein: 65, Karbo: 280, Lemak: 60},
		nil,
		&ringkasanHamilUser{HPHT: "2026-07-01", Status: "hamil"},
	)
	if hamil.StatusGizi != "Normal" || hamil.StatusClass != "normal" {
		t.Fatalf("ibu hamil cukup = (%q, %q)", hamil.StatusGizi, hamil.StatusClass)
	}

	// 3. Anak dengan data pengukuran WHO
	anak := evaluasiBarisUser("u3", "Ani", "ani@test.com",
		ringkasanMakanUser{HariLog: 5, Kalori: 1100, Protein: 30, Karbo: 140, Lemak: 35},
		&ringkasanAnakUser{
			Nama:         "Raka",
			Gender:       "Laki-laki",
			TanggalLahir: "2025-12-01",
			AdaUkur:      true,
			BeratKg:      9.5,
			TinggiCm:     75.0,
			TanggalUkur:  "2026-12-01",
		},
		nil,
	)
	if anak.Kalori != "1100" || anak.Kesimpulan == "" || anak.Rekomendasi == "" {
		t.Fatalf("anak evaluasi tidak lengkap: %+v", anak)
	}
}

func TestRenderTemplateMonitoring(t *testing.T) {
	tmpl, err := template.ParseFiles("templates/monitoring.html")
	if err != nil {
		t.Fatalf("gagal parse templates/monitoring.html: %v", err)
	}

	var buf bytes.Buffer
	data := DataMonitoring{
		AdminNama:         "admindapurcerdas",
		AdminInisial:      "A",
		TotalPengguna:     2,
		TotalResep:        5,
		TotalBahan:        10,
		TotalMenu:         4,
		BahanDigunakan:    "3.5",
		BahanTerbuang:     "0.5",
		PersentaseWaste:   "12.5",
		EfisiensiBahan:    "87.5",
		EfisiensiBar:      "87.5",
		TotalPenghematan:  "105.000",
		BahanDimanfaatkan: "3.5",
		Periode:           "30 Hari Terakhir",
		Users: []UserMonitoringRow{
			evaluasiBarisUser("u1", "Rina", "rina@example.com",
				ringkasanMakanUser{HariLog: 3, Kalori: 1850, Protein: 55, Karbo: 230, Lemak: 50},
				nil, &ringkasanHamilUser{HPHT: "2026-07-01", Status: "hamil"}),
		},
	}
	if err := tmpl.Execute(&buf, data); err != nil {
		t.Fatalf("gagal execute templates/monitoring.html: %v", err)
	}
	out := buf.String()
	for _, wajib := range []string{"admindapurcerdas", "105.000", "87.5%", `data-width="87.5"`, "Rina", "Lihat Analisis"} {
		if !strings.Contains(out, wajib) {
			t.Fatalf("output HTML tidak mengandung %q", wajib)
		}
	}
	if strings.Contains(out, "ZgotmplZ") {
		t.Fatalf("output HTML mengandung ZgotmplZ")
	}
}

func TestUraiResepAIViewDanTemplateMenuDashboard(t *testing.T) {
	rv := uraiResepAIView(
		12,
		"Tim Ayam Cincang Sayur",
		"",
		2,
		"[]",
		"[]",
		"{}",
		`{"deskripsi":"Menu MPASI lembut","porsi":2,"tag":"Balita","nutrisi":{"kalori":240,"protein":14,"lemak":7,"karbohidrat":28},"bahan":[{"nama":"Daging Ayam","jumlah":"100 gram"},{"nama":"Bayam","jumlah":"50 gram"}],"langkah":["Rebus ayam","Campur sayur"]}`,
	)
	if rv.DetailURL != "/resep/ai-12" || !rv.ReadOnly || len(rv.Baris) != 2 || rv.PerPorsi.Kalori != 240 {
		t.Fatalf("uraiResepAIView tidak sesuai: %+v", rv)
	}

	// Render dashboard.html
	tmplDash, err := template.ParseFiles("templates/dashboard.html")
	if err != nil {
		t.Fatalf("parse dashboard.html: %v", err)
	}
	var bufDash bytes.Buffer
	if err := tmplDash.Execute(&bufDash, struct {
		AdminNama, AdminInisial, Tanggal, Waktu string
		AdminAdaFoto                            bool
		AdminFotoVer                            int64
		Ringkasan
	}{
		AdminNama:    "admin",
		AdminInisial: "A",
		Tanggal:      "01 Desember 2026",
		Waktu:        "18:00:00",
		Ringkasan: Ringkasan{
			TotalBahan:        320,
			TotalResep:        2,
			TotalMenu:         4,
			TotalPengguna:     12,
			MenuTanpaGizi:     0,
			MenuTanpaGambar:   1,
			BahanTanpaGizi:    2,
			BahanTanpaGambar:  3,
			BahanTanpaHarga:   4,
			MenuUmum:          1,
			MenuIbuHamil:      1,
			MenuIbuMenyusui:   1,
			MenuBalita:        1,
			BahanDigunakan:    "3.5",
			BahanTerbuang:     "0.5",
			EfisiensiBahan:    "87.5",
			EfisiensiBar:      "87.5",
			TotalPenghematan:  "105.000",
			BahanDimanfaatkan: "3.5",
		},
	}); err != nil {
		t.Fatalf("execute dashboard.html: %v", err)
	}
	for _, wajib := range []string{
		"Menu belum ada info gizi",
		"Bahan pangan belum ada info gizi",
		"Bahan pangan belum punya gambar",
		"Bahan pangan belum ada harga/kg",
		"Kelola Bahan Pangan",
		"Dampak &amp; Penghematan Sistem",
		"Sebaran Menu per Sasaran",
		"1 Menu",
		"105.000",
		"<strong>10</strong>",
	} {
		if !strings.Contains(bufDash.String(), wajib) {
			t.Fatalf("dashboard.html belum memuat %q", wajib)
		}
	}

	// Render menu.html & detail_resep.html dengan funcsResep
	mv := MenuView{
		Menu: Menu{
			ID:                7,
			Nama:              "Nasi Ayam Sayur",
			Deskripsi:         "Menu sehat untuk keluarga.",
			Kelompok:          "Umum",
			SasaranDetail:     "Keluarga",
			Porsi:             1,
			Kalori:            450,
			Protein:           30,
			Lemak:             12,
			Karbohidrat:       60,
			GambarContentType: "image/jpeg",
		},
		PerPorsi: Gizi{
			Kalori:      450,
			Protein:     30,
			Lemak:       12,
			Karbohidrat: 60,
		},
	}
	tmplMenu, err := template.New("menu.html").Funcs(funcsResep).ParseFiles("templates/menu.html")
	if err != nil {
		t.Fatalf("parse menu.html: %v", err)
	}
	var bufMenu bytes.Buffer
	if err := tmplMenu.ExecuteTemplate(&bufMenu, "menu.html", struct {
		Kelompok    string
		Hitung      map[string]int
		DaftarMenu  []MenuView
		DaftarResep []ResepView
		Sukses      string
	}{
		Hitung:      map[string]int{"Umum": 1, "Ibu Hamil": 1, "Ibu Menyusui": 1, "Balita": 1},
		DaftarMenu:  []MenuView{mv},
		DaftarResep: []ResepView{rv},
		Sukses:      "Menu berhasil disimpan (oleh @ares · 20 Des 2026, 18:45 WIB)",
	}); err != nil {
		t.Fatalf("execute menu.html: %v", err)
	}
	for _, wajib := range []string{"/resep/ai-12", "1 Menu", "menu-card-grid", "resep-grid", "resep-card", "/menu/7", "/menu/7/gambar", "flash-sukses", "@ares"} {
		if !strings.Contains(bufMenu.String(), wajib) {
			t.Fatalf("menu.html tidak memuat %q", wajib)
		}
	}

	tmplBahan, err := template.New("bahan_pangan.html").Funcs(template.FuncMap{
		"inc": func(i int) int { return i + 1 },
	}).ParseFiles("templates/bahan_pangan.html")
	if err != nil {
		t.Fatalf("parse bahan_pangan.html: %v", err)
	}
	var bufBahan bytes.Buffer
	if err := tmplBahan.ExecuteTemplate(&bufBahan, "bahan_pangan.html", struct {
		DaftarBahan []Bahan
		Sukses      string
	}{
		Sukses: "Bahan berhasil ditambahkan (oleh @ares · 20 Des 2026, 18:45 WIB)",
	}); err != nil {
		t.Fatalf("execute bahan_pangan.html: %v", err)
	}
	if !strings.Contains(bufBahan.String(), "flash-sukses") || !strings.Contains(bufBahan.String(), "@ares") {
		t.Fatalf("bahan_pangan.html tidak merender flash-sukses")
	}

	tmplDetailMenu, err := template.New("detail_menu.html").Funcs(funcsResep).ParseFiles("templates/detail_menu.html")
	if err != nil {
		t.Fatalf("parse detail_menu.html: %v", err)
	}
	var bufDetailMenu bytes.Buffer
	if err := tmplDetailMenu.ExecuteTemplate(&bufDetailMenu, "detail_menu.html", mv); err != nil {
		t.Fatalf("execute detail_menu.html: %v", err)
	}
	for _, wajib := range []string{"Nasi Ayam Sayur", "450 kkal", "/menu/7/gambar", "Kandungan Gizi"} {
		if !strings.Contains(bufDetailMenu.String(), wajib) {
			t.Fatalf("detail_menu.html tidak memuat %q", wajib)
		}
	}

	tmplDetail, err := template.New("detail_resep.html").Funcs(funcsResep).ParseFiles("templates/detail_resep.html")
	if err != nil {
		t.Fatalf("parse detail_resep.html: %v", err)
	}
	var bufDetail bytes.Buffer
	if err := tmplDetail.ExecuteTemplate(&bufDetail, "detail_resep.html", rv); err != nil {
		t.Fatalf("execute detail_resep.html: %v", err)
	}
	if strings.Contains(bufDetail.String(), "Edit Resep") {
		t.Fatalf("detail_resep.html seharusnya menyembunyikan tombol Edit untuk resep AI")
	}

	tmplProfil, err := template.ParseFiles("templates/profil.html")
	if err != nil {
		t.Fatalf("parse profil.html: %v", err)
	}
	var bufProfil bytes.Buffer
	if err := tmplProfil.Execute(&bufProfil, dataProfil{
		Username:       "admindapurcerdas",
		Nama:           "Administrator",
		Inisial:        "A",
		AdaFoto:        true,
		FotoVer:        12345,
		Peran:          "Administrator",
		TerdaftarSejak: "01 Des 2026, 18:00 WIB",
		TerakhirDiubah: "01 Des 2026, 21:00 WIB",
		Sukses:         "Profil diperbarui",
	}); err != nil {
		t.Fatalf("execute profil.html: %v", err)
	}
	for _, wajib := range []string{"Edit Informasi Profil", "Keamanan &amp; Password", "01 Des 2026, 18:00 WIB", "Profil diperbarui", `name="username"`, `name="foto"`, `/profil/foto?v=12345`} {
		if !strings.Contains(bufProfil.String(), wajib) {
			t.Fatalf("profil.html belum memuat %q", wajib)
		}
	}
}

func TestValidasiUsernameAdmin(t *testing.T) {
	if !validasiUsernameAdmin("admin_dapur.01") {
		t.Fatal("username valid ditolak")
	}
	for _, buruk := range []string{"ab", "ada spasi", "HurufBesar", "admin@mail", ""} {
		if validasiUsernameAdmin(buruk) {
			t.Fatalf("username tidak valid %q lolos", buruk)
		}
	}
}

func TestURLGambarMenuDanStokResep(t *testing.T) {
	t.Setenv("BASE_URL", "")
	t.Setenv("APP_URL", "")

	req := httptest.NewRequest("GET", "http://localhost:8080/api/menus", nil)
	req.Host = "localhost:8080"

	mURL := Menu{
		ID:                3,
		GambarURL:         "https://abc.supabase.co/storage/v1/object/public/Menu/menu3.jpg",
		GambarContentType: "image/jpeg",
	}
	if !mURL.PunyaGambar() || mURL.SumberGambarAdmin() != mURL.GambarURL {
		t.Fatalf("SumberGambarAdmin tidak memprioritaskan URL Supabase: %q", mURL.SumberGambarAdmin())
	}
	if got := urlGambarMenu(req, mURL); got == nil || *got != mURL.GambarURL {
		t.Fatalf("urlGambarMenu salah untuk URL Supabase: %v", got)
	}

	mBytea := Menu{ID: 7, GambarContentType: "image/png"}
	if !mBytea.PunyaGambar() || mBytea.SumberGambarAdmin() != "/menu/7/gambar" {
		t.Fatalf("SumberGambarAdmin salah untuk BYTEA: %q", mBytea.SumberGambarAdmin())
	}
	if got := urlGambarMenu(req, mBytea); got == nil || *got != "http://localhost:8080/api/menus/7/gambar" {
		t.Fatalf("urlGambarMenu salah untuk BYTEA fallback: %v", got)
	}

	mKosong := Menu{ID: 9}
	if mKosong.PunyaGambar() || mKosong.SumberGambarAdmin() != "" {
		t.Fatalf("menu tanpa gambar seharusnya kosong")
	}
	if got := urlGambarMenu(req, mKosong); got != nil {
		t.Fatalf("urlGambarMenu seharusnya nil untuk menu tanpa gambar, dapat %q", *got)
	}

	items := []StokResep{
		{ID: 1, ImagePath: "ingredients/bayam.png"},
		{ID: 2, ImagePath: "https://abc.supabase.co/storage/v1/object/public/Bahan%20Pangan/telur.jpg"},
		{ID: 3, ImagePath: ""},
	}
	normGambarStokResep(req, items)
	if items[0].ImageURL == nil || *items[0].ImageURL != "http://localhost:8080/api/ingredients/image/bayam.png" {
		t.Fatalf("normGambarStokResep gagal untuk path relatif: %+v", items[0])
	}
	if items[1].ImageURL == nil || *items[1].ImageURL != "https://abc.supabase.co/storage/v1/object/public/Bahan%20Pangan/telur.jpg" {
		t.Fatalf("normGambarStokResep gagal untuk URL Supabase: %+v", items[1])
	}
	if items[2].ImageURL != nil {
		t.Fatalf("normGambarStokResep seharusnya nil saat ImagePath kosong: %+v", items[2])
	}
}

func TestKeamananHeaderCSRFHTTPSDanRateLimit(t *testing.T) {
	t.Setenv("APP_URL", "")
	t.Setenv("BASE_URL", "")
	t.Setenv("COOKIE_SECURE", "")

	reqHTTP := httptest.NewRequest(http.MethodGet, "http://localhost:8080/login", nil)
	if apakahHTTPS(reqHTTP) {
		t.Fatal("request HTTP localhost seharusnya tidak terdeteksi HTTPS")
	}

	reqProxy := httptest.NewRequest(http.MethodGet, "http://example.com/login", nil)
	reqProxy.Header.Set("X-Forwarded-Proto", "https")
	if !apakahHTTPS(reqProxy) {
		t.Fatal("X-Forwarded-Proto=https seharusnya terdeteksi HTTPS")
	}

	t.Setenv("COOKIE_SECURE", "true")
	if !apakahHTTPS(reqHTTP) {
		t.Fatal("COOKIE_SECURE=true seharusnya mengaktifkan mode HTTPS")
	}
	t.Setenv("COOKIE_SECURE", "")

	// Uji middleware securityHeaders & proteksi CSRF origin admin
	handler := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Cross-site POST ke admin harus ditolak 403
	reqCross := httptest.NewRequest(http.MethodPost, "http://localhost:8080/menu/1/hapus", nil)
	reqCross.Host = "localhost:8080"
	reqCross.Header.Set("Sec-Fetch-Site", "cross-site")
	reqCross.Header.Set("Origin", "https://evil.example")
	recCross := httptest.NewRecorder()
	handler.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusForbidden {
		t.Fatalf("POST lintas situs seharusnya ditolak 403, dapat %d", recCross.Code)
	}
	if recCross.Header().Get("X-Frame-Options") != "DENY" || recCross.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers tidak terpasang lengkap: %+v", recCross.Header())
	}

	// 2. Same-origin POST ke admin harus diizinkan
	reqSame := httptest.NewRequest(http.MethodPost, "http://localhost:8080/menu/1/hapus", nil)
	reqSame.Host = "localhost:8080"
	reqSame.Header.Set("Sec-Fetch-Site", "same-origin")
	reqSame.Header.Set("Origin", "http://localhost:8080")
	recSame := httptest.NewRecorder()
	handler.ServeHTTP(recSame, reqSame)
	if recSame.Code != http.StatusOK {
		t.Fatalf("POST same-origin seharusnya diizinkan 200, dapat %d", recSame.Code)
	}

	// 3. POST ke /api/ dengan Bearer token tetap lewat dari frontend lain
	reqAPI := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/racik-ai", nil)
	reqAPI.Host = "localhost:8080"
	reqAPI.Header.Set("Sec-Fetch-Site", "cross-site")
	reqAPI.Header.Set("Origin", "https://frontend-app.example")
	recAPI := httptest.NewRecorder()
	handler.ServeHTTP(recAPI, reqAPI)
	if recAPI.Code != http.StatusOK {
		t.Fatalf("POST ke /api/ seharusnya tidak diblokir cek origin admin, dapat %d", recAPI.Code)
	}

	// 4. Rate limiter login (lock setelah batas tercapai, reset setelah sukses)
	pl := baruPembatasLaju(3, time.Minute)
	for i := 0; i < 3; i++ {
		if pl.terkunci("1.2.3.4") {
			t.Fatalf("seharusnya belum terkunci pada percobaan ke-%d", i+1)
		}
		pl.catat("1.2.3.4")
	}
	if !pl.terkunci("1.2.3.4") {
		t.Fatal("seharusnya terkunci setelah mencapai batas 3 gagal")
	}
	pl.reset("1.2.3.4")
	if pl.terkunci("1.2.3.4") {
		t.Fatal("seharusnya terbuka lagi setelah reset")
	}

	// 5. Rate limiter AI (izinkan)
	pai := baruPembatasLaju(2, time.Minute)
	for i := 0; i < 2; i++ {
		if !pai.izinkan("user:1") {
			t.Fatalf("permintaan ke-%d seharusnya diizinkan", i+1)
		}
	}
	if pai.izinkan("user:1") {
		t.Fatal("permintaan ke-3 seharusnya ditolak rate limiter")
	}

	// 6. Ekstraksi IP klien
	reqIP := httptest.NewRequest(http.MethodGet, "/", nil)
	reqIP.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	if got := ambilIPKlien(reqIP); got != "203.0.113.9" {
		t.Fatalf("ambilIPKlien salah: %q", got)
	}

	// 7. Pastikan rantai middleware main.go (securityHeaders + enableCORS) aman untuk Web & Mobile FE
	fullChain := securityHeaders(enableCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	reqPreflight := httptest.NewRequest(http.MethodOptions, "/api/racik-ai", nil)
	reqPreflight.Header.Set("Origin", "http://localhost:5173")
	recPreflight := httptest.NewRecorder()
	fullChain.ServeHTTP(recPreflight, reqPreflight)
	if recPreflight.Code != http.StatusNoContent || recPreflight.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("preflight CORS API gagal: code=%d allow-origin=%q", recPreflight.Code, recPreflight.Header().Get("Access-Control-Allow-Origin"))
	}

	reqFEMenuImg := httptest.NewRequest(http.MethodGet, "/api/menus/7/gambar", nil)
	reqFEMenuImg.Header.Set("Origin", "https://web-fe.example")
	recFEMenuImg := httptest.NewRecorder()
	fullChain.ServeHTTP(recFEMenuImg, reqFEMenuImg)
	if recFEMenuImg.Code != http.StatusOK || recFEMenuImg.Header().Get("Access-Control-Allow-Origin") != "https://web-fe.example" {
		t.Fatalf("endpoint gambar menu lintas origin untuk FE gagal: code=%d allow-origin=%q", recFEMenuImg.Code, recFEMenuImg.Header().Get("Access-Control-Allow-Origin"))
	}

	// 8. Preflight & CORS untuk endpoint reCAPTCHA frontend
	reqCaptchaOpt := httptest.NewRequest(http.MethodOptions, "/api/auth/verify-captcha", nil)
	reqCaptchaOpt.Header.Set("Origin", "http://localhost:5173")
	recCaptchaOpt := httptest.NewRecorder()
	fullChain.ServeHTTP(recCaptchaOpt, reqCaptchaOpt)
	if recCaptchaOpt.Code != http.StatusNoContent ||
		recCaptchaOpt.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" ||
		recCaptchaOpt.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("preflight CORS /api/auth/verify-captcha gagal: code=%d headers=%+v", recCaptchaOpt.Code, recCaptchaOpt.Header())
	}

	// 9. Pastikan verifyCaptchaHandler merespons 401 untuk token kosong dan template login.html merender SiteKey
	t.Setenv("RECAPTCHA_SECRET_KEY", "dummy-secret")
	reqCaptchaPost := httptest.NewRequest(http.MethodPost, "/api/auth/verify-captcha", strings.NewReader(`{"captchaToken":"   "}`))
	reqCaptchaPost.Header.Set("Content-Type", "application/json")
	reqCaptchaPost.Header.Set("Origin", "http://localhost:5173")
	recCaptchaPost := httptest.NewRecorder()
	securityHeaders(enableCORS(http.HandlerFunc(verifyCaptchaHandler))).ServeHTTP(recCaptchaPost, reqCaptchaPost)
	if recCaptchaPost.Code != http.StatusUnauthorized ||
		recCaptchaPost.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("verifyCaptchaHandler seharusnya membalas 401 dengan header CORS: code=%d body=%s", recCaptchaPost.Code, recCaptchaPost.Body.String())
	}

	tmplLogin, err := template.ParseFiles("templates/login.html")
	if err != nil {
		t.Fatalf("parse login.html: %v", err)
	}
	var bufLogin bytes.Buffer
	if err := tmplLogin.Execute(&bufLogin, map[string]string{
		"SiteKey": "site-key-test",
	}); err != nil {
		t.Fatalf("execute login.html: %v", err)
	}
	if !strings.Contains(bufLogin.String(), `data-sitekey="site-key-test"`) || !strings.Contains(bufLogin.String(), "recaptcha/api.js") {
		t.Fatalf("login.html tidak merender widget reCAPTCHA saat SiteKey tersedia")
	}
}

func TestVerifikasiTokenSupabaseHS256DanES256(t *testing.T) {
	t.Setenv("SUPABASE_JWT_SECRET", "rahasia-hs256-test")

	// 1. Token HS256 harus valid lewat SUPABASE_JWT_SECRET
	tokHS := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "user-hs",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	sHS, err := tokHS.SignedString([]byte("rahasia-hs256-test"))
	if err != nil {
		t.Fatalf("gagal sign HS256: %v", err)
	}
	klaimHS, err := verifikasiTokenSupabase(sHS)
	if err != nil || klaimHS["sub"] != "user-hs" {
		t.Fatalf("verifikasiTokenSupabase HS256 gagal: err=%v klaim=%v", err, klaimHS)
	}

	// 2. Token ES256 harus tetap valid lewat JWKS meskipun SUPABASE_JWT_SECRET terisi
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gagal buat key ECDSA: %v", err)
	}
	pubEC, err := ecDariJWK(
		"P-256",
		base64.RawURLEncoding.EncodeToString(priv.PublicKey.X.Bytes()),
		base64.RawURLEncoding.EncodeToString(priv.PublicKey.Y.Bytes()),
	)
	if err != nil {
		t.Fatalf("gagal parse JWK ECDSA: %v", err)
	}

	oldCache := cacheSupabase
	sekaliInisialisasi.Do(func() {})
	cacheSupabase = &cacheJWKS{
		url:     "https://contoh.supabase.co/auth/v1/.well-known/jwks.json",
		kunci:   map[string]any{"kid-es256": pubEC},
		diambil: time.Now(),
	}
	defer func() { cacheSupabase = oldCache }()

	tokES := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"sub": "user-es",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	tokES.Header["kid"] = "kid-es256"
	sES, err := tokES.SignedString(priv)
	if err != nil {
		t.Fatalf("gagal sign ES256: %v", err)
	}
	klaimES, err := verifikasiTokenSupabase(sES)
	if err != nil || klaimES["sub"] != "user-es" {
		t.Fatalf("verifikasiTokenSupabase ES256 gagal saat SUPABASE_JWT_SECRET aktif: err=%v klaim=%v", err, klaimES)
	}
}

func TestAuditAktivitasFlashDanRequireLogin(t *testing.T) {
	// 1. Tampilan audit aktivitas dengan identitas pelaku (@username)
	_, judulMenu, ketMenu := tampilanAktivitas("menu", "tambah", "Sup Ayam", "ares")
	if judulMenu != "Menu ditambahkan" || !strings.Contains(ketMenu, `@ares`) || !strings.Contains(ketMenu, "Sup Ayam") {
		t.Fatalf("tampilanAktivitas menu salah: judul=%q ket=%q", judulMenu, ketMenu)
	}
	_, judulPass, ketPass := tampilanAktivitas("profil", "password", "ares", "ares")
	if judulPass != "Password akun diperbarui" || !strings.Contains(ketPass, "@ares") {
		t.Fatalf("tampilanAktivitas profil password salah: judul=%q ket=%q", judulPass, ketPass)
	}
	_, _, ketLama := tampilanAktivitas("bahan", "hapus", "Bayam", "")
	if !strings.Contains(ketLama, "Admin menghapus") {
		t.Fatalf("fallback tampilanAktivitas tanpa pelaku salah: %q", ketLama)
	}

	// 2. Flash notifikasi sukses & pesan konfirmasi berkredensial
	reqSave := httptest.NewRequest(http.MethodPost, "/bahan/tambah", nil)
	recSave := httptest.NewRecorder()
	sess, _ := store.Get(reqSave, "session")
	sess.Values["username"] = "ares"
	if err := simpanSesiCookie(recSave, reqSave, sess); err != nil {
		t.Fatalf("gagal simpan sesi awal: %v", err)
	}

	// Teruskan cookie sesi ke request POST -> setFlashSukses -> redirect GET -> ambilFlashSukses
	reqFlash := httptest.NewRequest(http.MethodPost, "/bahan/tambah", nil)
	for _, c := range recSave.Result().Cookies() {
		reqFlash.AddCookie(c)
	}
	recFlash := httptest.NewRecorder()
	msg := pesanKonfirmasiAdmin(reqFlash, "Bahan \"Wortel\" berhasil ditambahkan")
	if !strings.Contains(msg, "oleh @ares") || !strings.Contains(msg, "WIB") {
		t.Fatalf("pesanKonfirmasiAdmin tidak memuat kredensial & WIB: %q", msg)
	}
	setFlashSukses(recFlash, reqFlash, msg)

	reqGet := httptest.NewRequest(http.MethodGet, "/bahan", nil)
	for _, c := range recFlash.Result().Cookies() {
		reqGet.AddCookie(c)
	}
	recGet := httptest.NewRecorder()
	got := ambilFlashSukses(recGet, reqGet)
	if got != msg {
		t.Fatalf("ambilFlashSukses salah: dapat %q, mau %q", got, msg)
	}

	// Ambil sekali lagi harus kosong (one-time flash)
	reqGet2 := httptest.NewRequest(http.MethodGet, "/bahan", nil)
	for _, c := range recGet.Result().Cookies() {
		reqGet2.AddCookie(c)
	}
	if got2 := ambilFlashSukses(httptest.NewRecorder(), reqGet2); got2 != "" {
		t.Fatalf("flash seharusnya terhapus setelah dibaca sekali, dapat %q", got2)
	}

	// 3. requireLogin menolak request tanpa sesi ke /login dan meneruskan konteks admin saat valid
	terproteksi := requireLogin(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok:" + adminDariRequest(r)))
	})

	reqAnon := httptest.NewRequest(http.MethodGet, "/bahan", nil)
	recAnon := httptest.NewRecorder()
	terproteksi(recAnon, reqAnon)
	if recAnon.Code != http.StatusSeeOther || recAnon.Header().Get("Location") != "/login" {
		t.Fatalf("requireLogin seharusnya redirect /login untuk anonim: code=%d loc=%q", recAnon.Code, recAnon.Header().Get("Location"))
	}

	reqAuth := httptest.NewRequest(http.MethodGet, "/bahan", nil)
	for _, c := range recSave.Result().Cookies() {
		reqAuth.AddCookie(c)
	}
	recAuth := httptest.NewRecorder()
	terproteksi(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK || recAuth.Body.String() != "ok:ares" {
		t.Fatalf("requireLogin gagal meneruskan admin context: code=%d body=%q", recAuth.Code, recAuth.Body.String())
	}
}

func TestAPIRegisterValidationDanSukses(t *testing.T) {
	pembatasRegister.reset("198.51.100.10")

	// 1. Validasi payload tidak lengkap / password tidak cocok -> 422
	reqBad := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(`{
		"name": "",
		"email": "bukan-email",
		"password": "123",
		"password_confirmation": "456"
	}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.RemoteAddr = "198.51.100.10:12345"
	recBad := httptest.NewRecorder()
	apiRegister(recBad, reqBad)
	if recBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("validasi gagal seharusnya 422, dapat %d: %s", recBad.Code, recBad.Body.String())
	}
	var respBad map[string]any
	if err := json.Unmarshal(recBad.Body.Bytes(), &respBad); err != nil {
		t.Fatalf("gagal decode respon validasi: %v", err)
	}
	errs, ok := respBad["errors"].(map[string]any)
	if !ok || errs["name"] == nil || errs["email"] == nil || errs["password"] == nil || errs["password_confirmation"] == nil {
		t.Fatalf("errors validasi kurang lengkap: %+v", respBad)
	}

	// 2. Mock daftarUserSupabase untuk kasus sukses dan email duplikat
	asli := daftarUserSupabase
	defer func() { daftarUserSupabase = asli }()

	daftarUserSupabase = func(ctx context.Context, nama, email, password string) (hasilDaftarSupabase, error) {
		if email == "ada@example.com" {
			return hasilDaftarSupabase{}, errEmailSudahTerdaftar
		}
		return hasilDaftarSupabase{
			ID:          "uuid-baru-1",
			Email:       email,
			Nama:        nama,
			AccessToken: "jwt-baru-123",
			TokenType:   "bearer",
			ExpiresIn:   3600,
		}, nil
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/register", apiRegister)
	mux.HandleFunc("POST /api/auth/register", apiRegister)
	chain := securityHeaders(enableCORS(mux))

	// Sukses via /api/register dengan header Origin Flutter
	reqOK := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(`{
		"name": "Bunda Sari",
		"email": "Sari@Example.com",
		"password": "password123",
		"password_confirmation": "password123"
	}`))
	reqOK.Header.Set("Content-Type", "application/json")
	reqOK.Header.Set("Origin", "http://localhost:53644")
	reqOK.RemoteAddr = "198.51.100.10:12345"
	recOK := httptest.NewRecorder()
	chain.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusCreated || recOK.Header().Get("Access-Control-Allow-Origin") != "http://localhost:53644" {
		t.Fatalf("/api/register seharusnya 201 + CORS, dapat %d: %s", recOK.Code, recOK.Body.String())
	}
	var parsedOK struct {
		Success bool           `json:"success"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &parsedOK); err != nil {
		t.Fatalf("gagal decode respon sukses: %v", err)
	}
	if !parsedOK.Success || parsedOK.Data["id"] != "uuid-baru-1" || parsedOK.Data["access_token"] != "jwt-baru-123" {
		t.Fatalf("data sukses registrasi tidak sesuai: %+v", parsedOK)
	}

	// Sukses juga via alias /api/auth/register
	reqAlias := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(`{
		"nama": "Bunda Rina",
		"email": "rina@example.com",
		"password": "password123"
	}`))
	reqAlias.Header.Set("Content-Type", "application/json")
	reqAlias.RemoteAddr = "198.51.100.10:12345"
	recAlias := httptest.NewRecorder()
	chain.ServeHTTP(recAlias, reqAlias)
	if recAlias.Code != http.StatusCreated {
		t.Fatalf("/api/auth/register seharusnya 201, dapat %d: %s", recAlias.Code, recAlias.Body.String())
	}

	// Email sudah terdaftar -> 422
	reqDup := httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(`{
		"name": "Bunda Ada",
		"email": "ada@example.com",
		"password": "password123"
	}`))
	reqDup.Header.Set("Content-Type", "application/json")
	reqDup.RemoteAddr = "198.51.100.10:12345"
	recDup := httptest.NewRecorder()
	chain.ServeHTTP(recDup, reqDup)
	if recDup.Code != http.StatusUnprocessableEntity || !strings.Contains(recDup.Body.String(), "Email sudah terdaftar") {
		t.Fatalf("email duplikat seharusnya 422, dapat %d: %s", recDup.Code, recDup.Body.String())
	}
}

func TestAPILoginValidationDanSukses(t *testing.T) {
	pembatasLogin.reset("198.51.100.11")

	// 1. Validasi payload login tidak valid -> 422
	reqBad := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{
		"email": "bukan-email",
		"password": ""
	}`))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.RemoteAddr = "198.51.100.11:12345"
	recBad := httptest.NewRecorder()
	apiLogin(recBad, reqBad)
	if recBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("validasi login gagal seharusnya 422, dapat %d: %s", recBad.Code, recBad.Body.String())
	}

	// 2. Mock loginUserSupabase
	asli := loginUserSupabase
	defer func() { loginUserSupabase = asli }()

	loginUserSupabase = func(ctx context.Context, email, password string) (hasilDaftarSupabase, error) {
		if password != "rahasia123" {
			return hasilDaftarSupabase{}, errKredensialUserSalah
		}
		return hasilDaftarSupabase{
			ID:           "uuid-user-1",
			Email:        email,
			Nama:         "Bunda Sari",
			AccessToken:  "jwt-login-123",
			RefreshToken: "ref-login-123",
			TokenType:    "bearer",
			ExpiresIn:    3600,
		}, nil
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", apiLogin)
	mux.HandleFunc("POST /api/auth/login", apiLogin)
	chain := securityHeaders(enableCORS(mux))

	// Password salah -> 401
	reqSalah := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{
		"email": "sari@example.com",
		"password": "salah"
	}`))
	reqSalah.Header.Set("Content-Type", "application/json")
	reqSalah.RemoteAddr = "198.51.100.11:12345"
	recSalah := httptest.NewRecorder()
	chain.ServeHTTP(recSalah, reqSalah)
	if recSalah.Code != http.StatusUnauthorized {
		t.Fatalf("password salah seharusnya 401, dapat %d: %s", recSalah.Code, recSalah.Body.String())
	}

	// Login sukses via /api/login dengan Origin Flutter -> 200 + CORS + access_token
	reqOK := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{
		"email": "Sari@Example.com",
		"password": "rahasia123"
	}`))
	reqOK.Header.Set("Content-Type", "application/json")
	reqOK.Header.Set("Origin", "http://localhost:53644")
	reqOK.RemoteAddr = "198.51.100.11:12345"
	recOK := httptest.NewRecorder()
	chain.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || recOK.Header().Get("Access-Control-Allow-Origin") != "http://localhost:53644" {
		t.Fatalf("/api/login seharusnya 200 + CORS, dapat %d: %s", recOK.Code, recOK.Body.String())
	}
	var parsedOK struct {
		Success bool           `json:"success"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &parsedOK); err != nil {
		t.Fatalf("gagal decode respon login: %v", err)
	}
	if !parsedOK.Success || parsedOK.Data["access_token"] != "jwt-login-123" || parsedOK.Data["id"] != "uuid-user-1" {
		t.Fatalf("data login tidak sesuai: %+v", parsedOK)
	}

	// Alias /api/auth/login -> 200
	reqAlias := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{
		"email": "sari@example.com",
		"password": "rahasia123"
	}`))
	reqAlias.Header.Set("Content-Type", "application/json")
	reqAlias.RemoteAddr = "198.51.100.11:12345"
	recAlias := httptest.NewRecorder()
	chain.ServeHTTP(recAlias, reqAlias)
	if recAlias.Code != http.StatusOK {
		t.Fatalf("/api/auth/login seharusnya 200, dapat %d: %s", recAlias.Code, recAlias.Body.String())
	}
}

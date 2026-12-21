package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"os"
	"strings"
	"time"
)

type permintaanRegister struct {
	Name                 string `json:"name"`
	Nama                 string `json:"nama"`
	FullName             string `json:"full_name"`
	Email                string `json:"email"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
	ConfirmPassword      string `json:"confirm_password"`
	Token                string `json:"token"`
	CaptchaToken         string `json:"captchaToken"`
	CaptchaTokenSnake    string `json:"captcha_token"`
	RecaptchaToken       string `json:"recaptchaToken"`
	GRecaptchaResponse   string `json:"g-recaptcha-response"`
}

func nilaiPertama(daftar ...string) string {
	for _, s := range daftar {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}

type hasilDaftarSupabase struct {
	ID           string
	Email        string
	Nama         string
	AccessToken  string
	RefreshToken string
	TokenType    string
	ExpiresIn    int
}

var (
	errEmailSudahTerdaftar  = errors.New("email sudah terdaftar")
	errKredensialUserSalah  = errors.New("email atau kata sandi salah")
	errEmailBelumKonfirmasi = errors.New("email belum terkonfirmasi")
)

// tukarTokenPasswordSupabase meminta access_token ke Supabase Auth via grant_type=password.
func tukarTokenPasswordSupabase(ctx context.Context, klien *http.Client, baseURL, apiKey, email, password string) (hasilDaftarSupabase, error) {
	tokBody, err := json.Marshal(map[string]string{
		"email":    email,
		"password": password,
	})
	if err != nil {
		return hasilDaftarSupabase{}, err
	}
	reqTok, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/auth/v1/token?grant_type=password", bytes.NewReader(tokBody))
	if err != nil {
		return hasilDaftarSupabase{}, err
	}
	reqTok.Header.Set("Content-Type", "application/json")
	reqTok.Header.Set("apikey", apiKey)

	respTok, err := klien.Do(reqTok)
	if err != nil {
		return hasilDaftarSupabase{}, err
	}
	defer respTok.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(respTok.Body, maksBacaBody))
	if err != nil {
		return hasilDaftarSupabase{}, err
	}

	if respTok.StatusCode < 200 || respTok.StatusCode >= 300 {
		var errResp struct {
			Message   string `json:"message"`
			Msg       string `json:"msg"`
			ErrorDesc string `json:"error_description"`
			Error     string `json:"error"`
			Code      string `json:"error_code"`
		}
		_ = json.Unmarshal(respBytes, &errResp)
		pesan := strings.ToLower(nilaiPertama(errResp.Message, errResp.Msg, errResp.ErrorDesc, errResp.Error, errResp.Code, string(respBytes)))
		if strings.Contains(pesan, "confirm") || errResp.Code == "email_not_confirmed" {
			return hasilDaftarSupabase{}, errEmailBelumKonfirmasi
		}
		if respTok.StatusCode == http.StatusBadRequest || respTok.StatusCode == http.StatusUnauthorized ||
			strings.Contains(pesan, "invalid") {
			return hasilDaftarSupabase{}, errKredensialUserSalah
		}
		return hasilDaftarSupabase{}, fmt.Errorf("supabase token status %d: %s", respTok.StatusCode, string(respBytes))
	}

	var tokResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		User         *struct {
			ID           string         `json:"id"`
			Email        string         `json:"email"`
			UserMetadata map[string]any `json:"user_metadata"`
		} `json:"user"`
	}
	if err := json.Unmarshal(respBytes, &tokResp); err != nil {
		return hasilDaftarSupabase{}, err
	}

	hasil := hasilDaftarSupabase{
		Email:        email,
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		TokenType:    tokResp.TokenType,
		ExpiresIn:    tokResp.ExpiresIn,
	}
	if tokResp.User != nil {
		hasil.ID = strings.TrimSpace(tokResp.User.ID)
		if e := strings.TrimSpace(tokResp.User.Email); e != "" {
			hasil.Email = e
		}
		for _, k := range []string{"name", "full_name", "nama"} {
			if v, ok := tokResp.User.UserMetadata[k].(string); ok && strings.TrimSpace(v) != "" {
				hasil.Nama = strings.TrimSpace(v)
				break
			}
		}
	}
	if hasil.Nama == "" {
		if i := strings.Index(hasil.Email, "@"); i > 0 {
			hasil.Nama = hasil.Email[:i]
		}
	}
	return hasil, nil
}

// daftarUserSupabase membuat akun user baru melalui Supabase Auth REST API.
// Memprioritaskan SUPABASE_SERVICE_KEY (/auth/v1/admin/users) atau SUPABASE_ANON_KEY (/auth/v1/signup).
var daftarUserSupabase = func(ctx context.Context, nama, email, password string) (hasilDaftarSupabase, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("SUPABASE_URL")), "/")
	serviceKey := strings.TrimSpace(os.Getenv("SUPABASE_SERVICE_KEY"))
	anonKey := strings.TrimSpace(os.Getenv("SUPABASE_ANON_KEY"))
	if baseURL == "" || (serviceKey == "" && anonKey == "") {
		return hasilDaftarSupabase{}, errors.New("konfigurasi Supabase untuk registrasi belum lengkap")
	}

	klien := &http.Client{Timeout: 15 * time.Second}
	meta := map[string]any{
		"name":      nama,
		"full_name": nama,
		"nama":      nama,
	}

	var endpoint, apiKey string
	var bodyMap map[string]any
	if serviceKey != "" {
		endpoint = baseURL + "/auth/v1/admin/users"
		apiKey = serviceKey
		bodyMap = map[string]any{
			"email":         email,
			"password":      password,
			"email_confirm": true,
			"user_metadata": meta,
		}
	} else {
		endpoint = baseURL + "/auth/v1/signup"
		apiKey = anonKey
		bodyMap = map[string]any{
			"email":    email,
			"password": password,
			"data":     meta,
		}
	}

	rawBody, err := json.Marshal(bodyMap)
	if err != nil {
		return hasilDaftarSupabase{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return hasilDaftarSupabase{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", apiKey)
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := klien.Do(req)
	if err != nil {
		return hasilDaftarSupabase{}, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maksBacaBody))
	if err != nil {
		return hasilDaftarSupabase{}, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errResp struct {
			Message   string `json:"message"`
			Msg       string `json:"msg"`
			ErrorDesc string `json:"error_description"`
			Code      string `json:"error_code"`
		}
		_ = json.Unmarshal(respBytes, &errResp)
		pesan := strings.ToLower(nilaiPertama(errResp.Message, errResp.Msg, errResp.ErrorDesc, errResp.Code, string(respBytes)))
		if strings.Contains(pesan, "already") || strings.Contains(pesan, "exist") || strings.Contains(pesan, "registered") || errResp.Code == "email_exists" {
			return hasilDaftarSupabase{}, errEmailSudahTerdaftar
		}
		return hasilDaftarSupabase{}, fmt.Errorf("supabase auth status %d: %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		ID          string `json:"id"`
		Email       string `json:"email"`
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
		User        *struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"user"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return hasilDaftarSupabase{}, err
	}

	userID := strings.TrimSpace(parsed.ID)
	userEmail := strings.TrimSpace(parsed.Email)
	if parsed.User != nil {
		if userID == "" {
			userID = strings.TrimSpace(parsed.User.ID)
		}
		if userEmail == "" {
			userEmail = strings.TrimSpace(parsed.User.Email)
		}
	}
	if userEmail == "" {
		userEmail = email
	}
	if userID == "" {
		return hasilDaftarSupabase{}, errors.New("respons registrasi Supabase tidak memuat ID pengguna")
	}

	hasil := hasilDaftarSupabase{
		ID:          userID,
		Email:       userEmail,
		Nama:        nama,
		AccessToken: parsed.AccessToken,
		TokenType:   parsed.TokenType,
		ExpiresIn:   parsed.ExpiresIn,
	}

	// Tukarkan password untuk access_token langsung bila signup lewat endpoint admin.
	if hasil.AccessToken == "" {
		tokenKey := nilaiPertama(anonKey, serviceKey)
		if tokHasil, errTok := tukarTokenPasswordSupabase(ctx, klien, baseURL, tokenKey, email, password); errTok == nil {
			hasil.AccessToken = tokHasil.AccessToken
			hasil.RefreshToken = tokHasil.RefreshToken
			hasil.TokenType = tokHasil.TokenType
			hasil.ExpiresIn = tokHasil.ExpiresIn
		}
	}

	return hasil, nil
}

// loginUserSupabase memverifikasi email & kata sandi pengguna lewat Supabase Auth.
var loginUserSupabase = func(ctx context.Context, email, password string) (hasilDaftarSupabase, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("SUPABASE_URL")), "/")
	apiKey := nilaiPertama(os.Getenv("SUPABASE_ANON_KEY"), os.Getenv("SUPABASE_SERVICE_KEY"))
	if baseURL == "" || apiKey == "" {
		return hasilDaftarSupabase{}, errors.New("konfigurasi Supabase untuk login belum lengkap")
	}
	klien := &http.Client{Timeout: 15 * time.Second}
	return tukarTokenPasswordSupabase(ctx, klien, baseURL, apiKey, email, password)
}

func bangunPayloadAuth(hasil hasilDaftarSupabase, statusUser string, foto *string) map[string]any {
	userObj := map[string]any{
		"id":    hasil.ID,
		"name":  hasil.Nama,
		"email": hasil.Email,
	}
	if statusUser != "" {
		userObj["status"] = statusUser
	}
	if foto != nil {
		userObj["foto_profil"] = foto
	}
	respData := map[string]any{
		"id":    hasil.ID,
		"name":  hasil.Nama,
		"email": hasil.Email,
		"user":  userObj,
	}
	if statusUser != "" {
		respData["status"] = statusUser
	}
	if foto != nil {
		respData["foto_profil"] = foto
	}
	if hasil.AccessToken != "" {
		respData["access_token"] = hasil.AccessToken
		respData["token"] = hasil.AccessToken
		if hasil.RefreshToken != "" {
			respData["refresh_token"] = hasil.RefreshToken
		}
		if hasil.TokenType != "" {
			respData["token_type"] = hasil.TokenType
		}
		if hasil.ExpiresIn > 0 {
			respData["expires_in"] = hasil.ExpiresIn
		}
	}
	return respData
}

// POST /api/register dan POST /api/auth/register
// Mendaftarkan akun pengguna baru ke Supabase Auth dan menyinkronkannya ke public.users.
func apiRegister(w http.ResponseWriter, r *http.Request) {
	if !pembatasRegister.izinkan(ambilIPKlien(r)) {
		kirimPesan(w, http.StatusTooManyRequests, "Terlalu banyak percobaan pendaftaran. Coba lagi dalam beberapa menit.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maksBacaBody)

	var isian permintaanRegister
	if err := bacaJSON(r, &isian); err != nil {
		kirimValidasi(w, "Format data pendaftaran tidak valid", "body", "Pastikan data dikirim dalam format JSON")
		return
	}

	nama := nilaiPertama(isian.Name, isian.Nama, isian.FullName)
	email := strings.ToLower(strings.TrimSpace(isian.Email))
	password := isian.Password
	konfirmasi := isian.PasswordConfirmation
	if konfirmasi == "" {
		konfirmasi = isian.ConfirmPassword
	}

	errs := map[string][]string{}
	if nama == "" {
		errs["name"] = []string{"Nama lengkap wajib diisi"}
	} else if len([]rune(nama)) > 100 {
		errs["name"] = []string{"Nama lengkap maksimal 100 karakter"}
	}

	if email == "" {
		errs["email"] = []string{"Email wajib diisi"}
	} else if addr, err := mail.ParseAddress(email); err != nil || !strings.Contains(addr.Address, ".") || addr.Address != email {
		errs["email"] = []string{"Format email tidak valid"}
	}

	if len([]rune(password)) < 6 {
		errs["password"] = []string{"Kata sandi minimal 6 karakter"}
	}
	if konfirmasi != "" && konfirmasi != password {
		errs["password_confirmation"] = []string{"Konfirmasi kata sandi tidak cocok"}
	}

	if len(errs) > 0 {
		kirimJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"success": false,
			"message": "Data pendaftaran tidak valid",
			"data":    nil,
			"errors":  errs,
		})
		return
	}

	// Jika frontend menyertakan token reCAPTCHA di payload register, verifikasi langsung.
	captchaToken := nilaiPertama(isian.CaptchaToken, isian.CaptchaTokenSnake, isian.RecaptchaToken, isian.GRecaptchaResponse, isian.Token)
	if captchaToken != "" {
		if err := verifyCaptcha(captchaToken); err != nil {
			kirimPesan(w, http.StatusUnprocessableEntity, "Verifikasi CAPTCHA gagal: "+err.Error())
			return
		}
	}

	hasil, err := daftarUserSupabase(r.Context(), nama, email, password)
	if err != nil {
		if errors.Is(err, errEmailSudahTerdaftar) {
			kirimValidasi(w, "Email sudah terdaftar. Silakan masuk menggunakan akun yang ada.", "email", "Email sudah digunakan")
			return
		}
		log.Printf("[Register] Gagal mendaftarkan user %q ke Supabase: %v", email, err)
		kirimPesan(w, http.StatusInternalServerError, "Gagal mendaftarkan akun baru")
		return
	}

	if db != nil {
		if err := pastikanPengguna(r.Context(), pengguna{ID: hasil.ID, Email: hasil.Email, Nama: hasil.Nama}); err != nil {
			log.Printf("[Register] Gagal sinkron ke public.users (%s): %v", hasil.ID, err)
			kirimPesan(w, http.StatusInternalServerError, "Akun dibuat, namun gagal menyiapkan profil pengguna")
			return
		}
	}

	kirimDataPesan(w, http.StatusCreated, "Registrasi berhasil", bangunPayloadAuth(hasil, "", nil))
}

// POST /api/login dan POST /api/auth/login
// Memverifikasi akun user melalui Supabase Auth dan mengembalikan Bearer access_token.
func apiLogin(w http.ResponseWriter, r *http.Request) {
	ip := ambilIPKlien(r)
	if pembatasLogin.terkunci(ip) {
		kirimPesan(w, http.StatusTooManyRequests, "Terlalu banyak percobaan login gagal. Coba lagi dalam beberapa menit.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maksBacaBody)

	var isian struct {
		Email              string `json:"email"`
		Username           string `json:"username"`
		Password           string `json:"password"`
		Token              string `json:"token"`
		CaptchaToken       string `json:"captchaToken"`
		CaptchaTokenSnake  string `json:"captcha_token"`
		RecaptchaToken     string `json:"recaptchaToken"`
		GRecaptchaResponse string `json:"g-recaptcha-response"`
	}
	if err := bacaJSON(r, &isian); err != nil {
		kirimValidasi(w, "Format data login tidak valid", "body", "Pastikan data dikirim dalam format JSON")
		return
	}

	email := strings.ToLower(nilaiPertama(isian.Email, isian.Username))
	password := isian.Password

	errs := map[string][]string{}
	if email == "" {
		errs["email"] = []string{"Email wajib diisi"}
	} else if addr, err := mail.ParseAddress(email); err != nil || !strings.Contains(addr.Address, ".") || addr.Address != email {
		errs["email"] = []string{"Format email tidak valid"}
	}
	if password == "" {
		errs["password"] = []string{"Kata sandi wajib diisi"}
	}
	if len(errs) > 0 {
		kirimJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"success": false,
			"message": "Data login tidak valid",
			"data":    nil,
			"errors":  errs,
		})
		return
	}

	captchaToken := nilaiPertama(isian.CaptchaToken, isian.CaptchaTokenSnake, isian.RecaptchaToken, isian.GRecaptchaResponse, isian.Token)
	if captchaToken != "" {
		if err := verifyCaptcha(captchaToken); err != nil {
			kirimPesan(w, http.StatusUnprocessableEntity, "Verifikasi CAPTCHA gagal: "+err.Error())
			return
		}
	}

	hasil, err := loginUserSupabase(r.Context(), email, password)
	if err != nil {
		if errors.Is(err, errKredensialUserSalah) {
			pembatasLogin.catat(ip)
			kirimPesan(w, http.StatusUnauthorized, "Email atau kata sandi salah")
			return
		}
		if errors.Is(err, errEmailBelumKonfirmasi) {
			kirimPesan(w, http.StatusForbidden, "Email belum terkonfirmasi. Silakan cek kotak masuk email Anda.")
			return
		}
		log.Printf("[Login API] Gagal login user %q: %v", email, err)
		kirimPesan(w, http.StatusInternalServerError, "Gagal memproses login pengguna")
		return
	}

	pembatasLogin.reset(ip)

	statusUser := "aktif"
	var foto *string
	if db != nil && hasil.ID != "" {
		if err := pastikanPengguna(r.Context(), pengguna{ID: hasil.ID, Email: hasil.Email, Nama: hasil.Nama}); err != nil {
			log.Printf("[Login API] Gagal sinkron ke public.users (%s): %v", hasil.ID, err)
		} else {
			var namaDB, statusDB string
			if errScan := db.QueryRow(r.Context(),
				`SELECT COALESCE(nama,''), COALESCE(status,'aktif'), foto_profil
				 FROM public.users WHERE id = $1`, hasil.ID).
				Scan(&namaDB, &statusDB, &foto); errScan == nil {
				if strings.TrimSpace(namaDB) != "" {
					hasil.Nama = strings.TrimSpace(namaDB)
				}
				if strings.TrimSpace(statusDB) != "" {
					statusUser = strings.TrimSpace(statusDB)
				}
			}
		}
	}

	kirimDataPesan(w, http.StatusOK, "Login berhasil", bangunPayloadAuth(hasil, statusUser, foto))
}

// GET /api/me
func apiMe(w http.ResponseWriter, r *http.Request) {
	u, ok := penggunaKonteks(r.Context())
	if !ok {
		kirimPesan(w, http.StatusUnauthorized, "Belum login")
		return
	}

	var nama string
	var status string
	var foto *string
	err := db.QueryRow(r.Context(),
		`SELECT COALESCE(nama,''), COALESCE(status,'aktif'), foto_profil
		 FROM public.users WHERE id = $1`, u.ID).
		Scan(&nama, &status, &foto)
	if err != nil && !tidakAda(err) {
		kirimPesan(w, http.StatusInternalServerError, "Gagal membaca profil")
		return
	}
	if nama == "" {
		nama = u.Nama
	}

	kirimData(w, map[string]any{
		"id":          u.ID,
		"name":        nama,
		"email":       u.Email,
		"status":      status,
		"foto_profil": foto,
	})
}

// PUT /api/me
func apiUpdateMe(w http.ResponseWriter, r *http.Request) {
	u, ok := penggunaKonteks(r.Context())
	if !ok {
		kirimPesan(w, http.StatusUnauthorized, "Belum login")
		return
	}

	var isian struct {
		Name string `json:"name"`
	}
	if err := bacaJSON(r, &isian); err != nil {
		kirimValidasi(w, "Data tidak valid", "name", "Format permintaan salah")
		return
	}
	isian.Name = strings.TrimSpace(isian.Name)
	if isian.Name == "" {
		kirimValidasi(w, "Nama wajib diisi", "name", "Nama tidak boleh kosong")
		return
	}

	if _, err := db.Exec(r.Context(),
		`UPDATE public.users SET nama = $1, updated_at = now() WHERE id = $2`,
		isian.Name, u.ID); err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal menyimpan profil")
		return
	}

	kirimData(w, map[string]any{
		"id":    u.ID,
		"name":  isian.Name,
		"email": u.Email,
	})
}

// POST /api/logout: sesi Supabase diakhiri di sisi aplikasi, server cukup mengakui.
func apiLogout(w http.ResponseWriter, r *http.Request) {
	kirimData(w, nil)
}

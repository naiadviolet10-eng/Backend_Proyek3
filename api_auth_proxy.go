package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// Captcha bawaan Supabase tidak mendukung reCAPTCHA, jadi login, register, dan
// reset password lewat sini: token diperiksa ke Google dulu, baru diteruskan
// ke Supabase Auth REST.

const pesanCaptchaGagal = "Verifikasi keamanan (Captcha) gagal, silakan muat ulang captcha."

const redirectBawaan = "com.example.project3://login-callback"

// POST /api/auth/login
func apiAuthLogin(w http.ResponseWriter, r *http.Request) {
	var isian struct {
		Email        string `json:"email"`
		Password     string `json:"password"`
		CaptchaToken string `json:"captcha_token"`
	}
	if err := bacaJSON(r, &isian); err != nil {
		kirimValidasi(w, "Data tidak valid", "email", "Format permintaan salah")
		return
	}
	if !lolosCaptcha(w, r, isian.CaptchaToken) {
		return
	}
	teruskanKeSupabase(w, r, "/auth/v1/token?grant_type=password", map[string]any{
		"email":    strings.TrimSpace(isian.Email),
		"password": isian.Password,
	})
}

// POST /api/auth/register
func apiAuthRegister(w http.ResponseWriter, r *http.Request) {
	var isian struct {
		Name         string `json:"name"`
		Email        string `json:"email"`
		Password     string `json:"password"`
		CaptchaToken string `json:"captcha_token"`
		RedirectTo   string `json:"redirect_to"`
	}
	if err := bacaJSON(r, &isian); err != nil {
		kirimValidasi(w, "Data tidak valid", "email", "Format permintaan salah")
		return
	}
	redirect := strings.TrimSpace(isian.RedirectTo)
	if redirect != "" && !redirectDiizinkan(redirect) {
		kirimValidasi(w, "Alamat redirect tidak diizinkan", "redirect_to", "Tidak terdaftar")
		return
	}
	if !lolosCaptcha(w, r, isian.CaptchaToken) {
		return
	}
	jalur := "/auth/v1/signup"
	if redirect != "" {
		jalur += "?redirect_to=" + url.QueryEscape(redirect)
	}
	teruskanKeSupabase(w, r, jalur, map[string]any{
		"email":    strings.TrimSpace(isian.Email),
		"password": isian.Password,
		"data":     map[string]any{"name": strings.TrimSpace(isian.Name)},
	})
}

// POST /api/auth/recover
func apiAuthRecover(w http.ResponseWriter, r *http.Request) {
	var isian struct {
		Email        string `json:"email"`
		CaptchaToken string `json:"captcha_token"`
	}
	if err := bacaJSON(r, &isian); err != nil {
		kirimValidasi(w, "Data tidak valid", "email", "Format permintaan salah")
		return
	}
	if !lolosCaptcha(w, r, isian.CaptchaToken) {
		return
	}
	teruskanKeSupabase(w, r, "/auth/v1/recover", map[string]any{
		"email": strings.TrimSpace(isian.Email),
	})
}

func lolosCaptcha(w http.ResponseWriter, r *http.Request, token string) bool {
	err := verifikasiRecaptcha(r.Context(), token, ipKlien(r))
	if err == nil {
		return true
	}
	if errors.Is(err, errCaptcha) {
		kirimPesan(w, http.StatusBadRequest, pesanCaptchaGagal)
	} else {
		log.Printf("verifikasi reCAPTCHA: %v", err)
		kirimPesan(w, http.StatusBadGateway, "Layanan verifikasi captcha tidak tersedia")
	}
	return false
}

func redirectDiizinkan(redirect string) bool {
	daftar := os.Getenv("AUTH_REDIRECT_ALLOWLIST")
	if strings.TrimSpace(daftar) == "" {
		daftar = redirectBawaan
	}
	for _, d := range strings.Split(daftar, ",") {
		if strings.TrimSpace(d) == redirect {
			return true
		}
	}
	return false
}

// teruskanKeSupabase mengirim body ke Supabase Auth lalu membalas klien dengan
// isi respons di field data (sukses) atau pesan error Supabase (gagal).
func teruskanKeSupabase(w http.ResponseWriter, r *http.Request, jalur string, body any) {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("SUPABASE_URL")), "/")
	anonKey := strings.TrimSpace(os.Getenv("SUPABASE_ANON_KEY"))
	if base == "" || anonKey == "" {
		log.Print("SUPABASE_URL atau SUPABASE_ANON_KEY belum diatur")
		kirimPesan(w, http.StatusInternalServerError, "Konfigurasi server belum lengkap")
		return
	}

	isi, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base+jalur, bytes.NewReader(isi))
	if err != nil {
		kirimPesan(w, http.StatusInternalServerError, "Gagal menyiapkan permintaan")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", anonKey)
	if ip := ipKlien(r); ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}

	res, err := klienLuar.Do(req)
	if err != nil {
		log.Printf("supabase auth %s: %v", jalur, err)
		kirimPesan(w, http.StatusBadGateway, "Layanan autentikasi tidak dapat dihubungi")
		return
	}
	defer res.Body.Close()
	mentah, _ := io.ReadAll(io.LimitReader(res.Body, maksBacaBody))

	if res.StatusCode >= 300 {
		var e struct {
			Msg              string `json:"msg"`
			Message          string `json:"message"`
			ErrorDescription string `json:"error_description"`
		}
		_ = json.Unmarshal(mentah, &e)
		pesan := e.Msg
		if pesan == "" {
			pesan = e.ErrorDescription
		}
		if pesan == "" {
			pesan = e.Message
		}
		if pesan == "" {
			pesan = "Autentikasi gagal"
		}
		kirimPesan(w, res.StatusCode, pesan)
		return
	}

	var data any
	if len(bytes.TrimSpace(mentah)) > 0 {
		if err := json.Unmarshal(mentah, &data); err != nil {
			kirimPesan(w, http.StatusBadGateway, "Respons autentikasi tidak valid")
			return
		}
	}
	kirimData(w, data)
}

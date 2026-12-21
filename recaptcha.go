package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// recaptchaVerifyURL berupa variabel supaya test bisa mengarahkannya ke httptest.
var recaptchaVerifyURL = "https://www.google.com/recaptcha/api/siteverify"

var errCaptcha = errors.New("captcha tidak valid")

var klienLuar = &http.Client{Timeout: 10 * time.Second}

// verifikasiRecaptcha memeriksa token reCAPTCHA v2 ke Google. Mengembalikan
// errCaptcha bila token kosong atau ditolak, error lain bila konfigurasi atau
// jaringan bermasalah.
func verifikasiRecaptcha(ctx context.Context, token, remoteIP string) error {
	secret := strings.TrimSpace(os.Getenv("RECAPTCHA_SECRET_KEY"))
	if secret == "" {
		return errors.New("RECAPTCHA_SECRET_KEY belum diatur")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errCaptcha
	}

	form := url.Values{"secret": {secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, recaptchaVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := klienLuar.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	var hasil struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maksBacaBody)).Decode(&hasil); err != nil {
		return err
	}
	if !hasil.Success {
		return errCaptcha
	}
	return nil
}

// ipKlien mengambil IP asli pemanggil; X-Forwarded-For dipakai bila ada proxy.
func ipKlien(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return strings.Trim(host, "[]")
}

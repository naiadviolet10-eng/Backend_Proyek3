package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const recaptchaVerifyURL = "https://www.google.com/recaptcha/api/siteverify"

type captchaResponse struct {
	Success     bool     `json:"success"`
	ChallengeTS string   `json:"challenge_ts"`
	Hostname    string   `json:"hostname"`
	ErrorCodes  []string `json:"error-codes"`
}

// verifyCaptcha memverifikasi token Google reCAPTCHA v2.
func verifyCaptcha(token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("token CAPTCHA kosong")
	}

	secretKey := strings.TrimSpace(os.Getenv("RECAPTCHA_SECRET_KEY"))
	if secretKey == "" {
		return errors.New("RECAPTCHA_SECRET_KEY belum diatur")
	}

	form := url.Values{}
	form.Set("secret", secretKey)
	form.Set("response", token)

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		recaptchaVerifyURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return errors.New("gagal menghubungi server Google CAPTCHA")
	}

	var result captchaResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}

	if !result.Success {
		return errors.New("verifikasi Google CAPTCHA tidak berhasil")
	}

	return nil
}

// verifyCaptchaHandler menangani endpoint POST /api/auth/verify-captcha untuk frontend React.
func verifyCaptchaHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	r.Body = http.MaxBytesReader(w, r.Body, maksBacaBody)

	var request struct {
		Token              string `json:"token"`
		CaptchaToken       string `json:"captchaToken"`
		RecaptchaToken     string `json:"recaptchaToken"`
		GRecaptchaResponse string `json:"g-recaptcha-response"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"message": "Request tidak valid",
		})
		return
	}

	token := strings.TrimSpace(request.Token)
	if token == "" {
		token = strings.TrimSpace(request.CaptchaToken)
	}
	if token == "" {
		token = strings.TrimSpace(request.RecaptchaToken)
	}
	if token == "" {
		token = strings.TrimSpace(request.GRecaptchaResponse)
	}

	if err := verifyCaptcha(token); err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": true,
		"message": "CAPTCHA berhasil diverifikasi",
	})
}
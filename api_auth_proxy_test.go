package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// siapkanAuthProxy memasang server palsu untuk Google dan Supabase.
func siapkanAuthProxy(t *testing.T, captchaOK bool, supabase http.HandlerFunc) *int {
	t.Helper()
	panggilan := 0
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("secret") != "rahasia" {
			t.Errorf("secret tidak dikirim")
		}
		json.NewEncoder(w).Encode(map[string]any{"success": captchaOK})
	}))
	sb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panggilan++
		if r.Header.Get("apikey") != "anon" {
			t.Errorf("apikey tidak dikirim")
		}
		supabase(w, r)
	}))
	t.Cleanup(google.Close)
	t.Cleanup(sb.Close)

	asli := recaptchaVerifyURL
	recaptchaVerifyURL = google.URL
	t.Cleanup(func() { recaptchaVerifyURL = asli })
	t.Setenv("RECAPTCHA_SECRET_KEY", "rahasia")
	t.Setenv("SUPABASE_URL", sb.URL)
	t.Setenv("SUPABASE_ANON_KEY", "anon")
	return &panggilan
}

func kirimAuth(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return rec
}

func TestAuthLoginCaptchaKosongDitolak(t *testing.T) {
	n := siapkanAuthProxy(t, true, func(w http.ResponseWriter, r *http.Request) {})
	rec := kirimAuth(apiAuthLogin, `{"email":"a@b.c","password":"x"}`)
	if rec.Code != http.StatusBadRequest || *n != 0 {
		t.Fatalf("status %d, panggilan supabase %d", rec.Code, *n)
	}
}

func TestAuthLoginCaptchaDitolakGoogle(t *testing.T) {
	n := siapkanAuthProxy(t, false, func(w http.ResponseWriter, r *http.Request) {})
	rec := kirimAuth(apiAuthLogin, `{"email":"a@b.c","password":"x","captcha_token":"palsu"}`)
	if rec.Code != http.StatusBadRequest || *n != 0 {
		t.Fatalf("status %d, panggilan supabase %d", rec.Code, *n)
	}
}

func TestAuthLoginSukses(t *testing.T) {
	siapkanAuthProxy(t, true, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/token" || r.URL.Query().Get("grant_type") != "password" {
			t.Errorf("jalur salah: %s", r.URL)
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"email":"a@b.c"`) {
			t.Errorf("body salah: %s", b)
		}
		w.Write([]byte(`{"access_token":"at","refresh_token":"rt"}`))
	})
	rec := kirimAuth(apiAuthLogin, `{"email":" a@b.c ","password":"x","captcha_token":"ok"}`)
	var isi struct {
		Data map[string]any `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &isi)
	if rec.Code != 200 || isi.Data["access_token"] != "at" {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}

func TestAuthLoginErrorSupabaseDiteruskan(t *testing.T) {
	siapkanAuthProxy(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid login credentials"}`))
	})
	rec := kirimAuth(apiAuthLogin, `{"email":"a@b.c","password":"x","captcha_token":"ok"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Invalid login credentials") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}

func TestAuthRegisterRedirectDitolak(t *testing.T) {
	n := siapkanAuthProxy(t, true, func(w http.ResponseWriter, r *http.Request) {})
	rec := kirimAuth(apiAuthRegister, `{"email":"a@b.c","password":"x","captcha_token":"ok","redirect_to":"https://jahat.example"}`)
	if rec.Code != http.StatusUnprocessableEntity || *n != 0 {
		t.Fatalf("status %d, panggilan %d", rec.Code, *n)
	}
}

func TestAuthRegisterDanRecover(t *testing.T) {
	siapkanAuthProxy(t, true, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/signup":
			if r.URL.Query().Get("redirect_to") != redirectBawaan {
				t.Errorf("redirect_to hilang")
			}
			w.Write([]byte(`{"id":"u1"}`))
		case "/auth/v1/recover":
			w.Write([]byte(`{}`))
		default:
			t.Errorf("jalur tak terduga %s", r.URL.Path)
		}
	})
	if rec := kirimAuth(apiAuthRegister, `{"name":"A","email":"a@b.c","password":"x","captcha_token":"ok","redirect_to":"`+redirectBawaan+`"}`); rec.Code != 200 {
		t.Fatalf("register %d %s", rec.Code, rec.Body)
	}
	if rec := kirimAuth(apiAuthRecover, `{"email":"a@b.c","captcha_token":"ok"}`); rec.Code != 200 {
		t.Fatalf("recover %d %s", rec.Code, rec.Body)
	}
}

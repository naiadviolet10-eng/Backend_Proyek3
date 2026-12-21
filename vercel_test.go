package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDaftarkanAPITidakDuplikat(t *testing.T) {
	lama := http.DefaultServeMux
	http.DefaultServeMux = http.NewServeMux()
	t.Cleanup(func() { http.DefaultServeMux = lama })

	daftarkanAPI()
}

func TestEmbeddedAssetsDanTemplate(t *testing.T) {
	entries, err := fs.ReadDir(embeddedAssets, "templates")
	if err != nil || len(entries) == 0 {
		t.Fatalf("gagal membaca embedded templates: err=%v count=%d", err, len(entries))
	}

	h := staticFileHandler()
	for _, p := range []string{"/css/dashboard.css", "/img/logo_dapur_cerdas.png"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Fatalf("static asset %s gagal disajikan: status=%d len=%d", p, rec.Code, rec.Body.Len())
		}
	}

	// Pastikan template dasar (tanpa FuncMap custom) dapat diparse dari embed.FS.
	for _, nama := range []string{"login.html", "dashboard.html", "profil.html", "monitoring.html"} {
		if _, err := parseTemplate(nama, nil); err != nil {
			t.Fatalf("gagal parse embedded template %s: %v", nama, err)
		}
	}
	for _, nama := range []string{"detail_menu.html", "detail_resep.html", "form_menu.html", "form_resep.html", "menu.html"} {
		if _, err := parseTemplate(nama, funcsResep); err != nil {
			t.Fatalf("gagal parse embedded template %s: %v", nama, err)
		}
	}
}

func TestAPICronAuth(t *testing.T) {
	t.Setenv("CRON_SECRET", "")
	rec := httptest.NewRecorder()
	apiCronHapusKadaluarsa(rec, httptest.NewRequest(http.MethodGet, "/api/cron/hapus-kadaluarsa", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status saat CRON_SECRET kosong seharusnya 503, dapat %d", rec.Code)
	}

	t.Setenv("CRON_SECRET", "rahasia-cron-123")
	reqWrong := httptest.NewRequest(http.MethodGet, "/api/cron/hapus-kadaluarsa", nil)
	reqWrong.Header.Set("Authorization", "Bearer salah")
	recWrong := httptest.NewRecorder()
	apiCronHapusKadaluarsa(recWrong, reqWrong)
	if recWrong.Code != http.StatusUnauthorized || !strings.Contains(recWrong.Body.String(), "Unauthorized") {
		t.Fatalf("status saat token salah seharusnya 401, dapat %d (%s)", recWrong.Code, recWrong.Body.String())
	}
}

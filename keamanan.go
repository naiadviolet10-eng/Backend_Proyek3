package main

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// =====================================================================
// HEADER KEAMANAN, DETEKSI HTTPS, & PROTEKSI CSRF ADMIN
// =====================================================================

// apakahHTTPS memeriksa apakah request berjalan melalui HTTPS (langsung atau via proxy).
func apakahHTTPS(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("COOKIE_SECURE")), "true") {
		return true
	}
	for _, k := range []string{"APP_URL", "BASE_URL"} {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(os.Getenv(k))), "https://") {
			return true
		}
	}
	if r != nil {
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			return true
		}
	}
	return false
}

// hostDiizinkanAdmin membandingkan host origin/referer dengan host request atau APP_URL/BASE_URL.
func hostDiizinkanAdmin(r *http.Request, host string) bool {
	if host == "" {
		return false
	}
	if r != nil && r.Host != "" && strings.EqualFold(host, r.Host) {
		return true
	}
	for _, k := range []string{"APP_URL", "BASE_URL"} {
		raw := strings.TrimSpace(os.Getenv(k))
		if raw == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil && u.Host != "" && strings.EqualFold(host, u.Host) {
			return true
		}
	}
	return false
}

// cekAsalPermintaanAdmin melindungi form POST/PUT/DELETE/PATCH pada web admin
// dari serangan CSRF lintas situs menggunakan header Sec-Fetch-Site dan Origin/Referer.
func cekAsalPermintaanAdmin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}

	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs != "" {
		if sfs == "cross-site" {
			return false
		}
		if sfs == "same-origin" || sfs == "none" {
			return true
		}
	}

	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		u, err := url.Parse(origin)
		if err != nil {
			return false
		}
		return hostDiizinkanAdmin(r, u.Host)
	}

	if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		u, err := url.Parse(ref)
		if err != nil {
			return false
		}
		return hostDiizinkanAdmin(r, u.Host)
	}

	return true
}

// securityHeaders menambahkan header keamanan standar ke seluruh respons HTTP
// serta menerapkan proteksi CSRF lintas-origin untuk endpoint admin panel.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")

		if !cekAsalPermintaanAdmin(r) {
			log.Printf("KEAMANAN: permintaan lintas origin ditolak (%s %s dari Origin=%q Sec-Fetch-Site=%q)",
				r.Method, r.URL.Path, r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site"))
			http.Error(w, "Permintaan tidak diizinkan (verifikasi origin gagal)", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// =====================================================================
// RATE LIMITER IN-MEMORY (LOGIN & AI)
// =====================================================================

// pembatasLaju membatasi jumlah permintaan dalam jendela waktu geser per kunci.
type pembatasLaju struct {
	mu      sync.Mutex
	batas   int
	jendela time.Duration
	riwayat map[string][]time.Time
}

func baruPembatasLaju(batas int, jendela time.Duration) *pembatasLaju {
	return &pembatasLaju{
		batas:   batas,
		jendela: jendela,
		riwayat: make(map[string][]time.Time),
	}
}

func (p *pembatasLaju) bersihkan(kunci string, sekarang time.Time) []time.Time {
	batasWaktu := sekarang.Add(-p.jendela)
	lama := p.riwayat[kunci]
	aktif := lama[:0]
	for _, t := range lama {
		if t.After(batasWaktu) {
			aktif = append(aktif, t)
		}
	}
	if len(aktif) == 0 {
		delete(p.riwayat, kunci)
		return nil
	}
	p.riwayat[kunci] = aktif

	// Pangkas entri lama bila peta mulai membesar.
	if len(p.riwayat) > 500 {
		for k, daftar := range p.riwayat {
			if len(daftar) == 0 || !daftar[len(daftar)-1].After(batasWaktu) {
				delete(p.riwayat, k)
			}
		}
	}
	return aktif
}

// terkunci mengembalikan true bila kunci sudah mencapai batas permintaan.
func (p *pembatasLaju) terkunci(kunci string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	aktif := p.bersihkan(kunci, time.Now())
	return len(aktif) >= p.batas
}

// catat menambahkan satu kejadian ke riwayat kunci.
func (p *pembatasLaju) catat(kunci string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	sekarang := time.Now()
	aktif := p.bersihkan(kunci, sekarang)
	p.riwayat[kunci] = append(aktif, sekarang)
}

// reset menghapus riwayat untuk kunci tertentu (dipakai setelah login berhasil).
func (p *pembatasLaju) reset(kunci string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.riwayat, kunci)
}

// izinkan memeriksa batas sekaligus mencatat kejadian bila masih diizinkan.
func (p *pembatasLaju) izinkan(kunci string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	sekarang := time.Now()
	aktif := p.bersihkan(kunci, sekarang)
	if len(aktif) >= p.batas {
		return false
	}
	p.riwayat[kunci] = append(aktif, sekarang)
	return true
}

var (
	// Maksimal 10 percobaan login gagal per IP dalam 5 menit.
	pembatasLogin = baruPembatasLaju(10, 5*time.Minute)
	// Maksimal 20 percobaan registrasi per IP dalam 5 menit.
	pembatasRegister = baruPembatasLaju(20, 5*time.Minute)
	// Maksimal 30 generasi resep AI per user/IP dalam 1 menit agar tidak mengganggu demo/pemakaian normal.
	pembatasAI = baruPembatasLaju(30, time.Minute)
)

// kunciRateLimitAI menyusun kunci rate limiter per user (cadangan IP bila userID kosong).
func kunciRateLimitAI(r *http.Request, userID string) string {
	if strings.TrimSpace(userID) != "" {
		return "user:" + userID
	}
	return "ip:" + ambilIPKlien(r)
}

// ambilIPKlien mengekstrak alamat IP klien dari header proxy atau RemoteAddr.
func ambilIPKlien(r *http.Request) string {
	if r == nil {
		return "unknown"
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		bagian := strings.Split(xff, ",")
		if ip := strings.TrimSpace(bagian[0]); ip != "" {
			return ip
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

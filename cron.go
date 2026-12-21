package main

import (
	"crypto/subtle"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Jalankan cron job untuk hapus bahan kadaluarsa setiap hari jam 3 pagi
func jalankanCronJob() {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()

	// Jalankan pertama kali saat startup
	go func() {
		log.Println("Menjalankan cron job: hapus bahan kadaluarsa...")
		if err := hapusBahanKadaluarsa(); err != nil {
			log.Printf("Error cron job: %v\n", err)
		} else {
			log.Println("Cron job selesai")
		}
	}()

	// Lalu jalankan setiap 24 jam
	for range ticker.C {
		log.Println("Menjalankan cron job: hapus bahan kadaluarsa...")
		if err := hapusBahanKadaluarsa(); err != nil {
			log.Printf("Error cron job: %v\n", err)
		} else {
			log.Println("Cron job selesai")
		}
	}
}

// GET /api/cron/hapus-kadaluarsa (dipanggil oleh Vercel Cron Jobs).
// Wajib menyertakan header Authorization: Bearer <CRON_SECRET>.
func apiCronHapusKadaluarsa(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(os.Getenv("CRON_SECRET"))
	if secret == "" {
		kirimPesan(w, http.StatusServiceUnavailable, "CRON_SECRET belum dikonfigurasi")
		return
	}
	expected := "Bearer " + secret
	actual := r.Header.Get("Authorization")
	if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
		kirimPesan(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	log.Println("Menjalankan cron job HTTP: hapus bahan kadaluarsa...")
	if err := hapusBahanKadaluarsa(); err != nil {
		log.Printf("Error cron job HTTP: %v\n", err)
		kirimPesan(w, http.StatusInternalServerError, "Gagal menjalankan cron job")
		return
	}
	log.Println("Cron job HTTP selesai")
	kirimJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Cron job selesai"})
}

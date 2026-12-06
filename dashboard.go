package main

import (
	"fmt"
	"html/template"
	"log"
	"net/http"
	"time"
)

func dashboardPage(w http.ResponseWriter, r *http.Request) {

	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		log.Printf("ERROR zona waktu dashboard: %v", err)
		http.Error(w, "Terjadi kesalahan konfigurasi waktu server", http.StatusInternalServerError)
		return
	}

	now := time.Now().In(loc)

	bulanIndonesia := map[time.Month]string{
		time.January:   "Januari",
		time.February:  "Februari",
		time.March:     "Maret",
		time.April:     "April",
		time.May:       "Mei",
		time.June:      "Juni",
		time.July:      "Juli",
		time.August:    "Agustus",
		time.September: "September",
		time.October:   "Oktober",
		time.November:  "November",
		time.December:  "Desember",
	}

	sess, _ := store.Get(r, "session")
	adminUser, _ := sess.Values["username"].(string)
	info := ambilInfoAdmin(r.Context(), adminUser)

	data := struct {
		AdminNama    string
		AdminInisial string
		AdminAdaFoto bool
		AdminFotoVer int64
		Tanggal      string
		Waktu        string
		Ringkasan
	}{
		AdminNama:    info.Nama,
		AdminInisial: info.Inisial,
		AdminAdaFoto: info.AdaFoto,
		AdminFotoVer: info.FotoVer,
		Tanggal:      fmt.Sprintf("%02d %s %d", now.Day(), bulanIndonesia[now.Month()], now.Year()),
		Waktu:        now.Format("15:04:05"),
		Ringkasan:    dbRingkasan(r.Context()),
	}

	tmpl, err := template.ParseFiles("templates/dashboard.html")
	if err != nil {
		log.Printf("ERROR template dashboard: %v", err)
		http.Error(w, "Halaman dashboard sedang tidak tersedia", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("ERROR execute dashboard: %v", err)
		http.Error(w, "Gagal menampilkan halaman dashboard", http.StatusInternalServerError)
	}
}

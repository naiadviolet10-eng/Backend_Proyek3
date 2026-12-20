
package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/sessions"
	_ "github.com/joho/godotenv/autoload"
	"golang.org/x/crypto/bcrypt"
)

// Kalau SESSION_KEY belum diset di terminal, pakai kunci sementara ini
// supaya session tetap bisa tersimpan (untuk belajar/testing saja).
func ambilSessionKey() []byte {
	key := os.Getenv("SESSION_KEY")
	if key == "" {
		log.Print("PERINGATAN: SESSION_KEY kosong, memakai kunci sementara")
		key = "kunci-sementara-dapur-cerdas-1234567890"
	}
	return []byte(key)
}

var store = sessions.NewCookieStore(ambilSessionKey())

func init() {
	store.Options = &sessions.Options{
		Path:     "/",
		MaxAge:   60 * 60 * 3,
		HttpOnly: true,
		Secure:   apakahHTTPS(nil),
		SameSite: http.SameSiteLaxMode,
	}
}

// simpanSesiCookie menyalin opsi sesi dan otomatis mengaktifkan flag Secure saat HTTPS.
func simpanSesiCookie(w http.ResponseWriter, r *http.Request, sess *sessions.Session) error {
	opsi := *store.Options
	opsi.Secure = apakahHTTPS(r)
	sess.Options = &opsi
	return sess.Save(r, w)
}

// renderLogin menampilkan halaman login admin beserta SiteKey reCAPTCHA bila dikonfigurasi.
func renderLogin(w http.ResponseWriter, tmpl *template.Template, status int, pesanError, email string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status != 0 && status != http.StatusOK {
		w.WriteHeader(status)
	}
	data := map[string]string{
		"Error":   pesanError,
		"Email":   email,
		"SiteKey": strings.TrimSpace(os.Getenv("RECAPTCHA_SITE_KEY")),
	}
	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("ERROR execute template login: %v", err)
	}
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/login.html")
	if err != nil {
		log.Printf("ERROR template login: %v", err)
		http.Error(w, "Halaman login sedang tidak tersedia", http.StatusInternalServerError)
		return
	}

	if r.Method == http.MethodGet {
		renderLogin(w, tmpl, http.StatusOK, "", "")
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodGet+", "+http.MethodPost)
		http.Error(w, "Method tidak diizinkan", http.StatusMethodNotAllowed)
		return
	}

	// Batasi ukuran form agar endpoint login tidak menerima body tanpa batas.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Form login tidak valid atau terlalu besar", http.StatusBadRequest)
		return
	}

	ip := ambilIPKlien(r)

	// Pemeriksaan rate limiting.
	if pembatasLogin.terkunci(ip) {
		log.Printf("KEAMANAN: login dibatasi (rate limit) untuk IP %s", ip)
		renderLogin(w, tmpl, http.StatusTooManyRequests, "Terlalu banyak percobaan login gagal. Coba lagi dalam beberapa menit.", "")
		return
	}

	// Spasi di awal/akhir dibuang, huruf besar/kecil username diabaikan.
	username := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	password := r.FormValue("password")

	if username == "" || password == "" {
		renderLogin(w, tmpl, http.StatusBadRequest, "Username dan password wajib diisi", username)
		return
	}

	// ==================================================
	// GOOGLE RECAPTCHA V2 CHECKBOX (AKTIF SAAT SITE_KEY & SECRET_KEY TERISI)
	// ==================================================
	siteKey := strings.TrimSpace(os.Getenv("RECAPTCHA_SITE_KEY"))
	secretKey := strings.TrimSpace(os.Getenv("RECAPTCHA_SECRET_KEY"))
	captchaToken := strings.TrimSpace(r.FormValue("g-recaptcha-response"))
	if captchaToken == "" {
		captchaToken = strings.TrimSpace(r.FormValue("captchaToken"))
	}

	if (siteKey != "" && secretKey != "") || captchaToken != "" {
		if err := verifyCaptcha(captchaToken); err != nil {
			log.Printf("CAPTCHA GAGAL | IP: %s | Error: %v", ip, err)
			renderLogin(w, tmpl, http.StatusBadRequest, "Verifikasi CAPTCHA gagal atau kedaluwarsa. Silakan centang CAPTCHA kembali.", username)
			return
		}
		log.Printf("CAPTCHA BERHASIL | IP: %s", ip)
	}

	// ==================================================
	// VERIFIKASI KREDENSIAL ADMIN
	// ==================================================

	var passwordHash string

	err = db.QueryRow(r.Context(), `
		SELECT password_hash
		FROM public.admin_users
		WHERE LOWER(username) = $1
	`, username).Scan(&passwordHash)

	if err != nil || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		pembatasLogin.catat(ip)
		log.Printf("LOGIN GAGAL | User: %q | IP: %s", username, ip)
		renderLogin(w, tmpl, http.StatusUnauthorized, "Username atau password salah", username)
		return
	}

	// Login berhasil, reset penghitung percobaan gagal.
	pembatasLogin.reset(ip)

	// Membuat session admin.
	sess, _ := store.Get(r, "session")
	sess.Values["username"] = username

	if err := simpanSesiCookie(w, r, sess); err != nil {
		log.Printf("GAGAL MENYIMPAN SESSION: %v", err)
		http.Error(w, "Gagal menyimpan sesi login", http.StatusInternalServerError)
		return
	}

	log.Printf("LOGIN BERHASIL | User: %s | IP: %s", username, ip)

	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func logoutHandler(w http.ResponseWriter, r *http.Request) {
	sess, _ := store.Get(r, "session")

	opsi := *store.Options
	opsi.MaxAge = -1
	opsi.Secure = apakahHTTPS(r)

	sess.Options = &opsi
	_ = sess.Save(r, w)

	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

type kunciKonteksAdmin string

const konteksAdmin kunciKonteksAdmin = "admin_username"

// adminDariRequest mengambil username admin yang sedang login dari context atau cookie sesi.
func adminDariRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	if u, ok := r.Context().Value(konteksAdmin).(string); ok && strings.TrimSpace(u) != "" {
		return strings.ToLower(strings.TrimSpace(u))
	}
	sess, err := store.Get(r, "session")
	if err != nil {
		return ""
	}
	if u, ok := sess.Values["username"].(string); ok {
		return strings.ToLower(strings.TrimSpace(u))
	}
	return ""
}

// pesanKonfirmasiAdmin melampirkan kredensial pelaku (@username) dan waktu WIB
// pada pesan notifikasi sukses di halaman admin.
func pesanKonfirmasiAdmin(r *http.Request, pesan string) string {
	pelaku := adminDariRequest(r)
	waktu := formatWaktuWIB(time.Now())
	if pelaku != "" {
		return fmt.Sprintf("%s (oleh @%s · %s)", pesan, pelaku, waktu)
	}
	return fmt.Sprintf("%s (%s)", pesan, waktu)
}

// setFlashSukses menyimpan notifikasi sukses sekali-pakai di cookie sesi admin.
func setFlashSukses(w http.ResponseWriter, r *http.Request, pesan string) {
	if r == nil || strings.TrimSpace(pesan) == "" {
		return
	}
	sess, _ := store.Get(r, "session")
	sess.AddFlash(pesan, "sukses")
	if err := simpanSesiCookie(w, r, sess); err != nil {
		log.Printf("Gagal menyimpan notifikasi sesi: %v", err)
	}
}

// ambilFlashSukses mengambil dan menghapus notifikasi sukses dari sesi admin.
func ambilFlashSukses(w http.ResponseWriter, r *http.Request) string {
	if r == nil {
		return ""
	}
	sess, err := store.Get(r, "session")
	if err != nil {
		return ""
	}
	flashes := sess.Flashes("sukses")
	if len(flashes) == 0 {
		return ""
	}
	_ = simpanSesiCookie(w, r, sess)
	if msg, ok := flashes[len(flashes)-1].(string); ok {
		return msg
	}
	return ""
}

// Halaman yang dibungkus fungsi ini wajib login dan terverifikasi pada public.admin_users.
func requireLogin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, _ := store.Get(r, "session")
		rawUser, _ := sess.Values["username"].(string)
		username := strings.ToLower(strings.TrimSpace(rawUser))
		if username == "" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		if db != nil {
			var ada int
			err := db.QueryRow(r.Context(), `
				SELECT 1 FROM public.admin_users WHERE LOWER(username) = $1 LIMIT 1
			`, username).Scan(&ada)
			if err != nil {
				opsi := *store.Options
				opsi.MaxAge = -1
				opsi.Secure = apakahHTTPS(r)
				sess.Options = &opsi
				_ = sess.Save(r, w)
				http.Redirect(w, r, "/login", http.StatusSeeOther)
				return
			}
		}

		ctx := context.WithValue(r.Context(), konteksAdmin, username)
		next(w, r.WithContext(ctx))
	}
}

type infoAdmin struct {
	Username  string
	Nama      string
	Inisial   string
	AdaFoto   bool
	FotoVer   int64
	Peran     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type dataProfil struct {
	Username       string
	Nama           string
	Inisial        string
	AdaFoto        bool
	FotoVer        int64
	Peran          string
	TerdaftarSejak string
	TerakhirDiubah string
	Sukses         string
	Error          string
}

func validasiUsernameAdmin(u string) bool {
	if len(u) < 3 || len(u) > 40 {
		return false
	}

	for _, r := range u {
		isLower := r >= 'a' && r <= 'z'
		isDigit := r >= '0' && r <= '9'

		if !isLower && !isDigit && r != '.' && r != '_' && r != '-' {
			return false
		}
	}

	return true
}

func ambilInfoAdmin(ctx context.Context, username string) infoAdmin {
	nama := "Admin"

	if strings.TrimSpace(username) != "" {
		nama = username
	}

	info := infoAdmin{
		Username: username,
		Nama:     nama,
		Inisial:  inisialNama(nama),
		Peran:    "Administrator",
	}

	if db == nil || strings.TrimSpace(username) == "" {
		return info
	}

	var dbNama, dbUser, dbRole string
	var adaFoto bool
	var createdAt, updatedAt time.Time

	err := db.QueryRow(ctx, `
		SELECT COALESCE(NULLIF(BTRIM(nama),''), username),
		       username,
		       COALESCE(NULLIF(BTRIM(role),''), 'admin'),
		       (foto_data IS NOT NULL AND octet_length(foto_data) > 0 AND COALESCE(foto_content_type,'') <> ''),
		       created_at,
		       updated_at
		FROM public.admin_users
		WHERE LOWER(username) = $1
	`, strings.ToLower(username)).Scan(
		&dbNama,
		&dbUser,
		&dbRole,
		&adaFoto,
		&createdAt,
		&updatedAt,
	)

	if err != nil {
		return info
	}

	if dbUser != "" {
		info.Username = dbUser
	}

	if dbNama != "" {
		info.Nama = dbNama
	}

	info.Inisial = inisialNama(info.Nama)

	if strings.EqualFold(dbRole, "admin") {
		info.Peran = "Administrator"
	} else if dbRole != "" {
		info.Peran = strings.ToUpper(dbRole[:1]) + dbRole[1:]
	}

	info.AdaFoto = adaFoto
	info.CreatedAt = createdAt
	info.UpdatedAt = updatedAt

	if !updatedAt.IsZero() {
		info.FotoVer = updatedAt.Unix()
	}

	return info
}

func formatWaktuWIB(t time.Time) string {
	if t.IsZero() {
		return "-"
	}

	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		t = t.In(loc)
	}

	return t.Format("02 Jan 2006, 15:04 WIB")
}

// GET /profil/foto menampilkan foto profil admin yang tersimpan di database.
func profilFotoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method tidak diizinkan", http.StatusMethodNotAllowed)
		return
	}

	sess, _ := store.Get(r, "session")
	username, _ := sess.Values["username"].(string)

	var foto []byte
	var contentType string

	err := db.QueryRow(r.Context(), `
		SELECT foto_data, COALESCE(foto_content_type, '')
		FROM public.admin_users
		WHERE LOWER(username) = $1
	`, strings.ToLower(username)).Scan(&foto, &contentType)

	if err != nil || len(foto) == 0 || contentType == "" {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(foto)
}

// bacaUploadFotoProfil membaca file foto opsional (maks 2 MB) dari form profil.
func bacaUploadFotoProfil(r *http.Request) ([]byte, string, error) {
	file, header, err := r.FormFile("foto")

	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return nil, "", nil
		}
		return nil, "", err
	}

	defer file.Close()

	if header.Size > maksGambar {
		return nil, "", errors.New("Ukuran foto profil maksimal 2 MB")
	}

	data, _, err := bacaIsiFile(file, header.Size)
	if err != nil {
		return nil, "", err
	}

	mimeType := http.DetectContentType(data[:min512(data)])

	return data, mimeType, nil
}

// Halaman profil: menampilkan detail akun admin serta form ubah profil, foto & password.
func profilPage(w http.ResponseWriter, r *http.Request) {
	sess, _ := store.Get(r, "session")
	username, _ := sess.Values["username"].(string)

	var pesanSukses, pesanError string

	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)

		ct := r.Header.Get("Content-Type")
		var parseErr error

		if strings.Contains(ct, "multipart/form-data") {
			parseErr = r.ParseMultipartForm(4 << 20)
		} else {
			parseErr = r.ParseForm()
		}

		if parseErr != nil {
			pesanError = "Data formulir tidak valid atau ukuran file terlalu besar"
		} else {
			aksi := r.FormValue("aksi")

			switch aksi {

			case "ubah_profil":
				namaBaru := strings.TrimSpace(r.FormValue("nama"))
				usernameBaru := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
				hapusFoto := r.FormValue("hapus_foto") == "1"

				fotoData, fotoMime, errFoto := bacaUploadFotoProfil(r)

				if errFoto != nil {
					pesanError = errFoto.Error()

				} else if namaBaru == "" {
					pesanError = "Nama lengkap wajib diisi"

				} else if len([]rune(namaBaru)) > 80 {
					pesanError = "Nama lengkap maksimal 80 karakter"

				} else if !validasiUsernameAdmin(usernameBaru) {
					pesanError = "Username harus 3–40 karakter (huruf kecil, angka, titik, garis bawah, atau strip tanpa spasi)"

				} else {
					var sudahAda int

					errCek := db.QueryRow(r.Context(), `
						SELECT 1
						FROM public.admin_users
						WHERE LOWER(username) = $1
						AND LOWER(username) <> $2
						LIMIT 1
					`, usernameBaru, strings.ToLower(username)).Scan(&sudahAda)

					if errCek == nil {
						pesanError = "Username tersebut sudah digunakan admin lain"

					} else {
						var errUpdate error

						switch {
						case len(fotoData) > 0:
							_, errUpdate = db.Exec(r.Context(), `
								UPDATE public.admin_users
								SET nama = $1,
								    username = $2,
								    foto_data = $3,
								    foto_content_type = $4,
								    updated_at = now()
								WHERE LOWER(username) = $5
							`, namaBaru, usernameBaru, fotoData, fotoMime, strings.ToLower(username))

						case hapusFoto:
							_, errUpdate = db.Exec(r.Context(), `
								UPDATE public.admin_users
								SET nama = $1,
								    username = $2,
								    foto_data = NULL,
								    foto_content_type = '',
								    updated_at = now()
								WHERE LOWER(username) = $3
							`, namaBaru, usernameBaru, strings.ToLower(username))

						default:
							_, errUpdate = db.Exec(r.Context(), `
								UPDATE public.admin_users
								SET nama = $1,
								    username = $2,
								    updated_at = now()
								WHERE LOWER(username) = $3
							`, namaBaru, usernameBaru, strings.ToLower(username))
						}

						if errUpdate != nil {
							pesanError = "Gagal menyimpan perubahan profil"

						} else {
							if usernameBaru != strings.ToLower(username) {
								sess.Values["username"] = usernameBaru

								if err := simpanSesiCookie(w, r, sess); err != nil {
									log.Printf("Gagal memperbarui session profil: %v", err)
								}

								username = usernameBaru
							}

							catatAktivitasPelaku(r.Context(), username, "profil", "ubah", namaBaru)
							pesanSukses = pesanKonfirmasiAdmin(r, "Informasi profil berhasil diperbarui")
						}
					}
				}

			case "ubah_password":
				lama := r.FormValue("password_lama")
				baru := r.FormValue("password_baru")
				konfirmasi := r.FormValue("konfirmasi_password")

				if lama == "" || baru == "" || konfirmasi == "" {
					pesanError = "Semua kolom password wajib diisi"

				} else if len(baru) < 6 {
					pesanError = "Password baru minimal 6 karakter"

				} else if baru != konfirmasi {
					pesanError = "Konfirmasi password baru tidak cocok"

				} else {
					var hashLama string

					err := db.QueryRow(r.Context(), `
						SELECT password_hash
						FROM public.admin_users
						WHERE LOWER(username) = $1
					`, strings.ToLower(username)).Scan(&hashLama)

					if err != nil || bcrypt.CompareHashAndPassword([]byte(hashLama), []byte(lama)) != nil {
						pesanError = "Password lama tidak sesuai"

					} else if hashBaru, err := bcrypt.GenerateFromPassword([]byte(baru), bcrypt.DefaultCost); err != nil {
						pesanError = "Gagal memproses password baru"

					} else {
						_, err := db.Exec(r.Context(), `
							UPDATE public.admin_users
							SET password_hash = $1,
							    updated_at = now()
							WHERE LOWER(username) = $2
						`, string(hashBaru), strings.ToLower(username))

						if err != nil {
							pesanError = "Gagal menyimpan password baru"
						} else {
							catatAktivitasPelaku(r.Context(), username, "profil", "password", username)
							pesanSukses = pesanKonfirmasiAdmin(r, "Password akun berhasil diperbarui")
						}
					}
				}
			}
		}
	}

	info := ambilInfoAdmin(r.Context(), username)

	tmpl, err := template.ParseFiles("templates/profil.html")
	if err != nil {
		log.Printf("ERROR template profil: %v", err)
		http.Error(w, "Halaman profil sedang tidak tersedia", http.StatusInternalServerError)
		return
	}

	data := dataProfil{
		Username:       info.Username,
		Nama:           info.Nama,
		Inisial:        info.Inisial,
		AdaFoto:        info.AdaFoto,
		FotoVer:        info.FotoVer,
		Peran:          info.Peran,
		TerdaftarSejak: formatWaktuWIB(info.CreatedAt),
		TerakhirDiubah: formatWaktuWIB(info.UpdatedAt),
		Sukses:         pesanSukses,
		Error:          pesanError,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("ERROR execute profil: %v", err)
		http.Error(w, "Gagal menampilkan halaman profil", http.StatusInternalServerError)
	}
}

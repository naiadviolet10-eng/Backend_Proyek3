package main

import (
	"net/http"
	"os"
	"strings"
)

// CORS middleware mendukung environment development (localhost) maupun production (HTTPS domain).
func enableCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		if strings.HasPrefix(r.URL.Path, "/api/") {
			// API JSON memakai Bearer token (atau permintaan credentialed dari frontend);
			// bila Origin dikirim, kembalikan origin spesifik beserta Allow-Credentials.
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Vary", "Origin")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			allowedHeaders := "Content-Type, Authorization, X-Requested-With, Accept, Origin, Cache-Control"
			if reqHeaders := strings.TrimSpace(r.Header.Get("Access-Control-Request-Headers")); reqHeaders != "" {
				allowedHeaders = allowedHeaders + ", " + reqHeaders
			}
			w.Header().Set("Access-Control-Allow-Headers", allowedHeaders)
			w.Header().Set("Access-Control-Max-Age", "86400")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
			return
		}

		// Halaman web admin (SSR) memakai cookie sesi; origin dibatasi dengan dukungan environment variable.
		frontendURL := strings.TrimRight(strings.TrimSpace(os.Getenv("FRONTEND_URL")), "/")
		allowedOriginsEnv := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS"))

		isAllowed := origin == "http://localhost:5173" ||
			origin == "http://127.0.0.1:5173" ||
			origin == "http://localhost:5174" ||
			origin == "http://localhost:3000" ||
			origin == "http://127.0.0.1:3000"
		if !isAllowed && frontendURL != "" && origin == frontendURL {
			isAllowed = true
		}
		if !isAllowed && allowedOriginsEnv != "" {
			for _, o := range strings.Split(allowedOriginsEnv, ",") {
				if origin == strings.TrimRight(strings.TrimSpace(o), "/") {
					isAllowed = true
					break
				}
			}
		}

		if isAllowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Accept")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Max-Age", "86400")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

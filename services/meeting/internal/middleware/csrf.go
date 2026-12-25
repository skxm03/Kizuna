package middleware

import "net/http"

// RequireCSRF enforces defense-in-depth CSRF protection (ADR 0002) on mutating
// HTTP methods using W3C Fetch Metadata and the mandatory X-Kizuna-Client header.
func RequireCSRF() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}

			if r.Header.Get("Sec-Fetch-Site") == "cross-site" || r.Header.Get("X-Kizuna-Client") != "web" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"code":"csrf_failed","message":"csrf validation failed"}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

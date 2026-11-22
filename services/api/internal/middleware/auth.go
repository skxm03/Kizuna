package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/skxm03/kizuna/services/api/internal/auth"
)

type contextKey string

const userContextKey contextKey = "kizuna.auth.user_id"

// CSRFProtection enforces W3C Fetch Metadata, Origin verification, and custom client headers
// on mutating HTTP methods (POST, PUT, DELETE, PATCH).
func CSRFProtection(allowedOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// RFC 9110: GET, HEAD, OPTIONS are safe methods and do not mutate state
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			// 1. W3C Fetch Metadata: block cross-site requests immediately
			secFetchSite := r.Header.Get("Sec-Fetch-Site")
			if secFetchSite == "cross-site" {
				http.Error(w, "cross-site request forbidden", http.StatusForbidden)
				return
			}

			// 2. Strict Origin check when Origin header is present
			origin := r.Header.Get("Origin")
			if origin != "" && allowedOrigin != "" && origin != allowedOrigin {
				http.Error(w, "invalid request origin", http.StatusForbidden)
				return
			}

			// 3. Custom Header Enforcement (forces CORS preflight from browsers)
			if r.Header.Get("X-Requested-With") == "" && r.Header.Get("X-Kizuna-Client") == "" {
				http.Error(w, "missing required client header", http.StatusBadRequest)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequireAuth extracts and verifies the access token from cookies or Authorization header.
func RequireAuth(signer auth.Signer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenStr := ExtractToken(r)
			if tokenStr == "" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}

			claims, err := signer.Verify(tokenStr)
			if err != nil {
				http.Error(w, "invalid or expired access token", http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), userContextKey, claims.UserID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ExtractToken retrieves the access token from cookies or Bearer Authorization header.
func ExtractToken(r *http.Request) string {
	if cookie, err := r.Cookie("__Host-access_token"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	if cookie, err := r.Cookie("access_token"); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}
	return ""
}

// UserIDFromContext extracts the authenticated user ID from context.
func UserIDFromContext(ctx context.Context) string {
	if val, ok := ctx.Value(userContextKey).(string); ok {
		return val
	}
	return ""
}


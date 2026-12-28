package middleware

import (
	"context"
	"net/http"
	"strings"

	"kizuna/api/internal/auth"
)

type contextKey string

const userContextKey contextKey = "kizuna.auth.user_id"

// CSRFProtection enforces W3C Fetch Metadata, Origin verification, and custom client headers
// on mutating HTTP methods (POST, PUT, DELETE, PATCH).
func CSRFProtection(allowedOrigin string) func(http.Handler) http.Handler {
	var allowedList []string
	for _, raw := range strings.Split(allowedOrigin, ",") {
		if trimmed := strings.TrimRight(strings.TrimSpace(raw), "/"); trimmed != "" {
			allowedList = append(allowedList, trimmed)
		}
	}

	isOriginAllowed := func(origin string) bool {
		if len(allowedList) == 0 {
			return true
		}
		norm := strings.TrimRight(strings.TrimSpace(origin), "/")
		for _, allowed := range allowedList {
			if norm == allowed {
				return true
			}
		}
		return false
	}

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
				writeMiddlewareJSONError(w, r, http.StatusForbidden, "csrf_forbidden", "cross-site request forbidden")
				return
			}

			// 2. Strict Origin check when Origin header is present
			origin := r.Header.Get("Origin")
			if origin != "" && !isOriginAllowed(origin) {
				writeMiddlewareJSONError(w, r, http.StatusForbidden, "invalid_origin", "invalid request origin")
				return
			}

			// 3. Custom Header Enforcement (forces CORS preflight from browsers)
			if r.Header.Get("X-Requested-With") == "" && r.Header.Get("X-Kizuna-Client") == "" {
				writeMiddlewareJSONError(w, r, http.StatusBadRequest, "missing_client_header", "missing required client header")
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
				writeMiddlewareJSONError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}

			claims, err := signer.Verify(tokenStr)
			if err != nil {
				writeMiddlewareJSONError(w, r, http.StatusUnauthorized, "unauthorized", "invalid or expired access token")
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

package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type contextKey string

const userContextKey contextKey = "kizuna.auth.user_id"

type Claims struct {
	UserID    string `json:"sub"`
	ExpiresAt int64  `json:"exp"`
}

// RequireAuth extracts and verifies the access token from cookies or Authorization header.
func RequireAuth(jwtSecret []byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenStr := ExtractToken(r)
			if tokenStr == "" {
				writeAuthError(w, r, "authentication required")
				return
			}

			userID, err := verifyToken(tokenStr, jwtSecret)
			if err != nil {
				writeAuthError(w, r, "invalid or expired access token")
				return
			}

			ctx := context.WithValue(r.Context(), userContextKey, userID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeAuthError(w http.ResponseWriter, r *http.Request, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	payload := map[string]string{
		"error":   "unauthorized",
		"code":    "unauthorized",
		"message": message,
	}
	if reqID := RequestIDFromContext(r.Context()); reqID != "" {
		payload["request_id"] = reqID
	}
	_ = json.NewEncoder(w).Encode(payload)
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

// VerifyToken parses and verifies an access token string, returning the userID.
func VerifyToken(tokenString string, jwtSecret []byte) (string, error) {
	return verifyToken(tokenString, jwtSecret)
}

func verifyToken(tokenString string, jwtSecret []byte) (string, error) {
	if len(jwtSecret) == 0 {
		return "", http.ErrNoCookie
	}
	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return "", http.ErrNoCookie
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", http.ErrNoCookie
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "HS256" {
		return "", http.ErrNoCookie
	}

	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(parts[2]), []byte(expectedSig)) {
		return "", http.ErrNoCookie
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}

	var claims Claims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return "", err
	}

	if claims.UserID == "" || time.Now().Unix() > claims.ExpiresAt {
		return "", http.ErrNoCookie
	}

	return claims.UserID, nil
}

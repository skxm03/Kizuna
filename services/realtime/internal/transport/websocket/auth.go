package websocket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrTokenExpired = errors.New("token expired")
)

type Claims struct {
	UserID    string `json:"sub"`
	ExpiresAt int64  `json:"exp"`
}

// AuthenticateHandshake extracts and validates the access token from cookies, headers, or query parameters.
func AuthenticateHandshake(r *http.Request, jwtSecret []byte) (string, error) {
	tokenStr := ""
	if cookie, err := r.Cookie("__Host-access_token"); err == nil && cookie.Value != "" {
		tokenStr = cookie.Value
	} else if cookie, err := r.Cookie("access_token"); err == nil && cookie.Value != "" {
		tokenStr = cookie.Value
	} else if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
		tokenStr = strings.TrimPrefix(authHeader, "Bearer ")
	} else if queryToken := r.URL.Query().Get("token"); queryToken != "" {
		tokenStr = queryToken
	}

	if tokenStr == "" {
		return "", ErrUnauthorized
	}

	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return "", ErrUnauthorized
	}

	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(parts[2]), []byte(expectedSig)) {
		return "", ErrUnauthorized
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrUnauthorized
	}

	var claims Claims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return "", ErrUnauthorized
	}

	if time.Now().Unix() > claims.ExpiresAt {
		return "", ErrTokenExpired
	}

	return claims.UserID, nil
}


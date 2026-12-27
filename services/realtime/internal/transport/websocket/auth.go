package websocket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	realtimeKeyDomain = "kizuna:realtime:v1"
	realtimeAudience  = "kizuna-realtime"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrTokenExpired = errors.New("token expired")
	ErrRoomMismatch = errors.New("token room does not match requested room")
)

// DeriveRealtimeSecret derives the domain-separated HMAC key from JWT_SECRET
// matching services/meeting, preventing cross-service token confusion.
func DeriveRealtimeSecret(jwtSecret []byte) []byte {
	if len(jwtSecret) == 0 {
		return nil
	}
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(realtimeKeyDomain))
	return mac.Sum(nil)
}

// RealtimeClaims represents the room-scoped JWT claims minted by services/meeting on join.
type RealtimeClaims struct {
	Audience  string `json:"aud"`
	UserID    string `json:"sub"`
	Name      string `json:"name"`
	Room      string `json:"room"`
	Role      string `json:"role"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// VerifyRealtimeToken validates a room-scoped HS256 Realtime Token (ADR 0004).
// Query-string token auth is intentionally unsupported; tokens arrive via the first WS frame.
func VerifyRealtimeToken(tokenStr string, jwtSecret []byte, expectedRoom string) (*RealtimeClaims, error) {
	if tokenStr == "" || len(jwtSecret) == 0 || expectedRoom == "" {
		return nil, ErrUnauthorized
	}

	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return nil, ErrUnauthorized
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "HS256" {
		return nil, ErrUnauthorized
	}

	derivedKey := DeriveRealtimeSecret(jwtSecret)
	mac := hmac.New(sha256.New, derivedKey)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[2]), []byte(expectedSig)) {
		return nil, ErrUnauthorized
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrUnauthorized
	}

	var claims RealtimeClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return nil, ErrUnauthorized
	}

	if claims.Audience != realtimeAudience || claims.UserID == "" || claims.ExpiresAt == 0 {
		return nil, ErrUnauthorized
	}

	if time.Now().Unix() > claims.ExpiresAt {
		return nil, ErrTokenExpired
	}

	if claims.Room != expectedRoom {
		return nil, ErrRoomMismatch
	}

	if claims.Role != "host" {
		claims.Role = "attendee"
	}
	claims.Name = strings.TrimSpace(claims.Name)
	if claims.Name == "" {
		if claims.Role == "host" {
			claims.Name = "Host"
		} else {
			claims.Name = "Attendee"
		}
	}

	return &claims, nil
}

// IsAllowedOrigin validates the WebSocket upgrade Origin header against a comma-separated allowlist.
// Rejects empty, "null", and cross-origin mismatches to prevent CSWSH.
func IsAllowedOrigin(origin, allowedOrigins string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" || strings.EqualFold(origin, "null") {
		return false
	}

	for _, entry := range strings.Split(allowedOrigins, ",") {
		allowed := strings.TrimRight(strings.TrimSpace(entry), "/")
		if allowed != "" && strings.EqualFold(origin, allowed) {
			return true
		}
	}
	return false
}

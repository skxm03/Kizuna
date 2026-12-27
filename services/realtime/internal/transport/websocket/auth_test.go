package websocket_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"kizuna/realtime/internal/transport/websocket"
)

func makeRealtimeToken(sub, name, room, role string, jwtSecret []byte, ttl time.Duration) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claimsBytes, _ := json.Marshal(map[string]any{
		"aud":  "kizuna-realtime",
		"sub":  sub,
		"name": name,
		"room": room,
		"role": role,
		"iat":  time.Now().Unix(),
		"exp":  time.Now().Add(ttl).Unix(),
	})
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, websocket.DeriveRealtimeSecret(jwtSecret))
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig
}

func makeRawAccessToken(sub, room string, jwtSecret []byte, ttl time.Duration) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claimsBytes, _ := json.Marshal(map[string]any{
		"sub":  sub,
		"room": room,
		"iat":  time.Now().Unix(),
		"exp":  time.Now().Add(ttl).Unix(),
	})
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig
}

func TestVerifyRealtimeToken(t *testing.T) {
	secret := []byte("secret-key-32-bytes-long-for-testing")

	t.Run("accepts valid room-scoped token", func(t *testing.T) {
		tok := makeRealtimeToken("usr_1", "Alice", "abc-defg-hij", "host", secret, 1*time.Hour)
		claims, err := websocket.VerifyRealtimeToken(tok, secret, "abc-defg-hij")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if claims.UserID != "usr_1" || claims.Name != "Alice" || claims.Room != "abc-defg-hij" || claims.Role != "host" {
			t.Errorf("unexpected claims: %+v", claims)
		}
	})

	t.Run("rejects plain REST access token signed with raw JWT_SECRET", func(t *testing.T) {
		tok := makeRawAccessToken("usr_1", "abc-defg-hij", secret, 1*time.Hour)
		_, err := websocket.VerifyRealtimeToken(tok, secret, "abc-defg-hij")
		if !errors.Is(err, websocket.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for raw access token, got %v", err)
		}
	})

	t.Run("rejects wrong room", func(t *testing.T) {
		tok := makeRealtimeToken("usr_1", "Alice", "abc-defg-hij", "attendee", secret, 1*time.Hour)
		_, err := websocket.VerifyRealtimeToken(tok, secret, "zzz-yyyy-xxx")
		if !errors.Is(err, websocket.ErrRoomMismatch) {
			t.Fatalf("expected ErrRoomMismatch, got %v", err)
		}
	})

	t.Run("rejects expired token", func(t *testing.T) {
		tok := makeRealtimeToken("usr_1", "Alice", "abc-defg-hij", "attendee", secret, -1*time.Minute)
		_, err := websocket.VerifyRealtimeToken(tok, secret, "abc-defg-hij")
		if !errors.Is(err, websocket.ErrTokenExpired) {
			t.Fatalf("expected ErrTokenExpired, got %v", err)
		}
	})

	t.Run("rejects tampered signature", func(t *testing.T) {
		tok := makeRealtimeToken("usr_1", "Alice", "abc-defg-hij", "attendee", []byte("wrong-secret"), 1*time.Hour)
		_, err := websocket.VerifyRealtimeToken(tok, secret, "abc-defg-hij")
		if !errors.Is(err, websocket.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized, got %v", err)
		}
	})
}

func TestIsAllowedOrigin(t *testing.T) {
	allowed := "http://localhost:5173, https://kizuna.example.com"

	if !websocket.IsAllowedOrigin("http://localhost:5173", allowed) {
		t.Error("expected localhost:5173 to be allowed")
	}
	if !websocket.IsAllowedOrigin("https://kizuna.example.com/", allowed) {
		t.Error("expected trailing slash origin to be allowed")
	}
	if websocket.IsAllowedOrigin("null", allowed) {
		t.Error("expected null origin to be rejected")
	}
	if websocket.IsAllowedOrigin("https://evil.example.com", allowed) {
		t.Error("expected cross-origin to be rejected")
	}
	if websocket.IsAllowedOrigin("", allowed) {
		t.Error("expected empty origin to be rejected")
	}
}

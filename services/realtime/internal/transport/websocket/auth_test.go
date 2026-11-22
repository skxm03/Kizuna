package websocket_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/skxm03/kizuna/services/realtime/internal/transport/websocket"
)

func makeTestToken(userID string, secret []byte, ttl time.Duration) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claimsBytes, _ := json.Marshal(map[string]any{
		"sub": userID,
		"exp": time.Now().Add(ttl).Unix(),
	})
	claims := base64.RawURLEncoding.EncodeToString(claimsBytes)
	unsigned := header + "." + claims
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig
}

func TestAuthenticateHandshake_ValidCookie(t *testing.T) {
	secret := []byte("secret-key-32-bytes-long-for-testing")
	token := makeTestToken("usr_rt_123", secret, 15*time.Minute)

	req := httptest.NewRequest(http.MethodGet, "/ws/", nil)
	req.AddCookie(&http.Cookie{
		Name:  "__Host-access_token",
		Value: token,
	})

	userID, err := websocket.AuthenticateHandshake(req, secret)
	if err != nil {
		t.Fatalf("expected successful handshake auth, got: %v", err)
	}

	if userID != "usr_rt_123" {
		t.Fatalf("expected userID 'usr_rt_123', got: %s", userID)
	}
}

func TestAuthenticateHandshake_MissingToken(t *testing.T) {
	secret := []byte("secret-key-32-bytes-long-for-testing")
	req := httptest.NewRequest(http.MethodGet, "/ws/", nil)

	_, err := websocket.AuthenticateHandshake(req, secret)
	if err == nil {
		t.Fatal("expected error on missing token, got nil")
	}
}

func TestAuthenticateHandshake_ExpiredToken(t *testing.T) {
	secret := []byte("secret-key-32-bytes-long-for-testing")
	token := makeTestToken("usr_expired", secret, -5*time.Minute)

	req := httptest.NewRequest(http.MethodGet, "/ws/", nil)
	req.AddCookie(&http.Cookie{
		Name:  "__Host-access_token",
		Value: token,
	})

	_, err := websocket.AuthenticateHandshake(req, secret)
	if err == nil {
		t.Fatal("expected error on expired token, got nil")
	}
}


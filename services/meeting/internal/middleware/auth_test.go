package middleware_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/skxm03/kizuna/services/meeting/internal/middleware"
)

func makeToken(userID string, secret []byte, ttl time.Duration) string {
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

func TestRequireAuthMiddleware(t *testing.T) {
	secret := []byte("secret-key-32-bytes-long-for-testing")
	mw := middleware.RequireAuth(secret)

	var extractedUserID string
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		extractedUserID = middleware.UserIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	handler := mw(nextHandler)

	// Missing token -> 401
	req := httptest.NewRequest(http.MethodGet, "/api/v1/meetings", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rr.Code)
	}

	// Valid cookie -> 200 and sets user ID
	tok := makeToken("usr_meeting_host", secret, 15*time.Minute)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/meetings", nil)
	req.AddCookie(&http.Cookie{
		Name:  "__Host-access_token",
		Value: tok,
	})
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if extractedUserID != "usr_meeting_host" {
		t.Fatalf("expected 'usr_meeting_host', got '%s'", extractedUserID)
	}
}


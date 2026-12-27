package http_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	handler "kizuna/meeting/internal/handler/http"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

func signTestLiveKitWebhook(apiKey, apiSecret string, body []byte) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	sum := sha256.Sum256(body)
	now := time.Now()
	claimsBytes, _ := json.Marshal(map[string]any{
		"iss":    apiKey,
		"nbf":    now.Add(-5 * time.Second).Unix(),
		"exp":    now.Add(5 * time.Minute).Unix(),
		"sha256": base64.StdEncoding.EncodeToString(sum[:]),
	})
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, []byte(apiSecret))
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig
}

func TestLiveKitWebhookRoute(t *testing.T) {
	const (
		lkKey    = "test-lk-key"
		lkSecret = "test-lk-secret-at-least-32-bytes-long!"
	)
	jwtSecret := []byte("test-jwt-secret-32-bytes-long!")
	repo := repository.NewMemoryRepository()
	signer := livekit.NewTokenSigner(lkKey, lkSecret, 15*time.Minute)
	svc := service.NewMeetingService(
		repo,
		signer,
		"wss://livekit.kizuna.local",
		service.WithRealtimeSecret(jwtSecret),
	)
	verifier := livekit.NewHMACWebhookVerifier(lkKey, lkSecret)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	router := handler.NewMeetingRouterWithOptions(logger, svc, jwtSecret, handler.RouterOptions{
		WebhookVerifier: verifier,
	})

	body := []byte(`{"id":"EV_1","event":"room_started","createdAt":"1766700000","room":{"name":"abc-defg-hij","numParticipants":1}}`)

	t.Run("bypasses browser CSRF and auth middleware and accepts valid signed application/webhook+json", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/livekit", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/webhook+json")
		// Bare JWT without Bearer prefix, and NO X-Kizuna-Client header or auth cookie
		req.Header.Set("Authorization", signTestLiveKitWebhook(lkKey, lkSecret, body))
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
		}
	})

	t.Run("rejects missing or tampered signature with 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/livekit", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/webhook+json")
		req.Header.Set("Authorization", signTestLiveKitWebhook(lkKey, "wrong-secret", body))
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d", rr.Code)
		}
	})
}

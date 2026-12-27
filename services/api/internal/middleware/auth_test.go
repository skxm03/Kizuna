package middleware_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kizuna/api/internal/auth"
	"kizuna/api/internal/middleware"
)

func TestCSRFProtectionMiddleware(t *testing.T) {
	mw := middleware.CSRFProtection("http://localhost:3000")
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := mw(nextHandler)

	// 1. GET requests should always pass
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/meetings", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, getReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET, got %d", rr.Code)
	}

	// 2. POST with Sec-Fetch-Site: cross-site should be forbidden (403)
	crossReq := httptest.NewRequest(http.MethodPost, "/api/v1/meetings", nil)
	crossReq.Header.Set("Sec-Fetch-Site", "cross-site")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, crossReq)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site POST, got %d", rr.Code)
	}

	// 3. POST missing custom client header should be rejected (400)
	noHeaderReq := httptest.NewRequest(http.MethodPost, "/api/v1/meetings", nil)
	noHeaderReq.Header.Set("Sec-Fetch-Site", "same-origin")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, noHeaderReq)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for POST missing client header, got %d", rr.Code)
	}

	// 4. Valid POST with custom header should pass (200)
	validReq := httptest.NewRequest(http.MethodPost, "/api/v1/meetings", nil)
	validReq.Header.Set("Sec-Fetch-Site", "same-origin")
	validReq.Header.Set("X-Kizuna-Client", "web")
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, validReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid POST, got %d", rr.Code)
	}
}

func TestRequireAuthMiddleware(t *testing.T) {
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	mw := middleware.RequireAuth(signer)

	var extractedUserID string
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		extractedUserID = middleware.UserIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	handler := mw(nextHandler)

	// 1. Missing token gives 401
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, unauthReq)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated request, got %d", rr.Code)
	}

	// 2. Valid cookie token passes
	token, _ := signer.Mint("usr_user456")
	cookieReq := httptest.NewRequest(http.MethodGet, "/api/v1/protected", nil)
	cookieReq.AddCookie(&http.Cookie{
		Name:  "__Host-access_token",
		Value: token,
	})
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, cookieReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for cookie token, got %d", rr.Code)
	}
	if extractedUserID != "usr_user456" {
		t.Fatalf("expected extracted user 'usr_user456', got '%s'", extractedUserID)
	}
}

func TestRequestLoggerAndRecoverer_JSONEnvelopeAndRequestID(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := middleware.RequestLogger(logger)(
		middleware.Recoverer(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("boom")
		})),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/explode", nil)
	req.Header.Set("X-Request-ID", "trace-12345")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rr.Code)
	}
	if got := rr.Header().Get("X-Request-ID"); got != "trace-12345" {
		t.Fatalf("expected X-Request-ID trace-12345, got %q", got)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json Content-Type, got %q", ct)
	}
	var body map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON body: %v", err)
	}
	if body["error"] != "internal_error" || body["request_id"] != "trace-12345" {
		t.Fatalf("unexpected error envelope: %+v", body)
	}
}

package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/skxm03/kizuna/services/meeting/internal/handler/http"
)

type mockPinger struct {
	err error
}

func (m *mockPinger) Ping(_ context.Context) error {
	return m.err
}

func TestHealthHandler_Health(t *testing.T) {
	h := handler.NewHealthHandler("meeting", nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	h.Health(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if res["status"] != "ok" || res["service"] != "meeting" {
		t.Errorf("unexpected payload: %v", res)
	}
}

func TestHealthHandler_Ready_Success(t *testing.T) {
	pinger := &mockPinger{err: nil}
	h := handler.NewHealthHandler("meeting", pinger)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()

	h.Ready(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if res["status"] != "ready" {
		t.Errorf("expected status 'ready', got %v", res["status"])
	}
}

func TestHealthHandler_Ready_Failure(t *testing.T) {
	pinger := &mockPinger{err: errors.New("connection failed")}
	h := handler.NewHealthHandler("meeting", pinger)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()

	h.Ready(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", rec.Code)
	}

	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if res["status"] != "not ready" {
		t.Errorf("expected status 'not ready', got %v", res["status"])
	}
}


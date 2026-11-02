package integration_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	handler "github.com/skxm03/kizuna/services/meeting/internal/handler/http"
)

func TestMeetingRouter_HealthAndReady(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := handler.NewRouter(logger, nil)

	t.Run("GET /health", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var data map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
			t.Fatalf("failed to parse json: %v", err)
		}

		if data["status"] != "ok" || data["service"] != "meeting" {
			t.Errorf("unexpected body: %v", data)
		}
	})

	t.Run("GET /ready with no pinger", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ready", nil)
		rec := httptest.NewRecorder()

		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var data map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
			t.Fatalf("failed to parse json: %v", err)
		}

		if data["status"] != "ready" {
			t.Errorf("unexpected body: %v", data)
		}
	})
}


package http

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/skxm03/kizuna/services/meeting/internal/repository"
)

// HealthHandler handles liveness and readiness probe requests.
type HealthHandler struct {
	pinger    repository.Pinger
	startTime time.Time
	service   string
}

// NewHealthHandler constructs a HealthHandler.
func NewHealthHandler(service string, pinger repository.Pinger) *HealthHandler {
	return &HealthHandler{
		service:   service,
		pinger:    pinger,
		startTime: time.Now(),
	}
}

type healthResponse struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	UptimeSec int64  `json:"uptime_seconds"`
}

type readyResponse struct {
	Status  string            `json:"status"`
	Service string            `json:"service"`
	Checks  map[string]string `json:"checks"`
	Error   string            `json:"error,omitempty"`
}

// Health reports whether the meeting service process is alive.
func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	uptime := int64(time.Since(h.startTime).Seconds())
	respondJSON(w, http.StatusOK, healthResponse{
		Status:    "ok",
		Service:   h.service,
		UptimeSec: uptime,
	})
}

// Ready reports whether the meeting service can accept traffic by verifying dependencies.
func (h *HealthHandler) Ready(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	checks := make(map[string]string)
	if h.pinger != nil {
		if err := h.pinger.Ping(ctx); err != nil {
			checks["database"] = "failed"
			respondJSON(w, http.StatusServiceUnavailable, readyResponse{
				Status:  "not ready",
				Service: h.service,
				Checks:  checks,
				Error:   err.Error(),
			})
			return
		}
		checks["database"] = "ok"
	} else {
		checks["database"] = "not_configured"
	}

	respondJSON(w, http.StatusOK, readyResponse{
		Status:  "ready",
		Service: h.service,
		Checks:  checks,
	})
}

func respondJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}


package http

import (
	"log/slog"
	"net/http"

	"github.com/skxm03/kizuna/services/api/internal/middleware"
	"github.com/skxm03/kizuna/services/api/internal/repository"
)

// NewRouter registers application routes on standard http.ServeMux.
func NewRouter(logger *slog.Logger, pinger repository.Pinger) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("api", pinger)
	mux.HandleFunc("/health", healthHandler.Health)
	mux.HandleFunc("/ready", healthHandler.Ready)

	// Wrap mux with logging and panic recovery middlewares
	handler := middleware.RequestLogger(logger)(mux)
	handler = middleware.Recoverer(logger)(handler)

	return handler
}


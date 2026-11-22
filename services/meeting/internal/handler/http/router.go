package http

import (
	"log/slog"
	"net/http"

	"kizuna/meeting/internal/middleware"
	"kizuna/meeting/internal/repository"
)

// NewRouter registers meeting application routes on standard http.ServeMux.
func NewRouter(logger *slog.Logger, pinger repository.Pinger) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("meeting", pinger)
	mux.HandleFunc("/health", healthHandler.Health)
	mux.HandleFunc("/ready", healthHandler.Ready)

	// Wrap mux with logging and panic recovery middlewares
	handler := middleware.RequestLogger(logger)(mux)
	handler = middleware.Recoverer(logger)(handler)

	return handler
}

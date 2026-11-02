package http

import (
	"log/slog"
	"net/http"

	"github.com/skxm03/kizuna/services/meeting/internal/middleware"
	"github.com/skxm03/kizuna/services/meeting/internal/repository"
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


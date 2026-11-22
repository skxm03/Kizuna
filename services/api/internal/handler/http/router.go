package http

import (
	"log/slog"
	"net/http"

	"github.com/skxm03/kizuna/services/api/internal/middleware"
	"github.com/skxm03/kizuna/services/api/internal/repository"
)

// NewRouter registers application routes on standard http.ServeMux.
func NewRouter(logger *slog.Logger, pinger repository.Pinger, authHandlers ...*AuthHandler) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("api", pinger)
	mux.HandleFunc("GET /health", healthHandler.Health)
	mux.HandleFunc("GET /ready", healthHandler.Ready)

	if len(authHandlers) > 0 && authHandlers[0] != nil {
		ah := authHandlers[0]
		csrf := ah.CSRFMiddleware()

		mux.HandleFunc("GET /api/v1/auth/google/login", ah.HandleGoogleLogin)
		mux.HandleFunc("GET /api/v1/auth/google/callback", ah.HandleGoogleCallback)
		mux.Handle("POST /api/v1/auth/refresh", csrf(http.HandlerFunc(ah.HandleRefresh)))
		mux.Handle("POST /api/v1/auth/logout", csrf(http.HandlerFunc(ah.HandleLogout)))
		mux.HandleFunc("GET /api/v1/auth/me", ah.HandleMe)
	}

	// Wrap mux with logging and panic recovery middlewares
	handler := middleware.RequestLogger(logger)(mux)
	handler = middleware.Recoverer(logger)(handler)

	return handler
}

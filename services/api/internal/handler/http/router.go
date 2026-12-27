package http

import (
	"log/slog"
	"net/http"

	"kizuna/api/internal/middleware"
	"kizuna/api/internal/repository"
)

// NewRouter registers application routes on standard http.ServeMux.
// Optional handlers are accepted variadically so callers/tests that only wire health or auth stay concise.
func NewRouter(logger *slog.Logger, pinger repository.Pinger, extra ...any) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("api", pinger)
	mux.HandleFunc("GET /health", healthHandler.Health)
	mux.HandleFunc("GET /ready", healthHandler.Ready)

	var ah *AuthHandler
	var ih *InvitationHandler
	for _, h := range extra {
		switch typed := h.(type) {
		case *AuthHandler:
			ah = typed
		case *InvitationHandler:
			ih = typed
		}
	}

	if ah != nil {
		csrf := ah.CSRFMiddleware()

		mux.HandleFunc("GET /api/v1/auth/google/login", ah.HandleGoogleLogin)
		mux.HandleFunc("GET /api/v1/auth/google/callback", ah.HandleGoogleCallback)
		mux.Handle("POST /api/v1/auth/refresh", csrf(http.HandlerFunc(ah.HandleRefresh)))
		mux.Handle("POST /api/v1/auth/logout", csrf(http.HandlerFunc(ah.HandleLogout)))
		mux.HandleFunc("GET /api/v1/auth/me", ah.HandleMe)

		if ih != nil {
			authMW := middleware.RequireAuth(ah.signer)
			protect := func(fn http.HandlerFunc) http.Handler {
				return csrf(authMW(fn))
			}

			mux.Handle("POST /api/v1/invitations", protect(ih.CreateBatch))
			mux.Handle("GET /api/v1/invitations", authMW(http.HandlerFunc(ih.ListByMeeting)))
			mux.Handle("POST /api/v1/invitations/accept", protect(ih.Accept))
			mux.Handle("POST /api/v1/invitations/{id}/resend", protect(ih.Resend))
			mux.Handle("DELETE /api/v1/invitations/{id}", protect(ih.Revoke))
		}
	}

	// Wrap mux with panic recovery inside request logger so X-Request-ID is available to panics too.
	handler := middleware.Recoverer(logger)(mux)
	handler = middleware.RequestLogger(logger)(handler)

	return handler
}

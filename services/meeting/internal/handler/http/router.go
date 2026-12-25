package http

import (
	"log/slog"
	"net/http"

	"kizuna/meeting/internal/middleware"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

// NewMeetingRouter registers meeting application routes and health probes on http.ServeMux.
func NewMeetingRouter(logger *slog.Logger, svc service.Service, jwtSecret []byte) http.Handler {
	mux := http.NewServeMux()

	meetingHandler := NewMeetingHandler(logger, svc, jwtSecret)
	authMiddleware := middleware.RequireAuth(jwtSecret)

	// Health and readiness probes
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"meeting"}`))
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ready","service":"meeting"}`))
	})

	// Meeting routes
	mux.Handle("POST /api/v1/meetings", authMiddleware(http.HandlerFunc(meetingHandler.CreateMeeting)))
	mux.Handle("POST /api/v1/meetings/", authMiddleware(http.HandlerFunc(meetingHandler.CreateMeeting)))

	mux.Handle("GET /api/v1/meetings", authMiddleware(http.HandlerFunc(meetingHandler.ListUserMeetings)))
	mux.Handle("GET /api/v1/meetings/", authMiddleware(http.HandlerFunc(meetingHandler.ListUserMeetings)))

	mux.HandleFunc("GET /api/v1/meetings/{id}", meetingHandler.GetMeeting)
	mux.HandleFunc("POST /api/v1/meetings/{id}/join", meetingHandler.JoinMeeting)

	mux.Handle("POST /api/v1/meetings/{id}/end", authMiddleware(http.HandlerFunc(meetingHandler.EndMeeting)))
	mux.HandleFunc("POST /api/v1/meetings/{id}/leave", meetingHandler.LeaveMeeting)

	// Wrap mux with CSRF defense, logging, and panic recovery middlewares
	handler := middleware.RequireCSRF()(mux)
	handler = middleware.RequestLogger(logger)(handler)
	handler = middleware.Recoverer(logger)(handler)

	return handler
}

// NewRouter registers basic health routes with a Pinger for backward compatibility.
func NewRouter(logger *slog.Logger, pinger repository.Pinger) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("meeting", pinger)
	mux.HandleFunc("/health", healthHandler.Health)
	mux.HandleFunc("/ready", healthHandler.Ready)

	handler := middleware.RequestLogger(logger)(mux)
	handler = middleware.Recoverer(logger)(handler)

	return handler
}

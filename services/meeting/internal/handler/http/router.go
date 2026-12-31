package http

import (
	"log/slog"
	"net/http"

	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/middleware"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

// RouterOptions configures optional adapters mounted on the meeting router.
type RouterOptions struct {
	Pinger          repository.Pinger
	WebhookVerifier livekit.WebhookVerifier
}

// NewMeetingRouter registers meeting application routes and health probes on http.ServeMux.
func NewMeetingRouter(logger *slog.Logger, svc service.Service, jwtSecret []byte, pingers ...repository.Pinger) http.Handler {
	var pinger repository.Pinger
	if len(pingers) > 0 {
		pinger = pingers[0]
	}
	return NewMeetingRouterWithOptions(logger, svc, jwtSecret, RouterOptions{Pinger: pinger})
}

// NewMeetingRouterWithOptions registers browser-authenticated meeting routes (under RequireCSRF)
// and server-to-server webhook routes (authenticated cryptographically, bypassing RequireCSRF).
func NewMeetingRouterWithOptions(logger *slog.Logger, svc service.Service, jwtSecret []byte, opts RouterOptions) http.Handler {
	browserMux := http.NewServeMux()

	meetingHandler := NewMeetingHandler(logger, svc)
	healthHandler := NewHealthHandler("meeting", opts.Pinger)
	authMiddleware := middleware.RequireAuth(jwtSecret)

	// Health and readiness probes (bounded 2s readiness timeout via HealthHandler)
	browserMux.HandleFunc("GET /health", healthHandler.Health)
	browserMux.HandleFunc("GET /ready", healthHandler.Ready)

	// Meeting routes (all authenticated per ADR 0004)
	browserMux.Handle("POST /api/v1/meetings", authMiddleware(http.HandlerFunc(meetingHandler.CreateMeeting)))
	browserMux.Handle("POST /api/v1/meetings/", authMiddleware(http.HandlerFunc(meetingHandler.CreateMeeting)))

	browserMux.Handle("GET /api/v1/meetings", authMiddleware(http.HandlerFunc(meetingHandler.ListUserMeetings)))
	browserMux.Handle("GET /api/v1/meetings/", authMiddleware(http.HandlerFunc(meetingHandler.ListUserMeetings)))

	browserMux.Handle("GET /api/v1/meetings/{id}", authMiddleware(http.HandlerFunc(meetingHandler.GetMeeting)))
	browserMux.Handle("POST /api/v1/meetings/{id}/join", authMiddleware(http.HandlerFunc(meetingHandler.JoinMeeting)))

	browserMux.Handle("POST /api/v1/meetings/{id}/end", authMiddleware(http.HandlerFunc(meetingHandler.EndMeeting)))
	browserMux.Handle("POST /api/v1/meetings/{id}/leave", authMiddleware(http.HandlerFunc(meetingHandler.LeaveMeeting)))

	// Host control endpoints
	browserMux.Handle("POST /api/v1/meetings/{id}/participants/{userId}/mute", authMiddleware(http.HandlerFunc(meetingHandler.MuteParticipant)))
	browserMux.Handle("POST /api/v1/meetings/{id}/participants/{userId}/remove", authMiddleware(http.HandlerFunc(meetingHandler.RemoveParticipant)))
	browserMux.Handle("PATCH /api/v1/meetings/{id}/settings", authMiddleware(http.HandlerFunc(meetingHandler.UpdateSettings)))
	browserMux.Handle("GET /api/v1/meetings/{id}/join-requests", authMiddleware(http.HandlerFunc(meetingHandler.ListJoinRequests)))
	browserMux.Handle("POST /api/v1/meetings/{id}/join-requests/{userId}", authMiddleware(http.HandlerFunc(meetingHandler.DecideJoinRequest)))

	// Collaborative meeting notes & per-user edit permissions
	browserMux.Handle("GET /api/v1/meetings/{id}/notes", authMiddleware(http.HandlerFunc(meetingHandler.GetNotes)))
	browserMux.Handle("PUT /api/v1/meetings/{id}/notes", authMiddleware(http.HandlerFunc(meetingHandler.SaveNotes)))
	browserMux.Handle("PUT /api/v1/meetings/{id}/notes/editors/{userId}", authMiddleware(http.HandlerFunc(meetingHandler.GrantNoteEditor)))
	browserMux.Handle("DELETE /api/v1/meetings/{id}/notes/editors/{userId}", authMiddleware(http.HandlerFunc(meetingHandler.RevokeNoteEditor)))

	// Root mux separates server-to-server LiveKit webhooks from browser RequireCSRF middleware (ADR 0006).
	rootMux := http.NewServeMux()
	if opts.WebhookVerifier != nil {
		webhookHandler := NewWebhookHandler(logger, opts.WebhookVerifier, svc)
		rootMux.HandleFunc("POST /api/v1/webhooks/livekit", webhookHandler.HandleLiveKit)
	}
	rootMux.Handle("/", middleware.RequireCSRF()(browserMux))

	handler := middleware.Recoverer(logger)(rootMux)
	handler = middleware.RequestLogger(logger)(handler)

	return handler
}

// NewRouter registers basic health routes with a Pinger for backward compatibility.
func NewRouter(logger *slog.Logger, pinger repository.Pinger) http.Handler {
	mux := http.NewServeMux()

	healthHandler := NewHealthHandler("meeting", pinger)
	mux.HandleFunc("/health", healthHandler.Health)
	mux.HandleFunc("/ready", healthHandler.Ready)

	handler := middleware.Recoverer(logger)(mux)
	handler = middleware.RequestLogger(logger)(handler)

	return handler
}

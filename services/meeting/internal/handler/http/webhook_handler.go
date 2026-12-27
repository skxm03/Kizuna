package http

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/service"
)

const maxWebhookBodyBytes = 128 << 10 // 128 KiB (LiveKit webhook payloads are a few KB)

// WebhookHandler ingests and verifies LiveKit Cloud lifecycle webhooks (ADR 0006).
type WebhookHandler struct {
	logger   *slog.Logger
	verifier livekit.WebhookVerifier
	service  service.Service
}

// NewWebhookHandler creates a WebhookHandler.
func NewWebhookHandler(logger *slog.Logger, verifier livekit.WebhookVerifier, svc service.Service) *WebhookHandler {
	return &WebhookHandler{
		logger:   logger,
		verifier: verifier,
		service:  svc,
	}
}

// HandleLiveKit handles POST /api/v1/webhooks/livekit.
// Bypasses browser CSRF and user auth; authenticates JWT header BEFORE reading body bytes
// to prevent unauthenticated memory-amplification DoS, then validates SHA-256 raw-body digest.
func (h *WebhookHandler) HandleLiveKit(w http.ResponseWriter, r *http.Request) {
	if h.verifier == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "webhook_unconfigured", "webhook verifier not configured")
		return
	}

	// Verify HS256 JWT signature, issuer, and exp BEFORE allocating/reading request body.
	authHeader := r.Header.Get("Authorization")
	if _, err := h.verifier.VerifyHeader(authHeader); err != nil {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "invalid webhook signature")
		return
	}

	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || (mediaType != "application/webhook+json" && mediaType != "application/json") {
			writeJSONError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "expected application/webhook+json")
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "webhook payload exceeds 128KB limit")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "failed to read request body")
		return
	}

	evt, err := h.verifier.Verify(authHeader, rawBody)
	if err != nil {
		if errors.Is(err, livekit.ErrInvalidWebhookPayload) {
			writeJSONError(w, http.StatusBadRequest, "invalid_payload", "malformed webhook payload")
			return
		}
		h.logger.Warn("rejected LiveKit webhook with mismatched body checksum")
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "invalid webhook signature")
		return
	}

	if err := h.service.HandleLiveKitWebhook(r.Context(), evt); err != nil {
		h.logger.Error("failed to process LiveKit webhook",
			slog.String("event_id", evt.ID),
			slog.String("event", evt.Event),
			slog.String("error", err.Error()),
		)
		writeJSONError(w, http.StatusInternalServerError, "webhook_processing_failed", "temporary error processing webhook")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

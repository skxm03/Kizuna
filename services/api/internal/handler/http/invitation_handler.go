package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"kizuna/api/internal/domain"
	"kizuna/api/internal/invitation"
	"kizuna/api/internal/middleware"
)

const maxInvitationBodyBytes = 16 * 1024

// InvitationService defines the service seam required by InvitationHandler.
type InvitationService interface {
	CreateBatch(ctx context.Context, hostUserID, accessToken, meetingIDOrSlug string, rawEmails []string) ([]*domain.Invitation, error)
	ListByMeeting(ctx context.Context, hostUserID, accessToken, meetingIDOrSlug string) ([]*domain.Invitation, error)
	Resend(ctx context.Context, hostUserID, accessToken, invitationID string) (*domain.Invitation, error)
	Revoke(ctx context.Context, hostUserID, accessToken, invitationID string) error
	Accept(ctx context.Context, userID, accessToken, rawToken string) (*invitation.AcceptResult, error)
}

// InvitationHandler handles REST endpoints for meeting invitations and tracked Invitation Links.
type InvitationHandler struct {
	logger  *slog.Logger
	service InvitationService
}

// NewInvitationHandler constructs an InvitationHandler.
func NewInvitationHandler(logger *slog.Logger, svc InvitationService) *InvitationHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &InvitationHandler{
		logger:  logger,
		service: svc,
	}
}

type createInvitationsRequest struct {
	MeetingID string   `json:"meeting_id"`
	Emails    []string `json:"emails"`
}

// CreateBatch handles POST /api/v1/invitations (202 Accepted for async email delivery).
func (h *InvitationHandler) CreateBatch(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req createInvitationsRequest
	if r.Body == nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "request body is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxInvitationBodyBytes)
	var maxErr *http.MaxBytesError
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		if errors.As(err, &maxErr) {
			writeAPIError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 16KB limit")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "malformed JSON request body")
		return
	}

	invitations, err := h.service.CreateBatch(r.Context(), userID, middleware.ExtractToken(r), req.MeetingID, req.Emails)
	if err != nil {
		h.handleError(w, r, err)
		return
	}

	respondJSON(w, http.StatusAccepted, map[string]any{
		"invitations": invitations,
	})
}

// ListByMeeting handles GET /api/v1/invitations?meeting_id={id}.
func (h *InvitationHandler) ListByMeeting(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	meetingID := r.URL.Query().Get("meeting_id")
	if meetingID == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "meeting_id query parameter is required")
		return
	}

	invitations, err := h.service.ListByMeeting(r.Context(), userID, middleware.ExtractToken(r), meetingID)
	if err != nil {
		h.handleError(w, r, err)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"invitations": invitations,
	})
}

// Resend handles POST /api/v1/invitations/{id}/resend (202 Accepted).
func (h *InvitationHandler) Resend(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "invitation id is required")
		return
	}

	inv, err := h.service.Resend(r.Context(), userID, middleware.ExtractToken(r), id)
	if err != nil {
		h.handleError(w, r, err)
		return
	}

	respondJSON(w, http.StatusAccepted, map[string]any{
		"invitation": inv,
	})
}

// Revoke handles DELETE /api/v1/invitations/{id}.
func (h *InvitationHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "invitation id is required")
		return
	}

	if err := h.service.Revoke(r.Context(), userID, middleware.ExtractToken(r), id); err != nil {
		h.handleError(w, r, err)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"status": "revoked",
	})
}

type acceptInvitationRequest struct {
	Token string `json:"token"`
}

// Accept handles POST /api/v1/invitations/accept (token passed in JSON body, never URL/logs).
func (h *InvitationHandler) Accept(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req acceptInvitationRequest
	if r.Body == nil {
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "invitation token is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxInvitationBodyBytes)
	var maxErr *http.MaxBytesError
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		if errors.As(err, &maxErr) {
			writeAPIError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 16KB limit")
			return
		}
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", "malformed JSON request body")
		return
	}

	res, err := h.service.Accept(r.Context(), userID, middleware.ExtractToken(r), req.Token)
	if err != nil {
		h.handleError(w, r, err)
		return
	}

	respondJSON(w, http.StatusOK, res)
}

func (h *InvitationHandler) handleError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		writeAPIError(w, r, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeAPIError(w, r, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, domain.ErrParticipantRemoved):
		writeAPIError(w, r, http.StatusForbidden, "participant_removed", "you have been removed from this meeting")
	case errors.Is(err, domain.ErrForbidden):
		writeAPIError(w, r, http.StatusForbidden, "forbidden", "only the meeting host can manage invitations")
	case errors.Is(err, domain.ErrMeetingNotFound):
		writeAPIError(w, r, http.StatusNotFound, "meeting_not_found", "meeting not found")
	case errors.Is(err, domain.ErrInvitationNotFound):
		writeAPIError(w, r, http.StatusNotFound, "invitation_not_found", "invitation link is invalid")
	case errors.Is(err, domain.ErrInvitationRevoked):
		writeAPIError(w, r, http.StatusGone, "invitation_revoked", "this invitation has been revoked by the host")
	case errors.Is(err, domain.ErrInvitationExpired):
		writeAPIError(w, r, http.StatusGone, "invitation_expired", "this invitation link has expired")
	case errors.Is(err, domain.ErrMeetingEnded):
		writeAPIError(w, r, http.StatusGone, "meeting_ended", "this meeting has already ended")
	case errors.Is(err, domain.ErrInvitationAlreadyAccepted):
		writeAPIError(w, r, http.StatusConflict, "invitation_already_accepted", "this invitation has already been accepted")
	case errors.Is(err, domain.ErrTooManyInvitations):
		writeAPIError(w, r, http.StatusTooManyRequests, "too_many_invitations", "maximum active invitations reached for this meeting")
	case errors.Is(err, domain.ErrRateLimited):
		writeAPIError(w, r, http.StatusTooManyRequests, "rate_limited", "hourly invitation limit reached; please wait before sending more")
	case errors.Is(err, domain.ErrMeetingServiceUnavailable):
		writeAPIError(w, r, http.StatusBadGateway, "meeting_service_unavailable", "unable to verify meeting status; please try again")
	default:
		h.logger.Error("unexpected invitation handler error",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
		writeAPIError(w, r, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func writeAPIError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	payload := map[string]string{
		"error":   code,
		"message": message,
	}
	if reqID := middleware.RequestIDFromContext(r.Context()); reqID != "" {
		payload["request_id"] = reqID
	}
	respondJSON(w, status, payload)
}

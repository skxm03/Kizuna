package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/middleware"
	"kizuna/meeting/internal/service"
)

// MeetingHandler handles REST requests for meeting lifecycle and participation.
type MeetingHandler struct {
	logger  *slog.Logger
	service service.Service
}

// NewMeetingHandler creates a new MeetingHandler instance.
func NewMeetingHandler(logger *slog.Logger, svc service.Service) *MeetingHandler {
	return &MeetingHandler{
		logger:  logger,
		service: svc,
	}
}

// CreateMeetingRequest defines the JSON payload for creating a meeting.
type CreateMeetingRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

const maxJSONBodyBytes = 4096

// CreateMeeting handles POST /api/v1/meetings.
func (h *MeetingHandler) CreateMeeting(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	var req CreateMeetingRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
		var maxBytesErr *http.MaxBytesError
		if err := json.NewDecoder(r.Body).Decode(&req); errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 4KB limit")
			return
		}
	}

	meeting, err := h.service.CreateMeeting(r.Context(), userID, req.Title, req.Description)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"meeting": meeting,
	})
}

// GetMeeting handles GET /api/v1/meetings/{id}.
func (h *MeetingHandler) GetMeeting(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier is required")
		return
	}

	userID := middleware.UserIDFromContext(r.Context())
	meeting, err := h.service.GetMeeting(r.Context(), id, userID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"meeting": meeting,
	})
}

// JoinMeetingRequest defines the optional body for join, including display name.
type JoinMeetingRequest struct {
	Name string `json:"name"`
}

// JoinMeeting handles POST /api/v1/meetings/{id}/join (authenticated only per ADR 0004).
func (h *MeetingHandler) JoinMeeting(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier is required")
		return
	}

	var req JoinMeetingRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
		var maxBytesErr *http.MaxBytesError
		if err := json.NewDecoder(r.Body).Decode(&req); errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 4KB limit")
			return
		}
	}

	identity := &domain.UserIdentity{
		UserID: userID,
		Name:   strings.TrimSpace(req.Name),
	}

	res, err := h.service.JoinMeeting(r.Context(), id, identity)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, res)
}

// EndMeeting handles POST /api/v1/meetings/{id}/end.
func (h *MeetingHandler) EndMeeting(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier is required")
		return
	}

	if err := h.service.EndMeeting(r.Context(), id, userID); err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ended",
	})
}

// LeaveMeeting handles POST /api/v1/meetings/{id}/leave.
func (h *MeetingHandler) LeaveMeeting(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier is required")
		return
	}

	userID := middleware.UserIDFromContext(r.Context())
	if userID != "" {
		if err := h.service.LeaveMeeting(r.Context(), id, userID); err != nil && !errors.Is(err, domain.ErrMeetingNotFound) {
			h.handleError(w, err)
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "left",
	})
}

// ListUserMeetings handles GET /api/v1/meetings.
func (h *MeetingHandler) ListUserMeetings(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	meetings, err := h.service.ListUserMeetings(r.Context(), userID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"meetings": meetings,
	})
}

// MuteParticipant handles POST /api/v1/meetings/{id}/participants/{userId}/mute.
func (h *MeetingHandler) MuteParticipant(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.UserIDFromContext(r.Context())
	if actorID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	targetUserID := r.PathValue("userId")
	if id == "" || targetUserID == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting and participant identifiers are required")
		return
	}

	if err := h.service.MuteParticipant(r.Context(), id, actorID, targetUserID); err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "muted",
	})
}

// RemoveParticipant handles POST /api/v1/meetings/{id}/participants/{userId}/remove.
func (h *MeetingHandler) RemoveParticipant(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.UserIDFromContext(r.Context())
	if actorID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	targetUserID := r.PathValue("userId")
	if id == "" || targetUserID == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting and participant identifiers are required")
		return
	}

	if err := h.service.RemoveParticipant(r.Context(), id, actorID, targetUserID); err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": "removed",
	})
}

// UpdateSettingsRequest defines the payload for PATCH /api/v1/meetings/{id}/settings.
type UpdateSettingsRequest struct {
	AllowScreenShare *bool `json:"allow_screen_share"`
}

// UpdateSettings handles PATCH /api/v1/meetings/{id}/settings.
func (h *MeetingHandler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.UserIDFromContext(r.Context())
	if actorID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier is required")
		return
	}

	var req UpdateSettingsRequest
	if r.Body == nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "allow_screen_share is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var maxBytesErr *http.MaxBytesError
	if err := dec.Decode(&req); err != nil {
		if errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 4KB limit")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "invalid json payload")
		return
	}
	if req.AllowScreenShare == nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "allow_screen_share is required")
		return
	}

	meeting, err := h.service.UpdateScreenSharePolicy(r.Context(), id, actorID, *req.AllowScreenShare)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"meeting": meeting,
	})
}

func (h *MeetingHandler) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrWaitingForHost):
		writeJSONError(w, http.StatusPreconditionFailed, "waiting_for_host", "waiting for host to start the meeting")
	case errors.Is(err, domain.ErrMeetingEnded):
		writeJSONError(w, http.StatusGone, "meeting_ended", "meeting has ended")
	case errors.Is(err, domain.ErrMeetingNotActive):
		writeJSONError(w, http.StatusConflict, "meeting_not_active", "meeting is not active")
	case errors.Is(err, domain.ErrMeetingNotFound):
		writeJSONError(w, http.StatusNotFound, "meeting_not_found", "meeting not found")
	case errors.Is(err, domain.ErrParticipantRemoved):
		writeJSONError(w, http.StatusForbidden, "participant_removed", "you have been removed from this meeting")
	case errors.Is(err, domain.ErrCannotTargetHost):
		writeJSONError(w, http.StatusBadRequest, "cannot_target_host", "host cannot perform this action on themselves")
	case errors.Is(err, domain.ErrMediaServerUnavailable):
		writeJSONError(w, http.StatusBadGateway, "media_server_error", "unable to reach media server; please try again")
	case errors.Is(err, domain.ErrForbidden):
		writeJSONError(w, http.StatusForbidden, "forbidden", "host authority required")
	case errors.Is(err, domain.ErrUnauthorized):
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, domain.ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, "invalid_input", err.Error())
	default:
		h.logger.Error("internal server error", slog.String("error", err.Error()))
		writeJSONError(w, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, statusCode int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":   code,
		"code":    code,
		"message": message,
	})
}

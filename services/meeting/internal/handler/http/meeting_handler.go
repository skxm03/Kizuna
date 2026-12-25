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
	logger     *slog.Logger
	service    service.Service
	jwtSecret  []byte
}

// NewMeetingHandler creates a new MeetingHandler instance.
func NewMeetingHandler(logger *slog.Logger, svc service.Service, jwtSecret []byte) *MeetingHandler {
	return &MeetingHandler{
		logger:    logger,
		service:   svc,
		jwtSecret: jwtSecret,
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

	meeting, err := h.service.GetMeeting(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"meeting": meeting,
	})
}

// JoinMeetingRequest defines optional body for join, including guest name.
type JoinMeetingRequest struct {
	Name string `json:"name"`
}

// JoinMeeting handles POST /api/v1/meetings/{id}/join.
func (h *MeetingHandler) JoinMeeting(w http.ResponseWriter, r *http.Request) {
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

	// Extract user ID from auth context or cookie if present
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		// Fallback check cookie directly in case optional auth was used
		if tokenStr := middleware.ExtractToken(r); tokenStr != "" {
			if uid, err := middleware.VerifyToken(tokenStr, h.jwtSecret); err == nil {
				userID = uid
			}
		}
	}

	identity := &domain.UserIdentity{
		UserID:  userID,
		Name:    strings.TrimSpace(req.Name),
		IsGuest: userID == "",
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
		_ = h.service.LeaveMeeting(r.Context(), id, userID)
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

func (h *MeetingHandler) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrWaitingForHost):
		writeJSONError(w, http.StatusPreconditionFailed, "waiting_for_host", "waiting for host to start the meeting")
	case errors.Is(err, domain.ErrMeetingEnded):
		writeJSONError(w, http.StatusGone, "meeting_ended", "meeting has ended")
	case errors.Is(err, domain.ErrMeetingNotFound):
		writeJSONError(w, http.StatusNotFound, "meeting_not_found", "meeting not found")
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
		"code":    code,
		"message": message,
	})
}

package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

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
	Title           string  `json:"title"`
	Description     string  `json:"description"`
	ScheduledFor    *string `json:"scheduled_for,omitempty"`
	DurationMinutes *int    `json:"duration_minutes,omitempty"`
	AccessMode      string  `json:"access_mode,omitempty"`
	NotesMode       string  `json:"notes_mode,omitempty"`
}

const (
	maxJSONBodyBytes  = 4096
	maxNotesBodyBytes = 1 << 20 // 1 MB cap for compacted Yjs snapshot + Markdown
)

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
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 4KB limit")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "invalid_input", "invalid json payload")
			return
		}
	}

	var opts []service.CreateOption
	if req.ScheduledFor != nil && strings.TrimSpace(*req.ScheduledFor) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ScheduledFor))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid_input", "scheduled_for must be an RFC3339 timestamp")
			return
		}
		opts = append(opts, service.WithSchedule(parsed, req.DurationMinutes))
	} else if req.DurationMinutes != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "duration_minutes requires scheduled_for")
		return
	}

	if strings.TrimSpace(req.AccessMode) != "" {
		opts = append(opts, service.WithAccessMode(domain.AccessMode(strings.ToLower(strings.TrimSpace(req.AccessMode)))))
	}
	if strings.TrimSpace(req.NotesMode) != "" {
		opts = append(opts, service.WithNotesMode(domain.NotesMode(strings.ToLower(strings.TrimSpace(req.NotesMode)))))
	}

	meeting, err := h.service.CreateMeeting(r.Context(), userID, req.Title, req.Description, opts...)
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
		if errors.Is(err, domain.ErrApprovalRequired) {
			writeJSON(w, http.StatusAccepted, map[string]string{
				"status":  "pending_approval",
				"code":    "pending_approval",
				"message": "waiting for host approval",
			})
			return
		}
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

	status := "left"
	userID := middleware.UserIDFromContext(r.Context())
	if userID != "" {
		ended, err := h.service.LeaveMeeting(r.Context(), id, userID)
		if err != nil && !errors.Is(err, domain.ErrMeetingNotFound) {
			h.handleError(w, err)
			return
		}
		if ended {
			status = "ended"
		}
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status": status,
	})
}

// ListUserMeetings handles GET /api/v1/meetings.
// Supports optional query params: status (open|ended|all), limit (1..50), offset (0..1000).
func (h *MeetingHandler) ListUserMeetings(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	q := r.URL.Query()
	filter := domain.ListMeetingsFilter{
		Status: domain.ListMeetingsStatus(strings.TrimSpace(q.Get("status"))),
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid_input", "limit must be a positive integer")
			return
		}
		filter.Limit = parsed
	}
	if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid_input", "offset must be a non-negative integer")
			return
		}
		filter.Offset = parsed
	}

	page, err := h.service.ListUserMeetings(r.Context(), userID, filter)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, page)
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
	AllowScreenShare *bool   `json:"allow_screen_share,omitempty"`
	AccessMode       *string `json:"access_mode,omitempty"`
	NotesMode        *string `json:"notes_mode,omitempty"`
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
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "at least one setting is required")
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
	if req.AllowScreenShare == nil && req.AccessMode == nil && req.NotesMode == nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "allow_screen_share, access_mode, or notes_mode is required")
		return
	}

	var parsedMode *domain.AccessMode
	if req.AccessMode != nil {
		m := domain.AccessMode(strings.ToLower(strings.TrimSpace(*req.AccessMode)))
		parsedMode = &m
	}

	var parsedNotesMode *domain.NotesMode
	if req.NotesMode != nil {
		m := domain.NotesMode(strings.ToLower(strings.TrimSpace(*req.NotesMode)))
		parsedNotesMode = &m
	}

	meeting, err := h.service.UpdateMeetingSettings(r.Context(), id, actorID, req.AllowScreenShare, parsedMode, parsedNotesMode)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"meeting": meeting,
	})
}

// ListJoinRequests handles GET /api/v1/meetings/{id}/join-requests (Host only).
func (h *MeetingHandler) ListJoinRequests(w http.ResponseWriter, r *http.Request) {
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

	reqs, err := h.service.ListPendingJoinRequests(r.Context(), id, actorID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"requests": reqs,
	})
}

type decideJoinRequestBody struct {
	Decision string `json:"decision"`
}

// DecideJoinRequest handles POST /api/v1/meetings/{id}/join-requests/{userId} (Host only).
func (h *MeetingHandler) DecideJoinRequest(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.UserIDFromContext(r.Context())
	if actorID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	targetUserID := r.PathValue("userId")
	if id == "" || targetUserID == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting and user identifiers are required")
		return
	}

	var body decideJoinRequestBody
	if r.Body == nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "decision is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "invalid json payload")
		return
	}

	req, err := h.service.DecideJoinRequest(r.Context(), id, actorID, targetUserID, body.Decision)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"request": req,
	})
}

// GetNotes handles GET /api/v1/meetings/{id}/notes.
func (h *MeetingHandler) GetNotes(w http.ResponseWriter, r *http.Request) {
	viewerID := middleware.UserIDFromContext(r.Context())
	if viewerID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier is required")
		return
	}

	view, err := h.service.GetMeetingNotes(r.Context(), id, viewerID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"notes": view,
	})
}

type saveNotesRequest struct {
	YjsStateB64     string `json:"yjs_state_b64"`
	ContentMarkdown string `json:"content_markdown"`
}

// SaveNotes handles PUT /api/v1/meetings/{id}/notes.
func (h *MeetingHandler) SaveNotes(w http.ResponseWriter, r *http.Request) {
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

	if r.Body == nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "notes payload is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxNotesBodyBytes)
	var req saveNotesRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var maxBytesErr *http.MaxBytesError
	if err := dec.Decode(&req); err != nil {
		if errors.As(err, &maxBytesErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "notes payload exceeds 1MB limit")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "invalid json payload")
		return
	}

	var yjsBytes []byte
	if req.YjsStateB64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(req.YjsStateB64)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid_input", "yjs_state_b64 must be valid base64")
			return
		}
		yjsBytes = decoded
	}

	saved, err := h.service.SaveMeetingNotes(r.Context(), id, actorID, yjsBytes, req.ContentMarkdown)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"updated_at": saved.UpdatedAt,
		"updated_by": saved.UpdatedBy,
	})
}

// GrantNoteEditor handles PUT /api/v1/meetings/{id}/notes/editors/{userId} (Host only).
func (h *MeetingHandler) GrantNoteEditor(w http.ResponseWriter, r *http.Request) {
	h.setNoteEditor(w, r, true)
}

// RevokeNoteEditor handles DELETE /api/v1/meetings/{id}/notes/editors/{userId} (Host only).
func (h *MeetingHandler) RevokeNoteEditor(w http.ResponseWriter, r *http.Request) {
	h.setNoteEditor(w, r, false)
}

func (h *MeetingHandler) setNoteEditor(w http.ResponseWriter, r *http.Request, canEdit bool) {
	actorID := middleware.UserIDFromContext(r.Context())
	if actorID == "" {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}

	id := r.PathValue("id")
	targetID := r.PathValue("userId")
	if id == "" || targetID == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_input", "meeting identifier and target user id are required")
		return
	}

	editors, err := h.service.SetMeetingNoteEditor(r.Context(), id, actorID, targetID, canEdit)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"editors": editors,
	})
}

func (h *MeetingHandler) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotesDisabled):
		writeJSONError(w, http.StatusForbidden, "notes_disabled", "notes are turned off for this meeting")
	case errors.Is(err, domain.ErrNotesReadOnly):
		writeJSONError(w, http.StatusForbidden, "notes_read_only", "you do not have permission to edit notes")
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
	case errors.Is(err, domain.ErrJoinDenied):
		writeJSONError(w, http.StatusForbidden, "join_denied", "the host declined your request to join")
	case errors.Is(err, domain.ErrJoinRequestNotFound):
		writeJSONError(w, http.StatusNotFound, "join_request_not_found", "join request not found")
	case errors.Is(err, domain.ErrTooManyJoinRequests):
		writeJSONError(w, http.StatusTooManyRequests, "too_many_join_requests", "too many pending join requests for this meeting")
	case errors.Is(err, domain.ErrCannotTargetHost):
		writeJSONError(w, http.StatusBadRequest, "cannot_target_host", "host cannot perform this action on themselves")
	case errors.Is(err, domain.ErrMediaServerUnavailable):
		writeJSONError(w, http.StatusBadGateway, "media_server_error", "unable to reach media server; please try again")
	case errors.Is(err, domain.ErrForbidden):
		writeJSONError(w, http.StatusForbidden, "forbidden", "host authority required")
	case errors.Is(err, domain.ErrUnauthorized):
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, domain.ErrTooManyMeetings):
		writeJSONError(w, http.StatusTooManyRequests, "too_many_meetings", "maximum open meetings limit reached; end an existing meeting first")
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

package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/events"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
)

// JoinResponse represents the payload returned after a successful meeting join.
type JoinResponse struct {
	Meeting         *domain.Meeting `json:"meeting"`
	Token           string          `json:"token"`
	RealtimeToken   string          `json:"realtime_token,omitempty"`
	LiveKitURL      string          `json:"livekit_url"`
	Role            string          `json:"role"` // "host" | "attendee"
	Identity        string          `json:"identity"`
	ParticipantName string          `json:"participant_name"`
}

const (
	DefaultDurationMinutes = 60
	MaxOpenMeetingsPerHost = 50
	MaxPendingJoinRequests = 50
	MaxListOffset          = 1000
	MaxNotesYjsBytes       = 512 * 1024 // 512 KB compacted Yjs state cap
	MaxNotesMarkdownBytes  = 200 * 1024 // 200 KB Markdown snapshot cap
)

type createOptions struct {
	scheduledFor    *time.Time
	durationMinutes *int
	accessMode      domain.AccessMode
	notesMode       domain.NotesMode
}

// CreateOption configures optional fields when creating a meeting.
type CreateOption func(*createOptions)

// WithSchedule schedules a meeting for a future time with an optional duration in minutes (nil defaults to 60).
func WithSchedule(scheduledFor time.Time, durationMinutes *int) CreateOption {
	return func(o *createOptions) {
		t := scheduledFor.UTC()
		o.scheduledFor = &t
		if durationMinutes != nil {
			d := *durationMinutes
			o.durationMinutes = &d
		}
	}
}

// WithAccessMode sets the initial access mode ("open" or "approval") for a meeting.
func WithAccessMode(mode domain.AccessMode) CreateOption {
	return func(o *createOptions) {
		o.accessMode = mode
	}
}

// WithNotesMode sets the initial collaborative notes mode ("off", "host_only", or "all").
func WithNotesMode(mode domain.NotesMode) CreateOption {
	return func(o *createOptions) {
		o.notesMode = mode
	}
}

// Service defines meeting business capabilities.
type Service interface {
	CreateMeeting(ctx context.Context, hostID, title, description string, opts ...CreateOption) (*domain.Meeting, error)
	GetMeeting(ctx context.Context, idOrRoomName, viewerUserID string) (*domain.Meeting, error)
	JoinMeeting(ctx context.Context, idOrRoomName string, identity *domain.UserIdentity) (*JoinResponse, error)
	EndMeeting(ctx context.Context, idOrRoomName, userID string) error
	LeaveMeeting(ctx context.Context, idOrRoomName, userID string) (bool, error)
	ListUserMeetings(ctx context.Context, userID string, filter domain.ListMeetingsFilter) (*domain.ListMeetingsPage, error)
	MuteParticipant(ctx context.Context, idOrRoomName, actorID, targetUserID string) error
	RemoveParticipant(ctx context.Context, idOrRoomName, actorID, targetUserID string) error
	UpdateScreenSharePolicy(ctx context.Context, idOrRoomName, actorID string, allow bool) (*domain.Meeting, error)
	UpdateMeetingSettings(ctx context.Context, idOrRoomName, actorID string, allowScreenShare *bool, accessMode *domain.AccessMode, notesMode *domain.NotesMode) (*domain.Meeting, error)
	GetMeetingNotes(ctx context.Context, idOrRoomName, viewerUserID string) (*domain.NotesView, error)
	SaveMeetingNotes(ctx context.Context, idOrRoomName, actorID string, yjsState []byte, contentMarkdown string) (*domain.MeetingNotes, error)
	SetMeetingNoteEditor(ctx context.Context, idOrRoomName, actorID, targetUserID string, canEdit bool) ([]string, error)
	ListPendingJoinRequests(ctx context.Context, idOrRoomName, actorID string) ([]*domain.JoinRequest, error)
	DecideJoinRequest(ctx context.Context, idOrRoomName, actorID, targetUserID, decision string) (*domain.JoinRequest, error)
	HandleLiveKitWebhook(ctx context.Context, evt *livekit.WebhookEvent) error
}

// MeetingServiceOption configures optional dependencies on MeetingService.
type MeetingServiceOption func(*MeetingService)

// WithRoomManager attaches a LiveKit RoomManager for room and participant moderation.
func WithRoomManager(rm livekit.RoomManager) MeetingServiceOption {
	return func(s *MeetingService) {
		s.roomManager = rm
	}
}

// WithControlPublisher attaches a Control Event publisher for services/realtime sync (ADR 0005).
func WithControlPublisher(pub events.Publisher) MeetingServiceOption {
	return func(s *MeetingService) {
		s.controlPub = pub
	}
}

const (
	realtimeKeyDomain = "kizuna:realtime:v1"
	realtimeAudience  = "kizuna-realtime"
)

// DeriveRealtimeSecret derives a domain-separated HMAC key from JWT_SECRET so
// Realtime Tokens can never be replayed as REST API/meeting Bearer access tokens.
func DeriveRealtimeSecret(jwtSecret []byte) []byte {
	if len(jwtSecret) == 0 {
		return nil
	}
	mac := hmac.New(sha256.New, jwtSecret)
	mac.Write([]byte(realtimeKeyDomain))
	return mac.Sum(nil)
}

// WithRealtimeSecret configures the derived HMAC secret used to mint room-scoped Realtime Tokens (ADR 0004).
func WithRealtimeSecret(secret []byte) MeetingServiceOption {
	return func(s *MeetingService) {
		if len(secret) > 0 {
			s.realtimeSecret = DeriveRealtimeSecret(secret)
		}
	}
}

// MeetingService implements Service.
type MeetingService struct {
	repo           repository.Repository
	tokenProvider  livekit.TokenProvider
	roomManager    livekit.RoomManager
	controlPub     events.Publisher
	realtimeSecret []byte
	livekitURL     string
}

// NewMeetingService initializes a new MeetingService.
func NewMeetingService(repo repository.Repository, tokenProvider livekit.TokenProvider, livekitURL string, opts ...MeetingServiceOption) *MeetingService {
	svc := &MeetingService{
		repo:          repo,
		tokenProvider: tokenProvider,
		livekitURL:    livekitURL,
	}
	for _, opt := range opts {
		opt(svc)
	}
	return svc
}

func (s *MeetingService) CreateMeeting(ctx context.Context, hostID, title, description string, opts ...CreateOption) (*domain.Meeting, error) {
	if hostID == "" {
		return nil, domain.ErrUnauthorized
	}

	var cfg createOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	now := time.Now().UTC()
	durationMinutes := DefaultDurationMinutes
	if cfg.durationMinutes != nil {
		durationMinutes = *cfg.durationMinutes
	}
	if durationMinutes < 15 || durationMinutes > 480 {
		return nil, fmt.Errorf("%w: duration_minutes must be between 15 and 480", domain.ErrInvalidInput)
	}

	if cfg.scheduledFor != nil {
		if cfg.scheduledFor.Before(now.Add(-5 * time.Minute)) {
			return nil, fmt.Errorf("%w: scheduled_for must be in the future", domain.ErrInvalidInput)
		}
		if cfg.scheduledFor.After(now.Add(366 * 24 * time.Hour)) {
			return nil, fmt.Errorf("%w: scheduled_for cannot be more than 1 year in the future", domain.ErrInvalidInput)
		}
	}

	accessMode := cfg.accessMode
	if accessMode == "" {
		accessMode = domain.AccessModeOpen
	}
	if accessMode != domain.AccessModeOpen && accessMode != domain.AccessModeApproval {
		return nil, fmt.Errorf("%w: access_mode must be open or approval", domain.ErrInvalidInput)
	}

	notesMode := cfg.notesMode
	if notesMode == "" {
		notesMode = domain.NotesModeHostOnly
	}
	if !notesMode.IsValid() {
		return nil, fmt.Errorf("%w: notes_mode must be off, host_only, or all", domain.ErrInvalidInput)
	}

	openCount, err := s.repo.CountOpenMeetingsByHost(ctx, hostID)
	if err != nil {
		return nil, fmt.Errorf("failed to check open meeting limit: %w", err)
	}
	if openCount >= MaxOpenMeetingsPerHost {
		return nil, domain.ErrTooManyMeetings
	}

	trimmedTitle := truncateRunes(strings.TrimSpace(title), 120)
	if trimmedTitle == "" {
		trimmedTitle = "Untitled Meeting"
	}

	meeting := &domain.Meeting{
		ID:               newUUID(),
		Title:            trimmedTitle,
		Description:      truncateRunes(strings.TrimSpace(description), 500),
		HostID:           hostID,
		Status:           domain.StatusScheduled,
		RoomName:         domain.GenerateRoomSlug(),
		AllowScreenShare: true,
		AccessMode:       accessMode,
		NotesMode:        notesMode,
		ScheduledFor:     cfg.scheduledFor,
		DurationMinutes:  durationMinutes,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if err := s.repo.CreateMeeting(ctx, meeting); err != nil {
		return nil, fmt.Errorf("failed to persist meeting: %w", err)
	}

	// Prime Redis notes_mode mirror when created with a non-default mode ("all"/"off")
	// so services/realtime enforces it from the first WebSocket connection.
	if meeting.NotesMode != domain.NotesModeHostOnly {
		s.publishControlBestEffort(ctx, &events.ControlEvent{
			Type:      events.TypeNotesPolicy,
			Room:      meeting.RoomName,
			ActorID:   meeting.HostID,
			NotesMode: string(meeting.NotesMode),
		})
	}

	return meeting, nil
}

func (s *MeetingService) GetMeeting(ctx context.Context, idOrRoomName, viewerUserID string) (*domain.Meeting, error) {
	if idOrRoomName == "" {
		return nil, domain.ErrInvalidInput
	}
	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if viewerUserID != "" && viewerUserID != meeting.HostID {
		removed, err := s.repo.IsParticipantRemoved(ctx, meeting.ID, viewerUserID)
		if err != nil {
			return nil, fmt.Errorf("failed to check participant removal: %w", err)
		}
		if removed {
			return nil, domain.ErrParticipantRemoved
		}
	}
	return meeting, nil
}

func (s *MeetingService) JoinMeeting(ctx context.Context, idOrRoomName string, identity *domain.UserIdentity) (*JoinResponse, error) {
	if idOrRoomName == "" || identity == nil {
		return nil, domain.ErrInvalidInput
	}

	// ADR 0004: All meeting participants must be authenticated (no unauthenticated guests).
	if identity.UserID == "" {
		return nil, domain.ErrUnauthorized
	}

	if len(s.realtimeSecret) == 0 {
		return nil, fmt.Errorf("realtime token secret is not configured")
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}

	if meeting.Status == domain.StatusEnded {
		return nil, domain.ErrMeetingEnded
	}

	isHost := identity.UserID == meeting.HostID

	// Permanent meeting-scoped Removal check (ADR 0005)
	if !isHost {
		removed, err := s.repo.IsParticipantRemoved(ctx, meeting.ID, identity.UserID)
		if err != nil {
			return nil, fmt.Errorf("failed to check participant removal: %w", err)
		}
		if removed {
			return nil, domain.ErrParticipantRemoved
		}
	}

	// Gating: Meeting starts ONLY when the host joins.
	// Attendees attempting to join beforehand receive ErrWaitingForHost.
	if meeting.Status == domain.StatusScheduled {
		if !isHost {
			return nil, domain.ErrWaitingForHost
		}

		// Host is joining: activate meeting
		now := time.Now()
		if err := s.repo.UpdateMeetingStatus(ctx, meeting.ID, domain.StatusActive, &now, nil); err != nil {
			return nil, fmt.Errorf("failed to activate meeting: %w", err)
		}
		meeting.Status = domain.StatusActive
		meeting.StartedAt = &now
		meeting.EmptySince = nil

		// Best-effort CreateRoom with 60s departure_timeout prevents SFU Room SID churn
		// during quick refreshes while Postgres empty_since enforces the 5m grace period (ADR 0006).
		if s.roomManager != nil {
			if err := s.roomManager.CreateRoom(ctx, meeting.RoomName, 300, 60); err != nil {
				slog.Warn("best-effort LiveKit CreateRoom failed",
					slog.String("meeting_id", meeting.ID),
					slog.String("room_name", meeting.RoomName),
					slog.String("error", err.Error()),
				)
			}
		}
	}

	participantUserID := identity.UserID
	resolvedName := strings.TrimSpace(identity.Name)
	if dbName, err := s.repo.GetUserDisplayName(ctx, participantUserID); err == nil && strings.TrimSpace(dbName) != "" {
		// Authoritative display name from users table prevents attendee name spoofing
		resolvedName = strings.TrimSpace(dbName)
	}
	participantName := truncateRunes(resolvedName, 80)
	if participantName == "" {
		if isHost {
			participantName = "Host"
		} else {
			participantName = "Attendee"
		}
	}

	// Host approval gate (when meeting access_mode is "approval"):
	// Previously admitted attendees (approved request or already joined before locking) bypass the lobby.
	if !isHost && meeting.AccessMode == domain.AccessModeApproval {
		existingReq, err := s.repo.GetJoinRequest(ctx, meeting.ID, participantUserID)
		if err != nil {
			return nil, fmt.Errorf("failed to check join request: %w", err)
		}
		if existingReq != nil {
			switch existingReq.Status {
			case domain.JoinRequestApproved:
				// Admitted by host; continue joining.
			case domain.JoinRequestDenied:
				return nil, domain.ErrJoinDenied
			default:
				return nil, domain.ErrApprovalRequired
			}
		} else {
			alreadyJoined, err := s.repo.HasParticipantJoined(ctx, meeting.ID, participantUserID)
			if err != nil {
				return nil, fmt.Errorf("failed to check participant history: %w", err)
			}
			if !alreadyJoined {
				pendingCount, err := s.repo.CountPendingJoinRequests(ctx, meeting.ID)
				if err != nil {
					return nil, fmt.Errorf("failed to count pending join requests: %w", err)
				}
				if pendingCount >= MaxPendingJoinRequests {
					return nil, domain.ErrTooManyJoinRequests
				}
				now := time.Now().UTC()
				createdNew, err := s.repo.UpsertPendingJoinRequest(ctx, &domain.JoinRequest{
					MeetingID:   meeting.ID,
					UserID:      participantUserID,
					DisplayName: participantName,
					Status:      domain.JoinRequestPending,
					CreatedAt:   now,
					UpdatedAt:   now,
				})
				if err != nil {
					return nil, fmt.Errorf("failed to record join request: %w", err)
				}
				if createdNew {
					s.publishControlBestEffort(ctx, &events.ControlEvent{
						Type:          events.TypeJoinRequested,
						Room:          meeting.RoomName,
						ActorID:       participantUserID,
						TargetID:      meeting.HostID,
						RequesterID:   participantUserID,
						RequesterName: participantName,
					})
				}
				return nil, domain.ErrApprovalRequired
			}
		}
	}

	role := "attendee"
	if isHost {
		role = "host"
	}

	// Atomically verify the meeting is still active and clear empty_since BEFORE inserting
	// the participant row or minting tokens, closing the Join vs End/Sweeper TOCTOU race.
	stillActive, err := s.repo.ClearEmptySinceIfActive(ctx, meeting.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to verify active meeting state: %w", err)
	}
	if !stillActive {
		return nil, domain.ErrMeetingEnded
	}
	meeting.EmptySince = nil

	participant := &domain.Participant{
		ID:        newUUID(),
		MeetingID: meeting.ID,
		UserID:    participantUserID,
		Role:      role,
		JoinedAt:  time.Now(),
	}
	if err := s.repo.RecordParticipantJoin(ctx, participant); err != nil {
		return nil, fmt.Errorf("failed to record participant join: %w", err)
	}

	// Mint LiveKit Join Token (server-only RoomAdmin; enforce Screen Share Policy for Attendees)
	allowScreenShare := isHost || meeting.AllowScreenShare
	token, err := s.tokenProvider.CreateJoinToken(ctx, meeting.RoomName, participantUserID, participantName, allowScreenShare)
	if err != nil {
		return nil, fmt.Errorf("failed to mint livekit join token: %w", err)
	}

	// Mint room-scoped Realtime Token for WebSocket authentication (ADR 0004)
	realtimeToken, err := mintRealtimeToken(s.realtimeSecret, meeting.RoomName, participantUserID, participantName, role, 6*time.Hour)
	if err != nil {
		return nil, fmt.Errorf("failed to mint realtime token: %w", err)
	}

	return &JoinResponse{
		Meeting:         meeting,
		Token:           token,
		RealtimeToken:   realtimeToken,
		LiveKitURL:      s.livekitURL,
		Role:            role,
		Identity:        participantUserID,
		ParticipantName: participantName,
	}, nil
}

func (s *MeetingService) EndMeeting(ctx context.Context, idOrRoomName, userID string) error {
	if idOrRoomName == "" || userID == "" {
		return domain.ErrInvalidInput
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return err
	}

	// Host authority check
	if meeting.HostID != userID {
		return domain.ErrForbidden
	}
	if meeting.Status == domain.StatusEnded {
		return nil
	}

	now := time.Now()
	if err := s.repo.UpdateMeetingStatus(ctx, meeting.ID, domain.StatusEnded, nil, &now); err != nil {
		return err
	}
	_ = s.repo.CloseAllOpenParticipants(ctx, meeting.ID, now)

	s.publishControlBestEffort(ctx, &events.ControlEvent{
		Type:    events.TypeMeetingEnded,
		Room:    meeting.RoomName,
		ActorID: userID,
	})

	// Best-effort LiveKit room teardown so connected peers receive ROOM_DELETED.
	// DB state is authoritative: a LiveKit outage must not block the host from ending a meeting.
	if s.roomManager != nil {
		if err := s.roomManager.DeleteRoom(ctx, meeting.RoomName); err != nil {
			slog.Warn("best-effort LiveKit DeleteRoom failed",
				slog.String("meeting_id", meeting.ID),
				slog.String("room_name", meeting.RoomName),
				slog.String("error", err.Error()),
			)
		}
	}

	return nil
}

func (s *MeetingService) authorizeActiveHostTarget(ctx context.Context, idOrRoomName, actorID, targetUserID string) (*domain.Meeting, error) {
	if idOrRoomName == "" || actorID == "" || !domain.IsValidUUID(targetUserID) {
		return nil, domain.ErrInvalidInput
	}
	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != actorID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status != domain.StatusActive {
		return nil, domain.ErrMeetingNotActive
	}
	if targetUserID == meeting.HostID {
		return nil, domain.ErrCannotTargetHost
	}
	return meeting, nil
}

func (s *MeetingService) MuteParticipant(ctx context.Context, idOrRoomName, actorID, targetUserID string) error {
	meeting, err := s.authorizeActiveHostTarget(ctx, idOrRoomName, actorID, targetUserID)
	if err != nil {
		return err
	}

	// Mute has no durable DB state: fail loudly if LiveKit cannot enforce the mute (ADR 0005).
	if s.roomManager != nil {
		if err := s.roomManager.MuteParticipantAudio(ctx, meeting.RoomName, targetUserID); err != nil {
			slog.Warn("LiveKit MuteParticipantAudio failed",
				slog.String("meeting_id", meeting.ID),
				slog.String("room_name", meeting.RoomName),
				slog.String("target_user_id", targetUserID),
				slog.String("error", err.Error()),
			)
			return fmt.Errorf("%w: %v", domain.ErrMediaServerUnavailable, err)
		}
	}

	s.publishControlBestEffort(ctx, &events.ControlEvent{
		Type:     events.TypeParticipantMuted,
		Room:     meeting.RoomName,
		ActorID:  actorID,
		TargetID: targetUserID,
	})
	return nil
}

func (s *MeetingService) RemoveParticipant(ctx context.Context, idOrRoomName, actorID, targetUserID string) error {
	meeting, err := s.authorizeActiveHostTarget(ctx, idOrRoomName, actorID, targetUserID)
	if err != nil {
		return err
	}

	now := time.Now()
	if err := s.repo.RecordParticipantRemoval(ctx, meeting.ID, targetUserID, actorID, now); err != nil {
		return fmt.Errorf("failed to record participant removal: %w", err)
	}
	_, _ = s.repo.RecordParticipantLeave(ctx, meeting.ID, targetUserID, now)

	s.publishControlBestEffort(ctx, &events.ControlEvent{
		Type:     events.TypeParticipantRemoved,
		Room:     meeting.RoomName,
		ActorID:  actorID,
		TargetID: targetUserID,
	})

	// Best-effort LiveKit disconnect: Postgres removal + Redis WS revocation are authoritative.
	if s.roomManager != nil {
		if err := s.roomManager.RemoveParticipant(ctx, meeting.RoomName, targetUserID); err != nil {
			slog.Warn("best-effort LiveKit RemoveParticipant failed",
				slog.String("meeting_id", meeting.ID),
				slog.String("room_name", meeting.RoomName),
				slog.String("target_user_id", targetUserID),
				slog.String("error", err.Error()),
			)
		}
	}

	return nil
}

func (s *MeetingService) UpdateScreenSharePolicy(ctx context.Context, idOrRoomName, actorID string, allow bool) (*domain.Meeting, error) {
	return s.UpdateMeetingSettings(ctx, idOrRoomName, actorID, &allow, nil, nil)
}

func (s *MeetingService) UpdateMeetingSettings(ctx context.Context, idOrRoomName, actorID string, allowScreenShare *bool, accessMode *domain.AccessMode, notesMode *domain.NotesMode) (*domain.Meeting, error) {
	if idOrRoomName == "" || actorID == "" {
		return nil, domain.ErrInvalidInput
	}
	if allowScreenShare == nil && accessMode == nil && notesMode == nil {
		return nil, fmt.Errorf("%w: at least one setting is required", domain.ErrInvalidInput)
	}
	if accessMode != nil && *accessMode != domain.AccessModeOpen && *accessMode != domain.AccessModeApproval {
		return nil, fmt.Errorf("%w: access_mode must be open or approval", domain.ErrInvalidInput)
	}
	if notesMode != nil && !notesMode.IsValid() {
		return nil, fmt.Errorf("%w: notes_mode must be off, host_only, or all", domain.ErrInvalidInput)
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != actorID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status == domain.StatusEnded {
		return nil, domain.ErrMeetingEnded
	}

	if allowScreenShare != nil {
		allow := *allowScreenShare
		if err := s.repo.UpdateScreenSharePolicy(ctx, meeting.ID, allow); err != nil {
			return nil, err
		}
		meeting.AllowScreenShare = allow

		allowCopy := allow
		s.publishControlBestEffort(ctx, &events.ControlEvent{
			Type:             events.TypeScreenSharePolicy,
			Room:             meeting.RoomName,
			ActorID:          actorID,
			AllowScreenShare: &allowCopy,
		})

		if meeting.Status == domain.StatusActive && s.roomManager != nil {
			if err := s.roomManager.SetAttendeeScreenSharePolicy(ctx, meeting.RoomName, meeting.HostID, allow); err != nil {
				slog.Warn("best-effort LiveKit SetAttendeeScreenSharePolicy failed",
					slog.String("meeting_id", meeting.ID),
					slog.String("room_name", meeting.RoomName),
					slog.Bool("allow_screen_share", allow),
					slog.String("error", err.Error()),
				)
			}
		}
	}

	if accessMode != nil {
		mode := *accessMode
		if err := s.repo.UpdateAccessMode(ctx, meeting.ID, mode); err != nil {
			return nil, err
		}
		meeting.AccessMode = mode

		s.publishControlBestEffort(ctx, &events.ControlEvent{
			Type:       events.TypeAccessModePolicy,
			Room:       meeting.RoomName,
			ActorID:    actorID,
			AccessMode: string(mode),
		})
	}

	if notesMode != nil {
		mode := *notesMode
		if err := s.repo.UpdateNotesMode(ctx, meeting.ID, mode); err != nil {
			return nil, err
		}
		meeting.NotesMode = mode

		s.publishControlBestEffort(ctx, &events.ControlEvent{
			Type:      events.TypeNotesPolicy,
			Room:      meeting.RoomName,
			ActorID:   actorID,
			NotesMode: string(mode),
		})
	}

	return meeting, nil
}

func (s *MeetingService) canUserEditNotes(ctx context.Context, meeting *domain.Meeting, userID string) (bool, error) {
	if meeting.Status == domain.StatusEnded {
		return false, nil
	}
	mode := meeting.NotesMode
	if mode == "" {
		mode = domain.NotesModeHostOnly
	}
	if mode == domain.NotesModeOff {
		return false, nil
	}
	if meeting.HostID == userID {
		return true, nil
	}
	if mode == domain.NotesModeAll {
		return true, nil
	}
	return s.repo.IsNoteEditor(ctx, meeting.ID, userID)
}

func (s *MeetingService) GetMeetingNotes(ctx context.Context, idOrRoomName, viewerUserID string) (*domain.NotesView, error) {
	if idOrRoomName == "" || viewerUserID == "" {
		return nil, domain.ErrInvalidInput
	}
	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != viewerUserID {
		removed, err := s.repo.IsParticipantRemoved(ctx, meeting.ID, viewerUserID)
		if err != nil {
			return nil, fmt.Errorf("failed to check participant removal: %w", err)
		}
		if removed {
			return nil, domain.ErrParticipantRemoved
		}
		joined, err := s.repo.HasParticipantJoined(ctx, meeting.ID, viewerUserID)
		if err != nil {
			return nil, fmt.Errorf("failed to check participant membership: %w", err)
		}
		if !joined {
			return nil, domain.ErrForbidden
		}
	}

	mode := meeting.NotesMode
	if mode == "" {
		mode = domain.NotesModeHostOnly
	}

	// When notes are turned off, non-hosts see a clean disabled state without leaking saved content.
	if mode == domain.NotesModeOff && meeting.HostID != viewerUserID {
		return &domain.NotesView{
			NotesMode: domain.NotesModeOff,
			CanEdit:   false,
			Editors:   []string{},
		}, nil
	}

	editors, err := s.repo.ListNoteEditors(ctx, meeting.ID)
	if err != nil {
		return nil, err
	}
	canEdit, err := s.canUserEditNotes(ctx, meeting, viewerUserID)
	if err != nil {
		return nil, err
	}
	notes, err := s.repo.GetMeetingNotes(ctx, meeting.ID)
	if err != nil {
		return nil, err
	}

	view := &domain.NotesView{
		NotesMode: mode,
		CanEdit:   canEdit,
		Editors:   editors,
	}
	if notes != nil {
		if len(notes.YjsState) > 0 {
			view.YjsStateB64 = base64.StdEncoding.EncodeToString(notes.YjsState)
		}
		view.ContentMarkdown = notes.ContentMarkdown
		view.UpdatedBy = notes.UpdatedBy
		t := notes.UpdatedAt
		view.UpdatedAt = &t
	}
	return view, nil
}

func (s *MeetingService) SaveMeetingNotes(ctx context.Context, idOrRoomName, actorID string, yjsState []byte, contentMarkdown string) (*domain.MeetingNotes, error) {
	if idOrRoomName == "" || actorID == "" {
		return nil, domain.ErrInvalidInput
	}
	if len(yjsState) > MaxNotesYjsBytes {
		return nil, fmt.Errorf("%w: yjs_state exceeds %d bytes", domain.ErrInvalidInput, MaxNotesYjsBytes)
	}
	if len(contentMarkdown) > MaxNotesMarkdownBytes {
		return nil, fmt.Errorf("%w: content_markdown exceeds %d bytes", domain.ErrInvalidInput, MaxNotesMarkdownBytes)
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.Status == domain.StatusEnded {
		return nil, domain.ErrMeetingEnded
	}
	if meeting.Status != domain.StatusActive {
		return nil, domain.ErrMeetingNotActive
	}
	mode := meeting.NotesMode
	if mode == "" {
		mode = domain.NotesModeHostOnly
	}
	if mode == domain.NotesModeOff {
		return nil, domain.ErrNotesDisabled
	}

	if meeting.HostID != actorID {
		removed, err := s.repo.IsParticipantRemoved(ctx, meeting.ID, actorID)
		if err != nil {
			return nil, fmt.Errorf("failed to check participant removal: %w", err)
		}
		if removed {
			return nil, domain.ErrParticipantRemoved
		}
		joined, err := s.repo.HasParticipantJoined(ctx, meeting.ID, actorID)
		if err != nil {
			return nil, fmt.Errorf("failed to check participant membership: %w", err)
		}
		if !joined {
			return nil, domain.ErrForbidden
		}
	}

	canEdit, err := s.canUserEditNotes(ctx, meeting, actorID)
	if err != nil {
		return nil, err
	}
	if !canEdit {
		return nil, domain.ErrNotesReadOnly
	}

	record := &domain.MeetingNotes{
		MeetingID:       meeting.ID,
		YjsState:        yjsState,
		ContentMarkdown: contentMarkdown,
		UpdatedBy:       actorID,
		UpdatedAt:       time.Now().UTC(),
	}
	if err := s.repo.UpsertMeetingNotes(ctx, record); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *MeetingService) SetMeetingNoteEditor(ctx context.Context, idOrRoomName, actorID, targetUserID string, canEdit bool) ([]string, error) {
	if idOrRoomName == "" || actorID == "" || !domain.IsValidUUID(targetUserID) {
		return nil, domain.ErrInvalidInput
	}
	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != actorID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status == domain.StatusEnded {
		return nil, domain.ErrMeetingEnded
	}
	if targetUserID == meeting.HostID {
		return nil, domain.ErrCannotTargetHost
	}

	if err := s.repo.SetNoteEditor(ctx, meeting.ID, targetUserID, actorID, canEdit); err != nil {
		return nil, err
	}

	allowCopy := canEdit
	s.publishControlBestEffort(ctx, &events.ControlEvent{
		Type:         events.TypeNotesEditorUpdated,
		Room:         meeting.RoomName,
		ActorID:      actorID,
		TargetID:     targetUserID,
		CanEditNotes: &allowCopy,
	})

	return s.repo.ListNoteEditors(ctx, meeting.ID)
}

func (s *MeetingService) ListPendingJoinRequests(ctx context.Context, idOrRoomName, actorID string) ([]*domain.JoinRequest, error) {
	if idOrRoomName == "" || actorID == "" {
		return nil, domain.ErrInvalidInput
	}
	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != actorID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status == domain.StatusEnded {
		return []*domain.JoinRequest{}, nil
	}
	reqs, err := s.repo.ListPendingJoinRequests(ctx, meeting.ID)
	if err != nil {
		return nil, err
	}
	if reqs == nil {
		reqs = []*domain.JoinRequest{}
	}
	return reqs, nil
}

func (s *MeetingService) DecideJoinRequest(ctx context.Context, idOrRoomName, actorID, targetUserID, decision string) (*domain.JoinRequest, error) {
	if idOrRoomName == "" || actorID == "" || !domain.IsValidUUID(targetUserID) {
		return nil, domain.ErrInvalidInput
	}
	var nextStatus domain.JoinRequestStatus
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "approve":
		nextStatus = domain.JoinRequestApproved
	case "deny":
		nextStatus = domain.JoinRequestDenied
	default:
		return nil, fmt.Errorf("%w: decision must be approve or deny", domain.ErrInvalidInput)
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != actorID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status == domain.StatusEnded {
		return nil, domain.ErrMeetingEnded
	}

	req, err := s.repo.DecideJoinRequest(ctx, meeting.ID, targetUserID, actorID, nextStatus, time.Now().UTC())
	if err != nil {
		return nil, err
	}

	s.publishControlBestEffort(ctx, &events.ControlEvent{
		Type:        events.TypeJoinRequestResolved,
		Room:        meeting.RoomName,
		ActorID:     actorID,
		TargetID:    meeting.HostID,
		RequesterID: targetUserID,
		Decision:    string(nextStatus),
	})
	return req, nil
}

func (s *MeetingService) publishControlBestEffort(ctx context.Context, evt *events.ControlEvent) {
	if s.controlPub == nil {
		return
	}
	if err := s.controlPub.Publish(ctx, evt); err != nil {
		slog.Warn("failed to publish realtime control event",
			slog.String("type", evt.Type),
			slog.String("room", evt.Room),
			slog.String("error", err.Error()),
		)
	}
}

func (s *MeetingService) LeaveMeeting(ctx context.Context, idOrRoomName, userID string) (bool, error) {
	if idOrRoomName == "" || userID == "" {
		return false, domain.ErrInvalidInput
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return false, err
	}
	if meeting.Status == domain.StatusEnded {
		return true, nil
	}

	now := time.Now()
	closed, err := s.repo.RecordParticipantLeave(ctx, meeting.ID, userID, now)
	if err != nil {
		return false, err
	}
	// Only an actual departing participant may close out the room (prevents non-participants
	// from force-ending an active room that is in its 5-minute reconnect grace period).
	if !closed {
		return false, nil
	}

	// If the last active participant explicitly leaves, end the meeting immediately.
	ended, err := s.repo.EndActiveMeetingIfNoActiveParticipants(ctx, meeting.ID, now)
	if err != nil {
		return false, err
	}
	if ended {
		s.publishControlBestEffort(ctx, &events.ControlEvent{
			Type:    events.TypeMeetingEnded,
			Room:    meeting.RoomName,
			ActorID: userID,
		})
		if s.roomManager != nil {
			if err := s.roomManager.DeleteRoom(ctx, meeting.RoomName); err != nil {
				slog.Warn("best-effort LiveKit DeleteRoom failed on last-participant leave",
					slog.String("meeting_id", meeting.ID),
					slog.String("room_name", meeting.RoomName),
					slog.String("error", err.Error()),
				)
			}
		}
	}
	return ended, nil
}

func isHandledWebhookEvent(eventType string) bool {
	switch eventType {
	case "room_started", "participant_joined", "participant_left", "participant_connection_aborted", "room_finished":
		return true
	default:
		return false
	}
}

func (s *MeetingService) HandleLiveKitWebhook(ctx context.Context, evt *livekit.WebhookEvent) error {
	if evt == nil || !isHandledWebhookEvent(evt.Event) {
		return nil
	}

	roomName := ""
	if evt.Room != nil {
		roomName = strings.TrimSpace(evt.Room.Name)
	}

	// Check dedupe first, but only persist event_id AFTER idempotent state mutations succeed
	// so a transient DB error (500) still allows LiveKit retries to apply the transition.
	if evt.ID != "" {
		seen, err := s.repo.HasWebhookEvent(ctx, evt.ID)
		if err != nil {
			return fmt.Errorf("check webhook event %s: %w", evt.ID, err)
		}
		if seen {
			return nil
		}
	}

	if roomName != "" {
		meeting, err := s.repo.GetMeetingByRoomName(ctx, roomName)
		if err != nil {
			if err != domain.ErrMeetingNotFound {
				return err
			}
		} else if meeting.Status != domain.StatusEnded {
			// Monotonic lifecycle: ended meetings never regress on delayed or replayed webhooks.
			eventTime := evt.EventTime()
			now := time.Now().UTC()

			switch evt.Event {
			case "room_started", "participant_joined":
				if err := s.repo.SetMeetingEmptySince(ctx, meeting.ID, nil); err != nil {
					return err
				}

			case "participant_left", "participant_connection_aborted":
				// Guard UUID format so non-UUID system/egress identities never cause PG 22P02 poison pills.
				if evt.Participant != nil && domain.IsValidUUID(evt.Participant.Identity) {
					if _, err := s.repo.RecordParticipantLeave(ctx, meeting.ID, evt.Participant.Identity, eventTime); err != nil {
						return err
					}
				}
				if evt.Room.NumParticipants == 0 {
					// Only mark empty if no newer open participant join exists (guards out-of-order delivery).
					if err := s.repo.MarkMeetingEmptyIfNoActiveParticipants(ctx, meeting.ID, now); err != nil {
						return err
					}
				}

			case "room_finished":
				if err := s.repo.CloseAllOpenParticipants(ctx, meeting.ID, eventTime); err != nil {
					return err
				}
				// Any still-active room whose SFU instance finished enters the 5m empty-room grace period.
				if err := s.repo.SetMeetingEmptySince(ctx, meeting.ID, &now); err != nil {
					return err
				}
			}
		}
	}

	if evt.ID != "" {
		if _, err := s.repo.RecordWebhookEvent(ctx, evt.ID, evt.Event, roomName); err != nil {
			return fmt.Errorf("record webhook event %s: %w", evt.ID, err)
		}
	}
	return nil
}

func (s *MeetingService) ListUserMeetings(ctx context.Context, userID string, filter domain.ListMeetingsFilter) (*domain.ListMeetingsPage, error) {
	if userID == "" {
		return nil, domain.ErrUnauthorized
	}

	status := domain.ListMeetingsStatus(strings.ToLower(strings.TrimSpace(string(filter.Status))))
	switch status {
	case "", domain.ListStatusAll, domain.ListStatusOpen, domain.ListStatusEnded:
	default:
		return nil, fmt.Errorf("%w: status must be open, ended, or all", domain.ErrInvalidInput)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 50 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 || offset > MaxListOffset {
		return nil, fmt.Errorf("%w: offset must be between 0 and %d", domain.ErrInvalidInput, MaxListOffset)
	}

	normalized := domain.ListMeetingsFilter{
		Status: status,
		Limit:  limit,
		Offset: offset,
	}
	meetings, total, err := s.repo.ListMeetingsForUser(ctx, userID, normalized)
	if err != nil {
		return nil, err
	}
	if meetings == nil {
		meetings = []*domain.Meeting{}
	}

	return &domain.ListMeetingsPage{
		Meetings: meetings,
		Total:    total,
		Limit:    limit,
		Offset:   offset,
		HasMore:  offset+len(meetings) < total,
	}, nil
}

func mintRealtimeToken(secret []byte, roomName, userID, name, role string, ttl time.Duration) (string, error) {
	now := time.Now()
	headerB64 := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))

	claims := struct {
		Aud  string `json:"aud"`
		Sub  string `json:"sub"`
		Name string `json:"name"`
		Room string `json:"room"`
		Role string `json:"role"`
		Iat  int64  `json:"iat"`
		Exp  int64  `json:"exp"`
	}{
		Aud:  realtimeAudience,
		Sub:  userID,
		Name: name,
		Room: roomName,
		Role: role,
		Iat:  now.Unix(),
		Exp:  now.Add(ttl).Unix(),
	}

	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	unsigned := headerB64 + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig, nil
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

// newUUID generates an RFC 4122 v4 UUID string using crypto/rand.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // Version 4
	b[8] = (b[8] & 0x3f) | 0x80 // Variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

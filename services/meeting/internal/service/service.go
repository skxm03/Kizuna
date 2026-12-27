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

// Service defines meeting business capabilities.
type Service interface {
	CreateMeeting(ctx context.Context, hostID, title, description string) (*domain.Meeting, error)
	GetMeeting(ctx context.Context, idOrRoomName, viewerUserID string) (*domain.Meeting, error)
	JoinMeeting(ctx context.Context, idOrRoomName string, identity *domain.UserIdentity) (*JoinResponse, error)
	EndMeeting(ctx context.Context, idOrRoomName, userID string) error
	LeaveMeeting(ctx context.Context, idOrRoomName, userID string) error
	ListUserMeetings(ctx context.Context, userID string) ([]*domain.Meeting, error)
	MuteParticipant(ctx context.Context, idOrRoomName, actorID, targetUserID string) error
	RemoveParticipant(ctx context.Context, idOrRoomName, actorID, targetUserID string) error
	UpdateScreenSharePolicy(ctx context.Context, idOrRoomName, actorID string, allow bool) (*domain.Meeting, error)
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

func (s *MeetingService) CreateMeeting(ctx context.Context, hostID, title, description string) (*domain.Meeting, error) {
	if hostID == "" {
		return nil, domain.ErrUnauthorized
	}

	trimmedTitle := truncateRunes(strings.TrimSpace(title), 120)
	if trimmedTitle == "" {
		trimmedTitle = "Untitled Meeting"
	}

	now := time.Now()
	meeting := &domain.Meeting{
		ID:               newUUID(),
		Title:            trimmedTitle,
		Description:      truncateRunes(strings.TrimSpace(description), 500),
		HostID:           hostID,
		Status:           domain.StatusScheduled,
		RoomName:         domain.GenerateRoomSlug(),
		AllowScreenShare: true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if err := s.repo.CreateMeeting(ctx, meeting); err != nil {
		return nil, fmt.Errorf("failed to persist meeting: %w", err)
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
	_ = s.repo.RecordParticipantLeave(ctx, meeting.ID, targetUserID, now)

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
		return nil, domain.ErrMeetingEnded
	}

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

	return meeting, nil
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

func (s *MeetingService) LeaveMeeting(ctx context.Context, idOrRoomName, userID string) error {
	if idOrRoomName == "" || userID == "" {
		return domain.ErrInvalidInput
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return err
	}

	now := time.Now()
	if err := s.repo.RecordParticipantLeave(ctx, meeting.ID, userID, now); err != nil {
		return err
	}
	// Starts the empty-room grace period when the last open participant leaves explicitly
	// (ensures graceful cleanup even in local dev when LiveKit webhooks are not configured).
	return s.repo.MarkMeetingEmptyIfNoActiveParticipants(ctx, meeting.ID, now)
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
					if err := s.repo.RecordParticipantLeave(ctx, meeting.ID, evt.Participant.Identity, eventTime); err != nil {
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

func (s *MeetingService) ListUserMeetings(ctx context.Context, userID string) ([]*domain.Meeting, error) {
	if userID == "" {
		return nil, domain.ErrUnauthorized
	}
	return s.repo.ListMeetingsForUser(ctx, userID, 50)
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

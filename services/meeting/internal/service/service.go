package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
)

// JoinResponse represents the payload returned after a successful meeting join.
type JoinResponse struct {
	Meeting         *domain.Meeting `json:"meeting"`
	Token           string          `json:"token"`
	LiveKitURL      string          `json:"livekit_url"`
	Role            string          `json:"role"` // "host" | "attendee"
	Identity        string          `json:"identity"`
	ParticipantName string          `json:"participant_name"`
}

// Service defines meeting business capabilities.
type Service interface {
	CreateMeeting(ctx context.Context, hostID, title, description string) (*domain.Meeting, error)
	GetMeeting(ctx context.Context, idOrRoomName string) (*domain.Meeting, error)
	JoinMeeting(ctx context.Context, idOrRoomName string, identity *domain.UserIdentity) (*JoinResponse, error)
	EndMeeting(ctx context.Context, idOrRoomName, userID string) error
	LeaveMeeting(ctx context.Context, idOrRoomName, userID string) error
	ListUserMeetings(ctx context.Context, userID string) ([]*domain.Meeting, error)
}

// MeetingServiceOption configures optional dependencies on MeetingService.
type MeetingServiceOption func(*MeetingService)

// WithRoomManager attaches a LiveKit RoomManager for best-effort room teardown on EndMeeting.
func WithRoomManager(rm livekit.RoomManager) MeetingServiceOption {
	return func(s *MeetingService) {
		s.roomManager = rm
	}
}

// MeetingService implements Service.
type MeetingService struct {
	repo          repository.Repository
	tokenProvider livekit.TokenProvider
	roomManager   livekit.RoomManager
	livekitURL    string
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
		ID:          newUUID(),
		Title:       trimmedTitle,
		Description: truncateRunes(strings.TrimSpace(description), 500),
		HostID:      hostID,
		Status:      domain.StatusScheduled,
		RoomName:    domain.GenerateRoomSlug(),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.repo.CreateMeeting(ctx, meeting); err != nil {
		return nil, fmt.Errorf("failed to persist meeting: %w", err)
	}

	return meeting, nil
}

func (s *MeetingService) GetMeeting(ctx context.Context, idOrRoomName string) (*domain.Meeting, error) {
	if idOrRoomName == "" {
		return nil, domain.ErrInvalidInput
	}
	return s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
}

func (s *MeetingService) JoinMeeting(ctx context.Context, idOrRoomName string, identity *domain.UserIdentity) (*JoinResponse, error) {
	if idOrRoomName == "" || identity == nil {
		return nil, domain.ErrInvalidInput
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return nil, err
	}

	if meeting.Status == domain.StatusEnded {
		return nil, domain.ErrMeetingEnded
	}

	isHost := identity.UserID != "" && identity.UserID == meeting.HostID

	// Gating: Meeting starts ONLY when the host joins.
	// Attendees and guests attempting to join beforehand receive ErrWaitingForHost.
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
	}

	// Prepare participant identity
	participantUserID := identity.UserID
	if participantUserID == "" {
		// Guest participant: assign ephemeral guest-<uuid> identity (ADR 0003)
		participantUserID = "guest-" + newUUID()
	}

	participantName := truncateRunes(strings.TrimSpace(identity.Name), 80)
	if participantName == "" {
		if isHost {
			participantName = "Host"
		} else if identity.IsGuest {
			participantName = "Guest Member"
		} else {
			participantName = "Member"
		}
	}

	role := "attendee"
	if isHost {
		role = "host"
	}

	// Record participant entry
	participant := &domain.Participant{
		ID:        newUUID(),
		MeetingID: meeting.ID,
		UserID:    participantUserID,
		Role:      role,
		JoinedAt:  time.Now(),
	}
	_ = s.repo.RecordParticipantJoin(ctx, participant)

	// Mint LiveKit token (LiveKit token generation happens only now)
	token, err := s.tokenProvider.CreateJoinToken(ctx, meeting.RoomName, participantUserID, participantName, isHost)
	if err != nil {
		return nil, fmt.Errorf("failed to mint livekit join token: %w", err)
	}

	return &JoinResponse{
		Meeting:         meeting,
		Token:           token,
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

	now := time.Now()
	if err := s.repo.UpdateMeetingStatus(ctx, meeting.ID, domain.StatusEnded, nil, &now); err != nil {
		return err
	}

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

func (s *MeetingService) LeaveMeeting(ctx context.Context, idOrRoomName, userID string) error {
	if idOrRoomName == "" || userID == "" {
		return domain.ErrInvalidInput
	}

	meeting, err := s.repo.GetMeetingByIDOrRoomName(ctx, idOrRoomName)
	if err != nil {
		return err
	}

	// Record departure timestamp. Note: this intentionally does NOT end the meeting,
	// safeguarding active rooms from transient participant disconnections.
	return s.repo.RecordParticipantLeave(ctx, meeting.ID, userID, time.Now())
}

func (s *MeetingService) ListUserMeetings(ctx context.Context, userID string) ([]*domain.Meeting, error) {
	if userID == "" {
		return nil, domain.ErrUnauthorized
	}
	return s.repo.ListMeetingsForUser(ctx, userID, 50)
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

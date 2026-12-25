package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

type fakeRoomManager struct {
	deletedRooms []string
	err          error
}

func (f *fakeRoomManager) DeleteRoom(_ context.Context, roomName string) error {
	f.deletedRooms = append(f.deletedRooms, roomName)
	return f.err
}

func setupTestService() (service.Service, *repository.MemoryRepository) {
	repo := repository.NewMemoryRepository()
	tokenSigner := livekit.NewTokenSigner("test-key", "test-secret-12345678901234567890123456", 1*time.Hour)
	svc := service.NewMeetingService(repo, tokenSigner, "wss://livekit.kizuna.local")
	return svc, repo
}

func TestMeetingService(t *testing.T) {
	svc, _ := setupTestService()
	ctx := context.Background()

	hostUser := &domain.UserIdentity{
		UserID:  "host-uuid-1",
		Name:    "Host Alice",
		IsGuest: false,
	}

	attendeeUser := &domain.UserIdentity{
		UserID:  "attendee-uuid-2",
		Name:    "Attendee Bob",
		IsGuest: false,
	}

	guestUser := &domain.UserIdentity{
		UserID:  "",
		Name:    "Guest Charlie",
		IsGuest: true,
	}

	var createdMeeting *domain.Meeting

	t.Run("CreateMeeting generates slug and scheduled status", func(t *testing.T) {
		m, err := svc.CreateMeeting(ctx, hostUser.UserID, "Robotics Weekly", "Reviewing motor chassis")
		if err != nil {
			t.Fatalf("unexpected error creating meeting: %v", err)
		}
		if m.ID == "" {
			t.Errorf("expected non-empty ID")
		}
		if !domain.IsValidRoomSlug(m.RoomName) {
			t.Errorf("expected Google Meet slug for RoomName, got %s", m.RoomName)
		}
		if m.Status != domain.StatusScheduled {
			t.Errorf("expected status %s, got %s", domain.StatusScheduled, m.Status)
		}
		if m.HostID != hostUser.UserID {
			t.Errorf("expected host_id %s, got %s", hostUser.UserID, m.HostID)
		}
		createdMeeting = m
	})

	t.Run("Attendee cannot join before host starts meeting", func(t *testing.T) {
		_, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, attendeeUser)
		if !errors.Is(err, domain.ErrWaitingForHost) {
			t.Fatalf("expected ErrWaitingForHost, got %v", err)
		}
	})

	t.Run("Guest cannot join before host starts meeting", func(t *testing.T) {
		_, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, guestUser)
		if !errors.Is(err, domain.ErrWaitingForHost) {
			t.Fatalf("expected ErrWaitingForHost, got %v", err)
		}
	})

	t.Run("Host joins and activates meeting", func(t *testing.T) {
		res, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, hostUser)
		if err != nil {
			t.Fatalf("unexpected error host joining: %v", err)
		}
		if res.Role != "host" {
			t.Errorf("expected role host, got %s", res.Role)
		}
		if res.Token == "" {
			t.Errorf("expected non-empty LiveKit token")
		}
		if res.Meeting.Status != domain.StatusActive {
			t.Errorf("expected meeting status active, got %s", res.Meeting.Status)
		}

		// Verify meeting is now active in storage
		stored, err := svc.GetMeeting(ctx, createdMeeting.RoomName)
		if err != nil {
			t.Fatalf("failed to fetch meeting: %v", err)
		}
		if stored.Status != domain.StatusActive {
			t.Errorf("expected stored status active, got %s", stored.Status)
		}
	})

	t.Run("Attendee joins successfully once active", func(t *testing.T) {
		res, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, attendeeUser)
		if err != nil {
			t.Fatalf("unexpected error attendee joining: %v", err)
		}
		if res.Role != "attendee" {
			t.Errorf("expected role attendee, got %s", res.Role)
		}
		if res.Token == "" {
			t.Errorf("expected non-empty token")
		}
	})

	t.Run("Guest joins successfully once active", func(t *testing.T) {
		res, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, guestUser)
		if err != nil {
			t.Fatalf("unexpected error guest joining: %v", err)
		}
		if res.Role != "attendee" {
			t.Errorf("expected role attendee for guest, got %s", res.Role)
		}
		if !strings.HasPrefix(res.Identity, "guest-") {
			t.Errorf("expected guest identity to have guest- prefix, got %q", res.Identity)
		}
		if res.ParticipantName != "Guest Charlie" {
			t.Errorf("expected participant name Guest Charlie, got %s", res.ParticipantName)
		}
	})

	t.Run("Attendee leaving does NOT end the meeting", func(t *testing.T) {
		err := svc.LeaveMeeting(ctx, createdMeeting.RoomName, attendeeUser.UserID)
		if err != nil {
			t.Fatalf("failed to record leave: %v", err)
		}

		// Ensure meeting is still active
		m, err := svc.GetMeeting(ctx, createdMeeting.RoomName)
		if err != nil {
			t.Fatalf("failed to get meeting: %v", err)
		}
		if m.Status != domain.StatusActive {
			t.Errorf("meeting should still be active, got %s", m.Status)
		}
	})

	t.Run("Non-host cannot end meeting", func(t *testing.T) {
		err := svc.EndMeeting(ctx, createdMeeting.RoomName, attendeeUser.UserID)
		if !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("expected ErrForbidden for non-host, got %v", err)
		}
	})

	t.Run("Host ends meeting for all", func(t *testing.T) {
		err := svc.EndMeeting(ctx, createdMeeting.RoomName, hostUser.UserID)
		if err != nil {
			t.Fatalf("unexpected error ending meeting: %v", err)
		}

		m, err := svc.GetMeeting(ctx, createdMeeting.RoomName)
		if err != nil {
			t.Fatalf("failed to get meeting: %v", err)
		}
		if m.Status != domain.StatusEnded {
			t.Errorf("expected status ended, got %s", m.Status)
		}
		if m.EndedAt == nil {
			t.Errorf("expected ended_at timestamp to be set")
		}
	})

	t.Run("Joining an ended meeting is rejected", func(t *testing.T) {
		_, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, attendeeUser)
		if !errors.Is(err, domain.ErrMeetingEnded) {
			t.Errorf("expected ErrMeetingEnded, got %v", err)
		}
	})
}

func TestMeetingService_EndMeeting_DeletesLiveKitRoomBestEffort(t *testing.T) {
	ctx := context.Background()
	hostID := "host-uuid-1"

	t.Run("calls DeleteRoom with meeting room name when host ends meeting", func(t *testing.T) {
		repo := repository.NewMemoryRepository()
		signer := livekit.NewTokenSigner("test-key", "test-secret-12345678901234567890123456", 1*time.Hour)
		rm := &fakeRoomManager{}
		svc := service.NewMeetingService(repo, signer, "wss://livekit.kizuna.local", service.WithRoomManager(rm))

		m, err := svc.CreateMeeting(ctx, hostID, "Weekly Sync", "")
		if err != nil {
			t.Fatalf("create meeting: %v", err)
		}
		if err := svc.EndMeeting(ctx, m.ID, hostID); err != nil {
			t.Fatalf("end meeting: %v", err)
		}
		if len(rm.deletedRooms) != 1 || rm.deletedRooms[0] != m.RoomName {
			t.Fatalf("expected DeleteRoom(%q), got %v", m.RoomName, rm.deletedRooms)
		}
	})

	t.Run("still ends meeting in DB if DeleteRoom fails", func(t *testing.T) {
		repo := repository.NewMemoryRepository()
		signer := livekit.NewTokenSigner("test-key", "test-secret-12345678901234567890123456", 1*time.Hour)
		rm := &fakeRoomManager{err: errors.New("livekit unreachable")}
		svc := service.NewMeetingService(repo, signer, "wss://livekit.kizuna.local", service.WithRoomManager(rm))

		m, err := svc.CreateMeeting(ctx, hostID, "Weekly Sync", "")
		if err != nil {
			t.Fatalf("create meeting: %v", err)
		}
		if err := svc.EndMeeting(ctx, m.ID, hostID); err != nil {
			t.Fatalf("expected best-effort nil error, got %v", err)
		}
		stored, err := svc.GetMeeting(ctx, m.ID)
		if err != nil {
			t.Fatalf("get meeting: %v", err)
		}
		if stored.Status != domain.StatusEnded {
			t.Errorf("expected status ended, got %s", stored.Status)
		}
	})
}

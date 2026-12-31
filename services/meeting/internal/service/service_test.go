package service_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/events"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/middleware"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

type fakeRoomManager struct {
	createdRooms []string
	deletedRooms []string
	mutedCalls   []string
	removedCalls []string
	policyCalls  []bool
	activeCount  int
	roomExists   bool
	createErr    error
	err          error
	countErr     error
	muteErr      error
	removeErr    error
	policyErr    error
}

func (f *fakeRoomManager) CreateRoom(_ context.Context, roomName string, _, _ uint32) error {
	f.createdRooms = append(f.createdRooms, roomName)
	return f.createErr
}

func (f *fakeRoomManager) DeleteRoom(_ context.Context, roomName string) error {
	f.deletedRooms = append(f.deletedRooms, roomName)
	return f.err
}

func (f *fakeRoomManager) CountActiveParticipants(_ context.Context, _ string) (int, bool, error) {
	return f.activeCount, f.roomExists, f.countErr
}

func (f *fakeRoomManager) MuteParticipantAudio(_ context.Context, roomName, identity string) error {
	f.mutedCalls = append(f.mutedCalls, roomName+":"+identity)
	return f.muteErr
}

func (f *fakeRoomManager) RemoveParticipant(_ context.Context, roomName, identity string) error {
	f.removedCalls = append(f.removedCalls, roomName+":"+identity)
	return f.removeErr
}

func (f *fakeRoomManager) SetAttendeeScreenSharePolicy(_ context.Context, _ string, _ string, allow bool) error {
	f.policyCalls = append(f.policyCalls, allow)
	return f.policyErr
}

type fakeControlPublisher struct {
	published []*events.ControlEvent
	err       error
}

func (f *fakeControlPublisher) Publish(_ context.Context, evt *events.ControlEvent) error {
	copyEvt := *evt
	f.published = append(f.published, &copyEvt)
	return f.err
}

func setupTestService() (service.Service, *repository.MemoryRepository) {
	repo := repository.NewMemoryRepository()
	tokenSigner := livekit.NewTokenSigner("test-key", "test-secret-12345678901234567890123456", 1*time.Hour)
	svc := service.NewMeetingService(
		repo,
		tokenSigner,
		"wss://livekit.kizuna.local",
		service.WithRealtimeSecret([]byte("test-realtime-secret-32-bytes-long")),
	)
	return svc, repo
}

func TestMeetingService(t *testing.T) {
	svc, repo := setupTestService()
	ctx := context.Background()

	hostUser := &domain.UserIdentity{
		UserID: "host-uuid-1",
		Name:   "Host Alice",
	}

	attendeeUser := &domain.UserIdentity{
		UserID: "attendee-uuid-2",
		Name:   "Spoofed Name",
	}
	repo.SetUserDisplayName(attendeeUser.UserID, "Verified Bob")

	guestUser := &domain.UserIdentity{
		UserID: "",
		Name:   "Guest Charlie",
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

	t.Run("Unauthenticated guest is rejected before and after meeting starts (ADR 0004)", func(t *testing.T) {
		_, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, guestUser)
		if !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for guest, got %v", err)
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
		stored, err := svc.GetMeeting(ctx, createdMeeting.RoomName, hostUser.UserID)
		if err != nil {
			t.Fatalf("failed to fetch meeting: %v", err)
		}
		if stored.Status != domain.StatusActive {
			t.Errorf("expected stored status active, got %s", stored.Status)
		}
	})

	t.Run("Attendee joins successfully once active and receives Realtime Token", func(t *testing.T) {
		res, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, attendeeUser)
		if err != nil {
			t.Fatalf("unexpected error attendee joining: %v", err)
		}
		if res.Role != "attendee" {
			t.Errorf("expected role attendee, got %s", res.Role)
		}
		if res.Token == "" {
			t.Errorf("expected non-empty LiveKit token")
		}
		if res.RealtimeToken == "" {
			t.Fatalf("expected non-empty realtime_token")
		}

		parts := strings.Split(res.RealtimeToken, ".")
		if len(parts) != 3 {
			t.Fatalf("expected 3 JWT parts in realtime_token, got %d", len(parts))
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Fatalf("decode realtime_token claims: %v", err)
		}
		var claims struct {
			Aud  string `json:"aud"`
			Sub  string `json:"sub"`
			Name string `json:"name"`
			Room string `json:"room"`
			Role string `json:"role"`
		}
		if err := json.Unmarshal(payload, &claims); err != nil {
			t.Fatalf("unmarshal realtime_token claims: %v", err)
		}
		if claims.Aud != "kizuna-realtime" || claims.Sub != attendeeUser.UserID || claims.Name != "Verified Bob" || claims.Room != createdMeeting.RoomName || claims.Role != "attendee" {
			t.Errorf("unexpected realtime_token claims: %+v", claims)
		}

		// Domain-separated Realtime Token must NEVER be accepted as a REST Bearer access token
		if _, err := middleware.VerifyToken(res.RealtimeToken, []byte("test-realtime-secret-32-bytes-long")); err == nil {
			t.Fatal("expected REST VerifyToken to reject domain-separated realtime_token")
		}
	})

	t.Run("Unauthenticated guest is rejected even once active (ADR 0004)", func(t *testing.T) {
		_, err := svc.JoinMeeting(ctx, createdMeeting.RoomName, guestUser)
		if !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("expected ErrUnauthorized for guest, got %v", err)
		}
	})

	t.Run("Attendee leaving does NOT end the meeting", func(t *testing.T) {
		ended, err := svc.LeaveMeeting(ctx, createdMeeting.RoomName, attendeeUser.UserID)
		if err != nil {
			t.Fatalf("failed to record leave: %v", err)
		}
		if ended {
			t.Fatalf("expected ended=false while host remains in meeting")
		}

		// Ensure meeting is still active
		m, err := svc.GetMeeting(ctx, createdMeeting.RoomName, hostUser.UserID)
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

		m, err := svc.GetMeeting(ctx, createdMeeting.RoomName, hostUser.UserID)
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

	t.Run("Last remaining participant leaving ends the meeting immediately", func(t *testing.T) {
		rm := &fakeRoomManager{}
		pub := &fakeControlPublisher{}
		soloSigner := livekit.NewTokenSigner("key", "secret-12345678901234567890123456", 15*time.Minute)
		soloSvc := service.NewMeetingService(
			repository.NewMemoryRepository(),
			soloSigner,
			"wss://livekit.kizuna.local",
			service.WithRoomManager(rm),
			service.WithControlPublisher(pub),
			service.WithRealtimeSecret([]byte("test-realtime-secret-32-bytes-long")),
		)

		soloMeeting, err := soloSvc.CreateMeeting(ctx, hostUser.UserID, "Solo Room", "")
		if err != nil {
			t.Fatalf("create meeting: %v", err)
		}
		if _, err := soloSvc.JoinMeeting(ctx, soloMeeting.RoomName, hostUser); err != nil {
			t.Fatalf("host join: %v", err)
		}
		if _, err := soloSvc.JoinMeeting(ctx, soloMeeting.RoomName, attendeeUser); err != nil {
			t.Fatalf("attendee join: %v", err)
		}

		// Host leaves while attendee remains -> stays active
		ended, err := soloSvc.LeaveMeeting(ctx, soloMeeting.RoomName, hostUser.UserID)
		if err != nil || ended {
			t.Fatalf("expected ended=false while attendee remains, got ended=%v err=%v", ended, err)
		}

		// Last participant (attendee) leaves -> ends meeting immediately and tears down LiveKit room
		ended, err = soloSvc.LeaveMeeting(ctx, soloMeeting.RoomName, attendeeUser.UserID)
		if err != nil || !ended {
			t.Fatalf("expected ended=true when last participant leaves, got ended=%v err=%v", ended, err)
		}

		got, err := soloSvc.GetMeeting(ctx, soloMeeting.RoomName, hostUser.UserID)
		if err != nil {
			t.Fatalf("get meeting: %v", err)
		}
		if got.Status != domain.StatusEnded || got.EndedAt == nil {
			t.Fatalf("expected ended status with ended_at, got status=%s ended_at=%v", got.Status, got.EndedAt)
		}
		if len(rm.deletedRooms) != 1 || rm.deletedRooms[0] != soloMeeting.RoomName {
			t.Fatalf("expected best-effort DeleteRoom(%q), got %v", soloMeeting.RoomName, rm.deletedRooms)
		}
		if len(pub.published) != 1 || pub.published[0].Type != events.TypeMeetingEnded {
			t.Fatalf("expected TypeMeetingEnded control event, got %+v", pub.published)
		}
	})

	t.Run("Non-participant calling LeaveMeeting during empty grace period cannot end the meeting", func(t *testing.T) {
		graceRepo := repository.NewMemoryRepository()
		graceSigner := livekit.NewTokenSigner("key", "secret-12345678901234567890123456", 15*time.Minute)
		graceSvc := service.NewMeetingService(
			graceRepo,
			graceSigner,
			"wss://livekit.kizuna.local",
			service.WithRealtimeSecret([]byte("test-realtime-secret-32-bytes-long")),
		)
		hostUUID := &domain.UserIdentity{UserID: "11111111-1111-4111-8111-111111111111", Name: "Host"}
		m, err := graceSvc.CreateMeeting(ctx, hostUUID.UserID, "Grace Room", "")
		if err != nil {
			t.Fatalf("create meeting: %v", err)
		}
		if _, err := graceSvc.JoinMeeting(ctx, m.RoomName, hostUUID); err != nil {
			t.Fatalf("host join: %v", err)
		}
		// Simulate accidental drop (webhook marks room empty_since without ending it)
		if err := graceSvc.HandleLiveKitWebhook(ctx, &livekit.WebhookEvent{
			ID:          "EV_drop",
			Event:       "participant_connection_aborted",
			CreatedAt:   livekit.FlexInt64(time.Now().Unix()),
			Room:        &livekit.WebhookRoom{Name: m.RoomName, NumParticipants: 0},
			Participant: &livekit.WebhookParticipant{Identity: hostUUID.UserID},
		}); err != nil {
			t.Fatalf("webhook: %v", err)
		}
		// Unrelated user calls LeaveMeeting -> must NOT end the active meeting
		ended, err := graceSvc.LeaveMeeting(ctx, m.RoomName, "99999999-9999-4999-8999-999999999999")
		if err != nil || ended {
			t.Fatalf("expected ended=false for non-participant, got ended=%v err=%v", ended, err)
		}
		got, _ := graceSvc.GetMeeting(ctx, m.RoomName, hostUUID.UserID)
		if got.Status != domain.StatusActive {
			t.Fatalf("expected meeting to remain active during grace period, got %s", got.Status)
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
		stored, err := svc.GetMeeting(ctx, m.ID, hostID)
		if err != nil {
			t.Fatalf("get meeting: %v", err)
		}
		if stored.Status != domain.StatusEnded {
			t.Errorf("expected status ended, got %s", stored.Status)
		}
	})
}

func TestMeetingService_HostControls(t *testing.T) {
	ctx := context.Background()
	host := &domain.UserIdentity{UserID: "11111111-1111-4111-8111-111111111111", Name: "Host Alice"}
	attendee := &domain.UserIdentity{UserID: "22222222-2222-4222-8222-222222222222", Name: "Attendee Bob"}

	newFixture := func() (service.Service, *fakeRoomManager, *fakeControlPublisher, *domain.Meeting) {
		repo := repository.NewMemoryRepository()
		signer := livekit.NewTokenSigner("key", "secret-12345678901234567890123456", 1*time.Hour)
		rm := &fakeRoomManager{}
		pub := &fakeControlPublisher{}
		svc := service.NewMeetingService(
			repo,
			signer,
			"wss://livekit.kizuna.local",
			service.WithRoomManager(rm),
			service.WithControlPublisher(pub),
			service.WithRealtimeSecret([]byte("test-realtime-secret-32-bytes-long")),
		)
		m, err := svc.CreateMeeting(ctx, host.UserID, "Club Standup", "")
		if err != nil {
			t.Fatalf("create meeting: %v", err)
		}
		if !m.AllowScreenShare {
			t.Fatalf("expected AllowScreenShare default true")
		}
		if _, err := svc.JoinMeeting(ctx, m.RoomName, host); err != nil {
			t.Fatalf("host join: %v", err)
		}
		return svc, rm, pub, m
	}

	t.Run("MuteParticipant enforces host auth, rejects self, fails loudly on LiveKit error, and publishes control event", func(t *testing.T) {
		svc, rm, pub, m := newFixture()

		if err := svc.MuteParticipant(ctx, m.RoomName, attendee.UserID, host.UserID); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for non-host, got %v", err)
		}
		if err := svc.MuteParticipant(ctx, m.RoomName, host.UserID, host.UserID); !errors.Is(err, domain.ErrCannotTargetHost) {
			t.Fatalf("expected ErrCannotTargetHost, got %v", err)
		}
		if err := svc.MuteParticipant(ctx, m.RoomName, host.UserID, "not-a-uuid"); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for non-UUID target, got %v", err)
		}

		// LiveKit failure fails loudly without emitting control event
		rm.muteErr = errors.New("livekit 503")
		if err := svc.MuteParticipant(ctx, m.RoomName, host.UserID, attendee.UserID); !errors.Is(err, domain.ErrMediaServerUnavailable) {
			t.Fatalf("expected ErrMediaServerUnavailable, got %v", err)
		}
		if len(pub.published) != 0 {
			t.Fatalf("expected no control event on failed mute, got %d", len(pub.published))
		}

		// Success calls LiveKit and emits control.participant_muted
		rm.muteErr = nil
		if err := svc.MuteParticipant(ctx, m.RoomName, host.UserID, attendee.UserID); err != nil {
			t.Fatalf("unexpected mute error: %v", err)
		}
		if len(pub.published) != 1 || pub.published[0].Type != events.TypeParticipantMuted || pub.published[0].TargetID != attendee.UserID {
			t.Fatalf("unexpected control events: %+v", pub.published)
		}
	})

	t.Run("RemoveParticipant persists removal, publishes control event, runs LiveKit best-effort, and blocks rejoin", func(t *testing.T) {
		svc, rm, pub, m := newFixture()
		rm.removeErr = errors.New("transient livekit timeout")

		if err := svc.RemoveParticipant(ctx, m.RoomName, attendee.UserID, host.UserID); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for non-host, got %v", err)
		}
		if err := svc.RemoveParticipant(ctx, m.RoomName, host.UserID, host.UserID); !errors.Is(err, domain.ErrCannotTargetHost) {
			t.Fatalf("expected ErrCannotTargetHost, got %v", err)
		}

		// Succeeds despite LiveKit error because DB + Redis are authoritative
		if err := svc.RemoveParticipant(ctx, m.RoomName, host.UserID, attendee.UserID); err != nil {
			t.Fatalf("unexpected remove error: %v", err)
		}
		if len(pub.published) != 1 || pub.published[0].Type != events.TypeParticipantRemoved || pub.published[0].TargetID != attendee.UserID {
			t.Fatalf("unexpected control events: %+v", pub.published)
		}

		// Removed user cannot rejoin OR fetch meeting metadata
		if _, err := svc.JoinMeeting(ctx, m.RoomName, attendee); !errors.Is(err, domain.ErrParticipantRemoved) {
			t.Fatalf("expected ErrParticipantRemoved on rejoin, got %v", err)
		}
		if _, err := svc.GetMeeting(ctx, m.RoomName, attendee.UserID); !errors.Is(err, domain.ErrParticipantRemoved) {
			t.Fatalf("expected ErrParticipantRemoved on GetMeeting, got %v", err)
		}
	})

	t.Run("UpdateScreenSharePolicy persists setting, restricts future Attendee join tokens, updates LiveKit, and publishes event", func(t *testing.T) {
		svc, rm, pub, m := newFixture()

		if _, err := svc.UpdateScreenSharePolicy(ctx, m.RoomName, attendee.UserID, false); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for non-host, got %v", err)
		}

		updated, err := svc.UpdateScreenSharePolicy(ctx, m.RoomName, host.UserID, false)
		if err != nil {
			t.Fatalf("update screen share policy: %v", err)
		}
		if updated.AllowScreenShare {
			t.Errorf("expected AllowScreenShare=false")
		}
		if len(rm.policyCalls) != 1 || rm.policyCalls[0] != false {
			t.Errorf("expected LiveKit policy call [false], got %v", rm.policyCalls)
		}
		if len(pub.published) != 1 || pub.published[0].Type != events.TypeScreenSharePolicy || pub.published[0].AllowScreenShare == nil || *pub.published[0].AllowScreenShare {
			t.Fatalf("unexpected policy control event: %+v", pub.published)
		}

		// Late-joining Attendee receives restricted LiveKit token
		res, err := svc.JoinMeeting(ctx, m.RoomName, attendee)
		if err != nil {
			t.Fatalf("attendee join: %v", err)
		}
		parts := strings.Split(res.Token, ".")
		claimsBytes, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var lkClaims struct {
			Video struct {
				RoomAdmin         bool     `json:"roomAdmin"`
				CanPublishSources []string `json:"canPublishSources"`
			} `json:"video"`
		}
		_ = json.Unmarshal(claimsBytes, &lkClaims)
		if lkClaims.Video.RoomAdmin {
			t.Errorf("expected roomAdmin=false")
		}
		if len(lkClaims.Video.CanPublishSources) != 2 || lkClaims.Video.CanPublishSources[0] != "camera" {
			t.Errorf("expected restricted canPublishSources for attendee, got %v", lkClaims.Video.CanPublishSources)
		}
	})

	t.Run("EndMeeting publishes control.meeting_ended and rejects further policy updates", func(t *testing.T) {
		svc, _, pub, m := newFixture()
		if err := svc.EndMeeting(ctx, m.RoomName, host.UserID); err != nil {
			t.Fatalf("end meeting: %v", err)
		}
		if len(pub.published) != 1 || pub.published[0].Type != events.TypeMeetingEnded {
			t.Fatalf("expected control.meeting_ended event, got %+v", pub.published)
		}
		if _, err := svc.UpdateScreenSharePolicy(ctx, m.RoomName, host.UserID, false); !errors.Is(err, domain.ErrMeetingEnded) {
			t.Fatalf("expected ErrMeetingEnded after end, got %v", err)
		}
	})
}

func TestMeetingService_LifecycleAndWebhooks(t *testing.T) {
	ctx := context.Background()
	host := &domain.UserIdentity{UserID: "11111111-1111-4111-8111-111111111111", Name: "Host Alice"}
	attendee := &domain.UserIdentity{UserID: "22222222-2222-4222-8222-222222222222", Name: "Attendee Bob"}

	repo := repository.NewMemoryRepository()
	signer := livekit.NewTokenSigner("key", "secret-12345678901234567890123456", 15*time.Minute)
	rm := &fakeRoomManager{}
	svc := service.NewMeetingService(
		repo,
		signer,
		"wss://livekit.kizuna.local",
		service.WithRoomManager(rm),
		service.WithRealtimeSecret([]byte("test-realtime-secret-32-bytes-long")),
	)

	m, err := svc.CreateMeeting(ctx, host.UserID, "Lifecycle Sync", "")
	if err != nil {
		t.Fatalf("create meeting: %v", err)
	}
	if _, err := svc.JoinMeeting(ctx, m.RoomName, host); err != nil {
		t.Fatalf("host join: %v", err)
	}
	if len(rm.createdRooms) != 1 || rm.createdRooms[0] != m.RoomName {
		t.Fatalf("expected best-effort CreateRoom(%q) on host activation, got %v", m.RoomName, rm.createdRooms)
	}
	if _, err := svc.JoinMeeting(ctx, m.RoomName, attendee); err != nil {
		t.Fatalf("attendee join: %v", err)
	}

	t.Run("Host leaving while Attendee remains does NOT mark meeting empty", func(t *testing.T) {
		evt := &livekit.WebhookEvent{
			ID:          "EV_host_left",
			Event:       "participant_left",
			CreatedAt:   livekit.FlexInt64(time.Now().Unix()),
			Room:        &livekit.WebhookRoom{Name: m.RoomName, NumParticipants: 1},
			Participant: &livekit.WebhookParticipant{Identity: host.UserID},
		}
		if err := svc.HandleLiveKitWebhook(ctx, evt); err != nil {
			t.Fatalf("handle webhook: %v", err)
		}
		got, _ := svc.GetMeeting(ctx, m.RoomName, host.UserID)
		if got.EmptySince != nil {
			t.Fatalf("expected empty_since nil while attendee remains, got %v", got.EmptySince)
		}
	})

	t.Run("Stale out-of-order participant_left does not mark room empty; current leave sets empty_since and rejoin clears it", func(t *testing.T) {
		staleEvt := &livekit.WebhookEvent{
			ID:          "EV_stale_left",
			Event:       "participant_left",
			CreatedAt:   livekit.FlexInt64(time.Now().Add(-1 * time.Minute).Unix()),
			Room:        &livekit.WebhookRoom{Name: m.RoomName, NumParticipants: 0},
			Participant: &livekit.WebhookParticipant{Identity: attendee.UserID},
		}
		if err := svc.HandleLiveKitWebhook(ctx, staleEvt); err != nil {
			t.Fatalf("handle stale webhook: %v", err)
		}
		got, _ := svc.GetMeeting(ctx, m.RoomName, host.UserID)
		if got.EmptySince != nil {
			t.Fatalf("stale out-of-order participant_left must not mark room empty, got %v", got.EmptySince)
		}

		evt := &livekit.WebhookEvent{
			ID:          "EV_last_left",
			Event:       "participant_left",
			CreatedAt:   livekit.FlexInt64(time.Now().Unix()),
			Room:        &livekit.WebhookRoom{Name: m.RoomName, NumParticipants: 0},
			Participant: &livekit.WebhookParticipant{Identity: attendee.UserID},
		}
		if err := svc.HandleLiveKitWebhook(ctx, evt); err != nil {
			t.Fatalf("handle webhook: %v", err)
		}
		got, _ = svc.GetMeeting(ctx, m.RoomName, host.UserID)
		if got.EmptySince == nil || got.Status != domain.StatusActive {
			t.Fatalf("expected active with empty_since set, got status=%s empty_since=%v", got.Status, got.EmptySince)
		}

		// Duplicate event ID is an idempotent no-op
		if err := svc.HandleLiveKitWebhook(ctx, evt); err != nil {
			t.Fatalf("duplicate webhook should succeed idempotently: %v", err)
		}

		// Rejoin via JoinMeeting clears empty_since
		if _, err := svc.JoinMeeting(ctx, m.RoomName, host); err != nil {
			t.Fatalf("host rejoin: %v", err)
		}
		got, _ = svc.GetMeeting(ctx, m.RoomName, host.UserID)
		if got.EmptySince != nil {
			t.Fatalf("expected empty_since cleared on rejoin, got %v", got.EmptySince)
		}
	})

	t.Run("room_finished keeps meeting active during grace period and sets empty_since", func(t *testing.T) {
		evt := &livekit.WebhookEvent{
			ID:            "EV_room_fin",
			Event:         "room_finished",
			CreatedAt:     livekit.FlexInt64(time.Now().Unix()),
			Room:          &livekit.WebhookRoom{Name: m.RoomName, NumParticipants: 0},
			RoomEndReason: "ROOM_END_IDLE_TIMEOUT",
		}
		if err := svc.HandleLiveKitWebhook(ctx, evt); err != nil {
			t.Fatalf("handle room_finished: %v", err)
		}
		got, _ := svc.GetMeeting(ctx, m.RoomName, host.UserID)
		if got.Status != domain.StatusActive || got.EmptySince == nil {
			t.Fatalf("expected active meeting with empty_since after idle room_finished, got status=%s empty_since=%v", got.Status, got.EmptySince)
		}
	})

	t.Run("Ended meeting ignores further webhooks monotonically", func(t *testing.T) {
		if err := svc.EndMeeting(ctx, m.RoomName, host.UserID); err != nil {
			t.Fatalf("end meeting: %v", err)
		}
		evt := &livekit.WebhookEvent{
			ID:        "EV_late_start",
			Event:     "room_started",
			CreatedAt: livekit.FlexInt64(time.Now().Unix()),
			Room:      &livekit.WebhookRoom{Name: m.RoomName, NumParticipants: 1},
		}
		if err := svc.HandleLiveKitWebhook(ctx, evt); err != nil {
			t.Fatalf("late webhook should return nil: %v", err)
		}
		got, _ := svc.GetMeeting(ctx, m.RoomName, host.UserID)
		if got.Status != domain.StatusEnded {
			t.Fatalf("ended meeting must stay ended, got %s", got.Status)
		}
	})
}

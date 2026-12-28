package invitation_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"kizuna/api/internal/domain"
	"kizuna/api/internal/email"
	"kizuna/api/internal/invitation"
	"kizuna/api/internal/meetingclient"
	"kizuna/api/internal/repository"
)

type fakeMeetingClient struct {
	mu       sync.RWMutex
	meetings map[string]*meetingclient.MeetingInfo
}

func (f *fakeMeetingClient) GetMeeting(_ context.Context, idOrSlug, _ string) (*meetingclient.MeetingInfo, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, m := range f.meetings {
		if m.ID == idOrSlug || m.RoomName == idOrSlug {
			cp := *m
			return &cp, nil
		}
	}
	return nil, meetingclient.ErrMeetingNotFound
}

type fakeUsers struct {
	names map[string]string
}

func (f *fakeUsers) GetUserByID(_ context.Context, id string) (*domain.User, error) {
	return &domain.User{ID: id, Name: f.names[id]}, nil
}

type fakeSender struct {
	mu      sync.Mutex
	sent    []email.InviteEmail
	failFor map[string]error
	delay   time.Duration
}

func (f *fakeSender) SendMeetingInvite(ctx context.Context, msg email.InviteEmail) error {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.failFor[msg.To]; ok {
		return err
	}
	f.sent = append(f.sent, msg)
	return nil
}

func (f *fakeSender) snapshot() []email.InviteEmail {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]email.InviteEmail, len(f.sent))
	copy(out, f.sent)
	return out
}

func extractToken(link string) string {
	idx := strings.LastIndex(link, "/invite/")
	if idx == -1 {
		return ""
	}
	return link[idx+len("/invite/"):]
}

func TestInvitationService_LifecycleAndAsyncDispatch(t *testing.T) {
	const (
		hostID     = "11111111-1111-4111-8111-111111111111"
		attendeeID = "22222222-2222-4222-8222-222222222222"
		meetingID  = "33333333-3333-4333-8333-333333333333"
	)

	repo := repository.NewMemoryInvitationRepository()
	mc := &fakeMeetingClient{
		meetings: map[string]*meetingclient.MeetingInfo{
			meetingID: {
				ID:       meetingID,
				Title:    "Robotics Weekly",
				RoomName: "abc-defg-hij",
				HostID:   hostID,
				Status:   "active",
			},
		},
	}
	users := &fakeUsers{names: map[string]string{hostID: "Saksham"}}
	sender := &fakeSender{
		failFor: map[string]error{
			"broken@example.com": errors.New("smtp 550 mailbox unavailable"),
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := invitation.NewService(repo, users, mc, sender, "http://localhost:5173", logger)

	ctx := context.Background()

	// Non-host cannot invite
	if _, err := svc.CreateBatch(ctx, attendeeID, "tok", "abc-defg-hij", []string{"a@example.com"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-host, got %v", err)
	}

	// Host invites 2 unique emails (with duplicate & uppercase)
	created, err := svc.CreateBatch(ctx, hostID, "tok", "abc-defg-hij", []string{
		"ALICE@example.com",
		"alice@example.com",
		"broken@example.com",
	})
	if err != nil {
		t.Fatalf("CreateBatch failed: %v", err)
	}
	if len(created) != 2 {
		t.Fatalf("expected 2 deduplicated invitations, got %d", len(created))
	}

	// Wait for async dispatch workers to settle
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		list, _ := svc.ListByMeeting(ctx, hostID, "tok", meetingID)
		allSettled := true
		for _, inv := range list {
			if inv.Status == domain.InvitationStatusPending {
				allSettled = false
			}
		}
		if allSettled && len(list) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	list, err := svc.ListByMeeting(ctx, hostID, "tok", meetingID)
	if err != nil {
		t.Fatalf("ListByMeeting: %v", err)
	}
	byEmail := map[string]*domain.Invitation{}
	for _, inv := range list {
		byEmail[inv.Email] = inv
	}
	if byEmail["alice@example.com"].Status != domain.InvitationStatusSent {
		t.Fatalf("expected alice status=sent, got %s", byEmail["alice@example.com"].Status)
	}
	if byEmail["broken@example.com"].Status != domain.InvitationStatusFailed || !strings.Contains(byEmail["broken@example.com"].LastError, "550") {
		t.Fatalf("expected broken status=failed with error, got %+v", byEmail["broken@example.com"])
	}

	// Any authenticated user can accept Alice's tracked /invite/{token} link (soft email match per ADR 0007)
	sentEmails := sender.snapshot()
	if len(sentEmails) != 1 {
		t.Fatalf("expected 1 sent email, got %d", len(sentEmails))
	}
	aliceToken := extractToken(sentEmails[0].InviteLink)
	if aliceToken == "" {
		t.Fatalf("missing token in link %q", sentEmails[0].InviteLink)
	}

	acceptRes, err := svc.Accept(ctx, attendeeID, "tok", aliceToken)
	if err != nil {
		t.Fatalf("Accept failed: %v", err)
	}
	if acceptRes.Meeting.RoomName != "abc-defg-hij" || acceptRes.Invitation.Status != domain.InvitationStatusAccepted {
		t.Fatalf("unexpected accept result: %+v", acceptRes)
	}

	// Idempotent re-accept works for the SAME user
	if _, err := svc.Accept(ctx, attendeeID, "tok", aliceToken); err != nil {
		t.Fatalf("expected idempotent re-accept to succeed for same user, got %v", err)
	}

	// A DIFFERENT user cannot hijack an already-accepted invitation link (409)
	otherUserID := "44444444-4444-4444-8444-444444444444"
	if _, err := svc.Accept(ctx, otherUserID, "tok", aliceToken); !errors.Is(err, domain.ErrInvitationAlreadyAccepted) {
		t.Fatalf("expected ErrInvitationAlreadyAccepted for second user, got %v", err)
	}

	// Cannot revoke already-accepted invitation
	if err := svc.Revoke(ctx, hostID, "tok", byEmail["alice@example.com"].ID); !errors.Is(err, domain.ErrInvitationAlreadyAccepted) {
		t.Fatalf("expected ErrInvitationAlreadyAccepted on revoke, got %v", err)
	}

	// Fix SMTP for broken@example.com, resend, then revoke before acceptance
	delete(sender.failFor, "broken@example.com")
	resent, err := svc.Resend(ctx, hostID, "tok", byEmail["broken@example.com"].ID)
	if err != nil {
		t.Fatalf("Resend failed: %v", err)
	}
	if resent.Status != domain.InvitationStatusPending {
		t.Fatalf("expected pending after resend, got %s", resent.Status)
	}
	// Drain async resend
	shutCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := svc.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	sentAfterResend := sender.snapshot()
	if len(sentAfterResend) != 2 {
		t.Fatalf("expected 2 total sent emails after resend+shutdown, got %d", len(sentAfterResend))
	}
	if sentAfterResend[0].Sequence != 0 {
		t.Errorf("expected initial invite sequence 0, got %d", sentAfterResend[0].Sequence)
	}
	if sentAfterResend[1].Sequence < 1 {
		t.Errorf("expected resent invite sequence >= 1, got %d", sentAfterResend[1].Sequence)
	}
	brokenToken := extractToken(sentAfterResend[1].InviteLink)

	// Revoke broken@example.com and verify Accept rejects with ErrInvitationRevoked
	if err := svc.Revoke(ctx, hostID, "tok", byEmail["broken@example.com"].ID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := svc.Accept(ctx, attendeeID, "tok", brokenToken); !errors.Is(err, domain.ErrInvitationRevoked) {
		t.Fatalf("expected ErrInvitationRevoked, got %v", err)
	}

	// Ended meeting blocks Accept even on previously accepted token
	mc.mu.Lock()
	mc.meetings[meetingID].Status = "ended"
	mc.mu.Unlock()
	if _, err := svc.Accept(ctx, attendeeID, "tok", aliceToken); !errors.Is(err, domain.ErrMeetingEnded) {
		t.Fatalf("expected ErrMeetingEnded when meeting ended, got %v", err)
	}
}

func TestInvitationService_EnforcesPerHostHourlyQuota(t *testing.T) {
	ctx := context.Background()
	repo := repository.NewMemoryInvitationRepository()
	hostID := "11111111-1111-4111-8111-111111111111"
	meetingID := "33333333-3333-4333-8333-333333333333"
	mc := &fakeMeetingClient{meetings: map[string]*meetingclient.MeetingInfo{
		meetingID: {ID: meetingID, Title: "Sync", RoomName: "abc-defg-hij", HostID: hostID, Status: "scheduled"},
	}}
	svc := invitation.NewService(repo, nil, mc, nil, "http://localhost:5173", nil)
	defer func() { _ = svc.Shutdown(context.Background()) }()

	// 5 batches of 20 = 100 emails hits MaxInvitesPerHostPerHour
	for batch := 0; batch < 5; batch++ {
		emails := make([]string, 20)
		for i := 0; i < 20; i++ {
			emails[i] = string(rune('a'+batch)) + string(rune('a'+i)) + "@example.com"
		}
		if _, err := svc.CreateBatch(ctx, hostID, "tok", meetingID, emails); err != nil {
			t.Fatalf("batch %d unexpected error: %v", batch, err)
		}
	}

	// 101st email must be rate limited (even on a separate meeting)
	meetingID2 := "44444444-4444-4444-8444-444444444444"
	mc.mu.Lock()
	mc.meetings[meetingID2] = &meetingclient.MeetingInfo{ID: meetingID2, Title: "Sync 2", RoomName: "xyz-abcd-efg", HostID: hostID, Status: "scheduled"}
	mc.mu.Unlock()
	if _, err := svc.CreateBatch(ctx, hostID, "tok", meetingID2, []string{"over@example.com"}); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 101st invite in rolling hour, got %v", err)
	}
}

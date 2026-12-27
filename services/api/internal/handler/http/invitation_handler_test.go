package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"kizuna/api/internal/auth"
	"kizuna/api/internal/domain"
	"kizuna/api/internal/email"
	handler "kizuna/api/internal/handler/http"
	"kizuna/api/internal/invitation"
	"kizuna/api/internal/meetingclient"
	"kizuna/api/internal/repository"
)

type stubMeetingClient struct {
	meeting *meetingclient.MeetingInfo
	err     error
}

func (s *stubMeetingClient) GetMeeting(_ context.Context, _, _ string) (*meetingclient.MeetingInfo, error) {
	if s.err != nil {
		return nil, s.err
	}
	cp := *s.meeting
	return &cp, nil
}

type stubSender struct {
	mu   sync.Mutex
	sent []email.InviteEmail
}

func (s *stubSender) SendMeetingInvite(_ context.Context, msg email.InviteEmail) error {
	s.mu.Lock()
	s.sent = append(s.sent, msg)
	s.mu.Unlock()
	return nil
}

func TestInvitationHandler_EndToEndHTTP(t *testing.T) {
	const (
		hostID     = "11111111-1111-4111-8111-111111111111"
		attendeeID = "22222222-2222-4222-8222-222222222222"
		meetingID  = "33333333-3333-4333-8333-333333333333"
	)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	signer := auth.NewTokenSigner([]byte("test-secret-key-at-least-32-bytes!"), 15*time.Minute)
	authRepo := newFakeAuthRepo()
	authRepo.users[hostID] = &domain.User{ID: hostID, Email: "host@club.edu", Name: "Host"}
	sessionMgr := auth.NewSessionManager(authRepo, signer, 10*time.Second, time.Hour)
	googleClient := auth.NewGoogleClient(auth.GoogleConfig{})
	authHandler := handler.NewAuthHandler(sessionMgr, googleClient, authRepo, signer, "http://localhost:5173", "http://localhost:5173", false)

	mc := &stubMeetingClient{
		meeting: &meetingclient.MeetingInfo{
			ID:       meetingID,
			Title:    "Club Demo",
			RoomName: "abc-defg-hij",
			HostID:   hostID,
			Status:   "active",
		},
	}
	sender := &stubSender{}
	invRepo := repository.NewMemoryInvitationRepository()
	invSvc := invitation.NewService(invRepo, authRepo, mc, sender, "http://localhost:5173", logger)
	invHandler := handler.NewInvitationHandler(logger, invSvc)

	router := handler.NewRouter(logger, nil, authHandler, invHandler)
	hostToken, _ := signer.Mint(hostID)
	attendeeToken, _ := signer.Mint(attendeeID)

	// 1. Missing CSRF header rejected with JSON 400
	req := httptest.NewRequest(http.MethodPost, "/api/v1/invitations", strings.NewReader(`{"meeting_id":"abc-defg-hij","emails":["a@example.com"]}`))
	req.Header.Set("Authorization", "Bearer "+hostToken)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 missing CSRF header, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 2. Host creates batch -> 202 Accepted + X-Request-ID
	body := bytes.NewBufferString(`{"meeting_id":"abc-defg-hij","emails":["peer@club.edu"]}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/invitations", body)
	req.Header.Set("Authorization", "Bearer "+hostToken)
	req.Header.Set("X-Kizuna-Client", "web")
	req.Header.Set("X-Request-ID", "inv-req-1")
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d (%s)", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("X-Request-ID") != "inv-req-1" {
		t.Fatalf("expected X-Request-ID echoed, got %q", rr.Header().Get("X-Request-ID"))
	}

	// Drain async email send
	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := invSvc.Shutdown(shutCtx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	sender.mu.Lock()
	if len(sender.sent) != 1 {
		sender.mu.Unlock()
		t.Fatalf("expected 1 dispatched email, got %d", len(sender.sent))
	}
	link := sender.sent[0].InviteLink
	sender.mu.Unlock()
	token := link[strings.LastIndex(link, "/invite/")+len("/invite/"):]

	// 3. Attendee accepts POST /api/v1/invitations/accept (token in JSON body) -> 200 OK with room_name
	req = httptest.NewRequest(http.MethodPost, "/api/v1/invitations/accept", strings.NewReader(`{"token":"`+token+`"}`))
	req.Header.Set("Authorization", "Bearer "+attendeeToken)
	req.Header.Set("X-Kizuna-Client", "web")
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on accept, got %d (%s)", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "peer@club.edu") {
		t.Fatalf("accept response must not leak invited email PII: %s", rr.Body.String())
	}
	var acceptResp struct {
		Meeting struct {
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &acceptResp); err != nil {
		t.Fatalf("unmarshal accept: %v", err)
	}
	if acceptResp.Meeting.RoomName != "abc-defg-hij" {
		t.Fatalf("expected room_name abc-defg-hij, got %q", acceptResp.Meeting.RoomName)
	}

	// 4. Non-host listing returns 403
	req = httptest.NewRequest(http.MethodGet, "/api/v1/invitations?meeting_id=abc-defg-hij", nil)
	req.Header.Set("Authorization", "Bearer "+attendeeToken)
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-host list, got %d", rr.Code)
	}
}

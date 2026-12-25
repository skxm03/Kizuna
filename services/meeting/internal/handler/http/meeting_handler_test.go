package http_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	handler "kizuna/meeting/internal/handler/http"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
	"kizuna/meeting/internal/service"
)

func makeTestToken(userID string, secret []byte) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claimsBytes, _ := json.Marshal(map[string]any{
		"sub": userID,
		"exp": time.Now().Add(1 * time.Hour).Unix(),
	})
	claims := base64.RawURLEncoding.EncodeToString(claimsBytes)
	unsigned := header + "." + claims
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig
}

func setupTestServer() (http.Handler, string, []byte) {
	jwtSecret := []byte("test-jwt-secret-32-bytes-long!")
	repo := repository.NewMemoryRepository()
	tokenSigner := livekit.NewTokenSigner("test-lk-key", "test-lk-secret", 1*time.Hour)
	meetingSvc := service.NewMeetingService(repo, tokenSigner, "wss://livekit.kizuna.local")

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	router := handler.NewMeetingRouter(logger, meetingSvc, jwtSecret)

	return router, "wss://livekit.kizuna.local", jwtSecret
}

func TestMeetingHandler(t *testing.T) {
	router, _, jwtSecret := setupTestServer()

	hostUserID := "usr_host_123"
	attendeeUserID := "usr_attendee_456"

	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostUserID, jwtSecret)}
	attendeeCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(attendeeUserID, jwtSecret)}

	var createdRoomSlug string
	var createdMeetingID string

	newPost := func(target, body string) *http.Request {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(http.MethodPost, target, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		return req
	}

	t.Run("POST /api/v1/meetings rejects missing CSRF header or cross-site fetch", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/meetings", bytes.NewBufferString(`{"title":"Evil"}`))
		req.AddCookie(hostCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden without X-Kizuna-Client, got %d", rr.Code)
		}

		req2 := newPost("/api/v1/meetings", `{"title":"Evil"}`)
		req2.Header.Set("Sec-Fetch-Site", "cross-site")
		req2.AddCookie(hostCookie)
		rr2 := httptest.NewRecorder()
		router.ServeHTTP(rr2, req2)
		if rr2.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for cross-site fetch, got %d", rr2.Code)
		}
	})

	t.Run("POST /api/v1/meetings rejects oversized JSON body", func(t *testing.T) {
		hugeBody := `{"title":"` + strings.Repeat("a", 5000) + `"}`
		req := newPost("/api/v1/meetings", hugeBody)
		req.AddCookie(hostCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected 413 Request Entity Too Large, got %d", rr.Code)
		}
	})

	t.Run("POST /api/v1/meetings requires authentication", func(t *testing.T) {
		req := newPost("/api/v1/meetings", `{"title":"Sprint Sync"}`)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized, got %d", rr.Code)
		}
	})

	t.Run("POST /api/v1/meetings creates a meeting", func(t *testing.T) {
		req := newPost("/api/v1/meetings", `{"title":"Sprint Sync"}`)
		req.AddCookie(hostCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d. Body: %s", rr.Code, rr.Body.String())
		}

		var res struct {
			Meeting struct {
				ID       string `json:"id"`
				Title    string `json:"title"`
				RoomName string `json:"room_name"`
				Status   string `json:"status"`
			} `json:"meeting"`
		}
		if err := json.NewDecoder(rr.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}

		if res.Meeting.Title != "Sprint Sync" {
			t.Errorf("expected title 'Sprint Sync', got %s", res.Meeting.Title)
		}
		if res.Meeting.Status != "scheduled" {
			t.Errorf("expected status 'scheduled', got %s", res.Meeting.Status)
		}
		if res.Meeting.RoomName == "" {
			t.Errorf("expected non-empty room_name")
		}

		createdRoomSlug = res.Meeting.RoomName
		createdMeetingID = res.Meeting.ID
	})

	t.Run("GET /api/v1/meetings/{id} fetches meeting details", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/meetings/"+createdRoomSlug, nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rr.Code)
		}

		var res struct {
			Meeting struct {
				ID       string `json:"id"`
				RoomName string `json:"room_name"`
			} `json:"meeting"`
		}
		_ = json.NewDecoder(rr.Body).Decode(&res)
		if res.Meeting.ID != createdMeetingID {
			t.Errorf("expected ID %s, got %s", createdMeetingID, res.Meeting.ID)
		}
	})

	t.Run("POST /api/v1/meetings/{id}/join returns waiting_for_host before host arrives", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", "")
		req.AddCookie(attendeeCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusPreconditionFailed {
			t.Fatalf("expected 412 Precondition Failed, got %d", rr.Code)
		}

		var errRes struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(rr.Body).Decode(&errRes)
		if errRes.Code != "waiting_for_host" {
			t.Errorf("expected code 'waiting_for_host', got %s", errRes.Code)
		}
	})

	t.Run("POST /api/v1/meetings/{id}/join activates meeting when host joins", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", "")
		req.AddCookie(hostCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
		}

		var res struct {
			Role    string `json:"role"`
			Token   string `json:"token"`
			Meeting struct {
				Status string `json:"status"`
			} `json:"meeting"`
		}
		_ = json.NewDecoder(rr.Body).Decode(&res)
		if res.Role != "host" {
			t.Errorf("expected role host, got %s", res.Role)
		}
		if res.Meeting.Status != "active" {
			t.Errorf("expected meeting status active, got %s", res.Meeting.Status)
		}
		if res.Token == "" {
			t.Errorf("expected non-empty token")
		}
	})

	t.Run("POST /api/v1/meetings/{id}/join allows attendee to join once active", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", "")
		req.AddCookie(attendeeCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rr.Code)
		}

		var res struct {
			Role  string `json:"role"`
			Token string `json:"token"`
		}
		_ = json.NewDecoder(rr.Body).Decode(&res)
		if res.Role != "attendee" {
			t.Errorf("expected role attendee, got %s", res.Role)
		}
	})

	t.Run("POST /api/v1/meetings/{id}/join allows unauthenticated guest with name", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", `{"name":"Guest Elena"}`)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for guest, got %d. Body: %s", rr.Code, rr.Body.String())
		}

		var res struct {
			Role            string `json:"role"`
			ParticipantName string `json:"participant_name"`
			Token           string `json:"token"`
		}
		_ = json.NewDecoder(rr.Body).Decode(&res)
		if res.Role != "attendee" {
			t.Errorf("expected role attendee, got %s", res.Role)
		}
		if res.ParticipantName != "Guest Elena" {
			t.Errorf("expected participant_name 'Guest Elena', got %s", res.ParticipantName)
		}
	})

	t.Run("POST /api/v1/meetings/{id}/end forbidden for non-host", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/end", "")
		req.AddCookie(attendeeCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden, got %d", rr.Code)
		}
	})

	t.Run("POST /api/v1/meetings/{id}/end succeeds for host", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/end", "")
		req.AddCookie(hostCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rr.Code)
		}
	})

	t.Run("POST /api/v1/meetings/{id}/join returns 410 Gone for ended meeting", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", "")
		req.AddCookie(attendeeCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusGone {
			t.Fatalf("expected 410 Gone, got %d", rr.Code)
		}
	})
}

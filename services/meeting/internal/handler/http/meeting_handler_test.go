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
	meetingSvc := service.NewMeetingService(
		repo,
		tokenSigner,
		"wss://livekit.kizuna.local",
		service.WithRealtimeSecret(jwtSecret),
	)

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

	t.Run("GET /api/v1/meetings/{id} fetches meeting details for authenticated user", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/meetings/"+createdRoomSlug, nil)
		req.AddCookie(attendeeCookie)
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
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", `{"name":"Attendee Bob"}`)
		req.AddCookie(attendeeCookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rr.Code)
		}

		var res struct {
			Role          string `json:"role"`
			Token         string `json:"token"`
			RealtimeToken string `json:"realtime_token"`
		}
		_ = json.NewDecoder(rr.Body).Decode(&res)
		if res.Role != "attendee" {
			t.Errorf("expected role attendee, got %s", res.Role)
		}
		if res.RealtimeToken == "" {
			t.Errorf("expected non-empty realtime_token")
		}
	})

	t.Run("POST /api/v1/meetings/{id}/join rejects unauthenticated guest (ADR 0004)", func(t *testing.T) {
		req := newPost("/api/v1/meetings/"+createdRoomSlug+"/join", `{"name":"Guest Elena"}`)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)

		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 Unauthorized for guest, got %d. Body: %s", rr.Code, rr.Body.String())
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

func TestMeetingHandler_HostControls(t *testing.T) {
	router, _, jwtSecret := setupTestServer()

	hostID := "11111111-1111-4111-8111-111111111111"
	attID := "22222222-2222-4222-8222-222222222222"
	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostID, jwtSecret)}
	attCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(attID, jwtSecret)}

	newReq := func(method, target, body string) *http.Request {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, target, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		return req
	}

	// Create and activate meeting
	createReq := newReq(http.MethodPost, "/api/v1/meetings", `{"title":"Board Sync"}`)
	createReq.AddCookie(hostCookie)
	rrCreate := httptest.NewRecorder()
	router.ServeHTTP(rrCreate, createReq)
	var created struct {
		Meeting struct {
			RoomName         string `json:"room_name"`
			AllowScreenShare bool   `json:"allow_screen_share"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrCreate.Body).Decode(&created)
	slug := created.Meeting.RoomName
	if !created.Meeting.AllowScreenShare {
		t.Fatalf("expected created meeting allow_screen_share=true")
	}

	// Mute/remove before host starts meeting must return 409 Conflict (meeting_not_active)
	t.Run("mute and remove reject scheduled (non-active) meeting with 409", func(t *testing.T) {
		reqMute := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+attID+"/mute", "")
		reqMute.AddCookie(hostCookie)
		rrMute := httptest.NewRecorder()
		router.ServeHTTP(rrMute, reqMute)
		if rrMute.Code != http.StatusConflict {
			t.Fatalf("expected 409 Conflict for mute on scheduled meeting, got %d", rrMute.Code)
		}

		reqRem := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+attID+"/remove", "")
		reqRem.AddCookie(hostCookie)
		rrRem := httptest.NewRecorder()
		router.ServeHTTP(rrRem, reqRem)
		if rrRem.Code != http.StatusConflict {
			t.Fatalf("expected 409 Conflict for remove on scheduled meeting, got %d", rrRem.Code)
		}
	})

	joinHost := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", "")
	joinHost.AddCookie(hostCookie)
	router.ServeHTTP(httptest.NewRecorder(), joinHost)

	t.Run("PATCH settings forbids non-host, validates payload, and updates policy for host", func(t *testing.T) {
		reqAtt := newReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"allow_screen_share":false}`)
		reqAtt.AddCookie(attCookie)
		rrAtt := httptest.NewRecorder()
		router.ServeHTTP(rrAtt, reqAtt)
		if rrAtt.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-host, got %d", rrAtt.Code)
		}

		reqBad := newReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{}`)
		reqBad.AddCookie(hostCookie)
		rrBad := httptest.NewRecorder()
		router.ServeHTTP(rrBad, reqBad)
		if rrBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for missing allow_screen_share, got %d", rrBad.Code)
		}

		reqUnknown := newReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"allow_screen_share":false,"extra":true}`)
		reqUnknown.AddCookie(hostCookie)
		rrUnknown := httptest.NewRecorder()
		router.ServeHTTP(rrUnknown, reqUnknown)
		if rrUnknown.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for unknown JSON field, got %d", rrUnknown.Code)
		}

		reqOK := newReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"allow_screen_share":false}`)
		reqOK.AddCookie(hostCookie)
		rrOK := httptest.NewRecorder()
		router.ServeHTTP(rrOK, reqOK)
		if rrOK.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rrOK.Code, rrOK.Body.String())
		}
		var res struct {
			Meeting struct {
				AllowScreenShare bool `json:"allow_screen_share"`
			} `json:"meeting"`
		}
		_ = json.NewDecoder(rrOK.Body).Decode(&res)
		if res.Meeting.AllowScreenShare {
			t.Errorf("expected allow_screen_share=false")
		}
	})

	t.Run("POST mute enforces host auth, UUID target, and rejects targeting self", func(t *testing.T) {
		reqAtt := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+hostID+"/mute", "")
		reqAtt.AddCookie(attCookie)
		rrAtt := httptest.NewRecorder()
		router.ServeHTTP(rrAtt, reqAtt)
		if rrAtt.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-host mute, got %d", rrAtt.Code)
		}

		reqSelf := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+hostID+"/mute", "")
		reqSelf.AddCookie(hostCookie)
		rrSelf := httptest.NewRecorder()
		router.ServeHTTP(rrSelf, reqSelf)
		if rrSelf.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when host mutes self, got %d", rrSelf.Code)
		}

		reqBadUUID := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/not-a-uuid/mute", "")
		reqBadUUID.AddCookie(hostCookie)
		rrBadUUID := httptest.NewRecorder()
		router.ServeHTTP(rrBadUUID, reqBadUUID)
		if rrBadUUID.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for non-UUID target, got %d", rrBadUUID.Code)
		}

		reqOK := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+attID+"/mute", "")
		reqOK.AddCookie(hostCookie)
		rrOK := httptest.NewRecorder()
		router.ServeHTTP(rrOK, reqOK)
		if rrOK.Code != http.StatusOK {
			t.Fatalf("expected 200 OK on host mute, got %d: %s", rrOK.Code, rrOK.Body.String())
		}
	})

	t.Run("POST remove permanently blocks removed attendee from rejoining and GET meeting", func(t *testing.T) {
		reqAtt := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+hostID+"/remove", "")
		reqAtt.AddCookie(attCookie)
		rrAtt := httptest.NewRecorder()
		router.ServeHTTP(rrAtt, reqAtt)
		if rrAtt.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-host remove, got %d", rrAtt.Code)
		}

		reqOK := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+attID+"/remove", "")
		reqOK.AddCookie(hostCookie)
		rrOK := httptest.NewRecorder()
		router.ServeHTTP(rrOK, reqOK)
		if rrOK.Code != http.StatusOK {
			t.Fatalf("expected 200 OK on remove, got %d: %s", rrOK.Code, rrOK.Body.String())
		}

		reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/meetings/"+slug, nil)
		reqGet.AddCookie(attCookie)
		rrGet := httptest.NewRecorder()
		router.ServeHTTP(rrGet, reqGet)
		if rrGet.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for removed attendee GET meeting, got %d", rrGet.Code)
		}

		reqRejoin := newReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", "")
		reqRejoin.AddCookie(attCookie)
		rrRejoin := httptest.NewRecorder()
		router.ServeHTTP(rrRejoin, reqRejoin)
		if rrRejoin.Code != http.StatusForbidden {
			t.Fatalf("expected 403 Forbidden for removed attendee rejoin, got %d", rrRejoin.Code)
		}
		var errBody struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(rrRejoin.Body).Decode(&errBody)
		if errBody.Code != "participant_removed" {
			t.Errorf("expected code participant_removed, got %q", errBody.Code)
		}
	})
}

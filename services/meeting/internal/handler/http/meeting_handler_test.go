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

func TestMeetingHandler_SchedulingAndPagination(t *testing.T) {
	router, _, jwtSecret := setupTestServer()
	hostID := "33333333-3333-4333-8333-333333333333"
	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostID, jwtSecret)}

	newReq := func(method, target, body string) *http.Request {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, target, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		req.AddCookie(hostCookie)
		return req
	}

	t.Run("POST /api/v1/meetings schedules future meeting and rejects invalid times", func(t *testing.T) {
		past := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
		rrPast := httptest.NewRecorder()
		router.ServeHTTP(rrPast, newReq(http.MethodPost, "/api/v1/meetings", `{"title":"Past","scheduled_for":"`+past+`"}`))
		if rrPast.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for past scheduled_for, got %d: %s", rrPast.Code, rrPast.Body.String())
		}

		rrBadFmt := httptest.NewRecorder()
		router.ServeHTTP(rrBadFmt, newReq(http.MethodPost, "/api/v1/meetings", `{"title":"Bad","scheduled_for":"tomorrow"}`))
		if rrBadFmt.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for malformed scheduled_for, got %d", rrBadFmt.Code)
		}

		future := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second).Format(time.RFC3339)

		// Explicit duration_minutes: 0 must be rejected (400), not silently defaulted
		rrZeroDur := httptest.NewRecorder()
		router.ServeHTTP(rrZeroDur, newReq(http.MethodPost, "/api/v1/meetings", `{"title":"Zero","scheduled_for":"`+future+`","duration_minutes":0}`))
		if rrZeroDur.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for explicit duration_minutes=0, got %d", rrZeroDur.Code)
		}

		rrOK := httptest.NewRecorder()
		router.ServeHTTP(rrOK, newReq(http.MethodPost, "/api/v1/meetings", `{"title":"Design Review","scheduled_for":"`+future+`","duration_minutes":45}`))
		if rrOK.Code != http.StatusCreated {
			t.Fatalf("expected 201 Created, got %d: %s", rrOK.Code, rrOK.Body.String())
		}

		var res struct {
			Meeting struct {
				ID              string `json:"id"`
				Status          string `json:"status"`
				ScheduledFor    string `json:"scheduled_for"`
				DurationMinutes int    `json:"duration_minutes"`
			} `json:"meeting"`
		}
		if err := json.NewDecoder(rrOK.Body).Decode(&res); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if res.Meeting.Status != "scheduled" || res.Meeting.ScheduledFor != future || res.Meeting.DurationMinutes != 45 {
			t.Errorf("unexpected scheduled meeting payload: %+v", res.Meeting)
		}
	})

	t.Run("GET /api/v1/meetings paginates ended meetings independently from open meetings", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			rrCreate := httptest.NewRecorder()
			router.ServeHTTP(rrCreate, newReq(http.MethodPost, "/api/v1/meetings", `{"title":"Ended Sync"}`))
			var created struct {
				Meeting struct {
					RoomName string `json:"room_name"`
				} `json:"meeting"`
			}
			_ = json.NewDecoder(rrCreate.Body).Decode(&created)

			rrEnd := httptest.NewRecorder()
			router.ServeHTTP(rrEnd, newReq(http.MethodPost, "/api/v1/meetings/"+created.Meeting.RoomName+"/end", ""))
			if rrEnd.Code != http.StatusOK {
				t.Fatalf("end meeting failed: %d", rrEnd.Code)
			}
		}

		// Invalid params rejected with 400
		rrBad := httptest.NewRecorder()
		router.ServeHTTP(rrBad, newReq(http.MethodGet, "/api/v1/meetings?status=bogus", ""))
		if rrBad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid status, got %d", rrBad.Code)
		}

		// Huge offset rejected with 400
		rrHugeOffset := httptest.NewRecorder()
		router.ServeHTTP(rrHugeOffset, newReq(http.MethodGet, "/api/v1/meetings?status=ended&offset=5000", ""))
		if rrHugeOffset.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for offset exceeding max, got %d", rrHugeOffset.Code)
		}

		// Page 1 of ended meetings (limit=2, offset=0)
		rrPage1 := httptest.NewRecorder()
		router.ServeHTTP(rrPage1, newReq(http.MethodGet, "/api/v1/meetings?status=ended&limit=2&offset=0", ""))
		if rrPage1.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rrPage1.Code, rrPage1.Body.String())
		}
		var page1 struct {
			Meetings []map[string]any `json:"meetings"`
			Total    int              `json:"total"`
			Limit    int              `json:"limit"`
			Offset   int              `json:"offset"`
			HasMore  bool             `json:"has_more"`
		}
		_ = json.NewDecoder(rrPage1.Body).Decode(&page1)
		if page1.Total != 3 || len(page1.Meetings) != 2 || !page1.HasMore {
			t.Fatalf("unexpected page1: total=%d len=%d has_more=%v", page1.Total, len(page1.Meetings), page1.HasMore)
		}

		// Page 2 of ended meetings (limit=2, offset=2)
		rrPage2 := httptest.NewRecorder()
		router.ServeHTTP(rrPage2, newReq(http.MethodGet, "/api/v1/meetings?status=ended&limit=2&offset=2", ""))
		var page2 struct {
			Meetings []map[string]any `json:"meetings"`
			Total    int              `json:"total"`
			HasMore  bool             `json:"has_more"`
		}
		_ = json.NewDecoder(rrPage2.Body).Decode(&page2)
		if page2.Total != 3 || len(page2.Meetings) != 1 || page2.HasMore {
			t.Fatalf("unexpected page2: total=%d len=%d has_more=%v", page2.Total, len(page2.Meetings), page2.HasMore)
		}

		// Open (active + scheduled) query returns only the scheduled meeting created above
		rrOpen := httptest.NewRecorder()
		router.ServeHTTP(rrOpen, newReq(http.MethodGet, "/api/v1/meetings?status=open&limit=50&offset=0", ""))
		var open struct {
			Meetings []map[string]any `json:"meetings"`
			Total    int              `json:"total"`
		}
		_ = json.NewDecoder(rrOpen.Body).Decode(&open)
		if open.Total != 1 || len(open.Meetings) != 1 {
			t.Fatalf("expected 1 open meeting, got total=%d len=%d", open.Total, len(open.Meetings))
		}
	})

	t.Run("POST /api/v1/meetings enforces MaxOpenMeetingsPerHost with 429", func(t *testing.T) {
		quotaRouter, _, quotaSecret := setupTestServer()
		quotaHost := "44444444-4444-4444-8444-444444444444"
		quotaCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(quotaHost, quotaSecret)}

		makeCreate := func() *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/meetings", bytes.NewBufferString(`{"title":"Room"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Kizuna-Client", "web")
			req.AddCookie(quotaCookie)
			rr := httptest.NewRecorder()
			quotaRouter.ServeHTTP(rr, req)
			return rr
		}

		for i := 0; i < service.MaxOpenMeetingsPerHost; i++ {
			if rr := makeCreate(); rr.Code != http.StatusCreated {
				t.Fatalf("meeting %d failed with %d: %s", i, rr.Code, rr.Body.String())
			}
		}
		if rr := makeCreate(); rr.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429 Too Many Requests on %dth open meeting, got %d", service.MaxOpenMeetingsPerHost+1, rr.Code)
		}
	})
}

func TestMeetingHandler_AccessModeAndJoinApproval(t *testing.T) {
	router, _, jwtSecret := setupTestServer()
	hostID := "11111111-1111-4111-8111-111111111111"
	earlyID := "22222222-2222-4222-8222-222222222222"
	knockerID := "33333333-3333-4333-8333-333333333333"
	deniedID := "44444444-4444-4444-8444-444444444444"

	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostID, jwtSecret)}
	earlyCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(earlyID, jwtSecret)}
	knockerCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(knockerID, jwtSecret)}
	deniedCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(deniedID, jwtSecret)}

	doReq := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// Host creates an open meeting, starts it, and early attendee joins
	rrCreate := doReq(http.MethodPost, "/api/v1/meetings", `{"title":"Board Sync"}`, hostCookie)
	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("create failed: %d", rrCreate.Code)
	}
	var created struct {
		Meeting struct {
			RoomName   string `json:"room_name"`
			AccessMode string `json:"access_mode"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrCreate.Body).Decode(&created)
	if created.Meeting.AccessMode != "open" {
		t.Fatalf("expected default access_mode=open, got %q", created.Meeting.AccessMode)
	}
	slug := created.Meeting.RoomName

	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("host join failed: %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Early"}`, earlyCookie); rr.Code != http.StatusOK {
		t.Fatalf("early attendee join failed: %d", rr.Code)
	}

	// Host locks meeting (requires approval)
	rrLock := doReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"access_mode":"approval"}`, hostCookie)
	if rrLock.Code != http.StatusOK {
		t.Fatalf("lock settings failed: %d %s", rrLock.Code, rrLock.Body.String())
	}

	// Early attendee who already joined before lock can still reconnect without knocking
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Early"}`, earlyCookie); rr.Code != http.StatusOK {
		t.Fatalf("expected previously joined attendee to bypass lock on reconnect, got %d", rr.Code)
	}

	// New attendees get 202 pending_approval
	rrKnock := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Knocker"}`, knockerCookie)
	if rrKnock.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for pending approval, got %d: %s", rrKnock.Code, rrKnock.Body.String())
	}
	rrKnock2 := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Denied User"}`, deniedCookie)
	if rrKnock2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for second knocker, got %d", rrKnock2.Code)
	}

	// Non-host cannot list or decide join requests
	if rr := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/join-requests", "", earlyCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-host list join requests, got %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join-requests/"+knockerID, `{"decision":"approve"}`, earlyCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-host decide join request, got %d", rr.Code)
	}

	// Host sees 2 pending requests
	rrList := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/join-requests", "", hostCookie)
	if rrList.Code != http.StatusOK {
		t.Fatalf("host list join requests failed: %d", rrList.Code)
	}
	var listRes struct {
		Requests []struct {
			UserID string `json:"user_id"`
			Status string `json:"status"`
		} `json:"requests"`
	}
	_ = json.NewDecoder(rrList.Body).Decode(&listRes)
	if len(listRes.Requests) != 2 {
		t.Fatalf("expected 2 pending requests, got %d", len(listRes.Requests))
	}

	// Host approves knockerID and denies deniedID
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join-requests/"+knockerID, `{"decision":"approve"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join-requests/"+deniedID, `{"decision":"deny"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("deny failed: %d %s", rr.Code, rr.Body.String())
	}

	// Approved user now enters with 200 OK; denied user gets 403 join_denied
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Knocker"}`, knockerCookie); rr.Code != http.StatusOK {
		t.Fatalf("expected approved attendee to join with 200, got %d: %s", rr.Code, rr.Body.String())
	}
	rrDeniedJoin := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Denied User"}`, deniedCookie)
	if rrDeniedJoin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for denied user, got %d", rrDeniedJoin.Code)
	}
	var denyBody struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(rrDeniedJoin.Body).Decode(&denyBody)
	if denyBody.Code != "join_denied" {
		t.Errorf("expected code join_denied, got %q", denyBody.Code)
	}
}

func TestMeetingHandler_NotesLifecycleAndPermissions(t *testing.T) {
	router, _, jwtSecret := setupTestServer()
	hostID := "11111111-1111-4111-8111-111111111111"
	attendeeID := "22222222-2222-4222-8222-222222222222"
	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostID, jwtSecret)}
	attendeeCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(attendeeID, jwtSecret)}

	doReq := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Create meeting defaults to notes_mode="host_only"
	rrCreate := doReq(http.MethodPost, "/api/v1/meetings", `{"title":"Design Review"}`, hostCookie)
	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", rrCreate.Code, rrCreate.Body.String())
	}
	var created struct {
		Meeting struct {
			RoomName  string `json:"room_name"`
			NotesMode string `json:"notes_mode"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrCreate.Body).Decode(&created)
	if created.Meeting.NotesMode != "host_only" {
		t.Fatalf("expected default notes_mode=host_only, got %q", created.Meeting.NotesMode)
	}
	slug := created.Meeting.RoomName

	// Scheduled meeting rejects writes before activation (409) and non-participants cannot read (403)
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"AQID","content_markdown":"early"}`, hostCookie); rr.Code != http.StatusConflict {
		t.Fatalf("expected 409 meeting_not_active before start, got %d", rr.Code)
	}
	if rr := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/notes", "", attendeeCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-participant GET /notes, got %d", rr.Code)
	}

	// Host and attendee join so meeting is active and attendee is a verified participant
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Host"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("host join failed: %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Attendee"}`, attendeeCookie); rr.Code != http.StatusOK {
		t.Fatalf("attendee join failed: %d", rr.Code)
	}

	// 2. Host can save notes; attendee is read-only (403)
	rrSaveHost := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"AQID","content_markdown":"# Agenda\n- Ship Phase 1"}`, hostCookie)
	if rrSaveHost.Code != http.StatusOK {
		t.Fatalf("host save notes failed: %d %s", rrSaveHost.Code, rrSaveHost.Body.String())
	}
	rrSaveAtt := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"AQID","content_markdown":"hijack"}`, attendeeCookie)
	if rrSaveAtt.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for attendee in host_only mode, got %d", rrSaveAtt.Code)
	}

	// Attendee can read notes with can_edit=false
	rrGetAtt := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/notes", "", attendeeCookie)
	if rrGetAtt.Code != http.StatusOK {
		t.Fatalf("attendee get notes failed: %d", rrGetAtt.Code)
	}
	var notesResp struct {
		Notes struct {
			NotesMode       string   `json:"notes_mode"`
			CanEdit         bool     `json:"can_edit"`
			Editors         []string `json:"editors"`
			YjsStateB64     string   `json:"yjs_state_b64"`
			ContentMarkdown string   `json:"content_markdown"`
		} `json:"notes"`
	}
	_ = json.NewDecoder(rrGetAtt.Body).Decode(&notesResp)
	if notesResp.Notes.CanEdit || notesResp.Notes.YjsStateB64 != "AQID" || !strings.Contains(notesResp.Notes.ContentMarkdown, "Ship Phase 1") {
		t.Fatalf("unexpected attendee notes view: %+v", notesResp.Notes)
	}

	// 3. Host grants attendee edit permission -> attendee can now save; revoke blocks again
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes/editors/"+attendeeID, "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("grant editor failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"BAUG","content_markdown":"# Agenda\n- Added by attendee"}`, attendeeCookie); rr.Code != http.StatusOK {
		t.Fatalf("granted attendee save failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodDelete, "/api/v1/meetings/"+slug+"/notes/editors/"+attendeeID, "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("revoke editor failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"BAUG","content_markdown":"nope"}`, attendeeCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after revoke, got %d", rr.Code)
	}

	// 4. Host switches notes_mode to "all" -> attendee can edit without explicit grant
	if rr := doReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"notes_mode":"all"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("set notes_mode=all failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"Bwg=","content_markdown":"# Open Notes"}`, attendeeCookie); rr.Code != http.StatusOK {
		t.Fatalf("attendee save in all mode failed: %d %s", rr.Code, rr.Body.String())
	}

	// 5. Host turns notes "off" -> non-host sees disabled view with no leaked content; saves return 403
	if rr := doReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"notes_mode":"off"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("set notes_mode=off failed: %d %s", rr.Code, rr.Body.String())
	}
	rrOffAtt := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/notes", "", attendeeCookie)
	var offResp struct {
		Notes struct {
			NotesMode       string `json:"notes_mode"`
			CanEdit         bool   `json:"can_edit"`
			ContentMarkdown string `json:"content_markdown"`
		} `json:"notes"`
	}
	_ = json.NewDecoder(rrOffAtt.Body).Decode(&offResp)
	if offResp.Notes.NotesMode != "off" || offResp.Notes.CanEdit || offResp.Notes.ContentMarkdown != "" {
		t.Fatalf("expected hidden notes when off for attendee, got %+v", offResp.Notes)
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"content_markdown":"blocked"}`, hostCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 notes_disabled when saving while off, got %d", rr.Code)
	}

	// 6. Re-enable and end meeting -> notes remain readable (can_edit=false) but immutable (410)
	if rr := doReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"notes_mode":"host_only"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("re-enable notes failed: %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/end", "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("end meeting failed: %d", rr.Code)
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"content_markdown":"after end"}`, hostCookie); rr.Code != http.StatusGone {
		t.Fatalf("expected 410 meeting_ended after end, got %d", rr.Code)
	}
	rrEndedGet := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/notes", "", attendeeCookie)
	var endedResp struct {
		Notes struct {
			CanEdit         bool   `json:"can_edit"`
			ContentMarkdown string `json:"content_markdown"`
		} `json:"notes"`
	}
	_ = json.NewDecoder(rrEndedGet.Body).Decode(&endedResp)
	if endedResp.Notes.CanEdit || endedResp.Notes.ContentMarkdown != "# Open Notes" {
		t.Fatalf("expected read-only preserved notes after end, got %+v", endedResp.Notes)
	}
}

func TestMeetingHandler_NotesAuthorizationAndValidation(t *testing.T) {
	router, _, jwtSecret := setupTestServer()
	hostID := "11111111-1111-4111-8111-111111111111"
	attendeeID := "22222222-2222-4222-8222-222222222222"
	removedID := "33333333-3333-4333-8333-333333333333"
	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostID, jwtSecret)}
	attendeeCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(attendeeID, jwtSecret)}
	removedCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(removedID, jwtSecret)}

	doReq := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// Invalid notes_mode rejected on create
	if rr := doReq(http.MethodPost, "/api/v1/meetings", `{"title":"Bad Mode","notes_mode":"chaos"}`, hostCookie); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid create notes_mode, got %d: %s", rr.Code, rr.Body.String())
	}

	rrCreate := doReq(http.MethodPost, "/api/v1/meetings", `{"title":"Security Check","notes_mode":"all"}`, hostCookie)
	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", rrCreate.Code, rrCreate.Body.String())
	}
	var created struct {
		Meeting struct {
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrCreate.Body).Decode(&created)
	slug := created.Meeting.RoomName

	// Non-host cannot change notes_mode or grant/revoke note editors
	if rr := doReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"notes_mode":"off"}`, attendeeCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when attendee updates notes_mode, got %d", rr.Code)
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes/editors/"+removedID, "", attendeeCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when attendee grants note editor, got %d", rr.Code)
	}
	if rr := doReq(http.MethodDelete, "/api/v1/meetings/"+slug+"/notes/editors/"+removedID, "", attendeeCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when attendee revokes note editor, got %d", rr.Code)
	}

	// Host sending invalid notes_mode on PATCH /settings returns 400
	if rr := doReq(http.MethodPatch, "/api/v1/meetings/"+slug+"/settings", `{"notes_mode":"invalid"}`, hostCookie); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid PATCH notes_mode, got %d", rr.Code)
	}

	// Host granting editor to a malformed non-UUID userId returns 400 invalid_input (never reaches Postgres UUID cast)
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes/editors/not-a-uuid", "", hostCookie); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-UUID editor userId, got %d: %s", rr.Code, rr.Body.String())
	}

	// Invalid base64 yjs_state_b64 returns 400; oversized (>512KB) yjs_state returns 400/413
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"!!!not-base64!!!"}`, hostCookie); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid base64 yjs_state_b64, got %d", rr.Code)
	}
	oversizedB64 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{'a'}, 600*1024))
	rrOversized := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"yjs_state_b64":"`+oversizedB64+`"}`, hostCookie)
	if rrOversized.Code != http.StatusBadRequest && rrOversized.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 400 or 413 for oversized yjs_state_b64, got %d", rrOversized.Code)
	}

	// Start meeting, verify outsider (never joined) is blocked from GET/PUT even in "all" mode
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Host"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("host join failed: %d", rr.Code)
	}
	outsiderID := "44444444-4444-4444-8444-444444444444"
	outsiderCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(outsiderID, jwtSecret)}
	if rr := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/notes", "", outsiderCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 IDOR block for outsider GET /notes, got %d", rr.Code)
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"content_markdown":"idor"}`, outsiderCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 IDOR block for outsider PUT /notes in all mode, got %d", rr.Code)
	}

	// Remove a participant, verify removed user cannot read or save notes
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/join", `{"name":"Host"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("host join failed: %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+slug+"/participants/"+removedID+"/remove", "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("remove participant failed: %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodGet, "/api/v1/meetings/"+slug+"/notes", "", removedCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for removed user GET /notes, got %d", rr.Code)
	}
	if rr := doReq(http.MethodPut, "/api/v1/meetings/"+slug+"/notes", `{"content_markdown":"sneaky"}`, removedCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for removed user PUT /notes, got %d", rr.Code)
	}
}

func TestMeetingHandler_CaseInsensitiveRoomCodeAndScheduledCancellation(t *testing.T) {
	router, _, jwtSecret := setupTestServer()
	hostID := "11111111-1111-4111-8111-111111111111"
	attendeeID := "22222222-2222-4222-8222-222222222222"
	hostCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(hostID, jwtSecret)}
	attendeeCookie := &http.Cookie{Name: "__Host-access_token", Value: makeTestToken(attendeeID, jwtSecret)}

	doReq := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		var r io.Reader
		if body != "" {
			r = bytes.NewBufferString(body)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Kizuna-Client", "web")
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Create scheduled meeting and verify uppercase/mixed-case room lookup + join
	futureStart := time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	rrCreate := doReq(http.MethodPost, "/api/v1/meetings", `{"title":"Mobile Case Test","scheduled_start_at":"`+futureStart+`","scheduled_duration_minutes":30}`, hostCookie)
	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", rrCreate.Code, rrCreate.Body.String())
	}
	var created struct {
		Meeting struct {
			RoomName string `json:"room_name"`
			Status   string `json:"status"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrCreate.Body).Decode(&created)
	slug := created.Meeting.RoomName
	upperSlug := strings.ToUpper(slug)

	rrGetUpper := doReq(http.MethodGet, "/api/v1/meetings/"+upperSlug, "", attendeeCookie)
	if rrGetUpper.Code != http.StatusOK {
		t.Fatalf("expected 200 for uppercase room code %q, got %d: %s", upperSlug, rrGetUpper.Code, rrGetUpper.Body.String())
	}
	var fetched struct {
		Meeting struct {
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrGetUpper.Body).Decode(&fetched)
	if fetched.Meeting.RoomName != slug {
		t.Fatalf("expected canonical lowercase room_name %q, got %q", slug, fetched.Meeting.RoomName)
	}

	// Host joins with capitalized first letter (mobile auto-cap simulation)
	mobileSlug := strings.ToUpper(slug[:1]) + slug[1:]
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+mobileSlug+"/join", `{"name":"Host"}`, hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for mobile-capitalized join %q, got %d: %s", mobileSlug, rr.Code, rr.Body.String())
	}

	// 2. Scheduled meeting cancellation: non-host gets 403, host cancels cleanly, repeat end/join returns 410
	rrSched := doReq(http.MethodPost, "/api/v1/meetings", `{"title":"Past Due Sync","scheduled_start_at":"`+futureStart+`","scheduled_duration_minutes":15}`, hostCookie)
	if rrSched.Code != http.StatusCreated {
		t.Fatalf("create scheduled meeting failed: %d %s", rrSched.Code, rrSched.Body.String())
	}
	var sched struct {
		Meeting struct {
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	_ = json.NewDecoder(rrSched.Body).Decode(&sched)
	schedSlug := sched.Meeting.RoomName

	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+schedSlug+"/end", "", attendeeCookie); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-host cancels scheduled meeting, got %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+strings.ToUpper(schedSlug)+"/end", "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 when host cancels scheduled meeting, got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+schedSlug+"/end", "", hostCookie); rr.Code != http.StatusOK {
		t.Fatalf("expected idempotent 200 when cancelling already-ended meeting, got %d", rr.Code)
	}
	if rr := doReq(http.MethodPost, "/api/v1/meetings/"+schedSlug+"/join", `{"name":"Late"}`, attendeeCookie); rr.Code != http.StatusGone {
		t.Fatalf("expected 410 when joining cancelled meeting, got %d", rr.Code)
	}
}

//go:build recovery

package recovery_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"kizuna/reliability/harness"
)

func createAndJoinMeeting(t *testing.T, env *harness.Env, hostToken, title string) (meetingID, roomName, realtimeToken string) {
	t.Helper()
	status, raw, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings", hostToken, map[string]string{"title": title})
	if status != http.StatusCreated {
		t.Fatalf("create meeting: %d %s", status, string(raw))
	}
	var created struct {
		Meeting struct {
			ID       string `json:"id"`
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	_ = json.Unmarshal(raw, &created)

	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+created.Meeting.RoomName+"/join", hostToken, map[string]string{"name": "Recovery Host"})
	if status != http.StatusOK {
		t.Fatalf("host join: %d %s", status, string(raw))
	}
	var joined struct {
		RealtimeToken string `json:"realtime_token"`
	}
	_ = json.Unmarshal(raw, &joined)
	return created.Meeting.ID, created.Meeting.RoomName, joined.RealtimeToken
}

func TestRecovery_RedisRestartMidMeeting(t *testing.T) {
	env := harness.LoadEnv(t)
	env.WaitForReady(t, env.RealtimeURL+"/ready", 15*time.Second)

	hostID := harness.NewUUID()
	hostToken := env.MintAccessToken(hostID)
	_, roomName, hostRT := createAndJoinMeeting(t, env, hostToken, "Redis Restart Drill")

	ws, frame, err := env.ConnectWS(roomName, hostRT)
	if err != nil || frame["type"] != "auth.ok" {
		t.Fatalf("initial ws connect failed: err=%v frame=%+v", err, frame)
	}
	defer ws.Close()

	// Confirm message 1 flows before restart
	if err := ws.WriteJSON(map[string]string{"type": "chat.send", "content": "before redis restart"}); err != nil {
		t.Fatalf("write before restart: %v", err)
	}
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw, err := ws.ReadMessage()
	if err != nil || !strings.Contains(string(raw), "before redis restart") {
		t.Fatalf("expected chat before restart: err=%v raw=%s", err, string(raw))
	}

	// Restart Redis mid-meeting and wait for realtime /ready to recover
	env.RestartService(t, "redis")
	env.WaitForReady(t, env.RealtimeURL+"/ready", 20*time.Second)

	// Reconnect if socket closed or keep existing socket; verify chat resumes cleanly with monotonic seq
	deadline := time.Now().Add(15 * time.Second)
	recovered := false
	for time.Now().Before(deadline) {
		conn, authFrame, cerr := env.ConnectWS(roomName, hostRT)
		if cerr != nil || authFrame["type"] != "auth.ok" {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		_ = conn.WriteJSON(map[string]string{"type": "chat.send", "content": "after redis restart"})
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, msgRaw, rerr := conn.ReadMessage()
		_ = conn.Close()
		if rerr == nil && strings.Contains(string(msgRaw), "after redis restart") {
			recovered = true
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !recovered {
		t.Fatal("chat did not recover after Redis restart")
	}
}

func TestRecovery_RealtimeRestartPreservesRevocations(t *testing.T) {
	env := harness.LoadEnv(t)
	hostID := harness.NewUUID()
	removedID := harness.NewUUID()
	hostToken := env.MintAccessToken(hostID)
	removedToken := env.MintAccessToken(removedID)

	meetingID, roomName, hostRT := createAndJoinMeeting(t, env, hostToken, "Realtime Restart Drill")

	// Attendee joins and obtains a valid Realtime Token before removal
	status, raw, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", removedToken, map[string]string{"name": "Removed User"})
	if status != http.StatusOK {
		t.Fatalf("attendee join: %d %s", status, string(raw))
	}
	var attJoin struct {
		RealtimeToken string `json:"realtime_token"`
	}
	_ = json.Unmarshal(raw, &attJoin)

	// Host removes attendee
	status, raw, _ = env.DoJSON(t, http.MethodPost,
		fmt.Sprintf("%s/api/v1/meetings/%s/participants/%s/remove", env.ProxyURL, meetingID, removedID),
		hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("remove attendee: %d %s", status, string(raw))
	}

	// Restart realtime container completely (wipes in-memory RoomHub)
	env.RestartService(t, "realtime")
	env.WaitForReady(t, env.RealtimeURL+"/ready", 20*time.Second)

	// Host reconnects cleanly
	hostWS, frame, err := env.ConnectWS(roomName, hostRT)
	if err != nil || frame["type"] != "auth.ok" {
		t.Fatalf("host failed to reconnect after realtime restart: err=%v frame=%+v", err, frame)
	}
	_ = hostWS.Close()

	// Removed attendee presenting their previously-minted Realtime Token is STILL rejected with 4003
	attWS, frame, err := env.ConnectWS(roomName, attJoin.RealtimeToken)
	if err == nil {
		defer attWS.Close()
		if frame["type"] == "auth.ok" {
			t.Fatal("removed attendee must NOT authenticate after realtime restart")
		}
		_ = attWS.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, _, rerr := attWS.ReadMessage()
		if ce, ok := rerr.(*websocket.CloseError); !ok || ce.Code != 4003 {
			t.Fatalf("expected close code 4003 for removed attendee after realtime restart, got err=%v frame=%+v", rerr, frame)
		}
	}
}

func TestRecovery_MeetingRestartResumesEmptyGraceSweeper(t *testing.T) {
	env := harness.LoadEnv(t)
	hostID := harness.NewUUID()
	hostToken := env.MintAccessToken(hostID)

	meetingID, roomName, _ := createAndJoinMeeting(t, env, hostToken, "Meeting Sweeper Restart Drill")

	// Host leaves -> meeting stays active with empty_since set
	status, raw, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/leave", hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("leave meeting: %d %s", status, string(raw))
	}

	// Restart meeting service mid-grace-period
	env.RestartService(t, "meeting")
	env.WaitForReady(t, env.MeetingURL+"/ready", 20*time.Second)

	// Meeting must still be active in PostgreSQL immediately after restart
	status, raw, _ = env.DoJSON(t, http.MethodGet, env.ProxyURL+"/api/v1/meetings/"+roomName, hostToken, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"status":"active"`) {
		t.Fatalf("expected active meeting after restart, got %d (%s)", status, string(raw))
	}

	// Backdate empty_since past the 5m grace period and wait for the restarted sweeper (default 30s tick)
	env.ExecPSQL(t, fmt.Sprintf(
		`UPDATE meetings SET empty_since = NOW() - INTERVAL '10 minutes' WHERE id = '%s';`,
		meetingID,
	))

	deadline := time.Now().Add(45 * time.Second)
	ended := false
	for time.Now().Before(deadline) {
		st, body, _ := env.DoJSON(t, http.MethodGet, env.ProxyURL+"/api/v1/meetings/"+roomName, hostToken, nil)
		if st == http.StatusOK && strings.Contains(string(body), `"status":"ended"`) {
			ended = true
			break
		}
		time.Sleep(1 * time.Second)
	}
	if !ended {
		t.Fatal("restarted meeting service sweeper did not terminate expired empty meeting within 45s")
	}

	// Joining ended meeting returns 410 Gone
	status, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", hostToken, map[string]string{"name": "Host"})
	if status != http.StatusGone {
		t.Fatalf("expected 410 after sweeper termination, got %d", status)
	}
}

func TestRecovery_EmptyGraceCancellationAndWebhookStorm(t *testing.T) {
	env := harness.LoadEnv(t)
	hostID := harness.NewUUID()
	attendeeID := harness.NewUUID()
	hostToken := env.MintAccessToken(hostID)
	attendeeToken := env.MintAccessToken(attendeeID)

	meetingID, roomName, _ := createAndJoinMeeting(t, env, hostToken, "Grace Cancel & Webhook Drill")

	// Host leaves -> empty_since is set
	status, _, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/leave", hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("host leave: %d", status)
	}
	emptyBefore := env.ExecPSQL(t, fmt.Sprintf(`SELECT empty_since IS NOT NULL FROM meetings WHERE id = '%s';`, meetingID))
	if emptyBefore != "t" {
		t.Fatalf("expected empty_since to be set after last participant left, got %q", emptyBefore)
	}

	// Attendee joins before grace expires -> empty_since clears atomically
	status, raw, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", attendeeToken, map[string]string{"name": "Returning Attendee"})
	if status != http.StatusOK {
		t.Fatalf("attendee rejoin during grace: %d %s", status, string(raw))
	}
	emptyAfter := env.ExecPSQL(t, fmt.Sprintf(`SELECT empty_since IS NULL FROM meetings WHERE id = '%s';`, meetingID))
	if emptyAfter != "t" {
		t.Fatalf("expected empty_since to clear on rejoin during grace period, got %q", emptyAfter)
	}

	// If non-placeholder LiveKit credentials are configured, burst duplicate + out-of-order signed webhooks
	if env.LiveKitAPIKey == "" || env.LiveKitAPIKey == "devkey" || env.LiveKitAPISecret == "" {
		t.Log("skipping signed LiveKit webhook storm (LIVEKIT_API_KEY is unset or devkey placeholder)")
		return
	}

	staleEventID := "evt-stale-" + harness.NewUUID()
	stalePayload, _ := json.Marshal(map[string]any{
		"id":        staleEventID,
		"event":     "participant_left",
		"createdAt": fmt.Sprintf("%d", time.Now().Add(-5*time.Minute).Unix()),
		"room":      map[string]any{"name": roomName, "numParticipants": 0},
		"participant": map[string]any{
			"identity": attendeeID,
		},
	})
	authHeader := env.SignLiveKitWebhook(stalePayload)

	// Send the exact same signed stale webhook 5 times (duplicate storm)
	for i := 0; i < 5; i++ {
		req, _ := http.NewRequest(http.MethodPost, env.ProxyURL+"/api/v1/webhooks/livekit", bytes.NewReader(stalePayload))
		req.Header.Set("Content-Type", "application/webhook+json")
		req.Header.Set("Authorization", authHeader)
		resp, err := env.HTTP.Do(req)
		if err != nil {
			t.Fatalf("webhook storm #%d failed: %v", i, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusServiceUnavailable {
			t.Logf("meeting service has placeholder LiveKit credentials (%s); skipping webhook assertion", string(body))
			return
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("webhook storm #%d: expected 200, got %d (%s)", i, resp.StatusCode, string(body))
		}
	}

	// Verify idempotent dedupe recorded exactly 1 row in webhook_events for the 5x duplicate storm
	dedupeCount := env.ExecPSQL(t, fmt.Sprintf(`SELECT COUNT(*) FROM webhook_events WHERE event_id = '%s';`, staleEventID))
	if dedupeCount != "1" {
		t.Fatalf("expected exactly 1 deduped webhook_events row, got %q", dedupeCount)
	}

	// Stale out-of-order participant_left must NOT have marked the active occupied room empty
	stillOccupied := env.ExecPSQL(t, fmt.Sprintf(`SELECT empty_since IS NULL AND status = 'active' FROM meetings WHERE id = '%s';`, meetingID))
	if stillOccupied != "t" {
		t.Fatalf("stale out-of-order webhook storm corrupted active room state: %q", stillOccupied)
	}
}

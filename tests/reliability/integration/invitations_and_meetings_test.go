//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"kizuna/reliability/harness"
)

var inviteLinkRe = regexp.MustCompile(`/invite/([A-Za-z0-9_-]+)`)

func TestIntegration_EmailInvitationAndMailpitAcceptFlow(t *testing.T) {
	env := harness.LoadEnv(t)
	env.WaitForReady(t, env.APIURL+"/ready", 15*time.Second)
	env.WaitForReady(t, env.MeetingURL+"/ready", 15*time.Second)

	hostID := harness.NewUUID()
	attendeeID := harness.NewUUID()
	recipientEmail := fmt.Sprintf("invitee-%s@club.kizuna.local", hostID[:8])
	env.SeedUser(t, hostID, fmt.Sprintf("host-%s@club.kizuna.local", hostID[:8]), "Club Host")
	env.SeedUser(t, attendeeID, fmt.Sprintf("personal-%s@gmail.com", attendeeID[:8]), "Club Member")

	hostToken := env.MintAccessToken(hostID)
	attendeeToken := env.MintAccessToken(attendeeID)

	// 1. Host creates and starts a meeting through Nginx
	status, raw, headers := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings", hostToken, map[string]string{
		"title": "Integration Sync 絆",
	})
	if status != http.StatusCreated {
		t.Fatalf("create meeting: status=%d body=%s", status, string(raw))
	}
	if headers.Get("X-Request-ID") == "" {
		t.Error("expected X-Request-ID header on meeting creation response")
	}

	var createResp struct {
		Meeting struct {
			ID       string `json:"id"`
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	if err := json.Unmarshal(raw, &createResp); err != nil {
		t.Fatalf("decode create meeting: %v", err)
	}
	meetingID := createResp.Meeting.ID
	roomName := createResp.Meeting.RoomName

	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", hostToken, map[string]string{"name": "Club Host"})
	if status != http.StatusOK {
		t.Fatalf("host join: status=%d body=%s", status, string(raw))
	}

	// 2. Host dispatches async email invitation (202 Accepted)
	status, raw, headers = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/invitations", hostToken, map[string]any{
		"meeting_id": meetingID,
		"emails":     []string{recipientEmail},
	})
	if status != http.StatusAccepted {
		t.Fatalf("create invitation: expected 202, got %d (%s)", status, string(raw))
	}
	if headers.Get("X-Request-ID") == "" {
		t.Error("expected X-Request-ID header on invitation response")
	}

	// 3. Verify real SMTP delivery in Mailpit and extract tracked /invite/{token}
	msg, rawMIME := env.WaitForMailpitEmail(t, recipientEmail, 10*time.Second)
	if !strings.Contains(rawMIME, "MIME-Version: 1.0") || !strings.Contains(rawMIME, "Message-ID:") {
		t.Fatalf("raw MIME missing required headers:\n%s", rawMIME)
	}
	matches := inviteLinkRe.FindStringSubmatch(msg.Text)
	if len(matches) < 2 {
		t.Fatalf("could not extract /invite/{token} from email body:\n%s", msg.Text)
	}
	inviteToken := matches[1]

	// 4. Attendee signed in with a different email accepts the tracked Invitation Link (POST JSON body)
	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/invitations/accept", attendeeToken, map[string]string{
		"token": inviteToken,
	})
	if status != http.StatusOK {
		t.Fatalf("accept invitation: expected 200, got %d (%s)", status, string(raw))
	}
	if strings.Contains(string(raw), recipientEmail) {
		t.Fatalf("accept response must not leak invited email PII: %s", string(raw))
	}
	var acceptResp struct {
		Invitation struct {
			Status string `json:"status"`
		} `json:"invitation"`
		Meeting struct {
			RoomName string `json:"room_name"`
		} `json:"meeting"`
	}
	if err := json.Unmarshal(raw, &acceptResp); err != nil {
		t.Fatalf("decode accept: %v", err)
	}
	if acceptResp.Invitation.Status != "accepted" || acceptResp.Meeting.RoomName != roomName {
		t.Fatalf("unexpected accept payload: %+v", acceptResp)
	}

	// 4b. Attendee joins the accepted meeting using the resolved Room Name
	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+acceptResp.Meeting.RoomName+"/join", attendeeToken, map[string]string{"name": "Club Member"})
	if status != http.StatusOK || !strings.Contains(string(raw), `"realtime_token"`) {
		t.Fatalf("attendee join after accept failed: status=%d body=%s", status, string(raw))
	}

	// 5. Verify Host sees status=accepted via GET /api/v1/invitations?meeting_id=...
	status, raw, _ = env.DoJSON(t, http.MethodGet, env.ProxyURL+"/api/v1/invitations?meeting_id="+meetingID, hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("list invitations: expected 200, got %d (%s)", status, string(raw))
	}
	if !strings.Contains(string(raw), `"status":"accepted"`) {
		t.Fatalf("expected accepted status in list: %s", string(raw))
	}
}

func TestIntegration_InvitationGuardsAndRevocation(t *testing.T) {
	env := harness.LoadEnv(t)
	hostID := harness.NewUUID()
	attendeeID := harness.NewUUID()
	env.SeedUser(t, hostID, fmt.Sprintf("host-%s@club.kizuna.local", hostID[:8]), "Guard Host")
	env.SeedUser(t, attendeeID, fmt.Sprintf("att-%s@club.kizuna.local", attendeeID[:8]), "Guard Attendee")

	hostToken := env.MintAccessToken(hostID)
	attendeeToken := env.MintAccessToken(attendeeID)

	status, raw, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings", hostToken, map[string]string{"title": "Guard Test"})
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

	// Non-host cannot send invitations (403)
	status, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/invitations", attendeeToken, map[string]any{
		"meeting_id": created.Meeting.ID,
		"emails":     []string{"someone@club.kizuna.local"},
	})
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 for non-host invite, got %d", status)
	}

	// Host invites two people: revoke one, end meeting to block the other
	revokedEmail := fmt.Sprintf("revoked-%s@club.kizuna.local", hostID[:8])
	endedEmail := fmt.Sprintf("ended-%s@club.kizuna.local", hostID[:8])
	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/invitations", hostToken, map[string]any{
		"meeting_id": created.Meeting.ID,
		"emails":     []string{revokedEmail, endedEmail},
	})
	if status != http.StatusAccepted {
		t.Fatalf("create batch: %d %s", status, string(raw))
	}
	var batch struct {
		Invitations []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"invitations"`
	}
	_ = json.Unmarshal(raw, &batch)

	revokedMsg, _ := env.WaitForMailpitEmail(t, revokedEmail, 10*time.Second)
	endedMsg, _ := env.WaitForMailpitEmail(t, endedEmail, 10*time.Second)
	revokedToken := inviteLinkRe.FindStringSubmatch(revokedMsg.Text)[1]
	endedToken := inviteLinkRe.FindStringSubmatch(endedMsg.Text)[1]

	var revokedID string
	for _, inv := range batch.Invitations {
		if inv.Email == revokedEmail {
			revokedID = inv.ID
		}
	}
	status, _, _ = env.DoJSON(t, http.MethodDelete, env.ProxyURL+"/api/v1/invitations/"+revokedID, hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("revoke invitation: expected 200, got %d", status)
	}

	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/invitations/accept", attendeeToken, map[string]string{
		"token": revokedToken,
	})
	if status != http.StatusGone || !strings.Contains(string(raw), "invitation_revoked") {
		t.Fatalf("expected 410 invitation_revoked, got %d (%s)", status, string(raw))
	}

	// Host activates then ends the meeting -> second invitation link returns 410 meeting_ended
	_, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+created.Meeting.RoomName+"/join", hostToken, map[string]string{"name": "Guard Host"})
	status, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+created.Meeting.ID+"/end", hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("end meeting: expected 200, got %d", status)
	}

	status, raw, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/invitations/accept", attendeeToken, map[string]string{
		"token": endedToken,
	})
	if status != http.StatusGone || !strings.Contains(string(raw), "meeting_ended") {
		t.Fatalf("expected 410 meeting_ended, got %d (%s)", status, string(raw))
	}
}

func TestIntegration_CrossServiceMeetingChatAndHostControls(t *testing.T) {
	env := harness.LoadEnv(t)
	env.WaitForReady(t, env.RealtimeURL+"/ready", 15*time.Second)

	hostID := harness.NewUUID()
	attendeeID := harness.NewUUID()
	hostToken := env.MintAccessToken(hostID)
	attendeeToken := env.MintAccessToken(attendeeID)

	status, raw, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings", hostToken, map[string]string{"title": "Realtime Integration"})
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
	roomName := created.Meeting.RoomName

	join := func(tok, name string) string {
		st, body, _ := env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", tok, map[string]string{"name": name})
		if st != http.StatusOK {
			t.Fatalf("join %s: status=%d body=%s", name, st, string(body))
		}
		var res struct {
			RealtimeToken string `json:"realtime_token"`
		}
		_ = json.Unmarshal(body, &res)
		return res.RealtimeToken
	}

	hostRT := join(hostToken, "Host")
	attRT := join(attendeeToken, "Attendee")

	hostWS, authFrame, err := env.ConnectWS(roomName, hostRT)
	if err != nil || authFrame["type"] != "auth.ok" {
		t.Fatalf("host ws auth failed: err=%v frame=%+v", err, authFrame)
	}
	defer hostWS.Close()

	attWS, authFrame, err := env.ConnectWS(roomName, attRT)
	if err != nil || authFrame["type"] != "auth.ok" {
		t.Fatalf("attendee ws auth failed: err=%v frame=%+v", err, authFrame)
	}
	defer attWS.Close()

	// Ordered chat broadcast across Nginx -> Realtime -> Redis Pub/Sub
	if err := hostWS.WriteJSON(map[string]string{"type": "chat.send", "content": "hello integration"}); err != nil {
		t.Fatalf("send chat: %v", err)
	}
	_ = attWS.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msgRaw, err := attWS.ReadMessage()
	if err != nil {
		t.Fatalf("attendee read chat: %v", err)
	}
	if !strings.Contains(string(msgRaw), `"content":"hello integration"`) || !strings.Contains(string(msgRaw), `"seq":1`) {
		t.Fatalf("unexpected chat frame: %s", string(msgRaw))
	}

	// Host removes attendee -> attendee receives control.participant_removed and close code 4003
	status, raw, _ = env.DoJSON(t, http.MethodPost,
		fmt.Sprintf("%s/api/v1/meetings/%s/participants/%s/remove", env.ProxyURL, created.Meeting.ID, attendeeID),
		hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("remove participant: %d %s", status, string(raw))
	}

	gotRemovedFrame := false
	gotClose4003 := false
	_ = attWS.SetReadDeadline(time.Now().Add(5 * time.Second))
	for i := 0; i < 4; i++ {
		_, frameRaw, rerr := attWS.ReadMessage()
		if rerr != nil {
			var closeErr *websocket.CloseError
			if ce, ok := rerr.(*websocket.CloseError); ok {
				closeErr = ce
			}
			if closeErr != nil && closeErr.Code == 4003 {
				gotClose4003 = true
			}
			break
		}
		if strings.Contains(string(frameRaw), "control.participant_removed") {
			gotRemovedFrame = true
		}
	}
	if !gotRemovedFrame || !gotClose4003 {
		t.Fatalf("expected removal control frame + close 4003, got frame=%v close4003=%v", gotRemovedFrame, gotClose4003)
	}

	// Removed attendee cannot rejoin via REST (403)
	status, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", attendeeToken, map[string]string{"name": "Attendee"})
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 on removed attendee rejoin, got %d", status)
	}

	// Host ends meeting -> host socket receives meeting_ended + close 4004, subsequent join returns 410
	status, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+created.Meeting.ID+"/end", hostToken, nil)
	if status != http.StatusOK {
		t.Fatalf("end meeting: %d", status)
	}
	gotEndFrame := false
	gotClose4004 := false
	_ = hostWS.SetReadDeadline(time.Now().Add(5 * time.Second))
	for i := 0; i < 4; i++ {
		_, frameRaw, rerr := hostWS.ReadMessage()
		if rerr != nil {
			if ce, ok := rerr.(*websocket.CloseError); ok && ce.Code == 4004 {
				gotClose4004 = true
			}
			break
		}
		if strings.Contains(string(frameRaw), "control.meeting_ended") {
			gotEndFrame = true
		}
	}
	if !gotEndFrame || !gotClose4004 {
		t.Fatalf("expected meeting_ended frame + close 4004 on host ws, got frame=%v close4004=%v", gotEndFrame, gotClose4004)
	}
	status, _, _ = env.DoJSON(t, http.MethodPost, env.ProxyURL+"/api/v1/meetings/"+roomName+"/join", hostToken, map[string]string{"name": "Host"})
	if status != http.StatusGone {
		t.Fatalf("expected 410 after end, got %d", status)
	}
}

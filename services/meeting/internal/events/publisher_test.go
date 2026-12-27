package events_test

import (
	"context"
	"encoding/json"
	"testing"

	"kizuna/meeting/internal/events"
)

func TestControlEvent_NormalizeAndJSON(t *testing.T) {
	allow := false
	evt := &events.ControlEvent{
		Type:             events.TypeScreenSharePolicy,
		Room:             "abc-defg-hij",
		ActorID:          "usr_host",
		AllowScreenShare: &allow,
	}

	raw, err := events.MarshalControlEvent(evt)
	if err != nil {
		t.Fatalf("marshal control event: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded["type"] != "control.screen_share_policy" {
		t.Errorf("unexpected type: %v", decoded["type"])
	}
	if decoded["room"] != "abc-defg-hij" || decoded["actor_id"] != "usr_host" {
		t.Errorf("unexpected room/actor: %v", decoded)
	}
	if decoded["allow_screen_share"] != false {
		t.Errorf("expected allow_screen_share=false, got %v", decoded["allow_screen_share"])
	}
	if decoded["id"] == "" || decoded["sent_at"] == "" {
		t.Errorf("expected auto-populated id and sent_at, got %v", decoded)
	}

	if _, err := events.MarshalControlEvent(&events.ControlEvent{Type: events.TypeMeetingEnded}); err == nil {
		t.Error("expected error when room is missing")
	}

	noop := events.NewNoopPublisher()
	if err := noop.Publish(context.Background(), evt); err != nil {
		t.Fatalf("noop publisher returned error: %v", err)
	}
}

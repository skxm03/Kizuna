package hub_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"kizuna/realtime/internal/chat"
	"kizuna/realtime/internal/domain"
	"kizuna/realtime/internal/hub"
	"kizuna/realtime/internal/pubsub"
)

func TestRoomHub_BroadcastIsolationAndCleanup(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broadcaster := pubsub.NewMemoryBroadcaster()
	chatSvc := chat.NewService(broadcaster)
	roomHub := hub.NewRoomHub(logger, broadcaster)

	ctx := context.Background()
	c1 := hub.NewClient("usr_1", 8)
	c2 := hub.NewClient("usr_2", 8)
	cOther := hub.NewClient("usr_3", 8)

	if err := roomHub.Join(ctx, "aaa-bbbb-ccc", c1); err != nil {
		t.Fatalf("join c1: %v", err)
	}
	if err := roomHub.Join(ctx, "aaa-bbbb-ccc", c2); err != nil {
		t.Fatalf("join c2: %v", err)
	}
	if err := roomHub.Join(ctx, "zzz-yyyy-xxx", cOther); err != nil {
		t.Fatalf("join cOther: %v", err)
	}

	if _, err := chatSvc.SendMessage(ctx, &domain.ChatMessage{
		Room:       "aaa-bbbb-ccc",
		SenderID:   "usr_1",
		SenderName: "Alice",
		SenderRole: "host",
		Content:    "Hello room A",
	}); err != nil {
		t.Fatalf("send message: %v", err)
	}

	// Both peers in room A receive the message with seq == 1
	for _, c := range []*hub.Client{c1, c2} {
		select {
		case raw := <-c.Send:
			var got domain.ChatMessage
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if got.Seq != 1 || got.Content != "Hello room A" {
				t.Errorf("unexpected payload for %s: %+v", c.ID, got)
			}
		case <-time.After(1 * time.Second):
			t.Fatalf("timed out waiting for message on %s", c.ID)
		}
	}

	// Room B must NOT receive Room A's message
	select {
	case raw := <-cOther.Send:
		t.Fatalf("room isolation broken: room B received %s", string(raw))
	case <-time.After(50 * time.Millisecond):
	}

	// Leaving all clients tears down the room cleanly
	roomHub.Leave("aaa-bbbb-ccc", c1)
	roomHub.Leave("aaa-bbbb-ccc", c2)
	roomHub.Leave("zzz-yyyy-xxx", cOther)

	if roomHub.RoomCount() != 0 {
		t.Errorf("expected 0 active rooms after all clients leave, got %d", roomHub.RoomCount())
	}
}

func TestRoomHub_EvictsSlowConsumer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broadcaster := pubsub.NewMemoryBroadcaster()
	chatSvc := chat.NewService(broadcaster)
	roomHub := hub.NewRoomHub(logger, broadcaster)

	ctx := context.Background()
	slow := hub.NewClient("usr_slow", 1) // tiny queue
	if err := roomHub.Join(ctx, "abc-defg-hij", slow); err != nil {
		t.Fatalf("join slow: %v", err)
	}

	// Send 5 messages without draining slow.Send; slow client should be evicted (channel closed)
	for i := 0; i < 5; i++ {
		_, _ = chatSvc.SendMessage(ctx, &domain.ChatMessage{
			Room:       "abc-defg-hij",
			SenderID:   "usr_fast",
			SenderName: "Fast",
			SenderRole: "attendee",
			Content:    "burst",
		})
	}

	deadline := time.After(1 * time.Second)
	for {
		select {
		case _, ok := <-slow.Send:
			if !ok {
				return // Evicted cleanly
			}
		case <-deadline:
			t.Fatal("expected slow consumer channel to be closed")
		}
	}
}

func TestRoomHub_PerUserCapConcurrentJoinsAndShutdown(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broadcaster := pubsub.NewMemoryBroadcaster()
	roomHub := hub.NewRoomHub(logger, broadcaster)
	ctx := context.Background()

	// Concurrent joins on a brand-new room must not race or leak subscriptions
	var wg sync.WaitGroup
	clients := make([]*hub.Client, 3)
	for i := 0; i < 3; i++ {
		clients[i] = hub.NewClient("usr_same", 8)
		wg.Add(1)
		go func(c *hub.Client) {
			defer wg.Done()
			if err := roomHub.Join(ctx, "cap-room-abc", c); err != nil {
				t.Errorf("unexpected join error: %v", err)
			}
		}(clients[i])
	}
	wg.Wait()

	// 4th concurrent socket for the same user in the same room is rejected
	fourth := hub.NewClient("usr_same", 8)
	if err := roomHub.Join(ctx, "cap-room-abc", fourth); !errors.Is(err, hub.ErrTooManyConnections) {
		t.Fatalf("expected ErrTooManyConnections, got %v", err)
	}

	// Shutdown closes all active clients and tears down rooms
	roomHub.Shutdown()
	if roomHub.RoomCount() != 0 {
		t.Errorf("expected 0 rooms after Shutdown, got %d", roomHub.RoomCount())
	}
	for _, c := range clients {
		select {
		case _, ok := <-c.Send:
			if ok {
				t.Error("expected client channel to be closed after Shutdown")
			}
		default:
			t.Error("expected client channel to be closed immediately after Shutdown")
		}
	}
	if err := roomHub.Join(ctx, "cap-room-abc", hub.NewClient("usr_late", 8)); !errors.Is(err, hub.ErrHubClosed) {
		t.Fatalf("expected ErrHubClosed after Shutdown, got %v", err)
	}
}

func TestRoomHub_ControlEventRoutingAndEviction(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broadcaster := pubsub.NewMemoryBroadcaster()
	roomHub := hub.NewRoomHub(logger, broadcaster)
	ctx := context.Background()

	room := "ctrl-room-abc"
	hostClient := hub.NewClient("usr_host", 8)
	targetTab1 := hub.NewClient("usr_target", 8)
	targetTab2 := hub.NewClient("usr_target", 8)
	bystander := hub.NewClient("usr_other", 8)

	for _, c := range []*hub.Client{hostClient, targetTab1, targetTab2, bystander} {
		if err := roomHub.Join(ctx, room, c); err != nil {
			t.Fatalf("join %s: %v", c.ID, err)
		}
	}

	t.Run("control.participant_muted delivers only to target user", func(t *testing.T) {
		payload := []byte(`{"type":"control.participant_muted","room":"ctrl-room-abc","actor_id":"usr_host","target_id":"usr_target","seq":1}`)
		broadcaster.PublishRaw(room, payload)

		for _, c := range []*hub.Client{targetTab1, targetTab2} {
			select {
			case raw := <-c.Send:
				if string(raw) != string(payload) {
					t.Errorf("unexpected payload: %s", string(raw))
				}
			case <-time.After(1 * time.Second):
				t.Fatalf("target tab did not receive mute control event")
			}
		}

		for _, c := range []*hub.Client{hostClient, bystander} {
			select {
			case raw := <-c.Send:
				t.Fatalf("non-target %s should not receive mute event, got %s", c.ID, string(raw))
			case <-time.After(40 * time.Millisecond):
			}
		}
	})

	t.Run("control.screen_share_policy fans out to all clients", func(t *testing.T) {
		payload := []byte(`{"type":"control.screen_share_policy","room":"ctrl-room-abc","actor_id":"usr_host","allow_screen_share":false,"seq":2}`)
		broadcaster.PublishRaw(room, payload)

		for _, c := range []*hub.Client{hostClient, targetTab1, targetTab2, bystander} {
			select {
			case raw := <-c.Send:
				if string(raw) != string(payload) {
					t.Errorf("unexpected policy payload for %s: %s", c.ID, string(raw))
				}
			case <-time.After(1 * time.Second):
				t.Fatalf("%s did not receive screen share policy event", c.ID)
			}
		}
	})

	t.Run("control.participant_removed delivers to target tabs then closes with 4003", func(t *testing.T) {
		payload := []byte(`{"type":"control.participant_removed","room":"ctrl-room-abc","actor_id":"usr_host","target_id":"usr_target","seq":3}`)
		broadcaster.PublishRaw(room, payload)

		for _, c := range []*hub.Client{targetTab1, targetTab2} {
			select {
			case raw, ok := <-c.Send:
				if !ok || string(raw) != string(payload) {
					t.Fatalf("expected removal frame before close, got ok=%v raw=%s", ok, string(raw))
				}
			case <-time.After(1 * time.Second):
				t.Fatal("timed out waiting for removal frame")
			}
			select {
			case _, ok := <-c.Send:
				if ok {
					t.Fatal("expected target send channel to close after removal frame")
				}
			case <-time.After(1 * time.Second):
				t.Fatal("timed out waiting for target channel close")
			}
			code, _ := c.CloseInfo()
			if code != hub.CloseCodeRemoved {
				t.Errorf("expected close code %d, got %d", hub.CloseCodeRemoved, code)
			}
		}

		// Host and bystander remain connected and do not receive removal toast
		select {
		case raw := <-bystander.Send:
			t.Fatalf("bystander should not receive removal frame, got %s", string(raw))
		case <-time.After(40 * time.Millisecond):
		}
	})

	t.Run("control.join_requested delivers only to host target_id", func(t *testing.T) {
		payload := []byte(`{"type":"control.join_requested","room":"ctrl-room-abc","actor_id":"usr_knocker","target_id":"usr_host","requester_id":"usr_knocker","requester_name":"Alice","seq":3}`)
		broadcaster.PublishRaw(room, payload)

		select {
		case raw := <-hostClient.Send:
			if string(raw) != string(payload) {
				t.Errorf("host payload mismatch: %s", string(raw))
			}
		case <-time.After(1 * time.Second):
			t.Fatal("timed out waiting for join_requested on host")
		}

		select {
		case raw := <-bystander.Send:
			t.Fatalf("bystander should not receive join_requested, got %s", string(raw))
		case <-time.After(40 * time.Millisecond):
		}
	})

	t.Run("control.meeting_ended delivers to remaining clients and closes room with 4004", func(t *testing.T) {
		payload := []byte(`{"type":"control.meeting_ended","room":"ctrl-room-abc","actor_id":"usr_host","seq":4}`)
		broadcaster.PublishRaw(room, payload)

		for _, c := range []*hub.Client{hostClient, bystander} {
			select {
			case raw, ok := <-c.Send:
				if !ok || string(raw) != string(payload) {
					t.Fatalf("expected meeting_ended frame for %s, got ok=%v", c.ID, ok)
				}
			case <-time.After(1 * time.Second):
				t.Fatalf("timed out waiting for meeting_ended on %s", c.ID)
			}
			select {
			case _, ok := <-c.Send:
				if ok {
					t.Fatalf("expected %s channel closed after meeting_ended", c.ID)
				}
			case <-time.After(1 * time.Second):
				t.Fatalf("timed out waiting for close on %s", c.ID)
			}
			code, _ := c.CloseInfo()
			if code != hub.CloseCodeMeetingEnded {
				t.Errorf("expected close code %d, got %d", hub.CloseCodeMeetingEnded, code)
			}
		}

		if roomHub.RoomCount() != 0 {
			t.Errorf("expected room to be torn down after meeting_ended, got %d active rooms", roomHub.RoomCount())
		}
	})
}

type closingBroadcaster struct {
	ch       chan []byte
	canceled chan struct{}
}

func (b *closingBroadcaster) PublishChat(_ context.Context, msg *domain.ChatMessage) (*domain.ChatMessage, error) {
	return msg, nil
}

func (b *closingBroadcaster) CheckRoomAccess(_ context.Context, _, _ string) error {
	return nil
}

func (b *closingBroadcaster) CheckNotesEditPermission(_ context.Context, _, _, _ string) error {
	return nil
}

func (b *closingBroadcaster) PublishNotesUpdate(_ context.Context, _, _, _, _ string) error {
	return nil
}

func (b *closingBroadcaster) GetNotesUpdates(_ context.Context, _ string) ([]string, error) {
	return []string{}, nil
}

func (b *closingBroadcaster) PublishNotesAwareness(_ context.Context, _, _, _ string) error {
	return nil
}

func (b *closingBroadcaster) SubscribeRoom(_ context.Context, _ string) (<-chan []byte, func(), error) {
	var once sync.Once
	return b.ch, func() {
		once.Do(func() { close(b.canceled) })
	}, nil
}

func TestRoomHub_CancelsSubscriptionOnUnexpectedClose(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := &closingBroadcaster{
		ch:       make(chan []byte),
		canceled: make(chan struct{}),
	}
	roomHub := hub.NewRoomHub(logger, b)

	client := hub.NewClient("usr_1", 4)
	if err := roomHub.Join(context.Background(), "drop-test-abc", client); err != nil {
		t.Fatalf("join: %v", err)
	}

	// Simulate upstream Pub/Sub channel closing on backpressure without Leave()
	close(b.ch)

	select {
	case <-b.canceled:
	case <-time.After(1 * time.Second):
		t.Fatal("expected RoomHub.fanoutLoop to invoke subscription cancel() on unexpected channel close")
	}

	select {
	case _, ok := <-client.Send:
		if ok {
			t.Fatal("expected client send channel closed")
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for client close")
	}
}

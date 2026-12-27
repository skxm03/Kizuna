package chat_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"kizuna/realtime/internal/chat"
	"kizuna/realtime/internal/domain"
	"kizuna/realtime/internal/pubsub"
)

func TestChatService_SendMessage(t *testing.T) {
	broadcaster := pubsub.NewMemoryBroadcaster()
	svc := chat.NewService(broadcaster)
	ctx := context.Background()

	t.Run("assigns monotonic seq and trims content", func(t *testing.T) {
		m1, err := svc.SendMessage(ctx, &domain.ChatMessage{
			Room:       "abc-defg-hij",
			SenderID:   "usr_1",
			SenderName: "Alice",
			SenderRole: "host",
			Content:    "  Hello club!  ",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m1.Seq != 1 || m1.Content != "Hello club!" || m1.ID == "" || m1.Type != domain.EventChatMessage {
			t.Fatalf("unexpected first message: %+v", m1)
		}

		m2, err := svc.SendMessage(ctx, &domain.ChatMessage{
			Room:       "abc-defg-hij",
			SenderID:   "usr_2",
			SenderName: "Bob",
			SenderRole: "attendee",
			Content:    "Hi Alice",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if m2.Seq != 2 {
			t.Fatalf("expected seq 2, got %d", m2.Seq)
		}
	})

	t.Run("rejects empty and oversized messages", func(t *testing.T) {
		_, err := svc.SendMessage(ctx, &domain.ChatMessage{
			Room:    "abc-defg-hij",
			Content: "   \n\t ",
		})
		if !errors.Is(err, chat.ErrEmptyMessage) {
			t.Fatalf("expected ErrEmptyMessage, got %v", err)
		}

		_, err = svc.SendMessage(ctx, &domain.ChatMessage{
			Room:    "abc-defg-hij",
			Content: strings.Repeat("a", chat.MaxMessageRunes+1),
		})
		if !errors.Is(err, chat.ErrMessageTooLong) {
			t.Fatalf("expected ErrMessageTooLong, got %v", err)
		}
	})
}

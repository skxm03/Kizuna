package chat

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"kizuna/realtime/internal/domain"
	"kizuna/realtime/internal/pubsub"
)

const MaxMessageRunes = 2000

var (
	ErrEmptyMessage   = errors.New("message content must not be empty")
	ErrMessageTooLong = errors.New("message exceeds 2000 character limit")
	ErrMissingRoom    = errors.New("room name is required")
)

// Service validates, sequences, and broadcasts ephemeral in-meeting chat messages.
type Service interface {
	SendMessage(ctx context.Context, msg *domain.ChatMessage) (*domain.ChatMessage, error)
}

type chatService struct {
	broadcaster pubsub.Broadcaster
}

// NewService creates a chat Service backed by the given Broadcaster.
func NewService(broadcaster pubsub.Broadcaster) Service {
	return &chatService{broadcaster: broadcaster}
}

func (s *chatService) SendMessage(ctx context.Context, msg *domain.ChatMessage) (*domain.ChatMessage, error) {
	if msg == nil || strings.TrimSpace(msg.Room) == "" {
		return nil, ErrMissingRoom
	}

	content := strings.TrimSpace(msg.Content)
	if content == "" {
		return nil, ErrEmptyMessage
	}
	if utf8.RuneCountInString(content) > MaxMessageRunes {
		return nil, ErrMessageTooLong
	}

	canonical := &domain.ChatMessage{
		Type:       domain.EventChatMessage,
		ID:         newUUID(),
		Room:       msg.Room,
		SenderID:   msg.SenderID,
		SenderName: msg.SenderName,
		SenderRole: msg.SenderRole,
		Content:    content,
		SentAt:     time.Now().UTC(),
	}

	return s.broadcaster.PublishChat(ctx, canonical)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

package chat

import (
	"context"

	"kizuna/realtime/internal/domain"
)

// Service defines contracts for in-meeting chat persistence and broadcasting.
type Service interface {
	SendMessage(ctx context.Context, msg *domain.ChatMessage) error
}

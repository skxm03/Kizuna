package chat

import (
	"context"

	"github.com/skxm03/kizuna/services/realtime/internal/domain"
)

// Service defines contracts for in-meeting chat persistence and broadcasting.
type Service interface {
	SendMessage(ctx context.Context, msg *domain.ChatMessage) error
}


package service

import (
	"context"

	"github.com/skxm03/kizuna/services/realtime/internal/domain"
)

// RealtimeService orchestrates presence, room messaging, and pubsub fan-out.
type RealtimeService interface {
	PublishEvent(ctx context.Context, roomID string, evt *domain.Event) error
}


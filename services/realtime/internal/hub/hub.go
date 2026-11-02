package hub

import (
	"context"

	"github.com/skxm03/kizuna/services/realtime/internal/domain"
)

// Hub defines room subscription and broadcast contracts.
type Hub interface {
	Broadcast(ctx context.Context, roomID string, event *domain.Event) error
}


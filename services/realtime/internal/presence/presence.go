package presence

import "context"

// Tracker defines contracts for tracking user online presence in rooms.
type Tracker interface {
	SetOnline(ctx context.Context, roomID, userID string) error
	SetOffline(ctx context.Context, roomID, userID string) error
	GetParticipants(ctx context.Context, roomID string) ([]string, error)
}


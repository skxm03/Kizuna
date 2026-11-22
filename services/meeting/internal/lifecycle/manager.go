package lifecycle

import (
	"context"

	"kizuna/meeting/internal/domain"
)

// Manager handles meeting transitions (start, pause, end).
type Manager interface {
	StartMeeting(ctx context.Context, meetingID string) (*domain.Meeting, error)
	EndMeeting(ctx context.Context, meetingID string) (*domain.Meeting, error)
}

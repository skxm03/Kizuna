package lifecycle

import (
	"context"

	"github.com/skxm03/kizuna/services/meeting/internal/domain"
)

// Manager handles meeting transitions (start, pause, end).
type Manager interface {
	StartMeeting(ctx context.Context, meetingID string) (*domain.Meeting, error)
	EndMeeting(ctx context.Context, meetingID string) (*domain.Meeting, error)
}


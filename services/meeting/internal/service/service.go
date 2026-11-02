package service

import (
	"context"

	"github.com/skxm03/kizuna/services/meeting/internal/domain"
)

// MeetingService manages meeting operations.
type MeetingService interface {
	CreateMeeting(ctx context.Context, hostID, title, description string) (*domain.Meeting, error)
	GetMeeting(ctx context.Context, id string) (*domain.Meeting, error)
	JoinMeeting(ctx context.Context, meetingID, userID string) (string, error)
}


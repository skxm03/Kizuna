package service

import (
	"context"

	"github.com/skxm03/kizuna/services/api/internal/domain"
)

// UserService defines the boundaries for user-related business operations.
type UserService interface {
	GetUser(ctx context.Context, id string) (*domain.User, error)
}

// SessionService defines the boundaries for session operations.
type SessionService interface {
	ValidateSession(ctx context.Context, token string) (*domain.Session, error)
}

// InvitationService defines the boundaries for invitation operations.
type InvitationService interface {
	SendInvitation(ctx context.Context, inv *domain.Invitation) error
}


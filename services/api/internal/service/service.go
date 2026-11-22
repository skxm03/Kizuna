package service

import (
	"context"

	"kizuna/api/internal/domain"
)

// InvitationService defines boundaries for invitation operations.
type InvitationService interface {
	SendInvitation(ctx context.Context, inv *domain.Invitation) error
}

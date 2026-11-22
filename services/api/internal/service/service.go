package service

import (
	"context"

	"github.com/skxm03/kizuna/services/api/internal/domain"
)

// InvitationService defines boundaries for invitation operations.
type InvitationService interface {
	SendInvitation(ctx context.Context, inv *domain.Invitation) error
}

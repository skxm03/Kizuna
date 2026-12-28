package domain

import (
	"errors"
	"time"
)

// Invitation lifecycle statuses.
const (
	InvitationStatusPending  = "pending"
	InvitationStatusSent     = "sent"
	InvitationStatusFailed   = "failed"
	InvitationStatusAccepted = "accepted"
	InvitationStatusRevoked  = "revoked"
)

// Invitation domain sentinel errors.
var (
	ErrInvalidInput              = errors.New("invalid input")
	ErrUnauthorized              = errors.New("unauthorized")
	ErrForbidden                 = errors.New("forbidden")
	ErrUserNotFound              = errors.New("user not found")
	ErrParticipantRemoved        = errors.New("you have been removed from this meeting")
	ErrMeetingNotFound           = errors.New("meeting not found")
	ErrMeetingEnded              = errors.New("meeting has ended")
	ErrMeetingServiceUnavailable = errors.New("meeting service unavailable")
	ErrInvitationNotFound        = errors.New("invitation not found")
	ErrInvitationRevoked         = errors.New("invitation has been revoked")
	ErrInvitationExpired         = errors.New("invitation has expired")
	ErrInvitationAlreadyAccepted = errors.New("invitation has already been accepted")
	ErrTooManyInvitations        = errors.New("meeting invitation limit exceeded")
	ErrRateLimited               = errors.New("invitation rate limit exceeded")
)

// User represents a Kizuna user account.
type User struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	AvatarURL string    `json:"avatar_url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Session represents an authenticated user session.
type Session struct {
	ID                string     `json:"id"`
	UserID            string     `json:"user_id"`
	TokenHash         string     `json:"-"`
	PreviousTokenHash *string    `json:"-"`
	RotatedAt         *time.Time `json:"rotated_at,omitempty"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	UserAgent         string     `json:"user_agent,omitempty"`
	IPAddress         string     `json:"ip_address,omitempty"`
	RotationCounter   int        `json:"rotation_counter"`
	ExpiresAt         time.Time  `json:"expires_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

// Invitation represents a Host-issued email invitation carrying a tracked Invitation Link.
type Invitation struct {
	ID               string     `json:"id"`
	MeetingID        string     `json:"meeting_id"`
	RoomName         string     `json:"room_name"`
	MeetingTitle     string     `json:"meeting_title"`
	Email            string     `json:"email"`
	InvitedBy        string     `json:"invited_by"`
	TokenHash        string     `json:"-"`
	Status           string     `json:"status"`
	SentAt           *time.Time `json:"sent_at,omitempty"`
	AcceptedAt       *time.Time `json:"accepted_at,omitempty"`
	AcceptedByUserID *string    `json:"accepted_by_user_id,omitempty"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	ExpiresAt        time.Time  `json:"expires_at"`
	LastError        string     `json:"last_error,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

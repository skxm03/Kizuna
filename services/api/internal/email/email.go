package email

import "context"

// Sender defines the interface for delivering invitation and transactional emails.
type Sender interface {
	SendMeetingInvite(ctx context.Context, toEmail, meetingTitle, inviteLink string) error
}


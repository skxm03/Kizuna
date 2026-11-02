package authorization

import "context"

// PolicyEvaluator checks user permissions on meeting actions.
type PolicyEvaluator interface {
	CanHost(ctx context.Context, userID, meetingID string) (bool, error)
	CanJoin(ctx context.Context, userID, meetingID string) (bool, error)
}


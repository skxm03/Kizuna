package domain

import "time"

// MeetingStatus represents the lifecycle state of a meeting.
type MeetingStatus string

const (
	StatusScheduled MeetingStatus = "scheduled"
	StatusActive    MeetingStatus = "active"
	StatusEnded     MeetingStatus = "ended"
)

// Meeting represents a Kizuna video conference entity.
type Meeting struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	HostID      string        `json:"host_id"`
	Status      MeetingStatus `json:"status"`
	RoomName    string        `json:"room_name"`
	StartedAt   *time.Time    `json:"started_at,omitempty"`
	EndedAt     *time.Time    `json:"ended_at,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// Participant represents a member in a meeting session.
type Participant struct {
	ID        string     `json:"id"`
	MeetingID string     `json:"meeting_id"`
	UserID    string     `json:"user_id"`
	Role      string     `json:"role"` // host, attendee
	JoinedAt  time.Time  `json:"joined_at"`
	LeftAt    *time.Time `json:"left_at,omitempty"`
}

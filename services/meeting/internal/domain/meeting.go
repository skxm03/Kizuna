package domain

import (
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
	"time"
)

var (
	ErrMeetingNotFound        = errors.New("meeting not found")
	ErrMeetingEnded           = errors.New("meeting has ended")
	ErrMeetingNotActive       = errors.New("meeting is not active")
	ErrWaitingForHost         = errors.New("waiting for host to start the meeting")
	ErrParticipantRemoved     = errors.New("you have been removed from this meeting")
	ErrCannotTargetHost       = errors.New("host cannot target themselves")
	ErrMediaServerUnavailable = errors.New("media server temporarily unavailable")
	ErrUnauthorized           = errors.New("unauthorized")
	ErrForbidden              = errors.New("forbidden: caller is not host")
	ErrInvalidInput           = errors.New("invalid input")
)

// MeetingStatus represents the lifecycle state of a meeting.
type MeetingStatus string

const (
	StatusScheduled MeetingStatus = "scheduled"
	StatusActive    MeetingStatus = "active"
	StatusEnded     MeetingStatus = "ended"
)

// Meeting represents a Kizuna video conference entity.
type Meeting struct {
	ID               string        `json:"id"`
	Title            string        `json:"title"`
	Description      string        `json:"description,omitempty"`
	HostID           string        `json:"host_id"`
	Status           MeetingStatus `json:"status"`
	RoomName         string        `json:"room_name"`
	AllowScreenShare bool          `json:"allow_screen_share"`
	EmptySince       *time.Time    `json:"empty_since,omitempty"`
	StartedAt        *time.Time    `json:"started_at,omitempty"`
	EndedAt          *time.Time    `json:"ended_at,omitempty"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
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

// UserIdentity represents the authenticated principal attempting to join or act on a meeting.
type UserIdentity struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

var (
	slugRegex = regexp.MustCompile(`^[a-z]{3}-[a-z]{4}-[a-z]{3}$`)
	uuidRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

const letterCharset = "abcdefghijklmnopqrstuvwxyz"

// GenerateRoomSlug produces a 10-character Google Meet style kebab slug (e.g. "abc-defg-hij").
func GenerateRoomSlug() string {
	charsetLen := big.NewInt(int64(len(letterCharset)))

	genPart := func(length int) string {
		bytes := make([]byte, length)
		for i := 0; i < length; i++ {
			num, err := rand.Int(rand.Reader, charsetLen)
			if err != nil {
				panic("crypto/rand failure generating room slug: " + err.Error())
			}
			bytes[i] = letterCharset[num.Int64()]
		}
		return string(bytes)
	}

	return genPart(3) + "-" + genPart(4) + "-" + genPart(3)
}

// IsValidRoomSlug checks whether a slug matches Google Meet format.
func IsValidRoomSlug(slug string) bool {
	return slugRegex.MatchString(slug)
}

// IsValidUUID checks whether s is a well-formed 36-character UUID string.
func IsValidUUID(s string) bool {
	return uuidRegex.MatchString(s)
}

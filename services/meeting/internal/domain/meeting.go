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
	ErrTooManyMeetings        = errors.New("maximum open meetings limit reached")
	ErrApprovalRequired       = errors.New("host approval required to join")
	ErrJoinDenied             = errors.New("host declined your request to join")
	ErrTooManyJoinRequests    = errors.New("too many pending join requests")
	ErrJoinRequestNotFound    = errors.New("join request not found")
	ErrNotesDisabled          = errors.New("notes are turned off for this meeting")
	ErrNotesReadOnly          = errors.New("you do not have permission to edit notes")
)

// AccessMode controls whether authenticated attendees can enter directly or must request host approval.
type AccessMode string

const (
	AccessModeOpen     AccessMode = "open"
	AccessModeApproval AccessMode = "approval"
)

// NotesMode controls whether collaborative notes are disabled, restricted to host + approved editors, or open to all.
type NotesMode string

const (
	NotesModeOff      NotesMode = "off"
	NotesModeHostOnly NotesMode = "host_only"
	NotesModeAll      NotesMode = "all"
)

// IsValid reports whether m is a supported NotesMode.
func (m NotesMode) IsValid() bool {
	return m == NotesModeOff || m == NotesModeHostOnly || m == NotesModeAll
}

// MeetingNotes holds the persisted CRDT state and plain Markdown snapshot for a meeting.
type MeetingNotes struct {
	MeetingID       string    `json:"meeting_id"`
	YjsState        []byte    `json:"-"`
	ContentMarkdown string    `json:"content_markdown"`
	UpdatedBy       string    `json:"updated_by,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// NotesView is the read model returned by GET /api/v1/meetings/{id}/notes.
type NotesView struct {
	NotesMode       NotesMode  `json:"notes_mode"`
	CanEdit         bool       `json:"can_edit"`
	Editors         []string   `json:"editors"`
	YjsStateB64     string     `json:"yjs_state_b64,omitempty"`
	ContentMarkdown string     `json:"content_markdown"`
	UpdatedBy       string     `json:"updated_by,omitempty"`
	UpdatedAt       *time.Time `json:"updated_at,omitempty"`
}

// JoinRequestStatus tracks the decision state of a lobby request for an approval-gated meeting.
type JoinRequestStatus string

const (
	JoinRequestPending  JoinRequestStatus = "pending"
	JoinRequestApproved JoinRequestStatus = "approved"
	JoinRequestDenied   JoinRequestStatus = "denied"
)

// JoinRequest represents an attendee waiting for host admission into a locked meeting.
type JoinRequest struct {
	MeetingID   string            `json:"meeting_id"`
	UserID      string            `json:"user_id"`
	DisplayName string            `json:"display_name"`
	Status      JoinRequestStatus `json:"status"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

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
	AccessMode       AccessMode    `json:"access_mode"`
	NotesMode        NotesMode     `json:"notes_mode"`
	ScheduledFor     *time.Time    `json:"scheduled_for,omitempty"`
	DurationMinutes  int           `json:"duration_minutes,omitempty"`
	EmptySince       *time.Time    `json:"empty_since,omitempty"`
	StartedAt        *time.Time    `json:"started_at,omitempty"`
	EndedAt          *time.Time    `json:"ended_at,omitempty"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

// ListMeetingsStatus selects which meeting lifecycle states a list query returns.
type ListMeetingsStatus string

const (
	ListStatusAll   ListMeetingsStatus = "all"
	ListStatusOpen  ListMeetingsStatus = "open"  // scheduled + active
	ListStatusEnded ListMeetingsStatus = "ended" // ended only
)

// ListMeetingsFilter controls status filtering and offset pagination for listing a user's meetings.
type ListMeetingsFilter struct {
	Status ListMeetingsStatus
	Limit  int
	Offset int
}

// ListMeetingsPage holds a paginated slice of meetings and total matching count.
type ListMeetingsPage struct {
	Meetings []*Meeting `json:"meetings"`
	Total    int        `json:"total"`
	Limit    int        `json:"limit"`
	Offset   int        `json:"offset"`
	HasMore  bool       `json:"has_more"`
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

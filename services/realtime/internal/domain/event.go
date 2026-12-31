package domain

import "time"

// EventType represents the category of a realtime WebSocket message.
type EventType string

const (
	EventAuth                       EventType = "auth"
	EventAuthOK                     EventType = "auth.ok"
	EventChatSend                   EventType = "chat.send"
	EventChatMessage                EventType = "chat.message"
	EventNotesSyncRequest           EventType = "notes.sync_request"
	EventNotesSync                  EventType = "notes.sync"
	EventNotesUpdate                EventType = "notes.update"
	EventNotesAwareness             EventType = "notes.awareness"
	EventControlParticipantMuted    EventType = "control.participant_muted"
	EventControlParticipantRemoved  EventType = "control.participant_removed"
	EventControlScreenSharePolicy   EventType = "control.screen_share_policy"
	EventControlAccessModePolicy    EventType = "control.access_mode_policy"
	EventControlNotesPolicy         EventType = "control.notes_policy"
	EventControlNotesEditorUpdated  EventType = "control.notes_editor_updated"
	EventControlJoinRequested       EventType = "control.join_requested"
	EventControlJoinRequestResolved EventType = "control.join_request_resolved"
	EventControlMeetingEnded        EventType = "control.meeting_ended"
	EventError                      EventType = "error"
)

// Event is a generic envelope for realtime WebSocket broadcasts and control events.
type Event struct {
	ID        string    `json:"id"`
	Type      EventType `json:"type"`
	Room      string    `json:"room"`
	SenderID  string    `json:"sender_id"`
	Payload   any       `json:"payload"`
	Timestamp time.Time `json:"timestamp"`
}

// ChatMessage represents an ephemeral, canonically ordered in-meeting chat message.
type ChatMessage struct {
	Type       EventType `json:"type"`
	ID         string    `json:"id"`
	Seq        int64     `json:"seq"`
	Room       string    `json:"room"`
	SenderID   string    `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	SenderRole string    `json:"sender_role"`
	Content    string    `json:"content"`
	SentAt     time.Time `json:"sent_at"`
}

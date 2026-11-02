package domain

import "time"

// EventType represents the category of a realtime message.
type EventType string

const (
	EventChatJoined  EventType = "chat.joined"
	EventChatLeft    EventType = "chat.left"
	EventChatMessage EventType = "chat.message"
	EventPresence    EventType = "presence.update"
)

// Event is the envelope for realtime WebSocket broadcasts.
type Event struct {
	ID        string    `json:"id"`
	Type      EventType `json:"type"`
	RoomID    string    `json:"room_id"`
	SenderID  string    `json:"sender_id"`
	Payload   any       `json:"payload"`
	Timestamp time.Time `json:"timestamp"`
}

// ChatMessage represents a text message in meeting chat.
type ChatMessage struct {
	ID        string    `json:"id"`
	RoomID    string    `json:"room_id"`
	SenderID  string    `json:"sender_id"`
	Content   string    `json:"content"`
	SentAt    time.Time `json:"sent_at"`
}


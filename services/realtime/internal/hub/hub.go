package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"kizuna/realtime/internal/domain"
	"kizuna/realtime/internal/pubsub"
)

const (
	defaultClientQueueSize   = 64
	maxClientsPerUserPerRoom = 3

	// Terminal WebSocket close codes for host controls (ADR 0005).
	CloseCodeRemoved      = 4003
	CloseCodeMeetingEnded = 4004
)

var (
	ErrTooManyConnections = errors.New("too many concurrent connections for this room")
	ErrHubClosed          = errors.New("realtime hub is shutting down")
	ErrParticipantRemoved = pubsub.ErrParticipantRemoved
	ErrMeetingEnded       = pubsub.ErrMeetingEnded
)

// Client represents a connected WebSocket session registered in a room.
type Client struct {
	ID   string
	Send chan []byte

	mu          sync.RWMutex
	closed      bool
	closeCode   int
	closeReason string
}

// NewClient constructs a Hub Client with a bounded outbound channel.
func NewClient(id string, queueSize int) *Client {
	if queueSize <= 0 {
		queueSize = defaultClientQueueSize
	}
	return &Client{
		ID:   id,
		Send: make(chan []byte, queueSize),
	}
}

// TrySend attempts a non-blocking send to the client without risking a panic
// if the client was concurrently closed/evicted.
func (c *Client) TrySend(payload []byte) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.closed {
		return false
	}
	select {
	case c.Send <- payload:
		return true
	default:
		return false
	}
}

// Close safely closes the client's outbound send channel once.
func (c *Client) Close() {
	c.CloseWithCode(0, "")
}

// CloseWithCode records a WebSocket close code/reason and closes Send once so writePump
// can flush any queued final control frame before emitting the Close control frame.
func (c *Client) CloseWithCode(code int, reason string) {
	c.mu.Lock()
	if !c.closed {
		c.closeCode = code
		c.closeReason = reason
		c.closed = true
		close(c.Send)
	}
	c.mu.Unlock()
}

// CloseInfo returns the WebSocket close code and reason set by CloseWithCode.
func (c *Client) CloseInfo() (int, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.closeCode, c.closeReason
}

type roomEntry struct {
	clients map[*Client]struct{}
	cancel  func()
}

func (e *roomEntry) countUser(userID string) int {
	n := 0
	for c := range e.clients {
		if c.ID == userID {
			n++
		}
	}
	return n
}

// RoomHub manages active rooms, Redis Pub/Sub subscriptions, and non-blocking fanout.
type RoomHub struct {
	logger      *slog.Logger
	broadcaster pubsub.Broadcaster

	mu     sync.Mutex
	closed bool
	rooms  map[string]*roomEntry
}

// NewRoomHub creates a RoomHub backed by the given Broadcaster.
func NewRoomHub(logger *slog.Logger, broadcaster pubsub.Broadcaster) *RoomHub {
	if logger == nil {
		logger = slog.Default()
	}
	return &RoomHub{
		logger:      logger,
		broadcaster: broadcaster,
		rooms:       make(map[string]*roomEntry),
	}
}

// Broadcaster returns the underlying pubsub Broadcaster used by this RoomHub.
func (h *RoomHub) Broadcaster() pubsub.Broadcaster {
	return h.broadcaster
}

// Join verifies room/user revocation state, registers a client in roomName, and
// re-verifies revocation after subscribing so concurrent Removal/EndMeeting events
// cannot slip through the subscribe window (ADR 0005).
func (h *RoomHub) Join(ctx context.Context, roomName string, client *Client) error {
	if h.broadcaster != nil {
		if err := h.broadcaster.CheckRoomAccess(ctx, roomName, client.ID); err != nil {
			return err
		}
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return ErrHubClosed
	}
	if entry, exists := h.rooms[roomName]; exists {
		if entry.countUser(client.ID) >= maxClientsPerUserPerRoom {
			h.mu.Unlock()
			return ErrTooManyConnections
		}
		entry.clients[client] = struct{}{}
		h.mu.Unlock()
		return h.verifyPostJoinAccess(ctx, roomName, client)
	}
	h.mu.Unlock()

	// Subscribe outside h.mu so Redis I/O cannot block other active rooms.
	if h.broadcaster == nil {
		return errors.New("broadcaster not configured")
	}
	ch, cancel, err := h.broadcaster.SubscribeRoom(ctx, roomName)
	if err != nil {
		return err
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		cancel()
		return ErrHubClosed
	}
	if existing, exists := h.rooms[roomName]; exists {
		if existing.countUser(client.ID) >= maxClientsPerUserPerRoom {
			h.mu.Unlock()
			cancel()
			return ErrTooManyConnections
		}
		existing.clients[client] = struct{}{}
		h.mu.Unlock()
		// Another goroutine created the room subscription first; drop our duplicate.
		cancel()
		return h.verifyPostJoinAccess(ctx, roomName, client)
	}

	entry := &roomEntry{
		clients: map[*Client]struct{}{client: {}},
		cancel:  cancel,
	}
	h.rooms[roomName] = entry
	h.mu.Unlock()

	go h.fanoutLoop(roomName, entry, ch)
	return h.verifyPostJoinAccess(ctx, roomName, client)
}

func (h *RoomHub) verifyPostJoinAccess(ctx context.Context, roomName string, client *Client) error {
	if h.broadcaster == nil {
		return nil
	}
	if err := h.broadcaster.CheckRoomAccess(ctx, roomName, client.ID); err != nil {
		h.Leave(roomName, client)
		return err
	}
	return nil
}

// Leave unregisters a client from roomName and tears down the room subscription when empty.
func (h *RoomHub) Leave(roomName string, client *Client) {
	var cancel func()

	h.mu.Lock()
	if entry, ok := h.rooms[roomName]; ok {
		delete(entry.clients, client)
		if len(entry.clients) == 0 {
			cancel = entry.cancel
			delete(h.rooms, roomName)
		}
	}
	h.mu.Unlock()

	client.Close()
	if cancel != nil {
		cancel()
	}
}

// Shutdown closes all active clients and cancels every upstream room subscription.
func (h *RoomHub) Shutdown() {
	var clients []*Client
	var cancels []func()

	h.mu.Lock()
	h.closed = true
	for roomName, entry := range h.rooms {
		for c := range entry.clients {
			clients = append(clients, c)
		}
		if entry.cancel != nil {
			cancels = append(cancels, entry.cancel)
		}
		delete(h.rooms, roomName)
	}
	h.mu.Unlock()

	for _, c := range clients {
		c.CloseWithCode(1001, "server shutting down")
	}
	for _, cancel := range cancels {
		cancel()
	}
}

// RoomCount returns the number of active rooms (useful for monitoring and tests).
func (h *RoomHub) RoomCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.rooms)
}

func (h *RoomHub) fanoutLoop(roomName string, entry *roomEntry, ch <-chan []byte) {
	for payload := range ch {
		h.broadcastRaw(roomName, entry, payload)
	}

	// If the upstream Pub/Sub channel closes unexpectedly, evict any stale room entry,
	// cancel the upstream subscription (avoiding Pub/Sub socket leaks), and close
	// remaining local clients so their WS reconnect re-subscribes cleanly.
	var remaining []*Client
	var cancel func()
	h.mu.Lock()
	if h.rooms[roomName] == entry {
		for c := range entry.clients {
			remaining = append(remaining, c)
		}
		cancel = entry.cancel
		delete(h.rooms, roomName)
	}
	h.mu.Unlock()

	for _, c := range remaining {
		c.Close()
	}
	if cancel != nil {
		cancel()
	}
}

type controlEnvelope struct {
	Type     domain.EventType `json:"type"`
	TargetID string           `json:"target_id"`
}

var controlTypeHint = []byte(`"control.`)

func (h *RoomHub) broadcastRaw(roomName string, expected *roomEntry, payload []byte) {
	var env controlEnvelope
	if bytes.Contains(payload, controlTypeHint) {
		_ = json.Unmarshal(payload, &env)
	}

	var evicted []*Client
	var terminated []*Client
	var termCode int
	var termReason string
	var cancel func()

	h.mu.Lock()
	entry, ok := h.rooms[roomName]
	if !ok || entry != expected {
		h.mu.Unlock()
		return
	}

	switch env.Type {
	case domain.EventControlParticipantMuted,
		domain.EventControlJoinRequested,
		domain.EventControlJoinRequestResolved:
		// Target-focused privacy: deliver mute notices and host knock prompts only to target_id's sockets.
		for client := range entry.clients {
			if client.ID != env.TargetID {
				continue
			}
			if !client.TrySend(payload) {
				delete(entry.clients, client)
				evicted = append(evicted, client)
			}
		}

	case domain.EventControlParticipantRemoved:
		// Deliver final removal frame to all tabs of target user, then terminate with 4003.
		termCode = CloseCodeRemoved
		termReason = "participant_removed"
		for client := range entry.clients {
			if client.ID != env.TargetID {
				continue
			}
			client.TrySend(payload)
			delete(entry.clients, client)
			terminated = append(terminated, client)
		}

	case domain.EventControlMeetingEnded:
		// Broadcast meeting_ended to every client in the room, then close all sockets with 4004.
		termCode = CloseCodeMeetingEnded
		termReason = "meeting_ended"
		for client := range entry.clients {
			client.TrySend(payload)
			delete(entry.clients, client)
			terminated = append(terminated, client)
		}

	default:
		// Standard room-wide fan-out (chat.message, control.screen_share_policy, etc.)
		for client := range entry.clients {
			if !client.TrySend(payload) {
				// Slow consumer: evict so a stalled client never blocks room broadcast
				delete(entry.clients, client)
				evicted = append(evicted, client)
			}
		}
	}

	if len(entry.clients) == 0 {
		cancel = entry.cancel
		delete(h.rooms, roomName)
	}
	h.mu.Unlock()

	for _, c := range evicted {
		h.logger.Warn("evicting slow websocket consumer",
			slog.String("room", roomName),
			slog.String("client_id", c.ID),
		)
		c.Close()
	}
	for _, c := range terminated {
		c.CloseWithCode(termCode, termReason)
	}
	if cancel != nil {
		cancel()
	}
}

package pubsub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"kizuna/realtime/internal/domain"
)

var (
	ErrParticipantRemoved = errors.New("you have been removed from this meeting")
	ErrMeetingEnded       = errors.New("meeting has ended")
	ErrNotesDisabled      = errors.New("notes are turned off for this meeting")
	ErrNotesReadOnly      = errors.New("you do not have permission to edit notes")
)

const (
	maxBufferedNotesUpdates = 500
)

// Pinger defines an interface for connectivity checking.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Broadcaster assigns canonical per-room message sequence numbers, checks room
// revocation state, and fans out chat, notes, and control events across realtime instances.
type Broadcaster interface {
	PublishChat(ctx context.Context, msg *domain.ChatMessage) (*domain.ChatMessage, error)
	SubscribeRoom(ctx context.Context, roomName string) (<-chan []byte, func(), error)
	CheckRoomAccess(ctx context.Context, roomName, userID string) error
	CheckNotesEditPermission(ctx context.Context, roomName, userID, role string) error
	PublishNotesUpdate(ctx context.Context, roomName, senderID, senderRole, updateB64 string) error
	GetNotesUpdates(ctx context.Context, roomName string) ([]string, error)
	PublishNotesAwareness(ctx context.Context, roomName, senderID, payloadB64 string) error
}

// atomicPublishLua atomically verifies the room has not ended and sender has not been
// removed, increments the room sequence counter, refreshes its TTL, embeds the canonical
// seq into the JSON payload, and publishes to Redis Pub/Sub.
// Return codes: -1 = meeting ended, -2 = participant removed, >0 = assigned seq.
var atomicPublishLua = redis.NewScript(`
if redis.call('EXISTS', KEYS[2]) == 1 then
  return -1
end
if ARGV[4] ~= '' and redis.call('SISMEMBER', KEYS[3], ARGV[4]) == 1 then
  return -2
end
local seq = redis.call('INCR', KEYS[1])
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[1]))
local msg = cjson.decode(ARGV[3])
msg['seq'] = seq
local payload = cjson.encode(msg)
redis.call('PUBLISH', ARGV[2], payload)
return seq
`)

const roomSeqTTLSeconds = 24 * 60 * 60

// Client wraps a Redis client for pub/sub and monotonic sequencing.
type Client struct {
	Rdb *redis.Client
}

// NewClient initializes a connection to Redis.
func NewClient(addr, password string) *Client {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       0,
	})
	return &Client{Rdb: rdb}
}

// Ping checks if Redis is responsive.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.Rdb == nil {
		return fmt.Errorf("redis client not initialized")
	}
	return c.Rdb.Ping(ctx).Err()
}

// Close closes the Redis connection.
func (c *Client) Close() error {
	if c != nil && c.Rdb != nil {
		return c.Rdb.Close()
	}
	return nil
}

// PublishChat atomically sequences and publishes a chat message on Redis Pub/Sub.
func (c *Client) PublishChat(ctx context.Context, msg *domain.ChatMessage) (*domain.ChatMessage, error) {
	if c == nil || c.Rdb == nil {
		return nil, fmt.Errorf("redis client not initialized")
	}

	raw, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("marshal chat message: %w", err)
	}

	seqKey := "kizuna:chat:seq:" + msg.Room
	endedKey := "kizuna:room:ended:" + msg.Room
	removedKey := "kizuna:room:removed:" + msg.Room
	channel := "kizuna:chat:room:" + msg.Room

	seq, err := atomicPublishLua.Run(
		ctx,
		c.Rdb,
		[]string{seqKey, endedKey, removedKey},
		roomSeqTTLSeconds,
		channel,
		string(raw),
		msg.SenderID,
	).Int64()
	if err != nil {
		return nil, fmt.Errorf("redis publish chat: %w", err)
	}
	if seq == -1 {
		return nil, ErrMeetingEnded
	}
	if seq == -2 {
		return nil, ErrParticipantRemoved
	}

	out := *msg
	out.Seq = seq
	return &out, nil
}

// SubscribeRoom subscribes to a room's Redis Pub/Sub channel and streams raw JSON payloads.
func (c *Client) SubscribeRoom(ctx context.Context, roomName string) (<-chan []byte, func(), error) {
	if c == nil || c.Rdb == nil {
		return nil, nil, fmt.Errorf("redis client not initialized")
	}

	channel := "kizuna:chat:room:" + roomName
	// Use a detached subscription context after the initial subscribe handshake succeeds
	// so short caller timeouts bound Subscribe/Receive without terminating the live pump.
	ps := c.Rdb.Subscribe(context.Background(), channel)
	if _, err := ps.Receive(ctx); err != nil {
		_ = ps.Close()
		return nil, nil, fmt.Errorf("redis subscribe %s: %w", channel, err)
	}

	out := make(chan []byte, 256)
	done := make(chan struct{})
	var closeOnce sync.Once
	cancel := func() {
		closeOnce.Do(func() {
			close(done)
			_ = ps.Close()
		})
	}

	redisCh := ps.Channel(redis.WithChannelSize(256))
	go func() {
		defer close(out)
		defer cancel()
		for {
			select {
			case <-done:
				return
			case m, ok := <-redisCh:
				if !ok {
					return
				}
				select {
				case out <- []byte(m.Payload):
				default:
					// Never silently drop frames (could lose terminal control events):
					// closing out forces fanoutLoop to disconnect local clients so they
					// reconnect through RoomHub.Join's revocation check.
					return
				}
			}
		}
	}()

	return out, cancel, nil
}

// CheckRoomAccess verifies that roomName has not ended and userID has not been removed (ADR 0005).
func (c *Client) CheckRoomAccess(ctx context.Context, roomName, userID string) error {
	if c == nil || c.Rdb == nil {
		return nil
	}
	pipe := c.Rdb.Pipeline()
	endedCmd := pipe.Exists(ctx, "kizuna:room:ended:"+roomName)
	removedCmd := pipe.SIsMember(ctx, "kizuna:room:removed:"+roomName, userID)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis check room access: %w", err)
	}
	if endedCmd.Val() > 0 {
		return ErrMeetingEnded
	}
	if removedCmd.Val() {
		return ErrParticipantRemoved
	}
	return nil
}

// CheckNotesEditPermission verifies room access and authoritative notes_mode / editor grants in Redis.
func (c *Client) CheckNotesEditPermission(ctx context.Context, roomName, userID, role string) error {
	if c == nil || c.Rdb == nil {
		return nil
	}
	pipe := c.Rdb.Pipeline()
	endedCmd := pipe.Exists(ctx, "kizuna:room:ended:"+roomName)
	removedCmd := pipe.SIsMember(ctx, "kizuna:room:removed:"+roomName, userID)
	modeCmd := pipe.Get(ctx, "kizuna:notes:mode:"+roomName)
	editorCmd := pipe.SIsMember(ctx, "kizuna:notes:editors:"+roomName, userID)
	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("redis check notes permission: %w", err)
	}
	if endedCmd.Val() > 0 {
		return ErrMeetingEnded
	}
	if removedCmd.Val() {
		return ErrParticipantRemoved
	}
	mode := modeCmd.Val()
	if mode == "" {
		mode = "host_only"
	}
	switch mode {
	case "off":
		return ErrNotesDisabled
	case "all":
		return nil
	default: // "host_only"
		if role == "host" || editorCmd.Val() {
			return nil
		}
		return ErrNotesReadOnly
	}
}

// PublishNotesUpdate validates edit permission, buffers the CRDT delta in Redis, and broadcasts to room peers.
func (c *Client) PublishNotesUpdate(ctx context.Context, roomName, senderID, senderRole, updateB64 string) error {
	if c == nil || c.Rdb == nil {
		return fmt.Errorf("redis client not initialized")
	}
	if err := c.CheckNotesEditPermission(ctx, roomName, senderID, senderRole); err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]any{
		"type":      domain.EventNotesUpdate,
		"room":      roomName,
		"sender_id": senderID,
		"update":    updateB64,
	})
	if err != nil {
		return fmt.Errorf("marshal notes update: %w", err)
	}

	updatesKey := "kizuna:notes:updates:" + roomName
	channel := "kizuna:chat:room:" + roomName
	ttl := time.Duration(roomSeqTTLSeconds) * time.Second

	pipe := c.Rdb.Pipeline()
	pipe.RPush(ctx, updatesKey, updateB64)
	pipe.LTrim(ctx, updatesKey, -maxBufferedNotesUpdates, -1)
	pipe.Expire(ctx, updatesKey, ttl)
	pipe.Publish(ctx, channel, string(raw))
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis publish notes update: %w", err)
	}
	return nil
}

// GetNotesUpdates returns recent buffered base64 Yjs deltas for roomName.
func (c *Client) GetNotesUpdates(ctx context.Context, roomName string) ([]string, error) {
	if c == nil || c.Rdb == nil {
		return []string{}, nil
	}
	res, err := c.Rdb.LRange(ctx, "kizuna:notes:updates:"+roomName, 0, -1).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("redis get notes updates: %w", err)
	}
	if res == nil {
		return []string{}, nil
	}
	return res, nil
}

// PublishNotesAwareness fans out ephemeral cursor/selection awareness without persisting it.
func (c *Client) PublishNotesAwareness(ctx context.Context, roomName, senderID, payloadB64 string) error {
	if c == nil || c.Rdb == nil {
		return fmt.Errorf("redis client not initialized")
	}
	if err := c.CheckRoomAccess(ctx, roomName, senderID); err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]any{
		"type":      domain.EventNotesAwareness,
		"room":      roomName,
		"sender_id": senderID,
		"payload":   payloadB64,
	})
	if err != nil {
		return fmt.Errorf("marshal notes awareness: %w", err)
	}
	if err := c.Rdb.Publish(ctx, "kizuna:chat:room:"+roomName, string(raw)).Err(); err != nil {
		return fmt.Errorf("redis publish notes awareness: %w", err)
	}
	return nil
}

// MemoryBroadcaster is an in-process Broadcaster fallback for tests and local dev without Redis.
type MemoryBroadcaster struct {
	mu           sync.RWMutex
	seqs         map[string]*atomic.Int64
	subscribers  map[string]map[chan []byte]struct{}
	removed      map[string]map[string]struct{}
	ended        map[string]struct{}
	notesMode    map[string]string
	notesEditors map[string]map[string]struct{}
	notesUpdates map[string][]string
}

// NewMemoryBroadcaster creates an in-memory Broadcaster.
func NewMemoryBroadcaster() *MemoryBroadcaster {
	return &MemoryBroadcaster{
		seqs:         make(map[string]*atomic.Int64),
		subscribers:  make(map[string]map[chan []byte]struct{}),
		removed:      make(map[string]map[string]struct{}),
		ended:        make(map[string]struct{}),
		notesMode:    make(map[string]string),
		notesEditors: make(map[string]map[string]struct{}),
		notesUpdates: make(map[string][]string),
	}
}

// SetNotesMode updates the room's notes_mode in memory (for tests / local fallback).
func (m *MemoryBroadcaster) SetNotesMode(roomName, mode string) {
	m.mu.Lock()
	m.notesMode[roomName] = mode
	m.mu.Unlock()
}

// SetNoteEditor grants or revokes notes edit permission for userID in memory.
func (m *MemoryBroadcaster) SetNoteEditor(roomName, userID string, canEdit bool) {
	m.mu.Lock()
	if canEdit {
		if m.notesEditors[roomName] == nil {
			m.notesEditors[roomName] = make(map[string]struct{})
		}
		m.notesEditors[roomName][userID] = struct{}{}
	} else if editors := m.notesEditors[roomName]; editors != nil {
		delete(editors, userID)
	}
	m.mu.Unlock()
}

// PublishRaw fans out a raw JSON frame (e.g., a Control Event) to all room subscribers.
func (m *MemoryBroadcaster) PublishRaw(roomName string, payload []byte) {
	m.mu.RLock()
	for ch := range m.subscribers[roomName] {
		select {
		case ch <- payload:
		default:
		}
	}
	m.mu.RUnlock()
}

// MarkRemoved records a user as removed from roomName in memory.
func (m *MemoryBroadcaster) MarkRemoved(roomName, userID string) {
	m.mu.Lock()
	if m.removed[roomName] == nil {
		m.removed[roomName] = make(map[string]struct{})
	}
	m.removed[roomName][userID] = struct{}{}
	m.mu.Unlock()
}

// MarkEnded marks roomName as ended in memory.
func (m *MemoryBroadcaster) MarkEnded(roomName string) {
	m.mu.Lock()
	m.ended[roomName] = struct{}{}
	m.mu.Unlock()
}

func (m *MemoryBroadcaster) CheckRoomAccess(_ context.Context, roomName, userID string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, isEnded := m.ended[roomName]; isEnded {
		return ErrMeetingEnded
	}
	if users := m.removed[roomName]; users != nil {
		if _, isRemoved := users[userID]; isRemoved {
			return ErrParticipantRemoved
		}
	}
	return nil
}

func (m *MemoryBroadcaster) PublishChat(_ context.Context, msg *domain.ChatMessage) (*domain.ChatMessage, error) {
	m.mu.Lock()
	if _, isEnded := m.ended[msg.Room]; isEnded {
		m.mu.Unlock()
		return nil, ErrMeetingEnded
	}
	if users := m.removed[msg.Room]; users != nil {
		if _, isRemoved := users[msg.SenderID]; isRemoved {
			m.mu.Unlock()
			return nil, ErrParticipantRemoved
		}
	}
	counter, ok := m.seqs[msg.Room]
	if !ok {
		counter = &atomic.Int64{}
		m.seqs[msg.Room] = counter
	}
	seq := counter.Add(1)

	out := *msg
	out.Seq = seq
	if out.SentAt.IsZero() {
		out.SentAt = time.Now().UTC()
	}

	raw, err := json.Marshal(&out)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}

	// Non-blocking send while holding m.mu guarantees cancel() cannot close ch concurrently.
	for ch := range m.subscribers[msg.Room] {
		select {
		case ch <- raw:
		default:
		}
	}
	m.mu.Unlock()

	return &out, nil
}

func (m *MemoryBroadcaster) SubscribeRoom(_ context.Context, roomName string) (<-chan []byte, func(), error) {
	ch := make(chan []byte, 256)
	m.mu.Lock()
	if m.subscribers[roomName] == nil {
		m.subscribers[roomName] = make(map[chan []byte]struct{})
	}
	m.subscribers[roomName][ch] = struct{}{}
	m.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			m.mu.Lock()
			if subs := m.subscribers[roomName]; subs != nil {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(m.subscribers, roomName)
				}
			}
			m.mu.Unlock()
			close(ch)
		})
	}
	return ch, cancel, nil
}

func (m *MemoryBroadcaster) CheckNotesEditPermission(_ context.Context, roomName, userID, role string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if _, isEnded := m.ended[roomName]; isEnded {
		return ErrMeetingEnded
	}
	if users := m.removed[roomName]; users != nil {
		if _, isRemoved := users[userID]; isRemoved {
			return ErrParticipantRemoved
		}
	}
	mode := m.notesMode[roomName]
	if mode == "" {
		mode = "host_only"
	}
	switch mode {
	case "off":
		return ErrNotesDisabled
	case "all":
		return nil
	default:
		if role == "host" {
			return nil
		}
		if editors := m.notesEditors[roomName]; editors != nil {
			if _, ok := editors[userID]; ok {
				return nil
			}
		}
		return ErrNotesReadOnly
	}
}

func (m *MemoryBroadcaster) PublishNotesUpdate(ctx context.Context, roomName, senderID, senderRole, updateB64 string) error {
	if err := m.CheckNotesEditPermission(ctx, roomName, senderID, senderRole); err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]any{
		"type":      domain.EventNotesUpdate,
		"room":      roomName,
		"sender_id": senderID,
		"update":    updateB64,
	})
	if err != nil {
		return err
	}

	m.mu.Lock()
	list := append(m.notesUpdates[roomName], updateB64)
	if len(list) > maxBufferedNotesUpdates {
		list = list[len(list)-maxBufferedNotesUpdates:]
	}
	m.notesUpdates[roomName] = list
	for ch := range m.subscribers[roomName] {
		select {
		case ch <- raw:
		default:
		}
	}
	m.mu.Unlock()
	return nil
}

func (m *MemoryBroadcaster) GetNotesUpdates(_ context.Context, roomName string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.notesUpdates[roomName]
	out := make([]string, len(src))
	copy(out, src)
	return out, nil
}

func (m *MemoryBroadcaster) PublishNotesAwareness(ctx context.Context, roomName, senderID, payloadB64 string) error {
	if err := m.CheckRoomAccess(ctx, roomName, senderID); err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]any{
		"type":      domain.EventNotesAwareness,
		"room":      roomName,
		"sender_id": senderID,
		"payload":   payloadB64,
	})
	if err != nil {
		return err
	}
	m.PublishRaw(roomName, raw)
	return nil
}

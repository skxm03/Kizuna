package events

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	TypeParticipantMuted    = "control.participant_muted"
	TypeParticipantRemoved  = "control.participant_removed"
	TypeScreenSharePolicy   = "control.screen_share_policy"
	TypeAccessModePolicy    = "control.access_mode_policy"
	TypeJoinRequested       = "control.join_requested"
	TypeJoinRequestResolved = "control.join_request_resolved"
	TypeMeetingEnded        = "control.meeting_ended"

	roomStateTTLSeconds = 24 * 60 * 60
)

var (
	ErrMissingRoom = errors.New("room name is required")
	ErrMissingType = errors.New("control event type is required")
)

// ControlEvent is a server-authorized moderation signal synchronized with services/realtime (ADR 0005).
type ControlEvent struct {
	Type             string    `json:"type"`
	ID               string    `json:"id"`
	Seq              int64     `json:"seq"`
	Room             string    `json:"room"`
	ActorID          string    `json:"actor_id"`
	TargetID         string    `json:"target_id,omitempty"`
	AllowScreenShare *bool     `json:"allow_screen_share,omitempty"`
	AccessMode       string    `json:"access_mode,omitempty"`
	RequesterID      string    `json:"requester_id,omitempty"`
	RequesterName    string    `json:"requester_name,omitempty"`
	Decision         string    `json:"decision,omitempty"`
	SentAt           time.Time `json:"sent_at"`
}

// Publisher emits canonical Control Events to downstream realtime subscribers.
type Publisher interface {
	Publish(ctx context.Context, evt *ControlEvent) error
}

// MarshalControlEvent validates, populates defaults (ID, SentAt), and serializes a ControlEvent.
func MarshalControlEvent(evt *ControlEvent) ([]byte, error) {
	if evt == nil || strings.TrimSpace(evt.Room) == "" {
		return nil, ErrMissingRoom
	}
	if strings.TrimSpace(evt.Type) == "" {
		return nil, ErrMissingType
	}
	normalized := *evt
	if normalized.ID == "" {
		normalized.ID = newUUID()
	}
	if normalized.SentAt.IsZero() {
		normalized.SentAt = time.Now().UTC()
	}
	return json.Marshal(&normalized)
}

// atomicControlPublishLua assigns a canonical sequence number on the room's shared
// chat/control channel, records durable 24h revocation state for removals/ended rooms,
// and publishes the sequenced payload to all services/realtime replicas atomically.
var atomicControlPublishLua = redis.NewScript(`
local seq = redis.call('INCR', KEYS[1])
redis.call('EXPIRE', KEYS[1], tonumber(ARGV[1]))
if ARGV[4] == 'remove' and ARGV[5] ~= '' then
  redis.call('SADD', KEYS[2], ARGV[5])
  redis.call('EXPIRE', KEYS[2], tonumber(ARGV[1]))
elseif ARGV[4] == 'end' then
  redis.call('SET', KEYS[3], '1', 'EX', tonumber(ARGV[1]))
end
local msg = cjson.decode(ARGV[3])
msg['seq'] = seq
local payload = cjson.encode(msg)
redis.call('PUBLISH', ARGV[2], payload)
return seq
`)

// RedisPublisher publishes Control Events and revocation markers directly to Redis.
type RedisPublisher struct {
	rdb *redis.Client
}

// NewRedisPublisher creates a Redis-backed Control Event publisher.
func NewRedisPublisher(addr, password string) *RedisPublisher {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       0,
	})
	return &RedisPublisher{rdb: rdb}
}

// Ping verifies Redis connectivity.
func (p *RedisPublisher) Ping(ctx context.Context) error {
	if p == nil || p.rdb == nil {
		return fmt.Errorf("redis publisher not initialized")
	}
	return p.rdb.Ping(ctx).Err()
}

// Close shuts down the underlying Redis client.
func (p *RedisPublisher) Close() error {
	if p != nil && p.rdb != nil {
		return p.rdb.Close()
	}
	return nil
}

// Publish atomically sequences, persists any revocation marker, and publishes evt to Redis Pub/Sub.
func (p *RedisPublisher) Publish(ctx context.Context, evt *ControlEvent) error {
	if p == nil || p.rdb == nil {
		return fmt.Errorf("redis publisher not initialized")
	}
	raw, err := MarshalControlEvent(evt)
	if err != nil {
		return err
	}

	seqKey := "kizuna:chat:seq:" + evt.Room
	removedKey := "kizuna:room:removed:" + evt.Room
	endedKey := "kizuna:room:ended:" + evt.Room
	channel := "kizuna:chat:room:" + evt.Room

	mode := ""
	switch evt.Type {
	case TypeParticipantRemoved:
		mode = "remove"
	case TypeMeetingEnded:
		mode = "end"
	}

	_, err = atomicControlPublishLua.Run(
		ctx,
		p.rdb,
		[]string{seqKey, removedKey, endedKey},
		roomStateTTLSeconds,
		channel,
		string(raw),
		mode,
		evt.TargetID,
	).Int64()
	if err != nil {
		return fmt.Errorf("redis publish control event %s: %w", evt.Type, err)
	}
	return nil
}

// NoopPublisher is a development/test fallback when Redis is unavailable.
type NoopPublisher struct{}

// NewNoopPublisher returns a no-op Control Event publisher.
func NewNoopPublisher() *NoopPublisher {
	return &NoopPublisher{}
}

func (n *NoopPublisher) Publish(_ context.Context, evt *ControlEvent) error {
	_, err := MarshalControlEvent(evt)
	return err
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

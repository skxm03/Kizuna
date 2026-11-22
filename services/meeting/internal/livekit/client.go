package livekit

import "context"

// TokenProvider generates join tokens for LiveKit rooms.
type TokenProvider interface {
	CreateJoinToken(ctx context.Context, room, identity, name string, isHost bool) (string, error)
}

// RoomManager provides administrative room operations on LiveKit Cloud.
type RoomManager interface {
	CreateRoom(ctx context.Context, roomName string) error
	DeleteRoom(ctx context.Context, roomName string) error
}

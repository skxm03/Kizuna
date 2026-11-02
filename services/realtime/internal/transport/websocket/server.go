package websocket

import (
	"context"
	"net/http"
)

// Upgrader handles WebSocket handshake protocol upgrades.
type Upgrader interface {
	Upgrade(w http.ResponseWriter, r *http.Request) error
}

// Session represents an active WebSocket connection.
type Session interface {
	Send(ctx context.Context, data []byte) error
	Close() error
}


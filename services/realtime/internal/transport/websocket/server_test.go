package websocket_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	gorillaws "github.com/gorilla/websocket"

	"kizuna/realtime/internal/chat"
	"kizuna/realtime/internal/hub"
	"kizuna/realtime/internal/pubsub"
	ws "kizuna/realtime/internal/transport/websocket"
)

// pipeListener serves HTTP/WebSocket connections purely over in-memory net.Pipe pairs
// so tests require zero loopback TCP port binding.
type pipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{
		ch:     make(chan net.Conn, 8),
		closed: make(chan struct{}),
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8082}
}

func (l *pipeListener) dial(_ context.Context, _, _ string) (net.Conn, error) {
	clientConn, serverConn := net.Pipe()
	select {
	case l.ch <- serverConn:
		return clientConn, nil
	case <-l.closed:
		_ = clientConn.Close()
		_ = serverConn.Close()
		return nil, errors.New("listener closed")
	}
}

func TestServer_RevocationGuards(t *testing.T) {
	secret := []byte("secret-key-32-bytes-long-for-testing")
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broadcaster := pubsub.NewMemoryBroadcaster()
	roomHub := hub.NewRoomHub(logger, broadcaster)
	chatSvc := chat.NewService(broadcaster)
	wsSrv := ws.NewServer(logger, roomHub, chatSvc, secret, "http://localhost:5173")

	mux := http.NewServeMux()
	mux.Handle("GET /ws/meetings/{room}", wsSrv)

	ln := newPipeListener()
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		_ = srv.Close()
		_ = ln.Close()
	}()

	dialer := gorillaws.Dialer{NetDialContext: ln.dial}

	dial := func(room, token string) (*gorillaws.Conn, error) {
		wsURL := "ws://inmemory/ws/meetings/" + room
		header := http.Header{"Origin": []string{"http://localhost:5173"}}
		conn, _, err := dialer.Dial(wsURL, header)
		if err != nil {
			return nil, err
		}
		if err := conn.WriteJSON(map[string]string{"type": "auth", "token": token}); err != nil {
			_ = conn.Close()
			return nil, err
		}
		return conn, nil
	}

	t.Run("rejects reconnect of removed user with close code 4003", func(t *testing.T) {
		broadcaster.MarkRemoved("abc-defg-hij", "usr_removed")
		tok := makeRealtimeToken("usr_removed", "Bob", "abc-defg-hij", "attendee", secret, time.Hour)
		conn, err := dial("abc-defg-hij", tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()

		var errFrame map[string]string
		if err := conn.ReadJSON(&errFrame); err != nil {
			t.Fatalf("expected error frame: %v", err)
		}
		if errFrame["code"] != "participant_removed" {
			t.Errorf("expected code participant_removed, got %v", errFrame)
		}

		_, _, err = conn.ReadMessage()
		closeErr, ok := err.(*gorillaws.CloseError)
		if !ok || closeErr.Code != hub.CloseCodeRemoved {
			t.Fatalf("expected close code %d, got %v", hub.CloseCodeRemoved, err)
		}
	})

	t.Run("rejects reconnect to ended room with close code 4004", func(t *testing.T) {
		broadcaster.MarkEnded("end-room-xyz")
		tok := makeRealtimeToken("usr_alice", "Alice", "end-room-xyz", "attendee", secret, time.Hour)
		conn, err := dial("end-room-xyz", tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()

		var errFrame map[string]string
		if err := conn.ReadJSON(&errFrame); err != nil {
			t.Fatalf("expected error frame: %v", err)
		}
		if errFrame["code"] != "meeting_ended" {
			t.Errorf("expected code meeting_ended, got %v", errFrame)
		}

		_, _, err = conn.ReadMessage()
		closeErr, ok := err.(*gorillaws.CloseError)
		if !ok || closeErr.Code != hub.CloseCodeMeetingEnded {
			t.Fatalf("expected close code %d, got %v", hub.CloseCodeMeetingEnded, err)
		}
	})

	t.Run("rejects invalid room slug before WebSocket upgrade", func(t *testing.T) {
		wsURL := "ws://inmemory/ws/meetings/not-valid"
		header := http.Header{"Origin": []string{"http://localhost:5173"}}
		_, resp, err := dialer.Dial(wsURL, header)
		if err == nil {
			t.Fatal("expected dial error for invalid room slug")
		}
		if resp == nil || resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request, got %v", resp)
		}
	})

	t.Run("live removal control event delivers frame then closes socket with 4003", func(t *testing.T) {
		tok := makeRealtimeToken("usr_live", "Carol", "liv-room-abc", "attendee", secret, time.Hour)
		conn, err := dial("liv-room-abc", tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()

		var authOK map[string]any
		if err := conn.ReadJSON(&authOK); err != nil {
			t.Fatalf("read auth.ok: %v", err)
		}
		if authOK["type"] != "auth.ok" {
			t.Fatalf("expected auth.ok, got %v", authOK)
		}

		broadcaster.PublishRaw("liv-room-abc", []byte(`{"type":"control.participant_removed","room":"liv-room-abc","actor_id":"usr_host","target_id":"usr_live","seq":1}`))

		var ctrl map[string]any
		if err := conn.ReadJSON(&ctrl); err != nil {
			t.Fatalf("read control event: %v", err)
		}
		if ctrl["type"] != "control.participant_removed" {
			t.Fatalf("expected control.participant_removed, got %v", ctrl)
		}

		_, _, err = conn.ReadMessage()
		closeErr, ok := err.(*gorillaws.CloseError)
		if !ok || closeErr.Code != hub.CloseCodeRemoved {
			t.Fatalf("expected live close code %d, got %v", hub.CloseCodeRemoved, err)
		}
	})

	t.Run("chat send after removal immediately terminates socket with 4003", func(t *testing.T) {
		tok := makeRealtimeToken("usr_late_kick", "Dan", "cht-room-abc", "attendee", secret, time.Hour)
		conn, err := dial("cht-room-abc", tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer conn.Close()

		var authOK map[string]any
		if err := conn.ReadJSON(&authOK); err != nil {
			t.Fatalf("read auth.ok: %v", err)
		}

		// Simulate revocation key present even if Pub/Sub kick frame was missed
		broadcaster.MarkRemoved("cht-room-abc", "usr_late_kick")
		if err := conn.WriteJSON(map[string]string{"type": "chat.send", "content": "still here"}); err != nil {
			t.Fatalf("write chat.send: %v", err)
		}

		var errFrame map[string]string
		if err := conn.ReadJSON(&errFrame); err != nil {
			t.Fatalf("expected error frame: %v", err)
		}
		if errFrame["code"] != "participant_removed" {
			t.Errorf("expected participant_removed error frame, got %v", errFrame)
		}

		_, _, err = conn.ReadMessage()
		closeErr, ok := err.(*gorillaws.CloseError)
		if !ok || closeErr.Code != hub.CloseCodeRemoved {
			t.Fatalf("expected close code %d, got %v", hub.CloseCodeRemoved, err)
		}
	})
}

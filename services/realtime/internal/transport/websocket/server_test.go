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

func TestServer_NotesRelayAndPermissions(t *testing.T) {
	secret := []byte("super-secret-jwt-key-for-testing-32b")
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

	dialAndAuth := func(room, userID, name, role string) *gorillaws.Conn {
		t.Helper()
		wsURL := "ws://inmemory/ws/meetings/" + room
		h := http.Header{"Origin": []string{"http://localhost:5173"}}
		conn, _, err := dialer.Dial(wsURL, h)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		tok := makeRealtimeToken(userID, name, room, role, secret, time.Hour)
		if err := conn.WriteJSON(map[string]string{"type": "auth", "token": tok}); err != nil {
			t.Fatalf("write auth: %v", err)
		}
		var authOK map[string]any
		if err := conn.ReadJSON(&authOK); err != nil || authOK["type"] != "auth.ok" {
			t.Fatalf("expected auth.ok, got %v (%v)", authOK, err)
		}
		return conn
	}

	room := "nts-room-abc"
	hostConn := dialAndAuth(room, "usr_host", "Host", "host")
	defer hostConn.Close()
	attConn := dialAndAuth(room, "usr_att", "Attendee", "attendee")
	defer attConn.Close()

	// 1. Default mode is host_only: attendee update rejected with notes_read_only
	if err := attConn.WriteJSON(map[string]string{"type": "notes.update", "update": "AQID"}); err != nil {
		t.Fatalf("write attendee notes.update: %v", err)
	}
	var errFrame map[string]string
	if err := attConn.ReadJSON(&errFrame); err != nil {
		t.Fatalf("read error frame: %v", err)
	}
	if errFrame["type"] != "error" || errFrame["code"] != "notes_read_only" {
		t.Fatalf("expected notes_read_only error, got %v", errFrame)
	}

	// 2. Host sends notes.update -> relayed to both host and attendee
	if err := hostConn.WriteJSON(map[string]string{"type": "notes.update", "update": "AQID"}); err != nil {
		t.Fatalf("write host notes.update: %v", err)
	}
	var attMsg map[string]any
	if err := attConn.ReadJSON(&attMsg); err != nil {
		t.Fatalf("attendee read notes.update: %v", err)
	}
	if attMsg["type"] != "notes.update" || attMsg["update"] != "AQID" {
		t.Fatalf("unexpected notes.update frame: %v", attMsg)
	}
	var hostEcho map[string]any
	_ = hostConn.ReadJSON(&hostEcho)

	// 3. Grant attendee editor -> attendee update relays cleanly
	broadcaster.SetNoteEditor(room, "usr_att", true)
	if err := attConn.WriteJSON(map[string]string{"type": "notes.update", "update": "BAUG"}); err != nil {
		t.Fatalf("write granted attendee notes.update: %v", err)
	}
	var hostRecv map[string]any
	if err := hostConn.ReadJSON(&hostRecv); err != nil {
		t.Fatalf("host read attendee notes.update: %v", err)
	}
	if hostRecv["type"] != "notes.update" || hostRecv["update"] != "BAUG" {
		t.Fatalf("unexpected granted update: %v", hostRecv)
	}
	_ = attConn.ReadJSON(&attMsg)

	// 4. Awareness relays without polluting notes.sync buffer
	if err := hostConn.WriteJSON(map[string]string{"type": "notes.awareness", "payload": "Y3Vyc29y"}); err != nil {
		t.Fatalf("write notes.awareness: %v", err)
	}
	var awFrame map[string]any
	if err := attConn.ReadJSON(&awFrame); err != nil {
		t.Fatalf("attendee read awareness: %v", err)
	}
	if awFrame["type"] != "notes.awareness" || awFrame["payload"] != "Y3Vyc29y" {
		t.Fatalf("unexpected awareness frame: %v", awFrame)
	}
	_ = hostConn.ReadJSON(&hostEcho)

	// 5. Late joiner sends notes.sync_request -> gets both buffered updates ("AQID", "BAUG")
	if err := attConn.WriteJSON(map[string]string{"type": "notes.sync_request"}); err != nil {
		t.Fatalf("write sync_request: %v", err)
	}
	var syncFrame struct {
		Type    string   `json:"type"`
		Updates []string `json:"updates"`
	}
	if err := attConn.ReadJSON(&syncFrame); err != nil {
		t.Fatalf("read notes.sync: %v", err)
	}
	if syncFrame.Type != "notes.sync" || len(syncFrame.Updates) != 2 || syncFrame.Updates[0] != "AQID" || syncFrame.Updates[1] != "BAUG" {
		t.Fatalf("unexpected notes.sync payload: %+v", syncFrame)
	}

	// 6. Mode off -> even host updates rejected with notes_disabled
	broadcaster.SetNotesMode(room, "off")
	if err := hostConn.WriteJSON(map[string]string{"type": "notes.update", "update": "Bwg="}); err != nil {
		t.Fatalf("write host notes.update when off: %v", err)
	}
	var offErr map[string]string
	if err := hostConn.ReadJSON(&offErr); err != nil {
		t.Fatalf("read notes_disabled error: %v", err)
	}
	if offErr["code"] != "notes_disabled" {
		t.Fatalf("expected notes_disabled, got %v", offErr)
	}

	// 7. Mode off -> attendee notes.sync_request returns empty updates (no leaked content)
	if err := attConn.WriteJSON(map[string]string{"type": "notes.sync_request"}); err != nil {
		t.Fatalf("write attendee sync_request when off: %v", err)
	}
	var offSync struct {
		Type    string   `json:"type"`
		Updates []string `json:"updates"`
	}
	if err := attConn.ReadJSON(&offSync); err != nil {
		t.Fatalf("read off notes.sync: %v", err)
	}
	if offSync.Type != "notes.sync" || len(offSync.Updates) != 0 {
		t.Fatalf("expected empty updates when notes are off for attendee, got %+v", offSync)
	}
}

func TestServer_NotesValidationAndRevocation(t *testing.T) {
	secret := []byte("super-secret-jwt-key-for-testing-32b")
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
	dialAndAuth := func(room, userID, name, role string) *gorillaws.Conn {
		t.Helper()
		wsURL := "ws://inmemory/ws/meetings/" + room
		h := http.Header{"Origin": []string{"http://localhost:5173"}}
		conn, _, err := dialer.Dial(wsURL, h)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		tok := makeRealtimeToken(userID, name, room, role, secret, time.Hour)
		if err := conn.WriteJSON(map[string]string{"type": "auth", "token": tok}); err != nil {
			t.Fatalf("write auth: %v", err)
		}
		var authOK map[string]any
		if err := conn.ReadJSON(&authOK); err != nil || authOK["type"] != "auth.ok" {
			t.Fatalf("expected auth.ok, got %v (%v)", authOK, err)
		}
		return conn
	}

	room := "val-room-xyz"
	broadcaster.SetNotesMode(room, "all")

	attConn := dialAndAuth(room, "usr_att", "Attendee", "attendee")
	defer attConn.Close()

	// 1. Invalid base64 update is rejected with invalid_input and never enters notes.sync buffer
	if err := attConn.WriteJSON(map[string]string{"type": "notes.update", "update": "!!!not-base64!!!"}); err != nil {
		t.Fatalf("write invalid base64: %v", err)
	}
	var errFrame map[string]string
	if err := attConn.ReadJSON(&errFrame); err != nil {
		t.Fatalf("read invalid_input error: %v", err)
	}
	if errFrame["type"] != "error" || errFrame["code"] != "invalid_input" {
		t.Fatalf("expected invalid_input for bad base64, got %v", errFrame)
	}

	// Verify buffer is still empty
	if err := attConn.WriteJSON(map[string]string{"type": "notes.sync_request"}); err != nil {
		t.Fatalf("write sync_request: %v", err)
	}
	var syncFrame struct {
		Type    string   `json:"type"`
		Updates []string `json:"updates"`
	}
	if err := attConn.ReadJSON(&syncFrame); err != nil {
		t.Fatalf("read notes.sync: %v", err)
	}
	if len(syncFrame.Updates) != 0 {
		t.Fatalf("expected empty sync buffer after invalid base64, got %v", syncFrame.Updates)
	}

	// 2. Valid update in "all" mode succeeds for attendee without explicit editor grant
	if err := attConn.WriteJSON(map[string]string{"type": "notes.update", "update": "AQID"}); err != nil {
		t.Fatalf("write valid update in all mode: %v", err)
	}
	var echo map[string]any
	if err := attConn.ReadJSON(&echo); err != nil {
		t.Fatalf("read echoed update: %v", err)
	}
	if echo["type"] != "notes.update" || echo["update"] != "AQID" {
		t.Fatalf("expected echoed notes.update AQID, got %v", echo)
	}

	// 3. Removed participant sending notes.update gets error + close 4003
	broadcaster.MarkRemoved(room, "usr_att")
	if err := attConn.WriteJSON(map[string]string{"type": "notes.update", "update": "BAUG"}); err != nil {
		t.Fatalf("write update after removal: %v", err)
	}
	if err := attConn.ReadJSON(&errFrame); err != nil {
		t.Fatalf("read participant_removed frame: %v", err)
	}
	if errFrame["code"] != "participant_removed" {
		t.Fatalf("expected participant_removed, got %v", errFrame)
	}
	_, _, err := attConn.ReadMessage()
	closeErr, ok := err.(*gorillaws.CloseError)
	if !ok || closeErr.Code != hub.CloseCodeRemoved {
		t.Fatalf("expected close code %d, got %v", hub.CloseCodeRemoved, err)
	}

	// 4. Ended room rejects notes.update with error + close 4004
	endRoom := "end-nots-abc"
	hostConn := dialAndAuth(endRoom, "usr_host", "Host", "host")
	defer hostConn.Close()
	broadcaster.MarkEnded(endRoom)
	if err := hostConn.WriteJSON(map[string]string{"type": "notes.update", "update": "AQID"}); err != nil {
		t.Fatalf("write update after end: %v", err)
	}
	if err := hostConn.ReadJSON(&errFrame); err != nil {
		t.Fatalf("read meeting_ended frame: %v", err)
	}
	if errFrame["code"] != "meeting_ended" {
		t.Fatalf("expected meeting_ended, got %v", errFrame)
	}
	_, _, err = hostConn.ReadMessage()
	closeErr, ok = err.(*gorillaws.CloseError)
	if !ok || closeErr.Code != hub.CloseCodeMeetingEnded {
		t.Fatalf("expected close code %d, got %v", hub.CloseCodeMeetingEnded, err)
	}
}

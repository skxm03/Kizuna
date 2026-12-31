package websocket

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	gorillaws "github.com/gorilla/websocket"

	"kizuna/realtime/internal/chat"
	"kizuna/realtime/internal/domain"
	"kizuna/realtime/internal/hub"
	"kizuna/realtime/internal/pubsub"
)

var roomSlugRegex = regexp.MustCompile(`^[a-z]{3}-[a-z]{4}-[a-z]{3}$`)

const (
	authTimeout             = 5 * time.Second
	opTimeout               = 5 * time.Second
	preAuthReadLimit        = 1024
	postAuthReadLimit       = 131072 // 128 KB: supports chat frames + up to 64 KB base64 Yjs deltas
	maxNotesUpdateB64Bytes  = 90 * 1024
	maxNotesAwarenessBytes  = 8 * 1024
	writeWait               = 10 * time.Second
	pongWait                = 60 * time.Second
	pingPeriod              = 25 * time.Second
	wsCloseUnauth           = 4001
	wsCloseTooManyConns     = 4008
	maxPreAuthConns         = 256
	rateLimitBurst          = 5.0
	rateLimitPerSecond      = 5.0
	notesRateLimitBurst     = 30.0
	notesRateLimitPerSecond = 20.0
	awarenessRateBurst      = 20.0
	awarenessRatePerSecond  = 15.0
)

type inboundFrame struct {
	Type    domain.EventType `json:"type"`
	Token   string           `json:"token,omitempty"`
	Content string           `json:"content,omitempty"`
	Update  string           `json:"update,omitempty"`
	Payload string           `json:"payload,omitempty"`
}

type authOKFrame struct {
	Type     domain.EventType `json:"type"`
	Room     string           `json:"room"`
	Identity string           `json:"identity"`
	Name     string           `json:"name"`
	Role     string           `json:"role"`
}

type errorFrame struct {
	Type    domain.EventType `json:"type"`
	Code    string           `json:"code"`
	Message string           `json:"message"`
}

// Server handles authenticated WebSocket connections for meeting realtime chat.
type Server struct {
	logger        *slog.Logger
	hub           *hub.RoomHub
	chatSvc       chat.Service
	jwtSecret     []byte
	allowedOrigin string
	upgrader      gorillaws.Upgrader
	preAuthConns  atomic.Int64
	activeConns   sync.WaitGroup
}

// Wait blocks until all active WebSocket read/write pumps finish or ctx expires.
func (s *Server) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.activeConns.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// NewServer initializes a gorilla/websocket Server with strict Origin validation.
func NewServer(
	logger *slog.Logger,
	roomHub *hub.RoomHub,
	chatSvc chat.Service,
	jwtSecret []byte,
	allowedOrigin string,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		logger:        logger,
		hub:           roomHub,
		chatSvc:       chatSvc,
		jwtSecret:     jwtSecret,
		allowedOrigin: allowedOrigin,
	}
	s.upgrader = gorillaws.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			return IsAllowedOrigin(r.Header.Get("Origin"), s.allowedOrigin)
		},
	}
	return s
}

// ServeHTTP upgrades GET /ws/meetings/{room} and drives first-frame auth + read/write pumps.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	roomName := r.PathValue("room")
	if !roomSlugRegex.MatchString(roomName) {
		http.Error(w, `{"code":"invalid_input","message":"valid room name is required"}`, http.StatusBadRequest)
		return
	}

	if s.preAuthConns.Add(1) > maxPreAuthConns {
		s.preAuthConns.Add(-1)
		http.Error(w, `{"code":"busy","message":"too many pending connections"}`, http.StatusServiceUnavailable)
		return
	}
	preAuthReleased := false
	releasePreAuth := func() {
		if !preAuthReleased {
			preAuthReleased = true
			s.preAuthConns.Add(-1)
		}
	}
	defer releasePreAuth()

	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger.Warn("websocket upgrade failed", slog.String("room", roomName), slog.String("error", err.Error()))
		return
	}

	// Step 1: First-frame authentication within 5s deadline (never trusts URL query params)
	claims, err := s.authenticateFirstFrame(conn, roomName)
	releasePreAuth()
	if err != nil {
		_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
		_ = conn.WriteJSON(errorFrame{
			Type:    domain.EventError,
			Code:    "unauthorized",
			Message: err.Error(),
		})
		_ = conn.WriteControl(
			gorillaws.CloseMessage,
			gorillaws.FormatCloseMessage(wsCloseUnauth, "unauthorized"),
			time.Now().Add(writeWait),
		)
		_ = conn.Close()
		return
	}

	// Step 2: Join hub (checks revocation pre- and post-subscribe inside the hub seam)
	// BEFORE sending auth.ok so early room broadcasts buffer until writePump starts.
	client := hub.NewClient(claims.UserID, 64)
	joinCtx, joinCancel := context.WithTimeout(context.Background(), opTimeout)
	err = s.hub.Join(joinCtx, claims.Room, client)
	joinCancel()
	if err != nil {
		closeCode := gorillaws.CloseTryAgainLater
		errCode, errMsg := "join_failed", "unable to join chat room"
		switch {
		case errors.Is(err, hub.ErrParticipantRemoved):
			closeCode = hub.CloseCodeRemoved
			errCode, errMsg = "participant_removed", err.Error()
		case errors.Is(err, hub.ErrMeetingEnded):
			closeCode = hub.CloseCodeMeetingEnded
			errCode, errMsg = "meeting_ended", err.Error()
		case errors.Is(err, hub.ErrTooManyConnections):
			closeCode = wsCloseTooManyConns
			errCode, errMsg = "too_many_connections", err.Error()
		default:
			s.logger.Error("hub join failed", slog.String("room", claims.Room), slog.String("error", err.Error()))
		}
		s.writeErrorAndClose(conn, closeCode, errCode, errMsg)
		return
	}

	// Step 3: Acknowledge auth before handing conn writes exclusively to writePump
	_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
	if err := conn.WriteJSON(authOKFrame{
		Type:     domain.EventAuthOK,
		Room:     claims.Room,
		Identity: claims.UserID,
		Name:     claims.Name,
		Role:     claims.Role,
	}); err != nil {
		s.hub.Leave(claims.Room, client)
		_ = conn.Close()
		return
	}

	s.activeConns.Add(1)
	defer s.activeConns.Done()

	writeDone := make(chan struct{})
	go s.writePump(conn, client, writeDone)
	s.readPump(conn, client, claims, writeDone)
}

func (s *Server) authenticateFirstFrame(conn *gorillaws.Conn, expectedRoom string) (*RealtimeClaims, error) {
	conn.SetReadLimit(preAuthReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(authTimeout))

	_, raw, err := conn.ReadMessage()
	if err != nil {
		return nil, ErrUnauthorized
	}

	var frame inboundFrame
	if err := json.Unmarshal(raw, &frame); err != nil || frame.Type != domain.EventAuth {
		return nil, ErrUnauthorized
	}

	return VerifyRealtimeToken(frame.Token, s.jwtSecret, expectedRoom)
}

func (s *Server) readPump(conn *gorillaws.Conn, client *hub.Client, claims *RealtimeClaims, writeDone <-chan struct{}) {
	defer func() {
		s.hub.Leave(claims.Room, client)
		<-writeDone
		_ = conn.Close()
	}()

	conn.SetReadLimit(postAuthReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	limiter := newTokenBucket(rateLimitBurst, rateLimitPerSecond)
	notesLimiter := newTokenBucket(notesRateLimitBurst, notesRateLimitPerSecond)
	awarenessLimiter := newTokenBucket(awarenessRateBurst, awarenessRatePerSecond)
	syncLimiter := newTokenBucket(3, 0.2)

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}

		// Enforce Realtime Token expiry on long-lived connections via writePump (sole writer on conn).
		if time.Now().Unix() > claims.ExpiresAt {
			client.CloseWithCode(wsCloseUnauth, "token expired")
			return
		}

		var frame inboundFrame
		if err := json.Unmarshal(raw, &frame); err != nil {
			continue
		}

		switch frame.Type {
		case domain.EventNotesSyncRequest:
			if !syncLimiter.allow(time.Now()) {
				s.sendClientError(client, "rate_limited", "too many notes sync requests")
				continue
			}
			if shouldClose := s.handleNotesSyncRequest(client, claims); shouldClose {
				return
			}
			continue
		case domain.EventNotesUpdate:
			if !notesLimiter.allow(time.Now()) {
				s.sendClientError(client, "rate_limited", "too many note updates")
				continue
			}
			if shouldClose := s.handleNotesUpdate(client, claims, frame.Update); shouldClose {
				return
			}
			continue
		case domain.EventNotesAwareness:
			if !awarenessLimiter.allow(time.Now()) {
				continue
			}
			if shouldClose := s.handleNotesAwareness(client, claims, frame.Payload); shouldClose {
				return
			}
			continue
		case domain.EventChatSend:
			// handled below
		default:
			continue
		}

		if !limiter.allow(time.Now()) {
			s.sendClientError(client, "rate_limited", "you are sending messages too fast")
			continue
		}

		sendCtx, sendCancel := context.WithTimeout(context.Background(), opTimeout)
		_, err = s.chatSvc.SendMessage(sendCtx, &domain.ChatMessage{
			Room:       claims.Room,
			SenderID:   claims.UserID,
			SenderName: claims.Name,
			SenderRole: claims.Role,
			Content:    frame.Content,
		})
		sendCancel()
		if err != nil {
			switch {
			case errors.Is(err, hub.ErrParticipantRemoved):
				s.sendClientError(client, "participant_removed", err.Error())
				client.CloseWithCode(hub.CloseCodeRemoved, "participant_removed")
				return
			case errors.Is(err, hub.ErrMeetingEnded):
				s.sendClientError(client, "meeting_ended", err.Error())
				client.CloseWithCode(hub.CloseCodeMeetingEnded, "meeting_ended")
				return
			case errors.Is(err, chat.ErrEmptyMessage):
				// Ignore whitespace-only frames silently
			case errors.Is(err, chat.ErrMessageTooLong):
				s.sendClientError(client, "message_too_long", err.Error())
			default:
				s.logger.Warn("failed to broadcast chat message",
					slog.String("room", claims.Room),
					slog.String("error", err.Error()),
				)
				s.sendClientError(client, "broadcast_failed", "unable to deliver message")
			}
		}
	}
}

func (s *Server) handleNotesSyncRequest(client *hub.Client, claims *RealtimeClaims) bool {
	broadcaster := s.hub.Broadcaster()
	if broadcaster == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	permErr := broadcaster.CheckNotesEditPermission(ctx, claims.Room, claims.UserID, claims.Role)
	if permErr != nil {
		switch {
		case errors.Is(permErr, pubsub.ErrParticipantRemoved):
			cancel()
			s.sendClientError(client, "participant_removed", permErr.Error())
			client.CloseWithCode(hub.CloseCodeRemoved, "participant_removed")
			return true
		case errors.Is(permErr, pubsub.ErrMeetingEnded):
			cancel()
			s.sendClientError(client, "meeting_ended", permErr.Error())
			client.CloseWithCode(hub.CloseCodeMeetingEnded, "meeting_ended")
			return true
		case errors.Is(permErr, pubsub.ErrNotesDisabled):
			if claims.Role != "host" {
				cancel()
				payload, err := json.Marshal(map[string]any{
					"type":    domain.EventNotesSync,
					"room":    claims.Room,
					"updates": []string{},
				})
				if err == nil {
					client.TrySend(payload)
				}
				return false
			}
		case errors.Is(permErr, pubsub.ErrNotesReadOnly):
			// Read-only attendees are allowed to sync notes.
		default:
			cancel()
			s.logger.Warn("failed to verify notes sync access",
				slog.String("room", claims.Room),
				slog.String("error", permErr.Error()),
			)
			return false
		}
	}
	updates, err := broadcaster.GetNotesUpdates(ctx, claims.Room)
	cancel()
	if err != nil {
		s.logger.Warn("failed to load buffered notes updates",
			slog.String("room", claims.Room),
			slog.String("error", err.Error()),
		)
		return false
	}
	payload, err := json.Marshal(map[string]any{
		"type":    domain.EventNotesSync,
		"room":    claims.Room,
		"updates": updates,
	})
	if err == nil {
		client.TrySend(payload)
	}
	return false
}

func (s *Server) handleNotesUpdate(client *hub.Client, claims *RealtimeClaims, updateB64 string) bool {
	if updateB64 == "" || len(updateB64) > maxNotesUpdateB64Bytes {
		s.sendClientError(client, "invalid_input", "notes update payload is empty or exceeds size limit")
		return false
	}
	if _, err := base64.StdEncoding.DecodeString(updateB64); err != nil {
		s.sendClientError(client, "invalid_input", "notes update must be valid base64")
		return false
	}
	broadcaster := s.hub.Broadcaster()
	if broadcaster == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	err := broadcaster.PublishNotesUpdate(ctx, claims.Room, claims.UserID, claims.Role, updateB64)
	cancel()
	if err != nil {
		switch {
		case errors.Is(err, pubsub.ErrParticipantRemoved):
			s.sendClientError(client, "participant_removed", err.Error())
			client.CloseWithCode(hub.CloseCodeRemoved, "participant_removed")
			return true
		case errors.Is(err, pubsub.ErrMeetingEnded):
			s.sendClientError(client, "meeting_ended", err.Error())
			client.CloseWithCode(hub.CloseCodeMeetingEnded, "meeting_ended")
			return true
		case errors.Is(err, pubsub.ErrNotesDisabled):
			s.sendClientError(client, "notes_disabled", err.Error())
		case errors.Is(err, pubsub.ErrNotesReadOnly):
			s.sendClientError(client, "notes_read_only", err.Error())
		default:
			s.logger.Warn("failed to broadcast notes update",
				slog.String("room", claims.Room),
				slog.String("error", err.Error()),
			)
			s.sendClientError(client, "broadcast_failed", "unable to deliver notes update")
		}
	}
	return false
}

func (s *Server) handleNotesAwareness(client *hub.Client, claims *RealtimeClaims, payloadB64 string) bool {
	if payloadB64 == "" || len(payloadB64) > maxNotesAwarenessBytes {
		return false
	}
	if _, err := base64.StdEncoding.DecodeString(payloadB64); err != nil {
		return false
	}
	broadcaster := s.hub.Broadcaster()
	if broadcaster == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	err := broadcaster.PublishNotesAwareness(ctx, claims.Room, claims.UserID, payloadB64)
	cancel()
	if err != nil {
		if errors.Is(err, pubsub.ErrParticipantRemoved) {
			client.CloseWithCode(hub.CloseCodeRemoved, "participant_removed")
			return true
		}
		if errors.Is(err, pubsub.ErrMeetingEnded) {
			client.CloseWithCode(hub.CloseCodeMeetingEnded, "meeting_ended")
			return true
		}
	}
	return false
}

// writePump is the sole goroutine permitted to write to conn (gorilla/websocket requirement).
func (s *Server) writePump(conn *gorillaws.Conn, client *hub.Client, done chan<- struct{}) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = conn.Close()
		close(done)
	}()

	for {
		select {
		case msg, ok := <-client.Send:
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				code, reason := client.CloseInfo()
				if code != 0 {
					_ = conn.WriteMessage(gorillaws.CloseMessage, gorillaws.FormatCloseMessage(code, reason))
				} else {
					_ = conn.WriteMessage(gorillaws.CloseMessage, []byte{})
				}
				return
			}
			if err := conn.WriteMessage(gorillaws.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := conn.WriteMessage(gorillaws.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *Server) writeErrorAndClose(conn *gorillaws.Conn, closeCode int, errCode, errMsg string) {
	_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
	_ = conn.WriteJSON(errorFrame{
		Type:    domain.EventError,
		Code:    errCode,
		Message: errMsg,
	})
	_ = conn.WriteControl(
		gorillaws.CloseMessage,
		gorillaws.FormatCloseMessage(closeCode, errCode),
		time.Now().Add(writeWait),
	)
	_ = conn.Close()
}

func (s *Server) sendClientError(client *hub.Client, code, message string) {
	raw, err := json.Marshal(errorFrame{
		Type:    domain.EventError,
		Code:    code,
		Message: message,
	})
	if err != nil {
		return
	}
	client.TrySend(raw)
}

type tokenBucket struct {
	tokens     float64
	capacity   float64
	refillRate float64
	lastRefill time.Time
}

func newTokenBucket(capacity, refillPerSec float64) *tokenBucket {
	return &tokenBucket{
		tokens:     capacity,
		capacity:   capacity,
		refillRate: refillPerSec,
		lastRefill: time.Now(),
	}
}

func (b *tokenBucket) allow(now time.Time) bool {
	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * b.refillRate
		if b.tokens > b.capacity {
			b.tokens = b.capacity
		}
		b.lastRefill = now
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

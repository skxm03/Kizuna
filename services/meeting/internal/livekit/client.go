package livekit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// TokenProvider generates join tokens for LiveKit rooms.
type TokenProvider interface {
	CreateJoinToken(ctx context.Context, room, identity, name string, isHost bool) (string, error)
}

// ServerTokenProvider generates server-to-server LiveKit API tokens.
type ServerTokenProvider interface {
	CreateServerToken(ctx context.Context) (string, error)
}

// RoomManager provides administrative room teardown on LiveKit Cloud.
type RoomManager interface {
	DeleteRoom(ctx context.Context, roomName string) error
}

// HTTPClient calls LiveKit Cloud RoomService Twirp endpoints over stdlib HTTP.
type HTTPClient struct {
	baseURL    string
	tokens     ServerTokenProvider
	httpClient *http.Client
}

// NewHTTPClient creates an HTTPClient adapter for LiveKit Cloud.
// WebSocket schemes (wss://, ws://) are normalized to https:// and http://.
func NewHTTPClient(livekitURL string, tokens ServerTokenProvider, httpClient *http.Client) *HTTPClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &HTTPClient{
		baseURL:    normalizeHTTPBaseURL(livekitURL),
		tokens:     tokens,
		httpClient: httpClient,
	}
}

// DeleteRoom terminates an active LiveKit room and disconnects all connected participants.
// A Twirp "not_found" response is treated as idempotent success.
func (c *HTTPClient) DeleteRoom(ctx context.Context, roomName string) error {
	if roomName == "" {
		return ErrMissingRoom
	}
	if c.baseURL == "" {
		return fmt.Errorf("livekit url is not configured")
	}

	token, err := c.tokens.CreateServerToken(ctx)
	if err != nil {
		return fmt.Errorf("failed to create livekit server token: %w", err)
	}

	payload, err := json.Marshal(struct {
		Room string `json:"room"`
	}{Room: roomName})
	if err != nil {
		return fmt.Errorf("failed to marshal delete room request: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/twirp/livekit.RoomService/DeleteRoom",
		bytes.NewReader(payload),
	)
	if err != nil {
		return fmt.Errorf("failed to build delete room request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("livekit DeleteRoom request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return nil
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var twirpErr struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(body, &twirpErr) == nil && twirpErr.Code == "not_found" {
		return nil
	}

	return fmt.Errorf("livekit DeleteRoom returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
}

func normalizeHTTPBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	switch {
	case strings.HasPrefix(trimmed, "wss://"):
		return "https://" + strings.TrimPrefix(trimmed, "wss://")
	case strings.HasPrefix(trimmed, "ws://"):
		return "http://" + strings.TrimPrefix(trimmed, "ws://")
	default:
		return trimmed
	}
}

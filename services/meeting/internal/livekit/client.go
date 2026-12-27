package livekit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// TokenProvider generates join tokens for LiveKit rooms.
type TokenProvider interface {
	CreateJoinToken(ctx context.Context, room, identity, name string, allowScreenShare bool) (string, error)
}

// ServerTokenProvider generates server-to-server LiveKit API tokens.
type ServerTokenProvider interface {
	CreateServerToken(ctx context.Context) (string, error)
	CreateRoomAdminToken(ctx context.Context, room string) (string, error)
}

// RoomManager provides administrative room and participant moderation on LiveKit Cloud.
type RoomManager interface {
	CreateRoom(ctx context.Context, roomName string, emptyTimeoutSec, departureTimeoutSec uint32) error
	DeleteRoom(ctx context.Context, roomName string) error
	CountActiveParticipants(ctx context.Context, roomName string) (count int, roomExists bool, err error)
	MuteParticipantAudio(ctx context.Context, roomName, identity string) error
	RemoveParticipant(ctx context.Context, roomName, identity string) error
	SetAttendeeScreenSharePolicy(ctx context.Context, roomName, hostIdentity string, allow bool) error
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

type trackInfo struct {
	SID    string `json:"sid"`
	Type   string `json:"type"`
	Source string `json:"source"`
	Muted  bool   `json:"muted"`
}

type participantInfo struct {
	Identity string      `json:"identity"`
	Tracks   []trackInfo `json:"tracks"`
}

type participantPermission struct {
	CanSubscribe      bool     `json:"can_subscribe"`
	CanPublish        bool     `json:"can_publish"`
	CanPublishData    bool     `json:"can_publish_data"`
	CanPublishSources []string `json:"can_publish_sources,omitempty"`
}

// CreateRoom provisions a LiveKit room with explicit empty/departure timeouts.
// Idempotent if the room is already active on LiveKit Cloud.
func (c *HTTPClient) CreateRoom(ctx context.Context, roomName string, emptyTimeoutSec, departureTimeoutSec uint32) error {
	if roomName == "" {
		return ErrMissingRoom
	}
	token, err := c.tokens.CreateServerToken(ctx)
	if err != nil {
		return fmt.Errorf("failed to create livekit server token: %w", err)
	}
	_, err = c.postTwirp(ctx, "CreateRoom", token, struct {
		Name             string `json:"name"`
		EmptyTimeout     uint32 `json:"empty_timeout,omitempty"`
		DepartureTimeout uint32 `json:"departure_timeout,omitempty"`
	}{
		Name:             roomName,
		EmptyTimeout:     emptyTimeoutSec,
		DepartureTimeout: departureTimeoutSec,
	}, nil)
	return err
}

// DeleteRoom terminates an active LiveKit room and disconnects all connected participants.
// A Twirp "not_found" response is treated as idempotent success.
func (c *HTTPClient) DeleteRoom(ctx context.Context, roomName string) error {
	if roomName == "" {
		return ErrMissingRoom
	}
	token, err := c.tokens.CreateServerToken(ctx)
	if err != nil {
		return fmt.Errorf("failed to create livekit server token: %w", err)
	}
	_, err = c.postTwirp(ctx, "DeleteRoom", token, struct {
		Room string `json:"room"`
	}{Room: roomName}, nil)
	return err
}

// CountActiveParticipants queries LiveKit for the number of currently connected participants.
// Returns (0, false, nil) when the room does not exist on LiveKit Cloud.
func (c *HTTPClient) CountActiveParticipants(ctx context.Context, roomName string) (int, bool, error) {
	if roomName == "" {
		return 0, false, ErrMissingRoom
	}
	token, err := c.tokens.CreateRoomAdminToken(ctx, roomName)
	if err != nil {
		return 0, false, fmt.Errorf("failed to create livekit room admin token: %w", err)
	}

	var listResp struct {
		Participants []participantInfo `json:"participants"`
	}
	found, err := c.postTwirp(ctx, "ListParticipants", token, struct {
		Room string `json:"room"`
	}{Room: roomName}, &listResp)
	if err != nil {
		return 0, false, err
	}
	if !found {
		return 0, false, nil
	}
	return len(listResp.Participants), true, nil
}

// MuteParticipantAudio looks up the target participant's active microphone tracks
// and soft-mutes each unmuted one. Missing room, participant, or track is idempotent.
func (c *HTTPClient) MuteParticipantAudio(ctx context.Context, roomName, identity string) error {
	if roomName == "" {
		return ErrMissingRoom
	}
	if identity == "" {
		return ErrMissingIdentity
	}
	token, err := c.tokens.CreateRoomAdminToken(ctx, roomName)
	if err != nil {
		return fmt.Errorf("failed to create livekit room admin token: %w", err)
	}

	var info participantInfo
	found, err := c.postTwirp(ctx, "GetParticipant", token, struct {
		Room     string `json:"room"`
		Identity string `json:"identity"`
	}{Room: roomName, Identity: identity}, &info)
	if err != nil || !found {
		return err
	}

	for _, tr := range info.Tracks {
		if tr.Muted || tr.SID == "" {
			continue
		}
		if tr.Source != "MICROPHONE" {
			continue
		}
		_, err := c.postTwirp(ctx, "MutePublishedTrack", token, struct {
			Room     string `json:"room"`
			Identity string `json:"identity"`
			TrackSID string `json:"track_sid"`
			Muted    bool   `json:"muted"`
		}{
			Room:     roomName,
			Identity: identity,
			TrackSID: tr.SID,
			Muted:    true,
		}, nil)
		if err != nil {
			return err
		}
	}
	return nil
}

// RemoveParticipant disconnects an Attendee from LiveKit and revokes their existing Join Token.
// A Twirp "not_found" response is treated as idempotent success.
func (c *HTTPClient) RemoveParticipant(ctx context.Context, roomName, identity string) error {
	if roomName == "" {
		return ErrMissingRoom
	}
	if identity == "" {
		return ErrMissingIdentity
	}
	token, err := c.tokens.CreateRoomAdminToken(ctx, roomName)
	if err != nil {
		return fmt.Errorf("failed to create livekit room admin token: %w", err)
	}

	_, err = c.postTwirp(ctx, "RemoveParticipant", token, struct {
		Room     string `json:"room"`
		Identity string `json:"identity"`
	}{Room: roomName, Identity: identity}, nil)
	return err
}

// SetAttendeeScreenSharePolicy updates publish permissions for all currently connected
// non-host participants. Disabling screen sharing immediately unpublishes active shares.
func (c *HTTPClient) SetAttendeeScreenSharePolicy(ctx context.Context, roomName, hostIdentity string, allow bool) error {
	if roomName == "" {
		return ErrMissingRoom
	}
	token, err := c.tokens.CreateRoomAdminToken(ctx, roomName)
	if err != nil {
		return fmt.Errorf("failed to create livekit room admin token: %w", err)
	}

	var listResp struct {
		Participants []participantInfo `json:"participants"`
	}
	found, err := c.postTwirp(ctx, "ListParticipants", token, struct {
		Room string `json:"room"`
	}{Room: roomName}, &listResp)
	if err != nil || !found {
		return err
	}

	perm := participantPermission{
		CanSubscribe:   true,
		CanPublish:     true,
		CanPublishData: true,
	}
	if !allow {
		perm.CanPublishSources = []string{"CAMERA", "MICROPHONE"}
	}

	var targets []string
	for _, p := range listResp.Participants {
		if p.Identity != "" && p.Identity != hostIdentity {
			targets = append(targets, p.Identity)
		}
	}
	if len(targets) == 0 {
		return nil
	}

	// Bounded worker pool keeps large-room (25-40+) LiveKit updates well under HTTP WriteTimeout.
	const maxConcurrentUpdates = 8
	sem := make(chan struct{}, maxConcurrentUpdates)
	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for _, identity := range targets {
		wg.Add(1)
		sem <- struct{}{}
		go func(id string) {
			defer wg.Done()
			defer func() { <-sem }()
			_, err := c.postTwirp(ctx, "UpdateParticipant", token, struct {
				Room       string                `json:"room"`
				Identity   string                `json:"identity"`
				Permission participantPermission `json:"permission"`
			}{
				Room:       roomName,
				Identity:   id,
				Permission: perm,
			}, nil)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}(identity)
	}
	wg.Wait()
	return firstErr
}

func (c *HTTPClient) postTwirp(ctx context.Context, method, token string, reqBody, respBody any) (bool, error) {
	if c.baseURL == "" {
		return false, fmt.Errorf("livekit url is not configured")
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return false, fmt.Errorf("failed to marshal livekit %s request: %w", method, err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.baseURL+"/twirp/livekit.RoomService/"+method,
		bytes.NewReader(payload),
	)
	if err != nil {
		return false, fmt.Errorf("failed to build livekit %s request: %w", method, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("livekit %s request failed: %w", method, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		if respBody != nil {
			if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(respBody); err != nil && err != io.EOF {
				return false, fmt.Errorf("failed to decode livekit %s response: %w", method, err)
			}
		}
		return true, nil
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var twirpErr struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(body, &twirpErr) == nil && twirpErr.Code == "not_found" {
		return false, nil
	}

	return false, fmt.Errorf("livekit %s returned %d: %s", method, resp.StatusCode, strings.TrimSpace(string(body)))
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

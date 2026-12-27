package livekit_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"kizuna/meeting/internal/livekit"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestHTTPClient_DeleteRoom(t *testing.T) {
	signer := livekit.NewTokenSigner("test-key", "test-secret-123456789012345678901234", 1*time.Hour)

	t.Run("sends Twirp DeleteRoom with Bearer server token and normalizes wss scheme", func(t *testing.T) {
		var gotURL, gotMethod, gotAuth, gotContentType, gotRoom string
		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotURL = r.URL.String()
				gotMethod = r.Method
				gotAuth = r.Header.Get("Authorization")
				gotContentType = r.Header.Get("Content-Type")
				var body struct {
					Room string `json:"room"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				gotRoom = body.Room
				return jsonResponse(http.StatusOK, `{}`), nil
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna-abc.livekit.cloud/", signer, httpClient)
		if err := client.DeleteRoom(context.Background(), "abc-defg-hij"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotMethod != http.MethodPost {
			t.Errorf("expected POST, got %s", gotMethod)
		}
		if gotURL != "https://kizuna-abc.livekit.cloud/twirp/livekit.RoomService/DeleteRoom" {
			t.Errorf("unexpected URL: %s", gotURL)
		}
		if !strings.HasPrefix(gotAuth, "Bearer ") || len(strings.Split(strings.TrimPrefix(gotAuth, "Bearer "), ".")) != 3 {
			t.Errorf("expected Bearer JWT authorization header, got %q", gotAuth)
		}
		if gotContentType != "application/json" {
			t.Errorf("expected application/json, got %q", gotContentType)
		}
		if gotRoom != "abc-defg-hij" {
			t.Errorf("expected room abc-defg-hij, got %q", gotRoom)
		}
	})

	t.Run("treats Twirp not_found as idempotent success", func(t *testing.T) {
		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusNotFound, `{"code":"not_found","msg":"requested room does not exist"}`), nil
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna-abc.livekit.cloud", signer, httpClient)
		if err := client.DeleteRoom(context.Background(), "abc-defg-hij"); err != nil {
			t.Fatalf("expected nil on not_found, got %v", err)
		}
	})

	t.Run("returns error on non-not_found failure", func(t *testing.T) {
		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusInternalServerError, `{"code":"internal","msg":"upstream failure"}`), nil
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna-abc.livekit.cloud", signer, httpClient)
		if err := client.DeleteRoom(context.Background(), "abc-defg-hij"); err == nil {
			t.Fatal("expected error on 500, got nil")
		}
	})

	t.Run("rejects empty room name", func(t *testing.T) {
		client := livekit.NewHTTPClient("https://example.livekit.cloud", signer, nil)
		if err := client.DeleteRoom(context.Background(), ""); err == nil {
			t.Fatal("expected error for empty room name")
		}
	})
}

func decodeBearerVideoClaims(t *testing.T, authHeader string) struct {
	Room       string `json:"room"`
	RoomAdmin  bool   `json:"roomAdmin"`
	RoomCreate bool   `json:"roomCreate"`
} {
	t.Helper()
	tok := strings.TrimPrefix(authHeader, "Bearer ")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("expected JWT Bearer token, got %q", authHeader)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	var payload struct {
		Video struct {
			Room       string `json:"room"`
			RoomAdmin  bool   `json:"roomAdmin"`
			RoomCreate bool   `json:"roomCreate"`
		} `json:"video"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	return payload.Video
}

func TestHTTPClient_MuteParticipantAudio(t *testing.T) {
	signer := livekit.NewTokenSigner("test-key", "test-secret-123456789012345678901234", 1*time.Hour)

	t.Run("looks up participant and mutes only unmuted microphone tracks with roomAdmin token", func(t *testing.T) {
		var calls []string
		var mutedSIDs []string

		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				video := decodeBearerVideoClaims(t, r.Header.Get("Authorization"))
				if !video.RoomAdmin || video.Room != "abc-defg-hij" {
					t.Errorf("expected roomAdmin token for abc-defg-hij, got %+v", video)
				}
				calls = append(calls, r.URL.Path)

				switch r.URL.Path {
				case "/twirp/livekit.RoomService/GetParticipant":
					return jsonResponse(http.StatusOK, `{
						"identity": "usr_target",
						"tracks": [
							{"sid": "TR_CAM_1", "type": "VIDEO", "source": "CAMERA", "muted": false},
							{"sid": "TR_MIC_MUTED", "type": "AUDIO", "source": "MICROPHONE", "muted": true},
							{"sid": "TR_MIC_LIVE", "type": "AUDIO", "source": "MICROPHONE", "muted": false}
						]
					}`), nil
				case "/twirp/livekit.RoomService/MutePublishedTrack":
					var req struct {
						Room     string `json:"room"`
						Identity string `json:"identity"`
						TrackSID string `json:"track_sid"`
						Muted    bool   `json:"muted"`
					}
					_ = json.NewDecoder(r.Body).Decode(&req)
					if req.Room != "abc-defg-hij" || req.Identity != "usr_target" || !req.Muted {
						t.Errorf("unexpected MutePublishedTrack request: %+v", req)
					}
					mutedSIDs = append(mutedSIDs, req.TrackSID)
					return jsonResponse(http.StatusOK, `{"track":{"sid":"TR_MIC_LIVE","muted":true}}`), nil
				default:
					t.Fatalf("unexpected RPC path: %s", r.URL.Path)
					return nil, nil
				}
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpClient)
		if err := client.MuteParticipantAudio(context.Background(), "abc-defg-hij", "usr_target"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(mutedSIDs) != 1 || mutedSIDs[0] != "TR_MIC_LIVE" {
			t.Fatalf("expected only TR_MIC_LIVE muted, got %v (calls: %v)", mutedSIDs, calls)
		}
	})

	t.Run("treats not_found as idempotent success and propagates 500", func(t *testing.T) {
		httpNotFound := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusNotFound, `{"code":"not_found","msg":"participant does not exist"}`), nil
			}),
		}
		client := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpNotFound)
		if err := client.MuteParticipantAudio(context.Background(), "abc-defg-hij", "usr_target"); err != nil {
			t.Fatalf("expected nil on not_found, got %v", err)
		}

		httpFail := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusInternalServerError, `{"code":"internal","msg":"boom"}`), nil
			}),
		}
		clientFail := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpFail)
		if err := clientFail.MuteParticipantAudio(context.Background(), "abc-defg-hij", "usr_target"); err == nil {
			t.Fatal("expected error on 500")
		}
	})
}

func TestHTTPClient_RemoveParticipant(t *testing.T) {
	signer := livekit.NewTokenSigner("test-key", "test-secret-123456789012345678901234", 1*time.Hour)

	t.Run("sends RemoveParticipant with roomAdmin token and treats not_found as idempotent", func(t *testing.T) {
		var gotReq struct {
			Room     string `json:"room"`
			Identity string `json:"identity"`
		}
		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				video := decodeBearerVideoClaims(t, r.Header.Get("Authorization"))
				if !video.RoomAdmin || video.Room != "abc-defg-hij" {
					t.Errorf("expected roomAdmin token for abc-defg-hij, got %+v", video)
				}
				if r.URL.Path != "/twirp/livekit.RoomService/RemoveParticipant" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				_ = json.NewDecoder(r.Body).Decode(&gotReq)
				return jsonResponse(http.StatusOK, `{}`), nil
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpClient)
		if err := client.RemoveParticipant(context.Background(), "abc-defg-hij", "usr_target"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotReq.Room != "abc-defg-hij" || gotReq.Identity != "usr_target" {
			t.Errorf("unexpected payload: %+v", gotReq)
		}

		httpNF := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusNotFound, `{"code":"not_found","msg":"participant does not exist"}`), nil
			}),
		}
		clientNF := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpNF)
		if err := clientNF.RemoveParticipant(context.Background(), "abc-defg-hij", "usr_target"); err != nil {
			t.Fatalf("expected nil on not_found, got %v", err)
		}
	})
}

func TestHTTPClient_SetAttendeeScreenSharePolicy(t *testing.T) {
	signer := livekit.NewTokenSigner("test-key", "test-secret-123456789012345678901234", 1*time.Hour)

	t.Run("updates non-host participants with complete ParticipantPermission and uppercase enum names", func(t *testing.T) {
		type updateCall struct {
			Identity   string `json:"identity"`
			Permission struct {
				CanSubscribe      bool     `json:"can_subscribe"`
				CanPublish        bool     `json:"can_publish"`
				CanPublishData    bool     `json:"can_publish_data"`
				CanPublishSources []string `json:"can_publish_sources"`
			} `json:"permission"`
		}
		var (
			mu      sync.Mutex
			updates []updateCall
		)

		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				video := decodeBearerVideoClaims(t, r.Header.Get("Authorization"))
				if !video.RoomAdmin || video.Room != "abc-defg-hij" {
					t.Errorf("expected roomAdmin token, got %+v", video)
				}
				switch r.URL.Path {
				case "/twirp/livekit.RoomService/ListParticipants":
					return jsonResponse(http.StatusOK, `{
						"participants": [
							{"identity": "usr_host"},
							{"identity": "usr_a"},
							{"identity": "usr_b"}
						]
					}`), nil
				case "/twirp/livekit.RoomService/UpdateParticipant":
					var call updateCall
					_ = json.NewDecoder(r.Body).Decode(&call)
					mu.Lock()
					updates = append(updates, call)
					mu.Unlock()
					return jsonResponse(http.StatusOK, `{"identity":"`+call.Identity+`"}`), nil
				default:
					t.Fatalf("unexpected RPC path: %s", r.URL.Path)
					return nil, nil
				}
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpClient)
		if err := client.SetAttendeeScreenSharePolicy(context.Background(), "abc-defg-hij", "usr_host", false); err != nil {
			t.Fatalf("unexpected error disabling screen share: %v", err)
		}
		if len(updates) != 2 {
			t.Fatalf("expected 2 attendee updates (host skipped), got %d", len(updates))
		}
		for _, u := range updates {
			if u.Identity == "usr_host" {
				t.Error("host must not be restricted")
			}
			if !u.Permission.CanSubscribe || !u.Permission.CanPublish || !u.Permission.CanPublishData {
				t.Errorf("expected full preserve of subscribe/publish/data perms, got %+v", u.Permission)
			}
			if len(u.Permission.CanPublishSources) != 2 || u.Permission.CanPublishSources[0] != "CAMERA" || u.Permission.CanPublishSources[1] != "MICROPHONE" {
				t.Errorf("expected [CAMERA MICROPHONE], got %v", u.Permission.CanPublishSources)
			}
		}

		// Re-enabling clears can_publish_sources
		updates = nil
		if err := client.SetAttendeeScreenSharePolicy(context.Background(), "abc-defg-hij", "usr_host", true); err != nil {
			t.Fatalf("unexpected error enabling screen share: %v", err)
		}
		if len(updates) != 2 {
			t.Fatalf("expected 2 attendee updates on re-enable, got %d", len(updates))
		}
		for _, u := range updates {
			if len(u.Permission.CanPublishSources) != 0 {
				t.Errorf("expected empty can_publish_sources when re-enabled, got %v", u.Permission.CanPublishSources)
			}
		}
	})
}

func TestHTTPClient_CreateRoomAndCountActiveParticipants(t *testing.T) {
	signer := livekit.NewTokenSigner("test-key", "test-secret-123456789012345678901234", 1*time.Hour)

	t.Run("CreateRoom sends roomCreate token with empty_timeout and departure_timeout", func(t *testing.T) {
		var gotBody struct {
			Name             string `json:"name"`
			EmptyTimeout     uint32 `json:"empty_timeout"`
			DepartureTimeout uint32 `json:"departure_timeout"`
		}
		httpClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				video := decodeBearerVideoClaims(t, r.Header.Get("Authorization"))
				if !video.RoomCreate {
					t.Errorf("expected roomCreate=true, got %+v", video)
				}
				if r.URL.Path != "/twirp/livekit.RoomService/CreateRoom" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				return jsonResponse(http.StatusOK, `{"name":"abc-defg-hij"}`), nil
			}),
		}

		client := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpClient)
		if err := client.CreateRoom(context.Background(), "abc-defg-hij", 300, 60); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotBody.Name != "abc-defg-hij" || gotBody.EmptyTimeout != 300 || gotBody.DepartureTimeout != 60 {
			t.Errorf("unexpected CreateRoom body: %+v", gotBody)
		}
	})

	t.Run("CountActiveParticipants distinguishes active count, not_found, and upstream error", func(t *testing.T) {
		httpActive := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				video := decodeBearerVideoClaims(t, r.Header.Get("Authorization"))
				if !video.RoomAdmin || video.Room != "abc-defg-hij" {
					t.Errorf("expected roomAdmin token for abc-defg-hij, got %+v", video)
				}
				return jsonResponse(http.StatusOK, `{"participants":[{"identity":"u1"},{"identity":"u2"}]}`), nil
			}),
		}
		c := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpActive)
		count, exists, err := c.CountActiveParticipants(context.Background(), "abc-defg-hij")
		if err != nil || !exists || count != 2 {
			t.Fatalf("expected (2, true, nil), got (%d, %v, %v)", count, exists, err)
		}

		httpNF := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusNotFound, `{"code":"not_found","msg":"room does not exist"}`), nil
			}),
		}
		cNF := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpNF)
		count, exists, err = cNF.CountActiveParticipants(context.Background(), "abc-defg-hij")
		if err != nil || exists || count != 0 {
			t.Fatalf("expected (0, false, nil) on not_found, got (%d, %v, %v)", count, exists, err)
		}

		httpErr := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusServiceUnavailable, `{"code":"unavailable","msg":"retry"}`), nil
			}),
		}
		cErr := livekit.NewHTTPClient("wss://kizuna.livekit.cloud", signer, httpErr)
		if _, _, err := cErr.CountActiveParticipants(context.Background(), "abc-defg-hij"); err == nil {
			t.Fatal("expected error on 503")
		}
	})
}

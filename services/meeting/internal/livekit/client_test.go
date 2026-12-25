package livekit_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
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

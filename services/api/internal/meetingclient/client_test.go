package meetingclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"kizuna/api/internal/meetingclient"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPClient_GetMeeting(t *testing.T) {
	t.Run("parses 200 OK and forwards bearer token", func(t *testing.T) {
		var gotAuth, gotPath string
		client := meetingclient.NewHTTPClient("http://meeting:8081", &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotAuth = r.Header.Get("Authorization")
				gotPath = r.URL.Path
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body: io.NopCloser(strings.NewReader(
						`{"meeting":{"id":"11111111-1111-4111-8111-111111111111","title":"Club Sync","room_name":"abc-defg-hij","host_id":"22222222-2222-4222-8222-222222222222","status":"active"}}`,
					)),
				}, nil
			}),
		})

		info, err := client.GetMeeting(context.Background(), "abc-defg-hij", "jwt-token-123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotAuth != "Bearer jwt-token-123" || gotPath != "/api/v1/meetings/abc-defg-hij" {
			t.Errorf("unexpected request: auth=%q path=%q", gotAuth, gotPath)
		}
		if info.RoomName != "abc-defg-hij" || info.Status != "active" || info.Title != "Club Sync" {
			t.Errorf("unexpected meeting info: %+v", info)
		}
	})

	t.Run("maps 404, 401, 403, participant_removed, and 500 cleanly", func(t *testing.T) {
		cases := []struct {
			status int
			body   string
			want   error
		}{
			{http.StatusNotFound, `{}`, meetingclient.ErrMeetingNotFound},
			{http.StatusUnauthorized, `{}`, meetingclient.ErrUnauthorized},
			{http.StatusForbidden, `{"error":"forbidden"}`, meetingclient.ErrForbidden},
			{http.StatusForbidden, `{"error":"participant_removed"}`, meetingclient.ErrParticipantRemoved},
			{http.StatusInternalServerError, `{}`, meetingclient.ErrUnavailable},
		}
		for _, tc := range cases {
			client := meetingclient.NewHTTPClient("http://meeting:8081", &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: tc.status,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(tc.body)),
					}, nil
				}),
			})
			_, err := client.GetMeeting(context.Background(), "abc-defg-hij", "tok")
			if !errors.Is(err, tc.want) {
				t.Errorf("status %d (%s): want %v, got %v", tc.status, tc.body, tc.want, err)
			}
		}
	})
}

package meetingclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kizuna/api/internal/middleware"
)

var (
	ErrMeetingNotFound    = errors.New("meeting not found")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrParticipantRemoved = errors.New("participant removed from meeting")
	ErrUnavailable        = errors.New("meeting service unavailable")
)

const maxMeetingRespBytes = 16 * 1024

// MeetingInfo is the subset of meeting state services/api needs for invitation checks.
type MeetingInfo struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	RoomName        string     `json:"room_name"`
	HostID          string     `json:"host_id"`
	Status          string     `json:"status"`
	ScheduledFor    *time.Time `json:"scheduled_for,omitempty"`
	DurationMinutes int        `json:"duration_minutes,omitempty"`
}

// Client queries services/meeting over HTTP without direct cross-service SQL access.
type Client interface {
	GetMeeting(ctx context.Context, meetingIDOrSlug, bearerToken string) (*MeetingInfo, error)
}

// HTTPClient implements Client using stdlib net/http.
type HTTPClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewHTTPClient creates an HTTPClient targeting baseURL (e.g. http://meeting:8081).
func NewHTTPClient(baseURL string, httpClient *http.Client) *HTTPClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &HTTPClient{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient: httpClient,
	}
}

type getMeetingResponse struct {
	Meeting *MeetingInfo `json:"meeting"`
}

type meetingErrorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// GetMeeting retrieves meeting metadata by UUID or room_name slug using the caller's verified JWT.
func (c *HTTPClient) GetMeeting(ctx context.Context, meetingIDOrSlug, bearerToken string) (*MeetingInfo, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrUnavailable
	}
	id := strings.TrimSpace(meetingIDOrSlug)
	if id == "" {
		return nil, ErrMeetingNotFound
	}

	endpoint := fmt.Sprintf("%s/api/v1/meetings/%s", c.baseURL, url.PathEscape(id))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build meeting lookup request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	if reqID := middleware.RequestIDFromContext(ctx); reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxMeetingRespBytes))
		_ = resp.Body.Close()
	}()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxMeetingRespBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: read response: %v", ErrUnavailable, err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed getMeetingResponse
		if err := json.Unmarshal(bodyBytes, &parsed); err != nil || parsed.Meeting == nil || parsed.Meeting.ID == "" {
			return nil, fmt.Errorf("%w: invalid response payload", ErrUnavailable)
		}
		return parsed.Meeting, nil
	case http.StatusNotFound:
		return nil, ErrMeetingNotFound
	case http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case http.StatusForbidden:
		var errBody meetingErrorBody
		_ = json.Unmarshal(bodyBytes, &errBody)
		if errBody.Error == "participant_removed" || errBody.Code == "participant_removed" {
			return nil, ErrParticipantRemoved
		}
		return nil, ErrForbidden
	default:
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
}

package livekit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	ErrMissingRoom     = errors.New("room name is required")
	ErrMissingIdentity = errors.New("participant identity is required")
)

// VideoGrants defines LiveKit video room permissions.
type VideoGrants struct {
	Room              string   `json:"room,omitempty"`
	RoomCreate        bool     `json:"roomCreate,omitempty"`
	RoomJoin          bool     `json:"roomJoin,omitempty"`
	CanPublish        bool     `json:"canPublish,omitempty"`
	CanPublishSources []string `json:"canPublishSources,omitempty"`
	CanSubscribe      bool     `json:"canSubscribe,omitempty"`
	CanPublishData    bool     `json:"canPublishData,omitempty"`
	RoomAdmin         bool     `json:"roomAdmin,omitempty"`
}

// LiveKitClaims defines standard claims for LiveKit access tokens.
type LiveKitClaims struct {
	Iss   string      `json:"iss"`
	Sub   string      `json:"sub,omitempty"`
	Name  string      `json:"name,omitempty"`
	Nbf   int64       `json:"nbf"`
	Exp   int64       `json:"exp"`
	Video VideoGrants `json:"video"`
}

// TokenSigner implements TokenProvider using HMAC-SHA256.
type TokenSigner struct {
	apiKey    string
	apiSecret []byte
	ttl       time.Duration
}

// NewTokenSigner creates a new LiveKit TokenSigner.
func NewTokenSigner(apiKey, apiSecret string, ttl time.Duration) *TokenSigner {
	return &TokenSigner{
		apiKey:    apiKey,
		apiSecret: []byte(apiSecret),
		ttl:       ttl,
	}
}

// CreateJoinToken mints a signed LiveKit JWT for connecting to LiveKit Cloud.
// Browser join tokens never receive roomAdmin (ADR 0005); host controls flow through services/meeting.
func (s *TokenSigner) CreateJoinToken(ctx context.Context, room, identity, name string, allowScreenShare bool) (string, error) {
	if room == "" {
		return "", ErrMissingRoom
	}
	if identity == "" {
		return "", ErrMissingIdentity
	}

	grants := VideoGrants{
		Room:           room,
		RoomJoin:       true,
		CanPublish:     true,
		CanSubscribe:   true,
		CanPublishData: true,
		RoomAdmin:      false,
	}
	if !allowScreenShare {
		grants.CanPublishSources = []string{"camera", "microphone"}
	}

	now := time.Now()
	return s.signClaims(LiveKitClaims{
		Iss:   s.apiKey,
		Sub:   identity,
		Name:  name,
		Nbf:   now.Add(-10 * time.Second).Unix(), // Small negative clock skew
		Exp:   now.Add(s.ttl).Unix(),
		Video: grants,
	})
}

// CreateServerToken mints a short-lived LiveKit server JWT with roomCreate permission
// (required by LiveKit RoomService Twirp endpoints such as DeleteRoom).
func (s *TokenSigner) CreateServerToken(ctx context.Context) (string, error) {
	now := time.Now()
	return s.signClaims(LiveKitClaims{
		Iss: s.apiKey,
		Nbf: now.Add(-10 * time.Second).Unix(),
		Exp: now.Add(5 * time.Minute).Unix(),
		Video: VideoGrants{
			RoomCreate: true,
		},
	})
}

// CreateRoomAdminToken mints a short-lived room-scoped server JWT with roomAdmin permission
// required by LiveKit participant moderation RPCs (GetParticipant, ListParticipants,
// MutePublishedTrack, RemoveParticipant, UpdateParticipant).
func (s *TokenSigner) CreateRoomAdminToken(ctx context.Context, room string) (string, error) {
	if room == "" {
		return "", ErrMissingRoom
	}
	now := time.Now()
	return s.signClaims(LiveKitClaims{
		Iss: s.apiKey,
		Nbf: now.Add(-10 * time.Second).Unix(),
		Exp: now.Add(5 * time.Minute).Unix(),
		Video: VideoGrants{
			Room:      room,
			RoomAdmin: true,
		},
	})
}

func (s *TokenSigner) signClaims(claims LiveKitClaims) (string, error) {
	headerJSON := `{"alg":"HS256","typ":"JWT"}`
	headerB64 := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))

	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("failed to marshal livekit claims: %w", err)
	}
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsBytes)

	unsignedToken := headerB64 + "." + claimsB64
	mac := hmac.New(sha256.New, s.apiSecret)
	mac.Write([]byte(unsignedToken))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	return unsignedToken + "." + sigB64, nil
}

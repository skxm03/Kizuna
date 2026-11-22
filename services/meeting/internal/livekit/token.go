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
	Room           string `json:"room"`
	RoomJoin       bool   `json:"roomJoin"`
	CanPublish     bool   `json:"canPublish"`
	CanSubscribe   bool   `json:"canSubscribe"`
	CanPublishData bool   `json:"canPublishData"`
	RoomAdmin      bool   `json:"roomAdmin,omitempty"`
}

// LiveKitClaims defines standard claims for LiveKit access tokens.
type LiveKitClaims struct {
	Iss   string      `json:"iss"`
	Sub   string      `json:"sub"`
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
func (s *TokenSigner) CreateJoinToken(ctx context.Context, room, identity, name string, isHost bool) (string, error) {
	if room == "" {
		return "", ErrMissingRoom
	}
	if identity == "" {
		return "", ErrMissingIdentity
	}

	now := time.Now()
	headerJSON := `{"alg":"HS256","typ":"JWT"}`
	headerB64 := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))

	claims := LiveKitClaims{
		Iss:  s.apiKey,
		Sub:  identity,
		Name: name,
		Nbf:  now.Add(-10 * time.Second).Unix(), // Small negative clock skew
		Exp:  now.Add(s.ttl).Unix(),
		Video: VideoGrants{
			Room:           room,
			RoomJoin:       true,
			CanPublish:     true,
			CanSubscribe:   true,
			CanPublishData: true,
			RoomAdmin:      isHost,
		},
	}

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

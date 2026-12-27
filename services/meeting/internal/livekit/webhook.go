package livekit

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const webhookClockSkewSeconds = 30

var (
	ErrInvalidWebhookSignature = errors.New("invalid webhook signature")
	ErrInvalidWebhookPayload   = errors.New("invalid webhook payload")
)

// FlexInt64 unmarshals protobuf JSON int64 fields encoded as either quoted strings
// (standard protojson) or JSON integers.
type FlexInt64 int64

func (f *FlexInt64) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = 0
		return nil
	}
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		trimmed = trimmed[1 : len(trimmed)-1]
	}
	v, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return fmt.Errorf("parse int64 %q: %w", string(data), err)
	}
	*f = FlexInt64(v)
	return nil
}

// WebhookRoom models the subset of livekit.Room carried in LiveKit webhook payloads.
type WebhookRoom struct {
	SID              string    `json:"sid"`
	Name             string    `json:"name"`
	NumParticipants  uint32    `json:"numParticipants"`
	EmptyTimeout     uint32    `json:"emptyTimeout"`
	DepartureTimeout uint32    `json:"departureTimeout"`
	CreationTime     FlexInt64 `json:"creationTime"`
}

// WebhookParticipant models the subset of livekit.ParticipantInfo carried in webhooks.
type WebhookParticipant struct {
	SID              string    `json:"sid"`
	Identity         string    `json:"identity"`
	Name             string    `json:"name"`
	State            string    `json:"state"`
	JoinedAt         FlexInt64 `json:"joinedAt"`
	DisconnectReason string    `json:"disconnectReason"`
}

// WebhookEvent models livekit.WebhookEvent serialized with protojson.
type WebhookEvent struct {
	ID            string              `json:"id"`
	Event         string              `json:"event"`
	Room          *WebhookRoom        `json:"room"`
	Participant   *WebhookParticipant `json:"participant"`
	CreatedAt     FlexInt64           `json:"createdAt"`
	RoomEndReason string              `json:"roomEndReason"`
}

// EventTime returns CreatedAt as UTC time, falling back to now when unset.
func (e *WebhookEvent) EventTime() time.Time {
	if e != nil && int64(e.CreatedAt) > 0 {
		return time.Unix(int64(e.CreatedAt), 0).UTC()
	}
	return time.Now().UTC()
}

// WebhookVerifier authenticates and decodes LiveKit Cloud webhook HTTP requests.
// VerifyHeader validates the JWT before reading the HTTP body to prevent unauthenticated memory DoS.
type WebhookVerifier interface {
	VerifyHeader(authHeader string) (expectedSHA256 string, err error)
	Verify(authHeader string, rawBody []byte) (*WebhookEvent, error)
}

// HMACWebhookVerifier verifies LiveKit webhooks using HS256 JWT + padded Base64 SHA-256 body hash.
type HMACWebhookVerifier struct {
	apiKey    string
	apiSecret []byte
}

// NewHMACWebhookVerifier constructs a stdlib-Go LiveKit webhook verifier.
func NewHMACWebhookVerifier(apiKey, apiSecret string) *HMACWebhookVerifier {
	return &HMACWebhookVerifier{
		apiKey:    apiKey,
		apiSecret: []byte(apiSecret),
	}
}

type webhookJWTClaims struct {
	Iss    string `json:"iss"`
	Nbf    int64  `json:"nbf"`
	Exp    int64  `json:"exp"`
	Sha256 string `json:"sha256"`
}

// VerifyHeader checks the bare (or Bearer-prefixed) HS256 JWT signature, issuer, and
// validity window before allocating/reading the request body, returning the expected
// padded Base64 SHA-256 digest claim.
func (v *HMACWebhookVerifier) VerifyHeader(authHeader string) (string, error) {
	if v == nil || v.apiKey == "" || len(v.apiSecret) == 0 {
		return "", ErrInvalidWebhookSignature
	}

	tokenStr := strings.TrimSpace(authHeader)
	if len(tokenStr) >= 7 && strings.EqualFold(tokenStr[:7], "Bearer ") {
		tokenStr = strings.TrimSpace(tokenStr[7:])
	}
	if tokenStr == "" {
		return "", ErrInvalidWebhookSignature
	}

	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return "", ErrInvalidWebhookSignature
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", ErrInvalidWebhookSignature
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "HS256" {
		return "", ErrInvalidWebhookSignature
	}

	mac := hmac.New(sha256.New, v.apiSecret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[2]), []byte(expectedSig)) {
		return "", ErrInvalidWebhookSignature
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalidWebhookSignature
	}
	var claims webhookJWTClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return "", ErrInvalidWebhookSignature
	}

	if subtle.ConstantTimeCompare([]byte(claims.Iss), []byte(v.apiKey)) != 1 {
		return "", ErrInvalidWebhookSignature
	}

	now := time.Now().Unix()
	if claims.Exp == 0 || now > claims.Exp+webhookClockSkewSeconds {
		return "", ErrInvalidWebhookSignature
	}
	if claims.Nbf > 0 && now < claims.Nbf-webhookClockSkewSeconds {
		return "", ErrInvalidWebhookSignature
	}
	if claims.Sha256 == "" {
		return "", ErrInvalidWebhookSignature
	}

	return claims.Sha256, nil
}

// Verify checks the HS256 JWT in authHeader against rawBody and decodes the verified WebhookEvent.
func (v *HMACWebhookVerifier) Verify(authHeader string, rawBody []byte) (*WebhookEvent, error) {
	expectedClaimDigest, err := v.VerifyHeader(authHeader)
	if err != nil {
		return nil, err
	}

	// LiveKit encodes the raw body SHA-256 digest with standard padded Base64 (44 chars).
	sum := sha256.Sum256(rawBody)
	actualDigest := base64.StdEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(expectedClaimDigest), []byte(actualDigest)) != 1 {
		return nil, ErrInvalidWebhookSignature
	}

	var evt WebhookEvent
	if err := json.Unmarshal(rawBody, &evt); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidWebhookPayload, err)
	}
	if strings.TrimSpace(evt.Event) == "" {
		return nil, ErrInvalidWebhookPayload
	}
	// Guarantee a stable deduplication ID even if a sender omits evt.ID.
	if strings.TrimSpace(evt.ID) == "" {
		evt.ID = "sha256:" + hex.EncodeToString(sum[:])
	}

	return &evt, nil
}

package livekit_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"kizuna/meeting/internal/livekit"
)

func signWebhookJWT(apiKey, apiSecret string, rawBody []byte, expOffset time.Duration, useRawBase64 bool) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	sum := sha256.Sum256(rawBody)
	digest := base64.StdEncoding.EncodeToString(sum[:])
	if useRawBase64 {
		digest = base64.RawStdEncoding.EncodeToString(sum[:])
	}
	now := time.Now()
	claimsBytes, _ := json.Marshal(map[string]any{
		"iss":    apiKey,
		"nbf":    now.Add(-5 * time.Second).Unix(),
		"exp":    now.Add(expOffset).Unix(),
		"sha256": digest,
	})
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	mac := hmac.New(sha256.New, []byte(apiSecret))
	mac.Write([]byte(unsigned))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return unsigned + "." + sig
}

func TestHMACWebhookVerifier_Verify(t *testing.T) {
	const (
		apiKey    = "APItestkey123"
		apiSecret = "super-secret-livekit-key-32-bytes-long!"
	)
	verifier := livekit.NewHMACWebhookVerifier(apiKey, apiSecret)

	// protojson serializes int64 fields as quoted strings
	sampleBody := []byte(`{
		"id": "EV_12345",
		"event": "participant_left",
		"createdAt": "1766700000",
		"room": {
			"sid": "RM_abc",
			"name": "abc-defg-hij",
			"numParticipants": 0,
			"creationTime": "1766699000"
		},
		"participant": {
			"sid": "PA_xyz",
			"identity": "22222222-2222-4222-8222-222222222222",
			"name": "Bob",
			"joinedAt": 1766699100
		},
		"roomEndReason": "ROOM_END_IDLE_TIMEOUT"
	}`)

	t.Run("accepts bare JWT (LiveKit Cloud format) and parses protojson string and numeric int64", func(t *testing.T) {
		jwt := signWebhookJWT(apiKey, apiSecret, sampleBody, 5*time.Minute, false)
		evt, err := verifier.Verify(jwt, sampleBody)
		if err != nil {
			t.Fatalf("unexpected verify error: %v", err)
		}
		if evt.ID != "EV_12345" || evt.Event != "participant_left" {
			t.Errorf("unexpected event identity: %+v", evt)
		}
		if int64(evt.CreatedAt) != 1766700000 {
			t.Errorf("expected createdAt 1766700000, got %d", evt.CreatedAt)
		}
		if evt.Room == nil || evt.Room.Name != "abc-defg-hij" || evt.Room.NumParticipants != 0 || int64(evt.Room.CreationTime) != 1766699000 {
			t.Errorf("unexpected room: %+v", evt.Room)
		}
		if evt.Participant == nil || evt.Participant.Identity != "22222222-2222-4222-8222-222222222222" || int64(evt.Participant.JoinedAt) != 1766699100 {
			t.Errorf("unexpected participant: %+v", evt.Participant)
		}
		if evt.RoomEndReason != "ROOM_END_IDLE_TIMEOUT" {
			t.Errorf("unexpected roomEndReason: %q", evt.RoomEndReason)
		}
	})

	t.Run("accepts optional Bearer prefix defensively", func(t *testing.T) {
		jwt := signWebhookJWT(apiKey, apiSecret, sampleBody, 5*time.Minute, false)
		if _, err := verifier.Verify("Bearer "+jwt, sampleBody); err != nil {
			t.Fatalf("expected optional Bearer prefix to succeed, got %v", err)
		}
	})

	t.Run("rejects tampered body, wrong secret, wrong issuer, expired token, and unpadded sha256", func(t *testing.T) {
		jwt := signWebhookJWT(apiKey, apiSecret, sampleBody, 5*time.Minute, false)
		if _, err := verifier.Verify(jwt, append(sampleBody, ' ')); err == nil {
			t.Error("expected error for tampered body")
		}

		wrongSecret := signWebhookJWT(apiKey, "wrong-secret", sampleBody, 5*time.Minute, false)
		if _, err := verifier.Verify(wrongSecret, sampleBody); err == nil {
			t.Error("expected error for wrong secret")
		}

		wrongIss := signWebhookJWT("APIother", apiSecret, sampleBody, 5*time.Minute, false)
		if _, err := verifier.Verify(wrongIss, sampleBody); err == nil {
			t.Error("expected error for wrong iss")
		}

		expired := signWebhookJWT(apiKey, apiSecret, sampleBody, -2*time.Minute, false)
		if _, err := verifier.Verify(expired, sampleBody); err == nil {
			t.Error("expected error for expired JWT")
		}

		unpadded := signWebhookJWT(apiKey, apiSecret, sampleBody, 5*time.Minute, true)
		if _, err := verifier.Verify(unpadded, sampleBody); err == nil {
			t.Error("expected error for unpadded base64 sha256")
		}
	})
}

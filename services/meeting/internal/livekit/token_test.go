package livekit_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"kizuna/meeting/internal/livekit"
)

func TestTokenSigner_CreateJoinToken(t *testing.T) {
	apiKey := "devkey"
	apiSecret := "secret123456789012345678901234567890"
	ttl := 1 * time.Hour

	signer := livekit.NewTokenSigner(apiKey, apiSecret, ttl)

	ctx := context.Background()

	t.Run("creates valid LiveKit token for attendee", func(t *testing.T) {
		tokenStr, err := signer.CreateJoinToken(ctx, "abc-defg-hij", "user-123", "Alice", false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		parts := strings.Split(tokenStr, ".")
		if len(parts) != 3 {
			t.Fatalf("expected 3 parts in JWT, got %d", len(parts))
		}

		// Verify HMAC signature
		mac := hmac.New(sha256.New, []byte(apiSecret))
		mac.Write([]byte(parts[0] + "." + parts[1]))
		expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		if parts[2] != expectedSig {
			t.Fatalf("invalid HMAC signature: got %s, expected %s", parts[2], expectedSig)
		}

		// Verify claims
		claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Fatalf("failed to decode claims: %v", err)
		}

		var claims struct {
			Iss   string `json:"iss"`
			Sub   string `json:"sub"`
			Name  string `json:"name"`
			Nbf   int64  `json:"nbf"`
			Exp   int64  `json:"exp"`
			Video struct {
				Room           string `json:"room"`
				RoomJoin       bool   `json:"roomJoin"`
				CanPublish     bool   `json:"canPublish"`
				CanSubscribe   bool   `json:"canSubscribe"`
				CanPublishData bool   `json:"canPublishData"`
				RoomAdmin      bool   `json:"roomAdmin"`
			} `json:"video"`
		}

		if err := json.Unmarshal(claimsBytes, &claims); err != nil {
			t.Fatalf("failed to unmarshal claims: %v", err)
		}

		if claims.Iss != apiKey {
			t.Errorf("expected iss %s, got %s", apiKey, claims.Iss)
		}
		if claims.Sub != "user-123" {
			t.Errorf("expected sub user-123, got %s", claims.Sub)
		}
		if claims.Name != "Alice" {
			t.Errorf("expected name Alice, got %s", claims.Name)
		}
		if claims.Video.Room != "abc-defg-hij" {
			t.Errorf("expected room abc-defg-hij, got %s", claims.Video.Room)
		}
		if !claims.Video.RoomJoin || !claims.Video.CanPublish || !claims.Video.CanSubscribe || !claims.Video.CanPublishData {
			t.Errorf("expected video permissions to be true: %+v", claims.Video)
		}
		if claims.Video.RoomAdmin {
			t.Errorf("expected roomAdmin to be false for attendee")
		}
	})

	t.Run("creates valid LiveKit token with full publish sources and server-only roomAdmin=false (ADR 0005)", func(t *testing.T) {
		tokenStr, err := signer.CreateJoinToken(ctx, "abc-defg-hij", "host-999", "Bob Host", true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		parts := strings.Split(tokenStr, ".")
		claimsBytes, _ := base64.RawURLEncoding.DecodeString(parts[1])

		var claims struct {
			Video struct {
				RoomAdmin         bool     `json:"roomAdmin"`
				CanPublish        bool     `json:"canPublish"`
				CanPublishSources []string `json:"canPublishSources"`
			} `json:"video"`
		}
		if err := json.Unmarshal(claimsBytes, &claims); err != nil {
			t.Fatalf("failed to unmarshal claims: %v", err)
		}

		if claims.Video.RoomAdmin {
			t.Errorf("expected roomAdmin to be false on browser join token (ADR 0005)")
		}
		if !claims.Video.CanPublish {
			t.Errorf("expected canPublish to be true")
		}
		if len(claims.Video.CanPublishSources) != 0 {
			t.Errorf("expected empty canPublishSources when screen share allowed, got %v", claims.Video.CanPublishSources)
		}
	})

	t.Run("restricts canPublishSources to lowercase camera and microphone when screen share disallowed", func(t *testing.T) {
		tokenStr, err := signer.CreateJoinToken(ctx, "abc-defg-hij", "user-123", "Alice", false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		parts := strings.Split(tokenStr, ".")
		claimsBytes, _ := base64.RawURLEncoding.DecodeString(parts[1])

		var claims struct {
			Video struct {
				RoomAdmin         bool     `json:"roomAdmin"`
				CanPublish        bool     `json:"canPublish"`
				CanPublishSources []string `json:"canPublishSources"`
			} `json:"video"`
		}
		if err := json.Unmarshal(claimsBytes, &claims); err != nil {
			t.Fatalf("failed to unmarshal claims: %v", err)
		}

		if claims.Video.RoomAdmin {
			t.Errorf("expected roomAdmin to be false")
		}
		if !claims.Video.CanPublish {
			t.Errorf("expected canPublish to remain true")
		}
		if len(claims.Video.CanPublishSources) != 2 || claims.Video.CanPublishSources[0] != "camera" || claims.Video.CanPublishSources[1] != "microphone" {
			t.Errorf("expected canPublishSources [camera microphone], got %v", claims.Video.CanPublishSources)
		}
	})

	t.Run("rejects missing room or identity", func(t *testing.T) {
		_, err := signer.CreateJoinToken(ctx, "", "user-123", "Alice", false)
		if err == nil {
			t.Error("expected error for empty room, got nil")
		}

		_, err = signer.CreateJoinToken(ctx, "abc-defg-hij", "", "Alice", false)
		if err == nil {
			t.Error("expected error for empty identity, got nil")
		}
	})
}

func TestTokenSigner_CreateServerToken(t *testing.T) {
	apiKey := "devkey"
	apiSecret := "secret123456789012345678901234567890"
	signer := livekit.NewTokenSigner(apiKey, apiSecret, 1*time.Hour)

	tokenStr, err := signer.CreateServerToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 JWT parts, got %d", len(parts))
	}

	mac := hmac.New(sha256.New, []byte(apiSecret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if parts[2] != expectedSig {
		t.Fatalf("invalid HMAC signature")
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("failed to decode claims: %v", err)
	}

	var claims struct {
		Iss   string `json:"iss"`
		Sub   string `json:"sub"`
		Nbf   int64  `json:"nbf"`
		Exp   int64  `json:"exp"`
		Video struct {
			RoomCreate bool `json:"roomCreate"`
			RoomJoin   bool `json:"roomJoin"`
		} `json:"video"`
	}
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		t.Fatalf("failed to unmarshal claims: %v", err)
	}

	if claims.Iss != apiKey {
		t.Errorf("expected iss %s, got %s", apiKey, claims.Iss)
	}
	if claims.Sub != "" {
		t.Errorf("expected empty sub for server token, got %s", claims.Sub)
	}
	if !claims.Video.RoomCreate {
		t.Errorf("expected video.roomCreate to be true")
	}
	if claims.Video.RoomJoin {
		t.Errorf("expected video.roomJoin to be false for server token")
	}
	if claims.Exp-claims.Nbf > int64((10 * time.Minute).Seconds()) {
		t.Errorf("expected short server token TTL, got %ds", claims.Exp-claims.Nbf)
	}
}

func TestTokenSigner_CreateRoomAdminToken(t *testing.T) {
	apiKey := "devkey"
	apiSecret := "secret123456789012345678901234567890"
	signer := livekit.NewTokenSigner(apiKey, apiSecret, 1*time.Hour)

	t.Run("mints room-scoped roomAdmin token", func(t *testing.T) {
		tokenStr, err := signer.CreateRoomAdminToken(context.Background(), "abc-defg-hij")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		parts := strings.Split(tokenStr, ".")
		if len(parts) != 3 {
			t.Fatalf("expected 3 JWT parts, got %d", len(parts))
		}

		claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Fatalf("failed to decode claims: %v", err)
		}

		var claims struct {
			Iss   string `json:"iss"`
			Sub   string `json:"sub"`
			Video struct {
				Room       string `json:"room"`
				RoomAdmin  bool   `json:"roomAdmin"`
				RoomCreate bool   `json:"roomCreate"`
				RoomJoin   bool   `json:"roomJoin"`
			} `json:"video"`
		}
		if err := json.Unmarshal(claimsBytes, &claims); err != nil {
			t.Fatalf("failed to unmarshal claims: %v", err)
		}

		if claims.Iss != apiKey {
			t.Errorf("expected iss %s, got %s", apiKey, claims.Iss)
		}
		if claims.Sub != "" {
			t.Errorf("expected empty sub, got %s", claims.Sub)
		}
		if claims.Video.Room != "abc-defg-hij" || !claims.Video.RoomAdmin {
			t.Errorf("expected roomAdmin=true for room abc-defg-hij, got %+v", claims.Video)
		}
		if claims.Video.RoomJoin {
			t.Errorf("expected roomJoin=false for server token")
		}
	})

	t.Run("rejects empty room name", func(t *testing.T) {
		if _, err := signer.CreateRoomAdminToken(context.Background(), ""); err == nil {
			t.Fatal("expected error for empty room")
		}
	})
}

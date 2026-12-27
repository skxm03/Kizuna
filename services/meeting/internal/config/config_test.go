package config_test

import (
	"testing"
	"time"

	"kizuna/meeting/internal/config"
)

func TestConfig_Validate_LiveKit(t *testing.T) {
	base := func(env string) *config.Config {
		return &config.Config{
			Env:                  env,
			Port:                 "8081",
			PostgresHost:         "localhost",
			PostgresPass:         "strong-prod-postgres-pass",
			PostgresDB:           "kizuna",
			RedisHost:            "localhost",
			RedisPort:            "6379",
			RedisPassword:        "strong-prod-redis-pass",
			LiveKitURL:           "wss://kizuna.livekit.cloud",
			LiveKitAPIKey:        "APIabc123",
			LiveKitSecret:        "real-secret-value-at-least-32-chars",
			JWTSecret:            "real-prod-jwt-secret-at-least-32-bytes!",
			EmptyRoomGracePeriod: 5 * time.Minute,
			ScheduledMeetingTTL:  24 * time.Hour,
			SweeperInterval:      30 * time.Second,
		}
	}

	t.Run("allows valid LiveKit config in production", func(t *testing.T) {
		if err := base("production").Validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("rejects placeholder LiveKit credentials in production", func(t *testing.T) {
		cfg := base("production")
		cfg.LiveKitURL = "wss://livekit.kizuna.local"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for placeholder LIVEKIT_URL in production")
		}

		cfg = base("production")
		cfg.LiveKitAPIKey = "devkey"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for placeholder LIVEKIT_API_KEY in production")
		}

		cfg = base("production")
		cfg.LiveKitSecret = ""
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for empty LIVEKIT_API_SECRET in production")
		}

		cfg = base("production")
		cfg.LiveKitURL = "kizuna.livekit.cloud"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for LIVEKIT_URL missing scheme in production")
		}

		cfg = base("production")
		cfg.JWTSecret = "dev-insecure-jwt-secret-replace-in-production-32-bytes"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for default JWT_SECRET in production")
		}

		cfg = base("production")
		cfg.JWTSecret = "too-short"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for short JWT_SECRET in production")
		}

		cfg = base("production")
		cfg.RedisHost = ""
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for empty REDIS_HOST in production")
		}

		cfg = base("production")
		cfg.RedisPassword = ""
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for empty REDIS_PASSWORD in production")
		}

		cfg = base("production")
		cfg.PostgresPass = "change_me"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for default POSTGRES_PASSWORD in production")
		}

		cfg = base("production")
		cfg.LiveKitURL = "ws://kizuna.livekit.cloud"
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for plaintext ws:// LIVEKIT_URL in production")
		}

		cfg = base("production")
		cfg.EmptyRoomGracePeriod = 0
		if err := cfg.Validate(); err == nil {
			t.Error("expected error for non-positive EmptyRoomGracePeriod")
		}
	})

	t.Run("allows dev defaults in development", func(t *testing.T) {
		cfg := base("development")
		cfg.LiveKitURL = "wss://livekit.kizuna.local"
		cfg.LiveKitAPIKey = "devkey"
		cfg.LiveKitSecret = "secret123456789012345678901234567890"
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected dev defaults to pass in development, got %v", err)
		}
	})
}

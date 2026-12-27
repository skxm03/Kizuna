package config_test

import (
	"testing"

	"kizuna/realtime/internal/config"
)

func TestConfig_Validate(t *testing.T) {
	base := func(env string) *config.Config {
		return &config.Config{
			Env:           env,
			Port:          "8082",
			RedisHost:     "localhost",
			RedisPort:     "6379",
			RedisPassword: "strong-redis-password",
			JWTSecret:     "real-prod-jwt-secret-at-least-32-bytes!",
			AllowedOrigin: "https://kizuna.example.com",
		}
	}

	if err := base("production").Validate(); err != nil {
		t.Fatalf("expected valid prod config, got %v", err)
	}

	cfg := base("production")
	cfg.JWTSecret = "dev-insecure-jwt-secret-replace-in-production-32-bytes"
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for default JWT_SECRET in production")
	}

	cfg = base("production")
	cfg.JWTSecret = "short"
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for short JWT_SECRET in production")
	}

	cfg = base("production")
	cfg.AllowedOrigin = ""
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for empty ALLOWED_ORIGIN in production")
	}

	cfg = base("production")
	cfg.AllowedOrigin = "http://localhost:5173"
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for default localhost ALLOWED_ORIGIN in production")
	}

	cfg = base("production")
	cfg.RedisPassword = ""
	if err := cfg.Validate(); err == nil {
		t.Error("expected error for empty REDIS_PASSWORD in production")
	}

	cfg = base("development")
	cfg.JWTSecret = "dev-insecure-jwt-secret-replace-in-production-32-bytes"
	cfg.AllowedOrigin = "http://localhost:5173"
	cfg.RedisPassword = ""
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected dev defaults to pass in development, got %v", err)
	}
}

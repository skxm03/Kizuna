package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// Config represents the Meeting service runtime configuration.
type Config struct {
	Env           string
	Port          string
	PostgresHost  string
	PostgresPort  string
	PostgresUser  string
	PostgresPass  string
	PostgresDB    string
	PostgresSSL   string
	LiveKitURL    string
	LiveKitAPIKey string
	LiveKitSecret string
	JWTSecret     string
}

const (
	defaultLiveKitURL    = "wss://livekit.kizuna.local"
	defaultLiveKitAPIKey = "devkey"
	defaultLiveKitSecret = "secret123456789012345678901234567890"
	defaultJWTSecret     = "dev-insecure-jwt-secret-replace-in-production-32-bytes"
)

// Load reads meeting service configuration from environment variables.
func Load() (*Config, error) {
	cfg := &Config{
		Env:           getEnv("APP_ENV", "development"),
		Port:          getEnv("MEETING_PORT", "8081"),
		PostgresHost:  getEnv("POSTGRES_HOST", "localhost"),
		PostgresPort:  getEnv("POSTGRES_PORT", "5432"),
		PostgresUser:  getEnv("POSTGRES_USER", "kizuna"),
		PostgresPass:  getEnv("POSTGRES_PASSWORD", "change_me"),
		PostgresDB:    getEnv("POSTGRES_DB", "kizuna"),
		PostgresSSL:   getEnv("POSTGRES_SSLMODE", "disable"),
		LiveKitURL:    getEnv("LIVEKIT_URL", defaultLiveKitURL),
		LiveKitAPIKey: getEnv("LIVEKIT_API_KEY", defaultLiveKitAPIKey),
		LiveKitSecret: getEnv("LIVEKIT_API_SECRET", defaultLiveKitSecret),
		JWTSecret:     getEnv("JWT_SECRET", defaultJWTSecret),
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return cfg, nil
}

// UsingPlaceholderLiveKit returns true if any LiveKit credential is unset or uses dev placeholders.
func (c *Config) UsingPlaceholderLiveKit() bool {
	return c.LiveKitURL == "" || c.LiveKitURL == defaultLiveKitURL ||
		c.LiveKitAPIKey == "" || c.LiveKitAPIKey == defaultLiveKitAPIKey ||
		c.LiveKitSecret == "" || c.LiveKitSecret == defaultLiveKitSecret
}

// Validate verifies required configuration values.
func (c *Config) Validate() error {
	portNum, err := strconv.Atoi(c.Port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return fmt.Errorf("invalid MEETING_PORT: %s", c.Port)
	}

	if c.PostgresHost == "" {
		return fmt.Errorf("POSTGRES_HOST must not be empty")
	}

	if c.PostgresDB == "" {
		return fmt.Errorf("POSTGRES_DB must not be empty")
	}

	if c.Env != "development" {
		if c.UsingPlaceholderLiveKit() {
			return fmt.Errorf("LIVEKIT_URL, LIVEKIT_API_KEY, and LIVEKIT_API_SECRET must be configured outside development")
		}
		if !strings.HasPrefix(c.LiveKitURL, "wss://") && !strings.HasPrefix(c.LiveKitURL, "ws://") && !strings.HasPrefix(c.LiveKitURL, "https://") {
			return fmt.Errorf("LIVEKIT_URL must use wss://, ws://, or https:// scheme")
		}
		if c.JWTSecret == "" || c.JWTSecret == defaultJWTSecret || len(c.JWTSecret) < 32 {
			return fmt.Errorf("JWT_SECRET must be at least 32 bytes and non-default outside development")
		}
	}

	return nil
}

// DSN returns the PostgreSQL connection string.
func (c *Config) DSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s/%s?sslmode=%s",
		c.PostgresUser,
		c.PostgresPass,
		net.JoinHostPort(c.PostgresHost, c.PostgresPort),
		c.PostgresDB,
		c.PostgresSSL,
	)
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

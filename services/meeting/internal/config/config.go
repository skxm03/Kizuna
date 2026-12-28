package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config represents the Meeting service runtime configuration.
type Config struct {
	Env                  string
	Port                 string
	PostgresHost         string
	PostgresPort         string
	PostgresUser         string
	PostgresPass         string
	PostgresDB           string
	PostgresSSL          string
	RedisHost            string
	RedisPort            string
	RedisPassword        string
	LiveKitURL           string
	LiveKitAPIKey        string
	LiveKitSecret        string
	JWTSecret            string
	EmptyRoomGracePeriod time.Duration
	ScheduledMeetingTTL  time.Duration
	SweeperInterval      time.Duration
}

const (
	defaultLiveKitURL    = "wss://livekit.kizuna.local"
	defaultLiveKitAPIKey = "devkey"
	defaultLiveKitSecret = "secret123456789012345678901234567890"
	defaultJWTSecret     = "dev-insecure-jwt-secret-replace-in-production-32-bytes"
)

// Load reads meeting service configuration from environment variables.
func Load() (*Config, error) {
	gracePeriod, err := getDurationEnv("EMPTY_ROOM_GRACE_PERIOD", 5*time.Minute)
	if err != nil {
		return nil, err
	}
	scheduledTTL, err := getDurationEnv("SCHEDULED_MEETING_TTL", 24*time.Hour)
	if err != nil {
		return nil, err
	}
	sweeperInterval, err := getDurationEnv("SWEEPER_INTERVAL", 30*time.Second)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Env:                  getEnv("APP_ENV", "development"),
		Port:                 getEnv("MEETING_PORT", "8081"),
		PostgresHost:         getEnv("POSTGRES_HOST", "localhost"),
		PostgresPort:         getEnv("POSTGRES_PORT", "5432"),
		PostgresUser:         getEnv("POSTGRES_USER", "kizuna"),
		PostgresPass:         getEnv("POSTGRES_PASSWORD", "change_me"),
		PostgresDB:           getEnv("POSTGRES_DB", "kizuna"),
		PostgresSSL:          getEnv("POSTGRES_SSLMODE", "disable"),
		RedisHost:            getEnv("REDIS_HOST", "localhost"),
		RedisPort:            getEnv("REDIS_PORT", "6379"),
		RedisPassword:        getEnv("REDIS_PASSWORD", ""),
		LiveKitURL:           getEnv("LIVEKIT_URL", defaultLiveKitURL),
		LiveKitAPIKey:        getEnv("LIVEKIT_API_KEY", defaultLiveKitAPIKey),
		LiveKitSecret:        getEnv("LIVEKIT_API_SECRET", defaultLiveKitSecret),
		JWTSecret:            getEnv("JWT_SECRET", defaultJWTSecret),
		EmptyRoomGracePeriod: gracePeriod,
		ScheduledMeetingTTL:  scheduledTTL,
		SweeperInterval:      sweeperInterval,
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

	if c.EmptyRoomGracePeriod <= 0 {
		return fmt.Errorf("EMPTY_ROOM_GRACE_PERIOD must be positive")
	}
	if c.ScheduledMeetingTTL <= 0 {
		return fmt.Errorf("SCHEDULED_MEETING_TTL must be positive")
	}
	if c.SweeperInterval <= 0 {
		return fmt.Errorf("SWEEPER_INTERVAL must be positive")
	}

	if c.Env != "development" {
		if c.PostgresPass == "" || c.PostgresPass == "change_me" {
			return fmt.Errorf("POSTGRES_PASSWORD must be non-default outside development")
		}
		if c.RedisHost == "" {
			return fmt.Errorf("REDIS_HOST must not be empty outside development")
		}
		if c.RedisPassword == "" {
			return fmt.Errorf("REDIS_PASSWORD must not be empty outside development")
		}
		if c.UsingPlaceholderLiveKit() {
			return fmt.Errorf("LIVEKIT_URL, LIVEKIT_API_KEY, and LIVEKIT_API_SECRET must be configured outside development")
		}
		if !strings.HasPrefix(c.LiveKitURL, "wss://") && !strings.HasPrefix(c.LiveKitURL, "https://") {
			return fmt.Errorf("LIVEKIT_URL must use wss:// or https:// scheme outside development")
		}
		if c.JWTSecret == "" || c.JWTSecret == defaultJWTSecret || len(c.JWTSecret) < 32 {
			return fmt.Errorf("JWT_SECRET must be at least 32 bytes and non-default outside development")
		}
	}

	return nil
}

// DSN returns the PostgreSQL connection string with properly escaped credentials.
func (c *Config) DSN() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.PostgresUser, c.PostgresPass),
		Host:   net.JoinHostPort(c.PostgresHost, c.PostgresPort),
		Path:   "/" + c.PostgresDB,
	}
	q := u.Query()
	if c.PostgresSSL != "" {
		q.Set("sslmode", c.PostgresSSL)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// RedisAddr returns the host:port address for Redis.
func (c *Config) RedisAddr() string {
	port := c.RedisPort
	if port == "" {
		port = "6379"
	}
	return net.JoinHostPort(c.RedisHost, port)
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

func getDurationEnv(key string, defaultVal time.Duration) (time.Duration, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return defaultVal, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid duration for %s: %w", key, err)
	}
	return d, nil
}

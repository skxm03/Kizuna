package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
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
		LiveKitURL:    getEnv("LIVEKIT_URL", "wss://livekit.kizuna.local"),
		LiveKitAPIKey: getEnv("LIVEKIT_API_KEY", "devkey"),
		LiveKitSecret: getEnv("LIVEKIT_API_SECRET", "secret123456789012345678901234567890"),
		JWTSecret:     getEnv("JWT_SECRET", "dev-insecure-jwt-secret-replace-in-production-32-bytes"),
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return cfg, nil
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

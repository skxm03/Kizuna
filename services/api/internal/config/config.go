package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
)

// Config represents the API service runtime configuration.
type Config struct {
	Env                string
	Port               string
	PostgresHost       string
	PostgresPort       string
	PostgresUser       string
	PostgresPass       string
	PostgresDB         string
	PostgresSSL        string
	JWTSecret          string
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURI  string
	AllowedOrigin      string
	FrontendURL        string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (*Config, error) {
	cfg := &Config{
		Env:                getEnv("APP_ENV", "development"),
		Port:               getEnv("API_PORT", "8080"),
		PostgresHost:       getEnv("POSTGRES_HOST", "localhost"),
		PostgresPort:       getEnv("POSTGRES_PORT", "5432"),
		PostgresUser:       getEnv("POSTGRES_USER", "kizuna"),
		PostgresPass:       getEnv("POSTGRES_PASSWORD", "change_me"),
		PostgresDB:         getEnv("POSTGRES_DB", "kizuna"),
		PostgresSSL:        getEnv("POSTGRES_SSLMODE", "disable"),
		JWTSecret:          getEnv("JWT_SECRET", "dev-insecure-jwt-secret-replace-in-production-32-bytes"),
		GoogleClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),
		GoogleRedirectURI:  getEnv("GOOGLE_REDIRECT_URI", "http://localhost:8080/api/v1/auth/google/callback"),
		AllowedOrigin:      getEnv("ALLOWED_ORIGIN", "http://localhost:5173"),
		FrontendURL:        getEnv("FRONTEND_URL", "http://localhost:5173"),
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return cfg, nil
}

// Validate checks that required configuration values are valid.
func (c *Config) Validate() error {
	portNum, err := strconv.Atoi(c.Port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return fmt.Errorf("invalid API_PORT: %s", c.Port)
	}

	if c.PostgresHost == "" {
		return fmt.Errorf("POSTGRES_HOST must not be empty")
	}

	if c.PostgresDB == "" {
		return fmt.Errorf("POSTGRES_DB must not be empty")
	}

	if c.Env == "production" {
		if c.JWTSecret == "" || c.JWTSecret == "dev-insecure-jwt-secret-replace-in-production-32-bytes" {
			return fmt.Errorf("JWT_SECRET must be set to a secure secret in production")
		}
		if c.GoogleClientID == "" {
			return fmt.Errorf("GOOGLE_CLIENT_ID must be set in production")
		}
		if c.GoogleClientSecret == "" {
			return fmt.Errorf("GOOGLE_CLIENT_SECRET must be set in production")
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


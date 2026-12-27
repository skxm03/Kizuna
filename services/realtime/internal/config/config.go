package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
)

const (
	defaultJWTSecret     = "dev-insecure-jwt-secret-replace-in-production-32-bytes"
	defaultAllowedOrigin = "http://localhost:5173"
)

// Config represents the Realtime service runtime configuration.
type Config struct {
	Env           string
	Port          string
	RedisHost     string
	RedisPort     string
	RedisPassword string
	JWTSecret     string
	AllowedOrigin string
}

// Load reads realtime service configuration from environment variables.
func Load() (*Config, error) {
	cfg := &Config{
		Env:           getEnv("APP_ENV", "development"),
		Port:          getEnv("REALTIME_PORT", "8082"),
		RedisHost:     getEnv("REDIS_HOST", "localhost"),
		RedisPort:     getEnv("REDIS_PORT", "6379"),
		RedisPassword: getEnv("REDIS_PASSWORD", ""),
		JWTSecret:     getEnv("JWT_SECRET", defaultJWTSecret),
		AllowedOrigin: getEnv("ALLOWED_ORIGIN", defaultAllowedOrigin),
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
		return fmt.Errorf("invalid REALTIME_PORT: %s", c.Port)
	}

	if c.RedisHost == "" {
		return fmt.Errorf("REDIS_HOST must not be empty")
	}

	if c.Env != "development" {
		if c.JWTSecret == "" || c.JWTSecret == defaultJWTSecret || len(c.JWTSecret) < 32 {
			return fmt.Errorf("JWT_SECRET must be at least 32 bytes and non-default outside development")
		}
		if c.AllowedOrigin == "" || c.AllowedOrigin == defaultAllowedOrigin {
			return fmt.Errorf("ALLOWED_ORIGIN must be configured to a non-default origin outside development")
		}
		if c.RedisPassword == "" {
			return fmt.Errorf("REDIS_PASSWORD must be configured outside development")
		}
	}

	return nil
}

// RedisAddr returns the formatted host:port string for Redis.
func (c *Config) RedisAddr() string {
	return net.JoinHostPort(c.RedisHost, c.RedisPort)
}

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

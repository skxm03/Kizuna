package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
)

// Config represents the Realtime service runtime configuration.
type Config struct {
	Env           string
	Port          string
	RedisHost     string
	RedisPort     string
	RedisPassword string
}

// Load reads realtime service configuration from environment variables.
func Load() (*Config, error) {
	cfg := &Config{
		Env:           getEnv("APP_ENV", "development"),
		Port:          getEnv("REALTIME_PORT", "8082"),
		RedisHost:     getEnv("REDIS_HOST", "localhost"),
		RedisPort:     getEnv("REDIS_PORT", "6379"),
		RedisPassword: getEnv("REDIS_PASSWORD", ""),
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


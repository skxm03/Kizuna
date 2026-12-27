package config

import (
	"fmt"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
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
	MeetingServiceURL  string
	SMTPHost           string
	SMTPPort           string
	SMTPUsername       string
	SMTPPassword       string
	SMTPFrom           string
	SMTPTLSMode        string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (*Config, error) {
	env := getEnv("APP_ENV", "development")
	defaultTLSMode := "none"
	if env != "development" {
		defaultTLSMode = "starttls"
	}

	cfg := &Config{
		Env:                env,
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
		MeetingServiceURL:  getEnv("MEETING_SERVICE_URL", "http://localhost:8081"),
		SMTPHost:           getEnv("SMTP_HOST", ""),
		SMTPPort:           getEnv("SMTP_PORT", "1025"),
		SMTPUsername:       getEnv("SMTP_USERNAME", ""),
		SMTPPassword:       getEnv("SMTP_PASSWORD", ""),
		SMTPFrom:           getEnv("SMTP_FROM", "Kizuna <no-reply@kizuna.local>"),
		SMTPTLSMode:        strings.ToLower(getEnv("SMTP_TLS_MODE", defaultTLSMode)),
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

	if c.SMTPHost != "" {
		if c.SMTPPort == "" {
			return fmt.Errorf("SMTP_PORT must not be empty when SMTP_HOST is set")
		}
		if p, err := strconv.Atoi(c.SMTPPort); err != nil || p < 1 || p > 65535 {
			return fmt.Errorf("invalid SMTP_PORT: %s", c.SMTPPort)
		}
		if _, err := mail.ParseAddress(strings.TrimSpace(c.SMTPFrom)); err != nil {
			return fmt.Errorf("invalid SMTP_FROM: %w", err)
		}
		mode := strings.ToLower(strings.TrimSpace(c.SMTPTLSMode))
		if mode == "" {
			mode = "starttls"
		}
		if mode != "none" && mode != "starttls" && mode != "tls" {
			return fmt.Errorf("invalid SMTP_TLS_MODE: %s", c.SMTPTLSMode)
		}
		isLocal := c.SMTPHost == "localhost" || c.SMTPHost == "127.0.0.1" || c.SMTPHost == "::1"
		if c.SMTPUsername != "" && mode == "none" && !isLocal {
			return fmt.Errorf("SMTP_TLS_MODE=none is not allowed with SMTP credentials on non-localhost host")
		}
		if c.Env == "production" && mode == "none" {
			return fmt.Errorf("SMTP_TLS_MODE=none is not allowed in production")
		}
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
		if c.SMTPHost == "" {
			return fmt.Errorf("SMTP_HOST must be set in production")
		}
		if strings.Contains(c.FrontendURL, "localhost") || strings.Contains(c.FrontendURL, "127.0.0.1") {
			return fmt.Errorf("FRONTEND_URL must not point to localhost in production")
		}
		if strings.Contains(c.MeetingServiceURL, "localhost") || strings.Contains(c.MeetingServiceURL, "127.0.0.1") {
			return fmt.Errorf("MEETING_SERVICE_URL must not point to localhost in production")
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

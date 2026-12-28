package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config represents the API service runtime configuration.
type Config struct {
	Env               string
	Port              string
	PostgresHost      string
	PostgresPort      string
	PostgresUser      string
	PostgresPass      string
	PostgresDB        string
	PostgresSSL       string
	JWTSecret         string
	KaelIssuer        string
	KaelClientID      string
	KaelClientSecret  string
	KaelRedirectURI   string
	AllowedOrigin     string
	FrontendURL       string
	MeetingServiceURL string
	TrustProxy        bool
	SMTPHost          string
	SMTPPort          string
	SMTPUsername      string
	SMTPPassword      string
	SMTPFrom          string
	SMTPTLSMode       string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() (*Config, error) {
	env := getEnv("APP_ENV", "development")
	defaultTLSMode := "none"
	if env != "development" {
		defaultTLSMode = "starttls"
	}

	cfg := &Config{
		Env:               env,
		Port:              getEnv("API_PORT", "8080"),
		PostgresHost:      getEnv("POSTGRES_HOST", "localhost"),
		PostgresPort:      getEnv("POSTGRES_PORT", "5432"),
		PostgresUser:      getEnv("POSTGRES_USER", "kizuna"),
		PostgresPass:      getEnv("POSTGRES_PASSWORD", "change_me"),
		PostgresDB:        getEnv("POSTGRES_DB", "kizuna"),
		PostgresSSL:       getEnv("POSTGRES_SSLMODE", "disable"),
		JWTSecret:         getEnv("JWT_SECRET", "dev-insecure-jwt-secret-replace-in-production-32-bytes"),
		KaelIssuer:        getEnv("KAEL_ISSUER", "https://api.kael.devclubxnst.com"),
		KaelClientID:      getEnv("KAEL_CLIENT_ID", ""),
		KaelClientSecret:  getEnv("KAEL_CLIENT_SECRET", ""),
		KaelRedirectURI:   getEnv("KAEL_REDIRECT_URI", "http://localhost:8080/api/v1/auth/callback"),
		AllowedOrigin:     getEnv("ALLOWED_ORIGIN", "http://localhost:5173"),
		FrontendURL:       getEnv("FRONTEND_URL", "http://localhost:5173"),
		MeetingServiceURL: getEnv("MEETING_SERVICE_URL", "http://localhost:8081"),
		TrustProxy:        strings.EqualFold(getEnv("TRUST_PROXY", "false"), "true"),
		SMTPHost:          getEnv("SMTP_HOST", ""),
		SMTPPort:          getEnv("SMTP_PORT", "1025"),
		SMTPUsername:      getEnv("SMTP_USERNAME", ""),
		SMTPPassword:      getEnv("SMTP_PASSWORD", ""),
		SMTPFrom:          getEnv("SMTP_FROM", "Kizuna <no-reply@kizuna.local>"),
		SMTPTLSMode:       strings.ToLower(getEnv("SMTP_TLS_MODE", defaultTLSMode)),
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
		if c.Env != "development" && mode == "none" {
			return fmt.Errorf("SMTP_TLS_MODE=none is not allowed outside development")
		}
	}

	if c.Env != "development" {
		if c.PostgresPass == "" || c.PostgresPass == "change_me" {
			return fmt.Errorf("POSTGRES_PASSWORD must be non-default outside development")
		}
		if c.JWTSecret == "" || c.JWTSecret == "dev-insecure-jwt-secret-replace-in-production-32-bytes" || len(c.JWTSecret) < 32 {
			return fmt.Errorf("JWT_SECRET must be at least 32 bytes and non-default outside development")
		}
		if c.KaelClientID == "" {
			return fmt.Errorf("KAEL_CLIENT_ID must be set outside development")
		}
		if c.KaelClientSecret == "" {
			return fmt.Errorf("KAEL_CLIENT_SECRET must be set outside development")
		}
		if c.KaelRedirectURI == "" || strings.Contains(c.KaelRedirectURI, "localhost") || strings.Contains(c.KaelRedirectURI, "127.0.0.1") {
			return fmt.Errorf("KAEL_REDIRECT_URI must not point to localhost outside development")
		}
		if c.SMTPHost == "" {
			return fmt.Errorf("SMTP_HOST must be set outside development")
		}
		if c.AllowedOrigin == "" || strings.Contains(c.AllowedOrigin, "localhost") || strings.Contains(c.AllowedOrigin, "127.0.0.1") {
			return fmt.Errorf("ALLOWED_ORIGIN must not point to localhost outside development")
		}
		if strings.Contains(c.FrontendURL, "localhost") || strings.Contains(c.FrontendURL, "127.0.0.1") {
			return fmt.Errorf("FRONTEND_URL must not point to localhost outside development")
		}
		if strings.Contains(c.MeetingServiceURL, "localhost") || strings.Contains(c.MeetingServiceURL, "127.0.0.1") {
			return fmt.Errorf("MEETING_SERVICE_URL must not point to localhost outside development")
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

func getEnv(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

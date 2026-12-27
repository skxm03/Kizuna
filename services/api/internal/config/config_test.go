package config_test

import (
	"testing"

	"kizuna/api/internal/config"
)

func TestConfig_ValidateProduction(t *testing.T) {
	cfg := &config.Config{
		Env:                "production",
		Port:               "8080",
		PostgresHost:       "postgres",
		PostgresDB:         "kizuna",
		JWTSecret:          "dev-insecure-jwt-secret-replace-in-production-32-bytes", // insecure!
		GoogleClientID:     "client-id",
		GoogleClientSecret: "client-secret",
		FrontendURL:        "https://kizuna.app",
		MeetingServiceURL:  "http://meeting:8081",
		SMTPHost:           "smtp.provider.com",
		SMTPPort:           "587",
		SMTPFrom:           "Kizuna <no-reply@kizuna.app>",
		SMTPTLSMode:        "starttls",
	}

	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error validating insecure JWT_SECRET in production, got nil")
	}

	cfg.JWTSecret = "strong-production-secret-random-32-bytes-long"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid config to pass, got: %v", err)
	}

	// Reject plaintext SMTP auth on non-localhost host
	cfg.SMTPHost = "smtp.provider.com"
	cfg.SMTPPort = "587"
	cfg.SMTPUsername = "apikey"
	cfg.SMTPPassword = "secret"
	cfg.SMTPFrom = "Kizuna <no-reply@kizuna.app>"
	cfg.SMTPTLSMode = "none"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error when SMTP credentials use TLSMode none on non-localhost host")
	}

	cfg.SMTPTLSMode = "starttls"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid STARTTLS SMTP config to pass, got: %v", err)
	}
}

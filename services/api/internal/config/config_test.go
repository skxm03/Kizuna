package config_test

import (
	"testing"

	"kizuna/api/internal/config"
)

func TestConfig_ValidateProduction(t *testing.T) {
	cfg := &config.Config{
		Env:               "production",
		Port:              "8080",
		PostgresHost:      "postgres",
		PostgresPort:      "5432",
		PostgresUser:      "kizuna",
		PostgresPass:      "s3cr@t:p/w#1%",
		PostgresDB:        "kizuna",
		PostgresSSL:       "require",
		JWTSecret:         "dev-insecure-jwt-secret-replace-in-production-32-bytes", // insecure!
		KaelIssuer:        "https://api.kael.devclubxnst.com",
		KaelClientID:      "kael_client_id",
		KaelClientSecret:  "kaelsec_client_secret",
		KaelRedirectURI:   "https://kizuna.app/api/v1/auth/callback",
		AllowedOrigin:     "https://kizuna.app",
		FrontendURL:       "https://kizuna.app",
		MeetingServiceURL: "http://meeting:8081",
		SMTPHost:          "smtp.provider.com",
		SMTPPort:          "587",
		SMTPFrom:          "Kizuna <no-reply@kizuna.app>",
		SMTPTLSMode:       "starttls",
	}

	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error validating insecure JWT_SECRET in production, got nil")
	}

	cfg.JWTSecret = "strong-production-secret-random-32-bytes-long"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid config to pass, got: %v", err)
	}

	// Ensure special characters in Postgres password are URL-escaped in DSN.
	dsn := cfg.DSN()
	if dsn != "postgres://kizuna:s3cr%40t%3Ap%2Fw%231%25@postgres:5432/kizuna?sslmode=require" {
		t.Fatalf("unexpected escaped DSN: %s", dsn)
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

package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/skxm03/kizuna/services/api/internal/auth"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestGeneratePKCE(t *testing.T) {
	verifier, challenge, err := auth.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE unexpected error: %v", err)
	}

	if len(verifier) < 43 || len(verifier) > 128 {
		t.Errorf("verifier length should be between 43 and 128, got %d", len(verifier))
	}

	if len(challenge) == 0 {
		t.Error("challenge should not be empty")
	}

	expectedChallenge := auth.ComputeS256Challenge(verifier)
	if challenge != expectedChallenge {
		t.Errorf("expected challenge %s, got %s", expectedChallenge, challenge)
	}
}

func TestGoogleClient_AuthURL(t *testing.T) {
	client := auth.NewGoogleClient(auth.GoogleConfig{
		ClientID:     "my-client-id",
		ClientSecret: "my-client-secret",
		RedirectURI:  "http://localhost:8080/api/v1/auth/google/callback",
	})

	state := "random-state-123"
	challenge := "s256-challenge-xyz"
	authURL := client.AuthURL(state, challenge)

	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("failed to parse generated auth URL: %v", err)
	}

	query := parsed.Query()
	if query.Get("client_id") != "my-client-id" {
		t.Errorf("expected client_id 'my-client-id', got %s", query.Get("client_id"))
	}
	if query.Get("state") != state {
		t.Errorf("expected state '%s', got %s", state, query.Get("state"))
	}
	if query.Get("code_challenge") != challenge {
		t.Errorf("expected challenge '%s', got %s", challenge, query.Get("code_challenge"))
	}
	if query.Get("code_challenge_method") != "S256" {
		t.Errorf("expected code_challenge_method 'S256', got %s", query.Get("code_challenge_method"))
	}
}

func TestGoogleClient_ExchangeAndFetchUser(t *testing.T) {
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/token":
			if req.Method != http.MethodPost {
				return &http.Response{StatusCode: http.StatusMethodNotAllowed, Body: io.NopCloser(bytes.NewBufferString(""))}, nil
			}
			_ = req.ParseForm()
			if req.Form.Get("code_verifier") != "test-verifier" {
				return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(bytes.NewBufferString("bad verifier"))}, nil
			}
			data, _ := json.Marshal(map[string]any{
				"access_token": "google-access-token-123",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(data)),
			}, nil
		case "/userinfo":
			authHeader := req.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(bytes.NewBufferString(""))}, nil
			}
			data, _ := json.Marshal(auth.GoogleUser{
				ID:            "google-sub-456",
				Email:         "student@club.org",
				EmailVerified: true,
				Name:          "Test Student",
				Picture:       "https://avatar.url/student.png",
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(data)),
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewBufferString(""))}, nil
		}
	})

	httpClient := &http.Client{Transport: transport}
	client := auth.NewGoogleClient(
		auth.GoogleConfig{
			ClientID:     "my-client-id",
			ClientSecret: "my-client-secret",
			RedirectURI:  "http://localhost:8080/callback",
			TokenURL:     "http://mock-google/token",
			UserInfoURL:  "http://mock-google/userinfo",
		},
		auth.WithHTTPClient(httpClient),
	)

	user, err := client.ExchangeAndFetchUser(context.Background(), "test-code", "test-verifier")
	if err != nil {
		t.Fatalf("ExchangeAndFetchUser failed: %v", err)
	}

	if user.Email != "student@club.org" {
		t.Errorf("expected email 'student@club.org', got %s", user.Email)
	}
	if user.Name != "Test Student" {
		t.Errorf("expected name 'Test Student', got %s", user.Name)
	}
}

func TestGoogleClient_UnverifiedEmailFails(t *testing.T) {
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/token":
			data, _ := json.Marshal(map[string]any{"access_token": "token-123"})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(data)),
			}, nil
		case "/userinfo":
			data, _ := json.Marshal(auth.GoogleUser{
				ID:            "google-sub-789",
				Email:         "unverified@attacker.org",
				EmailVerified: false,
				Name:          "Attacker",
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(data)),
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewBufferString(""))}, nil
		}
	})

	httpClient := &http.Client{Transport: transport}
	client := auth.NewGoogleClient(
		auth.GoogleConfig{
			TokenURL:    "http://mock-google/token",
			UserInfoURL: "http://mock-google/userinfo",
		},
		auth.WithHTTPClient(httpClient),
	)

	_, err := client.ExchangeAndFetchUser(context.Background(), "code", "verifier")
	if err == nil {
		t.Fatal("expected error on unverified email, got nil")
	}
}

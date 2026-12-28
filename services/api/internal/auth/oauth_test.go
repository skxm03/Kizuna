package auth_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"testing"
	"time"

	"kizuna/api/internal/auth"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func generateTestRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate RSA key: %v", err)
	}
	return key
}

func encodeTestJWKS(keys map[string]*rsa.PublicKey) []byte {
	type jwk struct {
		Kty string `json:"kty"`
		Use string `json:"use"`
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		N   string `json:"n"`
		E   string `json:"e"`
	}
	out := struct {
		Keys []jwk `json:"keys"`
	}{}
	for kid, pub := range keys {
		eBytes := big.NewInt(int64(pub.E)).Bytes()
		out.Keys = append(out.Keys, jwk{
			Kty: "RSA",
			Use: "sig",
			Alg: "RS256",
			Kid: kid,
			N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			E:   base64.RawURLEncoding.EncodeToString(eBytes),
		})
	}
	b, _ := json.Marshal(out)
	return b
}

func signTestRS256JWT(t *testing.T, priv *rsa.PrivateKey, header, claims map[string]any) string {
	t.Helper()
	hb, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	cb, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}
	unsigned := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestGeneratePKCE(t *testing.T) {
	verifier, challenge, err := auth.GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE unexpected error: %v", err)
	}
	if len(verifier) < 43 || len(verifier) > 128 {
		t.Errorf("verifier length should be between 43 and 128, got %d", len(verifier))
	}
	if challenge != auth.ComputeS256Challenge(verifier) {
		t.Errorf("challenge mismatch")
	}
}

func TestKaelClient_AuthURL(t *testing.T) {
	client := auth.NewKaelClient(auth.KaelConfig{
		Issuer:       "https://api.kael.devclubxnst.com",
		ClientID:     "kael_test_client",
		ClientSecret: "kaelsec_test_secret",
		RedirectURI:  "http://localhost:8080/api/v1/auth/callback",
	})

	authURL := client.AuthURL("state-123", "nonce-456", "challenge-789")
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse auth url: %v", err)
	}
	if parsed.Scheme+"://"+parsed.Host+parsed.Path != "https://api.kael.devclubxnst.com/oidc/authorize" {
		t.Fatalf("unexpected authorize endpoint: %s", parsed.String())
	}
	q := parsed.Query()
	if q.Get("client_id") != "kael_test_client" {
		t.Errorf("unexpected client_id: %q", q.Get("client_id"))
	}
	if q.Get("state") != "state-123" || q.Get("nonce") != "nonce-456" {
		t.Errorf("missing state/nonce: state=%q nonce=%q", q.Get("state"), q.Get("nonce"))
	}
	if q.Get("code_challenge") != "challenge-789" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("missing pkce params: %q %q", q.Get("code_challenge"), q.Get("code_challenge_method"))
	}
	if q.Get("scope") != "openid profile email" {
		t.Errorf("unexpected scope: %q", q.Get("scope"))
	}
}

func TestKaelClient_ExchangeAndVerify(t *testing.T) {
	priv := generateTestRSAKey(t)
	now := time.Unix(1766316400, 0)
	issuer := "https://api.kael.devclubxnst.com"
	clientID := "kael_client_1"
	clientSecret := "kaelsec_secret_1"
	jwksBody := encodeTestJWKS(map[string]*rsa.PublicKey{"kid-1": &priv.PublicKey})

	idToken := signTestRS256JWT(t, priv,
		map[string]any{"alg": "RS256", "typ": "JWT", "kid": "kid-1"},
		map[string]any{
			"iss":            issuer,
			"sub":            "550e8400-e29b-41d4-a716-446655440000",
			"aud":            clientID,
			"exp":            now.Add(time.Hour).Unix(),
			"iat":            now.Unix(),
			"nonce":          "expected-nonce",
			"sid":            "sid-123",
			"email":          "alice@devclub.in",
			"email_verified": true,
			"name":           "Alice",
			"picture":        "https://cdn.devclub.in/alice.png",
		},
	)

	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/oidc/token":
			if req.Method != http.MethodPost {
				return &http.Response{StatusCode: http.StatusMethodNotAllowed, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}
			if req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("expected form-urlencoded content type, got %q", req.Header.Get("Content-Type"))
			}
			_ = req.ParseForm()
			if req.Form.Get("client_secret") != clientSecret || req.Form.Get("code_verifier") != "test-verifier" {
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(bytes.NewBufferString(`{"error":"invalid_client"}`))}, nil
			}
			body, _ := json.Marshal(map[string]any{
				"access_token": "kael-at",
				"token_type":   "Bearer",
				"expires_in":   3600,
				"id_token":     idToken,
			})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(body)),
			}, nil
		case "/.well-known/jwks.json":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(jwksBody)),
			}, nil
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}
	})

	client := auth.NewKaelClient(
		auth.KaelConfig{
			Issuer:       issuer,
			ClientID:     clientID,
			ClientSecret: clientSecret,
			RedirectURI:  "http://localhost:8080/api/v1/auth/callback",
		},
		auth.WithHTTPClient(&http.Client{Transport: transport}),
		auth.WithClock(func() time.Time { return now }),
	)

	user, err := client.ExchangeAndVerify(context.Background(), "auth-code", "test-verifier", "expected-nonce")
	if err != nil {
		t.Fatalf("ExchangeAndVerify failed: %v", err)
	}
	if user.Sub != "550e8400-e29b-41d4-a716-446655440000" || user.Email != "alice@devclub.in" || user.Name != "Alice" {
		t.Fatalf("unexpected user: %+v", user)
	}
}

func TestKaelClient_SecurityChecks(t *testing.T) {
	priv := generateTestRSAKey(t)
	now := time.Unix(1766316400, 0)
	issuer := "https://api.kael.devclubxnst.com"
	clientID := "kael_client_1"
	jwksBody := encodeTestJWKS(map[string]*rsa.PublicKey{"kid-1": &priv.PublicKey})

	makeClient := func(tokenStatus int, idToken string) *auth.KaelClient {
		transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/oidc/token":
				if tokenStatus != http.StatusOK {
					return &http.Response{StatusCode: tokenStatus, Body: io.NopCloser(bytes.NewBufferString(`{"error":"err"}`))}, nil
				}
				body, _ := json.Marshal(map[string]any{"access_token": "at", "id_token": idToken})
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
			case "/.well-known/jwks.json":
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(jwksBody))}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}
		})
		return auth.NewKaelClient(
			auth.KaelConfig{Issuer: issuer, ClientID: clientID, ClientSecret: "sec", RedirectURI: "http://localhost:8080/api/v1/auth/callback"},
			auth.WithHTTPClient(&http.Client{Transport: transport}),
			auth.WithClock(func() time.Time { return now }),
		)
	}

	t.Run("rejects access token typ substitution (at+jwt)", func(t *testing.T) {
		tok := signTestRS256JWT(t, priv,
			map[string]any{"alg": "RS256", "typ": "at+jwt", "kid": "kid-1"},
			map[string]any{"iss": issuer, "sub": "u1", "aud": clientID, "exp": now.Add(time.Hour).Unix(), "nonce": "n1", "email": "a@b.com", "email_verified": true},
		)
		_, err := makeClient(http.StatusOK, tok).ExchangeAndVerify(context.Background(), "c", "v", "n1")
		if !errors.Is(err, auth.ErrInvalidIDToken) {
			t.Fatalf("expected ErrInvalidIDToken for typ=at+jwt, got %v", err)
		}
	})

	t.Run("rejects nonce mismatch", func(t *testing.T) {
		tok := signTestRS256JWT(t, priv,
			map[string]any{"alg": "RS256", "typ": "JWT", "kid": "kid-1"},
			map[string]any{"iss": issuer, "sub": "u1", "aud": clientID, "exp": now.Add(time.Hour).Unix(), "nonce": "wrong", "email": "a@b.com", "email_verified": true},
		)
		_, err := makeClient(http.StatusOK, tok).ExchangeAndVerify(context.Background(), "c", "v", "expected")
		if !errors.Is(err, auth.ErrNonceMismatch) {
			t.Fatalf("expected ErrNonceMismatch, got %v", err)
		}
	})

	t.Run("rejects unverified email", func(t *testing.T) {
		tok := signTestRS256JWT(t, priv,
			map[string]any{"alg": "RS256", "typ": "JWT", "kid": "kid-1"},
			map[string]any{"iss": issuer, "sub": "u1", "aud": clientID, "exp": now.Add(time.Hour).Unix(), "nonce": "n1", "email": "a@b.com", "email_verified": false},
		)
		_, err := makeClient(http.StatusOK, tok).ExchangeAndVerify(context.Background(), "c", "v", "n1")
		if !errors.Is(err, auth.ErrEmailNotVerified) {
			t.Fatalf("expected ErrEmailNotVerified, got %v", err)
		}
	})

	t.Run("surfaces 429 and 503 cleanly", func(t *testing.T) {
		if _, err := makeClient(http.StatusTooManyRequests, "").ExchangeAndVerify(context.Background(), "c", "v", "n1"); !errors.Is(err, auth.ErrOAuthRateLimited) {
			t.Fatalf("expected ErrOAuthRateLimited, got %v", err)
		}
		if _, err := makeClient(http.StatusServiceUnavailable, "").ExchangeAndVerify(context.Background(), "c", "v", "n1"); !errors.Is(err, auth.ErrOAuthUnavailable) {
			t.Fatalf("expected ErrOAuthUnavailable, got %v", err)
		}
	})
}

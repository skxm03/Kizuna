package http_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"kizuna/api/internal/auth"
	"kizuna/api/internal/domain"
	apphttp "kizuna/api/internal/handler/http"
)

type fakeAuthRepo struct {
	sessions    map[string]*domain.Session
	users       map[string]*domain.User
	usersBySub  map[string]*domain.User
	revokeCalls int
}

func newFakeAuthRepo() *fakeAuthRepo {
	return &fakeAuthRepo{
		sessions:   make(map[string]*domain.Session),
		users:      make(map[string]*domain.User),
		usersBySub: make(map[string]*domain.User),
	}
}

func (f *fakeAuthRepo) CreateSession(ctx context.Context, s *domain.Session) error {
	copied := *s
	f.sessions[s.ID] = &copied
	return nil
}

func (f *fakeAuthRepo) FindByTokenHash(ctx context.Context, hash string) (*domain.Session, error) {
	for _, s := range f.sessions {
		if s.TokenHash == hash || (s.PreviousTokenHash != nil && *s.PreviousTokenHash == hash) {
			copied := *s
			return &copied, nil
		}
	}
	return nil, auth.ErrSessionNotFound
}

func (f *fakeAuthRepo) UpdateSession(ctx context.Context, s *domain.Session) error {
	copied := *s
	f.sessions[s.ID] = &copied
	return nil
}

func (f *fakeAuthRepo) RevokeSession(ctx context.Context, sessionID string) error {
	f.revokeCalls++
	if s, ok := f.sessions[sessionID]; ok {
		now := time.Now()
		s.RevokedAt = &now
	}
	return nil
}

func (f *fakeAuthRepo) UpsertUserByKaelSubject(ctx context.Context, sub, email, name, avatarURL string) (*domain.User, error) {
	if existing, ok := f.usersBySub[sub]; ok {
		existing.Email = email
		existing.Name = name
		existing.AvatarURL = avatarURL
		existing.UpdatedAt = time.Now()
		return existing, nil
	}
	u := &domain.User{
		ID:        "usr_fake_1",
		Email:     email,
		Name:      name,
		AvatarURL: avatarURL,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	f.users[u.ID] = u
	f.usersBySub[sub] = u
	return u, nil
}

func (f *fakeAuthRepo) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	if u, ok := f.users[id]; ok {
		return u, nil
	}
	return nil, auth.ErrSessionNotFound
}

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAuthHandler_KaelLogin(t *testing.T) {
	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	kaelClient := auth.NewKaelClient(auth.KaelConfig{
		Issuer:       "https://api.kael.devclubxnst.com",
		ClientID:     "kael_test_id",
		ClientSecret: "kaelsec_test_secret",
		RedirectURI:  "http://localhost:8080/api/v1/auth/callback",
	})

	handler := apphttp.NewAuthHandler(sessionMgr, kaelClient, repo, signer, "http://localhost:5173", "http://localhost:5173", false)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/login", nil)
	rr := httptest.NewRecorder()
	handler.HandleLogin(rr, req)

	if rr.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected redirect %d, got %d", http.StatusTemporaryRedirect, rr.Code)
	}

	var stateCookie, nonceCookie, verifierCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		switch c.Name {
		case "__Host-oauth_state", "oauth_state":
			stateCookie = c
		case "__Host-oauth_nonce", "oauth_nonce":
			nonceCookie = c
		case "__Host-oauth_verifier", "oauth_verifier":
			verifierCookie = c
		}
	}
	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatal("expected oauth_state cookie")
	}
	if nonceCookie == nil || nonceCookie.Value == "" {
		t.Fatal("expected oauth_nonce cookie")
	}
	if verifierCookie == nil || verifierCookie.Value == "" {
		t.Fatal("expected oauth_verifier cookie")
	}

	loc, err := url.Parse(rr.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse location: %v", err)
	}
	if loc.Path != "/oidc/authorize" {
		t.Fatalf("expected /oidc/authorize, got %q", loc.Path)
	}
	if loc.Query().Get("state") != stateCookie.Value || loc.Query().Get("nonce") != nonceCookie.Value {
		t.Fatalf("authorize query state/nonce must match cookies")
	}
}

func TestAuthHandler_CallbackValidatesBeforeTokenExchange(t *testing.T) {
	tokenCalls := 0
	kaelClient := auth.NewKaelClient(
		auth.KaelConfig{ClientID: "kael_test_id", ClientSecret: "kaelsec_test", RedirectURI: "http://localhost:8080/api/v1/auth/callback"},
		auth.WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			tokenCalls++
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(bytes.NewReader(nil))}, nil
		})}),
	)

	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	handler := apphttp.NewAuthHandler(sessionMgr, kaelClient, repo, signer, "http://localhost:5173", "http://localhost:5173", false)

	// 1. Provider error (?error=access_denied) redirects to login without touching /oidc/token
	reqErr := httptest.NewRequest(http.MethodGet, "/api/v1/auth/callback?error=access_denied", nil)
	rrErr := httptest.NewRecorder()
	handler.HandleCallback(rrErr, reqErr)
	if rrErr.Code != http.StatusTemporaryRedirect || rrErr.Header().Get("Location") != "http://localhost:5173/login?error=access_denied" {
		t.Fatalf("unexpected error redirect: %d %q", rrErr.Code, rrErr.Header().Get("Location"))
	}

	// 2. Invalid state redirects without touching /oidc/token
	reqState := httptest.NewRequest(http.MethodGet, "/api/v1/auth/callback?code=abc&state=bad", nil)
	reqState.AddCookie(&http.Cookie{Name: "oauth_state", Value: "expected"})
	reqState.AddCookie(&http.Cookie{Name: "oauth_nonce", Value: "n1"})
	reqState.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "v1"})
	rrState := httptest.NewRecorder()
	handler.HandleCallback(rrState, reqState)
	if rrState.Code != http.StatusTemporaryRedirect || rrState.Header().Get("Location") != "http://localhost:5173/login?error=invalid_state" {
		t.Fatalf("unexpected invalid_state redirect: %d %q", rrState.Code, rrState.Header().Get("Location"))
	}
	if tokenCalls != 0 {
		t.Fatalf("expected 0 /oidc/token calls on bogus callback, got %d", tokenCalls)
	}
}

func TestAuthHandler_CallbackSuccess(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen rsa: %v", err)
	}
	now := time.Now()
	issuer := "https://api.kael.devclubxnst.com"
	clientID := "kael_test_id"

	hb, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	cb, _ := json.Marshal(map[string]any{
		"iss": issuer, "sub": "sub-uuid-1", "aud": clientID,
		"exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
		"nonce": "nonce-ok", "sid": "sid-1",
		"email": "member@devclub.in", "email_verified": true, "name": "Dev Member",
	})
	unsigned := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb)
	digest := sha256.Sum256([]byte(unsigned))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	idToken := unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)

	jwksBody, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes()),
		}},
	})

	kaelClient := auth.NewKaelClient(
		auth.KaelConfig{Issuer: issuer, ClientID: clientID, ClientSecret: "kaelsec_test", RedirectURI: "http://localhost:8080/api/v1/auth/callback"},
		auth.WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/oidc/token") {
				b, _ := json.Marshal(map[string]any{"access_token": "at", "id_token": idToken})
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(b))}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(jwksBody))}, nil
		})}),
	)

	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	handler := apphttp.NewAuthHandler(sessionMgr, kaelClient, repo, signer, "http://localhost:5173", "http://localhost:5173", false)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/callback?code=code-1&state=state-ok", nil)
	req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "state-ok"})
	req.AddCookie(&http.Cookie{Name: "oauth_nonce", Value: "nonce-ok"})
	req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "verifier-ok"})
	rr := httptest.NewRecorder()
	handler.HandleCallback(rr, req)

	if rr.Code != http.StatusTemporaryRedirect || rr.Header().Get("Location") != "http://localhost:5173" {
		t.Fatalf("expected redirect to frontend, got %d %q", rr.Code, rr.Header().Get("Location"))
	}
	if _, ok := repo.usersBySub["sub-uuid-1"]; !ok {
		t.Fatal("expected user provisioned by kael sub")
	}
	var gotAccess, gotRefresh bool
	for _, c := range rr.Result().Cookies() {
		if c.Name == "access_token" && c.Value != "" {
			gotAccess = true
		}
		if c.Name == "refresh_token" && c.Value != "" {
			gotRefresh = true
		}
	}
	if !gotAccess || !gotRefresh {
		t.Fatalf("expected auth cookies to be set (access=%v refresh=%v)", gotAccess, gotRefresh)
	}
}

func TestAuthHandler_LogoutClearsCookiesWithoutRevoking(t *testing.T) {
	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	kaelClient := auth.NewKaelClient(auth.KaelConfig{})

	handler := apphttp.NewAuthHandler(sessionMgr, kaelClient, repo, signer, "/", "http://localhost:3000", false)

	tokens, err := sessionMgr.CreateSession(context.Background(), "usr_1", "test-ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(&http.Cookie{
		Name:  "__Secure-refresh_token",
		Value: tokens.RefreshToken,
	})
	rr := httptest.NewRecorder()

	handler.HandleLogout(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", rr.Code)
	}
	if repo.revokeCalls != 0 {
		t.Fatalf("expected logout NOT to revoke session, got %d revoke calls", repo.revokeCalls)
	}
	for _, s := range repo.sessions {
		if s.RevokedAt != nil {
			t.Fatalf("expected session %s to remain un-revoked on cookie-only logout", s.ID)
		}
	}
	for _, c := range rr.Result().Cookies() {
		if (c.Name == "__Host-access_token" || c.Name == "access_token" || c.Name == "__Secure-refresh_token" || c.Name == "__Host-refresh_token" || c.Name == "refresh_token") && c.MaxAge != -1 {
			t.Errorf("cookie %s was not expired (MaxAge = %d)", c.Name, c.MaxAge)
		}
	}
}

func TestAuthHandler_ProductionRefreshCookieUsesSecurePrefix(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("gen rsa: %v", err)
	}
	now := time.Now()
	issuer := "https://api.kael.devclubxnst.com"
	clientID := "kael_test_id"
	hb, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	cb, _ := json.Marshal(map[string]any{
		"iss": issuer, "sub": "sub-prod-1", "aud": clientID,
		"exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
		"nonce": "nonce-prod", "email": "prod@devclub.in", "email_verified": true, "name": "Prod",
	})
	unsigned := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb)
	digest := sha256.Sum256([]byte(unsigned))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	idToken := unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)
	jwksBody, _ := json.Marshal(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "k1",
			"n": base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes()),
		}},
	})
	kaelClient := auth.NewKaelClient(
		auth.KaelConfig{Issuer: issuer, ClientID: clientID, ClientSecret: "kaelsec_test", RedirectURI: "https://kizuna.app/api/v1/auth/callback"},
		auth.WithHTTPClient(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/oidc/token") {
				b, _ := json.Marshal(map[string]any{"access_token": "at", "id_token": idToken})
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(b))}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(jwksBody))}, nil
		})}),
	)

	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	handler := apphttp.NewAuthHandler(sessionMgr, kaelClient, repo, signer, "https://kizuna.app", "https://kizuna.app", true)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/callback?code=code-1&state=state-prod", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-oauth_state", Value: "state-prod"})
	req.AddCookie(&http.Cookie{Name: "__Host-oauth_nonce", Value: "nonce-prod"})
	req.AddCookie(&http.Cookie{Name: "__Host-oauth_verifier", Value: "verifier-prod"})
	rr := httptest.NewRecorder()
	handler.HandleCallback(rr, req)

	var foundRefresh *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == "__Secure-refresh_token" {
			foundRefresh = c
		}
		if c.Name == "__Host-refresh_token" && c.MaxAge > 0 {
			t.Fatal("must not set __Host-refresh_token with non-root path")
		}
	}
	if foundRefresh == nil || foundRefresh.Path != "/api/v1/auth" || !foundRefresh.Secure {
		t.Fatalf("expected Secure __Secure-refresh_token scoped to /api/v1/auth, got %+v", foundRefresh)
	}
}

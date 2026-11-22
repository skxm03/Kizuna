package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/skxm03/kizuna/services/api/internal/auth"
	"github.com/skxm03/kizuna/services/api/internal/domain"
	apphttp "github.com/skxm03/kizuna/services/api/internal/handler/http"
)

type fakeAuthRepo struct {
	sessions map[string]*domain.Session
	users    map[string]*domain.User
}

func newFakeAuthRepo() *fakeAuthRepo {
	return &fakeAuthRepo{
		sessions: make(map[string]*domain.Session),
		users:    make(map[string]*domain.User),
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
	if s, ok := f.sessions[sessionID]; ok {
		now := time.Now()
		s.RevokedAt = &now
	}
	return nil
}

func (f *fakeAuthRepo) UpsertUserByEmail(ctx context.Context, email, name, avatarURL string) (*domain.User, error) {
	u := &domain.User{
		ID:        "usr_fake_1",
		Email:     email,
		Name:      name,
		AvatarURL: avatarURL,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	f.users[u.ID] = u
	return u, nil
}

func (f *fakeAuthRepo) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	if u, ok := f.users[id]; ok {
		return u, nil
	}
	return nil, auth.ErrSessionNotFound
}

func TestAuthHandler_GoogleLogin(t *testing.T) {
	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	googleClient := auth.NewGoogleClient(auth.GoogleConfig{
		ClientID:    "test-id",
		RedirectURI: "http://localhost:8080/api/v1/auth/google/callback",
	})

	handler := apphttp.NewAuthHandler(sessionMgr, googleClient, repo, signer, "/", "http://localhost:3000", false)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login", nil)
	rr := httptest.NewRecorder()

	handler.HandleGoogleLogin(rr, req)

	if rr.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected redirect %d, got %d", http.StatusTemporaryRedirect, rr.Code)
	}

	cookies := rr.Result().Cookies()
	var stateCookie, verifierCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "__Host-oauth_state" || c.Name == "oauth_state" {
			stateCookie = c
		}
		if c.Name == "__Host-oauth_verifier" || c.Name == "oauth_verifier" {
			verifierCookie = c
		}
	}

	if stateCookie == nil || stateCookie.Value == "" {
		t.Fatal("expected state cookie to be set")
	}
	if verifierCookie == nil || verifierCookie.Value == "" {
		t.Fatal("expected verifier cookie to be set")
	}
}

func TestAuthHandler_Logout(t *testing.T) {
	repo := newFakeAuthRepo()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	sessionMgr := auth.NewSessionManager(repo, signer, 10*time.Second, 30*24*time.Hour)
	googleClient := auth.NewGoogleClient(auth.GoogleConfig{})

	handler := apphttp.NewAuthHandler(sessionMgr, googleClient, repo, signer, "/", "http://localhost:3000", false)

	tokens, err := sessionMgr.CreateSession(context.Background(), "usr_1", "test-ua", "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(&http.Cookie{
		Name:  "__Host-refresh_token",
		Value: tokens.RefreshToken,
	})
	rr := httptest.NewRecorder()

	handler.HandleLogout(rr, req)

	if rr.Code != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", rr.Code)
	}

	// Verify cookie clearing
	for _, c := range rr.Result().Cookies() {
		if (c.Name == "__Host-access_token" || c.Name == "__Host-refresh_token") && c.MaxAge != -1 {
			t.Errorf("cookie %s was not expired (MaxAge = %d)", c.Name, c.MaxAge)
		}
	}
}


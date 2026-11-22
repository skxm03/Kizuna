package auth_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/skxm03/kizuna/services/api/internal/auth"
	"github.com/skxm03/kizuna/services/api/internal/domain"
)

// memSessionStore is an in-memory thread-safe fake satisfying auth.SessionStore
type memSessionStore struct {
	mu       sync.Mutex
	sessions map[string]*domain.Session
}

func newMemSessionStore() *memSessionStore {
	return &memSessionStore{
		sessions: make(map[string]*domain.Session),
	}
}

func (m *memSessionStore) CreateSession(ctx context.Context, s *domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *s
	m.sessions[s.ID] = &copied
	return nil
}

func (m *memSessionStore) FindByTokenHash(ctx context.Context, hash string) (*domain.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.TokenHash == hash || (s.PreviousTokenHash != nil && *s.PreviousTokenHash == hash) {
			copied := *s
			return &copied, nil
		}
	}
	return nil, auth.ErrSessionNotFound
}

func (m *memSessionStore) UpdateSession(ctx context.Context, s *domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := *s
	m.sessions[s.ID] = &copied
	return nil
}

func (m *memSessionStore) RevokeSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[sessionID]; ok {
		now := time.Now()
		s.RevokedAt = &now
	}
	return nil
}

func TestSessionManager_CreateAndRotate(t *testing.T) {
	store := newMemSessionStore()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	mgr := auth.NewSessionManager(store, signer, 10*time.Second, 30*24*time.Hour)

	ctx := context.Background()
	tokens, err := mgr.CreateSession(ctx, "usr_123", "Chrome", "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	if tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatal("expected non-empty access and refresh tokens")
	}

	// Verify the access token
	claims, err := signer.Verify(tokens.AccessToken)
	if err != nil || claims.UserID != "usr_123" {
		t.Fatalf("access token invalid or wrong user: %v", err)
	}

	// Rotate session
	rotatedTokens, err := mgr.RotateSession(ctx, tokens.RefreshToken, "Chrome", "127.0.0.1")
	if err != nil {
		t.Fatalf("RotateSession failed: %v", err)
	}

	if rotatedTokens.RefreshToken == tokens.RefreshToken {
		t.Fatal("expected new refresh token after rotation")
	}

	// Check that new access token is valid
	claims, err = signer.Verify(rotatedTokens.AccessToken)
	if err != nil || claims.UserID != "usr_123" {
		t.Fatalf("new access token invalid: %v", err)
	}
}

func TestSessionManager_GracePeriodPermitsConcurrentCalls(t *testing.T) {
	store := newMemSessionStore()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	mgr := auth.NewSessionManager(store, signer, 10*time.Second, 30*24*time.Hour)

	ctx := context.Background()
	tokens, _ := mgr.CreateSession(ctx, "usr_123", "Chrome", "127.0.0.1")

	// First rotation
	_, err := mgr.RotateSession(ctx, tokens.RefreshToken, "Chrome", "127.0.0.1")
	if err != nil {
		t.Fatalf("first rotation failed: %v", err)
	}

	// Concurrent call using the OLD refresh token immediately (within 10s grace window)
	graceTokens, err := mgr.RotateSession(ctx, tokens.RefreshToken, "Chrome", "127.0.0.1")
	if err != nil {
		t.Fatalf("expected grace period to allow reuse, got error: %v", err)
	}

	if graceTokens.AccessToken == "" {
		t.Fatal("expected valid access token during grace period")
	}
	if graceTokens.RefreshToken != "" {
		t.Fatalf("expected empty refresh token during grace period to prevent clobbering rotated cookie, got: %s", graceTokens.RefreshToken)
	}
}

func TestSessionManager_ReuseOutsideGracePeriodTriggersBreach(t *testing.T) {
	store := newMemSessionStore()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	// Grace period of 1 millisecond so it expires immediately
	mgr := auth.NewSessionManager(store, signer, 1*time.Millisecond, 30*24*time.Hour)

	ctx := context.Background()
	tokens, _ := mgr.CreateSession(ctx, "usr_123", "Chrome", "127.0.0.1")

	// First rotation
	rotatedTokens, err := mgr.RotateSession(ctx, tokens.RefreshToken, "Chrome", "127.0.0.1")
	if err != nil {
		t.Fatalf("first rotation failed: %v", err)
	}

	time.Sleep(5 * time.Millisecond) // expire grace period

	// Attacker replays old refresh token
	_, err = mgr.RotateSession(ctx, tokens.RefreshToken, "Attacker", "1.2.3.4")
	if !errors.Is(err, auth.ErrBreachDetected) {
		t.Fatalf("expected ErrBreachDetected, got: %v", err)
	}

	// Legitimate victim's session should now be revoked
	_, err = mgr.RotateSession(ctx, rotatedTokens.RefreshToken, "Chrome", "127.0.0.1")
	if !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("expected ErrSessionRevoked after breach, got: %v", err)
	}
}

func TestSessionManager_RevokeSession(t *testing.T) {
	store := newMemSessionStore()
	signer := auth.NewTokenSigner([]byte("secret-key-at-least-32-bytes-long!"), 15*time.Minute)
	mgr := auth.NewSessionManager(store, signer, 10*time.Second, 30*24*time.Hour)

	ctx := context.Background()
	tokens, _ := mgr.CreateSession(ctx, "usr_123", "Chrome", "127.0.0.1")

	err := mgr.RevokeSession(ctx, tokens.RefreshToken)
	if err != nil {
		t.Fatalf("RevokeSession failed: %v", err)
	}

	_, err = mgr.RotateSession(ctx, tokens.RefreshToken, "Chrome", "127.0.0.1")
	if !errors.Is(err, auth.ErrSessionRevoked) {
		t.Fatalf("expected ErrSessionRevoked after revocation, got: %v", err)
	}
}


package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"kizuna/api/internal/domain"
)

var (
	ErrSessionNotFound = errors.New("session not found")
	ErrSessionRevoked  = errors.New("session has been revoked")
	ErrSessionExpired  = errors.New("session has expired")
	ErrSessionConflict = errors.New("session rotated concurrently")
	ErrBreachDetected  = errors.New("refresh token reuse detected: security breach")
)

// AuthTokens holds newly minted access and refresh tokens.
type AuthTokens struct {
	AccessToken  string
	RefreshToken string
}

// SessionStore defines data persistence boundaries for user sessions.
type SessionStore interface {
	CreateSession(ctx context.Context, session *domain.Session) error
	FindByTokenHash(ctx context.Context, hash string) (*domain.Session, error)
	UpdateSession(ctx context.Context, session *domain.Session) error
	RevokeSession(ctx context.Context, sessionID string) error
}

// SessionManager manages session lifecycles, token rotation, and breach detection.
type SessionManager struct {
	store       SessionStore
	signer      Signer
	gracePeriod time.Duration
	refreshTTL  time.Duration
}

// NewSessionManager creates a new SessionManager.
func NewSessionManager(store SessionStore, signer Signer, gracePeriod, refreshTTL time.Duration) *SessionManager {
	if gracePeriod <= 0 {
		gracePeriod = 10 * time.Second
	}
	if refreshTTL <= 0 {
		refreshTTL = 30 * 24 * time.Hour
	}
	return &SessionManager{
		store:       store,
		signer:      signer,
		gracePeriod: gracePeriod,
		refreshTTL:  refreshTTL,
	}
}

// CreateSession generates a new session for a user and returns initial auth tokens.
func (m *SessionManager) CreateSession(ctx context.Context, userID, userAgent, ip string) (AuthTokens, error) {
	rawRefreshToken, err := GenerateRandomToken(32)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	tokenHash := HashToken(rawRefreshToken)
	now := time.Now()
	session := domain.Session{
		ID:              generateUUID(),
		UserID:          userID,
		TokenHash:       tokenHash,
		UserAgent:       userAgent,
		IPAddress:       ip,
		RotationCounter: 0,
		ExpiresAt:       now.Add(m.refreshTTL),
		CreatedAt:       now,
	}

	if err := m.store.CreateSession(ctx, &session); err != nil {
		return AuthTokens{}, fmt.Errorf("failed to persist session: %w", err)
	}

	accessToken, err := m.signer.Mint(userID)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("failed to mint access token: %w", err)
	}

	return AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: rawRefreshToken,
	}, nil
}

// RotateSession atomically rotates the refresh token, detects token reuse breaches,
// and honors a short grace period for concurrent requests.
func (m *SessionManager) RotateSession(ctx context.Context, presentedRawToken, userAgent, ip string) (AuthTokens, error) {
	presentedHash := HashToken(presentedRawToken)

	session, err := m.store.FindByTokenHash(ctx, presentedHash)
	if err != nil {
		return AuthTokens{}, err
	}

	if session.RevokedAt != nil {
		return AuthTokens{}, ErrSessionRevoked
	}

	// Reuse detection: was this token already replaced?
	if session.PreviousTokenHash != nil && *session.PreviousTokenHash == presentedHash {
		// Check Grace Window for concurrent client requests
		if session.RotatedAt != nil && time.Since(*session.RotatedAt) < m.gracePeriod {
			// Re-issue active access token without rotating again.
			// Return empty RefreshToken so the caller does not overwrite the rotated cookie with this retired token.
			accessToken, err := m.signer.Mint(session.UserID)
			if err != nil {
				return AuthTokens{}, fmt.Errorf("failed to mint access token during grace period: %w", err)
			}
			return AuthTokens{
				AccessToken:  accessToken,
				RefreshToken: "",
			}, nil
		}

		// Reused outside grace period: BREACH DETECTED!
		_ = m.store.RevokeSession(ctx, session.ID)
		return AuthTokens{}, ErrBreachDetected
	}

	// Check expiration
	if time.Now().After(session.ExpiresAt) {
		return AuthTokens{}, ErrSessionExpired
	}

	// Legitimate rotation
	newRawRefreshToken, err := GenerateRandomToken(32)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("failed to generate new refresh token: %w", err)
	}

	newHash := HashToken(newRawRefreshToken)
	now := time.Now()
	prevHash := session.TokenHash

	session.PreviousTokenHash = &prevHash
	session.TokenHash = newHash
	session.RotatedAt = &now
	session.ExpiresAt = now.Add(m.refreshTTL)
	session.UserAgent = userAgent
	session.IPAddress = ip
	session.RotationCounter++

	if err := m.store.UpdateSession(ctx, session); err != nil {
		// Another concurrent refresh already rotated this session; check grace period cleanly.
		if errors.Is(err, ErrSessionConflict) {
			latest, fetchErr := m.store.FindByTokenHash(ctx, presentedHash)
			if fetchErr == nil && latest.RevokedAt == nil &&
				latest.PreviousTokenHash != nil && *latest.PreviousTokenHash == presentedHash &&
				latest.RotatedAt != nil && time.Since(*latest.RotatedAt) < m.gracePeriod {
				accessToken, mintErr := m.signer.Mint(latest.UserID)
				if mintErr != nil {
					return AuthTokens{}, fmt.Errorf("failed to mint access token during concurrent grace: %w", mintErr)
				}
				return AuthTokens{AccessToken: accessToken, RefreshToken: ""}, nil
			}
		}
		return AuthTokens{}, fmt.Errorf("failed to update rotated session: %w", err)
	}

	accessToken, err := m.signer.Mint(session.UserID)
	if err != nil {
		return AuthTokens{}, fmt.Errorf("failed to mint access token: %w", err)
	}

	return AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: newRawRefreshToken,
	}, nil
}

// RevokeSession revokes the session associated with the presented token.
func (m *SessionManager) RevokeSession(ctx context.Context, presentedRawToken string) error {
	presentedHash := HashToken(presentedRawToken)
	session, err := m.store.FindByTokenHash(ctx, presentedHash)
	if err != nil {
		return err
	}
	return m.store.RevokeSession(ctx, session.ID)
}

// generateUUID generates a pseudo-UUID v4 string for sessions using crypto/rand.
func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // Version 4
	b[8] = (b[8] & 0x3f) | 0x80 // Variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

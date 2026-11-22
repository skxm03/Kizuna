package repository

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/jackc/pgx/v5"
	"kizuna/api/internal/auth"
	"kizuna/api/internal/domain"
)

// PostgresAuthRepository implements auth.SessionStore and User storage operations with pgxpool.
type PostgresAuthRepository struct {
	db *DB
}

// NewPostgresAuthRepository creates a new PostgresAuthRepository.
func NewPostgresAuthRepository(db *DB) *PostgresAuthRepository {
	return &PostgresAuthRepository{db: db}
}

// UpsertUserByEmail inserts a new user or updates the name/avatar of an existing user by email.
func (r *PostgresAuthRepository) UpsertUserByEmail(ctx context.Context, email, name, avatarURL string) (*domain.User, error) {
	query := `
		INSERT INTO users (email, name, avatar_url, updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (email) DO UPDATE
		SET name = EXCLUDED.name,
		    avatar_url = EXCLUDED.avatar_url,
		    updated_at = NOW()
		RETURNING id, email, name, avatar_url, created_at, updated_at
	`
	var user domain.User
	err := r.db.Pool.QueryRow(ctx, query, email, name, avatarURL).Scan(
		&user.ID,
		&user.Email,
		&user.Name,
		&user.AvatarURL,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to upsert user: %w", err)
	}
	return &user, nil
}

// GetUserByID fetches a user by their UUID.
func (r *PostgresAuthRepository) GetUserByID(ctx context.Context, id string) (*domain.User, error) {
	query := `
		SELECT id, email, name, avatar_url, created_at, updated_at
		FROM users
		WHERE id = $1
	`
	var user domain.User
	err := r.db.Pool.QueryRow(ctx, query, id).Scan(
		&user.ID,
		&user.Email,
		&user.Name,
		&user.AvatarURL,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("user not found: %s", id)
	} else if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	return &user, nil
}

// CreateSession inserts a new session into the sessions table.
func (r *PostgresAuthRepository) CreateSession(ctx context.Context, s *domain.Session) error {
	query := `
		INSERT INTO sessions (id, user_id, token_hash, expires_at, created_at, user_agent, ip_address, rotation_counter)
		VALUES ($1, $2, $3, $4, $5, $6, $7::inet, $8)
	`
	ipParam := cleanIP(s.IPAddress)

	_, err := r.db.Pool.Exec(ctx, query,
		s.ID,
		s.UserID,
		s.TokenHash,
		s.ExpiresAt,
		s.CreatedAt,
		s.UserAgent,
		ipParam,
		s.RotationCounter,
	)
	if err != nil {
		return fmt.Errorf("failed to insert session: %w", err)
	}
	return nil
}

// FindByTokenHash looks up a session by either current token_hash or previous_token_hash.
func (r *PostgresAuthRepository) FindByTokenHash(ctx context.Context, hash string) (*domain.Session, error) {
	query := `
		SELECT id, user_id, token_hash, previous_token_hash, rotated_at, revoked_at,
		       user_agent, COALESCE(ip_address::text, ''), rotation_counter, expires_at, created_at
		FROM sessions
		WHERE token_hash = $1 OR previous_token_hash = $1
	`
	var s domain.Session
	var ip string
	err := r.db.Pool.QueryRow(ctx, query, hash).Scan(
		&s.ID,
		&s.UserID,
		&s.TokenHash,
		&s.PreviousTokenHash,
		&s.RotatedAt,
		&s.RevokedAt,
		&s.UserAgent,
		&ip,
		&s.RotationCounter,
		&s.ExpiresAt,
		&s.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrSessionNotFound
	} else if err != nil {
		return nil, fmt.Errorf("failed to query session by hash: %w", err)
	}
	s.IPAddress = ip
	return &s, nil
}

// UpdateSession updates an existing session after token rotation.
func (r *PostgresAuthRepository) UpdateSession(ctx context.Context, s *domain.Session) error {
	query := `
		UPDATE sessions
		SET token_hash = $1,
		    previous_token_hash = $2,
		    rotated_at = $3,
		    expires_at = $4,
		    user_agent = $5,
		    ip_address = $6::inet,
		    rotation_counter = $7
		WHERE id = $8
	`
	ipParam := cleanIP(s.IPAddress)

	res, err := r.db.Pool.Exec(ctx, query,
		s.TokenHash,
		s.PreviousTokenHash,
		s.RotatedAt,
		s.ExpiresAt,
		s.UserAgent,
		ipParam,
		s.RotationCounter,
		s.ID,
	)
	if err != nil {
		return fmt.Errorf("failed to update session: %w", err)
	}
	if res.RowsAffected() == 0 {
		return auth.ErrSessionNotFound
	}
	return nil
}

func cleanIP(raw string) any {
	if raw == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(raw)
	if err == nil {
		raw = host
	}
	if net.ParseIP(raw) != nil {
		return raw
	}
	return nil
}

// RevokeSession marks a session as revoked.
func (r *PostgresAuthRepository) RevokeSession(ctx context.Context, sessionID string) error {
	query := `
		UPDATE sessions
		SET revoked_at = NOW()
		WHERE id = $1
	`
	_, err := r.db.Pool.Exec(ctx, query, sessionID)
	if err != nil {
		return fmt.Errorf("failed to revoke session: %w", err)
	}
	return nil
}

var _ auth.SessionStore = (*PostgresAuthRepository)(nil)

package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pinger defines an interface for checking connectivity.
type Pinger interface {
	Ping(ctx context.Context) error
}

// DB wraps a pgx connection pool.
type DB struct {
	Pool *pgxpool.Pool
}

// NewDB initializes a new PostgreSQL connection pool.
func NewDB(ctx context.Context, dsn string) (*DB, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to parse dsn: %w", err)
	}

	config.MaxConns = 25
	config.MinConns = 2
	config.MaxConnLifetime = time.Hour
	config.MaxConnLifetimeJitter = 5 * time.Minute
	config.MaxConnIdleTime = 30 * time.Minute
	config.HealthCheckPeriod = 30 * time.Second
	config.PingTimeout = 2 * time.Second
	config.ConnConfig.ConnectTimeout = 5 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("failed to create pool: %w", err)
	}

	return &DB{Pool: pool}, nil
}

// Ping checks if PostgreSQL is reachable.
func (db *DB) Ping(ctx context.Context) error {
	if db == nil || db.Pool == nil {
		return fmt.Errorf("database connection pool not initialized")
	}
	return db.Pool.Ping(ctx)
}

// EnsureSchema ensures required database tables and extensions exist on startup,
// serialized with a Postgres transaction-scoped advisory lock for multi-replica safety.
func (db *DB) EnsureSchema(ctx context.Context) error {
	if db == nil || db.Pool == nil {
		return fmt.Errorf("database connection pool not initialized")
	}

	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to start schema transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(728391001)`); err != nil {
		return fmt.Errorf("failed to acquire schema advisory lock: %w", err)
	}

	schema := `
	CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
	CREATE EXTENSION IF NOT EXISTS "pgcrypto";

	CREATE TABLE IF NOT EXISTS users (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		kael_sub VARCHAR(255),
		email VARCHAR(255) NOT NULL UNIQUE,
		name VARCHAR(255) NOT NULL,
		avatar_url TEXT,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	ALTER TABLE users
		ADD COLUMN IF NOT EXISTS kael_sub VARCHAR(255);

	CREATE UNIQUE INDEX IF NOT EXISTS idx_users_kael_sub
		ON users (kael_sub)
		WHERE kael_sub IS NOT NULL;

	CREATE TABLE IF NOT EXISTS sessions (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		token_hash VARCHAR(255) NOT NULL UNIQUE,
		previous_token_hash VARCHAR(64),
		rotated_at TIMESTAMPTZ,
		revoked_at TIMESTAMPTZ,
		user_agent TEXT,
		ip_address INET,
		rotation_counter INT NOT NULL DEFAULT 0,
		expires_at TIMESTAMPTZ NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
	CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);
	CREATE INDEX IF NOT EXISTS idx_sessions_previous_token_hash ON sessions(previous_token_hash)
		WHERE previous_token_hash IS NOT NULL;

	CREATE TABLE IF NOT EXISTS invitations (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		meeting_id UUID NOT NULL,
		room_name VARCHAR(255) NOT NULL DEFAULT '',
		meeting_title VARCHAR(255) NOT NULL DEFAULT '',
		email VARCHAR(255) NOT NULL,
		invited_by UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		token_hash VARCHAR(64),
		status VARCHAR(50) NOT NULL DEFAULT 'pending',
		sent_at TIMESTAMPTZ,
		accepted_at TIMESTAMPTZ,
		accepted_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
		revoked_at TIMESTAMPTZ,
		expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '7 days'),
		last_error TEXT NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	ALTER TABLE invitations
		ADD COLUMN IF NOT EXISTS room_name VARCHAR(255) NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS meeting_title VARCHAR(255) NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS token_hash VARCHAR(64),
		ADD COLUMN IF NOT EXISTS sent_at TIMESTAMPTZ,
		ADD COLUMN IF NOT EXISTS accepted_at TIMESTAMPTZ,
		ADD COLUMN IF NOT EXISTS accepted_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
		ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ,
		ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '7 days'),
		ADD COLUMN IF NOT EXISTS last_error TEXT NOT NULL DEFAULT '',
		ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

	CREATE UNIQUE INDEX IF NOT EXISTS idx_invitations_token_hash
		ON invitations (token_hash)
		WHERE token_hash IS NOT NULL;

	CREATE UNIQUE INDEX IF NOT EXISTS idx_invitations_meeting_email_active
		ON invitations (meeting_id, LOWER(email))
		WHERE status <> 'revoked';

	CREATE INDEX IF NOT EXISTS idx_invitations_meeting_created_at
		ON invitations (meeting_id, created_at DESC);
	`
	if _, err := tx.Exec(ctx, schema); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Close gracefully terminates the connection pool.
func (db *DB) Close() {
	if db != nil && db.Pool != nil {
		db.Pool.Close()
	}
}

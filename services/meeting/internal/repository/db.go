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

// DB wraps a pgx connection pool for the meeting service.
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

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(728391000)`); err != nil {
		return fmt.Errorf("failed to acquire schema advisory lock: %w", err)
	}

	schema := `
	CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
	CREATE EXTENSION IF NOT EXISTS "pgcrypto";

	CREATE TABLE IF NOT EXISTS meetings (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		title VARCHAR(255) NOT NULL,
		description TEXT,
		host_id UUID NOT NULL,
		room_name VARCHAR(255) NOT NULL UNIQUE,
		status VARCHAR(50) NOT NULL DEFAULT 'scheduled',
		allow_screen_share BOOLEAN NOT NULL DEFAULT TRUE,
		access_mode VARCHAR(20) NOT NULL DEFAULT 'open',
		notes_mode VARCHAR(20) NOT NULL DEFAULT 'host_only',
		scheduled_for TIMESTAMPTZ,
		duration_minutes INT NOT NULL DEFAULT 60,
		empty_since TIMESTAMPTZ,
		started_at TIMESTAMPTZ,
		ended_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	ALTER TABLE meetings
		ADD COLUMN IF NOT EXISTS allow_screen_share BOOLEAN NOT NULL DEFAULT TRUE;

	ALTER TABLE meetings
		ADD COLUMN IF NOT EXISTS access_mode VARCHAR(20) NOT NULL DEFAULT 'open';

	ALTER TABLE meetings
		ADD COLUMN IF NOT EXISTS notes_mode VARCHAR(20) NOT NULL DEFAULT 'host_only';

	ALTER TABLE meetings
		ADD COLUMN IF NOT EXISTS scheduled_for TIMESTAMPTZ;

	ALTER TABLE meetings
		ADD COLUMN IF NOT EXISTS duration_minutes INT NOT NULL DEFAULT 60;

	ALTER TABLE meetings
		ADD COLUMN IF NOT EXISTS empty_since TIMESTAMPTZ;

	CREATE INDEX IF NOT EXISTS idx_meetings_active_empty_since
		ON meetings (empty_since)
		WHERE status = 'active' AND empty_since IS NOT NULL;

	CREATE INDEX IF NOT EXISTS idx_meetings_scheduled_effective_time
		ON meetings (COALESCE(scheduled_for, created_at))
		WHERE status = 'scheduled';

	DROP INDEX IF EXISTS idx_meetings_scheduled_created_at;

	CREATE TABLE IF NOT EXISTS participants (
		id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
		meeting_id UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
		user_id UUID NOT NULL,
		role VARCHAR(50) NOT NULL DEFAULT 'attendee',
		joined_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		left_at TIMESTAMPTZ
	);

	CREATE INDEX IF NOT EXISTS idx_participants_meeting_user_open
		ON participants (meeting_id, user_id)
		WHERE left_at IS NULL;

	CREATE INDEX IF NOT EXISTS idx_participants_user_id
		ON participants (user_id);

	CREATE INDEX IF NOT EXISTS idx_meetings_host_created_at
		ON meetings (host_id, created_at DESC);

	CREATE TABLE IF NOT EXISTS meeting_removals (
		meeting_id UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
		user_id UUID NOT NULL,
		removed_by UUID NOT NULL,
		removed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (meeting_id, user_id)
	);

	CREATE TABLE IF NOT EXISTS meeting_join_requests (
		meeting_id UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
		user_id UUID NOT NULL,
		display_name VARCHAR(80) NOT NULL,
		status VARCHAR(20) NOT NULL DEFAULT 'pending',
		decided_by UUID,
		decided_at TIMESTAMPTZ,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (meeting_id, user_id)
	);

	CREATE INDEX IF NOT EXISTS idx_meeting_join_requests_pending
		ON meeting_join_requests (meeting_id, created_at ASC)
		WHERE status = 'pending';

	CREATE TABLE IF NOT EXISTS webhook_events (
		event_id VARCHAR(255) PRIMARY KEY,
		event_type VARCHAR(100) NOT NULL,
		room_name VARCHAR(255) NOT NULL DEFAULT '',
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	CREATE INDEX IF NOT EXISTS idx_webhook_events_created_at
		ON webhook_events (created_at);

	CREATE TABLE IF NOT EXISTS meeting_notes (
		meeting_id UUID PRIMARY KEY REFERENCES meetings(id) ON DELETE CASCADE,
		yjs_state BYTEA,
		content_markdown TEXT NOT NULL DEFAULT '',
		updated_by UUID,
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	);

	CREATE TABLE IF NOT EXISTS meeting_note_editors (
		meeting_id UUID NOT NULL REFERENCES meetings(id) ON DELETE CASCADE,
		user_id UUID NOT NULL,
		granted_by UUID NOT NULL,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		PRIMARY KEY (meeting_id, user_id)
	);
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

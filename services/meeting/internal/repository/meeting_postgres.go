package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"kizuna/meeting/internal/domain"
)

// PostgresRepository implements Repository using PostgreSQL via jackc/pgx/v5.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository creates a new PostgresRepository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

const meetingSelectColumns = `id, title, description, host_id, room_name, status, allow_screen_share, empty_since, started_at, ended_at, created_at, updated_at`

func (r *PostgresRepository) CreateMeeting(ctx context.Context, m *domain.Meeting) error {
	query := `
		INSERT INTO meetings (id, title, description, host_id, room_name, status, allow_screen_share, empty_since, started_at, ended_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`
	_, err := r.pool.Exec(ctx, query,
		m.ID,
		m.Title,
		m.Description,
		m.HostID,
		m.RoomName,
		string(m.Status),
		m.AllowScreenShare,
		m.EmptySince,
		m.StartedAt,
		m.EndedAt,
		m.CreatedAt,
		m.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert meeting: %w", err)
	}
	return nil
}

func scanMeetingRow(row pgx.Row) (*domain.Meeting, error) {
	var m domain.Meeting
	var statusStr string
	err := row.Scan(
		&m.ID,
		&m.Title,
		&m.Description,
		&m.HostID,
		&m.RoomName,
		&statusStr,
		&m.AllowScreenShare,
		&m.EmptySince,
		&m.StartedAt,
		&m.EndedAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrMeetingNotFound
		}
		return nil, err
	}
	m.Status = domain.MeetingStatus(statusStr)
	return &m, nil
}

func scanMeetingRows(rows pgx.Rows) ([]*domain.Meeting, error) {
	var result []*domain.Meeting
	for rows.Next() {
		m, err := scanMeetingRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *PostgresRepository) GetMeetingByID(ctx context.Context, id string) (*domain.Meeting, error) {
	query := `SELECT ` + meetingSelectColumns + ` FROM meetings WHERE id = $1`
	m, err := scanMeetingRow(r.pool.QueryRow(ctx, query, id))
	if err != nil {
		if errors.Is(err, domain.ErrMeetingNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("failed to query meeting by id: %w", err)
	}
	return m, nil
}

func (r *PostgresRepository) GetMeetingByRoomName(ctx context.Context, roomName string) (*domain.Meeting, error) {
	query := `SELECT ` + meetingSelectColumns + ` FROM meetings WHERE room_name = $1`
	m, err := scanMeetingRow(r.pool.QueryRow(ctx, query, roomName))
	if err != nil {
		if errors.Is(err, domain.ErrMeetingNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("failed to query meeting by room name: %w", err)
	}
	return m, nil
}

func (r *PostgresRepository) GetMeetingByIDOrRoomName(ctx context.Context, idOrRoomName string) (*domain.Meeting, error) {
	if domain.IsValidUUID(idOrRoomName) {
		return r.GetMeetingByID(ctx, idOrRoomName)
	}
	if domain.IsValidRoomSlug(idOrRoomName) {
		return r.GetMeetingByRoomName(ctx, idOrRoomName)
	}
	return nil, domain.ErrMeetingNotFound
}

func (r *PostgresRepository) UpdateMeetingStatus(ctx context.Context, id string, status domain.MeetingStatus, startedAt, endedAt *time.Time) error {
	query := `
		UPDATE meetings
		SET status = $2,
		    started_at = COALESCE($3, started_at),
		    ended_at = COALESCE($4, ended_at),
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'ended'
	`
	if status == domain.StatusActive {
		query = `
			UPDATE meetings
			SET status = $2,
			    started_at = COALESCE($3, started_at),
			    ended_at = COALESCE($4, ended_at),
			    empty_since = NULL,
			    updated_at = NOW()
			WHERE id = $1 AND status = 'scheduled'
		`
	}
	res, err := r.pool.Exec(ctx, query, id, string(status), startedAt, endedAt)
	if err != nil {
		return fmt.Errorf("failed to update meeting status: %w", err)
	}
	if res.RowsAffected() == 0 {
		m, lookupErr := r.GetMeetingByID(ctx, id)
		if lookupErr != nil {
			return lookupErr
		}
		if m.Status == domain.StatusEnded {
			return domain.ErrMeetingEnded
		}
		return nil
	}
	return nil
}

func (r *PostgresRepository) UpdateScreenSharePolicy(ctx context.Context, id string, allow bool) error {
	query := `
		UPDATE meetings
		SET allow_screen_share = $2,
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'ended'
	`
	res, err := r.pool.Exec(ctx, query, id, allow)
	if err != nil {
		return fmt.Errorf("failed to update screen share policy: %w", err)
	}
	if res.RowsAffected() == 0 {
		m, lookupErr := r.GetMeetingByID(ctx, id)
		if lookupErr != nil {
			return lookupErr
		}
		if m.Status == domain.StatusEnded {
			return domain.ErrMeetingEnded
		}
		return domain.ErrMeetingNotFound
	}
	return nil
}

func (r *PostgresRepository) RecordParticipantJoin(ctx context.Context, p *domain.Participant) error {
	query := `
		INSERT INTO participants (id, meeting_id, user_id, role, joined_at, left_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	_, err := r.pool.Exec(ctx, query, p.ID, p.MeetingID, p.UserID, p.Role, p.JoinedAt, p.LeftAt)
	if err != nil {
		return fmt.Errorf("failed to insert participant: %w", err)
	}
	return nil
}

func (r *PostgresRepository) RecordParticipantLeave(ctx context.Context, meetingID, userID string, leftAt time.Time) error {
	// Close only the earliest open session within 1s tolerance (handles LiveKit Unix-second truncation
	// without allowing a delayed webhook to close a newer rapid-rejoin row).
	query := `
		UPDATE participants
		SET left_at = $3
		WHERE id = (
			SELECT id FROM participants
			WHERE meeting_id = $1 AND user_id = $2 AND left_at IS NULL AND joined_at <= $4
			ORDER BY joined_at ASC
			LIMIT 1
		)
	`
	_, err := r.pool.Exec(ctx, query, meetingID, userID, leftAt, leftAt.Add(1*time.Second))
	if err != nil {
		return fmt.Errorf("failed to record participant leave: %w", err)
	}
	return nil
}

func (r *PostgresRepository) CloseAllOpenParticipants(ctx context.Context, meetingID string, leftAt time.Time) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE participants SET left_at = $2 WHERE meeting_id = $1 AND left_at IS NULL`,
		meetingID, leftAt,
	)
	if err != nil {
		return fmt.Errorf("failed to close open participants: %w", err)
	}
	return nil
}

func (r *PostgresRepository) RecordParticipantRemoval(ctx context.Context, meetingID, userID, removedBy string, removedAt time.Time) error {
	query := `
		INSERT INTO meeting_removals (meeting_id, user_id, removed_by, removed_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (meeting_id, user_id) DO NOTHING
	`
	_, err := r.pool.Exec(ctx, query, meetingID, userID, removedBy, removedAt)
	if err != nil {
		return fmt.Errorf("failed to record participant removal: %w", err)
	}
	return nil
}

func (r *PostgresRepository) IsParticipantRemoved(ctx context.Context, meetingID, userID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM meeting_removals WHERE meeting_id = $1 AND user_id = $2)`,
		meetingID, userID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check participant removal: %w", err)
	}
	return exists, nil
}

func (r *PostgresRepository) SetMeetingEmptySince(ctx context.Context, meetingID string, emptySince *time.Time) error {
	if emptySince == nil {
		_, err := r.pool.Exec(ctx,
			`UPDATE meetings SET empty_since = NULL, updated_at = NOW() WHERE id = $1 AND status <> 'ended'`,
			meetingID,
		)
		if err != nil {
			return fmt.Errorf("failed to clear meeting empty_since: %w", err)
		}
		return nil
	}
	_, err := r.pool.Exec(ctx,
		`UPDATE meetings SET empty_since = COALESCE(empty_since, $2), updated_at = NOW() WHERE id = $1 AND status = 'active'`,
		meetingID, *emptySince,
	)
	if err != nil {
		return fmt.Errorf("failed to set meeting empty_since: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ClearEmptySinceIfActive(ctx context.Context, meetingID string) (bool, error) {
	res, err := r.pool.Exec(ctx,
		`UPDATE meetings SET empty_since = NULL, updated_at = NOW() WHERE id = $1 AND status = 'active'`,
		meetingID,
	)
	if err != nil {
		return false, fmt.Errorf("failed to clear meeting empty_since: %w", err)
	}
	return res.RowsAffected() > 0, nil
}

func (r *PostgresRepository) MarkMeetingEmptyIfNoActiveParticipants(ctx context.Context, meetingID string, emptySince time.Time) error {
	query := `
		UPDATE meetings
		SET empty_since = COALESCE(empty_since, $2),
		    updated_at = NOW()
		WHERE id = $1
		  AND status = 'active'
		  AND NOT EXISTS (
		      SELECT 1 FROM participants WHERE meeting_id = $1 AND left_at IS NULL
		  )
	`
	if _, err := r.pool.Exec(ctx, query, meetingID, emptySince); err != nil {
		return fmt.Errorf("failed to mark empty meeting: %w", err)
	}
	return nil
}

func (r *PostgresRepository) FindExpiredEmptyMeetings(ctx context.Context, cutoff time.Time, limit int) ([]*domain.Meeting, error) {
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT ` + meetingSelectColumns + `
		FROM meetings
		WHERE status = 'active'
		  AND empty_since IS NOT NULL
		  AND empty_since <= $1
		ORDER BY empty_since ASC
		LIMIT $2
	`
	rows, err := r.pool.Query(ctx, query, cutoff, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to find expired empty meetings: %w", err)
	}
	defer rows.Close()
	return scanMeetingRows(rows)
}

func (r *PostgresRepository) TransitionActiveMeetingToEndedIfStillEmpty(ctx context.Context, meetingID string, cutoff, endedAt time.Time) (bool, error) {
	query := `
		UPDATE meetings
		SET status = 'ended',
		    ended_at = COALESCE(ended_at, $3),
		    updated_at = NOW()
		WHERE id = $1
		  AND status = 'active'
		  AND empty_since IS NOT NULL
		  AND empty_since <= $2
	`
	res, err := r.pool.Exec(ctx, query, meetingID, cutoff, endedAt)
	if err != nil {
		return false, fmt.Errorf("failed to transition empty meeting to ended: %w", err)
	}
	return res.RowsAffected() > 0, nil
}

func (r *PostgresRepository) ExpireStaleScheduledMeetings(ctx context.Context, cutoff, endedAt time.Time) ([]*domain.Meeting, error) {
	query := `
		UPDATE meetings
		SET status = 'ended',
		    ended_at = $2,
		    updated_at = NOW()
		WHERE id IN (
		    SELECT id FROM meetings
		    WHERE status = 'scheduled'
		      AND created_at <= $1
		    LIMIT 500
		)
		RETURNING ` + meetingSelectColumns + `
	`
	rows, err := r.pool.Query(ctx, query, cutoff, endedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to expire stale scheduled meetings: %w", err)
	}
	defer rows.Close()
	return scanMeetingRows(rows)
}

func (r *PostgresRepository) RecordWebhookEvent(ctx context.Context, eventID, eventType, roomName string) (bool, error) {
	res, err := r.pool.Exec(ctx,
		`INSERT INTO webhook_events (event_id, event_type, room_name) VALUES ($1, $2, $3) ON CONFLICT (event_id) DO NOTHING`,
		eventID, eventType, roomName,
	)
	if err != nil {
		return false, fmt.Errorf("failed to record webhook event: %w", err)
	}
	return res.RowsAffected() > 0, nil
}

func (r *PostgresRepository) HasWebhookEvent(ctx context.Context, eventID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM webhook_events WHERE event_id = $1)`, eventID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check webhook event: %w", err)
	}
	return exists, nil
}

func (r *PostgresRepository) PruneOldWebhookEvents(ctx context.Context, olderThan time.Time) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM webhook_events WHERE created_at < $1`, olderThan)
	if err != nil {
		return fmt.Errorf("failed to prune old webhook events: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListMeetingsForUser(ctx context.Context, userID string, limit int) ([]*domain.Meeting, error) {
	if limit <= 0 {
		limit = 20
	}
	query := `
		SELECT ` + meetingSelectColumns + `
		FROM meetings
		WHERE host_id = $1
		   OR (
		       id IN (SELECT meeting_id FROM participants WHERE user_id = $1)
		       AND id NOT IN (SELECT meeting_id FROM meeting_removals WHERE user_id = $1)
		   )
		ORDER BY created_at DESC
		LIMIT $2
	`
	rows, err := r.pool.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list meetings: %w", err)
	}
	defer rows.Close()
	return scanMeetingRows(rows)
}

func (r *PostgresRepository) GetUserDisplayName(ctx context.Context, userID string) (string, error) {
	var name string
	err := r.pool.QueryRow(ctx, `SELECT name FROM users WHERE id = $1`, userID).Scan(&name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("failed to query user display name: %w", err)
	}
	return name, nil
}

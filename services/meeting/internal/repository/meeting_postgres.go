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

func (r *PostgresRepository) CreateMeeting(ctx context.Context, m *domain.Meeting) error {
	query := `
		INSERT INTO meetings (id, title, description, host_id, room_name, status, started_at, ended_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	_, err := r.pool.Exec(ctx, query,
		m.ID,
		m.Title,
		m.Description,
		m.HostID,
		m.RoomName,
		string(m.Status),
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

func (r *PostgresRepository) GetMeetingByID(ctx context.Context, id string) (*domain.Meeting, error) {
	query := `
		SELECT id, title, description, host_id, room_name, status, started_at, ended_at, created_at, updated_at
		FROM meetings
		WHERE id = $1
	`
	var m domain.Meeting
	var statusStr string
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&m.ID,
		&m.Title,
		&m.Description,
		&m.HostID,
		&m.RoomName,
		&statusStr,
		&m.StartedAt,
		&m.EndedAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrMeetingNotFound
		}
		return nil, fmt.Errorf("failed to query meeting by id: %w", err)
	}
	m.Status = domain.MeetingStatus(statusStr)
	return &m, nil
}

func (r *PostgresRepository) GetMeetingByRoomName(ctx context.Context, roomName string) (*domain.Meeting, error) {
	query := `
		SELECT id, title, description, host_id, room_name, status, started_at, ended_at, created_at, updated_at
		FROM meetings
		WHERE room_name = $1
	`
	var m domain.Meeting
	var statusStr string
	err := r.pool.QueryRow(ctx, query, roomName).Scan(
		&m.ID,
		&m.Title,
		&m.Description,
		&m.HostID,
		&m.RoomName,
		&statusStr,
		&m.StartedAt,
		&m.EndedAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrMeetingNotFound
		}
		return nil, fmt.Errorf("failed to query meeting by room name: %w", err)
	}
	m.Status = domain.MeetingStatus(statusStr)
	return &m, nil
}

func (r *PostgresRepository) GetMeetingByIDOrRoomName(ctx context.Context, idOrRoomName string) (*domain.Meeting, error) {
	query := `
		SELECT id, title, description, host_id, room_name, status, started_at, ended_at, created_at, updated_at
		FROM meetings
		WHERE room_name = $1 OR id::text = $1
		LIMIT 1
	`
	var m domain.Meeting
	var statusStr string
	err := r.pool.QueryRow(ctx, query, idOrRoomName).Scan(
		&m.ID,
		&m.Title,
		&m.Description,
		&m.HostID,
		&m.RoomName,
		&statusStr,
		&m.StartedAt,
		&m.EndedAt,
		&m.CreatedAt,
		&m.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrMeetingNotFound
		}
		return nil, fmt.Errorf("failed to query meeting by identifier: %w", err)
	}
	m.Status = domain.MeetingStatus(statusStr)
	return &m, nil
}

func (r *PostgresRepository) UpdateMeetingStatus(ctx context.Context, id string, status domain.MeetingStatus, startedAt, endedAt *time.Time) error {
	query := `
		UPDATE meetings
		SET status = $2,
		    started_at = COALESCE($3, started_at),
		    ended_at = COALESCE($4, ended_at),
		    updated_at = NOW()
		WHERE id = $1
	`
	res, err := r.pool.Exec(ctx, query, id, string(status), startedAt, endedAt)
	if err != nil {
		return fmt.Errorf("failed to update meeting status: %w", err)
	}
	if res.RowsAffected() == 0 {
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
	query := `
		UPDATE participants
		SET left_at = $3
		WHERE meeting_id = $1 AND user_id = $2 AND left_at IS NULL
	`
	_, err := r.pool.Exec(ctx, query, meetingID, userID, leftAt)
	if err != nil {
		return fmt.Errorf("failed to record participant leave: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListMeetingsForUser(ctx context.Context, userID string, limit int) ([]*domain.Meeting, error) {
	if limit <= 0 {
		limit = 20
	}
	query := `
		SELECT id, title, description, host_id, room_name, status, started_at, ended_at, created_at, updated_at
		FROM meetings
		WHERE host_id = $1 OR id IN (SELECT meeting_id FROM participants WHERE user_id = $1)
		ORDER BY created_at DESC
		LIMIT $2
	`
	rows, err := r.pool.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list meetings: %w", err)
	}
	defer rows.Close()

	var result []*domain.Meeting
	for rows.Next() {
		var m domain.Meeting
		var statusStr string
		err := rows.Scan(
			&m.ID,
			&m.Title,
			&m.Description,
			&m.HostID,
			&m.RoomName,
			&statusStr,
			&m.StartedAt,
			&m.EndedAt,
			&m.CreatedAt,
			&m.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan meeting: %w", err)
		}
		m.Status = domain.MeetingStatus(statusStr)
		result = append(result, &m)
	}
	return result, nil
}

package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

const meetingSelectColumns = `id, title, description, host_id, room_name, status, allow_screen_share, access_mode, notes_mode, scheduled_for, duration_minutes, empty_since, started_at, ended_at, created_at, updated_at`

func (r *PostgresRepository) CreateMeeting(ctx context.Context, m *domain.Meeting) error {
	duration := m.DurationMinutes
	if duration <= 0 {
		duration = 60
	}
	accessMode := m.AccessMode
	if accessMode == "" {
		accessMode = domain.AccessModeOpen
	}
	notesMode := m.NotesMode
	if notesMode == "" {
		notesMode = domain.NotesModeHostOnly
	}
	query := `
		INSERT INTO meetings (id, title, description, host_id, room_name, status, allow_screen_share, access_mode, notes_mode, scheduled_for, duration_minutes, empty_since, started_at, ended_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
	`
	_, err := r.pool.Exec(ctx, query,
		m.ID,
		m.Title,
		m.Description,
		m.HostID,
		m.RoomName,
		string(m.Status),
		m.AllowScreenShare,
		string(accessMode),
		string(notesMode),
		m.ScheduledFor,
		duration,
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
	var accessModeStr string
	var notesModeStr string
	err := row.Scan(
		&m.ID,
		&m.Title,
		&m.Description,
		&m.HostID,
		&m.RoomName,
		&statusStr,
		&m.AllowScreenShare,
		&accessModeStr,
		&notesModeStr,
		&m.ScheduledFor,
		&m.DurationMinutes,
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
	if accessModeStr == "" {
		m.AccessMode = domain.AccessModeOpen
	} else {
		m.AccessMode = domain.AccessMode(accessModeStr)
	}
	if notesModeStr == "" {
		m.NotesMode = domain.NotesModeHostOnly
	} else {
		m.NotesMode = domain.NotesMode(notesModeStr)
	}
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
	normalized := strings.ToLower(strings.TrimSpace(roomName))
	query := `SELECT ` + meetingSelectColumns + ` FROM meetings WHERE room_name = $1`
	m, err := scanMeetingRow(r.pool.QueryRow(ctx, query, normalized))
	if err != nil {
		if errors.Is(err, domain.ErrMeetingNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("failed to query meeting by room name: %w", err)
	}
	return m, nil
}

func (r *PostgresRepository) GetMeetingByIDOrRoomName(ctx context.Context, idOrRoomName string) (*domain.Meeting, error) {
	normalized := strings.ToLower(strings.TrimSpace(idOrRoomName))
	if domain.IsValidUUID(normalized) {
		return r.GetMeetingByID(ctx, normalized)
	}
	if domain.IsValidRoomSlug(normalized) {
		return r.GetMeetingByRoomName(ctx, normalized)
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

func (r *PostgresRepository) UpdateAccessMode(ctx context.Context, id string, mode domain.AccessMode) error {
	query := `
		UPDATE meetings
		SET access_mode = $2,
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'ended'
	`
	res, err := r.pool.Exec(ctx, query, id, string(mode))
	if err != nil {
		return fmt.Errorf("failed to update access mode: %w", err)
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

func (r *PostgresRepository) HasParticipantJoined(ctx context.Context, meetingID, userID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM participants WHERE meeting_id = $1 AND user_id = $2)`,
		meetingID, userID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check participant history: %w", err)
	}
	return exists, nil
}

func (r *PostgresRepository) RecordParticipantLeave(ctx context.Context, meetingID, userID string, leftAt time.Time) (bool, error) {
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
	res, err := r.pool.Exec(ctx, query, meetingID, userID, leftAt, leftAt.Add(1*time.Second))
	if err != nil {
		return false, fmt.Errorf("failed to record participant leave: %w", err)
	}
	return res.RowsAffected() > 0, nil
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

func (r *PostgresRepository) GetJoinRequest(ctx context.Context, meetingID, userID string) (*domain.JoinRequest, error) {
	var req domain.JoinRequest
	var statusStr string
	err := r.pool.QueryRow(ctx,
		`SELECT meeting_id, user_id, display_name, status, created_at, updated_at
		 FROM meeting_join_requests
		 WHERE meeting_id = $1 AND user_id = $2`,
		meetingID, userID,
	).Scan(&req.MeetingID, &req.UserID, &req.DisplayName, &statusStr, &req.CreatedAt, &req.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to query join request: %w", err)
	}
	req.Status = domain.JoinRequestStatus(statusStr)
	return &req, nil
}

func (r *PostgresRepository) UpsertPendingJoinRequest(ctx context.Context, req *domain.JoinRequest) (bool, error) {
	res, err := r.pool.Exec(ctx,
		`INSERT INTO meeting_join_requests (meeting_id, user_id, display_name, status, created_at, updated_at)
		 VALUES ($1, $2, $3, 'pending', $4, $5)
		 ON CONFLICT (meeting_id, user_id) DO NOTHING`,
		req.MeetingID, req.UserID, req.DisplayName, req.CreatedAt, req.UpdatedAt,
	)
	if err != nil {
		return false, fmt.Errorf("failed to insert join request: %w", err)
	}
	return res.RowsAffected() > 0, nil
}

func (r *PostgresRepository) CountPendingJoinRequests(ctx context.Context, meetingID string) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM meeting_join_requests WHERE meeting_id = $1 AND status = 'pending'`,
		meetingID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count pending join requests: %w", err)
	}
	return count, nil
}

func (r *PostgresRepository) ListPendingJoinRequests(ctx context.Context, meetingID string) ([]*domain.JoinRequest, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT meeting_id, user_id, display_name, status, created_at, updated_at
		 FROM meeting_join_requests
		 WHERE meeting_id = $1 AND status = 'pending'
		 ORDER BY created_at ASC, user_id ASC`,
		meetingID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list pending join requests: %w", err)
	}
	defer rows.Close()

	var result []*domain.JoinRequest
	for rows.Next() {
		var req domain.JoinRequest
		var statusStr string
		if err := rows.Scan(&req.MeetingID, &req.UserID, &req.DisplayName, &statusStr, &req.CreatedAt, &req.UpdatedAt); err != nil {
			return nil, err
		}
		req.Status = domain.JoinRequestStatus(statusStr)
		result = append(result, &req)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *PostgresRepository) DecideJoinRequest(ctx context.Context, meetingID, userID, decidedBy string, status domain.JoinRequestStatus, decidedAt time.Time) (*domain.JoinRequest, error) {
	var req domain.JoinRequest
	var statusStr string
	err := r.pool.QueryRow(ctx,
		`UPDATE meeting_join_requests
		 SET status = $3, decided_by = $4, decided_at = $5, updated_at = $5
		 WHERE meeting_id = $1 AND user_id = $2
		 RETURNING meeting_id, user_id, display_name, status, created_at, updated_at`,
		meetingID, userID, string(status), decidedBy, decidedAt,
	).Scan(&req.MeetingID, &req.UserID, &req.DisplayName, &statusStr, &req.CreatedAt, &req.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrJoinRequestNotFound
		}
		return nil, fmt.Errorf("failed to decide join request: %w", err)
	}
	req.Status = domain.JoinRequestStatus(statusStr)
	return &req, nil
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

func (r *PostgresRepository) EndActiveMeetingIfNoActiveParticipants(ctx context.Context, meetingID string, endedAt time.Time) (bool, error) {
	query := `
		UPDATE meetings
		SET status = 'ended',
		    ended_at = COALESCE(ended_at, $2),
		    empty_since = NULL,
		    updated_at = NOW()
		WHERE id = $1
		  AND status = 'active'
		  AND NOT EXISTS (
		      SELECT 1 FROM participants WHERE meeting_id = $1 AND left_at IS NULL
		  )
	`
	res, err := r.pool.Exec(ctx, query, meetingID, endedAt)
	if err != nil {
		return false, fmt.Errorf("failed to end empty meeting on leave: %w", err)
	}
	return res.RowsAffected() > 0, nil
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
		      AND COALESCE(scheduled_for, created_at) <= $1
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

func (r *PostgresRepository) CountOpenMeetingsByHost(ctx context.Context, hostID string) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM meetings WHERE host_id = $1 AND status <> 'ended'`,
		hostID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count open meetings: %w", err)
	}
	return count, nil
}

func (r *PostgresRepository) ListMeetingsForUser(ctx context.Context, userID string, filter domain.ListMeetingsFilter) ([]*domain.Meeting, int, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	statusClause := ""
	orderBy := "ORDER BY created_at DESC, id DESC"
	switch filter.Status {
	case domain.ListStatusOpen:
		// Exclude unentered instant pre-join drafts (status='scheduled' with scheduled_for IS NULL).
		statusClause = "AND (status = 'active' OR (status = 'scheduled' AND scheduled_for IS NOT NULL))"
		orderBy = "ORDER BY CASE WHEN status = 'active' THEN 0 ELSE 1 END, COALESCE(scheduled_for, created_at) ASC, id ASC"
	case domain.ListStatusEnded:
		statusClause = "AND status = 'ended'"
		orderBy = "ORDER BY COALESCE(ended_at, created_at) DESC, id DESC"
	}

	whereClause := `
		WHERE (
		    host_id = $1
		    OR (
		        id IN (SELECT meeting_id FROM participants WHERE user_id = $1)
		        AND id NOT IN (SELECT meeting_id FROM meeting_removals WHERE user_id = $1)
		    )
		)
		` + statusClause

	var total int
	countQuery := `SELECT COUNT(*) FROM meetings ` + whereClause
	if err := r.pool.QueryRow(ctx, countQuery, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to count meetings: %w", err)
	}

	if total == 0 || offset >= total {
		return []*domain.Meeting{}, total, nil
	}

	query := `
		SELECT ` + meetingSelectColumns + `
		FROM meetings
		` + whereClause + `
		` + orderBy + `
		LIMIT $2 OFFSET $3
	`
	rows, err := r.pool.Query(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list meetings: %w", err)
	}
	defer rows.Close()
	meetings, err := scanMeetingRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return meetings, total, nil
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

func (r *PostgresRepository) UpdateNotesMode(ctx context.Context, id string, mode domain.NotesMode) error {
	query := `
		UPDATE meetings
		SET notes_mode = $2,
		    updated_at = NOW()
		WHERE id = $1 AND status <> 'ended'
	`
	res, err := r.pool.Exec(ctx, query, id, string(mode))
	if err != nil {
		return fmt.Errorf("failed to update notes mode: %w", err)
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

func (r *PostgresRepository) GetMeetingNotes(ctx context.Context, meetingID string) (*domain.MeetingNotes, error) {
	query := `
		SELECT meeting_id, yjs_state, content_markdown, COALESCE(updated_by::text, ''), updated_at
		FROM meeting_notes
		WHERE meeting_id = $1
	`
	var n domain.MeetingNotes
	err := r.pool.QueryRow(ctx, query, meetingID).Scan(
		&n.MeetingID,
		&n.YjsState,
		&n.ContentMarkdown,
		&n.UpdatedBy,
		&n.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to query meeting notes: %w", err)
	}
	return &n, nil
}

func (r *PostgresRepository) UpsertMeetingNotes(ctx context.Context, notes *domain.MeetingNotes) error {
	var updatedBy any
	if strings.TrimSpace(notes.UpdatedBy) != "" {
		updatedBy = notes.UpdatedBy
	}
	updatedAt := notes.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	query := `
		INSERT INTO meeting_notes (meeting_id, yjs_state, content_markdown, updated_by, updated_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (meeting_id) DO UPDATE
		SET yjs_state = EXCLUDED.yjs_state,
		    content_markdown = EXCLUDED.content_markdown,
		    updated_by = EXCLUDED.updated_by,
		    updated_at = EXCLUDED.updated_at
	`
	if _, err := r.pool.Exec(ctx, query, notes.MeetingID, notes.YjsState, notes.ContentMarkdown, updatedBy, updatedAt); err != nil {
		return fmt.Errorf("failed to upsert meeting notes: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListNoteEditors(ctx context.Context, meetingID string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT user_id::text FROM meeting_note_editors WHERE meeting_id = $1 ORDER BY created_at ASC`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to list note editors: %w", err)
	}
	defer rows.Close()

	editors := make([]string, 0)
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("failed to scan note editor: %w", err)
		}
		editors = append(editors, uid)
	}
	return editors, rows.Err()
}

func (r *PostgresRepository) SetNoteEditor(ctx context.Context, meetingID, userID, grantedBy string, canEdit bool) error {
	if !canEdit {
		if _, err := r.pool.Exec(ctx, `DELETE FROM meeting_note_editors WHERE meeting_id = $1 AND user_id = $2`, meetingID, userID); err != nil {
			return fmt.Errorf("failed to revoke note editor: %w", err)
		}
		return nil
	}
	query := `
		INSERT INTO meeting_note_editors (meeting_id, user_id, granted_by, created_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (meeting_id, user_id) DO NOTHING
	`
	if _, err := r.pool.Exec(ctx, query, meetingID, userID, grantedBy); err != nil {
		return fmt.Errorf("failed to grant note editor: %w", err)
	}
	return nil
}

func (r *PostgresRepository) IsNoteEditor(ctx context.Context, meetingID, userID string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meeting_note_editors WHERE meeting_id = $1 AND user_id = $2)`, meetingID, userID).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check note editor: %w", err)
	}
	return exists, nil
}

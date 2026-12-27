package repository

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"kizuna/api/internal/domain"
)

// InvitationRepository defines the persistence seam for meeting invitations.
type InvitationRepository interface {
	UpsertPending(ctx context.Context, inv *domain.Invitation) (*domain.Invitation, bool, error)
	CountActiveByMeeting(ctx context.Context, meetingID string) (int, error)
	ListByMeeting(ctx context.Context, meetingID string) ([]*domain.Invitation, error)
	FindByID(ctx context.Context, id string) (*domain.Invitation, error)
	FindByTokenHash(ctx context.Context, tokenHash string) (*domain.Invitation, error)
	MarkSent(ctx context.Context, id, tokenHash string, sentAt time.Time) error
	MarkFailed(ctx context.Context, id, tokenHash, lastErr string) error
	RotateForResend(ctx context.Context, id, tokenHash string, expiresAt time.Time) (*domain.Invitation, error)
	MarkRevoked(ctx context.Context, id string, revokedAt time.Time) error
	MarkAccepted(ctx context.Context, id, tokenHash, userID string, acceptedAt time.Time) (*domain.Invitation, error)
}

// PostgresInvitationRepository persists invitations in PostgreSQL.
type PostgresInvitationRepository struct {
	db *DB
}

// NewPostgresInvitationRepository constructs a PostgresInvitationRepository.
func NewPostgresInvitationRepository(db *DB) *PostgresInvitationRepository {
	return &PostgresInvitationRepository{db: db}
}

const invitationColumns = `
	id, meeting_id, room_name, meeting_title, email, invited_by,
	COALESCE(token_hash, ''), status, sent_at, accepted_at, accepted_by_user_id,
	revoked_at, expires_at, COALESCE(last_error, ''), created_at, updated_at
`

func scanInvitation(row pgx.Row) (*domain.Invitation, error) {
	var inv domain.Invitation
	err := row.Scan(
		&inv.ID,
		&inv.MeetingID,
		&inv.RoomName,
		&inv.MeetingTitle,
		&inv.Email,
		&inv.InvitedBy,
		&inv.TokenHash,
		&inv.Status,
		&inv.SentAt,
		&inv.AcceptedAt,
		&inv.AcceptedByUserID,
		&inv.RevokedAt,
		&inv.ExpiresAt,
		&inv.LastError,
		&inv.CreatedAt,
		&inv.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrInvitationNotFound
		}
		return nil, err
	}
	return &inv, nil
}

// UpsertPending creates a new pending invitation or updates an existing non-revoked unaccepted
// invitation for (meeting_id, LOWER(email)). Returns (invitation, shouldDispatch, error).
// Already-accepted invitations are returned as-is with shouldDispatch = false.
func (r *PostgresInvitationRepository) UpsertPending(ctx context.Context, inv *domain.Invitation) (*domain.Invitation, bool, error) {
	if r.db == nil || r.db.Pool == nil {
		return nil, false, errors.New("database not initialized")
	}

	// Check existing active invitation for (meeting_id, LOWER(email)) first so already-accepted
	// records are returned untouched without rotating their token or resending.
	existingQuery := `SELECT ` + invitationColumns + `
		FROM invitations
		WHERE meeting_id = $1 AND LOWER(email) = LOWER($2) AND status <> 'revoked'
		LIMIT 1`
	existing, err := scanInvitation(r.db.Pool.QueryRow(ctx, existingQuery, inv.MeetingID, inv.Email))
	if err == nil {
		if existing.Status == domain.InvitationStatusAccepted {
			return existing, false, nil
		}
		updateQuery := `UPDATE invitations
			SET room_name = $2,
			    meeting_title = $3,
			    token_hash = $4,
			    status = 'pending',
			    last_error = '',
			    expires_at = $5,
			    updated_at = NOW()
			WHERE id = $1 AND status NOT IN ('accepted', 'revoked')
			RETURNING ` + invitationColumns
		updated, uerr := scanInvitation(r.db.Pool.QueryRow(ctx, updateQuery,
			existing.ID, inv.RoomName, inv.MeetingTitle, inv.TokenHash, inv.ExpiresAt,
		))
		if uerr != nil {
			if errors.Is(uerr, domain.ErrInvitationNotFound) {
				// Concurrently accepted or revoked; re-read current state.
				refetched, rerr := r.FindByID(ctx, existing.ID)
				if rerr != nil {
					return nil, false, rerr
				}
				return refetched, false, nil
			}
			return nil, false, uerr
		}
		return updated, true, nil
	} else if !errors.Is(err, domain.ErrInvitationNotFound) {
		return nil, false, err
	}

	insertQuery := `INSERT INTO invitations (
			meeting_id, room_name, meeting_title, email, invited_by, token_hash, status, expires_at
		) VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7)
		ON CONFLICT (meeting_id, LOWER(email)) WHERE status <> 'revoked'
		DO UPDATE SET
			room_name = EXCLUDED.room_name,
			meeting_title = EXCLUDED.meeting_title,
			token_hash = CASE WHEN invitations.status = 'accepted' THEN invitations.token_hash ELSE EXCLUDED.token_hash END,
			status = CASE WHEN invitations.status = 'accepted' THEN invitations.status ELSE 'pending' END,
			last_error = CASE WHEN invitations.status = 'accepted' THEN invitations.last_error ELSE '' END,
			expires_at = CASE WHEN invitations.status = 'accepted' THEN invitations.expires_at ELSE EXCLUDED.expires_at END,
			updated_at = NOW()
		RETURNING ` + invitationColumns

	created, err := scanInvitation(r.db.Pool.QueryRow(ctx, insertQuery,
		inv.MeetingID, inv.RoomName, inv.MeetingTitle, strings.ToLower(inv.Email),
		inv.InvitedBy, inv.TokenHash, inv.ExpiresAt,
	))
	if err != nil {
		return nil, false, err
	}
	return created, created.Status == domain.InvitationStatusPending, nil
}

func (r *PostgresInvitationRepository) CountActiveByMeeting(ctx context.Context, meetingID string) (int, error) {
	if r.db == nil || r.db.Pool == nil {
		return 0, errors.New("database not initialized")
	}
	var count int
	err := r.db.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM invitations WHERE meeting_id = $1 AND status <> 'revoked'`,
		meetingID,
	).Scan(&count)
	return count, err
}

func (r *PostgresInvitationRepository) ListByMeeting(ctx context.Context, meetingID string) ([]*domain.Invitation, error) {
	if r.db == nil || r.db.Pool == nil {
		return nil, errors.New("database not initialized")
	}
	rows, err := r.db.Pool.Query(ctx,
		`SELECT `+invitationColumns+` FROM invitations WHERE meeting_id = $1 ORDER BY created_at DESC LIMIT 200`,
		meetingID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]*domain.Invitation, 0)
	for rows.Next() {
		inv, err := scanInvitation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (r *PostgresInvitationRepository) FindByID(ctx context.Context, id string) (*domain.Invitation, error) {
	if r.db == nil || r.db.Pool == nil {
		return nil, errors.New("database not initialized")
	}
	return scanInvitation(r.db.Pool.QueryRow(ctx,
		`SELECT `+invitationColumns+` FROM invitations WHERE id = $1`, id,
	))
}

func (r *PostgresInvitationRepository) FindByTokenHash(ctx context.Context, tokenHash string) (*domain.Invitation, error) {
	if r.db == nil || r.db.Pool == nil {
		return nil, errors.New("database not initialized")
	}
	return scanInvitation(r.db.Pool.QueryRow(ctx,
		`SELECT `+invitationColumns+` FROM invitations WHERE token_hash = $1`, tokenHash,
	))
}

func (r *PostgresInvitationRepository) MarkSent(ctx context.Context, id, tokenHash string, sentAt time.Time) error {
	if r.db == nil || r.db.Pool == nil {
		return errors.New("database not initialized")
	}
	// Match token_hash so a slow earlier SMTP worker never overwrites a rotated resend.
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE invitations
		 SET status = 'sent', sent_at = $3, last_error = '', updated_at = NOW()
		 WHERE id = $1 AND token_hash = $2 AND status = 'pending'`,
		id, tokenHash, sentAt,
	)
	return err
}

func (r *PostgresInvitationRepository) MarkFailed(ctx context.Context, id, tokenHash, lastErr string) error {
	if r.db == nil || r.db.Pool == nil {
		return errors.New("database not initialized")
	}
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE invitations
		 SET status = 'failed', last_error = $3, updated_at = NOW()
		 WHERE id = $1 AND token_hash = $2 AND status = 'pending'`,
		id, tokenHash, lastErr,
	)
	return err
}

func (r *PostgresInvitationRepository) RotateForResend(ctx context.Context, id, tokenHash string, expiresAt time.Time) (*domain.Invitation, error) {
	if r.db == nil || r.db.Pool == nil {
		return nil, errors.New("database not initialized")
	}
	query := `UPDATE invitations
		SET token_hash = $2, status = 'pending', last_error = '', expires_at = $3, updated_at = NOW()
		WHERE id = $1 AND status NOT IN ('accepted', 'revoked')
		RETURNING ` + invitationColumns
	updated, err := scanInvitation(r.db.Pool.QueryRow(ctx, query, id, tokenHash, expiresAt))
	if errors.Is(err, domain.ErrInvitationNotFound) {
		existing, ferr := r.FindByID(ctx, id)
		if ferr != nil {
			return nil, ferr
		}
		if existing.Status == domain.InvitationStatusAccepted {
			return nil, domain.ErrInvitationAlreadyAccepted
		}
		if existing.Status == domain.InvitationStatusRevoked {
			return nil, domain.ErrInvitationRevoked
		}
	}
	return updated, err
}

func (r *PostgresInvitationRepository) MarkRevoked(ctx context.Context, id string, revokedAt time.Time) error {
	if r.db == nil || r.db.Pool == nil {
		return errors.New("database not initialized")
	}
	tag, err := r.db.Pool.Exec(ctx,
		`UPDATE invitations
		 SET status = 'revoked', revoked_at = COALESCE(revoked_at, $2), updated_at = NOW()
		 WHERE id = $1 AND status <> 'accepted'`,
		id, revokedAt,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		existing, ferr := r.FindByID(ctx, id)
		if ferr != nil {
			return ferr
		}
		if existing.Status == domain.InvitationStatusAccepted {
			return domain.ErrInvitationAlreadyAccepted
		}
	}
	return nil
}

func (r *PostgresInvitationRepository) MarkAccepted(ctx context.Context, id, tokenHash, userID string, acceptedAt time.Time) (*domain.Invitation, error) {
	if r.db == nil || r.db.Pool == nil {
		return nil, errors.New("database not initialized")
	}
	// Guard token_hash, revocation, expiry, and single-redeemer binding (idempotent for same user).
	query := `UPDATE invitations
		SET status = 'accepted',
		    accepted_at = COALESCE(accepted_at, $4),
		    accepted_by_user_id = COALESCE(accepted_by_user_id, $3::uuid),
		    updated_at = NOW()
		WHERE id = $1
		  AND token_hash = $2
		  AND status <> 'revoked'
		  AND (accepted_by_user_id IS NULL OR accepted_by_user_id = $3::uuid)
		  AND (status = 'accepted' OR expires_at > $4)
		RETURNING ` + invitationColumns
	accepted, err := scanInvitation(r.db.Pool.QueryRow(ctx, query, id, tokenHash, userID, acceptedAt))
	if errors.Is(err, domain.ErrInvitationNotFound) {
		existing, ferr := r.FindByID(ctx, id)
		if ferr != nil {
			return nil, ferr
		}
		if existing.TokenHash != tokenHash {
			return nil, domain.ErrInvitationNotFound
		}
		if existing.Status == domain.InvitationStatusRevoked {
			return nil, domain.ErrInvitationRevoked
		}
		if existing.Status == domain.InvitationStatusAccepted && existing.AcceptedByUserID != nil && *existing.AcceptedByUserID != userID {
			return nil, domain.ErrInvitationAlreadyAccepted
		}
		if !acceptedAt.Before(existing.ExpiresAt) && existing.Status != domain.InvitationStatusAccepted {
			return nil, domain.ErrInvitationExpired
		}
	}
	return accepted, err
}

// MemoryInvitationRepository is an in-memory InvitationRepository for fast unit tests.
type MemoryInvitationRepository struct {
	mu   sync.RWMutex
	rows map[string]*domain.Invitation
}

// NewMemoryInvitationRepository constructs a MemoryInvitationRepository.
func NewMemoryInvitationRepository() *MemoryInvitationRepository {
	return &MemoryInvitationRepository{
		rows: make(map[string]*domain.Invitation),
	}
}

func cloneInvitation(inv *domain.Invitation) *domain.Invitation {
	if inv == nil {
		return nil
	}
	cp := *inv
	if inv.SentAt != nil {
		t := *inv.SentAt
		cp.SentAt = &t
	}
	if inv.AcceptedAt != nil {
		t := *inv.AcceptedAt
		cp.AcceptedAt = &t
	}
	if inv.AcceptedByUserID != nil {
		u := *inv.AcceptedByUserID
		cp.AcceptedByUserID = &u
	}
	if inv.RevokedAt != nil {
		t := *inv.RevokedAt
		cp.RevokedAt = &t
	}
	return &cp
}

func (m *MemoryInvitationRepository) UpsertPending(_ context.Context, inv *domain.Invitation) (*domain.Invitation, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	emailLower := strings.ToLower(inv.Email)
	for _, existing := range m.rows {
		if existing.MeetingID == inv.MeetingID && strings.EqualFold(existing.Email, emailLower) && existing.Status != domain.InvitationStatusRevoked {
			if existing.Status == domain.InvitationStatusAccepted {
				return cloneInvitation(existing), false, nil
			}
			existing.RoomName = inv.RoomName
			existing.MeetingTitle = inv.MeetingTitle
			existing.TokenHash = inv.TokenHash
			existing.Status = domain.InvitationStatusPending
			existing.LastError = ""
			existing.ExpiresAt = inv.ExpiresAt
			existing.UpdatedAt = now
			return cloneInvitation(existing), true, nil
		}
	}

	cp := cloneInvitation(inv)
	if cp.ID == "" {
		cp.ID = generateUUIDv4()
	}
	cp.Email = emailLower
	cp.Status = domain.InvitationStatusPending
	cp.CreatedAt = now
	cp.UpdatedAt = now
	m.rows[cp.ID] = cp
	return cloneInvitation(cp), true, nil
}

func (m *MemoryInvitationRepository) CountActiveByMeeting(_ context.Context, meetingID string) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, inv := range m.rows {
		if inv.MeetingID == meetingID && inv.Status != domain.InvitationStatusRevoked {
			count++
		}
	}
	return count, nil
}

func (m *MemoryInvitationRepository) ListByMeeting(_ context.Context, meetingID string) ([]*domain.Invitation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*domain.Invitation, 0)
	for _, inv := range m.rows {
		if inv.MeetingID == meetingID {
			out = append(out, cloneInvitation(inv))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (m *MemoryInvitationRepository) FindByID(_ context.Context, id string) (*domain.Invitation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	inv, ok := m.rows[id]
	if !ok {
		return nil, domain.ErrInvitationNotFound
	}
	return cloneInvitation(inv), nil
}

func (m *MemoryInvitationRepository) FindByTokenHash(_ context.Context, tokenHash string) (*domain.Invitation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, inv := range m.rows {
		if inv.TokenHash == tokenHash {
			return cloneInvitation(inv), nil
		}
	}
	return nil, domain.ErrInvitationNotFound
}

func (m *MemoryInvitationRepository) MarkSent(_ context.Context, id, tokenHash string, sentAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.rows[id]
	if !ok {
		return domain.ErrInvitationNotFound
	}
	if inv.Status == domain.InvitationStatusPending && inv.TokenHash == tokenHash {
		inv.Status = domain.InvitationStatusSent
		t := sentAt.UTC()
		inv.SentAt = &t
		inv.LastError = ""
		inv.UpdatedAt = time.Now().UTC()
	}
	return nil
}

func (m *MemoryInvitationRepository) MarkFailed(_ context.Context, id, tokenHash, lastErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.rows[id]
	if !ok {
		return domain.ErrInvitationNotFound
	}
	if inv.Status == domain.InvitationStatusPending && inv.TokenHash == tokenHash {
		inv.Status = domain.InvitationStatusFailed
		inv.LastError = lastErr
		inv.UpdatedAt = time.Now().UTC()
	}
	return nil
}

func (m *MemoryInvitationRepository) RotateForResend(_ context.Context, id, tokenHash string, expiresAt time.Time) (*domain.Invitation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.rows[id]
	if !ok {
		return nil, domain.ErrInvitationNotFound
	}
	if inv.Status == domain.InvitationStatusAccepted {
		return nil, domain.ErrInvitationAlreadyAccepted
	}
	if inv.Status == domain.InvitationStatusRevoked {
		return nil, domain.ErrInvitationRevoked
	}
	inv.TokenHash = tokenHash
	inv.Status = domain.InvitationStatusPending
	inv.LastError = ""
	inv.ExpiresAt = expiresAt
	inv.UpdatedAt = time.Now().UTC()
	return cloneInvitation(inv), nil
}

func (m *MemoryInvitationRepository) MarkRevoked(_ context.Context, id string, revokedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.rows[id]
	if !ok {
		return domain.ErrInvitationNotFound
	}
	if inv.Status == domain.InvitationStatusAccepted {
		return domain.ErrInvitationAlreadyAccepted
	}
	inv.Status = domain.InvitationStatusRevoked
	if inv.RevokedAt == nil {
		t := revokedAt.UTC()
		inv.RevokedAt = &t
	}
	inv.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *MemoryInvitationRepository) MarkAccepted(_ context.Context, id, tokenHash, userID string, acceptedAt time.Time) (*domain.Invitation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.rows[id]
	if !ok || inv.TokenHash != tokenHash {
		return nil, domain.ErrInvitationNotFound
	}
	if inv.Status == domain.InvitationStatusRevoked {
		return nil, domain.ErrInvitationRevoked
	}
	if inv.Status == domain.InvitationStatusAccepted && inv.AcceptedByUserID != nil && *inv.AcceptedByUserID != userID {
		return nil, domain.ErrInvitationAlreadyAccepted
	}
	if inv.Status != domain.InvitationStatusAccepted && !acceptedAt.Before(inv.ExpiresAt) {
		return nil, domain.ErrInvitationExpired
	}
	inv.Status = domain.InvitationStatusAccepted
	if inv.AcceptedAt == nil {
		t := acceptedAt.UTC()
		inv.AcceptedAt = &t
	}
	if inv.AcceptedByUserID == nil {
		u := userID
		inv.AcceptedByUserID = &u
	}
	inv.UpdatedAt = time.Now().UTC()
	return cloneInvitation(inv), nil
}

func generateUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

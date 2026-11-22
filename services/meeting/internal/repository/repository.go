package repository

import (
	"context"
	"sync"
	"time"

	"kizuna/meeting/internal/domain"
)

// Repository defines data access operations for meetings and participants.
type Repository interface {
	CreateMeeting(ctx context.Context, m *domain.Meeting) error
	GetMeetingByID(ctx context.Context, id string) (*domain.Meeting, error)
	GetMeetingByRoomName(ctx context.Context, roomName string) (*domain.Meeting, error)
	GetMeetingByIDOrRoomName(ctx context.Context, idOrRoomName string) (*domain.Meeting, error)
	UpdateMeetingStatus(ctx context.Context, id string, status domain.MeetingStatus, startedAt, endedAt *time.Time) error
	RecordParticipantJoin(ctx context.Context, p *domain.Participant) error
	RecordParticipantLeave(ctx context.Context, meetingID, userID string, leftAt time.Time) error
	ListMeetingsForUser(ctx context.Context, userID string, limit int) ([]*domain.Meeting, error)
}

// MemoryRepository is a thread-safe in-memory implementation of Repository for unit tests and local mocks.
type MemoryRepository struct {
	mu           sync.RWMutex
	meetings     map[string]*domain.Meeting
	byRoomName   map[string]string // roomName -> id
	participants map[string][]*domain.Participant
}

// NewMemoryRepository initializes an empty in-memory repository.
func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		meetings:     make(map[string]*domain.Meeting),
		byRoomName:   make(map[string]string),
		participants: make(map[string][]*domain.Participant),
	}
}

func (r *MemoryRepository) CreateMeeting(ctx context.Context, m *domain.Meeting) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	copy := *m
	r.meetings[m.ID] = &copy
	r.byRoomName[m.RoomName] = m.ID
	return nil
}

func (r *MemoryRepository) GetMeetingByID(ctx context.Context, id string) (*domain.Meeting, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	m, ok := r.meetings[id]
	if !ok {
		return nil, domain.ErrMeetingNotFound
	}
	copy := *m
	return &copy, nil
}

func (r *MemoryRepository) GetMeetingByRoomName(ctx context.Context, roomName string) (*domain.Meeting, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	id, ok := r.byRoomName[roomName]
	if !ok {
		return nil, domain.ErrMeetingNotFound
	}
	m := r.meetings[id]
	copy := *m
	return &copy, nil
}

func (r *MemoryRepository) GetMeetingByIDOrRoomName(ctx context.Context, idOrRoomName string) (*domain.Meeting, error) {
	if m, err := r.GetMeetingByRoomName(ctx, idOrRoomName); err == nil {
		return m, nil
	}
	return r.GetMeetingByID(ctx, idOrRoomName)
}

func (r *MemoryRepository) UpdateMeetingStatus(ctx context.Context, id string, status domain.MeetingStatus, startedAt, endedAt *time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[id]
	if !ok {
		return domain.ErrMeetingNotFound
	}

	m.Status = status
	if startedAt != nil {
		m.StartedAt = startedAt
	}
	if endedAt != nil {
		m.EndedAt = endedAt
	}
	m.UpdatedAt = time.Now()
	return nil
}

func (r *MemoryRepository) RecordParticipantJoin(ctx context.Context, p *domain.Participant) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	copy := *p
	r.participants[p.MeetingID] = append(r.participants[p.MeetingID], &copy)
	return nil
}

func (r *MemoryRepository) RecordParticipantLeave(ctx context.Context, meetingID, userID string, leftAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	list := r.participants[meetingID]
	for _, p := range list {
		if p.UserID == userID && p.LeftAt == nil {
			p.LeftAt = &leftAt
			return nil
		}
	}
	return nil
}

func (r *MemoryRepository) ListMeetingsForUser(ctx context.Context, userID string, limit int) ([]*domain.Meeting, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []*domain.Meeting
	for _, m := range r.meetings {
		if m.HostID == userID {
			copy := *m
			result = append(result, &copy)
		}
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	return result, nil
}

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
	UpdateScreenSharePolicy(ctx context.Context, id string, allow bool) error
	RecordParticipantJoin(ctx context.Context, p *domain.Participant) error
	RecordParticipantLeave(ctx context.Context, meetingID, userID string, leftAt time.Time) error
	CloseAllOpenParticipants(ctx context.Context, meetingID string, leftAt time.Time) error
	RecordParticipantRemoval(ctx context.Context, meetingID, userID, removedBy string, removedAt time.Time) error
	IsParticipantRemoved(ctx context.Context, meetingID, userID string) (bool, error)
	SetMeetingEmptySince(ctx context.Context, meetingID string, emptySince *time.Time) error
	ClearEmptySinceIfActive(ctx context.Context, meetingID string) (bool, error)
	MarkMeetingEmptyIfNoActiveParticipants(ctx context.Context, meetingID string, emptySince time.Time) error
	FindExpiredEmptyMeetings(ctx context.Context, cutoff time.Time, limit int) ([]*domain.Meeting, error)
	TransitionActiveMeetingToEndedIfStillEmpty(ctx context.Context, meetingID string, cutoff, endedAt time.Time) (bool, error)
	ExpireStaleScheduledMeetings(ctx context.Context, cutoff, endedAt time.Time) ([]*domain.Meeting, error)
	RecordWebhookEvent(ctx context.Context, eventID, eventType, roomName string) (bool, error)
	HasWebhookEvent(ctx context.Context, eventID string) (bool, error)
	PruneOldWebhookEvents(ctx context.Context, olderThan time.Time) error
	ListMeetingsForUser(ctx context.Context, userID string, limit int) ([]*domain.Meeting, error)
	GetUserDisplayName(ctx context.Context, userID string) (string, error)
}

// MemoryRepository is a thread-safe in-memory implementation of Repository for unit tests and local mocks.
type MemoryRepository struct {
	mu            sync.RWMutex
	meetings      map[string]*domain.Meeting
	byRoomName    map[string]string // roomName -> id
	participants  map[string][]*domain.Participant
	removals      map[string]map[string]time.Time // meetingID -> userID -> removedAt
	webhookEvents map[string]time.Time            // eventID -> createdAt
	userNames     map[string]string
}

// NewMemoryRepository initializes an empty in-memory repository.
func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		meetings:      make(map[string]*domain.Meeting),
		byRoomName:    make(map[string]string),
		participants:  make(map[string][]*domain.Participant),
		removals:      make(map[string]map[string]time.Time),
		webhookEvents: make(map[string]time.Time),
		userNames:     make(map[string]string),
	}
}

// SetUserDisplayName seeds an authoritative user display name in the in-memory store (for tests).
func (r *MemoryRepository) SetUserDisplayName(userID, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.userNames[userID] = name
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
	if m.Status == domain.StatusEnded {
		return domain.ErrMeetingEnded
	}
	if status == domain.StatusActive && m.Status != domain.StatusScheduled {
		return nil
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

func (r *MemoryRepository) UpdateScreenSharePolicy(_ context.Context, id string, allow bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[id]
	if !ok {
		return domain.ErrMeetingNotFound
	}
	if m.Status == domain.StatusEnded {
		return domain.ErrMeetingEnded
	}
	m.AllowScreenShare = allow
	m.UpdatedAt = time.Now()
	return nil
}

func (r *MemoryRepository) RecordParticipantRemoval(_ context.Context, meetingID, userID, _ string, removedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.removals[meetingID] == nil {
		r.removals[meetingID] = make(map[string]time.Time)
	}
	if _, exists := r.removals[meetingID][userID]; !exists {
		r.removals[meetingID][userID] = removedAt
	}
	return nil
}

func (r *MemoryRepository) IsParticipantRemoved(_ context.Context, meetingID, userID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	_, removed := r.removals[meetingID][userID]
	return removed, nil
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
	cutoff := leftAt.Add(2 * time.Second)
	for _, p := range list {
		if p.UserID == userID && p.LeftAt == nil && !p.JoinedAt.After(cutoff) {
			t := leftAt
			p.LeftAt = &t
		}
	}
	return nil
}

func (r *MemoryRepository) CloseAllOpenParticipants(_ context.Context, meetingID string, leftAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, p := range r.participants[meetingID] {
		if p.LeftAt == nil {
			t := leftAt
			p.LeftAt = &t
		}
	}
	return nil
}

func (r *MemoryRepository) SetMeetingEmptySince(_ context.Context, meetingID string, emptySince *time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[meetingID]
	if !ok {
		return domain.ErrMeetingNotFound
	}
	if m.Status == domain.StatusEnded {
		return nil
	}
	if emptySince == nil {
		m.EmptySince = nil
	} else if m.Status == domain.StatusActive && m.EmptySince == nil {
		t := *emptySince
		m.EmptySince = &t
	}
	m.UpdatedAt = time.Now()
	return nil
}

func (r *MemoryRepository) ClearEmptySinceIfActive(_ context.Context, meetingID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[meetingID]
	if !ok || m.Status != domain.StatusActive {
		return false, nil
	}
	m.EmptySince = nil
	m.UpdatedAt = time.Now()
	return true, nil
}

func (r *MemoryRepository) MarkMeetingEmptyIfNoActiveParticipants(_ context.Context, meetingID string, emptySince time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[meetingID]
	if !ok || m.Status != domain.StatusActive {
		return nil
	}
	for _, p := range r.participants[meetingID] {
		if p.LeftAt == nil {
			return nil
		}
	}
	if m.EmptySince == nil {
		t := emptySince
		m.EmptySince = &t
		m.UpdatedAt = time.Now()
	}
	return nil
}

func (r *MemoryRepository) FindExpiredEmptyMeetings(_ context.Context, cutoff time.Time, limit int) ([]*domain.Meeting, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []*domain.Meeting
	for _, m := range r.meetings {
		if m.Status == domain.StatusActive && m.EmptySince != nil && !m.EmptySince.After(cutoff) {
			cp := *m
			result = append(result, &cp)
			if limit > 0 && len(result) >= limit {
				break
			}
		}
	}
	return result, nil
}

func (r *MemoryRepository) TransitionActiveMeetingToEndedIfStillEmpty(_ context.Context, meetingID string, cutoff, endedAt time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[meetingID]
	if !ok || m.Status != domain.StatusActive || m.EmptySince == nil || m.EmptySince.After(cutoff) {
		return false, nil
	}
	m.Status = domain.StatusEnded
	t := endedAt
	if m.EndedAt == nil {
		m.EndedAt = &t
	}
	m.UpdatedAt = time.Now()
	return true, nil
}

func (r *MemoryRepository) ExpireStaleScheduledMeetings(_ context.Context, cutoff, endedAt time.Time) ([]*domain.Meeting, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var expired []*domain.Meeting
	for _, m := range r.meetings {
		if m.Status == domain.StatusScheduled && !m.CreatedAt.After(cutoff) {
			m.Status = domain.StatusEnded
			t := endedAt
			m.EndedAt = &t
			m.UpdatedAt = time.Now()
			cp := *m
			expired = append(expired, &cp)
		}
	}
	return expired, nil
}

func (r *MemoryRepository) RecordWebhookEvent(_ context.Context, eventID, _, _ string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.webhookEvents[eventID]; exists {
		return false, nil
	}
	r.webhookEvents[eventID] = time.Now().UTC()
	return true, nil
}

func (r *MemoryRepository) HasWebhookEvent(_ context.Context, eventID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	_, exists := r.webhookEvents[eventID]
	return exists, nil
}

func (r *MemoryRepository) PruneOldWebhookEvents(_ context.Context, olderThan time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for id, ts := range r.webhookEvents {
		if ts.Before(olderThan) {
			delete(r.webhookEvents, id)
		}
	}
	return nil
}

func (r *MemoryRepository) ListMeetingsForUser(ctx context.Context, userID string, limit int) ([]*domain.Meeting, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []*domain.Meeting
	for _, m := range r.meetings {
		if m.HostID != userID {
			if _, removed := r.removals[m.ID][userID]; removed {
				continue
			}
			joined := false
			for _, p := range r.participants[m.ID] {
				if p.UserID == userID {
					joined = true
					break
				}
			}
			if !joined {
				continue
			}
		}
		copy := *m
		result = append(result, &copy)
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	return result, nil
}

func (r *MemoryRepository) GetUserDisplayName(_ context.Context, userID string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.userNames[userID], nil
}

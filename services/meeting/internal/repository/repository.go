package repository

import (
	"context"
	"sort"
	"strings"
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
	UpdateAccessMode(ctx context.Context, id string, mode domain.AccessMode) error
	UpdateNotesMode(ctx context.Context, id string, mode domain.NotesMode) error
	GetMeetingNotes(ctx context.Context, meetingID string) (*domain.MeetingNotes, error)
	UpsertMeetingNotes(ctx context.Context, notes *domain.MeetingNotes) error
	ListNoteEditors(ctx context.Context, meetingID string) ([]string, error)
	SetNoteEditor(ctx context.Context, meetingID, userID, grantedBy string, canEdit bool) error
	IsNoteEditor(ctx context.Context, meetingID, userID string) (bool, error)
	RecordParticipantJoin(ctx context.Context, p *domain.Participant) error
	HasParticipantJoined(ctx context.Context, meetingID, userID string) (bool, error)
	RecordParticipantLeave(ctx context.Context, meetingID, userID string, leftAt time.Time) (bool, error)
	CloseAllOpenParticipants(ctx context.Context, meetingID string, leftAt time.Time) error
	RecordParticipantRemoval(ctx context.Context, meetingID, userID, removedBy string, removedAt time.Time) error
	IsParticipantRemoved(ctx context.Context, meetingID, userID string) (bool, error)
	GetJoinRequest(ctx context.Context, meetingID, userID string) (*domain.JoinRequest, error)
	UpsertPendingJoinRequest(ctx context.Context, req *domain.JoinRequest) (bool, error)
	CountPendingJoinRequests(ctx context.Context, meetingID string) (int, error)
	ListPendingJoinRequests(ctx context.Context, meetingID string) ([]*domain.JoinRequest, error)
	DecideJoinRequest(ctx context.Context, meetingID, userID, decidedBy string, status domain.JoinRequestStatus, decidedAt time.Time) (*domain.JoinRequest, error)
	SetMeetingEmptySince(ctx context.Context, meetingID string, emptySince *time.Time) error
	ClearEmptySinceIfActive(ctx context.Context, meetingID string) (bool, error)
	MarkMeetingEmptyIfNoActiveParticipants(ctx context.Context, meetingID string, emptySince time.Time) error
	EndActiveMeetingIfNoActiveParticipants(ctx context.Context, meetingID string, endedAt time.Time) (bool, error)
	FindExpiredEmptyMeetings(ctx context.Context, cutoff time.Time, limit int) ([]*domain.Meeting, error)
	TransitionActiveMeetingToEndedIfStillEmpty(ctx context.Context, meetingID string, cutoff, endedAt time.Time) (bool, error)
	ExpireStaleScheduledMeetings(ctx context.Context, cutoff, endedAt time.Time) ([]*domain.Meeting, error)
	RecordWebhookEvent(ctx context.Context, eventID, eventType, roomName string) (bool, error)
	HasWebhookEvent(ctx context.Context, eventID string) (bool, error)
	PruneOldWebhookEvents(ctx context.Context, olderThan time.Time) error
	CountOpenMeetingsByHost(ctx context.Context, hostID string) (int, error)
	ListMeetingsForUser(ctx context.Context, userID string, filter domain.ListMeetingsFilter) ([]*domain.Meeting, int, error)
	GetUserDisplayName(ctx context.Context, userID string) (string, error)
}

// MemoryRepository is a thread-safe in-memory implementation of Repository for unit tests and local mocks.
type MemoryRepository struct {
	mu            sync.RWMutex
	meetings      map[string]*domain.Meeting
	byRoomName    map[string]string // roomName -> id
	participants  map[string][]*domain.Participant
	removals      map[string]map[string]time.Time // meetingID -> userID -> removedAt
	joinRequests  map[string]map[string]*domain.JoinRequest
	notes         map[string]*domain.MeetingNotes
	noteEditors   map[string]map[string]time.Time // meetingID -> userID -> createdAt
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
		joinRequests:  make(map[string]map[string]*domain.JoinRequest),
		notes:         make(map[string]*domain.MeetingNotes),
		noteEditors:   make(map[string]map[string]time.Time),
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

	normalized := strings.ToLower(strings.TrimSpace(roomName))
	id, ok := r.byRoomName[normalized]
	if !ok {
		return nil, domain.ErrMeetingNotFound
	}
	m := r.meetings[id]
	copy := *m
	return &copy, nil
}

func (r *MemoryRepository) GetMeetingByIDOrRoomName(ctx context.Context, idOrRoomName string) (*domain.Meeting, error) {
	normalized := strings.ToLower(strings.TrimSpace(idOrRoomName))
	if m, err := r.GetMeetingByRoomName(ctx, normalized); err == nil {
		return m, nil
	}
	return r.GetMeetingByID(ctx, normalized)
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

func (r *MemoryRepository) UpdateAccessMode(_ context.Context, id string, mode domain.AccessMode) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[id]
	if !ok {
		return domain.ErrMeetingNotFound
	}
	if m.Status == domain.StatusEnded {
		return domain.ErrMeetingEnded
	}
	m.AccessMode = mode
	m.UpdatedAt = time.Now()
	return nil
}

func (r *MemoryRepository) HasParticipantJoined(_ context.Context, meetingID, userID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, p := range r.participants[meetingID] {
		if p.UserID == userID {
			return true, nil
		}
	}
	return false, nil
}

func (r *MemoryRepository) GetJoinRequest(_ context.Context, meetingID, userID string) (*domain.JoinRequest, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	req, ok := r.joinRequests[meetingID][userID]
	if !ok {
		return nil, nil
	}
	cp := *req
	return &cp, nil
}

func (r *MemoryRepository) UpsertPendingJoinRequest(_ context.Context, req *domain.JoinRequest) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.joinRequests[req.MeetingID] == nil {
		r.joinRequests[req.MeetingID] = make(map[string]*domain.JoinRequest)
	}
	if _, exists := r.joinRequests[req.MeetingID][req.UserID]; exists {
		return false, nil
	}
	cp := *req
	cp.Status = domain.JoinRequestPending
	r.joinRequests[req.MeetingID][req.UserID] = &cp
	return true, nil
}

func (r *MemoryRepository) CountPendingJoinRequests(_ context.Context, meetingID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	count := 0
	for _, req := range r.joinRequests[meetingID] {
		if req.Status == domain.JoinRequestPending {
			count++
		}
	}
	return count, nil
}

func (r *MemoryRepository) ListPendingJoinRequests(_ context.Context, meetingID string) ([]*domain.JoinRequest, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var result []*domain.JoinRequest
	for _, req := range r.joinRequests[meetingID] {
		if req.Status == domain.JoinRequestPending {
			cp := *req
			result = append(result, &cp)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].CreatedAt.Before(result[j].CreatedAt)
		}
		return result[i].UserID < result[j].UserID
	})
	return result, nil
}

func (r *MemoryRepository) DecideJoinRequest(_ context.Context, meetingID, userID, _ string, status domain.JoinRequestStatus, decidedAt time.Time) (*domain.JoinRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	req, ok := r.joinRequests[meetingID][userID]
	if !ok {
		return nil, domain.ErrJoinRequestNotFound
	}
	req.Status = status
	req.UpdatedAt = decidedAt
	cp := *req
	return &cp, nil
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

func (r *MemoryRepository) RecordParticipantLeave(_ context.Context, meetingID, userID string, leftAt time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	list := r.participants[meetingID]
	cutoff := leftAt.Add(2 * time.Second)
	closed := false
	for _, p := range list {
		if p.UserID == userID && p.LeftAt == nil && !p.JoinedAt.After(cutoff) {
			t := leftAt
			p.LeftAt = &t
			closed = true
		}
	}
	return closed, nil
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

func (r *MemoryRepository) EndActiveMeetingIfNoActiveParticipants(_ context.Context, meetingID string, endedAt time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[meetingID]
	if !ok || m.Status != domain.StatusActive {
		return false, nil
	}
	for _, p := range r.participants[meetingID] {
		if p.LeftAt == nil {
			return false, nil
		}
	}
	t := endedAt
	m.Status = domain.StatusEnded
	if m.EndedAt == nil {
		m.EndedAt = &t
	}
	m.EmptySince = nil
	m.UpdatedAt = time.Now()
	return true, nil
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
		effectiveTime := m.CreatedAt
		if m.ScheduledFor != nil {
			effectiveTime = *m.ScheduledFor
		}
		if m.Status == domain.StatusScheduled && !effectiveTime.After(cutoff) {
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

func (r *MemoryRepository) CountOpenMeetingsByHost(_ context.Context, hostID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	count := 0
	for _, m := range r.meetings {
		if m.HostID == hostID && m.Status != domain.StatusEnded {
			count++
		}
	}
	return count, nil
}

func (r *MemoryRepository) ListMeetingsForUser(_ context.Context, userID string, filter domain.ListMeetingsFilter) ([]*domain.Meeting, int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	var matched []*domain.Meeting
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
		switch filter.Status {
		case domain.ListStatusOpen:
			// Exclude unentered instant pre-join drafts (status='scheduled' with nil ScheduledFor).
			if m.Status == domain.StatusEnded || (m.Status == domain.StatusScheduled && m.ScheduledFor == nil) {
				continue
			}
		case domain.ListStatusEnded:
			if m.Status != domain.StatusEnded {
				continue
			}
		}
		cp := *m
		matched = append(matched, &cp)
	}

	switch filter.Status {
	case domain.ListStatusOpen:
		sort.Slice(matched, func(i, j int) bool {
			ai := matched[i].Status == domain.StatusActive
			aj := matched[j].Status == domain.StatusActive
			if ai != aj {
				return ai
			}
			ti := matched[i].CreatedAt
			if matched[i].ScheduledFor != nil {
				ti = *matched[i].ScheduledFor
			}
			tj := matched[j].CreatedAt
			if matched[j].ScheduledFor != nil {
				tj = *matched[j].ScheduledFor
			}
			if !ti.Equal(tj) {
				return ti.Before(tj)
			}
			return matched[i].ID < matched[j].ID
		})
	case domain.ListStatusEnded:
		sort.Slice(matched, func(i, j int) bool {
			ti := matched[i].CreatedAt
			if matched[i].EndedAt != nil {
				ti = *matched[i].EndedAt
			}
			tj := matched[j].CreatedAt
			if matched[j].EndedAt != nil {
				tj = *matched[j].EndedAt
			}
			if !ti.Equal(tj) {
				return ti.After(tj)
			}
			return matched[i].ID > matched[j].ID
		})
	default:
		sort.Slice(matched, func(i, j int) bool {
			if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
				return matched[i].CreatedAt.After(matched[j].CreatedAt)
			}
			return matched[i].ID > matched[j].ID
		})
	}

	total := len(matched)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []*domain.Meeting{}, total, nil
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	end := total
	if offset+limit < end {
		end = offset + limit
	}
	return matched[offset:end], total, nil
}

func (r *MemoryRepository) GetUserDisplayName(_ context.Context, userID string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.userNames[userID], nil
}

func (r *MemoryRepository) UpdateNotesMode(_ context.Context, id string, mode domain.NotesMode) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.meetings[id]
	if !ok {
		return domain.ErrMeetingNotFound
	}
	if m.Status == domain.StatusEnded {
		return domain.ErrMeetingEnded
	}
	m.NotesMode = mode
	m.UpdatedAt = time.Now().UTC()
	return nil
}

func (r *MemoryRepository) GetMeetingNotes(_ context.Context, meetingID string) (*domain.MeetingNotes, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	n, ok := r.notes[meetingID]
	if !ok {
		return nil, nil
	}
	cp := *n
	if n.YjsState != nil {
		cp.YjsState = append([]byte(nil), n.YjsState...)
	}
	return &cp, nil
}

func (r *MemoryRepository) UpsertMeetingNotes(_ context.Context, notes *domain.MeetingNotes) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	cp := *notes
	if notes.YjsState != nil {
		cp.YjsState = append([]byte(nil), notes.YjsState...)
	}
	if cp.UpdatedAt.IsZero() {
		cp.UpdatedAt = time.Now().UTC()
	}
	r.notes[notes.MeetingID] = &cp
	return nil
}

func (r *MemoryRepository) ListNoteEditors(_ context.Context, meetingID string) ([]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	editors := r.noteEditors[meetingID]
	if len(editors) == 0 {
		return []string{}, nil
	}
	out := make([]string, 0, len(editors))
	for uid := range editors {
		out = append(out, uid)
	}
	sort.Strings(out)
	return out, nil
}

func (r *MemoryRepository) SetNoteEditor(_ context.Context, meetingID, userID, _ string, canEdit bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !canEdit {
		if m, ok := r.noteEditors[meetingID]; ok {
			delete(m, userID)
		}
		return nil
	}
	if r.noteEditors[meetingID] == nil {
		r.noteEditors[meetingID] = make(map[string]time.Time)
	}
	r.noteEditors[meetingID][userID] = time.Now().UTC()
	return nil
}

func (r *MemoryRepository) IsNoteEditor(_ context.Context, meetingID, userID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if m, ok := r.noteEditors[meetingID]; ok {
		_, exists := m[userID]
		return exists, nil
	}
	return false, nil
}

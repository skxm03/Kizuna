package lifecycle_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/events"
	"kizuna/meeting/internal/lifecycle"
	"kizuna/meeting/internal/repository"
)

type fakeSweeperRoomManager struct {
	count        int
	exists       bool
	countErr     error
	deletedRooms []string
	deleteErr    error
}

func (f *fakeSweeperRoomManager) CreateRoom(context.Context, string, uint32, uint32) error {
	return nil
}
func (f *fakeSweeperRoomManager) DeleteRoom(_ context.Context, roomName string) error {
	f.deletedRooms = append(f.deletedRooms, roomName)
	return f.deleteErr
}
func (f *fakeSweeperRoomManager) CountActiveParticipants(context.Context, string) (int, bool, error) {
	return f.count, f.exists, f.countErr
}
func (f *fakeSweeperRoomManager) MuteParticipantAudio(context.Context, string, string) error {
	return nil
}
func (f *fakeSweeperRoomManager) RemoveParticipant(context.Context, string, string) error {
	return nil
}
func (f *fakeSweeperRoomManager) SetAttendeeScreenSharePolicy(context.Context, string, string, bool) error {
	return nil
}

type fakeSweeperPublisher struct {
	events []*events.ControlEvent
}

func (f *fakeSweeperPublisher) Publish(_ context.Context, evt *events.ControlEvent) error {
	cp := *evt
	f.events = append(f.events, &cp)
	return nil
}

func TestSweeper_SweepOnce(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("terminates expired empty active meeting, emits control.meeting_ended, and calls DeleteRoom", func(t *testing.T) {
		repo := repository.NewMemoryRepository()
		rm := &fakeSweeperRoomManager{count: 0, exists: false}
		pub := &fakeSweeperPublisher{}

		emptyAt := time.Now().Add(-6 * time.Minute)
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID:         "m-expired",
			Title:      "Done Sync",
			HostID:     "host-1",
			Status:     domain.StatusActive,
			RoomName:   "exp-room-abc",
			EmptySince: &emptyAt,
			CreatedAt:  time.Now().Add(-1 * time.Hour),
		})

		sweeper := lifecycle.NewSweeper(logger, repo, rm, pub, lifecycle.SweeperConfig{
			GracePeriod:       5 * time.Minute,
			ScheduledTTL:      24 * time.Hour,
			Interval:          30 * time.Second,
			VerifyWithLiveKit: true,
		})
		sweeper.SweepOnce(ctx)

		m, _ := repo.GetMeetingByID(ctx, "m-expired")
		if m.Status != domain.StatusEnded || m.EndedAt == nil {
			t.Fatalf("expected meeting ended, got status=%s ended_at=%v", m.Status, m.EndedAt)
		}
		if len(pub.events) != 1 || pub.events[0].Type != events.TypeMeetingEnded || pub.events[0].Room != "exp-room-abc" {
			t.Fatalf("expected control.meeting_ended published, got %+v", pub.events)
		}
		if len(rm.deletedRooms) != 1 || rm.deletedRooms[0] != "exp-room-abc" {
			t.Fatalf("expected DeleteRoom(exp-room-abc), got %v", rm.deletedRooms)
		}
	})

	t.Run("aborts and clears empty_since when LiveKit reports active participants (dropped webhook guard)", func(t *testing.T) {
		repo := repository.NewMemoryRepository()
		rm := &fakeSweeperRoomManager{count: 2, exists: true}
		pub := &fakeSweeperPublisher{}

		emptyAt := time.Now().Add(-6 * time.Minute)
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID:         "m-occupied",
			Title:      "Still Live",
			HostID:     "host-1",
			Status:     domain.StatusActive,
			RoomName:   "occ-room-abc",
			EmptySince: &emptyAt,
			CreatedAt:  time.Now().Add(-1 * time.Hour),
		})

		sweeper := lifecycle.NewSweeper(logger, repo, rm, pub, lifecycle.SweeperConfig{
			GracePeriod:       5 * time.Minute,
			ScheduledTTL:      24 * time.Hour,
			VerifyWithLiveKit: true,
		})
		sweeper.SweepOnce(ctx)

		m, _ := repo.GetMeetingByID(ctx, "m-occupied")
		if m.Status != domain.StatusActive || m.EmptySince != nil {
			t.Fatalf("expected active with empty_since cleared, got status=%s empty_since=%v", m.Status, m.EmptySince)
		}
		if len(pub.events) != 0 || len(rm.deletedRooms) != 0 {
			t.Fatalf("must not end occupied room: events=%+v deleted=%v", pub.events, rm.deletedRooms)
		}
	})

	t.Run("skips without ending when LiveKit returns transient error", func(t *testing.T) {
		repo := repository.NewMemoryRepository()
		rm := &fakeSweeperRoomManager{countErr: errors.New("livekit 503")}
		pub := &fakeSweeperPublisher{}

		emptyAt := time.Now().Add(-6 * time.Minute)
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID:         "m-retry",
			Title:      "Retry Next Tick",
			HostID:     "host-1",
			Status:     domain.StatusActive,
			RoomName:   "ret-room-abc",
			EmptySince: &emptyAt,
			CreatedAt:  time.Now().Add(-1 * time.Hour),
		})

		sweeper := lifecycle.NewSweeper(logger, repo, rm, pub, lifecycle.SweeperConfig{
			GracePeriod:       5 * time.Minute,
			ScheduledTTL:      24 * time.Hour,
			VerifyWithLiveKit: true,
		})
		sweeper.SweepOnce(ctx)

		m, _ := repo.GetMeetingByID(ctx, "m-retry")
		if m.Status != domain.StatusActive || m.EmptySince == nil {
			t.Fatalf("expected meeting untouched on transient LiveKit error, got status=%s empty_since=%v", m.Status, m.EmptySince)
		}
	})

	t.Run("expires stale scheduled meetings past 24h TTL", func(t *testing.T) {
		repo := repository.NewMemoryRepository()
		pub := &fakeSweeperPublisher{}

		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID:        "m-stale-sched",
			Title:     "Forgotten",
			HostID:    "host-1",
			Status:    domain.StatusScheduled,
			RoomName:  "old-room-xyz",
			CreatedAt: time.Now().Add(-25 * time.Hour),
		})
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID:        "m-fresh-sched",
			Title:     "Upcoming",
			HostID:    "host-1",
			Status:    domain.StatusScheduled,
			RoomName:  "new-room-xyz",
			CreatedAt: time.Now().Add(-2 * time.Hour),
		})

		sweeper := lifecycle.NewSweeper(logger, repo, nil, pub, lifecycle.SweeperConfig{
			GracePeriod:  5 * time.Minute,
			ScheduledTTL: 24 * time.Hour,
		})
		sweeper.SweepOnce(ctx)

		oldM, _ := repo.GetMeetingByID(ctx, "m-stale-sched")
		if oldM.Status != domain.StatusEnded {
			t.Errorf("expected stale scheduled meeting ended, got %s", oldM.Status)
		}
		freshM, _ := repo.GetMeetingByID(ctx, "m-fresh-sched")
		if freshM.Status != domain.StatusScheduled {
			t.Errorf("expected fresh scheduled meeting unchanged, got %s", freshM.Status)
		}
	})
}

package repository_test

import (
	"context"
	"testing"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/repository"
)

func TestMemoryRepository(t *testing.T) {
	repo := repository.NewMemoryRepository()
	ctx := context.Background()

	m := &domain.Meeting{
		ID:          "meeting-1",
		Title:       "General Club Sync",
		Description: "Weekly robotics review",
		HostID:      "host-1",
		Status:      domain.StatusScheduled,
		RoomName:    "abc-defg-hij",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	t.Run("Create and GetMeeting", func(t *testing.T) {
		err := repo.CreateMeeting(ctx, m)
		if err != nil {
			t.Fatalf("failed to create meeting: %v", err)
		}

		// Get by ID
		byID, err := repo.GetMeetingByID(ctx, "meeting-1")
		if err != nil {
			t.Fatalf("failed to get meeting by id: %v", err)
		}
		if byID.Title != m.Title {
			t.Errorf("expected title %s, got %s", m.Title, byID.Title)
		}

		// Get by RoomName
		byRoom, err := repo.GetMeetingByRoomName(ctx, "abc-defg-hij")
		if err != nil {
			t.Fatalf("failed to get meeting by room_name: %v", err)
		}
		if byRoom.ID != m.ID {
			t.Errorf("expected id %s, got %s", m.ID, byRoom.ID)
		}

		// Get by ID or RoomName
		byEither, err := repo.GetMeetingByIDOrRoomName(ctx, "abc-defg-hij")
		if err != nil || byEither.ID != m.ID {
			t.Fatalf("failed to get by either: %v", err)
		}
	})

	t.Run("UpdateMeetingStatus", func(t *testing.T) {
		now := time.Now()
		err := repo.UpdateMeetingStatus(ctx, "meeting-1", domain.StatusActive, &now, nil)
		if err != nil {
			t.Fatalf("failed to update status: %v", err)
		}

		updated, err := repo.GetMeetingByID(ctx, "meeting-1")
		if err != nil {
			t.Fatalf("failed to get updated meeting: %v", err)
		}
		if updated.Status != domain.StatusActive {
			t.Errorf("expected status %s, got %s", domain.StatusActive, updated.Status)
		}
		if updated.StartedAt == nil {
			t.Errorf("expected started_at to be non-nil")
		}
	})

	t.Run("RecordParticipantJoin and Leave", func(t *testing.T) {
		p := &domain.Participant{
			ID:        "part-1",
			MeetingID: "meeting-1",
			UserID:    "user-1",
			Role:      "attendee",
			JoinedAt:  time.Now(),
		}

		err := repo.RecordParticipantJoin(ctx, p)
		if err != nil {
			t.Fatalf("failed to record participant join: %v", err)
		}

		leaveTime := time.Now().Add(10 * time.Minute)
		closed, err := repo.RecordParticipantLeave(ctx, "meeting-1", "user-1", leaveTime)
		if err != nil || !closed {
			t.Fatalf("failed to record participant leave: closed=%v err=%v", closed, err)
		}
	})

	t.Run("UpdateScreenSharePolicy persists policy change", func(t *testing.T) {
		if err := repo.UpdateScreenSharePolicy(ctx, "meeting-1", false); err != nil {
			t.Fatalf("update screen share policy: %v", err)
		}
		got, err := repo.GetMeetingByID(ctx, "meeting-1")
		if err != nil {
			t.Fatalf("get meeting: %v", err)
		}
		if got.AllowScreenShare {
			t.Errorf("expected AllowScreenShare=false")
		}

		if err := repo.UpdateScreenSharePolicy(ctx, "meeting-1", true); err != nil {
			t.Fatalf("re-enable screen share policy: %v", err)
		}
		got, _ = repo.GetMeetingByID(ctx, "meeting-1")
		if !got.AllowScreenShare {
			t.Errorf("expected AllowScreenShare=true")
		}

		if err := repo.UpdateScreenSharePolicy(ctx, "non-existent", false); err != domain.ErrMeetingNotFound {
			t.Errorf("expected ErrMeetingNotFound, got %v", err)
		}
	})

	t.Run("RecordParticipantRemoval and IsParticipantRemoved are idempotent and meeting-scoped", func(t *testing.T) {
		removed, err := repo.IsParticipantRemoved(ctx, "meeting-1", "user-1")
		if err != nil || removed {
			t.Fatalf("expected user-1 not removed initially, got removed=%v err=%v", removed, err)
		}

		now := time.Now()
		if err := repo.RecordParticipantRemoval(ctx, "meeting-1", "user-1", "host-1", now); err != nil {
			t.Fatalf("record removal: %v", err)
		}
		// Idempotent repeat
		if err := repo.RecordParticipantRemoval(ctx, "meeting-1", "user-1", "host-1", now.Add(time.Second)); err != nil {
			t.Fatalf("repeat record removal: %v", err)
		}

		removed, err = repo.IsParticipantRemoved(ctx, "meeting-1", "user-1")
		if err != nil || !removed {
			t.Fatalf("expected user-1 removed in meeting-1, got removed=%v err=%v", removed, err)
		}
		removedOther, err := repo.IsParticipantRemoved(ctx, "meeting-other", "user-1")
		if err != nil || removedOther {
			t.Fatalf("expected user-1 NOT removed in another meeting, got removed=%v err=%v", removedOther, err)
		}
	})

	t.Run("Meeting not found returns ErrMeetingNotFound", func(t *testing.T) {
		_, err := repo.GetMeetingByID(ctx, "non-existent")
		if err != domain.ErrMeetingNotFound {
			t.Errorf("expected ErrMeetingNotFound, got %v", err)
		}
	})

	t.Run("RecordWebhookEvent deduplicates and PruneOldWebhookEvents removes stale rows", func(t *testing.T) {
		inserted, err := repo.RecordWebhookEvent(ctx, "EV_001", "participant_left", "abc-defg-hij")
		if err != nil || !inserted {
			t.Fatalf("expected first RecordWebhookEvent inserted=true, got %v err=%v", inserted, err)
		}
		dup, err := repo.RecordWebhookEvent(ctx, "EV_001", "participant_left", "abc-defg-hij")
		if err != nil || dup {
			t.Fatalf("expected duplicate RecordWebhookEvent inserted=false, got %v err=%v", dup, err)
		}
		if err := repo.PruneOldWebhookEvents(ctx, time.Now().Add(time.Minute)); err != nil {
			t.Fatalf("prune webhook events: %v", err)
		}
		reInserted, err := repo.RecordWebhookEvent(ctx, "EV_001", "participant_left", "abc-defg-hij")
		if err != nil || !reInserted {
			t.Fatalf("expected pruned event id to be insertable again, got %v err=%v", reInserted, err)
		}
	})

	t.Run("EmptySince preserves earliest timestamp, clears on rejoin, and transitions atomically", func(t *testing.T) {
		t1 := time.Now().Add(-10 * time.Minute)
		t2 := time.Now().Add(-2 * time.Minute)

		if err := repo.SetMeetingEmptySince(ctx, "meeting-1", &t1); err != nil {
			t.Fatalf("set empty_since t1: %v", err)
		}
		if err := repo.SetMeetingEmptySince(ctx, "meeting-1", &t2); err != nil {
			t.Fatalf("set empty_since t2: %v", err)
		}
		m, _ := repo.GetMeetingByID(ctx, "meeting-1")
		if m.EmptySince == nil || !m.EmptySince.Equal(t1) {
			t.Fatalf("expected earliest empty_since %v preserved, got %v", t1, m.EmptySince)
		}

		// Clearing empty_since cancels pending expiration
		if err := repo.SetMeetingEmptySince(ctx, "meeting-1", nil); err != nil {
			t.Fatalf("clear empty_since: %v", err)
		}
		cutoff := time.Now().Add(-5 * time.Minute)
		ended, err := repo.TransitionActiveMeetingToEndedIfStillEmpty(ctx, "meeting-1", cutoff, time.Now())
		if err != nil || ended {
			t.Fatalf("expected ended=false when empty_since cleared, got ended=%v err=%v", ended, err)
		}

		// Set expired empty_since again, find via FindExpiredEmptyMeetings, and transition once
		if err := repo.SetMeetingEmptySince(ctx, "meeting-1", &t1); err != nil {
			t.Fatalf("re-set empty_since: %v", err)
		}
		expired, err := repo.FindExpiredEmptyMeetings(ctx, cutoff, 10)
		if err != nil || len(expired) != 1 || expired[0].ID != "meeting-1" {
			t.Fatalf("expected [meeting-1] expired, got %+v err=%v", expired, err)
		}
		ended, err = repo.TransitionActiveMeetingToEndedIfStillEmpty(ctx, "meeting-1", cutoff, time.Now())
		if err != nil || !ended {
			t.Fatalf("expected ended=true on first transition, got %v err=%v", ended, err)
		}
		endedAgain, err := repo.TransitionActiveMeetingToEndedIfStillEmpty(ctx, "meeting-1", cutoff, time.Now())
		if err != nil || endedAgain {
			t.Fatalf("expected ended=false on second transition, got %v err=%v", endedAgain, err)
		}
	})

	t.Run("ExpireStaleScheduledMeetings expires only old scheduled meetings and respects scheduled_for", func(t *testing.T) {
		oldTime := time.Now().Add(-25 * time.Hour)
		freshTime := time.Now().Add(-1 * time.Hour)
		futureSchedule := time.Now().Add(48 * time.Hour)
		pastSchedule := time.Now().Add(-26 * time.Hour)

		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID: "sched-old", Title: "Old", HostID: "host-1", Status: domain.StatusScheduled, RoomName: "old-room-abc", CreatedAt: oldTime, UpdatedAt: oldTime,
		})
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID: "sched-fresh", Title: "Fresh", HostID: "host-1", Status: domain.StatusScheduled, RoomName: "new-room-abc", CreatedAt: freshTime, UpdatedAt: freshTime,
		})
		// Created >24h ago, but scheduled 2 days in the future: must NOT expire
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID: "sched-future", Title: "Future", HostID: "host-1", Status: domain.StatusScheduled, RoomName: "fut-room-abc", ScheduledFor: &futureSchedule, CreatedAt: oldTime, UpdatedAt: oldTime,
		})
		// Scheduled >24h ago: must expire
		_ = repo.CreateMeeting(ctx, &domain.Meeting{
			ID: "sched-missed", Title: "Missed", HostID: "host-1", Status: domain.StatusScheduled, RoomName: "mis-room-abc", ScheduledFor: &pastSchedule, CreatedAt: freshTime, UpdatedAt: freshTime,
		})

		expired, err := repo.ExpireStaleScheduledMeetings(ctx, time.Now().Add(-24*time.Hour), time.Now())
		if err != nil {
			t.Fatalf("expire stale scheduled: %v", err)
		}
		if len(expired) != 2 {
			t.Fatalf("expected 2 expired meetings (sched-old, sched-missed), got %d: %+v", len(expired), expired)
		}
		fresh, _ := repo.GetMeetingByID(ctx, "sched-fresh")
		if fresh.Status != domain.StatusScheduled {
			t.Errorf("expected sched-fresh to remain scheduled, got %s", fresh.Status)
		}
		future, _ := repo.GetMeetingByID(ctx, "sched-future")
		if future.Status != domain.StatusScheduled {
			t.Errorf("expected sched-future to remain scheduled, got %s", future.Status)
		}
	})

	t.Run("ListMeetingsForUser filters by status and paginates with exact total", func(t *testing.T) {
		pRepo := repository.NewMemoryRepository()
		base := time.Now().Add(-10 * time.Hour)
		for i := 0; i < 5; i++ {
			endedAt := base.Add(time.Duration(i) * time.Hour)
			_ = pRepo.CreateMeeting(ctx, &domain.Meeting{
				ID:        "ended-" + string(rune('a'+i)),
				Title:     "Past",
				HostID:    "host-p",
				Status:    domain.StatusEnded,
				RoomName:  "end-room-aa" + string(rune('a'+i)),
				EndedAt:   &endedAt,
				CreatedAt: endedAt,
				UpdatedAt: endedAt,
			})
		}
		sched := time.Now().Add(2 * time.Hour)
		_ = pRepo.CreateMeeting(ctx, &domain.Meeting{
			ID:           "upcoming-1",
			Title:        "Upcoming",
			HostID:       "host-p",
			Status:       domain.StatusScheduled,
			RoomName:     "upc-room-aaa",
			ScheduledFor: &sched,
			CreatedAt:    time.Now(),
			UpdatedAt:    time.Now(),
		})
		// Unentered instant pre-join draft (status=scheduled, ScheduledFor=nil) must NOT appear in open meetings.
		_ = pRepo.CreateMeeting(ctx, &domain.Meeting{
			ID:        "draft-instant-1",
			Title:     "Abandoned Prejoin",
			HostID:    "host-p",
			Status:    domain.StatusScheduled,
			RoomName:  "drf-room-aaa",
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		})
		started := time.Now()
		_ = pRepo.CreateMeeting(ctx, &domain.Meeting{
			ID:        "live-1",
			Title:     "Live Now",
			HostID:    "host-p",
			Status:    domain.StatusActive,
			RoomName:  "liv-room-aaa",
			StartedAt: &started,
			CreatedAt: started,
			UpdatedAt: started,
		})

		active, activeTotal, err := pRepo.ListMeetingsForUser(ctx, "host-p", domain.ListMeetingsFilter{Status: domain.ListStatusOpen, Limit: 10, Offset: 0})
		if err != nil || activeTotal != 2 || len(active) != 2 || active[0].ID != "live-1" || active[1].ID != "upcoming-1" {
			t.Fatalf("expected [live-1, upcoming-1] (excluding unentered draft), got total=%d len=%d items=%+v err=%v", activeTotal, len(active), active, err)
		}

		page1, endedTotal, err := pRepo.ListMeetingsForUser(ctx, "host-p", domain.ListMeetingsFilter{Status: domain.ListStatusEnded, Limit: 2, Offset: 0})
		if err != nil || endedTotal != 5 || len(page1) != 2 {
			t.Fatalf("expected page1 len=2 total=5, got len=%d total=%d err=%v", len(page1), endedTotal, err)
		}
		if page1[0].ID != "ended-e" || page1[1].ID != "ended-d" {
			t.Errorf("expected most recently ended first (ended-e, ended-d), got %s, %s", page1[0].ID, page1[1].ID)
		}

		page3, endedTotal3, err := pRepo.ListMeetingsForUser(ctx, "host-p", domain.ListMeetingsFilter{Status: domain.ListStatusEnded, Limit: 2, Offset: 4})
		if err != nil || endedTotal3 != 5 || len(page3) != 1 || page3[0].ID != "ended-a" {
			t.Fatalf("expected page3 [ended-a] total=5, got len=%d total=%d err=%v", len(page3), endedTotal3, err)
		}
	})
}

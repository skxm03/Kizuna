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
		err = repo.RecordParticipantLeave(ctx, "meeting-1", "user-1", leaveTime)
		if err != nil {
			t.Fatalf("failed to record participant leave: %v", err)
		}
	})

	t.Run("Meeting not found returns ErrMeetingNotFound", func(t *testing.T) {
		_, err := repo.GetMeetingByID(ctx, "non-existent")
		if err != domain.ErrMeetingNotFound {
			t.Errorf("expected ErrMeetingNotFound, got %v", err)
		}
	})
}

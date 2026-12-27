package lifecycle

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"kizuna/meeting/internal/domain"
	"kizuna/meeting/internal/events"
	"kizuna/meeting/internal/livekit"
	"kizuna/meeting/internal/repository"
)

const (
	defaultBatchLimit       = 50
	webhookEventRetention   = 7 * 24 * time.Hour
	emptySweepTimeout       = 10 * time.Second
	scheduledSweepTimeout   = 5 * time.Second
	pruneWebhookTimeout     = 5 * time.Second
	liveKitCheckTimeout     = 2 * time.Second
	maxConcurrentSweepCheck = 5
)

// SweeperConfig configures the background meeting lifecycle sweeper (ADR 0006).
type SweeperConfig struct {
	GracePeriod       time.Duration
	ScheduledTTL      time.Duration
	Interval          time.Duration
	VerifyWithLiveKit bool
}

// Sweeper enforces the Empty-Room Grace Period on active meetings, expires stale
// unstarted scheduled meetings, and prunes old webhook deduplication rows.
type Sweeper struct {
	logger      *slog.Logger
	repo        repository.Repository
	roomManager livekit.RoomManager
	controlPub  events.Publisher
	cfg         SweeperConfig
}

// NewSweeper constructs a Sweeper.
func NewSweeper(
	logger *slog.Logger,
	repo repository.Repository,
	roomManager livekit.RoomManager,
	controlPub events.Publisher,
	cfg SweeperConfig,
) *Sweeper {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.GracePeriod <= 0 {
		cfg.GracePeriod = 5 * time.Minute
	}
	if cfg.ScheduledTTL <= 0 {
		cfg.ScheduledTTL = 24 * time.Hour
	}
	if cfg.Interval <= 0 {
		cfg.Interval = 30 * time.Second
	}
	return &Sweeper{
		logger:      logger,
		repo:        repo,
		roomManager: roomManager,
		controlPub:  controlPub,
		cfg:         cfg,
	}
}

// Run ticks until ctx is cancelled, executing SweepOnce on each interval.
// In-flight sweeps use a detached bounded context so SIGTERM never aborts a meeting
// halfway between Postgres status='ended' and Redis control.meeting_ended / DeleteRoom.
func (s *Sweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.SweepOnce(context.Background())
		}
	}
}

// SweepOnce runs one multi-replica-safe lifecycle sweep pass with isolated per-phase timeouts
// so LiveKit slowness can never starve scheduled-meeting expiration or webhook pruning.
func (s *Sweeper) SweepOnce(ctx context.Context) {
	now := time.Now().UTC()

	emptyCtx, emptyCancel := context.WithTimeout(ctx, emptySweepTimeout)
	s.sweepEmptyActiveMeetings(emptyCtx, now)
	emptyCancel()

	schedCtx, schedCancel := context.WithTimeout(ctx, scheduledSweepTimeout)
	s.sweepStaleScheduledMeetings(schedCtx, now)
	schedCancel()

	pruneCtx, pruneCancel := context.WithTimeout(ctx, pruneWebhookTimeout)
	if err := s.repo.PruneOldWebhookEvents(pruneCtx, now.Add(-webhookEventRetention)); err != nil {
		s.logger.Warn("failed to prune old webhook_events", slog.String("error", err.Error()))
	}
	pruneCancel()
}

func (s *Sweeper) sweepEmptyActiveMeetings(ctx context.Context, now time.Time) {
	cutoff := now.Add(-s.cfg.GracePeriod)
	candidates, err := s.repo.FindExpiredEmptyMeetings(ctx, cutoff, defaultBatchLimit)
	if err != nil {
		s.logger.Warn("sweeper failed to list expired empty meetings", slog.String("error", err.Error()))
		return
	}
	if len(candidates) == 0 {
		return
	}

	sem := make(chan struct{}, maxConcurrentSweepCheck)
	var wg sync.WaitGroup
	for _, m := range candidates {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(meeting *domain.Meeting) {
			defer wg.Done()
			defer func() { <-sem }()
			s.processExpiredEmptyMeeting(ctx, meeting, cutoff, now)
		}(m)
	}
	wg.Wait()
}

func (s *Sweeper) processExpiredEmptyMeeting(ctx context.Context, m *domain.Meeting, cutoff, now time.Time) {
	if ctx.Err() != nil {
		return
	}

	if s.cfg.VerifyWithLiveKit && s.roomManager != nil {
		checkCtx, cancel := context.WithTimeout(ctx, liveKitCheckTimeout)
		count, exists, err := s.roomManager.CountActiveParticipants(checkCtx, m.RoomName)
		cancel()
		if err != nil {
			s.logger.Warn("sweeper skipping meeting due to transient LiveKit occupancy check error",
				slog.String("meeting_id", m.ID),
				slog.String("room_name", m.RoomName),
				slog.String("error", err.Error()),
			)
			return
		}
		if exists && count > 0 {
			s.logger.Info("sweeper aborted termination: LiveKit reports active participants",
				slog.String("meeting_id", m.ID),
				slog.String("room_name", m.RoomName),
				slog.Int("active_participants", count),
			)
			if err := s.repo.SetMeetingEmptySince(ctx, m.ID, nil); err != nil {
				s.logger.Warn("sweeper failed to clear empty_since for occupied room",
					slog.String("meeting_id", m.ID),
					slog.String("error", err.Error()),
				)
			}
			return
		}
	}

	ended, err := s.repo.TransitionActiveMeetingToEndedIfStillEmpty(ctx, m.ID, cutoff, now)
	if err != nil {
		s.logger.Warn("sweeper failed to end empty meeting",
			slog.String("meeting_id", m.ID),
			slog.String("error", err.Error()),
		)
		return
	}
	if !ended {
		return
	}

	s.logger.Info("sweeper ended empty meeting after grace period",
		slog.String("meeting_id", m.ID),
		slog.String("room_name", m.RoomName),
	)

	_ = s.repo.CloseAllOpenParticipants(ctx, m.ID, now)

	if s.controlPub != nil {
		if err := s.controlPub.Publish(ctx, &events.ControlEvent{
			Type:    events.TypeMeetingEnded,
			Room:    m.RoomName,
			ActorID: "system",
		}); err != nil {
			s.logger.Warn("sweeper failed to publish control.meeting_ended",
				slog.String("meeting_id", m.ID),
				slog.String("room_name", m.RoomName),
				slog.String("error", err.Error()),
			)
		}
	}

	if s.roomManager != nil {
		if err := s.roomManager.DeleteRoom(ctx, m.RoomName); err != nil {
			s.logger.Warn("sweeper best-effort DeleteRoom failed",
				slog.String("meeting_id", m.ID),
				slog.String("room_name", m.RoomName),
				slog.String("error", err.Error()),
			)
		}
	}
}

func (s *Sweeper) sweepStaleScheduledMeetings(ctx context.Context, now time.Time) {
	cutoff := now.Add(-s.cfg.ScheduledTTL)
	expired, err := s.repo.ExpireStaleScheduledMeetings(ctx, cutoff, now)
	if err != nil {
		s.logger.Warn("sweeper failed to expire stale scheduled meetings", slog.String("error", err.Error()))
		return
	}
	for _, m := range expired {
		s.logger.Info("sweeper expired unstarted scheduled meeting",
			slog.String("meeting_id", m.ID),
			slog.String("room_name", m.RoomName),
		)
	}
}

package invitation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"sync"
	"time"

	"kizuna/api/internal/domain"
	"kizuna/api/internal/email"
	"kizuna/api/internal/meetingclient"
	"kizuna/api/internal/repository"
)

const (
	MaxBatchSize             = 20
	MaxActivePerMeeting      = 100
	MaxInvitesPerHostPerHour = 100
	inviteRateWindow         = time.Hour
	DefaultInviteTTL         = 7 * 24 * time.Hour
	defaultWorkerCount       = 5
	defaultQueueSize         = 128
	defaultSendTimeout       = 10 * time.Second
	maxStoredErrorLen        = 200
)

// UserLookup reads the inviting user's display name for outgoing emails.
type UserLookup interface {
	GetUserByID(ctx context.Context, id string) (*domain.User, error)
}

// AcceptedInvitation is the PII-free invitation status returned on link redemption.
type AcceptedInvitation struct {
	Status     string     `json:"status"`
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
}

// AcceptResult is returned when an authenticated user redeems an /invite/{token} link.
type AcceptResult struct {
	Invitation AcceptedInvitation         `json:"invitation"`
	Meeting    *meetingclient.MeetingInfo `json:"meeting"`
}

type dispatchJob struct {
	invitationID string
	tokenHash    string
	mail         email.InviteEmail
}

// Service manages Host-issued meeting invitations, token hashing, and bounded async SMTP delivery.
type Service struct {
	repo        repository.InvitationRepository
	users       UserLookup
	meetings    meetingclient.Client
	sender      email.Sender
	frontendURL string
	logger      *slog.Logger
	sendTimeout time.Duration

	jobs          chan dispatchJob
	wg            sync.WaitGroup
	mu            sync.Mutex
	closing       bool
	hostSendTimes map[string][]time.Time
	bgCtx         context.Context
	bgStop        context.CancelFunc
	startOnce     sync.Once
}

// NewService creates an Invitation Service with a fixed bounded async worker pool.
func NewService(
	repo repository.InvitationRepository,
	users UserLookup,
	meetings meetingclient.Client,
	sender email.Sender,
	frontendURL string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	bgCtx, bgStop := context.WithCancel(context.Background())
	s := &Service{
		repo:          repo,
		users:         users,
		meetings:      meetings,
		sender:        sender,
		frontendURL:   strings.TrimRight(strings.TrimSpace(frontendURL), "/"),
		logger:        logger,
		sendTimeout:   defaultSendTimeout,
		jobs:          make(chan dispatchJob, defaultQueueSize),
		hostSendTimes: make(map[string][]time.Time),
		bgCtx:         bgCtx,
		bgStop:        bgStop,
	}
	s.startWorkers()
	return s
}

func (s *Service) startWorkers() {
	s.startOnce.Do(func() {
		for i := 0; i < defaultWorkerCount; i++ {
			s.wg.Add(1)
			go s.workerLoop()
		}
	})
}

func (s *Service) workerLoop() {
	defer s.wg.Done()
	for job := range s.jobs {
		s.processJob(job)
	}
}

func (s *Service) processJob(job dispatchJob) {
	defer func() {
		if rec := recover(); rec != nil {
			s.logger.Error("recovered panic in invitation worker",
				slog.String("invitation_id", job.invitationID),
				slog.Any("panic", rec),
			)
		}
	}()

	if s.sender == nil {
		return
	}

	sendCtx, cancel := context.WithTimeout(s.bgCtx, s.sendTimeout)
	err := s.sender.SendMeetingInvite(sendCtx, job.mail)
	cancel()

	dbCtx, dbCancel := context.WithTimeout(s.bgCtx, 3*time.Second)
	defer dbCancel()

	if err != nil {
		summary := sanitizeErr(err.Error())
		s.logger.Warn("async invitation email delivery failed",
			slog.String("invitation_id", job.invitationID),
			slog.String("room_name", job.mail.RoomName),
			slog.String("error", summary),
		)
		if merr := s.repo.MarkFailed(dbCtx, job.invitationID, job.tokenHash, summary); merr != nil {
			s.logger.Warn("failed to record invitation failure", slog.String("invitation_id", job.invitationID), slog.String("error", merr.Error()))
		}
		return
	}

	if serr := s.repo.MarkSent(dbCtx, job.invitationID, job.tokenHash, time.Now().UTC()); serr != nil {
		s.logger.Warn("failed to record invitation sent status", slog.String("invitation_id", job.invitationID), slog.String("error", serr.Error()))
	}
}

// CreateBatch validates Host ownership, persists pending invitations, and enqueues async email delivery.
func (s *Service) CreateBatch(ctx context.Context, hostUserID, accessToken, meetingIDOrSlug string, rawEmails []string) ([]*domain.Invitation, error) {
	if hostUserID == "" || strings.TrimSpace(meetingIDOrSlug) == "" {
		return nil, fmt.Errorf("%w: meeting_id is required", domain.ErrInvalidInput)
	}

	normalized, err := normalizeAndValidateEmails(rawEmails)
	if err != nil {
		return nil, err
	}

	meeting, err := s.lookupMeeting(ctx, meetingIDOrSlug, accessToken)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != hostUserID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status == "ended" {
		return nil, domain.ErrMeetingEnded
	}

	existingList, err := s.repo.ListByMeeting(ctx, meeting.ID)
	if err != nil {
		return nil, fmt.Errorf("list active invitations: %w", err)
	}
	activeEmails := make(map[string]struct{}, len(existingList))
	for _, inv := range existingList {
		if inv.Status != domain.InvitationStatusRevoked {
			activeEmails[strings.ToLower(inv.Email)] = struct{}{}
		}
	}
	netNew := 0
	for _, addr := range normalized {
		if _, exists := activeEmails[addr]; !exists {
			netNew++
		}
	}
	if len(activeEmails)+netNew > MaxActivePerMeeting {
		return nil, domain.ErrTooManyInvitations
	}
	if !s.allowHostQuota(hostUserID, len(normalized)) {
		return nil, domain.ErrRateLimited
	}

	inviterName, inviterEmail := s.resolveInviter(ctx, hostUserID)
	expiresAt := computeInviteExpiry(meeting.ScheduledFor)

	results := make([]*domain.Invitation, 0, len(normalized))
	toDispatch := make([]dispatchJob, 0, len(normalized))

	for _, addr := range normalized {
		rawToken, tokenHash, err := mintInviteToken()
		if err != nil {
			return nil, fmt.Errorf("mint invite token: %w", err)
		}

		saved, shouldDispatch, err := s.repo.UpsertPending(ctx, &domain.Invitation{
			MeetingID:    meeting.ID,
			RoomName:     meeting.RoomName,
			MeetingTitle: meeting.Title,
			Email:        addr,
			InvitedBy:    hostUserID,
			TokenHash:    tokenHash,
			ExpiresAt:    expiresAt,
		})
		if err != nil {
			return nil, fmt.Errorf("persist invitation for %s: %w", addr, err)
		}
		results = append(results, saved)

		if shouldDispatch {
			toDispatch = append(toDispatch, s.buildInviteJob(saved.ID, tokenHash, saved.Email, rawToken, inviterName, inviterEmail, meeting, 0))
		}
	}

	for _, job := range toDispatch {
		s.enqueueSend(ctx, job)
	}

	return results, nil
}

// ListByMeeting returns all invitations for a meeting (Host only).
func (s *Service) ListByMeeting(ctx context.Context, hostUserID, accessToken, meetingIDOrSlug string) ([]*domain.Invitation, error) {
	if hostUserID == "" || strings.TrimSpace(meetingIDOrSlug) == "" {
		return nil, fmt.Errorf("%w: meeting_id is required", domain.ErrInvalidInput)
	}
	meeting, err := s.lookupMeeting(ctx, meetingIDOrSlug, accessToken)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != hostUserID {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListByMeeting(ctx, meeting.ID)
}

// Resend rotates an unaccepted invitation's token and re-queues async email delivery (Host only).
func (s *Service) Resend(ctx context.Context, hostUserID, accessToken, invitationID string) (*domain.Invitation, error) {
	if hostUserID == "" || !isValidUUID(invitationID) {
		return nil, fmt.Errorf("%w: valid invitation id is required", domain.ErrInvalidInput)
	}
	inv, err := s.repo.FindByID(ctx, invitationID)
	if err != nil {
		return nil, err
	}
	meeting, err := s.lookupMeeting(ctx, inv.MeetingID, accessToken)
	if err != nil {
		return nil, err
	}
	if meeting.HostID != hostUserID {
		return nil, domain.ErrForbidden
	}
	if meeting.Status == "ended" {
		return nil, domain.ErrMeetingEnded
	}
	if inv.Status == domain.InvitationStatusAccepted {
		return nil, domain.ErrInvitationAlreadyAccepted
	}
	if inv.Status == domain.InvitationStatusRevoked {
		return nil, domain.ErrInvitationRevoked
	}

	if !s.allowHostQuota(hostUserID, 1) {
		return nil, domain.ErrRateLimited
	}

	rawToken, tokenHash, err := mintInviteToken()
	if err != nil {
		return nil, fmt.Errorf("mint invite token: %w", err)
	}
	updated, err := s.repo.RotateForResend(ctx, inv.ID, tokenHash, computeInviteExpiry(meeting.ScheduledFor))
	if err != nil {
		return nil, err
	}

	// Strictly bump RFC 5545 SEQUENCE on resend so calendar clients replace the rotated invite link.
	seq := int(time.Since(inv.CreatedAt).Seconds()) + 1
	if seq < 1 {
		seq = 1
	}
	inviterName, inviterEmail := s.resolveInviter(ctx, hostUserID)
	s.enqueueSend(ctx, s.buildInviteJob(updated.ID, tokenHash, updated.Email, rawToken, inviterName, inviterEmail, meeting, seq))
	return updated, nil
}

// Revoke cancels an unaccepted invitation so its Invitation Link can no longer be redeemed (Host only).
func (s *Service) Revoke(ctx context.Context, hostUserID, accessToken, invitationID string) error {
	if hostUserID == "" || !isValidUUID(invitationID) {
		return fmt.Errorf("%w: valid invitation id is required", domain.ErrInvalidInput)
	}
	inv, err := s.repo.FindByID(ctx, invitationID)
	if err != nil {
		return err
	}
	meeting, err := s.lookupMeeting(ctx, inv.MeetingID, accessToken)
	if err != nil {
		return err
	}
	if meeting.HostID != hostUserID {
		return domain.ErrForbidden
	}
	return s.repo.MarkRevoked(ctx, inv.ID, time.Now().UTC())
}

// Accept redeems an opaque Invitation Link for an authenticated user, binding it to the first redeemer.
func (s *Service) Accept(ctx context.Context, userID, accessToken, rawToken string) (*AcceptResult, error) {
	rawToken = strings.TrimSpace(rawToken)
	if userID == "" || rawToken == "" {
		return nil, fmt.Errorf("%w: token is required", domain.ErrInvalidInput)
	}
	tokenHash := HashInviteToken(rawToken)
	inv, err := s.repo.FindByTokenHash(ctx, tokenHash)
	if err != nil {
		return nil, err
	}
	if inv.Status == domain.InvitationStatusRevoked {
		return nil, domain.ErrInvitationRevoked
	}
	if inv.Status == domain.InvitationStatusAccepted && inv.AcceptedByUserID != nil && *inv.AcceptedByUserID != userID {
		return nil, domain.ErrInvitationAlreadyAccepted
	}
	if time.Now().UTC().After(inv.ExpiresAt) && inv.Status != domain.InvitationStatusAccepted {
		return nil, domain.ErrInvitationExpired
	}

	meeting, err := s.lookupMeeting(ctx, inv.MeetingID, accessToken)
	if err != nil {
		return nil, err
	}
	if meeting.Status == "ended" {
		return nil, domain.ErrMeetingEnded
	}

	accepted, err := s.repo.MarkAccepted(ctx, inv.ID, tokenHash, userID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return &AcceptResult{
		Invitation: AcceptedInvitation{
			Status:     accepted.Status,
			AcceptedAt: accepted.AcceptedAt,
		},
		Meeting: meeting,
	}, nil
}

// Shutdown stops accepting new async sends and drains in-flight deliveries until ctx expires.
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if !s.closing {
		s.closing = true
		close(s.jobs)
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		s.bgStop()
		return nil
	case <-ctx.Done():
		s.bgStop()
		<-done
		return ctx.Err()
	}
}

func (s *Service) enqueueSend(ctx context.Context, job dispatchJob) {
	if s.sender == nil {
		return
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		_ = s.repo.MarkFailed(ctx, job.invitationID, job.tokenHash, "service shutting down; click resend")
		return
	}
	select {
	case s.jobs <- job:
		s.mu.Unlock()
	default:
		s.mu.Unlock()
		_ = s.repo.MarkFailed(ctx, job.invitationID, job.tokenHash, "email dispatch queue full; click resend")
	}
}

func (s *Service) lookupMeeting(ctx context.Context, meetingIDOrSlug, bearerToken string) (*meetingclient.MeetingInfo, error) {
	if s.meetings == nil {
		return nil, domain.ErrMeetingServiceUnavailable
	}
	info, err := s.meetings.GetMeeting(ctx, meetingIDOrSlug, bearerToken)
	if err != nil {
		switch {
		case errors.Is(err, meetingclient.ErrMeetingNotFound):
			return nil, domain.ErrMeetingNotFound
		case errors.Is(err, meetingclient.ErrUnauthorized):
			return nil, domain.ErrUnauthorized
		case errors.Is(err, meetingclient.ErrParticipantRemoved):
			return nil, domain.ErrParticipantRemoved
		case errors.Is(err, meetingclient.ErrForbidden):
			return nil, domain.ErrForbidden
		default:
			return nil, fmt.Errorf("%w: %v", domain.ErrMeetingServiceUnavailable, err)
		}
	}
	return info, nil
}

func (s *Service) resolveInviter(ctx context.Context, userID string) (string, string) {
	if s.users == nil {
		return "A Kizuna host", ""
	}
	u, err := s.users.GetUserByID(ctx, userID)
	if err != nil || u == nil {
		return "A Kizuna host", ""
	}
	name := strings.TrimSpace(u.Name)
	if name == "" {
		name = "A Kizuna host"
	}
	return name, strings.TrimSpace(u.Email)
}

func (s *Service) allowHostQuota(hostUserID string, count int) bool {
	if count <= 0 {
		return true
	}
	now := time.Now().UTC()
	cutoff := now.Add(-inviteRateWindow)

	s.mu.Lock()
	defer s.mu.Unlock()

	existing := s.hostSendTimes[hostUserID]
	kept := existing[:0]
	for _, ts := range existing {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept)+count > MaxInvitesPerHostPerHour {
		s.hostSendTimes[hostUserID] = kept
		return false
	}
	for i := 0; i < count; i++ {
		kept = append(kept, now)
	}
	s.hostSendTimes[hostUserID] = kept
	return true
}

func computeInviteExpiry(scheduledFor *time.Time) time.Time {
	expiresAt := time.Now().UTC().Add(DefaultInviteTTL)
	if scheduledFor != nil {
		if postMeetingExpiry := scheduledFor.UTC().Add(24 * time.Hour); postMeetingExpiry.After(expiresAt) {
			expiresAt = postMeetingExpiry
		}
	}
	return expiresAt
}

func (s *Service) buildInviteJob(
	invitationID, tokenHash, recipientEmail, rawToken, inviterName, inviterEmail string,
	meeting *meetingclient.MeetingInfo,
	sequence int,
) dispatchJob {
	return dispatchJob{
		invitationID: invitationID,
		tokenHash:    tokenHash,
		mail: email.InviteEmail{
			To:              recipientEmail,
			MeetingID:       meeting.ID,
			MeetingTitle:    meeting.Title,
			InviterName:     inviterName,
			InviterEmail:    inviterEmail,
			RoomName:        meeting.RoomName,
			InviteLink:      s.buildInviteLink(rawToken),
			ScheduledFor:    meeting.ScheduledFor,
			DurationMinutes: meeting.DurationMinutes,
			Sequence:        sequence,
		},
	}
}

func (s *Service) buildInviteLink(rawToken string) string {
	base := s.frontendURL
	if base == "" {
		base = "http://localhost:5173"
	}
	return fmt.Sprintf("%s/invite/%s", base, rawToken)
}

// HashInviteToken returns the lowercase SHA-256 hex digest of a raw invitation token.
func HashInviteToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func mintInviteToken() (string, string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	// RawURLEncoding matches frontend sanitizeRedirectPath (/^[a-zA-Z0-9/_-]+$/).
	raw := base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashInviteToken(raw), nil
}

func normalizeAndValidateEmails(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: at least one email address is required", domain.ErrInvalidInput)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if strings.ContainsAny(trimmed, "\r\n\x00") {
			return nil, fmt.Errorf("%w: invalid email %q", domain.ErrInvalidInput, trimmed)
		}
		parsed, err := mail.ParseAddress(trimmed)
		if err != nil || parsed.Address == "" || !strings.Contains(parsed.Address, "@") {
			return nil, fmt.Errorf("%w: invalid email %q", domain.ErrInvalidInput, trimmed)
		}
		canonical := strings.ToLower(strings.TrimSpace(parsed.Address))
		if len(canonical) > 254 {
			return nil, fmt.Errorf("%w: email exceeds 254 characters", domain.ErrInvalidInput)
		}
		if _, dup := seen[canonical]; dup {
			continue
		}
		seen[canonical] = struct{}{}
		out = append(out, canonical)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: at least one valid email address is required", domain.ErrInvalidInput)
	}
	if len(out) > MaxBatchSize {
		return nil, fmt.Errorf("%w: maximum %d emails per invitation request", domain.ErrInvalidInput, MaxBatchSize)
	}
	return out, nil
}

func sanitizeErr(msg string) string {
	cleaned := strings.ReplaceAll(strings.ReplaceAll(msg, "\r", " "), "\n", " ")
	if len(cleaned) > maxStoredErrorLen {
		return cleaned[:maxStoredErrorLen]
	}
	return cleaned
}

func isValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

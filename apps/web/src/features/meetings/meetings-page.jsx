import { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import { buildGoogleCalendarUrl, formatScheduledDateTime } from '@/lib/calendar';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { InviteDialog } from './invite-dialog';
import { ScheduleMeetingDialog } from './schedule-meeting-dialog';
import { ArrowRight, Calendar, ChevronLeft, ChevronRight, Copy, Mail, X } from 'lucide-react';

// Non-uniform shrinking stagger (caps at item 5 so long lists never queue)
const ROW_DELAYS = ['0ms', '45ms', '80ms', '105ms', '125ms'];
const PAST_PAGE_SIZE = 10;

function formatMeetingRow(m, user) {
  return {
    id: m.id,
    roomName: m.room_name,
    title: m.title,
    hostId: m.host_id,
    isHost: m.host_id === user?.id,
    host: m.host_id === user?.id ? user?.name || 'You' : 'Host',
    status: m.status,
    scheduledFor: m.scheduled_for || null,
    scheduledLabel: m.scheduled_for ? formatScheduledDateTime(m.scheduled_for) : null,
    durationMinutes: m.duration_minutes || 60,
    startedAt: m.started_at
      ? new Date(m.started_at).toLocaleTimeString([], {
          hour: '2-digit',
          minute: '2-digit',
        })
      : null,
    endedAt: m.ended_at ? new Date(m.ended_at).toLocaleDateString() : null,
    createdAt: new Date(m.created_at).toLocaleDateString(),
  };
}

export function MeetingsPage() {
  const { user } = useAuth();
  const navigate = useNavigate();

  const [title, setTitle] = useState('');
  const [joinCode, setJoinCode] = useState('');
  const [isCreating, setIsCreating] = useState(false);
  const [copiedId, setCopiedId] = useState(null);

  const [activeMeetings, setActiveMeetings] = useState([]);
  const [isLoadingActive, setIsLoadingActive] = useState(true);
  const [activeLoadError, setActiveLoadError] = useState('');

  const [pastMeetings, setPastMeetings] = useState([]);
  const [pastPage, setPastPage] = useState(1);
  const [pastTotal, setPastTotal] = useState(0);
  const [pastHasMore, setPastHasMore] = useState(false);
  const [isLoadingPast, setIsLoadingPast] = useState(true);
  const [pastLoadError, setPastLoadError] = useState('');

  const [createError, setCreateError] = useState('');
  const [joinError, setJoinError] = useState('');
  const [scheduleNotice, setScheduleNotice] = useState(null);
  const [inviteMeeting, setInviteMeeting] = useState(null);
  const [showScheduleDialog, setShowScheduleDialog] = useState(false);

  const activeAbortRef = useRef(null);
  const pastAbortRef = useRef(null);

  const loadActiveMeetings = useCallback(async () => {
    activeAbortRef.current?.abort();
    const controller = new AbortController();
    activeAbortRef.current = controller;

    setIsLoadingActive(true);
    setActiveLoadError('');
    try {
      const res = await apiClient.get('/api/v1/meetings?status=open&limit=50&offset=0', {
        signal: controller.signal,
      });
      if (controller.signal.aborted) return;
      const items = res.data?.meetings || [];
      setActiveMeetings(items.map((m) => formatMeetingRow(m, user)));
    } catch (err) {
      if (controller.signal.aborted || err?.name === 'CanceledError' || err?.code === 'ERR_CANCELED') {
        return;
      }
      setActiveLoadError(normalizeApiError(err, 'Could not load meetings.').message);
    } finally {
      if (activeAbortRef.current === controller && !controller.signal.aborted) {
        setIsLoadingActive(false);
      }
    }
  }, [user]);

  const loadPastMeetings = useCallback(
    async (pageNumber) => {
      pastAbortRef.current?.abort();
      const controller = new AbortController();
      pastAbortRef.current = controller;

      setIsLoadingPast(true);
      setPastLoadError('');
      const offset = (pageNumber - 1) * PAST_PAGE_SIZE;
      try {
        const res = await apiClient.get(
          `/api/v1/meetings?status=ended&limit=${PAST_PAGE_SIZE}&offset=${offset}`,
          { signal: controller.signal }
        );
        if (controller.signal.aborted) return;
        const items = res.data?.meetings || [];
        const total = typeof res.data?.total === 'number' ? res.data.total : items.length;
        if (items.length === 0 && pageNumber > 1 && total > 0) {
          setPastPage(Math.max(1, Math.ceil(total / PAST_PAGE_SIZE)));
          return;
        }
        const hasMore =
          typeof res.data?.has_more === 'boolean'
            ? res.data.has_more
            : offset + items.length < total;
        setPastMeetings(items.map((m) => formatMeetingRow(m, user)));
        setPastTotal(total);
        setPastHasMore(hasMore);
      } catch (err) {
        if (controller.signal.aborted || err?.name === 'CanceledError' || err?.code === 'ERR_CANCELED') {
          return;
        }
        setPastLoadError(normalizeApiError(err, 'Could not load past meetings.').message);
      } finally {
        if (pastAbortRef.current === controller && !controller.signal.aborted) {
          setIsLoadingPast(false);
        }
      }
    },
    [user]
  );

  useEffect(() => {
    loadActiveMeetings();
    return () => activeAbortRef.current?.abort();
  }, [loadActiveMeetings]);

  useEffect(() => {
    loadPastMeetings(pastPage);
    return () => pastAbortRef.current?.abort();
  }, [loadPastMeetings, pastPage]);

  const handleStartMeeting = async (e) => {
    e.preventDefault();
    const meetingTitle = title.trim() || `${user?.name || 'Host'}'s Room`;
    setIsCreating(true);
    setCreateError('');

    try {
      const res = await apiClient.post('/api/v1/meetings', { title: meetingTitle });
      const roomSlug = res.data?.meeting?.room_name || res.data?.meeting?.id;
      if (!roomSlug) {
        setCreateError('The meeting service returned an invalid room identifier.');
        return;
      }
      navigate(`/meetings/${roomSlug}`, { viewTransition: true });
    } catch (err) {
      setCreateError(normalizeApiError(err, 'Could not create meeting. Please try again.').message);
    } finally {
      setIsCreating(false);
    }
  };

  const handleScheduled = ({ meeting, invitedCount, inviteError }) => {
    setTitle('');
    if (inviteError) {
      setScheduleNotice({
        tone: 'warn',
        text: `Scheduled "${meeting.title}", but invites failed: ${inviteError}`,
      });
    } else if (invitedCount > 0) {
      setScheduleNotice({
        tone: 'ok',
        text: `Scheduled "${meeting.title}" and queued ${invitedCount} calendar invitation${invitedCount === 1 ? '' : 's'}.`,
      });
    } else {
      setScheduleNotice({
        tone: 'ok',
        text: `Scheduled "${meeting.title}". Use Invite anytime to email attendees.`,
      });
    }
    loadActiveMeetings();
  };

  const handleJoinByCode = (e) => {
    e.preventDefault();
    setJoinError('');
    const trimmed = joinCode.trim();
    const inviteMatch = trimmed.match(/^(?:https?:\/\/[^/]+)?\/invite\/([A-Za-z0-9_-]+)/);
    if (inviteMatch) {
      navigate(`/invite/${encodeURIComponent(inviteMatch[1])}`, { viewTransition: true });
      return;
    }
    const cleaned = trimmed
      .replace(/^https?:\/\/[^/]+\/meetings\//, '')
      .replace(/[/?#].*$/, '')
      .trim();
    if (cleaned && /^[a-zA-Z0-9-]+$/.test(cleaned)) {
      navigate(`/meetings/${encodeURIComponent(cleaned)}`, { viewTransition: true });
      return;
    }
    setJoinError('Enter a valid room code (e.g. abc-defg-hij) or invite link.');
  };

  const copyInviteLink = (roomSlug) => {
    const url = `${window.location.origin}/meetings/${roomSlug}`;
    navigator.clipboard
      ?.writeText(url)
      ?.then(() => {
        setCopiedId(roomSlug);
        setTimeout(() => setCopiedId(null), 2000);
      })
      .catch(() => {});
  };

  const totalPastPages = Math.max(1, Math.ceil(pastTotal / PAST_PAGE_SIZE));
  const pastRangeStart = pastTotal === 0 ? 0 : (pastPage - 1) * PAST_PAGE_SIZE + 1;
  const pastRangeEnd = Math.min(pastTotal, (pastPage - 1) * PAST_PAGE_SIZE + pastMeetings.length);

  return (
    <div className="space-y-14 py-2 sm:py-4 lg:space-y-24">
      {/* Meetings & Quick Actions */}
      <section className="grid grid-cols-1 gap-10 lg:grid-cols-12 lg:items-start lg:gap-16">
        <div className="lg:sticky lg:top-8 lg:col-span-5">
          <h1 className="font-display text-[clamp(38px,9vw,72px)] leading-[0.98] font-semibold tracking-[-0.015em] text-[var(--ink)]">
            Meetings
          </h1>

          {/* Start or schedule a meeting */}
          <form onSubmit={handleStartMeeting} className="mt-6 space-y-3 sm:mt-10">
            <input
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Meeting title (optional)"
              aria-label="Meeting title"
              className="h-12 w-full border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] sm:text-sm"
            />
            <button
              type="submit"
              disabled={isCreating}
              className="btn-hanko flex min-h-[52px] w-full cursor-pointer items-center justify-between bg-[var(--red)] px-5 font-ui text-base font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60 sm:text-sm"
            >
              <span>{isCreating ? 'Creating...' : 'New meeting'}</span>
              <ArrowRight className="btn-hanko-arrow h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => setShowScheduleDialog(true)}
              className="btn-hanko flex min-h-[48px] w-full cursor-pointer items-center justify-between border border-[var(--rule-strong)] bg-transparent px-5 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
            >
              <span>Schedule for later</span>
              <Calendar className="h-4 w-4 text-[var(--ink2)]" />
            </button>
            {createError && (
              <p role="alert" className="font-ui text-xs text-[var(--red-text)]">
                {createError}
              </p>
            )}
          </form>

          {/* Join by code or link */}
          <form onSubmit={handleJoinByCode} className="mt-4 space-y-2 sm:mt-6">
            <div className="flex gap-2">
              <input
                type="text"
                value={joinCode}
                onChange={(e) => {
                  setJoinCode(e.target.value);
                  if (joinError) setJoinError('');
                }}
                placeholder="Enter a room name or link"
                aria-label="Room name or link"
                className="h-12 min-w-0 flex-1 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] sm:text-sm"
              />
              <button
                type="submit"
                disabled={!joinCode.trim()}
                className="btn-hanko h-12 shrink-0 cursor-pointer border border-[var(--rule-strong)] bg-transparent px-5 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
              >
                Join
              </button>
            </div>
            {joinError && (
              <p role="alert" className="font-ui text-xs text-[var(--red-text)]">
                {joinError}
              </p>
            )}
          </form>
        </div>

        {/* Active & Scheduled List */}
        <div className="lg:col-span-7">
          {scheduleNotice && (
            <div
              role={scheduleNotice.tone === 'warn' ? 'alert' : 'status'}
              className="mb-6 flex items-start justify-between gap-3 border border-[var(--rule-strong)] bg-[var(--s1)] px-4 py-3 text-xs"
            >
              <span
                className={
                  scheduleNotice.tone === 'warn' ? 'text-[var(--red-text)]' : 'text-[var(--ink)]'
                }
              >
                {scheduleNotice.text}
              </span>
              <button
                type="button"
                onClick={() => setScheduleNotice(null)}
                aria-label="Dismiss notification"
                className="shrink-0 cursor-pointer text-[var(--ink2)] hover:text-[var(--ink)]"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
          )}

          {isLoadingActive ? (
            <div className="py-12">
              <EnsoLoader size="sm" label="Loading meetings..." />
            </div>
          ) : activeLoadError ? (
            <div
              role="alert"
              className="flex items-center justify-between gap-4 border border-[var(--rule-strong)] bg-[var(--s1)] p-4 text-sm"
            >
              <span className="text-[var(--red-text)]">{activeLoadError}</span>
              <button
                type="button"
                onClick={loadActiveMeetings}
                className="btn-hanko h-9 shrink-0 cursor-pointer border border-[var(--rule-strong)] px-3 text-xs font-medium text-[var(--ink)] hover:bg-[var(--bg)]"
              >
                Retry
              </button>
            </div>
          ) : activeMeetings.length === 0 ? (
            <div className="flex min-h-[300px] flex-col items-center justify-center px-4 py-8 text-center lg:min-h-[380px]">
              <div className="pointer-events-none mb-6 w-full max-w-[260px] select-none sm:max-w-[300px]">
                <img
                  src="/images/sumie-tea-light.png"
                  alt=""
                  aria-hidden="true"
                  width="680"
                  height="386"
                  decoding="async"
                  draggable="false"
                  className="kizuna-only-light h-auto w-full"
                />
                <img
                  src="/images/sumie-tea-dark.png"
                  alt=""
                  aria-hidden="true"
                  width="680"
                  height="386"
                  decoding="async"
                  draggable="false"
                  className="kizuna-only-dark h-auto w-full"
                />
              </div>
              <p className="font-display text-[22px] leading-snug font-medium tracking-[-0.015em] text-[var(--ink)] sm:text-[26px]">
                No active or scheduled meetings
              </p>
              <p className="mt-1.5 font-ui text-sm text-[var(--ink2)]">
                Start an instant room or schedule one for later.
              </p>
            </div>
          ) : (
            <div className="divide-y divide-[var(--rule)] border-t border-[var(--rule)]">
              {activeMeetings.map((m, idx) => {
                const calendarUrl = m.scheduledFor
                  ? buildGoogleCalendarUrl({
                      title: m.title,
                      scheduledFor: m.scheduledFor,
                      durationMinutes: m.durationMinutes,
                      joinUrl: `${window.location.origin}/meetings/${m.roomName}`,
                      roomName: m.roomName,
                    })
                  : '';

                return (
                  <div
                    key={m.id}
                    className="kizuna-rise flex flex-col justify-between gap-4 py-6 sm:flex-row sm:items-center"
                    style={{
                      '--delay': ROW_DELAYS[Math.min(idx, ROW_DELAYS.length - 1)],
                      '--enter-y': '8px',
                      '--enter-duration': '260ms',
                    }}
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2 text-[13px] text-[var(--ink2)]">
                        {m.status === 'active' ? (
                          <span className="inline-flex items-center gap-1.5 font-medium text-[var(--red-text)]">
                            <span className="h-1.5 w-1.5 rounded-full bg-[var(--red)]" />
                            Live
                          </span>
                        ) : (
                          <span>Scheduled</span>
                        )}
                        <span aria-hidden="true">&middot;</span>
                        <span className="tabular-nums">
                          {m.status === 'active'
                            ? m.startedAt || m.createdAt
                            : m.scheduledLabel
                              ? `${m.scheduledLabel} (${m.durationMinutes} min)`
                              : m.createdAt}
                        </span>
                      </div>

                      <h2 className="font-ui text-[18px] leading-snug font-medium tracking-[-0.01em] text-[var(--ink)]">
                        {m.title}
                      </h2>

                      <div className="text-[13px] text-[var(--ink2)]">
                        <span className="tabular-nums text-[var(--ink)]">{m.roomName}</span>
                        <span className="mx-2" aria-hidden="true">&middot;</span>
                        <span>{m.host}</span>
                      </div>
                    </div>

                    <div className="flex w-full shrink-0 flex-wrap gap-2 sm:w-auto sm:items-center">
                      {m.isHost && m.status !== 'ended' && (
                        <button
                          type="button"
                          onClick={() => setInviteMeeting(m)}
                          className="btn-hanko flex h-11 cursor-pointer items-center justify-center gap-1.5 border border-[var(--rule)] bg-transparent px-3 text-[13px] font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)] sm:h-10"
                          title="Send email invitations"
                        >
                          <Mail className="h-3.5 w-3.5 text-[var(--ink2)]" />
                          <span>Invite</span>
                        </button>
                      )}
                      {calendarUrl && (
                        <a
                          href={calendarUrl}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="btn-hanko flex h-11 items-center justify-center gap-1.5 border border-[var(--rule)] bg-transparent px-3 text-[13px] font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)] sm:h-10"
                          title="Add to Google Calendar"
                        >
                          <Calendar className="h-3.5 w-3.5 text-[var(--ink2)]" />
                          <span>Calendar</span>
                        </a>
                      )}
                      <button
                        type="button"
                        onClick={() => copyInviteLink(m.roomName)}
                        className="btn-hanko flex h-11 cursor-pointer items-center justify-center gap-1.5 border border-[var(--rule)] bg-transparent px-3 text-[13px] font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)] sm:h-10"
                        title="Copy meeting link"
                      >
                        {copiedId === m.roomName ? (
                          <>
                            <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                            <span>Copied</span>
                          </>
                        ) : (
                          <>
                            <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                            <span>Copy link</span>
                          </>
                        )}
                      </button>

                      <button
                        type="button"
                        onClick={() =>
                          navigate(`/meetings/${m.roomName}`, { viewTransition: true })
                        }
                        className="btn-hanko flex h-11 cursor-pointer items-center justify-center gap-2 bg-[var(--red)] px-4 text-[13px] font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] sm:h-10"
                      >
                        <span>{m.status === 'scheduled' ? 'Start' : 'Join'}</span>
                        <ArrowRight className="btn-hanko-arrow h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </section>

      {/* Past Meetings */}
      <section className="grid grid-cols-1 gap-8 border-t border-[var(--rule)] pt-10 lg:grid-cols-12 lg:items-start lg:gap-16 lg:pt-16">
        <div className="lg:sticky lg:top-8 lg:col-span-5">
          <h2 className="font-display text-[clamp(30px,7vw,52px)] leading-[1.0] font-semibold tracking-[-0.015em] text-[var(--ink)]">
            Past meetings
          </h2>
          {pastTotal > 0 && (
            <p className="mt-3 font-ui text-xs text-[var(--ink2)] tabular-nums">
              Showing {pastRangeStart}&ndash;{pastRangeEnd} of {pastTotal}
            </p>
          )}
        </div>

        <div className="lg:col-span-7">
          {isLoadingPast && pastMeetings.length === 0 ? (
            <div className="py-8">
              <EnsoLoader size="sm" label="Loading past meetings..." />
            </div>
          ) : pastLoadError ? (
            <div
              role="alert"
              className="flex items-center justify-between gap-4 border border-[var(--rule-strong)] bg-[var(--s1)] p-4 text-sm"
            >
              <span className="text-[var(--red-text)]">{pastLoadError}</span>
              <button
                type="button"
                onClick={() => loadPastMeetings(pastPage)}
                className="btn-hanko h-9 shrink-0 cursor-pointer border border-[var(--rule-strong)] px-3 text-xs font-medium text-[var(--ink)] hover:bg-[var(--bg)]"
              >
                Retry
              </button>
            </div>
          ) : pastMeetings.length === 0 ? (
            <div className="flex min-h-[220px] flex-col items-center justify-center px-4 py-8 text-center lg:min-h-[260px]">
              <div className="pointer-events-none mb-5 w-full max-w-[185px] select-none sm:max-w-[215px]">
                <img
                  src="/images/sumie-ledger-light.png"
                  alt=""
                  aria-hidden="true"
                  width="520"
                  height="380"
                  decoding="async"
                  draggable="false"
                  className="kizuna-only-light h-auto w-full"
                />
                <img
                  src="/images/sumie-ledger-dark.png"
                  alt=""
                  aria-hidden="true"
                  width="520"
                  height="380"
                  decoding="async"
                  draggable="false"
                  className="kizuna-only-dark h-auto w-full"
                />
              </div>
              <p className="font-display text-[20px] leading-snug font-medium tracking-[-0.015em] text-[var(--ink)] sm:text-[22px]">
                No past meetings yet
              </p>
              <p className="mt-1.5 font-ui text-sm text-[var(--ink2)]">
                Ended meetings will appear here.
              </p>
            </div>
          ) : (
            <div>
              <div
                className={`divide-y divide-[var(--rule)] border-t border-[var(--rule)] transition-opacity ${
                  isLoadingPast ? 'opacity-50' : 'opacity-100'
                }`}
              >
                {pastMeetings.map((p) => (
                  <div
                    key={p.id}
                    className="flex flex-col justify-between gap-2 py-5 sm:flex-row sm:items-center sm:gap-3 sm:py-6"
                  >
                    <div className="min-w-0 space-y-1">
                      <h3 className="font-ui text-[17px] font-medium tracking-[-0.01em] text-[var(--ink)]">
                        {p.title}
                      </h3>
                      <div className="text-[13px] text-[var(--ink2)]">
                        <span className="tabular-nums">{p.roomName}</span>
                        <span className="mx-2" aria-hidden="true">&middot;</span>
                        <span>Ended {p.endedAt || p.createdAt}</span>
                      </div>
                    </div>
                    <span className="shrink-0 text-xs font-medium text-[var(--ink2)]">
                      Ended
                    </span>
                  </div>
                ))}
              </div>

              {pastTotal > PAST_PAGE_SIZE && (
                <nav
                  aria-label="Past meetings pagination"
                  className="flex items-center justify-between gap-4 border-t border-[var(--rule)] pt-5"
                >
                  <button
                    type="button"
                    disabled={pastPage <= 1 || isLoadingPast}
                    onClick={() => setPastPage((p) => Math.max(1, p - 1))}
                    className="btn-hanko flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                    <span>Previous</span>
                  </button>

                  <span className="font-ui text-xs text-[var(--ink2)] tabular-nums">
                    Page {pastPage} of {totalPastPages}
                  </span>

                  <button
                    type="button"
                    disabled={!pastHasMore || isLoadingPast}
                    onClick={() => setPastPage((p) => p + 1)}
                    className="btn-hanko flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    <span>Next</span>
                    <ChevronRight className="h-3.5 w-3.5" />
                  </button>
                </nav>
              )}
            </div>
          )}
        </div>
      </section>

      {showScheduleDialog && (
        <ScheduleMeetingDialog
          initialTitle={title}
          defaultTitle={`${user?.name || 'Host'}'s Meeting`}
          onClose={() => setShowScheduleDialog(false)}
          onScheduled={handleScheduled}
        />
      )}

      {inviteMeeting && (
        <InviteDialog meeting={inviteMeeting} onClose={() => setInviteMeeting(null)} />
      )}
    </div>
  );
}

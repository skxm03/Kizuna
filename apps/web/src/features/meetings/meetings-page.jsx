import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import {
  buildGoogleCalendarUrl,
  formatMeetingDuration,
  formatPastMeetingDate,
  formatScheduledDateTime,
} from '@/lib/calendar';
import { formatRoomCodeInput } from '@/lib/room-code';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { ScrollToast } from '@/components/ui/scroll-toast';
import { InviteDialog } from './invite-dialog';
import { ScheduleMeetingDialog } from './schedule-meeting-dialog';
import { PastNotesDialog } from './past-notes-dialog';
import { ArrowRight, Calendar, ChevronLeft, ChevronRight, Copy, FileText, Mail, MoreHorizontal, XCircle } from 'lucide-react';

// Non-uniform shrinking stagger (caps at item 5 so long lists never queue)
const ROW_DELAYS = ['0ms', '40ms', '75ms', '100ms', '120ms'];
const PAST_PAGE_SIZE = 10;

function formatMeetingRow(m, user) {
  const isHost = m.host_id === user?.id;
  return {
    id: m.id,
    roomName: m.room_name,
    title: m.title,
    hostId: m.host_id,
    isHost,
    host: isHost ? user?.name || 'You' : 'Host',
    roleLabel: isHost ? 'Hosted' : 'Attended',
    status: m.status,
    notesMode: m.notes_mode || 'host_only',
    scheduledFor: m.scheduled_for || null,
    scheduledLabel: m.scheduled_for ? formatScheduledDateTime(m.scheduled_for) : null,
    durationMinutes: m.duration_minutes || 60,
    startedAt: m.started_at
      ? new Date(m.started_at).toLocaleTimeString([], {
          hour: '2-digit',
          minute: '2-digit',
        })
      : null,
    pastDateLabel: formatPastMeetingDate(m.ended_at || m.started_at || m.created_at),
    actualDuration: formatMeetingDuration(m.started_at, m.ended_at),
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

  const [activeTab, setActiveTab] = useState('active'); // 'active' | 'past'
  const [tabSlideDir, setTabSlideDir] = useState(0); // -1 | 0 | 1

  const [activeMeetings, setActiveMeetings] = useState([]);
  const [isLoadingActive, setIsLoadingActive] = useState(true);
  const [activeLoadError, setActiveLoadError] = useState('');

  const [pastMeetings, setPastMeetings] = useState([]);
  const [pastPage, setPastPage] = useState(1);
  const [pastSlideDir, setPastSlideDir] = useState(0);
  const [pastTotal, setPastTotal] = useState(0);
  const [pastHasMore, setPastHasMore] = useState(false);
  const [isLoadingPast, setIsLoadingPast] = useState(true);
  const [pastLoadError, setPastLoadError] = useState('');

  const [createError, setCreateError] = useState('');
  const [joinError, setJoinError] = useState('');
  const [toast, setToast] = useState(null);
  const [inviteMeeting, setInviteMeeting] = useState(null);
  const [notesMeeting, setNotesMeeting] = useState(null);
  const [showScheduleDialog, setShowScheduleDialog] = useState(false);
  const [openMenuId, setOpenMenuId] = useState(null);
  const [confirmCancelId, setConfirmCancelId] = useState(null);
  const [cancellingId, setCancellingId] = useState(null);

  const activeAbortRef = useRef(null);
  const pastAbortRef = useRef(null);
  const menuContainerRef = useRef(null);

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

  useEffect(() => {
    if (!openMenuId) return undefined;
    const handlePointerDown = (e) => {
      if (menuContainerRef.current && !menuContainerRef.current.contains(e.target)) {
        setOpenMenuId(null);
        setConfirmCancelId(null);
      }
    };
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') {
        setOpenMenuId(null);
        setConfirmCancelId(null);
      }
    };
    document.addEventListener('pointerdown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [openMenuId]);

  const sortedActiveMeetings = useMemo(() => {
    return [...activeMeetings].sort((a, b) => {
      const aLive = a.status === 'active' ? 1 : 0;
      const bLive = b.status === 'active' ? 1 : 0;
      return bLive - aLive;
    });
  }, [activeMeetings]);

  const liveCount = useMemo(
    () => activeMeetings.filter((m) => m.status === 'active').length,
    [activeMeetings]
  );
  const scheduledCount = activeMeetings.length - liveCount;

  const handleSelectTab = (nextTab) => {
    if (nextTab === activeTab) return;
    setTabSlideDir(nextTab === 'past' ? 1 : -1);
    setActiveTab(nextTab);
  };

  const handleTabKeyDown = (e) => {
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault();
      handleSelectTab(activeTab === 'active' ? 'past' : 'active');
    }
  };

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
      setToast({
        id: Date.now(),
        tone: 'warn',
        text: `Scheduled "${meeting.title}", but invites failed: ${inviteError}`,
      });
    } else if (invitedCount > 0) {
      setToast({
        id: Date.now(),
        tone: 'ok',
        text: `Scheduled "${meeting.title}" and queued ${invitedCount} calendar invitation${invitedCount === 1 ? '' : 's'}.`,
      });
    } else {
      setToast({
        id: Date.now(),
        tone: 'ok',
        text: `Scheduled "${meeting.title}". Use Invite anytime to email attendees.`,
      });
    }
    if (activeTab !== 'active') {
      setTabSlideDir(-1);
      setActiveTab('active');
    }
    loadActiveMeetings();
  };

  const handleJoinByCode = (e) => {
    e.preventDefault();
    setJoinError('');
    const trimmed = joinCode.trim();
    const inviteMatch = trimmed.match(/^(?:https?:\/\/[^/]+)?\/invite\/([A-Za-z0-9_-]+)/i);
    if (inviteMatch) {
      navigate(`/invite/${encodeURIComponent(inviteMatch[1])}`, { viewTransition: true });
      return;
    }
    let cleaned = trimmed
      .replace(/^https?:\/\/[^/]+\/meetings\//i, '')
      .replace(/[/?#].*$/, '')
      .trim()
      .toLowerCase()
      .replace(/\s+/g, '-');
    if (/^[a-z]{10}$/.test(cleaned)) {
      cleaned = `${cleaned.slice(0, 3)}-${cleaned.slice(3, 7)}-${cleaned.slice(7)}`;
    }
    if (cleaned && /^[a-z0-9-]+$/.test(cleaned)) {
      navigate(`/meetings/${encodeURIComponent(cleaned)}`, { viewTransition: true });
      return;
    }
    setJoinError('Enter a valid room code (e.g. abc-defg-hij) or invite link.');
  };

  const handleCancelScheduledMeeting = async (meeting) => {
    setCancellingId(meeting.id);
    try {
      await apiClient.post(`/api/v1/meetings/${encodeURIComponent(meeting.id)}/end`);
      setOpenMenuId(null);
      setConfirmCancelId(null);
      setActiveMeetings((prev) => prev.filter((item) => item.id !== meeting.id));
      loadPastMeetings(1);
      setToast({
        id: Date.now(),
        tone: 'ok',
        text: `Cancelled "${meeting.title}".`,
      });
    } catch (err) {
      setToast({
        id: Date.now(),
        tone: 'err',
        text: normalizeApiError(err, 'Could not cancel meeting.').message,
      });
    } finally {
      setCancellingId(null);
    }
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
  const activeTabIndex = activeTab === 'active' ? 0 : 1;

  const summaryParts = [];
  if (liveCount > 0) summaryParts.push(`${liveCount} live`);
  if (scheduledCount > 0) summaryParts.push(`${scheduledCount} scheduled`);

  return (
    <div className="py-2 sm:py-4">
      <section className="grid grid-cols-1 gap-10 lg:grid-cols-12 lg:items-start lg:gap-12 xl:gap-16">
        {/* Left Sticky Quick-Action Rail */}
        <div className="lg:sticky lg:top-8 lg:col-span-4">
          {/* Lead: Display Heading */}
          <div
            className="kizuna-rise"
            style={{
              '--delay': '0ms',
              '--enter-y': '10px',
              '--enter-duration': '240ms',
            }}
          >
            <h1 className="font-display text-[clamp(36px,7vw,56px)] leading-[0.98] font-semibold tracking-[-0.02em] text-[var(--ink)]">
              Meetings
            </h1>
            <p className="mt-2.5 font-ui text-sm text-[var(--ink2)] tabular-nums">
              {isLoadingActive
                ? 'Start an instant room or join by code.'
                : summaryParts.length > 0
                  ? summaryParts.join(' · ')
                  : 'Start an instant room or schedule one for later.'}
            </p>
          </div>

          {/* Support: Unified Action Block (one entrance for the whole form container) */}
          <div
            className="kizuna-rise mt-7 sm:mt-8"
            style={{
              '--delay': '45ms',
              '--enter-y': '8px',
              '--enter-duration': '240ms',
            }}
          >
            <form onSubmit={handleStartMeeting} className="space-y-2.5">
              <input
                type="text"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="Meeting title (optional)"
                aria-label="Meeting title"
                className="kizuna-input h-12 w-full border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] sm:h-11 sm:text-sm"
              />
              <button
                type="submit"
                disabled={isCreating}
                className="btn-hanko flex min-h-[48px] w-full cursor-pointer items-center justify-between bg-[var(--red)] px-4 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60"
              >
                <span>{isCreating ? 'Creating...' : 'New meeting'}</span>
                <ArrowRight className="btn-hanko-arrow h-4 w-4" />
              </button>
              <button
                type="button"
                onClick={() => setShowScheduleDialog(true)}
                className="btn-hanko flex min-h-[46px] w-full cursor-pointer items-center justify-between border border-[var(--rule-strong)] bg-transparent px-4 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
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
            <form
              onSubmit={handleJoinByCode}
              className="mt-7 space-y-2"
            >
              <label
                htmlFor="join-room-input"
                className="block font-ui text-xs font-medium text-[var(--ink2)]"
              >
                Join with a room code or invite link
              </label>
              <div className="flex gap-2">
                <input
                  id="join-room-input"
                  type="text"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  value={joinCode}
                  onChange={(e) => {
                    setJoinCode(formatRoomCodeInput(e.target.value, joinCode));
                    if (joinError) setJoinError('');
                  }}
                  placeholder="abc-defg-hij"
                  className="kizuna-input h-11 min-w-0 flex-1 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] sm:text-sm"
                />
                <button
                  type="submit"
                  disabled={!joinCode.trim()}
                  className="btn-hanko h-11 shrink-0 cursor-pointer border border-[var(--rule-strong)] bg-transparent px-5 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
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
        </div>

        {/* Right Unified Meetings Workspace (Active & Scheduled + Past Ledger) */}
        <div
          className="kizuna-rise lg:col-span-8"
          style={{
            '--delay': '75ms',
            '--enter-y': '8px',
            '--enter-duration': '240ms',
          }}
        >
          {/* Segmented View Bar with Sliding Scarlet Active Indicator */}
          <div className="flex items-end justify-between gap-4 border-b border-[var(--rule)]">
            <div
              role="tablist"
              aria-label="Meetings views"
              onKeyDown={handleTabKeyDown}
              className="relative grid grid-cols-2"
            >
              <button
                type="button"
                role="tab"
                id="tab-active"
                aria-selected={activeTab === 'active'}
                aria-controls="panel-active"
                onClick={() => handleSelectTab('active')}
                className={`flex min-h-[44px] cursor-pointer items-center justify-center gap-2 px-4 py-2.5 text-sm font-medium transition-colors sm:px-5 ${
                  activeTab === 'active'
                    ? 'text-[var(--ink)]'
                    : 'text-[var(--ink2)] hover:text-[var(--ink)]'
                }`}
              >
                {liveCount > 0 && (
                  <span
                    aria-hidden="true"
                    className="kizuna-live-dot h-1.5 w-1.5 rounded-full bg-[var(--red)]"
                  />
                )}
                <span>Active &amp; Scheduled</span>
                {!isLoadingActive && (
                  <span className="text-xs tabular-nums text-[var(--ink2)]">
                    {activeMeetings.length}
                  </span>
                )}
              </button>

              <button
                type="button"
                role="tab"
                id="tab-past"
                aria-selected={activeTab === 'past'}
                aria-controls="panel-past"
                onClick={() => handleSelectTab('past')}
                className={`flex min-h-[44px] cursor-pointer items-center justify-center gap-2 px-4 py-2.5 text-sm font-medium transition-colors sm:px-5 ${
                  activeTab === 'past'
                    ? 'text-[var(--ink)]'
                    : 'text-[var(--ink2)] hover:text-[var(--ink)]'
                }`}
              >
                <span>Past</span>
                {!isLoadingPast && pastTotal > 0 && (
                  <span className="text-xs tabular-nums text-[var(--ink2)]">
                    {pastTotal}
                  </span>
                )}
              </button>

              <span
                aria-hidden="true"
                className="pointer-events-none absolute right-0 bottom-[-1px] left-0 h-[2px] w-1/2 bg-[var(--red)] transition-transform duration-200 ease-[var(--ease-out)]"
                style={{ transform: `translateX(${activeTabIndex * 100}%)` }}
              />
            </div>

            {activeTab === 'past' && pastTotal > 0 && (
              <span className="hidden pb-2.5 font-ui text-xs tabular-nums text-[var(--ink2)] sm:inline">
                {pastRangeStart}&ndash;{pastRangeEnd} of {pastTotal}
              </span>
            )}
          </div>

          {/* Active & Scheduled Panel */}
          {activeTab === 'active' && (
            <div
              id="panel-active"
              role="tabpanel"
              aria-labelledby="tab-active"
              key="panel-active"
              className={tabSlideDir !== 0 ? 'kizuna-slide' : undefined}
              style={
                tabSlideDir !== 0
                  ? { '--slide-x': `${tabSlideDir * 10}px` }
                  : undefined
              }
            >
              {isLoadingActive ? (
                <div className="py-16">
                  <EnsoLoader size="sm" label="Loading meetings..." />
                </div>
              ) : activeLoadError ? (
                <div
                  role="alert"
                  className="mt-5 flex items-center justify-between gap-4 border border-[var(--rule-strong)] bg-[var(--s1)] p-4 text-sm"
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
              ) : sortedActiveMeetings.length === 0 ? (
                <div className="flex min-h-[340px] flex-col items-center justify-center px-4 py-12 text-center lg:min-h-[420px]">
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
                <div className="mt-2 space-y-1">
                  {sortedActiveMeetings.map((m, idx) => {
                    const calendarUrl = m.scheduledFor
                      ? buildGoogleCalendarUrl({
                          title: m.title,
                          scheduledFor: m.scheduledFor,
                          durationMinutes: m.durationMinutes,
                          joinUrl: `${window.location.origin}/meetings/${m.roomName}`,
                          roomName: m.roomName,
                        })
                      : '';
                    const isLive = m.status === 'active';
                    const scheduledEndMs = m.scheduledFor
                      ? new Date(m.scheduledFor).getTime() + (m.durationMinutes || 60) * 60_000
                      : NaN;
                    const isOverdue = !isLive && Number.isFinite(scheduledEndMs) && Date.now() > scheduledEndMs;
                    const canInvite = m.isHost && m.status !== 'ended';
                    const canCancel = m.isHost && m.status === 'scheduled';
                    const hasMenuActions = canInvite || Boolean(calendarUrl) || canCancel;
                    const isMenuOpen = openMenuId === m.id;
                    const isConfirmingCancel = confirmCancelId === m.id;
                    const isCancelling = cancellingId === m.id;

                    return (
                      <div
                        key={m.id}
                        data-live={isLive ? 'true' : undefined}
                        className={`kizuna-row kizuna-rise -mx-3 flex flex-col justify-between gap-4 px-3 py-5 sm:-mx-4 sm:flex-row sm:items-center sm:px-4 sm:py-6 ${
                          isMenuOpen ? 'relative z-20' : ''
                        }`}
                        style={{
                          '--delay':
                            tabSlideDir === 0
                              ? ROW_DELAYS[Math.min(idx, ROW_DELAYS.length - 1)]
                              : '0ms',
                          '--enter-y': '6px',
                          '--enter-duration': '220ms',
                        }}
                      >
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2 text-xs text-[var(--ink2)]">
                            {isLive ? (
                              <span className="inline-flex items-center gap-1.5 font-medium text-[var(--red-text)]">
                                <span className="kizuna-live-dot h-1.5 w-1.5 rounded-full bg-[var(--red)]" />
                                Live
                              </span>
                            ) : isOverdue ? (
                              <span className="font-medium text-[var(--warn)]">
                                Past scheduled time
                              </span>
                            ) : (
                              <span className="font-medium text-[var(--ink)]">
                                Scheduled
                              </span>
                            )}
                            <span aria-hidden="true">&middot;</span>
                            <span className="tabular-nums">
                              {isLive
                                ? m.startedAt || m.createdAt
                                : m.scheduledLabel
                                  ? `${m.scheduledLabel} (${m.durationMinutes} min)`
                                  : m.createdAt}
                            </span>
                          </div>

                          <h2 className="truncate font-ui text-[17px] leading-snug font-medium tracking-[-0.01em] text-[var(--ink)]">
                            {m.title}
                          </h2>

                          <div className="text-xs text-[var(--ink2)]">
                            <span className="tabular-nums text-[var(--ink)]">
                              {m.roomName}
                            </span>
                            <span className="mx-1.5" aria-hidden="true">
                              &middot;
                            </span>
                            <span>{m.host}</span>
                          </div>
                        </div>

                        <div className="flex w-full shrink-0 items-center justify-end gap-2 sm:w-auto">
                          <button
                            type="button"
                            onClick={() => copyInviteLink(m.roomName)}
                            aria-label={copiedId === m.roomName ? 'Copied meeting link' : 'Copy meeting link'}
                            title={copiedId === m.roomName ? 'Copied!' : 'Copy meeting link'}
                            className="btn-hanko flex h-10 w-10 shrink-0 cursor-pointer items-center justify-center border border-[var(--rule)] bg-transparent text-[var(--ink2)] hover:border-[var(--rule-strong)] hover:bg-[var(--bg)] hover:text-[var(--ink)] sm:h-9 sm:w-9"
                          >
                            {copiedId === m.roomName ? (
                              <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                            ) : (
                              <Copy className="h-3.5 w-3.5" />
                            )}
                          </button>

                          {hasMenuActions && (
                            <div
                              ref={isMenuOpen ? menuContainerRef : null}
                              className="relative"
                            >
                              <button
                                type="button"
                                aria-label="More meeting actions"
                                aria-haspopup="menu"
                                aria-expanded={isMenuOpen}
                                onClick={() => {
                                  setConfirmCancelId(null);
                                  setOpenMenuId((prev) => (prev === m.id ? null : m.id));
                                }}
                                className={`btn-hanko flex h-10 w-10 shrink-0 cursor-pointer items-center justify-center border bg-transparent hover:border-[var(--rule-strong)] hover:bg-[var(--bg)] hover:text-[var(--ink)] sm:h-9 sm:w-9 ${
                                  isMenuOpen
                                    ? 'border-[var(--rule-strong)] bg-[var(--s1)] text-[var(--ink)]'
                                    : 'border-[var(--rule)] text-[var(--ink2)]'
                                }`}
                                title="More actions"
                              >
                                <MoreHorizontal className="h-4 w-4" />
                              </button>

                              {isMenuOpen && (
                                <div
                                  role="menu"
                                  className="kizuna-popover absolute top-full right-0 z-30 mt-1.5 min-w-[200px] origin-top-right border border-[var(--rule-strong)] bg-[var(--bg)] py-1 shadow-[0_12px_28px_-10px_rgba(26,23,21,0.3)] [html[data-theme=dark]_&]:bg-[var(--s1)] [html[data-theme=dark]_&]:shadow-[0_14px_32px_-8px_rgba(0,0,0,0.65)]"
                                >
                                  {canInvite && (
                                    <button
                                      type="button"
                                      role="menuitem"
                                      onClick={() => {
                                        setOpenMenuId(null);
                                        setConfirmCancelId(null);
                                        setInviteMeeting(m);
                                      }}
                                      className="flex w-full cursor-pointer items-center gap-2.5 px-3.5 py-2.5 text-left font-ui text-xs font-medium text-[var(--ink)] transition-colors hover:bg-[var(--s1)] [html[data-theme=dark]_&]:hover:bg-[var(--s2)]"
                                    >
                                      <Mail className="h-3.5 w-3.5 text-[var(--ink2)]" />
                                      <span>Invite by email</span>
                                    </button>
                                  )}

                                  {calendarUrl && (
                                    <a
                                      href={calendarUrl}
                                      target="_blank"
                                      rel="noopener noreferrer"
                                      role="menuitem"
                                      onClick={() => {
                                        setOpenMenuId(null);
                                        setConfirmCancelId(null);
                                      }}
                                      className="flex w-full items-center gap-2.5 px-3.5 py-2.5 text-left font-ui text-xs font-medium text-[var(--ink)] transition-colors hover:bg-[var(--s1)] [html[data-theme=dark]_&]:hover:bg-[var(--s2)]"
                                    >
                                      <Calendar className="h-3.5 w-3.5 text-[var(--ink2)]" />
                                      <span>Add to Google Calendar</span>
                                    </a>
                                  )}

                                  {canCancel && (
                                    <>
                                      {(canInvite || calendarUrl) && (
                                        <div className="my-1 border-t border-[var(--rule)]" />
                                      )}
                                      <button
                                        type="button"
                                        role="menuitem"
                                        disabled={isCancelling}
                                        onClick={() => {
                                          if (isConfirmingCancel) {
                                            handleCancelScheduledMeeting(m);
                                          } else {
                                            setConfirmCancelId(m.id);
                                          }
                                        }}
                                        className={`flex w-full cursor-pointer items-center gap-2.5 px-3.5 py-2.5 text-left font-ui text-xs font-medium transition-colors disabled:opacity-50 ${
                                          isConfirmingCancel
                                            ? 'bg-[var(--red)] text-white hover:bg-[var(--red-hover)]'
                                            : 'text-[var(--red-text)] hover:bg-[var(--s1)] [html[data-theme=dark]_&]:hover:bg-[var(--s2)]'
                                        }`}
                                      >
                                        <XCircle className="h-3.5 w-3.5 shrink-0" />
                                        <span>
                                          {isCancelling
                                            ? 'Cancelling...'
                                            : isConfirmingCancel
                                              ? 'Confirm cancel?'
                                              : 'Cancel meeting'}
                                        </span>
                                      </button>
                                    </>
                                  )}
                                </div>
                              )}
                            </div>
                          )}

                          <button
                            type="button"
                            onClick={() =>
                              navigate(`/meetings/${m.roomName}`, { viewTransition: true })
                            }
                            className="btn-hanko flex h-10 flex-1 cursor-pointer items-center justify-center gap-2 bg-[var(--red)] px-4 text-xs font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] sm:h-9 sm:flex-none"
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
          )}

          {/* Past Meetings Editorial Ledger Panel */}
          {activeTab === 'past' && (
            <div
              id="panel-past"
              role="tabpanel"
              aria-labelledby="tab-past"
              key="panel-past"
              className={tabSlideDir !== 0 ? 'kizuna-slide' : undefined}
              style={
                tabSlideDir !== 0
                  ? { '--slide-x': `${tabSlideDir * 10}px` }
                  : undefined
              }
            >
              {isLoadingPast && pastMeetings.length === 0 ? (
                <div className="py-16">
                  <EnsoLoader size="sm" label="Loading past meetings..." />
                </div>
              ) : pastLoadError ? (
                <div
                  role="alert"
                  className="mt-5 flex items-center justify-between gap-4 border border-[var(--rule-strong)] bg-[var(--s1)] p-4 text-sm"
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
                <div className="flex min-h-[320px] flex-col items-center justify-center px-4 py-12 text-center lg:min-h-[400px]">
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
                  <p className="font-display text-[20px] leading-snug font-medium tracking-[-0.015em] text-[var(--ink)] sm:text-[24px]">
                    No past meetings yet
                  </p>
                  <p className="mt-1.5 font-ui text-sm text-[var(--ink2)]">
                    Ended meetings will be recorded in this ledger.
                  </p>
                </div>
              ) : (
                <div className="mt-2">
                  {/* Paginated Rows — separated by rhythm and hover surface, not horizontal rules */}
                  <div
                    key={pastPage}
                    className={`space-y-0.5 transition-opacity duration-150 ${
                      pastSlideDir !== 0 ? 'kizuna-slide' : ''
                    } ${isLoadingPast ? 'opacity-50' : 'opacity-100'}`}
                    style={
                      pastSlideDir !== 0
                        ? { '--slide-x': `${pastSlideDir * 10}px` }
                        : undefined
                    }
                  >
                    {pastMeetings.map((p) => (
                      <div
                        key={p.id}
                        className="kizuna-row -mx-3 flex flex-col justify-between gap-1.5 px-3 py-3.5 sm:-mx-4 sm:flex-row sm:items-center sm:gap-4 sm:px-4 sm:py-4"
                      >
                        <div className="min-w-0 space-y-0.5">
                          <h3 className="truncate font-ui text-[15px] font-medium tracking-[-0.01em] text-[var(--ink)]">
                            {p.title}
                          </h3>
                          <div className="flex flex-wrap items-center gap-1.5 text-xs text-[var(--ink2)]">
                            <span
                              className={
                                p.isHost ? 'font-medium text-[var(--ink)]' : undefined
                              }
                            >
                              {p.roleLabel}
                            </span>
                            <span aria-hidden="true">&middot;</span>
                            <span className="tabular-nums">{p.roomName}</span>
                          </div>
                        </div>

                        <div className="flex shrink-0 items-center gap-3 text-xs tabular-nums">
                          <div className="flex items-center gap-2">
                            <span className="text-[var(--ink)]">
                              {p.pastDateLabel || p.createdAt}
                            </span>
                            {p.actualDuration && (
                              <>
                                <span className="text-[var(--ink2)]" aria-hidden="true">
                                  &middot;
                                </span>
                                <span className="text-[var(--ink2)]">
                                  {p.actualDuration}
                                </span>
                              </>
                            )}
                          </div>
                          {p.notesMode !== 'off' && (
                            <button
                              type="button"
                              onClick={() => setNotesMeeting(p)}
                              className="btn-hanko flex h-8 cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-transparent px-2.5 font-ui text-xs font-medium text-[var(--ink2)] hover:border-[var(--rule-strong)] hover:bg-[var(--bg)] hover:text-[var(--ink)]"
                              title="View meeting notes"
                            >
                              <FileText className="h-3.5 w-3.5" />
                              <span>Notes</span>
                            </button>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>

                  {pastTotal > PAST_PAGE_SIZE && (
                    <nav
                      aria-label="Past meetings pagination"
                      className="mt-4 flex items-center justify-between gap-4 pt-4"
                    >
                      <button
                        type="button"
                        disabled={pastPage <= 1 || isLoadingPast}
                        onClick={() => {
                          setPastSlideDir(-1);
                          setPastPage((p) => Math.max(1, p - 1));
                        }}
                        className="btn-hanko flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                      >
                        <ChevronLeft className="btn-hanko-arrow-left h-3.5 w-3.5" />
                        <span>Previous</span>
                      </button>

                      <span className="font-ui text-xs tabular-nums text-[var(--ink2)]">
                        Page {pastPage} of {totalPastPages}
                      </span>

                      <button
                        type="button"
                        disabled={!pastHasMore || isLoadingPast}
                        onClick={() => {
                          setPastSlideDir(1);
                          setPastPage((p) => p + 1);
                        }}
                        className="btn-hanko flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                      >
                        <span>Next</span>
                        <ChevronRight className="btn-hanko-arrow h-3.5 w-3.5" />
                      </button>
                    </nav>
                  )}
                </div>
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

      {notesMeeting && (
        <PastNotesDialog meeting={notesMeeting} onClose={() => setNotesMeeting(null)} />
      )}

      <ScrollToast toast={toast} onDismiss={() => setToast(null)} />
    </div>
  );
}

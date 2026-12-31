import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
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
import {
  DURATION,
  EASE,
  Flip,
  clearMotionProps,
  createKizunaStagger,
  gsap,
  prefersReducedMotion,
  useGSAP,
} from '@/lib/motion';
import {
  useMagneticListHover,
  usePresence,
  useReducedMotion,
} from '@/lib/use-motion';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { ScrollToast } from '@/components/ui/scroll-toast';
import { InviteDialog } from './invite-dialog';
import { ScheduleMeetingDialog } from './schedule-meeting-dialog';
import { PastNotesDialog } from './past-notes-dialog';
import { ArrowRight, Calendar, ChevronLeft, ChevronRight, Copy, FileText, Mail, MoreHorizontal, XCircle } from 'lucide-react';

const PAST_PAGE_SIZE = 10;
const CANCEL_HOLD_DURATION_S = 1.05;

function MagneticRowHighlight({ highlightRef }) {
  return (
    <div
      ref={highlightRef}
      aria-hidden="true"
      className="pointer-events-none absolute top-0 -right-3 -left-3 z-0 bg-[color-mix(in_srgb,var(--s1)_68%,transparent)] opacity-0 sm:-right-4 sm:-left-4"
    />
  );
}

function HoldToCancelItem({ isCancelling, onConfirm }) {
  const [isHolding, setIsHolding] = useState(false);
  const fillRef = useRef(null);
  const barRef = useRef(null);
  const tweenRef = useRef(null);
  const holdingRef = useRef(false);
  const completedRef = useRef(false);

  const startHold = useCallback(() => {
    if (isCancelling || holdingRef.current || completedRef.current) return;
    const targets = [fillRef.current, barRef.current].filter(Boolean);
    if (targets.length === 0) return;

    holdingRef.current = true;
    setIsHolding(true);
    tweenRef.current?.kill();

    const current = Number(gsap.getProperty(targets[0], 'scaleX')) || 0;
    const duration = Math.max(0.12, CANCEL_HOLD_DURATION_S * (1 - current));

    tweenRef.current = gsap.to(targets, {
      scaleX: 1,
      duration,
      ease: 'none',
      onComplete: () => {
        holdingRef.current = false;
        completedRef.current = true;
        tweenRef.current = null;
        setIsHolding(false);
        onConfirm();
      },
    });
  }, [isCancelling, onConfirm]);

  const cancelHold = useCallback(() => {
    if (!holdingRef.current || completedRef.current) return;
    holdingRef.current = false;
    setIsHolding(false);
    tweenRef.current?.kill();

    const targets = [fillRef.current, barRef.current].filter(Boolean);
    if (targets.length === 0) return;

    tweenRef.current = gsap.to(targets, {
      scaleX: 0,
      duration: 0.22,
      ease: EASE.ink,
    });
  }, []);

  useLayoutEffect(() => {
    const targets = [fillRef.current, barRef.current].filter(Boolean);
    if (targets.length > 0) {
      gsap.set(targets, { scaleX: 0, transformOrigin: 'left center' });
    }
  }, []);

  useEffect(() => {
    if (!isCancelling && completedRef.current) {
      completedRef.current = false;
      const targets = [fillRef.current, barRef.current].filter(Boolean);
      if (targets.length > 0) {
        gsap.set(targets, { scaleX: 0 });
      }
    }
  }, [isCancelling]);

  useEffect(() => {
    return () => {
      tweenRef.current?.kill();
      tweenRef.current = null;
      holdingRef.current = false;
    };
  }, []);

  return (
    <button
      type="button"
      role="menuitem"
      disabled={isCancelling}
      onPointerDown={(e) => {
        if (e.pointerType === 'mouse' && e.button !== 0) return;
        startHold();
      }}
      onPointerUp={cancelHold}
      onPointerLeave={cancelHold}
      onPointerCancel={cancelHold}
      onKeyDown={(e) => {
        if ((e.key === 'Enter' || e.key === ' ') && !e.repeat) {
          e.preventDefault();
          startHold();
        }
      }}
      onKeyUp={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          cancelHold();
        }
      }}
      onBlur={cancelHold}
      onContextMenu={(e) => e.preventDefault()}
      aria-label="Hold to cancel meeting"
      className={`relative z-10 flex w-full cursor-pointer items-center gap-2.5 overflow-hidden px-3.5 py-2.5 text-left font-ui text-xs font-medium select-none touch-none transition-colors disabled:cursor-not-allowed disabled:opacity-60 ${
        isCancelling
          ? 'bg-[var(--red)] text-white'
          : 'text-[var(--red-text)]'
      }`}
    >
      <span
        ref={fillRef}
        aria-hidden="true"
        style={{ transform: 'scaleX(0)' }}
        className="pointer-events-none absolute inset-0 origin-left bg-[color-mix(in_srgb,var(--red)_18%,transparent)]"
      />
      <span
        ref={barRef}
        aria-hidden="true"
        style={{ transform: 'scaleX(0)' }}
        className="pointer-events-none absolute right-0 bottom-0 left-0 h-[2px] origin-left bg-[var(--red)]"
      />
      <XCircle className="relative z-10 h-3.5 w-3.5 shrink-0" />
      <span className="relative z-10">
        {isCancelling
          ? 'Cancelling...'
          : isHolding
            ? 'Keep holding...'
            : 'Hold to cancel'}
      </span>
    </button>
  );
}

function RowActionPopover({ open, children }) {
  const menuHover = useMagneticListHover({ duration: 0.16 });
  const { isMounted, panelRef } = usePresence(open, {
    preset: 'popoverDown',
    onExited: menuHover.hide,
  });
  if (!isMounted) return null;
  return (
    <div
      ref={panelRef}
      role="menu"
      onPointerLeave={menuHover.hide}
      onPointerOver={(e) => {
        const item = e.target.closest('[role="menuitem"]');
        if (item && panelRef.current?.contains(item)) {
          menuHover.moveToRow(item);
        }
      }}
      className="absolute top-full right-0 z-30 mt-1.5 min-w-[200px] origin-top-right border border-[var(--rule-strong)] bg-[var(--bg)] py-1 shadow-[0_12px_28px_-10px_rgba(26,23,21,0.3)] [html[data-theme=dark]_&]:bg-[var(--s1)] [html[data-theme=dark]_&]:shadow-[0_14px_32px_-8px_rgba(0,0,0,0.65)]"
    >
      <div className="relative">
        <div
          ref={menuHover.highlightRef}
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 top-0 z-0 bg-[var(--s1)] opacity-0 [html[data-theme=dark]_&]:bg-[var(--s2)]"
        />
        {children}
      </div>
    </div>
  );
}

function SumieEmptyReveal({ children }) {
  const containerRef = useRef(null);
  const reduced = useReducedMotion();

  useGSAP(
    () => {
      const root = containerRef.current;
      if (!root) return undefined;

      const art = root.querySelector('[data-sumie-art]');
      const copy = root.querySelectorAll('[data-sumie-copy]');

      const tl = gsap.timeline({
        onComplete: () => {
          clearMotionProps([art, ...copy].filter(Boolean), 'transform,opacity');
        },
      });

      if (reduced) {
        tl.fromTo(
          [art, ...copy].filter(Boolean),
          { opacity: 0 },
          { opacity: 1, duration: DURATION.reduced, ease: EASE.ink },
          0
        );
      } else {
        if (art) {
          tl.fromTo(
            art,
            { opacity: 0, scale: 1.03 },
            { opacity: 1, scale: 1, duration: DURATION.reveal, ease: EASE.brush },
            0
          );
        }
        if (copy.length > 0) {
          tl.fromTo(
            copy,
            { opacity: 0, y: 6 },
            {
              opacity: 1,
              y: 0,
              duration: 0.34,
              ease: EASE.brush,
              stagger: 0.04,
            },
            0.07
          );
        }
      }

      return () => tl.kill();
    },
    { scope: containerRef, dependencies: [reduced] }
  );

  return <div ref={containerRef}>{children}</div>;
}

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
  const [displayedPastPage, setDisplayedPastPage] = useState(1);
  const [pastRenderVersion, setPastRenderVersion] = useState(0);
  const [pastTotal, setPastTotal] = useState(0);
  const [pastHasMore, setPastHasMore] = useState(false);
  const [isLoadingPast, setIsLoadingPast] = useState(true);
  const [hasLoadedPastOnce, setHasLoadedPastOnce] = useState(false);
  const [pastLoadError, setPastLoadError] = useState('');

  const [createError, setCreateError] = useState('');
  const [joinError, setJoinError] = useState('');
  const [toast, setToast] = useState(null);
  const [inviteMeeting, setInviteMeeting] = useState(null);
  const [notesMeeting, setNotesMeeting] = useState(null);
  const [showScheduleDialog, setShowScheduleDialog] = useState(false);
  const [openMenuId, setOpenMenuId] = useState(null);
  const [cancellingId, setCancellingId] = useState(null);

  const activeAbortRef = useRef(null);
  const pastAbortRef = useRef(null);
  const menuContainerRef = useRef(null);
  const pageRef = useRef(null);
  const activeListRef = useRef(null);
  const tabPanelRef = useRef(null);
  const pastListRef = useRef(null);
  const pastViewportRef = useRef(null);
  const pastRangeRef = useRef(null);
  const hasAnimatedInitialRowsRef = useRef(false);
  const pendingListFlipRef = useRef(null);
  const pendingPastTurnRef = useRef(null); // { dir: -1 | 1, prevHeight: number } | null
  const isTurningPastRef = useRef(false);
  const reduced = useReducedMotion();
  const activeHover = useMagneticListHover();
  const pastHover = useMagneticListHover();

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
    async (pageNumber, { exitPromise = null, turnDir = 0, prevHeight = null } = {}) => {
      pastAbortRef.current?.abort();
      const controller = new AbortController();
      pastAbortRef.current = controller;

      setIsLoadingPast(true);
      setPastLoadError('');
      const offset = (pageNumber - 1) * PAST_PAGE_SIZE;
      try {
        const fetchPromise = apiClient.get(
          `/api/v1/meetings?status=ended&limit=${PAST_PAGE_SIZE}&offset=${offset}`,
          { signal: controller.signal }
        );
        const [res] = exitPromise
          ? await Promise.all([fetchPromise, exitPromise])
          : [await fetchPromise];
        if (controller.signal.aborted) return;

        const items = res.data?.meetings || [];
        const total = typeof res.data?.total === 'number' ? res.data.total : items.length;
        if (items.length === 0 && pageNumber > 1 && total > 0) {
          const clampedPage = Math.max(1, Math.ceil(total / PAST_PAGE_SIZE));
          setPastPage(clampedPage);
          loadPastMeetings(clampedPage, { turnDir, prevHeight });
          return;
        }
        const hasMore =
          typeof res.data?.has_more === 'boolean'
            ? res.data.has_more
            : offset + items.length < total;

        if (turnDir !== 0) {
          pendingPastTurnRef.current = { dir: turnDir, prevHeight };
        }
        setPastMeetings(items.map((m) => formatMeetingRow(m, user)));
        setDisplayedPastPage(pageNumber);
        setPastTotal(total);
        setPastHasMore(hasMore);
        setHasLoadedPastOnce(true);
        setPastRenderVersion((v) => v + 1);
      } catch (err) {
        if (controller.signal.aborted || err?.name === 'CanceledError' || err?.code === 'ERR_CANCELED') {
          return;
        }
        pendingPastTurnRef.current = null;
        if (pastListRef.current) {
          gsap.to(pastListRef.current, {
            opacity: 1,
            x: 0,
            duration: 0.16,
            ease: EASE.ink,
            clearProps: 'transform,opacity',
          });
        }
        setPastLoadError(normalizeApiError(err, 'Could not load past meetings.').message);
      } finally {
        if (pastAbortRef.current === controller && !controller.signal.aborted) {
          isTurningPastRef.current = false;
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
    loadPastMeetings(1);
    return () => pastAbortRef.current?.abort();
  }, [loadPastMeetings]);

  useEffect(() => {
    if (!openMenuId) return undefined;
    const handlePointerDown = (e) => {
      if (menuContainerRef.current && !menuContainerRef.current.contains(e.target)) {
        setOpenMenuId(null);
      }
    };
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') {
        setOpenMenuId(null);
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
    activeHover.hide();
    pastHover.hide();
    setTabSlideDir(nextTab === 'past' ? 1 : -1);
    setActiveTab(nextTab);
  };

  const handleChangePastPage = (dir) => {
    if (isTurningPastRef.current) return;
    if (dir < 0 && displayedPastPage <= 1) return;
    if (dir > 0 && !pastHasMore) return;

    const nextPage = dir > 0 ? displayedPastPage + 1 : Math.max(1, displayedPastPage - 1);
    isTurningPastRef.current = true;
    pastHover.hide();
    setPastPage(nextPage);

    const viewport = pastViewportRef.current;
    const list = pastListRef.current;
    const prevHeight = viewport ? viewport.getBoundingClientRect().height : null;

    let exitPromise = null;
    if (list) {
      gsap.killTweensOf(list);
      exitPromise = new Promise((resolve) => {
        gsap.to(
          list,
          reduced
            ? {
                opacity: 0,
                duration: 0.1,
                ease: EASE.ink,
                onComplete: resolve,
                onInterrupt: resolve,
              }
            : {
                opacity: 0,
                x: -dir * 12,
                duration: 0.12,
                ease: EASE.ink,
                onComplete: resolve,
                onInterrupt: resolve,
              }
        );
      });
    }

    loadPastMeetings(nextPage, { exitPromise, turnDir: dir, prevHeight });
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
      activeHover.hide();

      // Softly fade departing row, then capture sibling positions for smooth Flip gap-close
      const listEl = activeListRef.current;
      if (listEl && !prefersReducedMotion()) {
        const departing = listEl.querySelector(`[data-meeting-row="${meeting.id}"]`);
        if (departing) {
          await new Promise((resolve) => {
            gsap.to(departing, {
              opacity: 0,
              x: -8,
              duration: 0.13,
              ease: EASE.fold,
              onComplete: resolve,
            });
          });
        }
        const remaining = Array.from(
          listEl.querySelectorAll('[data-meeting-row]')
        ).filter((el) => el.getAttribute('data-meeting-row') !== meeting.id);
        if (remaining.length > 0) {
          pendingListFlipRef.current = Flip.getState(remaining);
        }
      }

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
  const pastRangeStart =
    pastTotal === 0 ? 0 : (displayedPastPage - 1) * PAST_PAGE_SIZE + 1;
  const pastRangeEnd = Math.min(
    pastTotal,
    (displayedPastPage - 1) * PAST_PAGE_SIZE + pastMeetings.length
  );
  const activeTabIndex = activeTab === 'active' ? 0 : 1;

  const summaryParts = [];
  if (liveCount > 0) summaryParts.push(`${liveCount} live`);
  if (scheduledCount > 0) summaryParts.push(`${scheduledCount} scheduled`);

  // One-shot page entrance choreography (lead heading -> action block -> workspace, <= 280ms total)
  useGSAP(
    () => {
      const root = pageRef.current;
      if (!root) return undefined;

      const blocks = Array.from(root.querySelectorAll('[data-meetings-enter]'));
      if (blocks.length === 0) return undefined;

      if (reduced) {
        gsap.fromTo(
          blocks,
          { opacity: 0 },
          {
            opacity: 1,
            duration: DURATION.reduced,
            ease: EASE.ink,
            clearProps: 'opacity',
          }
        );
        return undefined;
      }

      gsap.fromTo(
        blocks,
        { opacity: 0, y: 8 },
        {
          opacity: 1,
          y: 0,
          duration: 0.22,
          ease: EASE.ink,
          stagger: createKizunaStagger({ maxAnimated: 3, maxDelay: 0.075 }),
          clearProps: 'transform,opacity',
        }
      );
      return undefined;
    },
    { scope: pageRef }
  );

  // Initial active-list non-uniform stagger (plays once when first list data arrives)
  useLayoutEffect(() => {
    if (
      hasAnimatedInitialRowsRef.current ||
      isLoadingActive ||
      activeTab !== 'active' ||
      sortedActiveMeetings.length === 0
    ) {
      return undefined;
    }
    hasAnimatedInitialRowsRef.current = true;

    const listEl = activeListRef.current;
    if (!listEl) return undefined;
    const rows = Array.from(listEl.querySelectorAll('[data-meeting-row]'));
    if (rows.length === 0) return undefined;

    const tween = gsap.fromTo(
      rows,
      reduced ? { opacity: 0 } : { opacity: 0, y: 6 },
      {
        opacity: 1,
        y: 0,
        duration: reduced ? DURATION.reduced : 0.22,
        ease: EASE.ink,
        stagger: createKizunaStagger({ maxAnimated: 5, maxDelay: 0.12, reduced }),
        clearProps: 'transform,opacity',
      }
    );
    return () => tween.kill();
  }, [isLoadingActive, activeTab, sortedActiveMeetings.length, reduced]);

  // Smooth Flip gap-close after cancelling a scheduled meeting
  useLayoutEffect(() => {
    const state = pendingListFlipRef.current;
    if (!state) return undefined;
    pendingListFlipRef.current = null;

    const listEl = activeListRef.current;
    if (!listEl || reduced) return undefined;

    const rows = Array.from(listEl.querySelectorAll('[data-meeting-row]'));
    if (rows.length === 0) return undefined;

    const tween = Flip.from(state, {
      targets: rows,
      duration: 0.24,
      ease: EASE.shoji,
      simple: true,
      prune: true,
      onComplete: () => clearMotionProps(rows, 'transform,opacity'),
    });
    return () => tween.kill();
  }, [sortedActiveMeetings, reduced]);

  // Interruptible directional crossfade when switching Active <-> Past tabs
  useLayoutEffect(() => {
    if (tabSlideDir === 0 || !tabPanelRef.current) return undefined;
    const panel = tabPanelRef.current;
    gsap.killTweensOf(panel);
    const tween = gsap.fromTo(
      panel,
      reduced ? { opacity: 0 } : { opacity: 0, x: tabSlideDir * 10 },
      {
        opacity: 1,
        x: 0,
        duration: reduced ? DURATION.reduced : 0.18,
        ease: EASE.ink,
        clearProps: 'transform,opacity',
      }
    );
    return () => tween.kill();
  }, [activeTab, tabSlideDir, reduced]);

  // Cohesive washi ledger page-turn once the new Past page arrives in the DOM:
  // smoothly eases container height (preventing pagination bar jump) while sliding the sheet in.
  useLayoutEffect(() => {
    const turn = pendingPastTurnRef.current;
    if (!turn || activeTab !== 'past' || !pastListRef.current) {
      return undefined;
    }
    pendingPastTurnRef.current = null;

    const { dir, prevHeight } = turn;
    const list = pastListRef.current;
    const viewport = pastViewportRef.current;
    const rangeEl = pastRangeRef.current;

    gsap.killTweensOf(list);
    if (viewport) gsap.killTweensOf(viewport);
    if (rangeEl) gsap.killTweensOf(rangeEl);

    const tl = gsap.timeline({
      onComplete: () => {
        clearMotionProps(list, 'transform,opacity');
        if (viewport) clearMotionProps(viewport, 'height,overflow');
        if (rangeEl) clearMotionProps(rangeEl, 'opacity');
      },
    });

    if (viewport && !reduced && Number.isFinite(prevHeight) && prevHeight > 0) {
      gsap.set(viewport, { height: 'auto' });
      const nextHeight = viewport.getBoundingClientRect().height;
      if (Math.abs(nextHeight - prevHeight) > 2) {
        tl.fromTo(
          viewport,
          { height: prevHeight, overflow: 'hidden' },
          { height: nextHeight, duration: 0.24, ease: EASE.shoji },
          0
        );
      }
    }

    tl.fromTo(
      list,
      reduced ? { opacity: 0, x: 0 } : { opacity: 0, x: dir * 16 },
      {
        opacity: 1,
        x: 0,
        duration: reduced ? DURATION.reduced : 0.24,
        ease: EASE.shoji,
      },
      0
    );

    if (rangeEl) {
      tl.fromTo(
        rangeEl,
        { opacity: 0.45 },
        { opacity: 1, duration: 0.16, ease: EASE.ink },
        0
      );
    }

    return () => tl.kill();
  }, [pastRenderVersion, activeTab, reduced]);

  return (
    <div ref={pageRef} className="py-2 sm:py-4">
      <section className="grid grid-cols-1 gap-10 lg:grid-cols-12 lg:items-start lg:gap-12 xl:gap-16">
        {/* Left Sticky Quick-Action Rail */}
        <div className="lg:sticky lg:top-8 lg:col-span-4">
          {/* Lead: Display Heading */}
          <div data-meetings-enter>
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
          <div data-meetings-enter className="mt-7 sm:mt-8">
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
        <div data-meetings-enter className="lg:col-span-8">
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
                {hasLoadedPastOnce && pastTotal > 0 && (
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
              <span
                ref={pastRangeRef}
                className="hidden pb-2.5 font-ui text-xs tabular-nums text-[var(--ink2)] sm:inline"
              >
                {pastRangeStart}&ndash;{pastRangeEnd} of {pastTotal}
              </span>
            )}
          </div>

          {/* Active & Scheduled Panel */}
          {activeTab === 'active' && (
            <div
              ref={tabPanelRef}
              id="panel-active"
              role="tabpanel"
              aria-labelledby="tab-active"
              key="panel-active"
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
                <SumieEmptyReveal>
                  <div className="flex min-h-[340px] flex-col items-center justify-center px-4 py-12 text-center lg:min-h-[420px]">
                    <div
                      data-sumie-art
                      className="pointer-events-none mb-6 w-full max-w-[260px] select-none sm:max-w-[300px]"
                    >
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
                    <p
                      data-sumie-copy
                      className="font-display text-[22px] leading-snug font-medium tracking-[-0.015em] text-[var(--ink)] sm:text-[26px]"
                    >
                      No active or scheduled meetings
                    </p>
                    <p data-sumie-copy className="mt-1.5 font-ui text-sm text-[var(--ink2)]">
                      Start an instant room or schedule one for later.
                    </p>
                  </div>
                </SumieEmptyReveal>
              ) : (
                <div
                  ref={activeListRef}
                  onPointerLeave={activeHover.hide}
                  className="relative mt-2 flex flex-col gap-1"
                >
                  <MagneticRowHighlight highlightRef={activeHover.highlightRef} />
                  {sortedActiveMeetings.map((m) => {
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
                    const isCancelling = cancellingId === m.id;

                    return (
                      <div
                        key={m.id}
                        data-meeting-row={m.id}
                        data-flip-id={`meeting-${m.id}`}
                        data-live={isLive ? 'true' : undefined}
                        onPointerEnter={(e) => activeHover.moveToRow(e.currentTarget)}
                        className={`relative -mx-3 flex flex-col justify-between gap-4 px-3 py-5 sm:-mx-4 sm:flex-row sm:items-center sm:px-4 sm:py-6 ${
                          isMenuOpen ? 'z-20' : 'z-10'
                        }`}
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

                              <RowActionPopover open={isMenuOpen}>
                                {canInvite && (
                                  <button
                                    type="button"
                                    role="menuitem"
                                    onClick={() => {
                                      setOpenMenuId(null);
                                      setInviteMeeting(m);
                                    }}
                                    className="relative z-10 flex w-full cursor-pointer items-center gap-2.5 px-3.5 py-2.5 text-left font-ui text-xs font-medium text-[var(--ink)]"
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
                                    }}
                                    className="relative z-10 flex w-full items-center gap-2.5 px-3.5 py-2.5 text-left font-ui text-xs font-medium text-[var(--ink)]"
                                  >
                                    <Calendar className="h-3.5 w-3.5 text-[var(--ink2)]" />
                                    <span>Add to Google Calendar</span>
                                  </a>
                                )}

                                {canCancel && (
                                  <>
                                    {(canInvite || calendarUrl) && (
                                      <div className="relative z-10 my-1 border-t border-[var(--rule)]" />
                                    )}
                                    <HoldToCancelItem
                                      isCancelling={isCancelling}
                                      onConfirm={() => handleCancelScheduledMeeting(m)}
                                    />
                                  </>
                                )}
                              </RowActionPopover>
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
              ref={tabPanelRef}
              id="panel-past"
              role="tabpanel"
              aria-labelledby="tab-past"
              key="panel-past"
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
                <SumieEmptyReveal>
                  <div className="flex min-h-[320px] flex-col items-center justify-center px-4 py-12 text-center lg:min-h-[400px]">
                    <div
                      data-sumie-art
                      className="pointer-events-none mb-5 w-full max-w-[185px] select-none sm:max-w-[215px]"
                    >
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
                    <p
                      data-sumie-copy
                      className="font-display text-[20px] leading-snug font-medium tracking-[-0.015em] text-[var(--ink)] sm:text-[24px]"
                    >
                      No past meetings yet
                    </p>
                    <p data-sumie-copy className="mt-1.5 font-ui text-sm text-[var(--ink2)]">
                      Ended meetings will be recorded in this ledger.
                    </p>
                  </div>
                </SumieEmptyReveal>
              ) : (
                <div className="mt-2">
                  {/* Height-synced ledger viewport prevents pagination bar jump between page lengths */}
                  <div
                    ref={pastViewportRef}
                    className="-mx-3 overflow-x-clip px-3 sm:-mx-4 sm:px-4"
                  >
                    {/* Paginated Rows — separated by rhythm and magnetic hover rail */}
                    <div
                      ref={pastListRef}
                      onPointerLeave={pastHover.hide}
                      className="relative flex flex-col gap-0.5"
                    >
                      <MagneticRowHighlight highlightRef={pastHover.highlightRef} />
                      {pastMeetings.map((p) => (
                        <div
                          key={p.id}
                          onPointerEnter={(e) => pastHover.moveToRow(e.currentTarget)}
                          className="relative z-10 -mx-3 flex flex-col justify-between gap-1.5 px-3 py-3.5 sm:-mx-4 sm:flex-row sm:items-center sm:gap-4 sm:px-4 sm:py-4"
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
                  </div>

                  {pastTotal > PAST_PAGE_SIZE && (
                    <nav
                      aria-label="Past meetings pagination"
                      className="mt-4 flex items-center justify-between gap-4 pt-4"
                    >
                      <button
                        type="button"
                        disabled={displayedPastPage <= 1}
                        onClick={() => handleChangePastPage(-1)}
                        className="btn-hanko flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                      >
                        <ChevronLeft className="btn-hanko-arrow-left h-3.5 w-3.5" />
                        <span>Previous</span>
                      </button>

                      <span className="font-ui text-xs tabular-nums text-[var(--ink2)]">
                        Page {displayedPastPage} of {totalPastPages}
                      </span>

                      <button
                        type="button"
                        disabled={!pastHasMore}
                        onClick={() => handleChangePastPage(1)}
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

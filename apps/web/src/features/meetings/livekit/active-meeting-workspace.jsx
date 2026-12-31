import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  LiveKitRoom,
  RoomAudioRenderer,
  useAudioPlayback,
  useConnectionState,
  useRoomContext,
} from '@livekit/components-react';
import { ConnectionState, RoomEvent, ScreenSharePresets, Track } from 'livekit-client';
import {
  Copy,
  MicOff,
  MonitorOff,
  MonitorUp,
  RefreshCw,
  UserMinus,
  UserPlus,
  Volume2,
  WifiOff,
} from 'lucide-react';
import { apiClient } from '@/lib/api-client';
import { DURATION, EASE, gsap, prefersReducedMotion } from '@/lib/motion';
import { usePresence } from '@/lib/use-motion';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { AnimatedCheck, InkProgressBar } from '@/components/ui/enso-loader';
import { VideoStage } from './video-stage';
import { SideDrawer } from './side-drawer';
import { MeetingControls } from './meeting-controls';
import { useMeetingChat } from './use-meeting-chat';
import { useCollaborativeNotes } from './use-collaborative-notes';
import { classifyDisconnectReason } from './chat-state';

const MEETING_SOUNDS = {
  join: { url: '/sounds/zen-start.mp3', volume: 0.55, rate: 1.0 },
  leave: { url: '/sounds/zen-stop.mp3', volume: 0.55, rate: 1.0 },
  message: { url: '/sounds/zen-notification.mp3', volume: 0.55, rate: 1.0 },
  shareStart: { url: '/sounds/zen-start.mp3', volume: 0.42, rate: 1.25 },
  shareStop: { url: '/sounds/zen-stop.mp3', volume: 0.42, rate: 1.25 },
};
const meetingSoundCache = {};
const meetingSoundLastPlayed = {};

function preloadMeetingSounds() {
  if (typeof Audio === 'undefined') return;
  Object.entries(MEETING_SOUNDS).forEach(([kind, cfg]) => {
    if (meetingSoundCache[kind]) return;
    try {
      const audio = new Audio(cfg.url);
      audio.preload = 'auto';
      audio.volume = cfg.volume;
      audio.playbackRate = cfg.rate;
      audio.load();
      meetingSoundCache[kind] = audio;
    } catch {
      // ignore audio preload errors
    }
  });
}

function playMeetingSound(kind) {
  const cfg = MEETING_SOUNDS[kind];
  if (!cfg || typeof Audio === 'undefined') return;
  const now = Date.now();
  const cooldownMs = kind === 'leave' ? 1200 : 250;
  if (now - (meetingSoundLastPlayed[kind] || 0) < cooldownMs) return;
  meetingSoundLastPlayed[kind] = now;

  try {
    let audio = meetingSoundCache[kind];
    if (!audio) {
      audio = new Audio(cfg.url);
      audio.preload = 'auto';
      meetingSoundCache[kind] = audio;
    }
    audio.volume = cfg.volume;
    audio.playbackRate = cfg.rate;
    audio.currentTime = 0;
    audio.play()?.catch(() => {});
  } catch {
    // ignore browser audio restriction errors
  }
}

function useHeaderElapsed(startedAt) {
  const [elapsed, setElapsed] = useState('00:00');

  useEffect(() => {
    const origin = startedAt ? new Date(startedAt).getTime() : Date.now();
    const update = () => {
      const secs = Math.max(0, Math.floor((Date.now() - origin) / 1000));
      const h = Math.floor(secs / 3600);
      const m = Math.floor((secs % 3600) / 60);
      const s = secs % 60;
      const mm = String(m).padStart(2, '0');
      const ss = String(s).padStart(2, '0');
      setElapsed(h > 0 ? `${h}:${mm}:${ss}` : `${mm}:${ss}`);
    };
    update();
    const id = window.setInterval(update, 1000);
    return () => window.clearInterval(id);
  }, [startedAt]);

  return elapsed;
}

function TopHeader({ meeting, roomId, copiedLink, onCopyLink }) {
  const connectionState = useConnectionState();
  const elapsed = useHeaderElapsed(meeting?.started_at);

  const isConnecting = connectionState === ConnectionState.Connecting;
  const isReconnecting =
    connectionState === ConnectionState.Reconnecting ||
    connectionState === ConnectionState.SignalReconnecting;
  const isConnected = connectionState === ConnectionState.Connected;

  return (
    <header className="relative shrink-0 border-b border-[var(--rule)] bg-[var(--bg)] pt-[env(safe-area-inset-top)]">
      {/* 2px scarlet ink progress bar during connecting/reconnecting */}
      {(isConnecting || isReconnecting) && (
        <InkProgressBar className="absolute top-0 right-0 left-0" />
      )}

      <div className="flex h-12 items-center justify-between gap-2 px-3 md:h-13 md:px-6">
        <div className="flex min-w-0 items-center gap-3 md:gap-4">
          <div className="hidden shrink-0 items-baseline gap-1.5 sm:flex">
            <span className="font-display text-lg font-semibold text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-sm font-bold text-[var(--red)]">絆</span>
          </div>

          <button
            type="button"
            onClick={onCopyLink}
            className="inline-flex min-h-[40px] min-w-0 cursor-pointer items-center gap-1.5 bg-transparent px-1.5 py-1 text-xs tabular-nums text-[var(--ink)] transition-colors hover:bg-[var(--s1)] sm:min-h-0 sm:px-2 sm:text-[var(--ink2)] sm:hover:text-[var(--ink)]"
            title="Copy meeting invite link"
          >
            <span className="truncate font-medium sm:hidden">
              {meeting?.title || meeting?.room_name || roomId}
            </span>
            <span className="hidden sm:inline">{meeting?.room_name || roomId}</span>
            {copiedLink ? (
              <AnimatedCheck className="h-3.5 w-3.5 shrink-0 text-[var(--ok)]" />
            ) : (
              <Copy className="h-3.5 w-3.5 shrink-0 text-[var(--ink2)]" />
            )}
          </button>

          {meeting?.title && (
            <span className="hidden truncate text-xs text-[var(--ink2)] md:inline">
              {meeting.title}
            </span>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-2 sm:gap-4">
          <span
            className={`inline-flex items-center gap-1.5 text-xs font-medium ${
              isConnected
                ? 'text-[var(--ink)]'
                : isReconnecting
                  ? 'text-[var(--warn)]'
                  : 'text-[var(--ink2)]'
            }`}
          >
            <span
              className={`h-1.5 w-1.5 rounded-full ${
                isConnected
                  ? 'bg-[var(--red)]'
                  : isReconnecting
                    ? 'bg-[var(--warn)]'
                    : 'bg-[var(--rule-strong)]'
              }`}
            />
            <span className="tabular-nums md:hidden">
              {isConnected
                ? elapsed
                : isReconnecting
                  ? 'Reconnecting'
                  : 'Connecting'}
            </span>
            <span className="hidden md:inline">
              {isConnected
                ? 'Live'
                : isReconnecting
                  ? 'Reconnecting'
                  : 'Connecting'}
            </span>
          </span>

          <ThemeToggle />
        </div>
      </div>
    </header>
  );
}

function StatusBanners({
  mediaFailure,
  onDismissMediaFailure,
  isAutoRecovering,
}) {
  const connectionState = useConnectionState();
  const { canPlayAudio, startAudio } = useAudioPlayback();

  const isReconnecting =
    isAutoRecovering ||
    connectionState === ConnectionState.Reconnecting ||
    connectionState === ConnectionState.SignalReconnecting;

  return (
    <div className="shrink-0">
      {isReconnecting && (
        <div className="flex items-center justify-center gap-2 border-b border-[var(--rule)] bg-[var(--s2)] px-4 py-2 text-xs text-[var(--ink)]">
          <WifiOff className="h-3.5 w-3.5 text-[var(--warn)]" />
          <span>
            {isAutoRecovering
              ? 'Reconnecting to meeting...'
              : 'Connection unstable. Reconnecting to media server...'}
          </span>
        </div>
      )}

      {!canPlayAudio && (
        <div className="flex items-center justify-between gap-3 border-b border-[var(--red)] bg-[var(--red)]/10 px-4 py-2 text-xs text-[var(--ink)]">
          <div className="flex items-center gap-2">
            <Volume2 className="h-4 w-4 text-[var(--red)]" />
            <span>Your browser blocked remote audio playback.</span>
          </div>
          <button
            type="button"
            onClick={() => startAudio()}
            className="cursor-pointer bg-[var(--red)] px-3 py-1 font-ui text-xs font-bold text-white hover:bg-[var(--red-hover)]"
          >
            Enable Audio
          </button>
        </div>
      )}

      {mediaFailure && (
        <div className="flex items-center justify-between gap-3 border-b border-[var(--rule)] bg-[var(--s2)] px-4 py-2 text-xs text-[var(--ink2)]">
          <span>{mediaFailure}</span>
          <button
            type="button"
            onClick={onDismissMediaFailure}
            className="cursor-pointer text-[var(--ink)] underline"
          >
            Dismiss
          </button>
        </div>
      )}
    </div>
  );
}

/**
 * GPU-composited enter/exit wrapper for ephemeral in-call status toasts and approval cards.
 */
function AnimatedOverlayChip({ closing = false, fromY = -6, className = '', children }) {
  const elRef = useRef(null);

  useLayoutEffect(() => {
    const el = elRef.current;
    if (!el) return undefined;
    const reduced = prefersReducedMotion();
    const tween = gsap.fromTo(
      el,
      reduced ? { opacity: 0 } : { opacity: 0, y: fromY },
      {
        opacity: 1,
        y: 0,
        duration: reduced ? DURATION.reduced : 0.18,
        ease: EASE.ink,
        clearProps: 'transform,opacity',
      }
    );
    return () => tween.kill();
  }, [fromY]);

  useLayoutEffect(() => {
    if (!closing || !elRef.current) return undefined;
    const el = elRef.current;
    const reduced = prefersReducedMotion();
    const tween = gsap.to(
      el,
      reduced
        ? { opacity: 0, duration: DURATION.exitFast, ease: EASE.ink }
        : { opacity: 0, y: fromY * 0.7, duration: 0.14, ease: EASE.ink }
    );
    return () => tween.kill();
  }, [closing, fromY]);

  return (
    <div ref={elRef} className={className}>
      {children}
    </div>
  );
}

/**
 * Listens to LiveKit ParticipantConnected / ParticipantDisconnected events
 * (which only fire for peers joining/leaving AFTER local connect) and renders
 * subtle auto-dismissing notifications with smooth GSAP enter/exit.
 */
function JoinLeaveToasts() {
  const room = useRoomContext();
  const [toasts, setToasts] = useState([]);
  const timersRef = useRef(new Map());

  useEffect(() => {
    if (!room) return undefined;

    const pushToast = (kind, participant) => {
      const name = participant?.name || participant?.identity || 'A participant';
      const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
      setToasts((prev) => [...prev.slice(-2), { id, kind, name, closing: false }]);

      const fadeTimer = window.setTimeout(() => {
        setToasts((prev) =>
          prev.map((t) => (t.id === id ? { ...t, closing: true } : t))
        );
        const removeTimer = window.setTimeout(() => {
          setToasts((prev) => prev.filter((t) => t.id !== id));
          timersRef.current.delete(`${id}-rm`);
        }, 160);
        timersRef.current.set(`${id}-rm`, removeTimer);
        timersRef.current.delete(id);
      }, 3350);
      timersRef.current.set(id, fadeTimer);
    };

    const onConnected = (p) => {
      pushToast('joined', p);
      playMeetingSound('join');
    };
    const onDisconnected = (p) => {
      pushToast('left', p);
      playMeetingSound('leave');
    };
    const onTrackPublished = (pub) => {
      if (pub?.source === Track.Source.ScreenShare) {
        playMeetingSound('shareStart');
      }
    };
    const onTrackUnpublished = (pub) => {
      if (pub?.source === Track.Source.ScreenShare) {
        playMeetingSound('shareStop');
      }
    };

    room.on(RoomEvent.ParticipantConnected, onConnected);
    room.on(RoomEvent.ParticipantDisconnected, onDisconnected);
    room.on(RoomEvent.LocalTrackPublished, onTrackPublished);
    room.on(RoomEvent.LocalTrackUnpublished, onTrackUnpublished);
    room.on(RoomEvent.TrackPublished, onTrackPublished);
    room.on(RoomEvent.TrackUnpublished, onTrackUnpublished);

    const activeTimers = timersRef.current;
    return () => {
      room.off(RoomEvent.ParticipantConnected, onConnected);
      room.off(RoomEvent.ParticipantDisconnected, onDisconnected);
      room.off(RoomEvent.LocalTrackPublished, onTrackPublished);
      room.off(RoomEvent.LocalTrackUnpublished, onTrackUnpublished);
      room.off(RoomEvent.TrackPublished, onTrackPublished);
      room.off(RoomEvent.TrackUnpublished, onTrackUnpublished);
      activeTimers.forEach((t) => window.clearTimeout(t));
      activeTimers.clear();
    };
  }, [room]);

  if (toasts.length === 0) return null;

  return (
    <div
      aria-live="polite"
      className="pointer-events-none absolute top-3 left-3 z-30 flex flex-col gap-1.5"
    >
      {toasts.map((t) => (
        <AnimatedOverlayChip
          key={t.id}
          closing={t.closing}
          fromY={-6}
          className="flex items-center gap-2 border border-[var(--rule-strong)] bg-[var(--bg)]/95 px-3 py-1.5 text-xs text-[var(--ink)]"
        >
          {t.kind === 'joined' ? (
            <UserPlus className="h-3.5 w-3.5 text-[var(--ok)]" />
          ) : (
            <UserMinus className="h-3.5 w-3.5 text-[var(--ink2)]" />
          )}
          <span>
            <strong className="font-semibold">{t.name}</strong>{' '}
            {t.kind === 'joined' ? 'joined the meeting' : 'left the meeting'}
          </span>
        </AnimatedOverlayChip>
      ))}
    </div>
  );
}

function EndMeetingDialog({ open, onCancel, onConfirm, isEnding, error }) {
  const cancelBtnRef = useRef(null);
  const { isMounted, backdropRef, panelRef } = usePresence(open, {
    preset: 'modal',
  });

  useEffect(() => {
    if (!open || !isMounted) return undefined;
    cancelBtnRef.current?.focus();
    const onKeyDown = (e) => {
      if (e.key === 'Escape' && !isEnding) onCancel();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [open, isMounted, isEnding, onCancel]);

  if (!isMounted) return null;

  return (
    <div
      ref={backdropRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby="end-meeting-title"
      className="fixed inset-0 z-50 flex items-end justify-center bg-black/60 p-0 sm:items-center sm:p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !isEnding) onCancel();
      }}
    >
      <div
        ref={panelRef}
        className="w-full border-t border-[var(--rule-strong)] bg-[var(--bg)] px-5 pt-6 pb-[max(1.5rem,env(safe-area-inset-bottom))] text-[var(--ink)] sm:max-w-md sm:border sm:p-6"
      >
        <h2
          id="end-meeting-title"
          className="font-ui text-xl font-semibold text-[var(--ink)]"
        >
          End meeting for everyone?
        </h2>
        <p className="mt-2 text-sm leading-relaxed text-[var(--ink2)]">
          Everyone will be disconnected and the room will close.
        </p>

        {error && (
          <div className="mt-4 bg-[var(--s1)] p-3 text-xs text-[var(--err)]">
            {error}
          </div>
        )}

        <div className="mt-6 flex flex-col-reverse gap-2.5 sm:flex-row sm:items-center sm:justify-end sm:gap-3">
          <button
            ref={cancelBtnRef}
            type="button"
            disabled={isEnding}
            onClick={onCancel}
            className="h-12 w-full cursor-pointer border border-[var(--rule-strong)] bg-transparent px-4 text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:opacity-50 sm:h-10 sm:w-auto sm:text-xs"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={isEnding}
            onClick={onConfirm}
            className="btn-hanko h-12 w-full cursor-pointer bg-[var(--red)] px-5 text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60 sm:h-10 sm:w-auto sm:text-xs"
          >
            {isEnding ? 'Ending...' : 'End meeting'}
          </button>
        </div>
      </div>
    </div>
  );
}

function RemoveParticipantDialog({
  participant,
  onCancel,
  onConfirm,
  isRemoving,
  error,
}) {
  const cancelBtnRef = useRef(null);
  const open = Boolean(participant);
  const [renderedParticipant, setRenderedParticipant] = useState(participant);

  useEffect(() => {
    if (participant) {
      setRenderedParticipant(participant);
    }
  }, [participant]);

  const { isMounted, backdropRef, panelRef } = usePresence(open, {
    preset: 'modal',
    onExited: () => setRenderedParticipant(null),
  });

  useEffect(() => {
    if (!open || !isMounted) return undefined;
    cancelBtnRef.current?.focus();
    const onKeyDown = (e) => {
      if (e.key === 'Escape' && !isRemoving) onCancel();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [open, isMounted, isRemoving, onCancel]);

  const activeParticipant = participant || renderedParticipant;
  if (!isMounted || !activeParticipant) return null;

  const displayName =
    activeParticipant.name ||
    activeParticipant.identity ||
    'this participant';

  return (
    <div
      ref={backdropRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby="remove-participant-title"
      className="fixed inset-0 z-50 flex items-end justify-center bg-black/60 p-0 sm:items-center sm:p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !isRemoving) onCancel();
      }}
    >
      <div
        ref={panelRef}
        className="w-full border-t border-[var(--rule-strong)] bg-[var(--bg)] px-5 pt-6 pb-[max(1.5rem,env(safe-area-inset-bottom))] text-[var(--ink)] sm:max-w-md sm:border sm:p-6"
      >
        <h2
          id="remove-participant-title"
          className="font-ui text-xl font-semibold text-[var(--ink)]"
        >
          Remove {displayName}?
        </h2>
        <p className="mt-2 text-sm leading-relaxed text-[var(--ink2)]">
          They will be disconnected immediately and won&apos;t be able to rejoin
          this meeting.
        </p>

        {error && (
          <div className="mt-4 bg-[var(--s1)] p-3 text-xs text-[var(--err)]">
            {error}
          </div>
        )}

        <div className="mt-6 flex flex-col-reverse gap-2.5 sm:flex-row sm:items-center sm:justify-end sm:gap-3">
          <button
            ref={cancelBtnRef}
            type="button"
            disabled={isRemoving}
            onClick={onCancel}
            className="h-12 w-full cursor-pointer border border-[var(--rule-strong)] bg-transparent px-4 text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:opacity-50 sm:h-10 sm:w-auto sm:text-xs"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={isRemoving}
            onClick={onConfirm}
            className="btn-hanko h-12 w-full cursor-pointer bg-[var(--red)] px-5 text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60 sm:h-10 sm:w-auto sm:text-xs"
          >
            {isRemoving ? 'Removing...' : 'Remove'}
          </button>
        </div>
      </div>
    </div>
  );
}

/**
 * Safety net for double LiveKit + WebSocket dropouts during EndMeeting or policy changes:
 * when LiveKit finishes reconnecting, verifies authoritative meeting status from services/meeting.
 */
function RoomReconnectGuard({
  roomId,
  onConnected,
  onRoomEnded,
  onRemoved,
  onPolicySync,
}) {
  const room = useRoomContext();
  const onConnectedRef = useRef(onConnected);
  const onRoomEndedRef = useRef(onRoomEnded);
  const onRemovedRef = useRef(onRemoved);
  const onPolicySyncRef = useRef(onPolicySync);

  useEffect(() => {
    onConnectedRef.current = onConnected;
    onRoomEndedRef.current = onRoomEnded;
    onRemovedRef.current = onRemoved;
    onPolicySyncRef.current = onPolicySync;
  }, [onConnected, onRoomEnded, onRemoved, onPolicySync]);

  useEffect(() => {
    if (!room || !roomId) return undefined;

    const handleConnected = () => {
      onConnectedRef.current?.();
    };

    const handleReconnected = async () => {
      onConnectedRef.current?.();
      try {
        const res = await apiClient.get(
          `/api/v1/meetings/${encodeURIComponent(roomId)}`
        );
        const latest = res.data?.meeting;
        if (!latest) return;
        if (latest.status === 'ended') {
          onRoomEndedRef.current?.();
          return;
        }
        if (typeof latest.allow_screen_share === 'boolean') {
          onPolicySyncRef.current?.(latest.allow_screen_share);
        }
      } catch (err) {
        if (
          err?.response?.status === 403 &&
          err?.response?.data?.code === 'participant_removed'
        ) {
          onRemovedRef.current?.();
        }
      }
    };

    room.on(RoomEvent.Connected, handleConnected);
    room.on(RoomEvent.Reconnected, handleReconnected);
    return () => {
      room.off(RoomEvent.Connected, handleConnected);
      room.off(RoomEvent.Reconnected, handleReconnected);
    };
  }, [room, roomId]);

  return null;
}

function ControlNoticeToasts({ notices }) {
  if (!notices || notices.length === 0) return null;

  return (
    <div
      aria-live="polite"
      className="pointer-events-none absolute top-3 left-1/2 z-30 flex -translate-x-1/2 flex-col items-center gap-1.5"
    >
      {notices.map((n) => (
        <AnimatedOverlayChip
          key={n.id}
          closing={n.closing}
          fromY={-6}
          className="flex items-center gap-2 border border-[var(--rule-strong)] bg-[var(--bg)]/95 px-3.5 py-2 text-xs font-medium text-[var(--ink)]"
        >
          {n.kind === 'muted' ? (
            <MicOff className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
          ) : n.kind === 'policy_enabled' ? (
            <MonitorUp className="h-3.5 w-3.5 shrink-0 text-[var(--ok)]" />
          ) : (
            <MonitorOff className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
          )}
          <span>{n.text}</span>
        </AnimatedOverlayChip>
      ))}
    </div>
  );
}

/**
 * Single LiveKit seam wrapping the entire active meeting workspace:
 * Top Header, Status Banners, Responsive Video Stage (Grid + Speaker),
 * Collapsible Side Drawer (People/Chat/Minutes), Unified Bottom Controls,
 * Join/Leave Toasts, Host Controls, and confirmation dialogs.
 */
export function ActiveMeetingWorkspace({
  roomId,
  meeting,
  participantRole,
  token,
  realtimeToken,
  currentUserId,
  currentUserName,
  serverUrl,
  initialMedia,
  onMediaStateChange,
  onLeaveRoom,
  onEndMeetingForAll,
  onMeetingUpdate,
  onRemoved,
  onRoomEnded,
  onRejoin,
}) {
  const isHost = participantRole === 'host';
  const [layoutMode, setLayoutMode] = useState('grid'); // 'grid' | 'sidebar' | 'focus'
  const [hasActiveShare, setHasActiveShare] = useState(false);
  const [activeDrawerTab, setActiveDrawerTab] = useState(null); // null | 'people' | 'chat' | 'minutes'
  const [pinnedIdentity, setPinnedIdentity] = useState(null);
  const [showEndDialog, setShowEndDialog] = useState(false);
  const [isEnding, setIsEnding] = useState(false);
  const [endError, setEndError] = useState('');
  const [copiedLink, setCopiedLink] = useState(false);

  // Host control state
  const [allowScreenShare, setAllowScreenShare] = useState(
    () => meeting?.allow_screen_share ?? true
  );
  const [isUpdatingScreenShare, setIsUpdatingScreenShare] = useState(false);
  const [accessMode, setAccessMode] = useState(
    () => meeting?.access_mode || 'open'
  );
  const [isUpdatingAccessMode, setIsUpdatingAccessMode] = useState(false);
  const [notesMode, setNotesMode] = useState(
    () => meeting?.notes_mode || 'host_only'
  );
  const [isUpdatingNotesMode, setIsUpdatingNotesMode] = useState(false);
  const [noteEditors, setNoteEditors] = useState([]);
  const [updatingNoteEditorIds, setUpdatingNoteEditorIds] = useState(() => new Set());
  const [pendingJoinRequests, setPendingJoinRequests] = useState([]);
  const [decidingRequestIds, setDecidingRequestIds] = useState(() => new Set());
  const [mutingIds, setMutingIds] = useState(() => new Set());
  const [hostActionError, setHostActionError] = useState('');
  const [removeTarget, setRemoveTarget] = useState(null);
  const [isRemoving, setIsRemoving] = useState(false);
  const [removeError, setRemoveError] = useState('');
  const [controlNotices, setControlNotices] = useState([]);

  const [disconnectError, setDisconnectError] = useState('');
  const [disconnectKind, setDisconnectKind] = useState(null); // null | 'recoverable' | 'duplicate_identity'
  const [isAutoRecovering, setIsAutoRecovering] = useState(false);
  const [isRejoining, setIsRejoining] = useState(false);
  const [isOffline, setIsOffline] = useState(() =>
    typeof navigator !== 'undefined' ? !navigator.onLine : false
  );
  const [mediaFailure, setMediaFailure] = useState('');
  const [chatDraft, setChatDraft] = useState('');

  const terminalHandledRef = useRef(false);
  const explicitLeaveRef = useRef(false);
  const hasPlayedSelfJoinRef = useRef(false);
  const unmountedRef = useRef(false);
  const autoRecoverAttemptedRef = useRef(false);
  const autoRecoverInFlightRef = useRef(false);
  const onRejoinRef = useRef(onRejoin);
  const onRemovedRef = useRef(onRemoved);
  const onRoomEndedRef = useRef(onRoomEnded);
  const onLeaveRoomRef = useRef(onLeaveRoom);
  const noticeTimersRef = useRef(new Map());
  const hostErrTimerRef = useRef(null);
  const notesFrameRef = useRef(null);

  useEffect(() => {
    onRejoinRef.current = onRejoin;
    onRemovedRef.current = onRemoved;
    onRoomEndedRef.current = onRoomEnded;
    onLeaveRoomRef.current = onLeaveRoom;
  }, [onRejoin, onRemoved, onRoomEnded, onLeaveRoom]);

  useEffect(() => {
    unmountedRef.current = false;
    preloadMeetingSounds();
    return () => {
      unmountedRef.current = true;
    };
  }, []);

  useEffect(() => {
    const onOffline = () => setIsOffline(true);
    const onOnline = () => setIsOffline(false);
    window.addEventListener('offline', onOffline);
    window.addEventListener('online', onOnline);
    return () => {
      window.removeEventListener('offline', onOffline);
      window.removeEventListener('online', onOnline);
    };
  }, []);

  useEffect(() => {
    if (typeof meeting?.allow_screen_share === 'boolean') {
      setAllowScreenShare(meeting.allow_screen_share);
    }
  }, [meeting?.allow_screen_share]);

  useEffect(() => {
    if (meeting?.access_mode === 'open' || meeting?.access_mode === 'approval') {
      setAccessMode(meeting.access_mode);
    }
  }, [meeting?.access_mode]);

  useEffect(() => {
    if (
      meeting?.notes_mode === 'off' ||
      meeting?.notes_mode === 'host_only' ||
      meeting?.notes_mode === 'all'
    ) {
      setNotesMode(meeting.notes_mode);
    }
  }, [meeting?.notes_mode]);

  useEffect(() => {
    if (notesMode === 'off' && !isHost && activeDrawerTab === 'minutes') {
      setActiveDrawerTab(null);
    }
  }, [notesMode, isHost, activeDrawerTab]);

  const loadPendingJoinRequests = useCallback(async () => {
    if (!isHost || !roomId) return;
    try {
      const res = await apiClient.get(
        `/api/v1/meetings/${encodeURIComponent(roomId)}/join-requests`
      );
      if (unmountedRef.current) return;
      setPendingJoinRequests(Array.isArray(res.data?.requests) ? res.data.requests : []);
    } catch {
      // Non-fatal: live control events still deliver new requests
    }
  }, [isHost, roomId]);

  useEffect(() => {
    if (isHost) {
      loadPendingJoinRequests();
    }
  }, [isHost, loadPendingJoinRequests]);

  useEffect(() => {
    const timers = noticeTimersRef.current;
    return () => {
      timers.forEach((t) => window.clearTimeout(t));
      timers.clear();
      if (hostErrTimerRef.current) {
        window.clearTimeout(hostErrTimerRef.current);
      }
    };
  }, []);

  const pushControlNotice = useCallback((kind, text) => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    setControlNotices((prev) => [...prev.slice(-2), { id, kind, text, closing: false }]);
    const fadeTimer = window.setTimeout(() => {
      setControlNotices((prev) =>
        prev.map((n) => (n.id === id ? { ...n, closing: true } : n))
      );
      const removeTimer = window.setTimeout(() => {
        setControlNotices((prev) => prev.filter((n) => n.id !== id));
        noticeTimersRef.current.delete(`${id}-rm`);
      }, 160);
      noticeTimersRef.current.set(`${id}-rm`, removeTimer);
      noticeTimersRef.current.delete(id);
    }, 4350);
    noticeTimersRef.current.set(id, fadeTimer);
  }, []);

  const showHostActionError = useCallback((msg) => {
    setHostActionError(msg);
    if (hostErrTimerRef.current) {
      window.clearTimeout(hostErrTimerRef.current);
    }
    hostErrTimerRef.current = window.setTimeout(() => {
      setHostActionError('');
      hostErrTimerRef.current = null;
    }, 4500);
  }, []);

  const triggerRemovedOnce = useCallback(() => {
    if (terminalHandledRef.current) return;
    terminalHandledRef.current = true;
    playMeetingSound('leave');
    onRemovedRef.current?.();
  }, []);

  const triggerEndedOnce = useCallback(() => {
    if (terminalHandledRef.current) return;
    terminalHandledRef.current = true;
    playMeetingSound('leave');
    onRoomEndedRef.current?.();
  }, []);

  const handlePolicySync = useCallback(
    (nextAllow) => {
      setAllowScreenShare(nextAllow);
      onMeetingUpdate?.((prev) =>
        prev ? { ...prev, allow_screen_share: nextAllow } : prev
      );
    },
    [onMeetingUpdate]
  );

  const handleControlEvent = useCallback(
    (ctrl) => {
      if (!ctrl) return;
      switch (ctrl.action) {
        case 'muted':
          pushControlNotice('muted', ctrl.notice);
          break;
        case 'removed':
          triggerRemovedOnce();
          break;
        case 'meeting_ended':
          triggerEndedOnce();
          break;
        case 'screen_share_policy':
          handlePolicySync(ctrl.allowScreenShare);
          if (!isHost) {
            pushControlNotice(
              ctrl.allowScreenShare ? 'policy_enabled' : 'policy_disabled',
              ctrl.allowScreenShare
                ? 'The host enabled screen sharing.'
                : 'The host disabled screen sharing.'
            );
          }
          break;
        case 'access_mode_policy':
          setAccessMode(ctrl.accessMode);
          onMeetingUpdate?.((prev) =>
            prev ? { ...prev, access_mode: ctrl.accessMode } : prev
          );
          if (ctrl.accessMode === 'open') {
            setPendingJoinRequests([]);
          }
          break;
        case 'notes_policy':
          setNotesMode(ctrl.notesMode);
          onMeetingUpdate?.((prev) =>
            prev ? { ...prev, notes_mode: ctrl.notesMode } : prev
          );
          if (!isHost && ctrl.notesMode === 'off') {
            pushControlNotice('notes_off', 'The host turned off meeting notes.');
          }
          break;
        case 'notes_editor_updated':
          if (ctrl.userId) {
            setNoteEditors((prev) => {
              const has = prev.includes(ctrl.userId);
              if (ctrl.canEdit && !has) return [...prev, ctrl.userId];
              if (!ctrl.canEdit && has) return prev.filter((id) => id !== ctrl.userId);
              return prev;
            });
            if (!isHost && ctrl.userId === currentUserId) {
              pushControlNotice(
                ctrl.canEdit ? 'notes_granted' : 'notes_revoked',
                ctrl.canEdit
                  ? 'The host gave you permission to edit meeting notes.'
                  : 'Your meeting notes access is now view-only.'
              );
            }
          }
          break;
        case 'join_requested':
          if (isHost && ctrl.userId) {
            setPendingJoinRequests((prev) => {
              if (prev.some((r) => r.user_id === ctrl.userId)) return prev;
              return [
                ...prev,
                {
                  user_id: ctrl.userId,
                  display_name: ctrl.displayName || 'Attendee',
                  status: 'pending',
                },
              ];
            });
            playMeetingSound('message');
          }
          break;
        case 'join_request_resolved':
          if (isHost && ctrl.userId) {
            setPendingJoinRequests((prev) =>
              prev.filter((r) => r.user_id !== ctrl.userId)
            );
          }
          break;
        default:
          break;
      }
    },
    [isHost, currentUserId, handlePolicySync, onMeetingUpdate, pushControlNotice, triggerEndedOnce, triggerRemovedOnce]
  );

  const handleUnreadChatMessage = useCallback(() => {
    playMeetingSound('message');
  }, []);

  const handleNotesFrame = useCallback((frame) => {
    notesFrameRef.current?.(frame);
  }, []);

  const chat = useMeetingChat({
    roomName: meeting?.room_name || roomId,
    realtimeToken,
    currentUserId,
    isChatOpen: activeDrawerTab === 'chat',
    enabled: !disconnectError,
    onControlEvent: handleControlEvent,
    onUnreadMessage: handleUnreadChatMessage,
    onNotesFrame: handleNotesFrame,
  });

  const notes = useCollaborativeNotes({
    roomId: meeting?.id || roomId,
    isHost,
    currentUserId,
    currentUserName,
    notesMode,
    editors: noteEditors,
    onSyncEditors: setNoteEditors,
    wsStatus: chat.status,
    sendFrame: chat.sendFrame,
    notesFrameRef,
  });

  const handleMuteParticipant = useCallback(
    async (participant) => {
      const targetId = participant?.identity;
      if (!targetId) return;
      setHostActionError('');
      setMutingIds((prev) => {
        const next = new Set(prev);
        next.add(targetId);
        return next;
      });
      try {
        await apiClient.post(
          `/api/v1/meetings/${encodeURIComponent(roomId)}/participants/${encodeURIComponent(targetId)}/mute`
        );
      } catch (err) {
        showHostActionError(
          err.response?.data?.message ||
            'Could not mute participant. Please try again.'
        );
      } finally {
        setMutingIds((prev) => {
          const next = new Set(prev);
          next.delete(targetId);
          return next;
        });
      }
    },
    [roomId, showHostActionError]
  );

  const handleRequestRemoveParticipant = useCallback((participant) => {
    setRemoveError('');
    setRemoveTarget(participant);
  }, []);

  const handleConfirmRemove = async () => {
    if (!removeTarget?.identity) return;
    setRemoveError('');
    setIsRemoving(true);
    try {
      await apiClient.post(
        `/api/v1/meetings/${encodeURIComponent(roomId)}/participants/${encodeURIComponent(removeTarget.identity)}/remove`
      );
      setRemoveTarget(null);
    } catch (err) {
      setRemoveError(
        err.response?.data?.message ||
          'Could not remove participant. Please try again.'
      );
    } finally {
      setIsRemoving(false);
    }
  };

  const handleToggleScreenSharePolicy = useCallback(
    async (nextAllow) => {
      const prevAllow = allowScreenShare;
      setHostActionError('');
      setAllowScreenShare(nextAllow);
      setIsUpdatingScreenShare(true);
      try {
        const res = await apiClient.patch(
          `/api/v1/meetings/${encodeURIComponent(roomId)}/settings`,
          { allow_screen_share: nextAllow }
        );
        const updated = res.data?.meeting;
        if (updated) {
          onMeetingUpdate?.(updated);
          setAllowScreenShare(Boolean(updated.allow_screen_share));
        }
      } catch (err) {
        setAllowScreenShare(prevAllow);
        showHostActionError(
          err.response?.data?.message ||
            'Could not update screen-sharing setting.'
        );
      } finally {
        setIsUpdatingScreenShare(false);
      }
    },
    [allowScreenShare, roomId, onMeetingUpdate, showHostActionError]
  );

  const handleToggleAccessMode = useCallback(
    async (nextMode) => {
      const prevMode = accessMode;
      setHostActionError('');
      setAccessMode(nextMode);
      setIsUpdatingAccessMode(true);
      try {
        const res = await apiClient.patch(
          `/api/v1/meetings/${encodeURIComponent(roomId)}/settings`,
          { access_mode: nextMode }
        );
        const updated = res.data?.meeting;
        const resolvedMode = updated?.access_mode || nextMode;
        setAccessMode(resolvedMode);
        if (updated) {
          onMeetingUpdate?.(updated);
        }
        if (resolvedMode === 'open') {
          setPendingJoinRequests([]);
        }
      } catch (err) {
        setAccessMode(prevMode);
        showHostActionError(
          err.response?.data?.message ||
            'Could not update meeting access setting.'
        );
      } finally {
        setIsUpdatingAccessMode(false);
      }
    },
    [accessMode, roomId, onMeetingUpdate, showHostActionError]
  );

  const handleUpdateNotesMode = useCallback(
    async (nextMode) => {
      const prevMode = notesMode;
      setHostActionError('');
      setNotesMode(nextMode);
      setIsUpdatingNotesMode(true);
      try {
        const res = await apiClient.patch(
          `/api/v1/meetings/${encodeURIComponent(roomId)}/settings`,
          { notes_mode: nextMode }
        );
        const updated = res.data?.meeting;
        const resolved = updated?.notes_mode || nextMode;
        setNotesMode(resolved);
        if (updated) {
          onMeetingUpdate?.(updated);
        }
      } catch (err) {
        setNotesMode(prevMode);
        showHostActionError(
          err.response?.data?.message || 'Could not update notes setting.'
        );
      } finally {
        setIsUpdatingNotesMode(false);
      }
    },
    [notesMode, roomId, onMeetingUpdate, showHostActionError]
  );

  const handleToggleNoteEditor = useCallback(
    async (targetUserId, nextCanEdit) => {
      if (!targetUserId) return;
      setHostActionError('');
      setUpdatingNoteEditorIds((prev) => {
        const next = new Set(prev);
        next.add(targetUserId);
        return next;
      });
      try {
        const url = `/api/v1/meetings/${encodeURIComponent(roomId)}/notes/editors/${encodeURIComponent(targetUserId)}`;
        const res = nextCanEdit
          ? await apiClient.put(url)
          : await apiClient.delete(url);
        if (Array.isArray(res.data?.editors)) {
          setNoteEditors(res.data.editors);
        }
      } catch (err) {
        showHostActionError(
          err.response?.data?.message || 'Could not update notes editor permission.'
        );
      } finally {
        setUpdatingNoteEditorIds((prev) => {
          const next = new Set(prev);
          next.delete(targetUserId);
          return next;
        });
      }
    },
    [roomId, showHostActionError]
  );

  const handleDecideJoinRequest = useCallback(
    async (targetUserId, decision) => {
      if (!targetUserId) return;
      setHostActionError('');
      setDecidingRequestIds((prev) => {
        const next = new Set(prev);
        next.add(targetUserId);
        return next;
      });
      try {
        await apiClient.post(
          `/api/v1/meetings/${encodeURIComponent(roomId)}/join-requests/${encodeURIComponent(targetUserId)}`,
          { decision }
        );
        setPendingJoinRequests((prev) =>
          prev.filter((r) => r.user_id !== targetUserId)
        );
      } catch (err) {
        showHostActionError(
          err.response?.data?.message ||
            'Could not update join request. Please try again.'
        );
      } finally {
        setDecidingRequestIds((prev) => {
          const next = new Set(prev);
          next.delete(targetUserId);
          return next;
        });
      }
    },
    [roomId, showHostActionError]
  );

  const { micEnabled, camEnabled, audioDeviceId, videoDeviceId, audioOutputId } =
    initialMedia;

  // Keep roomOptions immutable for the mounted LiveKitRoom so switching mic/cam/speaker
  // mid-meeting never forces useLiveKitRoom to tear down and recreate the Room mid-recovery.
  const [roomOptions] = useState(() => ({
    adaptiveStream: { pixelDensity: 'screen' },
    dynacast: true,
    publishDefaults: {
      videoCodec: 'vp9',
      backupCodec: { codec: 'h264' },
      simulcast: true,
      screenShareEncoding: {
        maxBitrate: 3_500_000,
        maxFramerate: 30,
      },
      screenShareSimulcastLayers: [ScreenSharePresets.h720fps5],
    },
    audioCaptureDefaults: audioDeviceId ? { deviceId: audioDeviceId } : undefined,
    videoCaptureDefaults: videoDeviceId ? { deviceId: videoDeviceId } : undefined,
    audioOutput: audioOutputId ? { deviceId: audioOutputId } : undefined,
  }));

  const initialAudio = useMemo(
    () => (micEnabled ? (audioDeviceId ? { deviceId: audioDeviceId } : true) : false),
    [micEnabled, audioDeviceId]
  );

  const initialVideo = useMemo(
    () => (camEnabled ? (videoDeviceId ? { deviceId: videoDeviceId } : true) : false),
    [camEnabled, videoDeviceId]
  );

  const handleCopyLink = useCallback(() => {
    const slug = meeting?.room_name || roomId;
    const url = `${window.location.origin}/meetings/${encodeURIComponent(slug)}`;
    navigator.clipboard?.writeText(url).catch(() => {});
    setCopiedLink(true);
    window.setTimeout(() => setCopiedLink(false), 2000);
  }, [meeting?.room_name, roomId]);

  const handleTogglePin = useCallback((identity) => {
    if (pinnedIdentity === identity) {
      setPinnedIdentity(null);
    } else {
      setPinnedIdentity(identity);
      setLayoutMode((m) => (m === 'grid' ? 'sidebar' : m));
    }
  }, [pinnedIdentity]);

  const handleClearPin = useCallback(() => {
    setPinnedIdentity(null);
  }, []);

  const handleToggleDrawerTab = useCallback((tab) => {
    setActiveDrawerTab((prev) => (prev === tab ? null : tab));
  }, []);

  const handleConfirmEnd = async () => {
    setEndError('');
    setIsEnding(true);
    playMeetingSound('leave');
    try {
      await notes.flushSnapshot();
      await onEndMeetingForAll();
      setShowEndDialog(false);
    } catch (err) {
      setEndError(err?.message || 'Failed to end the meeting. Please try again.');
    } finally {
      setIsEnding(false);
    }
  };

  const handleLeaveClick = useCallback(async (opts) => {
    explicitLeaveRef.current = true;
    playMeetingSound('leave');
    await notes.flushSnapshot();
    onLeaveRoomRef.current?.(opts);
  }, [notes]);

  const handleRoomConnected = useCallback(() => {
    autoRecoverAttemptedRef.current = false;
    setIsAutoRecovering(false);
    if (!hasPlayedSelfJoinRef.current) {
      hasPlayedSelfJoinRef.current = true;
      playMeetingSound('join');
    }
  }, []);

  const handleRejoinClick = useCallback(async () => {
    const rejoin = onRejoinRef.current;
    if (!rejoin || isRejoining) return;
    setIsRejoining(true);
    try {
      const outcome = await rejoin();
      if (unmountedRef.current) return;
      if (outcome === 'ok') {
        autoRecoverAttemptedRef.current = false;
        setDisconnectError('');
        setDisconnectKind(null);
      } else if (outcome === 'failed') {
        setDisconnectKind('recoverable');
        setDisconnectError(
          typeof navigator !== 'undefined' && !navigator.onLine
            ? "You're offline. We'll reconnect automatically when your connection returns."
            : 'Unable to rejoin the meeting. Check your connection and try again.'
        );
      }
    } finally {
      if (!unmountedRef.current) {
        setIsRejoining(false);
      }
    }
  }, [isRejoining]);

  // Auto-retry once browser connectivity returns while on a recoverable Connection Lost screen
  useEffect(() => {
    if (!disconnectError || disconnectKind !== 'recoverable') return undefined;
    const onOnline = () => {
      handleRejoinClick();
    };
    window.addEventListener('online', onOnline);
    return () => window.removeEventListener('online', onOnline);
  }, [disconnectError, disconnectKind, handleRejoinClick]);

  const handleDisconnected = useCallback(
    async (reason) => {
      if (
        unmountedRef.current ||
        explicitLeaveRef.current ||
        terminalHandledRef.current
      ) {
        return;
      }

      const kind = classifyDisconnectReason(reason);
      if (kind === 'ended') {
        triggerEndedOnce();
        return;
      }
      if (kind === 'removed') {
        triggerRemovedOnce();
        return;
      }
      if (kind === 'client_initiated') {
        return;
      }
      if (kind === 'duplicate_identity') {
        setDisconnectKind('duplicate_identity');
        setDisconnectError(
          'You joined this meeting from another tab or device.'
        );
        return;
      }

      // Ignore redundant Disconnected events while a silent auto-rejoin is already running
      if (autoRecoverInFlightRef.current) {
        return;
      }

      // Recoverable disconnect (including reason === undefined on reconnect exhaustion or expired token):
      // attempt one silent token refresh + reconnect before showing Connection Lost (ADR 0006).
      const rejoin = onRejoinRef.current;
      if (!autoRecoverAttemptedRef.current && rejoin) {
        autoRecoverAttemptedRef.current = true;
        autoRecoverInFlightRef.current = true;
        setIsAutoRecovering(true);
        try {
          const outcome = await rejoin();
          if (unmountedRef.current || terminalHandledRef.current) return;
          if (outcome === 'ok') {
            setDisconnectError('');
            setDisconnectKind(null);
            setIsAutoRecovering(false);
            return;
          }
          if (outcome === 'terminal') {
            setIsAutoRecovering(false);
            return;
          }
        } catch {
          // Fall through to Connection Lost recovery screen
        } finally {
          autoRecoverInFlightRef.current = false;
        }
        if (unmountedRef.current || terminalHandledRef.current) return;
        setIsAutoRecovering(false);
      }

      setDisconnectKind('recoverable');
      setDisconnectError(
        typeof navigator !== 'undefined' && !navigator.onLine
          ? "You're offline. We'll reconnect automatically when your connection returns."
          : 'Lost connection to the meeting. Check your network and rejoin.'
      );
    },
    [triggerEndedOnce, triggerRemovedOnce]
  );

  // Memoized callbacks prevent useLiveKitRoom from re-triggering room.connect() on parent re-renders
  const handleMediaDeviceFailure = useCallback((failure, kind) => {
    if (!kind) return;
    setMediaFailure(
      `Media device issue (${failure || 'permission denied'}). You can still watch and listen.`
    );
  }, []);

  const handleRoomError = useCallback((err) => {
    if (
      unmountedRef.current ||
      explicitLeaveRef.current ||
      terminalHandledRef.current ||
      autoRecoverInFlightRef.current
    ) {
      return;
    }

    const name = err?.name || '';
    const msg = err?.message || '';

    // Ignore cancelled connect attempts from deliberate disconnects/remounts (ConnectionErrorReason.Cancelled = 3)
    if (err?.reason === 3 || /client initiated disconnect/i.test(msg)) {
      return;
    }

    const isNonFatalMediaError =
      name === 'NotAllowedError' ||
      name === 'NotFoundError' ||
      name === 'NotReadableError' ||
      name === 'OverconstrainedError' ||
      name === 'PublishTrackError' ||
      name === 'TrackInvalidError' ||
      name === 'MediaDeviceError' ||
      /permission|device|camera|microphone|getUserMedia|publish track/i.test(msg);

    if (isNonFatalMediaError) {
      setMediaFailure(
        msg ||
          'Could not start camera or microphone. You can still watch and listen.'
      );
      return;
    }
    setDisconnectKind('recoverable');
    setDisconnectError(msg || 'Unable to connect to media server.');
  }, []);

  if (disconnectError) {
    const isDuplicate = disconnectKind === 'duplicate_identity';
    return (
      <div className="flex h-dvh flex-col items-center justify-center bg-[var(--bg)] p-6 text-[var(--ink)]">
        <div className="w-full max-w-sm text-center">
          <h2 className="font-display text-3xl font-semibold text-[var(--ink)]">
            {isDuplicate ? 'Disconnected' : isOffline ? 'You’re offline' : 'Connection lost'}
          </h2>
          <p className="mt-2 text-sm text-[var(--ink2)]">{disconnectError}</p>
          <div className="mt-6 flex flex-col-reverse gap-2.5 sm:flex-row sm:items-center sm:justify-center sm:gap-3">
            <button
              type="button"
              onClick={() => handleLeaveClick({ skipServer: isDuplicate })}
              className="h-12 w-full cursor-pointer border border-[var(--rule-strong)] bg-transparent px-4 text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] sm:h-10 sm:w-auto sm:text-xs"
            >
              Leave
            </button>
            <button
              type="button"
              disabled={isRejoining}
              onClick={handleRejoinClick}
              className="btn-hanko inline-flex h-12 w-full cursor-pointer items-center justify-center gap-2 bg-[var(--red)] px-5 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] disabled:opacity-60 sm:h-10 sm:w-auto sm:text-xs"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${isRejoining ? 'animate-spin' : ''}`}
              />
              <span>{isRejoining ? 'Rejoining...' : 'Rejoin'}</span>
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <LiveKitRoom
      token={token}
      serverUrl={serverUrl}
      connect={Boolean(token && serverUrl && !isAutoRecovering && !disconnectError)}
      options={roomOptions}
      audio={initialAudio}
      video={initialVideo}
      onDisconnected={handleDisconnected}
      onMediaDeviceFailure={handleMediaDeviceFailure}
      onError={handleRoomError}
      className="flex h-dvh flex-col overflow-hidden bg-[var(--bg)] text-[var(--ink)]"
    >
      <RoomAudioRenderer />
      <RoomReconnectGuard
        roomId={roomId}
        onConnected={handleRoomConnected}
        onRoomEnded={triggerEndedOnce}
        onRemoved={triggerRemovedOnce}
        onPolicySync={handlePolicySync}
      />

      <TopHeader
        meeting={meeting}
        roomId={roomId}
        copiedLink={copiedLink}
        onCopyLink={handleCopyLink}
      />

      <StatusBanners
        mediaFailure={mediaFailure}
        onDismissMediaFailure={() => setMediaFailure('')}
        isAutoRecovering={isAutoRecovering}
      />

      <div className="relative flex min-h-0 flex-1 overflow-hidden bg-[var(--s1)]/40">
        <JoinLeaveToasts />
        <ControlNoticeToasts notices={controlNotices} />

        {isHost &&
          pendingJoinRequests.length > 0 &&
          activeDrawerTab !== 'people' && (
            <div
              role="status"
              aria-live="polite"
              className="absolute right-4 bottom-4 z-30 flex w-72 flex-col gap-2"
            >
              {pendingJoinRequests.slice(0, 2).map((req) => {
                const isBusy = decidingRequestIds.has(req.user_id);
                return (
                  <AnimatedOverlayChip
                    key={req.user_id}
                    fromY={6}
                    className="flex items-center justify-between gap-3 border border-[var(--rule)] bg-[var(--bg)] px-3.5 py-2.5 shadow-lg"
                  >
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-[var(--ink)]">
                        {req.display_name || 'Attendee'}
                      </div>
                      <div className="text-[11px] text-[var(--ink2)]">
                        Wants to join
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => handleDecideJoinRequest(req.user_id, 'deny')}
                        className="cursor-pointer px-2 py-1 text-xs text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)] disabled:opacity-40"
                      >
                        Deny
                      </button>
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() =>
                          handleDecideJoinRequest(req.user_id, 'approve')
                        }
                        className="cursor-pointer bg-[var(--ink)] px-2.5 py-1 text-xs font-medium text-[var(--bg)] transition-opacity hover:opacity-90 disabled:opacity-40"
                      >
                        Admit
                      </button>
                    </div>
                  </AnimatedOverlayChip>
                );
              })}
              {pendingJoinRequests.length > 2 && (
                <button
                  type="button"
                  onClick={() => setActiveDrawerTab('people')}
                  className="cursor-pointer border border-[var(--rule)] bg-[var(--bg)] px-3 py-1.5 text-left text-xs text-[var(--ink2)] shadow-lg hover:text-[var(--ink)]"
                >
                  +{pendingJoinRequests.length - 2} more waiting
                </button>
              )}
            </div>
          )}

        <VideoStage
          layoutMode={layoutMode}
          onLayoutModeChange={setLayoutMode}
          hostId={meeting?.host_id}
          pinnedIdentity={pinnedIdentity}
          onTogglePin={handleTogglePin}
          onClearPin={handleClearPin}
          onOpenPeople={() => setActiveDrawerTab('people')}
          onHasActiveShareChange={setHasActiveShare}
        />

        <SideDrawer
          activeTab={activeDrawerTab}
          onSelectTab={setActiveDrawerTab}
          onClose={() => setActiveDrawerTab(null)}
          disableEscape={showEndDialog || Boolean(removeTarget)}
          hostId={meeting?.host_id}
          isHost={isHost}
          currentUserId={currentUserId}
          roomName={meeting?.room_name || roomId}
          pinnedIdentity={pinnedIdentity}
          onTogglePin={handleTogglePin}
          onCopyInviteLink={handleCopyLink}
          copiedLink={copiedLink}
          allowScreenShare={allowScreenShare}
          isUpdatingScreenShare={isUpdatingScreenShare}
          accessMode={accessMode}
          isUpdatingAccessMode={isUpdatingAccessMode}
          notesMode={notesMode}
          isUpdatingNotesMode={isUpdatingNotesMode}
          noteEditors={noteEditors}
          updatingNoteEditorIds={updatingNoteEditorIds}
          pendingJoinRequests={pendingJoinRequests}
          decidingRequestIds={decidingRequestIds}
          hostActionError={hostActionError}
          mutingIds={mutingIds}
          onToggleScreenSharePolicy={handleToggleScreenSharePolicy}
          onToggleAccessMode={handleToggleAccessMode}
          onUpdateNotesMode={handleUpdateNotesMode}
          onToggleNoteEditor={handleToggleNoteEditor}
          onDecideJoinRequest={handleDecideJoinRequest}
          onMuteParticipant={handleMuteParticipant}
          onRequestRemoveParticipant={handleRequestRemoveParticipant}
          chat={chat}
          chatDraft={chatDraft}
          onChatDraftChange={setChatDraft}
          notes={notes}
        />
      </div>

      <MeetingControls
        startedAt={meeting?.started_at}
        isHost={isHost}
        canShareScreen={allowScreenShare}
        hasActiveShare={hasActiveShare}
        showNotesButton={notesMode !== 'off' || isHost}
        unreadChatCount={chat.unreadCount}
        pendingJoinCount={isHost ? pendingJoinRequests.length : 0}
        layoutMode={layoutMode}
        onLayoutModeChange={setLayoutMode}
        activeDrawerTab={activeDrawerTab}
        onToggleDrawerTab={handleToggleDrawerTab}
        onCopyLink={handleCopyLink}
        copiedLink={copiedLink}
        onLeave={handleLeaveClick}
        onRequestEndForAll={() => {
          setEndError('');
          setShowEndDialog(true);
        }}
        onMediaStateChange={onMediaStateChange}
      />

      <EndMeetingDialog
        open={showEndDialog}
        isEnding={isEnding}
        error={endError}
        onCancel={() => {
          setEndError('');
          setShowEndDialog(false);
        }}
        onConfirm={handleConfirmEnd}
      />

      <RemoveParticipantDialog
        participant={removeTarget}
        isRemoving={isRemoving}
        error={removeError}
        onCancel={() => {
          setRemoveError('');
          setRemoveTarget(null);
        }}
        onConfirm={handleConfirmRemove}
      />
    </LiveKitRoom>
  );
}

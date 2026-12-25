import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  LiveKitRoom,
  RoomAudioRenderer,
  useAudioPlayback,
  useConnectionState,
  useRoomContext,
} from '@livekit/components-react';
import { ConnectionState, DisconnectReason, RoomEvent } from 'livekit-client';
import {
  AlertCircle,
  Check,
  Copy,
  Radio,
  RefreshCw,
  ShieldAlert,
  UserMinus,
  UserPlus,
  Volume2,
  WifiOff,
} from 'lucide-react';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { VideoStage } from './video-stage';
import { SideDrawer } from './side-drawer';
import { MeetingControls } from './meeting-controls';

function TopHeader({ meeting, roomId, copiedLink, onCopyLink }) {
  const connectionState = useConnectionState();

  const isConnecting = connectionState === ConnectionState.Connecting;
  const isReconnecting =
    connectionState === ConnectionState.Reconnecting ||
    connectionState === ConnectionState.SignalReconnecting;
  const isConnected = connectionState === ConnectionState.Connected;

  return (
    <header className="relative shrink-0 border-b border-[var(--rule)] bg-[var(--bg)]">
      {/* 2px scarlet progress bar per Kizuna art direction during connecting/reconnecting */}
      {(isConnecting || isReconnecting) && (
        <div
          aria-hidden="true"
          className="absolute top-0 right-0 left-0 h-[2px] animate-pulse bg-[var(--red)]"
        />
      )}

      <div className="flex h-13 items-center justify-between px-4 md:px-6">
        <div className="flex min-w-0 items-center gap-3">
          <div className="flex shrink-0 items-baseline gap-2">
            <span className="font-display text-lg font-bold text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-sm font-bold text-[var(--red)]">絆</span>
          </div>

          <div className="h-4 w-[1px] shrink-0 bg-[var(--rule)]" />

          <button
            type="button"
            onClick={onCopyLink}
            className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--s1)] px-2.5 py-1 font-mono text-[11px] font-semibold text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)]"
            title="Copy meeting invite link"
          >
            <span>{meeting?.room_name || roomId}</span>
            {copiedLink ? (
              <Check className="h-3 w-3 text-[var(--ok)]" />
            ) : (
              <Copy className="h-3 w-3 text-[var(--ink2)]" />
            )}
          </button>

          {meeting?.title && (
            <span className="hidden truncate text-xs text-[var(--ink2)] md:inline">
              {meeting.title}
            </span>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-3">
          {/* Connection status pill (scarlet fill for Live per art-direction.md) */}
          <span
            className={`inline-flex items-center gap-1.5 px-2.5 py-1 text-[10px] font-bold tracking-[0.16em] uppercase ${
              isConnected
                ? 'bg-[var(--red)] text-white'
                : isReconnecting
                  ? 'bg-[var(--s2)] text-[var(--warn)]'
                  : 'bg-[var(--s2)] text-[var(--ink2)]'
            }`}
          >
            <Radio
              className={`h-2.5 w-2.5 ${
                isConnected
                  ? 'text-white'
                  : isReconnecting
                    ? 'animate-pulse text-[var(--warn)]'
                    : 'animate-pulse text-[var(--red)]'
              }`}
            />
            <span>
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

function StatusBanners({ mediaFailure, onDismissMediaFailure }) {
  const connectionState = useConnectionState();
  const { canPlayAudio, startAudio } = useAudioPlayback();

  const isReconnecting =
    connectionState === ConnectionState.Reconnecting ||
    connectionState === ConnectionState.SignalReconnecting;

  return (
    <div className="shrink-0">
      {isReconnecting && (
        <div className="flex items-center justify-center gap-2 border-b border-[var(--rule)] bg-[var(--s2)] px-4 py-2 text-xs text-[var(--ink)]">
          <WifiOff className="h-3.5 w-3.5 text-[var(--warn)]" />
          <span>Connection unstable. Reconnecting to media server...</span>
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
 * Listens to LiveKit ParticipantConnected / ParticipantDisconnected events
 * (which only fire for peers joining/leaving AFTER local connect) and renders
 * subtle auto-dismissing notifications.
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
      setToasts((prev) => [...prev.slice(-2), { id, kind, name }]);

      const timer = window.setTimeout(() => {
        setToasts((prev) => prev.filter((t) => t.id !== id));
        timersRef.current.delete(id);
      }, 3500);
      timersRef.current.set(id, timer);
    };

    const onConnected = (p) => pushToast('joined', p);
    const onDisconnected = (p) => pushToast('left', p);

    room.on(RoomEvent.ParticipantConnected, onConnected);
    room.on(RoomEvent.ParticipantDisconnected, onDisconnected);

    const activeTimers = timersRef.current;
    return () => {
      room.off(RoomEvent.ParticipantConnected, onConnected);
      room.off(RoomEvent.ParticipantDisconnected, onDisconnected);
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
        <div
          key={t.id}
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
        </div>
      ))}
    </div>
  );
}

function EndMeetingDialog({ open, onCancel, onConfirm, isEnding, error }) {
  const cancelBtnRef = useRef(null);

  useEffect(() => {
    if (!open) return undefined;
    cancelBtnRef.current?.focus();
    const onKeyDown = (e) => {
      if (e.key === 'Escape' && !isEnding) onCancel();
    };
    document.addEventListener('keydown', onKeyDown);
    return () => document.removeEventListener('keydown', onKeyDown);
  }, [open, isEnding, onCancel]);

  if (!open) return null;

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="end-meeting-title"
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !isEnding) onCancel();
      }}
    >
      <div className="w-full max-w-md border border-[var(--rule-strong)] bg-[var(--bg)] p-6 text-[var(--ink)]">
        <div className="mb-3 flex items-center gap-2 text-[var(--red)]">
          <ShieldAlert className="h-5 w-5" />
          <span className="lbl text-[10px] text-[var(--red-text)]">
            Host Action
          </span>
        </div>
        <h2
          id="end-meeting-title"
          className="font-display text-2xl font-semibold text-[var(--ink)]"
        >
          End meeting for everyone?
        </h2>
        <p className="mt-2 text-sm leading-relaxed text-[var(--ink2)]">
          This will permanently close the room and disconnect all active
          participants. Ended meetings cannot be rejoined.
        </p>

        {error && (
          <div className="mt-4 border border-[var(--red)] bg-[var(--red)]/10 p-3 text-xs text-[var(--red-text)]">
            {error}
          </div>
        )}

        <div className="mt-6 flex items-center justify-end gap-3 border-t border-[var(--rule)] pt-4">
          <button
            ref={cancelBtnRef}
            type="button"
            disabled={isEnding}
            onClick={onCancel}
            className="h-10 cursor-pointer border border-[var(--rule-strong)] bg-[var(--bg)] px-4 text-xs font-semibold text-[var(--ink)] hover:bg-[var(--s1)] disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={isEnding}
            onClick={onConfirm}
            className="h-10 cursor-pointer bg-[var(--red)] px-5 text-xs font-bold text-white hover:bg-[var(--red-hover)] disabled:opacity-60"
          >
            {isEnding ? 'Ending...' : 'End for All'}
          </button>
        </div>
      </div>
    </div>
  );
}

/**
 * Single LiveKit seam wrapping the entire active meeting workspace:
 * Top Header, Status Banners, Responsive Video Stage (Grid + Speaker),
 * Collapsible Side Drawer (People/Chat/Minutes), Unified Bottom Controls,
 * Join/Leave Toasts, and End-for-All confirmation dialog.
 */
export function ActiveMeetingWorkspace({
  roomId,
  meeting,
  participantRole,
  token,
  serverUrl,
  initialMedia,
  onMediaStateChange,
  onLeaveRoom,
  onEndMeetingForAll,
  onRoomEnded,
  onRejoin,
  messages,
  newMessage,
  onNewMessageChange,
  onSendMessage,
  minutesText,
  onMinutesChange,
}) {
  const [layoutMode, setLayoutMode] = useState('grid'); // 'grid' | 'speaker'
  const [activeDrawerTab, setActiveDrawerTab] = useState(null); // null | 'people' | 'chat' | 'minutes'
  const [pinnedIdentity, setPinnedIdentity] = useState(null);
  const [showEndDialog, setShowEndDialog] = useState(false);
  const [isEnding, setIsEnding] = useState(false);
  const [endError, setEndError] = useState('');
  const [copiedLink, setCopiedLink] = useState(false);

  const [disconnectError, setDisconnectError] = useState('');
  const [isRejoining, setIsRejoining] = useState(false);
  const [mediaFailure, setMediaFailure] = useState('');

  const { micEnabled, camEnabled, audioDeviceId, videoDeviceId, audioOutputId } =
    initialMedia;

  const roomOptions = useMemo(
    () => ({
      adaptiveStream: true,
      dynacast: true,
      audioCaptureDefaults: audioDeviceId ? { deviceId: audioDeviceId } : undefined,
      videoCaptureDefaults: videoDeviceId ? { deviceId: videoDeviceId } : undefined,
      audioOutput: audioOutputId ? { deviceId: audioOutputId } : undefined,
    }),
    [audioDeviceId, videoDeviceId, audioOutputId]
  );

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
      setLayoutMode('speaker');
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
    try {
      await onEndMeetingForAll();
      setShowEndDialog(false);
    } catch (err) {
      setEndError(err?.message || 'Failed to end the meeting. Please try again.');
    } finally {
      setIsEnding(false);
    }
  };

  const handleDisconnected = (reason) => {
    if (reason === DisconnectReason.ROOM_DELETED) {
      onRoomEnded?.();
      return;
    }

    // CLIENT_INITIATED occurs on explicit Leave or React 19 StrictMode dev unmount
    if (reason === DisconnectReason.CLIENT_INITIATED || reason === undefined) {
      return;
    }

    if (reason === DisconnectReason.DUPLICATE_IDENTITY) {
      setDisconnectError('You joined this meeting from another tab or device.');
    } else if (reason === DisconnectReason.PARTICIPANT_REMOVED) {
      setDisconnectError('You were removed from this meeting.');
    } else {
      setDisconnectError(
        'Disconnected from media server. Check your connection and rejoin.'
      );
    }
  };

  const handleRejoinClick = async () => {
    if (!onRejoin) return;
    setIsRejoining(true);
    try {
      const ok = await onRejoin();
      if (ok) {
        setDisconnectError('');
      } else {
        setDisconnectError('Unable to rejoin the room. Please try again.');
      }
    } finally {
      setIsRejoining(false);
    }
  };

  if (disconnectError) {
    return (
      <div className="flex h-screen flex-col items-center justify-center bg-[var(--bg)] p-6 text-[var(--ink)]">
        <div className="w-full max-w-md border border-[var(--rule-strong)] bg-[var(--s1)] p-8 text-center">
          <AlertCircle className="mx-auto mb-3 h-9 w-9 text-[var(--red)]" />
          <h2 className="font-display text-2xl font-semibold text-[var(--ink)]">
            Connection Interrupted
          </h2>
          <p className="mt-2 text-sm text-[var(--ink2)]">{disconnectError}</p>
          <div className="mt-6 flex items-center justify-center gap-3">
            <button
              type="button"
              onClick={onLeaveRoom}
              className="h-10 cursor-pointer border border-[var(--rule-strong)] bg-[var(--bg)] px-4 text-xs font-semibold text-[var(--ink)] hover:bg-[var(--s2)]"
            >
              Leave
            </button>
            <button
              type="button"
              disabled={isRejoining}
              onClick={handleRejoinClick}
              className="inline-flex h-10 cursor-pointer items-center gap-2 bg-[var(--red)] px-5 font-ui text-xs font-bold text-white hover:bg-[var(--red-hover)] disabled:opacity-60"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${isRejoining ? 'animate-spin' : ''}`}
              />
              <span>{isRejoining ? 'Rejoining...' : 'Rejoin Room'}</span>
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
      connect={Boolean(token && serverUrl)}
      options={roomOptions}
      audio={initialAudio}
      video={initialVideo}
      onDisconnected={handleDisconnected}
      onMediaDeviceFailure={(failure) => {
        setMediaFailure(
          `Media device issue (${failure || 'permission denied'}). You can still watch and listen.`
        );
      }}
      onError={(err) => {
        const name = err?.name || '';
        const msg = err?.message || '';
        const isDeviceError =
          name === 'NotAllowedError' ||
          name === 'NotFoundError' ||
          name === 'NotReadableError' ||
          name === 'OverconstrainedError' ||
          /permission|device|camera|microphone|getUserMedia/i.test(msg);

        if (isDeviceError) {
          setMediaFailure(
            msg || 'Could not start camera or microphone. You can still watch and listen.'
          );
          return;
        }
        setDisconnectError(msg || 'Unable to connect to LiveKit media server.');
      }}
      className="flex h-screen flex-col overflow-hidden bg-[var(--bg)] text-[var(--ink)]"
    >
      <RoomAudioRenderer />

      <TopHeader
        meeting={meeting}
        roomId={roomId}
        copiedLink={copiedLink}
        onCopyLink={handleCopyLink}
      />

      <StatusBanners
        mediaFailure={mediaFailure}
        onDismissMediaFailure={() => setMediaFailure('')}
      />

      <div className="relative flex min-h-0 flex-1 overflow-hidden bg-[var(--s1)]/40">
        <JoinLeaveToasts />

        <VideoStage
          layoutMode={layoutMode}
          hostId={meeting?.host_id}
          pinnedIdentity={pinnedIdentity}
          onTogglePin={handleTogglePin}
          onClearPin={handleClearPin}
          onOpenPeople={() => setActiveDrawerTab('people')}
        />

        <SideDrawer
          activeTab={activeDrawerTab}
          onSelectTab={setActiveDrawerTab}
          onClose={() => setActiveDrawerTab(null)}
          hostId={meeting?.host_id}
          pinnedIdentity={pinnedIdentity}
          onTogglePin={handleTogglePin}
          onCopyInviteLink={handleCopyLink}
          copiedLink={copiedLink}
          messages={messages}
          newMessage={newMessage}
          onNewMessageChange={onNewMessageChange}
          onSendMessage={onSendMessage}
          minutesText={minutesText}
          onMinutesChange={onMinutesChange}
        />
      </div>

      <MeetingControls
        startedAt={meeting?.started_at}
        isHost={participantRole === 'host'}
        layoutMode={layoutMode}
        onToggleLayout={() =>
          setLayoutMode((m) => (m === 'grid' ? 'speaker' : 'grid'))
        }
        activeDrawerTab={activeDrawerTab}
        onToggleDrawerTab={handleToggleDrawerTab}
        onLeave={onLeaveRoom}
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
    </LiveKitRoom>
  );
}

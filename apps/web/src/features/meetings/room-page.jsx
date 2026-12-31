import { useCallback, useEffect, useRef, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import { formatScheduledDateTime } from '@/lib/calendar';
import { DURATION, EASE, clearMotionProps, gsap, useGSAP } from '@/lib/motion';
import { usePresence, useQuickMeter, useReducedMotion } from '@/lib/use-motion';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { usePrejoinMedia } from './livekit/use-prejoin-media';
import { ActiveMeetingWorkspace } from './livekit/active-meeting-workspace';
import { InviteDialog } from './invite-dialog';
import { NotesExportMenu } from './notes-export-menu';
import {
  Mic,
  MicOff,
  Video,
  VideoOff,
  Copy,
  Mail,
  ArrowLeft,
  ArrowRight,
  ChevronDown,
  RefreshCw,
  SlidersHorizontal,
} from 'lucide-react';

function RoomStageReveal({ className = '', children }) {
  const ref = useRef(null);
  const reduced = useReducedMotion();

  useGSAP(
    () => {
      const el = ref.current;
      if (!el) return undefined;
      gsap.fromTo(
        el,
        reduced ? { opacity: 0 } : { opacity: 0, y: 10 },
        {
          opacity: 1,
          y: 0,
          duration: reduced ? DURATION.reduced : 0.26,
          ease: EASE.brush,
          clearProps: 'transform,opacity',
        }
      );
      return undefined;
    },
    { scope: ref, dependencies: [reduced] }
  );

  return (
    <div ref={ref} className={className}>
      {children}
    </div>
  );
}

function DeviceDisclosure({ open, children }) {
  const { isMounted, panelRef } = usePresence(open, {
    enter({ panel, reduced, interrupted }) {
      if (!panel) return null;
      if (reduced) {
        return gsap.fromTo(
          panel,
          { opacity: 0, height: 'auto' },
          {
            opacity: 1,
            duration: DURATION.reduced,
            ease: EASE.ink,
            clearProps: 'opacity,height',
          }
        );
      }
      const toVars = {
        height: 'auto',
        opacity: 1,
        duration: 0.22,
        ease: EASE.shoji,
        onComplete: () => clearMotionProps(panel, 'height,opacity'),
      };
      return interrupted
        ? gsap.to(panel, toVars)
        : gsap.fromTo(panel, { height: 0, opacity: 0 }, toVars);
    },
    exit({ panel, reduced }) {
      if (!panel) return null;
      return gsap.to(
        panel,
        reduced
          ? { opacity: 0, duration: DURATION.exitFast, ease: EASE.ink }
          : { height: 0, opacity: 0, duration: 0.18, ease: EASE.shoji }
      );
    },
  });

  if (!isMounted) return null;

  return (
    <div ref={panelRef} className="overflow-hidden">
      {children}
    </div>
  );
}

export function RoomPage() {
  const { id: roomId } = useParams();
  return <RoomPageContent key={roomId} roomId={roomId} />;
}

function RoomHeader({ onBack }) {
  return (
    <div className="flex items-center justify-between">
      <div className="flex items-center gap-1 sm:gap-2">
        {onBack && (
          <button
            type="button"
            onClick={onBack}
            className="-ml-2 flex h-11 w-11 cursor-pointer items-center justify-center border-0 bg-transparent text-[var(--ink2)] transition-colors hover:text-[var(--ink)] sm:h-9 sm:w-9"
            aria-label="Back to meetings"
            title="Back to meetings"
          >
            <ArrowLeft className="h-4 w-4" />
          </button>
        )}
        <Link to="/" viewTransition className="flex items-baseline gap-2 text-inherit no-underline">
          <span className="font-display text-2xl font-semibold tracking-[-0.03em] text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
        </Link>
      </div>
      <ThemeToggle />
    </div>
  );
}

function RoomPageContent({ roomId }) {
  const { user } = useAuth();
  const navigate = useNavigate();

  // Client view lifecycle: 'PREJOIN' | 'LIVE' | 'LEFT' | 'REMOVED' | 'ENDED' | 'NOT_FOUND'
  const [lifecycleState, setLifecycleState] = useState('PREJOIN');

  // Meeting metadata from backend
  const [meeting, setMeeting] = useState(null);
  const [errorMessage, setErrorMessage] = useState('');
  const [isJoining, setIsJoining] = useState(false);
  const [joinRequestState, setJoinRequestState] = useState('idle'); // 'idle' | 'pending' | 'denied'

  // Progressive disclosure for device pickers (desktop & mobile)
  const [showDevices, setShowDevices] = useState(false);
  const [showInviteDialog, setShowInviteDialog] = useState(false);
  const [copiedRoomLink, setCopiedRoomLink] = useState(false);

  // Live meeting credentials (populated from POST /api/v1/meetings/{id}/join)
  const [participantRole, setParticipantRole] = useState('attendee');
  const [joinCredentials, setJoinCredentials] = useState(null);

  // Tracks the latest media/device selection so Rejoin restores actual live settings
  const lastMediaRef = useRef(null);

  const previewVideoRef = useRef(null);
  const prejoinMeterRef = useRef(null);
  const prejoin = usePrejoinMedia({
    active: lifecycleState === 'PREJOIN' && Boolean(meeting) && meeting.status !== 'ended',
  });

  useQuickMeter(
    prejoinMeterRef,
    lifecycleState === 'PREJOIN' && prejoin.micEnabled ? prejoin.audioLevel : 0
  );

  useEffect(() => {
    if (previewVideoRef.current) {
      previewVideoRef.current.srcObject = prejoin.camEnabled ? prejoin.stream : null;
    }
  }, [prejoin.stream, prejoin.camEnabled, lifecycleState, meeting]);

  const [archivedNotes, setArchivedNotes] = useState('');
  const [copiedMinutes, setCopiedMinutes] = useState(false);

  const encodedRoomId = encodeURIComponent(roomId || '');

  // Load persisted meeting notes from PostgreSQL when viewing LEFT or ENDED summaries.
  useEffect(() => {
    if (lifecycleState !== 'LEFT' && lifecycleState !== 'ENDED') return undefined;
    if (!encodedRoomId) return undefined;
    let cancelled = false;

    apiClient
      .get(`/api/v1/meetings/${encodedRoomId}/notes`)
      .then((res) => {
        if (cancelled) return;
        setArchivedNotes((res.data?.notes?.content_markdown || '').trim());
      })
      .catch(() => {
        // Non-fatal: notes may be disabled or unavailable
      });

    return () => {
      cancelled = true;
    };
  }, [lifecycleState, encodedRoomId]);

  // 1. Fetch meeting metadata on mount and poll while waiting in PREJOIN
  useEffect(() => {
    if (lifecycleState !== 'PREJOIN') return undefined;

    let isMounted = true;
    let pollTimer = null;

    async function fetchMeetingDetails() {
      try {
        const res = await apiClient.get(`/api/v1/meetings/${encodedRoomId}`);
        if (!isMounted) return;

        const m = res.data?.meeting;
        setMeeting(m);

        if (m.status === 'ended') {
          if (pollTimer) {
            window.clearInterval(pollTimer);
            pollTimer = null;
          }
          setLifecycleState('ENDED');
        } else if (m.status === 'scheduled') {
          if (!pollTimer && (!user || user.id !== m.host_id)) {
            pollTimer = window.setInterval(fetchMeetingDetails, 5000);
          }
        } else if (pollTimer) {
          window.clearInterval(pollTimer);
          pollTimer = null;
        }
      } catch (err) {
        if (!isMounted) return;
        const norm = normalizeApiError(err, 'Could not connect to the meeting service.');
        if (norm.status === 404) {
          setLifecycleState('NOT_FOUND');
        } else if (norm.status === 403 && norm.code === 'participant_removed') {
          if (pollTimer) {
            window.clearInterval(pollTimer);
            pollTimer = null;
          }
          setLifecycleState('REMOVED');
        } else {
          setErrorMessage(norm.message);
        }
      }
    }

    fetchMeetingDetails();

    return () => {
      isMounted = false;
      if (pollTimer) window.clearInterval(pollTimer);
    };
  }, [encodedRoomId, user, lifecycleState]);

  const isHost = Boolean(user && meeting && user.id === meeting.host_id);
  const isScheduled = meeting?.status === 'scheduled';
  const requiresApproval = !isHost && meeting?.access_mode === 'approval';

  const handleMediaStateChange = useCallback((patch) => {
    lastMediaRef.current = { ...(lastMediaRef.current || {}), ...patch };
  }, []);

  // 2. Join / Start / Rejoin meeting action (authenticated-only per ADR 0004)
  const handleEnterRoom = useCallback(
    async ({ useLastMedia = false, silent = false } = {}) => {
      if (!silent) {
        setErrorMessage('');
        setIsJoining(true);
      }

      const displayName = user?.name || 'Attendee';

      try {
        const res = await apiClient.post(`/api/v1/meetings/${encodedRoomId}/join`, {
          name: displayName,
        });

        if (res.status === 202 || res.data?.status === 'pending_approval') {
          setJoinRequestState('pending');
          return 'pending';
        }

        const data = res.data;
        if (!data?.token || !data?.livekit_url) {
          if (!silent) {
            setErrorMessage('Could not retrieve media credentials. Try again.');
          }
          return 'failed';
        }

        const initialMedia =
          useLastMedia && lastMediaRef.current
            ? lastMediaRef.current
            : {
                micEnabled: prejoin.micEnabled,
                camEnabled: prejoin.camEnabled,
                audioDeviceId: prejoin.audioDeviceId,
                videoDeviceId: prejoin.videoDeviceId,
                audioOutputId: prejoin.audioOutputId,
              };

        lastMediaRef.current = initialMedia;
        prejoin.stopPreview();
        setJoinRequestState('idle');

        setParticipantRole(data.role || (isHost ? 'host' : 'attendee'));
        if (data.meeting) {
          setMeeting(data.meeting);
        }
        setJoinCredentials({
          token: data.token,
          realtimeToken: data.realtime_token || '',
          identity: data.identity || user?.id || '',
          livekitUrl: data.livekit_url,
          initialMedia,
        });
        setLifecycleState('LIVE');
        return 'ok';
      } catch (err) {
        if (err.response?.status === 412) {
          if (!silent) {
            setErrorMessage('Waiting for the host to start the meeting.');
          }
          return 'failed';
        }
        if (err.response?.status === 410) {
          prejoin.stopPreview();
          setJoinCredentials(null);
          setJoinRequestState('idle');
          setLifecycleState('ENDED');
          return 'terminal';
        }
        if (
          err.response?.status === 403 &&
          err.response?.data?.code === 'participant_removed'
        ) {
          prejoin.stopPreview();
          setJoinCredentials(null);
          setJoinRequestState('idle');
          setLifecycleState('REMOVED');
          return 'terminal';
        }
        if (
          err.response?.status === 403 &&
          err.response?.data?.code === 'join_denied'
        ) {
          setJoinRequestState('denied');
          setErrorMessage('The host declined your request to join.');
          return 'terminal';
        }
        if (!silent) {
          setErrorMessage(
            err.response?.data?.message || 'Unable to join. Try again.'
          );
        }
        return 'failed';
      } finally {
        if (!silent) {
          setIsJoining(false);
        }
      }
    },
    [encodedRoomId, isHost, prejoin, user]
  );

  // Poll POST /join every 2.5s while waiting in the approval lobby.
  // shortcut: 2.5s polling while waiting for host approval; upgrade to SSE/lobby WS if rooms exceed ~50 simultaneous knockers.
  useEffect(() => {
    if (lifecycleState !== 'PREJOIN' || joinRequestState !== 'pending') {
      return undefined;
    }
    let cancelled = false;
    let inFlight = false;
    const timer = window.setInterval(async () => {
      if (cancelled || inFlight) return;
      inFlight = true;
      try {
        await handleEnterRoom({ useLastMedia: false, silent: true });
      } finally {
        inFlight = false;
      }
    }, 2500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [lifecycleState, joinRequestState, handleEnterRoom]);

  // 3. Participant leaves room (backend auto-ends the meeting if they were the last person in it)
  const handleLeaveRoom = async ({ skipServer = false } = {}) => {
    let didEnd = false;
    if (!skipServer) {
      try {
        const res = await apiClient.post(`/api/v1/meetings/${encodedRoomId}/leave`);
        didEnd = res.data?.status === 'ended';
      } catch {
        // Ignore network errors on departure
      }
    }
    setErrorMessage('');
    prejoin.stopPreview();
    setJoinCredentials(null);
    setLifecycleState(didEnd ? 'ENDED' : 'LEFT');
  };

  // 4. Host explicitly ends meeting for ALL participants
  const handleEndMeetingForAll = async () => {
    try {
      await apiClient.post(`/api/v1/meetings/${encodedRoomId}/end`);
    } catch (err) {
      if (err.response?.status !== 410) {
        throw new Error(
          err.response?.data?.message ||
            'Could not end the meeting. Check your connection and try again.'
        );
      }
    }
    setErrorMessage('');
    prejoin.stopPreview();
    setJoinCredentials(null);
    setLifecycleState('ENDED');
  };

  const handleCopyMinutes = () => {
    if (!archivedNotes) return;
    navigator.clipboard
      ?.writeText(archivedNotes)
      ?.then(() => {
        setCopiedMinutes(true);
        window.setTimeout(() => setCopiedMinutes(false), 2000);
      })
      .catch(() => {});
  };

  const handleCopyRoomLink = () => {
    const slug = meeting?.room_name || roomId;
    const url = `${window.location.origin}/meetings/${encodeURIComponent(slug)}`;
    navigator.clipboard
      ?.writeText(url)
      ?.then(() => {
        setCopiedRoomLink(true);
        window.setTimeout(() => setCopiedRoomLink(false), 2000);
      })
      .catch(() => {});
  };

  const goHome = () => navigate('/', { viewTransition: true });

  // ----------------------------------------------------
  // STATE 0: MEETING NOT FOUND
  // ----------------------------------------------------
  if (lifecycleState === 'NOT_FOUND') {
    return (
      <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
        <RoomHeader onBack={goHome} />

        <RoomStageReveal className="mx-auto my-auto w-full max-w-md py-10 text-center">
          <h1 className="font-display text-[clamp(32px,8vw,44px)] leading-tight font-semibold tracking-[-0.02em] text-[var(--ink)]">
            Meeting not found
          </h1>
          <p className="mt-3 text-sm leading-relaxed text-[var(--ink2)]">
            No meeting exists for{' '}
            <code className="font-mono font-semibold text-[var(--ink)]">{roomId}</code>.
          </p>
          <button
            type="button"
            onClick={goHome}
            className="btn-hanko mt-8 inline-flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-3 bg-[var(--red)] px-6 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] sm:w-auto"
          >
            <span>Back to meetings</span>
            <ArrowRight className="btn-hanko-arrow h-4 w-4" />
          </button>
        </RoomStageReveal>

        <div className="h-4" />
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 1: PREJOIN DEVICE CHECK & STAGING
  // ----------------------------------------------------
  if (lifecycleState === 'PREJOIN') {
    if (!meeting && !errorMessage) {
      return (
        <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
          <RoomHeader onBack={goHome} />
          <div className="mx-auto my-auto py-12">
            <EnsoLoader size="sm" label="Checking room..." />
          </div>
          <div className="h-4" />
        </div>
      );
    }

    if (!meeting && errorMessage) {
      return (
        <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
          <RoomHeader onBack={goHome} />
          <div className="mx-auto my-auto w-full max-w-md py-10 text-center">
            <h1 className="font-display text-[clamp(28px,7vw,40px)] leading-tight font-semibold tracking-[-0.02em] text-[var(--ink)]">
              Could not load room
            </h1>
            <p className="mt-3 text-sm leading-relaxed text-[var(--ink2)]">{errorMessage}</p>
            <div className="mt-7 flex flex-col items-center justify-center gap-3 sm:flex-row">
              <button
                type="button"
                onClick={() => window.location.reload()}
                className="btn-hanko inline-flex min-h-[46px] w-full cursor-pointer items-center justify-center gap-2 bg-[var(--red)] px-6 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] sm:w-auto"
              >
                <RefreshCw className="h-4 w-4" />
                <span>Retry</span>
              </button>
              <button
                type="button"
                onClick={goHome}
                className="btn-hanko inline-flex min-h-[46px] w-full cursor-pointer items-center justify-center border border-[var(--rule-strong)] bg-transparent px-6 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] sm:w-auto"
              >
                Back to meetings
              </button>
            </div>
          </div>
          <div className="h-4" />
        </div>
      );
    }

    const levelPct = Math.round(prejoin.audioLevel * 100);
    const hasDeviceSelectors =
      prejoin.audioDevices.length > 0 ||
      prejoin.videoDevices.length > 0 ||
      prejoin.canSelectAudioOutput;
    const userInitial = (user?.name || 'A').trim().charAt(0).toUpperCase();

    return (
      <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
        <RoomHeader onBack={goHome} />

        <div className="mx-auto my-auto w-full max-w-4xl py-5 lg:py-8">
          {/* Mobile-only compact title above video so you immediately see which room you're joining */}
          <div className="mb-4 lg:hidden">
            <h1 className="font-display text-[clamp(26px,7vw,36px)] leading-[1.05] font-semibold tracking-[-0.02em] text-[var(--ink)]">
              {meeting?.title || roomId}
            </h1>
            <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[13px] text-[var(--ink2)]">
              {meeting?.status === 'active' && (
                <>
                  <span className="inline-flex items-center gap-1.5 font-medium text-[var(--red-text)]">
                    <span className="h-1.5 w-1.5 rounded-full bg-[var(--red)]" />
                    Live
                  </span>
                  <span aria-hidden="true">&middot;</span>
                </>
              )}
              <span className="tabular-nums">{meeting?.room_name || roomId}</span>
              {isScheduled && meeting?.scheduled_for && (
                <>
                  <span aria-hidden="true">&middot;</span>
                  <span className="tabular-nums">
                    Scheduled {formatScheduledDateTime(meeting.scheduled_for)}
                  </span>
                </>
              )}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-6 lg:grid-cols-12 lg:items-center lg:gap-12">
            {/* Video preview & device controls */}
            <div className="space-y-3 lg:col-span-7">
              <div className="relative aspect-[4/3] max-h-[38dvh] w-full overflow-hidden bg-[var(--s1)] sm:aspect-video lg:max-h-none">
                {prejoin.camEnabled && prejoin.hasVideoTrack ? (
                  <video
                    ref={previewVideoRef}
                    autoPlay
                    playsInline
                    muted
                    className="h-full w-full scale-x-[-1] object-cover"
                  />
                ) : (
                  <div className="flex h-full w-full flex-col items-center justify-center gap-2.5 text-[var(--ink2)]">
                    <div className="flex h-16 w-16 items-center justify-center rounded-full border border-[var(--rule)] font-display text-2xl font-semibold text-[var(--ink)]">
                      {userInitial}
                    </div>
                    <span className="text-xs">Camera off</span>
                  </div>
                )}

                {/* Subtle bottom scrim for button contrast */}
                <div
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-x-0 bottom-0 h-20 bg-gradient-to-t from-black/45 via-black/15 to-transparent"
                />

                {/* Centered circular Enso mic/camera controls */}
                <div className="absolute bottom-4 left-1/2 flex -translate-x-1/2 gap-3">
                  <button
                    type="button"
                    onClick={prejoin.toggleMic}
                    className={`flex h-11 w-11 cursor-pointer items-center justify-center rounded-full border-0 transition-colors ${
                      prejoin.micEnabled
                        ? 'bg-black/55 text-white backdrop-blur-sm hover:bg-black/75'
                        : 'bg-[var(--red)] text-white hover:bg-[var(--red-hover)]'
                    }`}
                    title={prejoin.micEnabled ? 'Mute microphone' : 'Unmute microphone'}
                    aria-label={
                      prejoin.micEnabled ? 'Mute microphone' : 'Unmute microphone'
                    }
                  >
                    {prejoin.micEnabled ? (
                      <Mic className="h-[18px] w-[18px]" />
                    ) : (
                      <MicOff className="h-[18px] w-[18px]" />
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={prejoin.toggleCam}
                    className={`flex h-11 w-11 cursor-pointer items-center justify-center rounded-full border-0 transition-colors ${
                      prejoin.camEnabled
                        ? 'bg-black/55 text-white backdrop-blur-sm hover:bg-black/75'
                        : 'bg-[var(--red)] text-white hover:bg-[var(--red-hover)]'
                    }`}
                    title={prejoin.camEnabled ? 'Turn camera off' : 'Turn camera on'}
                    aria-label={
                      prejoin.camEnabled ? 'Turn camera off' : 'Turn camera on'
                    }
                  >
                    {prejoin.camEnabled ? (
                      <Video className="h-[18px] w-[18px]" />
                    ) : (
                      <VideoOff className="h-[18px] w-[18px]" />
                    )}
                  </button>
                </div>

                {/* Flush 2px hairline mic input meter along the bottom edge (GPU scaleX via quickTo) */}
                <div
                  role="meter"
                  aria-label="Microphone input level"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={prejoin.micEnabled ? levelPct : 0}
                  className="pointer-events-none absolute inset-x-0 bottom-0 h-[2px] overflow-hidden bg-transparent"
                >
                  <div
                    ref={prejoinMeterRef}
                    className="h-full w-full origin-left bg-[var(--red)]"
                  />
                </div>
              </div>

              {/* Quiet collapsible device settings (desktop & mobile) */}
              {hasDeviceSelectors && (
                <div>
                  <button
                    type="button"
                    aria-expanded={showDevices}
                    onClick={() => setShowDevices((v) => !v)}
                    className="flex min-h-[36px] cursor-pointer items-center gap-2 border-0 bg-transparent py-1 text-xs font-medium text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
                  >
                    <SlidersHorizontal className="h-3.5 w-3.5" />
                    <span>Audio &amp; camera</span>
                    <ChevronDown
                      className={`h-3.5 w-3.5 transition-transform duration-200 ease-[var(--ease-out)] ${
                        showDevices ? 'rotate-180' : ''
                      }`}
                    />
                  </button>

                  <DeviceDisclosure open={showDevices}>
                    <div className="mt-2 grid grid-cols-1 gap-4 border-t border-[var(--rule)] pt-3 sm:grid-cols-2">
                      {prejoin.audioDevices.length > 0 && (
                        <label className="flex flex-col gap-1">
                          <span className="text-[11px] text-[var(--ink2)]">Microphone</span>
                          <select
                            value={prejoin.audioDeviceId}
                            onChange={(e) => prejoin.setAudioDeviceId(e.target.value)}
                            className="h-10 border-0 border-b border-[var(--rule)] bg-transparent pr-2 font-ui text-sm text-[var(--ink)] focus:border-[var(--rule-strong)] focus:outline-none lg:h-8 lg:text-xs"
                          >
                            {prejoin.audioDevices.map((d, i) => (
                              <option
                                key={d.deviceId}
                                value={d.deviceId}
                                className="bg-[var(--bg)] text-[var(--ink)]"
                              >
                                {d.label || `Microphone ${i + 1}`}
                              </option>
                            ))}
                          </select>
                        </label>
                      )}

                      {prejoin.videoDevices.length > 0 && (
                        <label className="flex flex-col gap-1">
                          <span className="text-[11px] text-[var(--ink2)]">Camera</span>
                          <select
                            value={prejoin.videoDeviceId}
                            onChange={(e) => prejoin.setVideoDeviceId(e.target.value)}
                            className="h-10 border-0 border-b border-[var(--rule)] bg-transparent pr-2 font-ui text-sm text-[var(--ink)] focus:border-[var(--rule-strong)] focus:outline-none lg:h-8 lg:text-xs"
                          >
                            {prejoin.videoDevices.map((d, i) => (
                              <option
                                key={d.deviceId}
                                value={d.deviceId}
                                className="bg-[var(--bg)] text-[var(--ink)]"
                              >
                                {d.label || `Camera ${i + 1}`}
                              </option>
                            ))}
                          </select>
                        </label>
                      )}

                      {prejoin.canSelectAudioOutput && (
                        <label className="flex flex-col gap-1 sm:col-span-2">
                          <span className="text-[11px] text-[var(--ink2)]">Speaker</span>
                          <select
                            value={prejoin.audioOutputId}
                            onChange={(e) => prejoin.setAudioOutputId(e.target.value)}
                            className="h-10 border-0 border-b border-[var(--rule)] bg-transparent pr-2 font-ui text-sm text-[var(--ink)] focus:border-[var(--rule-strong)] focus:outline-none lg:h-8 lg:text-xs"
                          >
                            {prejoin.audioOutputDevices.map((d, i) => (
                              <option
                                key={d.deviceId}
                                value={d.deviceId}
                                className="bg-[var(--bg)] text-[var(--ink)]"
                              >
                                {d.label || `Speaker ${i + 1}`}
                              </option>
                            ))}
                          </select>
                        </label>
                      )}
                    </div>
                  </DeviceDisclosure>
                </div>
              )}

              {prejoin.permissionError && (
                <div className="flex items-center justify-between gap-3 bg-[var(--s1)] px-3 py-2.5 text-xs text-[var(--ink2)]">
                  <span>{prejoin.permissionError}</span>
                  <button
                    type="button"
                    onClick={prejoin.retryMedia}
                    className="inline-flex min-h-[36px] shrink-0 cursor-pointer items-center gap-1 border-0 bg-transparent px-2 py-1 text-xs font-medium text-[var(--ink)] hover:underline"
                  >
                    <RefreshCw className="h-3 w-3" />
                    <span>Retry</span>
                  </button>
                </div>
              )}
            </div>

            {/* Room info (desktop) & Thumb-zone Join CTA */}
            <div className="space-y-4 lg:col-span-5 lg:space-y-6">
              <div className="hidden lg:block">
                <h1 className="font-display text-[clamp(30px,3.4vw,44px)] leading-[1.05] font-semibold tracking-[-0.02em] text-[var(--ink)]">
                  {meeting?.title || roomId}
                </h1>
                <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-[var(--ink2)]">
                  {meeting?.status === 'active' && (
                    <>
                      <span className="inline-flex items-center gap-1.5 font-medium text-[var(--red-text)]">
                        <span className="h-1.5 w-1.5 rounded-full bg-[var(--red)]" />
                        Live
                      </span>
                      <span aria-hidden="true">&middot;</span>
                    </>
                  )}
                  <span className="tabular-nums">{meeting?.room_name || roomId}</span>
                  {isScheduled && meeting?.scheduled_for && (
                    <>
                      <span aria-hidden="true">&middot;</span>
                      <span className="tabular-nums">
                        Scheduled {formatScheduledDateTime(meeting.scheduled_for)}
                      </span>
                    </>
                  )}
                </div>
              </div>

              {/* Identity (always authenticated per ADR 0004) */}
              <p className="text-sm text-[var(--ink2)]">
                Joining as{' '}
                <span className="font-medium text-[var(--ink)]">
                  {user?.name || 'Attendee'}
                </span>
                {isHost && <span className="text-[var(--red-text)]"> &middot; Host</span>}
              </p>

              {/* Waiting for Host */}
              {isScheduled && !isHost && (
                <div className="flex items-center gap-3 bg-[var(--s1)] p-3.5 text-xs text-[var(--ink2)]">
                  <EnsoLoader size="sm" />
                  <span>Waiting for the host to start the meeting.</span>
                </div>
              )}

              {/* Waiting for Host Approval */}
              {!isScheduled && joinRequestState === 'pending' && (
                <div className="flex items-center justify-between gap-3 bg-[var(--s1)] p-3.5 text-xs text-[var(--ink2)]">
                  <div className="flex items-center gap-3">
                    <EnsoLoader size="sm" />
                    <span>Waiting for the host to let you in.</span>
                  </div>
                  <button
                    type="button"
                    onClick={() => setJoinRequestState('idle')}
                    className="shrink-0 cursor-pointer text-xs text-[var(--ink)] hover:underline"
                  >
                    Cancel
                  </button>
                </div>
              )}

              {/* Error Alert */}
              {errorMessage && (
                <div className="bg-[var(--s1)] p-3 text-xs text-[var(--err)]">
                  {errorMessage}
                </div>
              )}

              {/* Join / Start Button */}
              <button
                type="button"
                onClick={() => handleEnterRoom({ useLastMedia: false })}
                disabled={
                  isJoining ||
                  (isScheduled && !isHost) ||
                  joinRequestState === 'pending' ||
                  joinRequestState === 'denied'
                }
                className={`btn-hanko flex min-h-[54px] w-full cursor-pointer items-center justify-between px-6 font-ui text-base font-semibold text-white ${
                  (isScheduled && !isHost) ||
                  joinRequestState === 'pending' ||
                  joinRequestState === 'denied'
                    ? 'cursor-not-allowed bg-[var(--rule-strong)] opacity-60'
                    : 'bg-[var(--red)] hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]'
                }`}
              >
                <span>
                  {isJoining
                    ? requiresApproval
                      ? 'Asking to join...'
                      : 'Joining...'
                    : joinRequestState === 'pending'
                      ? 'Asking to join...'
                      : joinRequestState === 'denied'
                        ? 'Request declined'
                        : isHost && isScheduled
                          ? 'Start meeting'
                          : isScheduled
                            ? 'Waiting for host'
                            : requiresApproval
                              ? 'Ask to join'
                              : 'Join meeting'}
                </span>
                <ArrowRight className="btn-hanko-arrow h-5 w-5" />
              </button>

              {/* Quiet unboxed secondary actions */}
              {meeting && meeting.status !== 'ended' && (
                <div className="flex flex-wrap items-center gap-5 pt-0.5 text-xs text-[var(--ink2)]">
                  <button
                    type="button"
                    onClick={handleCopyRoomLink}
                    className="inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 font-ui text-xs text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
                  >
                    {copiedRoomLink ? (
                      <>
                        <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                        <span className="text-[var(--ink)]">Link copied</span>
                      </>
                    ) : (
                      <>
                        <Copy className="h-3.5 w-3.5" />
                        <span>Copy link</span>
                      </>
                    )}
                  </button>

                  {isHost && (
                    <button
                      type="button"
                      onClick={() => setShowInviteDialog(true)}
                      className="inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 font-ui text-xs text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
                    >
                      <Mail className="h-3.5 w-3.5" />
                      <span>Invite by email</span>
                    </button>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>

        {showInviteDialog && meeting && (
          <InviteDialog
            meeting={{
              id: meeting.id,
              roomName: meeting.room_name || roomId,
              title: meeting.title || roomId,
            }}
            onClose={() => setShowInviteDialog(false)}
          />
        )}

        <div className="h-4" />
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 2: ACTIVE LIVE MEETING WORKSPACE
  // ----------------------------------------------------
  if (lifecycleState === 'LIVE' && joinCredentials) {
    return (
      <ActiveMeetingWorkspace
        roomId={roomId}
        meeting={meeting}
        participantRole={participantRole}
        token={joinCredentials.token}
        realtimeToken={joinCredentials.realtimeToken}
        currentUserId={joinCredentials.identity}
        currentUserName={user?.name}
        serverUrl={joinCredentials.livekitUrl}
        initialMedia={joinCredentials.initialMedia}
        onMediaStateChange={handleMediaStateChange}
        onLeaveRoom={handleLeaveRoom}
        onEndMeetingForAll={handleEndMeetingForAll}
        onMeetingUpdate={setMeeting}
        onRemoved={() => {
          prejoin.stopPreview();
          setJoinCredentials(null);
          setLifecycleState('REMOVED');
        }}
        onRoomEnded={() => {
          prejoin.stopPreview();
          setJoinCredentials(null);
          setLifecycleState('ENDED');
        }}
        onRejoin={() => handleEnterRoom({ useLastMedia: true })}
      />
    );
  }

  // ----------------------------------------------------
  // STATE 3: PARTICIPANT LEFT MEETING (STILL ACTIVE)
  // ----------------------------------------------------
  if (lifecycleState === 'LEFT') {
    return (
      <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
        <RoomHeader onBack={goHome} />

        <RoomStageReveal className="mx-auto my-auto w-full max-w-2xl py-8 sm:py-12">
          <h1 className="font-display text-[clamp(30px,8vw,56px)] leading-[0.98] font-semibold tracking-[-0.02em] text-[var(--ink)]">
            You left {meeting?.title || 'the meeting'}
          </h1>
          <p className="mt-3 text-sm text-[var(--ink2)]">
            The meeting is still active.
          </p>

          {errorMessage && (
            <div className="mt-6 bg-[var(--s1)] p-3 text-xs text-[var(--err)]">
              {errorMessage}
            </div>
          )}

          <div className="mt-7 flex flex-col gap-3 sm:mt-8 sm:flex-row sm:items-center">
            <button
              type="button"
              disabled={isJoining}
              onClick={() => handleEnterRoom({ useLastMedia: true })}
              className="btn-hanko inline-flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-2.5 bg-[var(--red)] px-6 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60 sm:w-auto"
            >
              <RefreshCw
                className={`h-4 w-4 ${isJoining ? 'animate-spin' : ''}`}
              />
              <span>{isJoining ? 'Rejoining...' : 'Rejoin'}</span>
            </button>

            <button
              type="button"
              onClick={goHome}
              className="btn-hanko inline-flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-2.5 border border-[var(--rule-strong)] bg-transparent px-6 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] sm:w-auto"
            >
              <span>Back to meetings</span>
              <ArrowRight className="btn-hanko-arrow h-4 w-4" />
            </button>
          </div>

          {archivedNotes && (
            <div className="mt-8 bg-[var(--s1)] p-4 sm:mt-10 sm:p-5">
              <div className="mb-3 flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-[var(--ink2)]">Notes</span>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={handleCopyMinutes}
                    className="btn-hanko flex min-h-[36px] cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]"
                  >
                    {copiedMinutes ? (
                      <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                    ) : (
                      <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                    )}
                    <span>{copiedMinutes ? 'Copied' : 'Copy'}</span>
                  </button>
                  <NotesExportMenu
                    getMarkdown={() => archivedNotes}
                    title={meeting?.title || 'Meeting Notes'}
                    subtitle={meeting?.room_name || roomId}
                    filenameBase={meeting?.title || meeting?.room_name || roomId}
                  />
                </div>
              </div>
              <pre className="overflow-x-auto whitespace-pre-wrap break-words font-ui text-xs leading-relaxed text-[var(--ink)]">
                {archivedNotes}
              </pre>
            </div>
          )}
        </RoomStageReveal>

        <div className="h-4" />
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 4: REMOVED BY HOST (NO REJOIN)
  // ----------------------------------------------------
  if (lifecycleState === 'REMOVED') {
    return (
      <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
        <RoomHeader onBack={goHome} />

        <RoomStageReveal className="mx-auto my-auto w-full max-w-2xl py-8 sm:py-12">
          <h1 className="font-display text-[clamp(30px,8vw,56px)] leading-[0.98] font-semibold tracking-[-0.02em] text-[var(--ink)]">
            You were removed from {meeting?.title || 'the meeting'}
          </h1>
          <p className="mt-3 text-sm text-[var(--ink2)]">
            The host removed you from this meeting. You cannot rejoin it.
          </p>

          <div className="mt-7 sm:mt-8">
            <button
              type="button"
              onClick={goHome}
              className="btn-hanko inline-flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-3 bg-[var(--red)] px-6 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] sm:w-auto"
            >
              <span>Back to meetings</span>
              <ArrowRight className="btn-hanko-arrow h-4 w-4" />
            </button>
          </div>
        </RoomStageReveal>

        <div className="h-4" />
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 5: MEETING ENDED SUMMARY
  // ----------------------------------------------------
  return (
    <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
      <RoomHeader onBack={goHome} />

      <RoomStageReveal className="mx-auto my-auto w-full max-w-2xl py-8 sm:py-12">
        <h1 className="font-display text-[clamp(30px,8vw,56px)] leading-[0.98] font-semibold tracking-[-0.02em] text-[var(--ink)]">
          {meeting?.title || 'Meeting'} ended
        </h1>
        <p className="mt-3 text-sm text-[var(--ink2)]">
          This meeting has ended.
        </p>

        {archivedNotes && (
          <div className="mt-8 bg-[var(--s1)] p-4 sm:p-5">
            <div className="mb-3 flex items-center justify-between gap-2">
              <span className="text-xs font-medium text-[var(--ink2)]">Notes</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={handleCopyMinutes}
                  className="btn-hanko flex min-h-[36px] cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]"
                >
                  {copiedMinutes ? (
                    <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                  ) : (
                    <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                  )}
                  <span>{copiedMinutes ? 'Copied' : 'Copy'}</span>
                </button>
                <NotesExportMenu
                  getMarkdown={() => archivedNotes}
                  title={meeting?.title || 'Meeting Notes'}
                  subtitle={meeting?.room_name || roomId}
                  filenameBase={meeting?.title || meeting?.room_name || roomId}
                />
              </div>
            </div>
            <pre className="overflow-x-auto whitespace-pre-wrap break-words font-ui text-xs leading-relaxed text-[var(--ink)]">
              {archivedNotes}
            </pre>
          </div>
        )}

        <div className="mt-7 sm:mt-8">
          <button
            type="button"
            onClick={goHome}
            className="btn-hanko inline-flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-3 bg-[var(--red)] px-6 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] sm:w-auto"
          >
            <span>Back to meetings</span>
            <ArrowRight className="btn-hanko-arrow h-4 w-4" />
          </button>
        </div>
      </RoomStageReveal>

      <div className="h-4" />
    </div>
  );
}

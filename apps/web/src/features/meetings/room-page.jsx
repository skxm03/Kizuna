import { useCallback, useEffect, useRef, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { usePrejoinMedia } from './livekit/use-prejoin-media';
import { ActiveMeetingWorkspace } from './livekit/active-meeting-workspace';
import { InviteDialog } from './invite-dialog';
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

  // Mobile progressive disclosure for device pickers
  const [showMobileDevices, setShowMobileDevices] = useState(false);
  const [showInviteDialog, setShowInviteDialog] = useState(false);

  // Live meeting credentials (populated from POST /api/v1/meetings/{id}/join)
  const [participantRole, setParticipantRole] = useState('attendee');
  const [joinCredentials, setJoinCredentials] = useState(null);

  // Tracks the latest media/device selection so Rejoin restores actual live settings
  const lastMediaRef = useRef(null);

  const previewVideoRef = useRef(null);
  const prejoin = usePrejoinMedia({ active: lifecycleState === 'PREJOIN' });

  useEffect(() => {
    if (previewVideoRef.current) {
      previewVideoRef.current.srcObject = prejoin.camEnabled ? prejoin.stream : null;
    }
  }, [prejoin.stream, prejoin.camEnabled, lifecycleState]);

  const [minutesText, setMinutesText] = useState(
    `# ${roomId}\nDate: ${new Date().toLocaleDateString()}\n\n## Agenda\n- \n\n## Decisions\n- \n\n## Action items\n- [ ] `
  );
  const [copiedMinutes, setCopiedMinutes] = useState(false);

  const encodedRoomId = encodeURIComponent(roomId || '');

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

  const handleMediaStateChange = useCallback((patch) => {
    lastMediaRef.current = { ...(lastMediaRef.current || {}), ...patch };
  }, []);

  // 2. Join / Start / Rejoin meeting action (authenticated-only per ADR 0004)
  const handleEnterRoom = async ({ useLastMedia = false } = {}) => {
    setErrorMessage('');
    setIsJoining(true);

    const displayName = user?.name || 'Attendee';

    try {
      const res = await apiClient.post(`/api/v1/meetings/${encodedRoomId}/join`, {
        name: displayName,
      });

      const data = res.data;
      if (!data?.token || !data?.livekit_url) {
        setErrorMessage('Could not retrieve media credentials. Try again.');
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
        setErrorMessage('Waiting for the host to start the meeting.');
        return 'failed';
      }
      if (err.response?.status === 410) {
        prejoin.stopPreview();
        setJoinCredentials(null);
        setLifecycleState('ENDED');
        return 'terminal';
      }
      if (
        err.response?.status === 403 &&
        err.response?.data?.code === 'participant_removed'
      ) {
        prejoin.stopPreview();
        setJoinCredentials(null);
        setLifecycleState('REMOVED');
        return 'terminal';
      }
      setErrorMessage(
        err.response?.data?.message || 'Unable to join. Try again.'
      );
      return 'failed';
    } finally {
      setIsJoining(false);
    }
  };

  // 3. Participant leaves room (does NOT end meeting for others)
  const handleLeaveRoom = async ({ skipServer = false } = {}) => {
    if (!skipServer) {
      try {
        await apiClient.post(`/api/v1/meetings/${encodedRoomId}/leave`);
      } catch {
        // Ignore network errors on departure
      }
    }
    setErrorMessage('');
    prejoin.stopPreview();
    setJoinCredentials(null);
    setLifecycleState('LEFT');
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
    navigator.clipboard
      ?.writeText(minutesText)
      ?.then(() => {
        setCopiedMinutes(true);
        window.setTimeout(() => setCopiedMinutes(false), 2000);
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

        <div className="mx-auto my-auto w-full max-w-md py-10 text-center">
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
        </div>

        <div className="h-4" />
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 1: PREJOIN DEVICE CHECK & STAGING
  // ----------------------------------------------------
  if (lifecycleState === 'PREJOIN') {
    const levelPct = Math.round(prejoin.audioLevel * 100);
    const hasDeviceSelectors =
      prejoin.audioDevices.length > 0 ||
      prejoin.videoDevices.length > 0 ||
      prejoin.canSelectAudioOutput;

    return (
      <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
        <RoomHeader onBack={goHome} />

        <div className="mx-auto my-auto w-full max-w-4xl py-5 lg:py-8">
          {/* Mobile-only compact title above video so you immediately see which room you're joining */}
          <div className="mb-4 lg:hidden">
            <h1 className="font-display text-[clamp(26px,7vw,36px)] leading-[1.05] font-semibold tracking-[-0.02em] text-[var(--ink)]">
              {meeting?.title || roomId}
            </h1>
            <div className="mt-1.5 flex items-center gap-2 text-[13px] text-[var(--ink2)]">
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
            </div>
          </div>

          <div className="grid grid-cols-1 gap-6 lg:grid-cols-12 lg:items-center lg:gap-12">
            {/* Video preview & device controls */}
            <div className="space-y-3.5 lg:col-span-7">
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
                  <div className="flex h-full w-full flex-col items-center justify-center gap-2 text-[var(--ink2)]">
                    <VideoOff className="h-8 w-8 text-[var(--rule-strong)]" />
                    <span className="text-xs">Camera off</span>
                  </div>
                )}

                {/* Centered 48x48 thumb controls on phones; bottom-left on desktop */}
                <div className="absolute bottom-3.5 left-1/2 flex -translate-x-1/2 gap-3 lg:bottom-4 lg:left-4 lg:translate-x-0 lg:gap-2">
                  <button
                    type="button"
                    onClick={prejoin.toggleMic}
                    className={`flex h-12 w-12 cursor-pointer items-center justify-center rounded-none border border-[var(--rule-strong)] transition-colors lg:h-10 lg:w-10 ${
                      prejoin.micEnabled
                        ? 'bg-[var(--bg)]/95 text-[var(--ink)]'
                        : 'border-[var(--red)] bg-[var(--red)] text-white'
                    }`}
                    title={prejoin.micEnabled ? 'Mute microphone' : 'Unmute microphone'}
                    aria-label={
                      prejoin.micEnabled ? 'Mute microphone' : 'Unmute microphone'
                    }
                  >
                    {prejoin.micEnabled ? (
                      <Mic className="h-5 w-5 lg:h-4 lg:w-4" />
                    ) : (
                      <MicOff className="h-5 w-5 lg:h-4 lg:w-4" />
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={prejoin.toggleCam}
                    className={`flex h-12 w-12 cursor-pointer items-center justify-center rounded-none border border-[var(--rule-strong)] transition-colors lg:h-10 lg:w-10 ${
                      prejoin.camEnabled
                        ? 'bg-[var(--bg)]/95 text-[var(--ink)]'
                        : 'border-[var(--red)] bg-[var(--red)] text-white'
                    }`}
                    title={prejoin.camEnabled ? 'Turn camera off' : 'Turn camera on'}
                    aria-label={
                      prejoin.camEnabled ? 'Turn camera off' : 'Turn camera on'
                    }
                  >
                    {prejoin.camEnabled ? (
                      <Video className="h-5 w-5 lg:h-4 lg:w-4" />
                    ) : (
                      <VideoOff className="h-5 w-5 lg:h-4 lg:w-4" />
                    )}
                  </button>
                </div>
              </div>

              {/* Microphone level bar */}
              <div className="flex items-center gap-3">
                <span className="shrink-0 text-xs text-[var(--ink2)]">Mic</span>
                <div
                  role="meter"
                  aria-label="Microphone input level"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={prejoin.micEnabled ? levelPct : 0}
                  className="h-1 flex-1 overflow-hidden bg-[var(--s2)]"
                >
                  <div
                    className="h-full bg-[var(--red)] transition-[width] duration-75"
                    style={{ width: `${prejoin.micEnabled ? levelPct : 0}%` }}
                  />
                </div>
                <span className="text-xs text-[var(--ink2)]">
                  {prejoin.micEnabled && prejoin.hasAudioTrack ? 'Active' : 'Muted'}
                </span>
              </div>

              {/* Mobile disclosure toggle for device pickers so Join stays above the fold */}
              {hasDeviceSelectors && (
                <div className="lg:hidden">
                  <button
                    type="button"
                    aria-expanded={showMobileDevices}
                    onClick={() => setShowMobileDevices((v) => !v)}
                    className="flex min-h-[40px] w-full cursor-pointer items-center justify-between border-0 bg-transparent py-1.5 text-[13px] font-medium text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
                  >
                    <span className="inline-flex items-center gap-2">
                      <SlidersHorizontal className="h-3.5 w-3.5" />
                      <span>Audio &amp; camera</span>
                    </span>
                    <ChevronDown
                      className={`h-4 w-4 transition-transform duration-200 ease-[var(--ease-out)] ${
                        showMobileDevices ? 'rotate-180' : ''
                      }`}
                    />
                  </button>
                </div>
              )}

              {/* Device selectors — always visible on desktop, collapsible on phones */}
              {hasDeviceSelectors && (
                <div
                  className={`grid-cols-1 gap-3 sm:grid-cols-2 ${
                    showMobileDevices ? 'grid' : 'hidden lg:grid'
                  }`}
                >
                  {prejoin.audioDevices.length > 0 && (
                    <label className="flex flex-col gap-1">
                      <span className="text-xs text-[var(--ink2)]">Microphone</span>
                      <select
                        value={prejoin.audioDeviceId}
                        onChange={(e) => prejoin.setAudioDeviceId(e.target.value)}
                        className="h-11 border border-[var(--rule)] bg-[var(--bg)] px-2.5 font-ui text-base text-[var(--ink)] focus:border-[var(--rule-strong)] lg:h-9 lg:text-xs"
                      >
                        {prejoin.audioDevices.map((d, i) => (
                          <option key={d.deviceId} value={d.deviceId}>
                            {d.label || `Microphone ${i + 1}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}

                  {prejoin.videoDevices.length > 0 && (
                    <label className="flex flex-col gap-1">
                      <span className="text-xs text-[var(--ink2)]">Camera</span>
                      <select
                        value={prejoin.videoDeviceId}
                        onChange={(e) => prejoin.setVideoDeviceId(e.target.value)}
                        className="h-11 border border-[var(--rule)] bg-[var(--bg)] px-2.5 font-ui text-base text-[var(--ink)] focus:border-[var(--rule-strong)] lg:h-9 lg:text-xs"
                      >
                        {prejoin.videoDevices.map((d, i) => (
                          <option key={d.deviceId} value={d.deviceId}>
                            {d.label || `Camera ${i + 1}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}

                  {prejoin.canSelectAudioOutput && (
                    <label className="flex flex-col gap-1 sm:col-span-2">
                      <span className="text-xs text-[var(--ink2)]">Speaker</span>
                      <select
                        value={prejoin.audioOutputId}
                        onChange={(e) => prejoin.setAudioOutputId(e.target.value)}
                        className="h-11 border border-[var(--rule)] bg-[var(--bg)] px-2.5 font-ui text-base text-[var(--ink)] focus:border-[var(--rule-strong)] lg:h-9 lg:text-xs"
                      >
                        {prejoin.audioOutputDevices.map((d, i) => (
                          <option key={d.deviceId} value={d.deviceId}>
                            {d.label || `Speaker ${i + 1}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                </div>
              )}

              {prejoin.permissionError && (
                <div className="flex items-center justify-between gap-3 bg-[var(--s1)] px-3 py-2.5 text-xs text-[var(--ink2)]">
                  <span>{prejoin.permissionError}</span>
                  <button
                    type="button"
                    onClick={prejoin.retryMedia}
                    className="inline-flex min-h-[36px] shrink-0 cursor-pointer items-center gap-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 py-1 text-xs font-medium text-[var(--ink)] hover:bg-[var(--s2)]"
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
                <div className="mt-2 flex items-center gap-2 text-xs text-[var(--ink2)]">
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
                disabled={isJoining || (isScheduled && !isHost)}
                className={`btn-hanko flex min-h-[54px] w-full cursor-pointer items-center justify-between px-6 font-ui text-base font-semibold text-white ${
                  isScheduled && !isHost
                    ? 'cursor-not-allowed bg-[var(--rule-strong)] opacity-60'
                    : 'bg-[var(--red)] hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]'
                }`}
              >
                <span>
                  {isJoining
                    ? 'Joining...'
                    : isHost && isScheduled
                      ? 'Start meeting'
                      : isScheduled
                        ? 'Waiting for host'
                        : 'Join meeting'}
                </span>
                <ArrowRight className="btn-hanko-arrow h-5 w-5" />
              </button>

              {isHost && meeting && meeting.status !== 'ended' && (
                <button
                  type="button"
                  onClick={() => setShowInviteDialog(true)}
                  className="btn-hanko flex h-11 w-full cursor-pointer items-center justify-center gap-2 border border-[var(--rule-strong)] bg-transparent px-4 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
                >
                  <Mail className="h-4 w-4 text-[var(--ink2)]" />
                  <span>Invite people by email</span>
                </button>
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

        <div className="hidden lg:block">
          <button
            type="button"
            onClick={goHome}
            className="cursor-pointer border-0 bg-transparent text-xs text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
          >
            &larr; Back to meetings
          </button>
        </div>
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
        minutesText={minutesText}
        onMinutesChange={setMinutesText}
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

        <div className="mx-auto my-auto w-full max-w-2xl py-8 sm:py-12">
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

          <div className="mt-8 bg-[var(--s1)] p-4 sm:mt-10 sm:p-5">
            <div className="mb-3 flex items-center justify-between">
              <span className="text-xs font-medium text-[var(--ink2)]">Notes</span>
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
            </div>
            <pre className="overflow-x-auto whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-[var(--ink)]">
              {minutesText}
            </pre>
          </div>
        </div>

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

        <div className="mx-auto my-auto w-full max-w-2xl py-8 sm:py-12">
          <h1 className="font-display text-[clamp(30px,8vw,56px)] leading-[0.98] font-semibold tracking-[-0.02em] text-[var(--ink)]">
            You were removed from {meeting?.title || 'the meeting'}
          </h1>
          <p className="mt-3 text-sm text-[var(--ink2)]">
            The host removed you from this meeting. You cannot rejoin it.
          </p>

          <div className="mt-8 bg-[var(--s1)] p-4 sm:p-5">
            <div className="mb-3 flex items-center justify-between">
              <span className="text-xs font-medium text-[var(--ink2)]">Notes</span>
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
            </div>
            <pre className="overflow-x-auto whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-[var(--ink)]">
              {minutesText}
            </pre>
          </div>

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
        </div>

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

      <div className="mx-auto my-auto w-full max-w-2xl py-8 sm:py-12">
        <h1 className="font-display text-[clamp(30px,8vw,56px)] leading-[0.98] font-semibold tracking-[-0.02em] text-[var(--ink)]">
          {meeting?.title || 'Meeting'} ended
        </h1>
        <p className="mt-3 text-sm text-[var(--ink2)]">
          This meeting has ended.
        </p>

        <div className="mt-8 bg-[var(--s1)] p-4 sm:p-5">
          <div className="mb-3 flex items-center justify-between">
            <span className="text-xs font-medium text-[var(--ink2)]">Notes</span>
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
          </div>
          <pre className="overflow-x-auto whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-[var(--ink)]">
            {minutesText}
          </pre>
        </div>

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
      </div>

      <div className="h-4" />
    </div>
  );
}

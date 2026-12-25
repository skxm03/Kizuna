import { useCallback, useEffect, useRef, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { usePrejoinMedia } from './livekit/use-prejoin-media';
import { ActiveMeetingWorkspace } from './livekit/active-meeting-workspace';
import {
  Mic,
  MicOff,
  Video,
  VideoOff,
  Copy,
  Check,
  ArrowRight,
  Clock,
  AlertCircle,
  RefreshCw,
} from 'lucide-react';

export function RoomPage() {
  const { id: roomId } = useParams();
  return <RoomPageContent key={roomId} roomId={roomId} />;
}

function RoomPageContent({ roomId }) {
  const { user } = useAuth();
  const navigate = useNavigate();

  // Client view lifecycle: 'PREJOIN' | 'LIVE' | 'LEFT' | 'ENDED' | 'NOT_FOUND'
  const [lifecycleState, setLifecycleState] = useState('PREJOIN');

  // Meeting metadata from backend
  const [meeting, setMeeting] = useState(null);
  const [errorMessage, setErrorMessage] = useState('');
  const [isJoining, setIsJoining] = useState(false);

  // Live meeting credentials (populated from POST /api/v1/meetings/{id}/join)
  const [participantRole, setParticipantRole] = useState('attendee'); // 'host' | 'attendee'
  const [guestName, setGuestName] = useState('');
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

  const [messages, setMessages] = useState([
    {
      id: 'msg-1',
      sender: 'System',
      text: 'Meeting room opened. Chat and minutes are available in the side panel.',
      time: new Date().toTimeString().slice(0, 5),
      isSystem: true,
    },
  ]);
  const [newMessage, setNewMessage] = useState('');

  const [minutesText, setMinutesText] = useState(
    `# Meeting: ${roomId}\nDate: ${new Date().toLocaleDateString()}\n\n## 1. Agenda Items\n- \n\n## 2. Decisions\n- \n\n## 3. Action Items\n- [ ] `
  );
  const [copiedMinutes, setCopiedMinutes] = useState(false);

  // 1. Fetch meeting metadata on mount and poll if scheduled
  useEffect(() => {
    let isMounted = true;
    let pollTimer = null;

    async function fetchMeetingDetails() {
      try {
        const res = await apiClient.get(`/api/v1/meetings/${roomId}`);
        if (!isMounted) return;

        const m = res.data?.meeting;
        setMeeting(m);

        if (m.status === 'ended') {
          setLifecycleState('ENDED');
        } else if (m.status === 'scheduled') {
          // Poll every 5s if scheduled and caller is not host, to detect when host starts
          if (!pollTimer && (!user || user.id !== m.host_id)) {
            pollTimer = window.setInterval(fetchMeetingDetails, 5000);
          }
        } else if (pollTimer) {
          window.clearInterval(pollTimer);
          pollTimer = null;
        }
      } catch (err) {
        if (!isMounted) return;
        if (err.response?.status === 404) {
          setLifecycleState('NOT_FOUND');
        } else {
          setErrorMessage('Failed to connect to meeting service.');
        }
      }
    }

    fetchMeetingDetails();

    return () => {
      isMounted = false;
      if (pollTimer) window.clearInterval(pollTimer);
    };
  }, [roomId, user]);

  const isHost = Boolean(user && meeting && user.id === meeting.host_id);
  const isScheduled = meeting?.status === 'scheduled';

  const handleMediaStateChange = useCallback((patch) => {
    lastMediaRef.current = { ...(lastMediaRef.current || {}), ...patch };
  }, []);

  // 2. Join / Start / Rejoin meeting action
  const handleEnterRoom = async ({ useLastMedia = false } = {}) => {
    setErrorMessage('');
    setIsJoining(true);

    const displayName = user?.name || guestName.trim() || 'Guest';

    try {
      const res = await apiClient.post(`/api/v1/meetings/${roomId}/join`, {
        name: displayName,
      });

      const data = res.data;
      if (!data?.token || !data?.livekit_url) {
        setErrorMessage('Meeting service did not return LiveKit media credentials.');
        return false;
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
        livekitUrl: data.livekit_url,
        initialMedia,
      });
      setLifecycleState('LIVE');
      return true;
    } catch (err) {
      if (err.response?.status === 412) {
        setErrorMessage('The meeting has not started yet. Waiting for the host to join.');
      } else if (err.response?.status === 410) {
        setLifecycleState('ENDED');
      } else {
        setErrorMessage(
          err.response?.data?.message || 'Unable to join the room. Please try again.'
        );
      }
      return false;
    } finally {
      setIsJoining(false);
    }
  };

  // 3. Participant leaves room (does NOT end meeting for others)
  const handleLeaveRoom = async () => {
    try {
      await apiClient.post(`/api/v1/meetings/${roomId}/leave`);
    } catch {
      // Ignore network errors on departure
    }
    prejoin.stopPreview();
    setJoinCredentials(null);
    setLifecycleState('LEFT');
  };

  // 4. Host explicitly ends meeting for ALL participants
  const handleEndMeetingForAll = async () => {
    try {
      await apiClient.post(`/api/v1/meetings/${roomId}/end`);
    } catch (err) {
      // Treat 410 Gone as already ended; surface all other errors so the host can retry
      if (err.response?.status !== 410) {
        throw new Error(
          err.response?.data?.message ||
            'Failed to end the meeting. Please check your connection and try again.'
        );
      }
    }
    prejoin.stopPreview();
    setJoinCredentials(null);
    setLifecycleState('ENDED');
  };

  const handleSendMessage = (e) => {
    e.preventDefault();
    if (!newMessage.trim()) return;

    const senderName = user?.name || guestName.trim() || 'Guest';
    const msg = {
      id: crypto.randomUUID(),
      sender: senderName,
      text: newMessage.trim(),
      time: new Date().toTimeString().slice(0, 5),
      isSystem: false,
    };
    setMessages((prev) => [...prev, msg]);
    setNewMessage('');
  };

  const handleCopyMinutes = () => {
    navigator.clipboard?.writeText(minutesText).catch(() => {});
    setCopiedMinutes(true);
    window.setTimeout(() => setCopiedMinutes(false), 2000);
  };

  // ----------------------------------------------------
  // STATE 0: MEETING NOT FOUND
  // ----------------------------------------------------
  if (lifecycleState === 'NOT_FOUND') {
    return (
      <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
        <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
          <div className="flex items-baseline gap-3">
            <span className="font-display text-2xl font-bold text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
          </div>
          <ThemeToggle />
        </div>

        <div className="mx-auto my-auto max-w-md py-12 text-center">
          <AlertCircle className="mx-auto mb-4 h-12 w-12 text-[var(--red)]" />
          <h1 className="font-display text-3xl font-semibold text-[var(--ink)]">
            Meeting Not Found
          </h1>
          <p className="mt-3 text-sm leading-relaxed text-[var(--ink2)]">
            No meeting was found for room name{' '}
            <code className="font-mono font-bold text-[var(--ink)]">{roomId}</code>.
            Verify the join link or start a new room from the hub.
          </p>
          <button
            type="button"
            onClick={() => navigate('/')}
            className="mt-8 cursor-pointer bg-[var(--red)] px-6 py-3 font-ui text-sm font-bold text-white hover:bg-[var(--red-hover)]"
          >
            Return to Hub
          </button>
        </div>

        <div className="border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
          &copy; {new Date().getFullYear()} Kizuna
        </div>
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 1: PREJOIN DEVICE CHECK & STAGING
  // ----------------------------------------------------
  if (lifecycleState === 'PREJOIN') {
    const levelPct = Math.round(prejoin.audioLevel * 100);

    return (
      <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
        <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
          <div className="flex items-baseline gap-3">
            <span className="font-display text-2xl font-bold tracking-tight text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
            <span className="lbl ml-4 text-[var(--ink2)]">Device Staging</span>
          </div>
          <ThemeToggle />
        </div>

        <div className="mx-auto my-auto w-full max-w-4xl py-8">
          <div className="grid grid-cols-1 gap-12 lg:grid-cols-12 lg:items-center">
            {/* Video preview tile, mic level meter & device selectors */}
            <div className="space-y-3 lg:col-span-7">
              <div className="relative aspect-video w-full overflow-hidden border border-[var(--rule-strong)] bg-[var(--s1)]">
                {prejoin.camEnabled && prejoin.hasVideoTrack ? (
                  <video
                    ref={previewVideoRef}
                    autoPlay
                    playsInline
                    muted
                    className="h-full w-full scale-x-[-1] object-cover"
                  />
                ) : (
                  <div className="flex h-full w-full flex-col items-center justify-center gap-3 text-[var(--ink2)]">
                    <VideoOff className="h-10 w-10 text-[var(--rule-strong)]" />
                    <span className="lbl text-xs">Camera is Off</span>
                  </div>
                )}

                <div className="absolute bottom-4 left-4 flex gap-2">
                  <button
                    type="button"
                    onClick={prejoin.toggleMic}
                    className={`flex h-10 w-10 cursor-pointer items-center justify-center rounded-none border border-[var(--rule-strong)] transition-colors ${
                      prejoin.micEnabled
                        ? 'bg-[var(--bg)] text-[var(--ink)]'
                        : 'bg-[var(--red)] text-white'
                    }`}
                    title={prejoin.micEnabled ? 'Mute microphone' : 'Unmute microphone'}
                    aria-label={
                      prejoin.micEnabled ? 'Mute microphone' : 'Unmute microphone'
                    }
                  >
                    {prejoin.micEnabled ? (
                      <Mic className="h-4 w-4" />
                    ) : (
                      <MicOff className="h-4 w-4" />
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={prejoin.toggleCam}
                    className={`flex h-10 w-10 cursor-pointer items-center justify-center rounded-none border border-[var(--rule-strong)] transition-colors ${
                      prejoin.camEnabled
                        ? 'bg-[var(--bg)] text-[var(--ink)]'
                        : 'bg-[var(--red)] text-white'
                    }`}
                    title={prejoin.camEnabled ? 'Turn camera off' : 'Turn camera on'}
                    aria-label={
                      prejoin.camEnabled ? 'Turn camera off' : 'Turn camera on'
                    }
                  >
                    {prejoin.camEnabled ? (
                      <Video className="h-4 w-4" />
                    ) : (
                      <VideoOff className="h-4 w-4" />
                    )}
                  </button>
                </div>
              </div>

              {/* Pre-join live microphone input level meter */}
              <div className="flex items-center gap-3 border border-[var(--rule)] bg-[var(--s1)] px-3 py-2">
                <span className="lbl shrink-0 text-[10px] text-[var(--ink2)]">
                  Mic Input
                </span>
                <div
                  role="meter"
                  aria-label="Microphone input level"
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={prejoin.micEnabled ? levelPct : 0}
                  className="h-1.5 flex-1 overflow-hidden bg-[var(--s2)]"
                >
                  <div
                    className="h-full bg-[var(--red)] transition-[width] duration-75"
                    style={{ width: `${prejoin.micEnabled ? levelPct : 0}%` }}
                  />
                </div>
                <span className="font-mono text-[10px] text-[var(--ink2)]">
                  {prejoin.micEnabled && prejoin.hasAudioTrack ? 'Active' : 'Muted'}
                </span>
              </div>

              {/* Pre-join device selectors */}
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {prejoin.audioDevices.length > 0 && (
                  <label className="flex flex-col gap-1">
                    <span className="lbl text-[10px] text-[var(--ink2)]">
                      Microphone
                    </span>
                    <select
                      value={prejoin.audioDeviceId}
                      onChange={(e) => prejoin.setAudioDeviceId(e.target.value)}
                      className="h-9 border border-[var(--rule)] bg-[var(--bg)] px-2.5 font-ui text-xs text-[var(--ink)] focus:border-[var(--rule-strong)]"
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
                    <span className="lbl text-[10px] text-[var(--ink2)]">Camera</span>
                    <select
                      value={prejoin.videoDeviceId}
                      onChange={(e) => prejoin.setVideoDeviceId(e.target.value)}
                      className="h-9 border border-[var(--rule)] bg-[var(--bg)] px-2.5 font-ui text-xs text-[var(--ink)] focus:border-[var(--rule-strong)]"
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
                    <span className="lbl text-[10px] text-[var(--ink2)]">
                      Speaker
                    </span>
                    <select
                      value={prejoin.audioOutputId}
                      onChange={(e) => prejoin.setAudioOutputId(e.target.value)}
                      className="h-9 border border-[var(--rule)] bg-[var(--bg)] px-2.5 font-ui text-xs text-[var(--ink)] focus:border-[var(--rule-strong)]"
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

              {prejoin.permissionError && (
                <div className="flex items-center justify-between gap-3 border border-[var(--rule)] bg-[var(--s2)] px-3 py-2 text-xs text-[var(--ink2)]">
                  <span>{prejoin.permissionError}</span>
                  <button
                    type="button"
                    onClick={prejoin.retryMedia}
                    className="inline-flex shrink-0 cursor-pointer items-center gap-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-2.5 py-1 text-[11px] font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
                  >
                    <RefreshCw className="h-3 w-3" />
                    <span>Retry</span>
                  </button>
                </div>
              )}
            </div>

            {/* Room info, Host check & Enter action */}
            <div className="space-y-6 lg:col-span-5">
              <div className="lbl--rule">
                <span className="lbl text-[var(--red-text)]">
                  {meeting?.status === 'active' ? 'LIVE MEETING' : 'STAGING'}
                </span>
              </div>

              <div>
                <h2 className="font-display text-[clamp(28px,3.2vw,44px)] font-semibold leading-[1.05] tracking-[-0.02em] text-[var(--ink)]">
                  {meeting?.title || `Room ${roomId}`}
                </h2>
                <div className="mt-1 font-mono text-xs text-[var(--ink2)]">
                  Room:{' '}
                  <span className="font-semibold text-[var(--ink)]">
                    {meeting?.room_name || roomId}
                  </span>
                </div>
              </div>

              {/* Identity indicator / Guest input */}
              <div className="space-y-3 border border-[var(--rule)] bg-[var(--s1)] p-4">
                {user ? (
                  <div className="text-[14px] leading-relaxed text-[var(--ink2)]">
                    Signed in as{' '}
                    <strong className="font-semibold text-[var(--ink)]">
                      {user.name}
                    </strong>
                    {isHost && (
                      <span className="ml-2 inline-flex items-center gap-1 bg-[var(--red)] px-2 py-0.5 text-[10px] font-bold tracking-wider uppercase text-white">
                        Host
                      </span>
                    )}
                  </div>
                ) : (
                  <div className="space-y-3">
                    <div className="flex items-center justify-between">
                      <span className="lbl text-xs text-[var(--ink)]">
                        Joining as Guest
                      </span>
                      <Link
                        to={`/login?redirect=/meetings/${roomId}`}
                        className="text-xs text-[var(--red-text)] hover:underline"
                      >
                        Sign In
                      </Link>
                    </div>
                    <input
                      type="text"
                      value={guestName}
                      onChange={(e) => setGuestName(e.target.value)}
                      placeholder="Your display name (e.g. Elena)"
                      className="h-10 w-full border border-[var(--rule-strong)] bg-[var(--bg)] px-3 font-ui text-sm text-[var(--ink)]"
                    />
                  </div>
                )}
              </div>

              {/* Status Notice: Waiting for Host Gating */}
              {isScheduled && !isHost && (
                <div className="flex items-start gap-3 border border-[var(--rule)] bg-[var(--s2)] p-4 text-xs text-[var(--ink2)]">
                  <Clock className="mt-0.5 h-5 w-5 shrink-0 text-[var(--red)]" />
                  <div>
                    <strong className="mb-1 block font-semibold text-[var(--ink)]">
                      Waiting for host to start
                    </strong>
                    This meeting hasn&apos;t started yet. You will be able to enter as
                    soon as the host arrives.
                  </div>
                </div>
              )}

              {/* Error Alert */}
              {errorMessage && (
                <div className="border border-[var(--red)] bg-[var(--red)]/10 p-3 text-xs text-[var(--red-text)]">
                  {errorMessage}
                </div>
              )}

              {/* Join / Start Button */}
              <div className="pt-2">
                <button
                  type="button"
                  onClick={() => handleEnterRoom({ useLastMedia: false })}
                  disabled={
                    isJoining || (isScheduled && !isHost) || (!user && !guestName.trim())
                  }
                  className={`group flex min-h-[56px] w-full cursor-pointer items-center justify-between px-6 font-ui text-[16px] font-bold text-white transition-colors duration-180 ${
                    (isScheduled && !isHost) || (!user && !guestName.trim())
                      ? 'cursor-not-allowed bg-[var(--rule-strong)] opacity-60'
                      : 'bg-[var(--red)] hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]'
                  }`}
                >
                  <span>
                    {isJoining
                      ? 'Connecting...'
                      : isHost && isScheduled
                        ? 'Start Meeting (Host)'
                        : isScheduled
                          ? 'Waiting for Host'
                          : 'Enter Room'}
                  </span>
                  <ArrowRight className="h-5 w-5 transition-transform duration-240 group-hover:translate-x-2" />
                </button>
              </div>
            </div>
          </div>
        </div>

        <div className="flex items-center justify-between border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
          <span className="lbl">Kizuna 0.1 &bull; Phase 1</span>
          <button
            type="button"
            onClick={() => navigate('/')}
            className="cursor-pointer border-0 bg-transparent text-[var(--ink2)] hover:text-[var(--ink)]"
          >
            Return to Hub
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
        serverUrl={joinCredentials.livekitUrl}
        initialMedia={joinCredentials.initialMedia}
        onMediaStateChange={handleMediaStateChange}
        onLeaveRoom={handleLeaveRoom}
        onEndMeetingForAll={handleEndMeetingForAll}
        onRoomEnded={() => {
          setJoinCredentials(null);
          setLifecycleState('ENDED');
        }}
        onRejoin={() => handleEnterRoom({ useLastMedia: true })}
        messages={messages}
        newMessage={newMessage}
        onNewMessageChange={setNewMessage}
        onSendMessage={handleSendMessage}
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
      <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
        <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
          <div className="flex items-baseline gap-3">
            <span className="font-display text-2xl font-bold text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
            <span className="lbl ml-4 text-[var(--ink2)]">Disconnected</span>
          </div>
          <ThemeToggle />
        </div>

        <div className="mx-auto my-auto w-full max-w-3xl py-12">
          <span className="lbl mb-3 block text-[var(--red-text)]">
            02 / LEFT MEETING
          </span>
          <h1 className="font-display text-[clamp(36px,4.5vw,64px)] font-semibold leading-[0.95] tracking-[-0.03em] text-[var(--ink)]">
            You left {meeting?.title || 'the meeting'}
          </h1>
          <p className="mt-4 text-[15px] text-[var(--ink2)]">
            The meeting remains active for other participants. You can rejoin with
            your previous device settings or return to the hub.
          </p>

          {errorMessage && (
            <div className="mt-6 border border-[var(--red)] bg-[var(--red)]/10 p-3 text-xs text-[var(--red-text)]">
              {errorMessage}
            </div>
          )}

          <div className="mt-8 flex flex-wrap items-center gap-3">
            <button
              type="button"
              disabled={isJoining}
              onClick={() => handleEnterRoom({ useLastMedia: true })}
              className="group inline-flex min-h-[50px] cursor-pointer items-center gap-3 bg-[var(--red)] px-6 font-ui text-sm font-bold text-white transition-colors hover:bg-[var(--red-hover)] disabled:opacity-60"
            >
              <RefreshCw
                className={`h-4 w-4 ${isJoining ? 'animate-spin' : ''}`}
              />
              <span>{isJoining ? 'Rejoining...' : 'Rejoin Meeting'}</span>
            </button>

            <button
              type="button"
              onClick={() => navigate('/')}
              className="inline-flex min-h-[50px] cursor-pointer items-center gap-3 border border-[var(--rule-strong)] bg-[var(--bg)] px-6 font-ui text-sm font-semibold text-[var(--ink)] transition-colors hover:bg-[var(--s1)]"
            >
              <span>Return to Hub</span>
              <ArrowRight className="h-4 w-4" />
            </button>
          </div>

          <div className="mt-10 border border-[var(--rule)] bg-[var(--s1)] p-6">
            <div className="mb-4 flex items-center justify-between border-b border-[var(--rule)] pb-3">
              <span className="lbl text-xs text-[var(--ink)]">
                Your Minutes Notes
              </span>
              <button
                type="button"
                onClick={handleCopyMinutes}
                className="flex cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1.5 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]"
              >
                {copiedMinutes ? (
                  <Check className="h-3.5 w-3.5 text-[var(--ok)]" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )}
                <span>{copiedMinutes ? 'Copied' : 'Copy Markdown'}</span>
              </button>
            </div>
            <pre className="whitespace-pre-wrap font-mono text-xs leading-relaxed text-[var(--ink)]">
              {minutesText}
            </pre>
          </div>
        </div>

        <div className="border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
          &copy; {new Date().getFullYear()} Kizuna
        </div>
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 4: MEETING ENDED SUMMARY
  // ----------------------------------------------------
  return (
    <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
      <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
        <div className="flex items-baseline gap-3">
          <span className="font-display text-2xl font-bold text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
          <span className="lbl ml-4 text-[var(--ink2)]">Meeting Archived</span>
        </div>
        <ThemeToggle />
      </div>

      <div className="mx-auto my-auto w-full max-w-3xl py-12">
        <span className="lbl mb-3 block text-[var(--red-text)]">
          03 / CONCLUDED
        </span>
        <h1 className="font-display text-[clamp(36px,4.5vw,64px)] font-semibold leading-[0.95] tracking-[-0.03em] text-[var(--ink)]">
          {meeting?.title || 'Meeting'} Ended
        </h1>
        <p className="mt-4 text-[15px] text-[var(--ink2)]">
          The host has concluded this meeting for all participants.
        </p>

        <div className="mt-8 border border-[var(--rule)] bg-[var(--s1)] p-6">
          <div className="mb-4 flex items-center justify-between border-b border-[var(--rule)] pb-3">
            <span className="lbl text-xs text-[var(--ink)]">
              Finalized Minutes Record
            </span>
            <button
              type="button"
              onClick={handleCopyMinutes}
              className="flex cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1.5 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]"
            >
              {copiedMinutes ? (
                <Check className="h-3.5 w-3.5 text-[var(--ok)]" />
              ) : (
                <Copy className="h-3.5 w-3.5" />
              )}
              <span>{copiedMinutes ? 'Copied' : 'Copy Markdown'}</span>
            </button>
          </div>
          <pre className="whitespace-pre-wrap font-mono text-xs leading-relaxed text-[var(--ink)]">
            {minutesText}
          </pre>
        </div>

        <div className="mt-8 flex justify-end">
          <button
            type="button"
            onClick={() => navigate('/')}
            className="group flex min-h-[50px] cursor-pointer items-center justify-between gap-4 bg-[var(--red)] px-6 font-ui text-sm font-bold text-white transition-colors hover:bg-[var(--red-hover)]"
          >
            <span>Return to Hub</span>
            <ArrowRight className="h-4 w-4 transition-transform duration-200 group-hover:translate-x-1" />
          </button>
        </div>
      </div>

      <div className="border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
        &copy; {new Date().getFullYear()} Kizuna
      </div>
    </div>
  );
}

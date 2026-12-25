import { useEffect, useRef, useState } from 'react';
import {
  useLocalParticipant,
  useMediaDeviceSelect,
  useParticipants,
} from '@livekit/components-react';
import { supportsAudioOutputSelection } from 'livekit-client';
import {
  Check,
  ChevronUp,
  FileText,
  LayoutGrid,
  LogOut,
  MessageSquare,
  Mic,
  MicOff,
  RectangleHorizontal,
  ShieldAlert,
  Users,
  Video,
  VideoOff,
  Volume2,
} from 'lucide-react';

function DevicePopover({ title, devices, activeDeviceId, onSelect, onClose }) {
  return (
    <div
      role="menu"
      aria-label={title}
      className="absolute bottom-full left-0 z-30 mb-2 w-64 border border-[var(--rule-strong)] bg-[var(--bg)]"
    >
      <div className="border-b border-[var(--rule)] px-3 py-2">
        <span className="lbl text-[10px] text-[var(--ink2)]">{title}</span>
      </div>
      <div className="max-h-52 overflow-y-auto py-1">
        {devices.length === 0 ? (
          <div className="px-3 py-2 text-xs text-[var(--ink2)]">No devices found</div>
        ) : (
          devices.map((device, idx) => {
            const isActive = device.deviceId === activeDeviceId;
            return (
              <button
                key={device.deviceId || idx}
                type="button"
                role="menuitemradio"
                aria-checked={isActive}
                onClick={() => {
                  onSelect(device.deviceId);
                  onClose();
                }}
                className={`flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors ${
                  isActive
                    ? 'bg-[var(--s1)] font-semibold text-[var(--ink)]'
                    : 'text-[var(--ink2)] hover:bg-[var(--s1)] hover:text-[var(--ink)]'
                }`}
              >
                <span className="truncate">
                  {device.label || `${title} ${idx + 1}`}
                </span>
                {isActive && (
                  <Check className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
                )}
              </button>
            );
          })
        )}
      </div>
    </div>
  );
}

function useElapsedClock(startedAt) {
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

/**
 * Unified Google Meet-style bottom dock:
 * Left: elapsed clock & peer count
 * Center: Mic/Cam/Speaker controls, Grid/Speaker layout toggle, Leave, Host End-for-All
 * Right: People, Chat, and Minutes drawer toggles
 */
export function MeetingControls({
  startedAt,
  isHost,
  layoutMode,
  onToggleLayout,
  activeDrawerTab,
  onToggleDrawerTab,
  onLeave,
  onRequestEndForAll,
  onMediaStateChange,
}) {
  const { localParticipant, isMicrophoneEnabled, isCameraEnabled } =
    useLocalParticipant();
  const participants = useParticipants();
  const elapsed = useElapsedClock(startedAt);

  const micSelect = useMediaDeviceSelect({ kind: 'audioinput' });
  const camSelect = useMediaDeviceSelect({ kind: 'videoinput' });
  const speakerSelect = useMediaDeviceSelect({ kind: 'audiooutput' });

  const [openMenu, setOpenMenu] = useState(null); // 'mic' | 'cam' | 'speaker' | null
  const [deviceError, setDeviceError] = useState('');
  const [pendingToggle, setPendingToggle] = useState(null); // 'mic' | 'cam' | null
  const controlsRef = useRef(null);

  const showSpeakerSelect =
    supportsAudioOutputSelection() && speakerSelect.devices.length > 0;

  useEffect(() => {
    if (!openMenu) return undefined;
    const handlePointerDown = (e) => {
      if (controlsRef.current && !controlsRef.current.contains(e.target)) {
        setOpenMenu(null);
      }
    };
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') setOpenMenu(null);
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [openMenu]);

  const handleToggleMic = async () => {
    setDeviceError('');
    setPendingToggle('mic');
    const next = !isMicrophoneEnabled;
    try {
      await localParticipant.setMicrophoneEnabled(next);
      onMediaStateChange?.({ micEnabled: next });
    } catch {
      setDeviceError('Could not access microphone. Check browser permissions.');
    } finally {
      setPendingToggle(null);
    }
  };

  const handleToggleCam = async () => {
    setDeviceError('');
    setPendingToggle('cam');
    const next = !isCameraEnabled;
    try {
      await localParticipant.setCameraEnabled(next);
      onMediaStateChange?.({ camEnabled: next });
    } catch {
      setDeviceError('Could not access camera. Check browser permissions.');
    } finally {
      setPendingToggle(null);
    }
  };

  const handleSelectDevice = async (setter, deviceId, label, patchKey) => {
    setDeviceError('');
    try {
      await setter(deviceId);
      onMediaStateChange?.({ [patchKey]: deviceId });
    } catch {
      setDeviceError(`Unable to switch ${label}.`);
    }
  };

  const drawerButtonClass = (tab) =>
    `relative flex h-10 cursor-pointer items-center gap-1.5 border px-3 text-xs font-semibold transition-colors ${
      activeDrawerTab === tab
        ? 'border-[var(--red)] bg-[var(--red)] text-white'
        : 'border-[var(--rule)] bg-[var(--bg)] text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)]'
    }`;

  return (
    <footer
      ref={controlsRef}
      className="shrink-0 border-t border-[var(--rule)] bg-[var(--bg)] px-3 py-2.5 md:px-6"
    >
      {deviceError && (
        <div className="mb-2 text-center text-xs text-[var(--red-text)]">
          {deviceError}
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2">
        {/* Left: Meeting timer */}
        <div className="hidden min-w-[110px] items-center gap-2 font-mono text-xs text-[var(--ink2)] lg:flex">
          <span className="text-[var(--ink)]">{elapsed}</span>
          <span>&bull;</span>
          <span>
            {participants.length} {participants.length === 1 ? 'person' : 'people'}
          </span>
        </div>

        {/* Center: Primary media, layout, and departure controls */}
        <div className="flex flex-1 flex-wrap items-center justify-center gap-2 md:gap-2.5">
          {/* Mic split control */}
          <div className="relative flex items-center">
            <button
              type="button"
              disabled={pendingToggle === 'mic'}
              onClick={handleToggleMic}
              className={`flex h-10 w-10 cursor-pointer items-center justify-center border border-[var(--rule-strong)] transition-colors disabled:opacity-60 ${
                isMicrophoneEnabled
                  ? 'bg-[var(--bg)] text-[var(--ink)] hover:bg-[var(--s1)]'
                  : 'bg-[var(--red)] text-white hover:bg-[var(--red-hover)]'
              }`}
              title={isMicrophoneEnabled ? 'Mute microphone' : 'Unmute microphone'}
              aria-label={isMicrophoneEnabled ? 'Mute microphone' : 'Unmute microphone'}
            >
              {isMicrophoneEnabled ? (
                <Mic className="h-4 w-4" />
              ) : (
                <MicOff className="h-4 w-4" />
              )}
            </button>
            <button
              type="button"
              onClick={() => setOpenMenu((m) => (m === 'mic' ? null : 'mic'))}
              className="flex h-10 w-6 cursor-pointer items-center justify-center border border-l-0 border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)]"
              title="Select microphone"
              aria-label="Select microphone"
              aria-expanded={openMenu === 'mic'}
            >
              <ChevronUp className="h-3.5 w-3.5" />
            </button>
            {openMenu === 'mic' && (
              <DevicePopover
                title="Microphone"
                devices={micSelect.devices}
                activeDeviceId={micSelect.activeDeviceId}
                onSelect={(id) =>
                  handleSelectDevice(
                    micSelect.setActiveMediaDevice,
                    id,
                    'microphone',
                    'audioDeviceId'
                  )
                }
                onClose={() => setOpenMenu(null)}
              />
            )}
          </div>

          {/* Camera split control */}
          <div className="relative flex items-center">
            <button
              type="button"
              disabled={pendingToggle === 'cam'}
              onClick={handleToggleCam}
              className={`flex h-10 w-10 cursor-pointer items-center justify-center border border-[var(--rule-strong)] transition-colors disabled:opacity-60 ${
                isCameraEnabled
                  ? 'bg-[var(--bg)] text-[var(--ink)] hover:bg-[var(--s1)]'
                  : 'bg-[var(--red)] text-white hover:bg-[var(--red-hover)]'
              }`}
              title={isCameraEnabled ? 'Turn camera off' : 'Turn camera on'}
              aria-label={isCameraEnabled ? 'Turn camera off' : 'Turn camera on'}
            >
              {isCameraEnabled ? (
                <Video className="h-4 w-4" />
              ) : (
                <VideoOff className="h-4 w-4" />
              )}
            </button>
            <button
              type="button"
              onClick={() => setOpenMenu((m) => (m === 'cam' ? null : 'cam'))}
              className="flex h-10 w-6 cursor-pointer items-center justify-center border border-l-0 border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)]"
              title="Select camera"
              aria-label="Select camera"
              aria-expanded={openMenu === 'cam'}
            >
              <ChevronUp className="h-3.5 w-3.5" />
            </button>
            {openMenu === 'cam' && (
              <DevicePopover
                title="Camera"
                devices={camSelect.devices}
                activeDeviceId={camSelect.activeDeviceId}
                onSelect={(id) =>
                  handleSelectDevice(
                    camSelect.setActiveMediaDevice,
                    id,
                    'camera',
                    'videoDeviceId'
                  )
                }
                onClose={() => setOpenMenu(null)}
              />
            )}
          </div>

          {/* Speaker selector (only where setSinkId is supported) */}
          {showSpeakerSelect && (
            <div className="relative flex items-center">
              <button
                type="button"
                onClick={() =>
                  setOpenMenu((m) => (m === 'speaker' ? null : 'speaker'))
                }
                className="flex h-10 cursor-pointer items-center gap-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-2.5 text-xs text-[var(--ink)] transition-colors hover:bg-[var(--s1)]"
                title="Select speaker"
                aria-label="Select speaker"
                aria-expanded={openMenu === 'speaker'}
              >
                <Volume2 className="h-4 w-4" />
                <ChevronUp className="h-3.5 w-3.5 text-[var(--ink2)]" />
              </button>
              {openMenu === 'speaker' && (
                <DevicePopover
                  title="Speaker"
                  devices={speakerSelect.devices}
                  activeDeviceId={speakerSelect.activeDeviceId}
                  onSelect={(id) =>
                    handleSelectDevice(
                      speakerSelect.setActiveMediaDevice,
                      id,
                      'speaker',
                      'audioOutputId'
                    )
                  }
                  onClose={() => setOpenMenu(null)}
                />
              )}
            </div>
          )}

          {/* Layout mode toggle (Grid <-> Speaker Spotlight) */}
          <button
            type="button"
            onClick={onToggleLayout}
            className="flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 text-xs font-semibold text-[var(--ink)] transition-colors hover:bg-[var(--s1)]"
            title={
              layoutMode === 'grid'
                ? 'Switch to active-speaker layout'
                : 'Switch to participant grid'
            }
          >
            {layoutMode === 'grid' ? (
              <>
                <RectangleHorizontal className="h-4 w-4" />
                <span className="hidden sm:inline">Speaker</span>
              </>
            ) : (
              <>
                <LayoutGrid className="h-4 w-4" />
                <span className="hidden sm:inline">Grid</span>
              </>
            )}
          </button>

          <div className="mx-0.5 hidden h-6 w-[1px] bg-[var(--rule)] sm:block" />

          {/* Leave meeting */}
          <button
            type="button"
            onClick={onLeave}
            className="flex h-10 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-[var(--s1)] px-3.5 text-xs font-semibold text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
            title="Leave meeting"
          >
            <LogOut className="h-4 w-4 text-[var(--ink2)]" />
            <span>Leave</span>
          </button>

          {/* Host only: End meeting for all */}
          {isHost && (
            <button
              type="button"
              onClick={onRequestEndForAll}
              className="flex h-10 cursor-pointer items-center gap-1.5 bg-[var(--red)] px-3.5 text-xs font-bold text-white transition-colors hover:bg-[var(--red-hover)]"
              title="End meeting for all participants"
            >
              <ShieldAlert className="h-4 w-4" />
              <span className="hidden sm:inline">End for All</span>
            </button>
          )}
        </div>

        {/* Right: Side drawer toggles */}
        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => onToggleDrawerTab('people')}
            className={drawerButtonClass('people')}
            title="Participants"
            aria-label="Toggle participants panel"
            aria-pressed={activeDrawerTab === 'people'}
          >
            <Users className="h-4 w-4" />
            <span className="font-mono text-[11px]">{participants.length}</span>
          </button>

          <button
            type="button"
            onClick={() => onToggleDrawerTab('chat')}
            className={drawerButtonClass('chat')}
            title="Chat"
            aria-label="Toggle chat panel"
            aria-pressed={activeDrawerTab === 'chat'}
          >
            <MessageSquare className="h-4 w-4" />
            <span className="hidden xl:inline">Chat</span>
          </button>

          <button
            type="button"
            onClick={() => onToggleDrawerTab('minutes')}
            className={drawerButtonClass('minutes')}
            title="Minutes"
            aria-label="Toggle minutes panel"
            aria-pressed={activeDrawerTab === 'minutes'}
          >
            <FileText className="h-4 w-4" />
            <span className="hidden xl:inline">Minutes</span>
          </button>
        </div>
      </div>
    </footer>
  );
}

import { useEffect, useRef, useState } from 'react';
import {
  useLocalParticipant,
  useMediaDeviceSelect,
  useParticipants,
} from '@livekit/components-react';
import {
  ScreenSharePresets,
  Track,
  supportsAudioOutputSelection,
} from 'livekit-client';
import { AnimatedCheck } from '@/components/ui/enso-loader';
import { useMagneticListHover, usePresence, useQuickMeter } from '@/lib/use-motion';
import {
  Check,
  ChevronUp,
  Copy,
  FileText,
  Headphones,
  LayoutGrid,
  LogOut,
  MessageSquare,
  Mic,
  MicOff,
  MonitorOff,
  MonitorUp,
  MoreHorizontal,
  PanelRight,
  PhoneOff,
  PictureInPicture2,
  Square,
  Users,
  Video,
  VideoOff,
  Volume2,
  X,
} from 'lucide-react';
import { canBrowserShareScreen, classifyScreenShareError } from './stage-layout';
import { usePipControls } from './use-pip-controls';
import {
  DEFAULT_MIC_SETTINGS,
  KizunaMicProcessor,
  formatThresholdDb,
  loadMicSettings,
  saveMicSettings,
} from './mic-processor';

const SCREEN_SHARE_CAPTURE_OPTIONS = {
  audio: true,
  systemAudio: 'include',
  selfBrowserSurface: 'exclude',
  surfaceSwitching: 'include',
  contentHint: 'detail',
  resolution: ScreenSharePresets.h1080fps30.resolution,
};

// L1T3 opts screen shares into VP9 RID simulcast (3 temporal layers + h720fps5 low-bandwidth layer)
// while preserving contentHint: 'detail' and keeping cameras on default L3T3_KEY SVC.
const SCREEN_SHARE_PUBLISH_OPTIONS = {
  scalabilityMode: 'L1T3',
};

function MicSettingsPopover({
  open,
  devices,
  activeDeviceId,
  onSelect,
  settings,
  onChangeSettings,
  meter,
  isMicEnabled,
  isTesting,
  onToggleTest,
  onClose,
}) {
  const listHover = useMagneticListHover({ duration: 0.15 });
  const { isMounted, panelRef } = usePresence(open, {
    preset: 'popoverUp',
    onExited: listHover.hide,
  });
  const meterBarRef = useRef(null);
  useQuickMeter(meterBarRef, isMicEnabled ? meter.level / 100 : 0);

  if (!isMounted) return null;

  const isModified =
    settings.volume !== DEFAULT_MIC_SETTINGS.volume ||
    settings.threshold !== DEFAULT_MIC_SETTINGS.threshold;

  return (
    <div
      ref={panelRef}
      role="dialog"
      aria-label="Microphone settings"
      className="absolute bottom-full left-0 z-30 mb-2 w-72 origin-bottom-left border border-[var(--rule-strong)] bg-[var(--bg)] shadow-lg"
    >
      <div className="border-b border-[var(--rule)] px-3 py-2">
        <span className="text-xs font-medium text-[var(--ink2)]">Microphone</span>
      </div>

      <div className="max-h-36 overflow-y-auto py-1">
        {devices.length === 0 ? (
          <div className="px-3 py-2 text-xs text-[var(--ink2)]">No devices found</div>
        ) : (
          <div onPointerLeave={listHover.hide} className="relative">
            <div
              ref={listHover.highlightRef}
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 top-0 z-0 bg-[var(--s1)] opacity-0"
            />
            {devices.map((device, idx) => {
              const isActive = device.deviceId === activeDeviceId;
              return (
                <button
                  key={device.deviceId || idx}
                  type="button"
                  role="menuitemradio"
                  aria-checked={isActive}
                  onPointerEnter={(e) => listHover.moveToRow(e.currentTarget)}
                  onClick={() => {
                    onSelect(device.deviceId);
                    onClose();
                  }}
                  className={`relative z-10 flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors ${
                    isActive
                      ? 'bg-[var(--s1)] font-semibold text-[var(--ink)]'
                      : 'text-[var(--ink2)] hover:text-[var(--ink)]'
                  }`}
                >
                  <span className="truncate">
                    {device.label || `Microphone ${idx + 1}`}
                  </span>
                  {isActive && (
                    <Check className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
                  )}
                </button>
              );
            })}
          </div>
        )}
      </div>

      <div className="space-y-4 border-t border-[var(--rule)] px-3.5 py-3.5">
        {/* Input volume (0–200% gain with 100% center mark) */}
        <div className="space-y-2">
          <div className="flex items-center justify-between text-xs">
            <label htmlFor="mic-volume-slider" className="font-medium text-[var(--ink)]">
              Input volume
            </label>
            <span className="tabular-nums text-[var(--ink2)]">
              {settings.volume}%
            </span>
          </div>
          <div className="relative flex h-4 items-center">
            <span
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-1/2 h-2.5 w-px -translate-x-1/2 -translate-y-1/2 bg-[var(--rule-strong)]"
            />
            <input
              id="mic-volume-slider"
              type="range"
              min={0}
              max={200}
              step={5}
              value={settings.volume}
              onChange={(e) =>
                onChangeSettings({ ...settings, volume: Number(e.target.value) })
              }
              className="kizuna-slider relative z-10 h-4 w-full"
            />
          </div>
        </div>

        {/* Input sensitivity (integrated live dBFS meter + draggable scarlet gate bar) */}
        <div className="space-y-2">
          <div className="flex items-center justify-between text-xs">
            <label htmlFor="mic-threshold-slider" className="font-medium text-[var(--ink)]">
              Input sensitivity
            </label>
            <span className="tabular-nums text-[var(--ink2)]">
              {formatThresholdDb(settings.threshold)}
            </span>
          </div>

          <div className="relative h-6 w-full overflow-hidden border border-[var(--rule)] bg-[var(--s1)]">
            {/* Gated-out zone tint to the left of the threshold */}
            {settings.threshold > 0 && (
              <div
                aria-hidden="true"
                className="pointer-events-none absolute inset-y-0 left-0 bg-[var(--bg)]/55"
                style={{ width: `${settings.threshold}%` }}
              />
            )}

            {/* Live smoothed dBFS input fill (GPU-composited scaleX via quickTo) */}
            <div
              ref={meterBarRef}
              aria-hidden="true"
              className={`pointer-events-none absolute inset-0 origin-left transition-colors duration-75 ${
                isMicEnabled && meter.gateOpen
                  ? 'bg-[var(--ok)]/80'
                  : 'bg-[var(--ink2)]/35'
              }`}
            />

            {/* Draggable scarlet gate thumb directly overlaid on the live meter */}
            <input
              id="mic-threshold-slider"
              type="range"
              min={0}
              max={90}
              step={1}
              value={settings.threshold}
              onChange={(e) =>
                onChangeSettings({ ...settings, threshold: Number(e.target.value) })
              }
              aria-label="Input sensitivity noise gate threshold"
              className="kizuna-gate-slider absolute inset-0 z-10 h-full w-full"
            />
          </div>

          <p className="text-[11px] leading-snug text-[var(--ink2)]">
            {settings.threshold === 0
              ? 'Drag right to filter out background noise.'
              : 'Sounds left of the red bar stay muted.'}
          </p>
        </div>

        {/* Mic loopback test + reset */}
        <div className="flex items-center justify-between gap-2 pt-0.5">
          <button
            type="button"
            disabled={!isMicEnabled}
            onClick={onToggleTest}
            className={`btn-hanko flex h-8 flex-1 cursor-pointer items-center justify-center gap-1.5 border px-2.5 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-45 ${
              isTesting
                ? 'border-[var(--red)] bg-[var(--red)] text-white hover:bg-[var(--red-hover)]'
                : 'border-[var(--rule-strong)] bg-transparent text-[var(--ink)] hover:bg-[var(--s1)]'
            }`}
          >
            <Headphones className="h-3.5 w-3.5" />
            <span>{isTesting ? 'Stop test' : 'Test mic'}</span>
          </button>

          {isModified && (
            <button
              type="button"
              onClick={() => onChangeSettings({ ...DEFAULT_MIC_SETTINGS })}
              className="h-8 cursor-pointer px-2 text-xs text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
            >
              Reset
            </button>
          )}
        </div>

        {isTesting && (
          <p className="text-[11px] text-[var(--ink2)]">
            Playing back processed mic. Use headphones to avoid echo.
          </p>
        )}
        {!isMicEnabled && (
          <p className="text-[11px] text-[var(--ink2)]">
            Unmute your mic to preview level and playback.
          </p>
        )}
      </div>
    </div>
  );
}

function DevicePopover({ open, title, devices, activeDeviceId, onSelect, onClose }) {
  const listHover = useMagneticListHover({ duration: 0.15 });
  const { isMounted, panelRef } = usePresence(open, {
    preset: 'popoverUp',
    onExited: listHover.hide,
  });
  if (!isMounted) return null;

  return (
    <div
      ref={panelRef}
      role="menu"
      aria-label={title}
      className="absolute bottom-full left-0 z-30 mb-2 w-64 origin-bottom-left border border-[var(--rule)] bg-[var(--bg)] shadow-lg"
    >
      <div className="border-b border-[var(--rule)] px-3 py-2">
        <span className="text-xs font-medium text-[var(--ink2)]">{title}</span>
      </div>
      <div className="max-h-52 overflow-y-auto py-1">
        {devices.length === 0 ? (
          <div className="px-3 py-2 text-xs text-[var(--ink2)]">No devices found</div>
        ) : (
          <div onPointerLeave={listHover.hide} className="relative">
            <div
              ref={listHover.highlightRef}
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 top-0 z-0 bg-[var(--s1)] opacity-0"
            />
            {devices.map((device, idx) => {
              const isActive = device.deviceId === activeDeviceId;
              return (
                <button
                  key={device.deviceId || idx}
                  type="button"
                  role="menuitemradio"
                  aria-checked={isActive}
                  onPointerEnter={(e) => listHover.moveToRow(e.currentTarget)}
                  onClick={() => {
                    onSelect(device.deviceId);
                    onClose();
                  }}
                  className={`relative z-10 flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors ${
                    isActive
                      ? 'bg-[var(--s1)] font-semibold text-[var(--ink)]'
                      : 'text-[var(--ink2)] hover:text-[var(--ink)]'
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
            })}
          </div>
        )}
      </div>
    </div>
  );
}

function LeaveConfirmPopover({ open, isLastParticipant = false, onCancel, onConfirm }) {
  const stayBtnRef = useRef(null);
  const { isMounted, panelRef } = usePresence(open, { preset: 'popoverUp' });

  useEffect(() => {
    if (open && isMounted) {
      stayBtnRef.current?.focus();
    }
  }, [open, isMounted]);

  if (!isMounted) return null;

  return (
    <div
      ref={panelRef}
      role="dialog"
      aria-label="Confirm leaving meeting"
      className="absolute right-0 bottom-full z-30 mb-2 w-56 origin-bottom-right border border-[var(--rule-strong)] bg-[var(--bg)] p-3 shadow-lg"
    >
      <p className="text-xs font-medium text-[var(--ink)]">
        {isLastParticipant ? 'Leave and end this meeting?' : 'Leave this meeting?'}
      </p>
      <div className="mt-2.5 flex items-center justify-end gap-1.5">
        <button
          ref={stayBtnRef}
          type="button"
          onClick={onCancel}
          className="h-8 cursor-pointer border border-[var(--rule)] px-2.5 text-xs font-medium text-[var(--ink2)] transition-colors hover:border-[var(--rule-strong)] hover:text-[var(--ink)]"
        >
          Stay
        </button>
        <button
          type="button"
          onClick={onConfirm}
          className="btn-hanko h-8 cursor-pointer bg-[var(--red)] px-3 text-xs font-semibold text-white transition-colors hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
        >
          {isLastParticipant ? 'Leave & end' : 'Leave'}
        </button>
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
 * Responsive bottom meeting dock:
 * - Mobile (<md): clean 5-button thumb dock (Mic, Cam, Panel, More bottom sheet, Leave)
 * - Desktop (md+): full dock with elapsed timer, split device menus, layout toggle, Leave, Host End, People/Chat/Notes
 */
export function MeetingControls({
  startedAt,
  isHost,
  canShareScreen = true,
  hasActiveShare = false,
  showNotesButton = true,
  unreadChatCount = 0,
  pendingJoinCount = 0,
  layoutMode = 'grid',
  onLayoutModeChange,
  activeDrawerTab,
  onToggleDrawerTab,
  onCopyLink,
  copiedLink,
  onLeave,
  onRequestEndForAll,
  onMediaStateChange,
}) {
  const {
    localParticipant,
    isMicrophoneEnabled,
    isCameraEnabled,
    isScreenShareEnabled,
  } = useLocalParticipant();
  const participants = useParticipants();
  const elapsed = useElapsedClock(startedAt);

  const micSelect = useMediaDeviceSelect({ kind: 'audioinput' });
  const camSelect = useMediaDeviceSelect({ kind: 'videoinput' });
  const speakerSelect = useMediaDeviceSelect({ kind: 'audiooutput' });

  const [openMenu, setOpenMenu] = useState(null); // 'mic' | 'cam' | 'speaker' | 'layout' | 'leave-mobile' | 'leave-desktop' | null
  const [showMoreSheet, setShowMoreSheet] = useState(false);
  const [deviceError, setDeviceError] = useState('');
  const [pendingToggle, setPendingToggle] = useState(null); // 'mic' | 'cam' | 'screen' | null
  const [micSettings, setMicSettings] = useState(() => loadMicSettings());
  const [isMicTesting, setIsMicTesting] = useState(false);
  const [micMeter, setMicMeter] = useState({ level: 0, gateOpen: true });
  const controlsRef = useRef(null);
  const processorRef = useRef(null);
  const attachedTrackRef = useRef(null);
  const layoutHover = useMagneticListHover({ duration: 0.15 });
  const { isMounted: isLayoutMenuMounted, panelRef: layoutMenuRef } = usePresence(
    openMenu === 'layout',
    { preset: 'popoverUp', onExited: layoutHover.hide }
  );
  const {
    isMounted: isMoreSheetMounted,
    backdropRef: moreSheetBackdropRef,
    panelRef: moreSheetPanelRef,
  } = usePresence(showMoreSheet, { preset: 'sheet' });

  const showSpeakerSelect =
    supportsAudioOutputSelection() && speakerSelect.devices.length > 0;
  const screenShareSupported = canBrowserShareScreen();
  const screenShareAllowed = isHost || canShareScreen;

  // If host disables participant screen sharing mid-meeting, immediately stop active non-host share
  useEffect(() => {
    if (!screenShareAllowed && isScreenShareEnabled) {
      localParticipant.setScreenShareEnabled(false).catch(() => {});
    }
  }, [screenShareAllowed, isScreenShareEnabled, localParticipant]);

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

  useEffect(() => {
    if (!showMoreSheet) return undefined;
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') setShowMoreSheet(false);
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [showMoreSheet]);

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

  const handleToggleScreenShare = async () => {
    if (!screenShareSupported) return;
    if (!isScreenShareEnabled && !screenShareAllowed) {
      setDeviceError('Screen sharing is restricted by the host.');
      return;
    }

    setDeviceError('');
    setPendingToggle('screen');
    const next = !isScreenShareEnabled;
    try {
      await localParticipant.setScreenShareEnabled(
        next,
        next ? SCREEN_SHARE_CAPTURE_OPTIONS : undefined,
        next ? SCREEN_SHARE_PUBLISH_OPTIONS : undefined
      );
    } catch (err) {
      const msg = classifyScreenShareError(err);
      if (msg) setDeviceError(msg);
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

  const handleUpdateMicSettings = (next) => {
    setMicSettings(next);
    saveMicSettings(next);
  };

  // Auto-stop mic playback test if the mic popover closes or mic is muted.
  useEffect(() => {
    if ((openMenu !== 'mic' || !isMicrophoneEnabled) && isMicTesting) {
      setIsMicTesting(false);
    }
  }, [openMenu, isMicrophoneEnabled, isMicTesting]);

  // Attach/detach KizunaMicProcessor on the live local mic track when volume/gate/menu requires it.
  const micTrack =
    isMicrophoneEnabled
      ? localParticipant.getTrackPublication(Track.Source.Microphone)?.track || null
      : null;

  const needsMicProcessor =
    Boolean(micTrack) &&
    (openMenu === 'mic' ||
      micSettings.volume !== DEFAULT_MIC_SETTINGS.volume ||
      micSettings.threshold > 0);

  useEffect(() => {
    if (!needsMicProcessor || !micTrack) {
      const prevTrack = attachedTrackRef.current;
      if (prevTrack && typeof prevTrack.stopProcessor === 'function') {
        prevTrack.stopProcessor().catch(() => {});
      }
      attachedTrackRef.current = null;
      if (processorRef.current) {
        processorRef.current.setMonitoring(false);
        processorRef.current.setMeterListener(null);
        processorRef.current.destroy().catch(() => {});
        processorRef.current = null;
      }
      setMicMeter({ level: 0, gateOpen: true });
      return undefined;
    }

    if (attachedTrackRef.current === micTrack && processorRef.current) {
      return undefined;
    }

    let cancelled = false;
    const processor = new KizunaMicProcessor(micSettings);
    processorRef.current = processor;
    attachedTrackRef.current = micTrack;

    if (typeof micTrack.setProcessor === 'function') {
      micTrack.setProcessor(processor).catch(() => {
        if (!cancelled) {
          attachedTrackRef.current = null;
        }
      });
    }

    return () => {
      cancelled = true;
    };
  }, [needsMicProcessor, micTrack]); // eslint-disable-line react-hooks/exhaustive-deps

  // Push live slider + loopback changes to active processor without restarting the track.
  useEffect(() => {
    if (!processorRef.current) return;
    processorRef.current.setSettings(micSettings);
    processorRef.current.setMonitoring(isMicTesting && openMenu === 'mic' && isMicrophoneEnabled);
    processorRef.current.setMeterListener(
      openMenu === 'mic'
        ? (level, gateOpen) => setMicMeter({ level, gateOpen })
        : null
    );
  }, [micSettings, isMicTesting, openMenu, isMicrophoneEnabled, needsMicProcessor]);

  // Clean up processor on unmount.
  useEffect(() => {
    return () => {
      const prevTrack = attachedTrackRef.current;
      if (prevTrack && typeof prevTrack.stopProcessor === 'function') {
        prevTrack.stopProcessor().catch(() => {});
      }
      processorRef.current?.destroy().catch(() => {});
      processorRef.current = null;
      attachedTrackRef.current = null;
    };
  }, []);

  const { isPipSupported, isPipOpen, togglePip, pipPortal } = usePipControls({
    isMicrophoneEnabled,
    isCameraEnabled,
    isScreenShareEnabled,
    showScreenShare: screenShareSupported && (screenShareAllowed || isScreenShareEnabled),
    pendingToggle,
    onToggleMic: handleToggleMic,
    onToggleCam: handleToggleCam,
    onToggleScreenShare: handleToggleScreenShare,
  });

  const drawerButtonClass = (tab) =>
    `relative flex h-10 cursor-pointer items-center gap-1.5 px-3 text-xs font-medium transition-colors ${
      activeDrawerTab === tab
        ? 'bg-[var(--s1)] text-[var(--ink)] after:absolute after:right-0 after:bottom-0 after:left-0 after:h-[2px] after:bg-[var(--red)]'
        : 'bg-transparent text-[var(--ink2)] hover:bg-[var(--s1)] hover:text-[var(--ink)]'
    }`;

  const mutedSurfaceClass =
    'bg-[color-mix(in_srgb,var(--red)_14%,var(--s1))] text-[var(--red-text)] hover:bg-[color-mix(in_srgb,var(--red)_22%,var(--s1))]';

  return (
    <>
      <footer
        ref={controlsRef}
        className="shrink-0 border-t border-[var(--rule)] bg-[var(--bg)] px-3 pt-2.5 pb-[max(0.625rem,env(safe-area-inset-bottom))] md:px-6"
      >
        {deviceError && (
          <div className="mb-2 text-center text-xs text-[var(--red-text)]">
            {deviceError}
          </div>
        )}

        {/* MOBILE (<md): Clean 5-button thumb dock */}
        <div className="mx-auto flex max-w-md items-center justify-between gap-2 md:hidden">
          <button
            type="button"
            disabled={pendingToggle === 'mic'}
            onClick={handleToggleMic}
            className={`flex h-12 w-12 cursor-pointer items-center justify-center transition-colors disabled:opacity-60 ${
              isMicrophoneEnabled
                ? 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                : mutedSurfaceClass
            }`}
            aria-label={isMicrophoneEnabled ? 'Mute microphone' : 'Unmute microphone'}
          >
            {isMicrophoneEnabled ? (
              <Mic className="h-5 w-5" />
            ) : (
              <MicOff className="h-5 w-5" />
            )}
          </button>

          <button
            type="button"
            disabled={pendingToggle === 'cam'}
            onClick={handleToggleCam}
            className={`flex h-12 w-12 cursor-pointer items-center justify-center transition-colors disabled:opacity-60 ${
              isCameraEnabled
                ? 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                : mutedSurfaceClass
            }`}
            aria-label={isCameraEnabled ? 'Turn camera off' : 'Turn camera on'}
          >
            {isCameraEnabled ? (
              <Video className="h-5 w-5" />
            ) : (
              <VideoOff className="h-5 w-5" />
            )}
          </button>

          <button
            type="button"
            onClick={() =>
              onToggleDrawerTab(
                activeDrawerTab ||
                  (pendingJoinCount > 0
                    ? 'people'
                    : unreadChatCount > 0
                      ? 'chat'
                      : 'people')
              )
            }
            className={`relative flex h-12 min-w-[56px] cursor-pointer items-center justify-center gap-1.5 px-3 text-xs font-medium transition-colors ${
              activeDrawerTab
                ? 'bg-[var(--s2)] text-[var(--ink)] after:absolute after:right-0 after:bottom-0 after:left-0 after:h-[2px] after:bg-[var(--red)]'
                : 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
            }`}
            aria-label="Open participants, chat, and notes"
            aria-pressed={Boolean(activeDrawerTab)}
          >
            <Users className="h-5 w-5" />
            <span className="tabular-nums">{participants.length}</span>
            {pendingJoinCount > 0 && activeDrawerTab !== 'people' ? (
              <span
                aria-label={`${pendingJoinCount} waiting to join`}
                className="absolute -top-1.5 -right-1.5 bg-[var(--red)] px-1 text-[10px] font-bold tabular-nums text-white"
              >
                {pendingJoinCount}
              </span>
            ) : unreadChatCount > 0 && activeDrawerTab !== 'chat' ? (
              <span
                aria-label={`${unreadChatCount} unread chat messages`}
                className="absolute -top-1.5 -right-1.5 bg-[var(--red)] px-1 text-[10px] font-bold tabular-nums text-white"
              >
                {unreadChatCount > 99 ? '99+' : unreadChatCount}
              </span>
            ) : null}
          </button>

          <button
            type="button"
            onClick={() => setShowMoreSheet(true)}
            className="flex h-12 w-12 cursor-pointer items-center justify-center bg-[var(--s1)] text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
            aria-label="More meeting options"
            aria-expanded={showMoreSheet}
          >
            <MoreHorizontal className="h-5 w-5" />
          </button>

          <div className="relative flex items-center">
            <button
              type="button"
              onClick={() =>
                setOpenMenu((m) => (m === 'leave-mobile' ? null : 'leave-mobile'))
              }
              className="btn-hanko flex h-12 cursor-pointer items-center justify-center gap-1.5 bg-[var(--red)] px-4 text-xs font-semibold text-white transition-colors hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
              aria-label="Leave meeting"
              aria-expanded={openMenu === 'leave-mobile'}
              aria-haspopup="dialog"
            >
              <LogOut className="h-4 w-4" />
              <span>Leave</span>
            </button>
            <LeaveConfirmPopover
              open={openMenu === 'leave-mobile'}
              isLastParticipant={participants.length <= 1}
              onCancel={() => setOpenMenu(null)}
              onConfirm={() => {
                setOpenMenu(null);
                onLeave();
              }}
            />
          </div>
        </div>

        {/* DESKTOP (md+): Full dock */}
        <div className="hidden items-center justify-between gap-4 md:flex">
          {/* Left: Meeting timer */}
          <div className="hidden min-w-[64px] items-center text-xs tabular-nums text-[var(--ink)] lg:flex">
            <span>{elapsed}</span>
          </div>

          {/* Center: Primary media, layout, and departure controls */}
          <div className="flex flex-1 flex-wrap items-center justify-center gap-2">
            {/* Mic split control */}
            <div className="relative flex items-center">
              <button
                type="button"
                disabled={pendingToggle === 'mic'}
                onClick={handleToggleMic}
                className={`flex h-10 w-10 cursor-pointer items-center justify-center transition-colors disabled:opacity-60 ${
                  isMicrophoneEnabled
                    ? 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                    : mutedSurfaceClass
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
                className={`flex h-10 w-6 cursor-pointer items-center justify-center border-l border-[var(--rule)] transition-colors ${
                  isMicrophoneEnabled
                    ? 'bg-[var(--s1)] text-[var(--ink2)] hover:bg-[var(--s2)] hover:text-[var(--ink)]'
                    : `${mutedSurfaceClass} opacity-90 hover:opacity-100`
                }`}
                title="Select microphone"
                aria-label="Select microphone"
                aria-expanded={openMenu === 'mic'}
              >
                <ChevronUp className="h-3.5 w-3.5" />
              </button>
              <MicSettingsPopover
                open={openMenu === 'mic'}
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
                settings={micSettings}
                onChangeSettings={handleUpdateMicSettings}
                meter={micMeter}
                isMicEnabled={isMicrophoneEnabled}
                isTesting={isMicTesting}
                onToggleTest={() => setIsMicTesting((v) => !v)}
                onClose={() => setOpenMenu(null)}
              />
            </div>

            {/* Camera split control */}
            <div className="relative flex items-center">
              <button
                type="button"
                disabled={pendingToggle === 'cam'}
                onClick={handleToggleCam}
                className={`flex h-10 w-10 cursor-pointer items-center justify-center transition-colors disabled:opacity-60 ${
                  isCameraEnabled
                    ? 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                    : mutedSurfaceClass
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
                className={`flex h-10 w-6 cursor-pointer items-center justify-center border-l border-[var(--rule)] transition-colors ${
                  isCameraEnabled
                    ? 'bg-[var(--s1)] text-[var(--ink2)] hover:bg-[var(--s2)] hover:text-[var(--ink)]'
                    : `${mutedSurfaceClass} opacity-90 hover:opacity-100`
                }`}
                title="Select camera"
                aria-label="Select camera"
                aria-expanded={openMenu === 'cam'}
              >
                <ChevronUp className="h-3.5 w-3.5" />
              </button>
              <DevicePopover
                open={openMenu === 'cam'}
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
            </div>

            {/* Screen Share button directly next to Camera (hidden on unsupported browsers) */}
            {screenShareSupported && (
              <button
                type="button"
                disabled={
                  pendingToggle === 'screen' ||
                  (!isScreenShareEnabled && !screenShareAllowed)
                }
                onClick={handleToggleScreenShare}
                className={`flex h-10 cursor-pointer items-center gap-1.5 px-3 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
                  isScreenShareEnabled
                    ? mutedSurfaceClass
                    : 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                }`}
                title={
                  !isScreenShareEnabled && !screenShareAllowed
                    ? 'Host disabled participant screen sharing'
                    : isScreenShareEnabled
                      ? 'Stop sharing screen'
                      : 'Share screen'
                }
                aria-label={
                  isScreenShareEnabled ? 'Stop sharing screen' : 'Share screen'
                }
                aria-pressed={isScreenShareEnabled}
              >
                {isScreenShareEnabled ? (
                  <>
                    <MonitorOff className="h-4 w-4" />
                    <span>Stop</span>
                  </>
                ) : (
                  <>
                    <MonitorUp className="h-4 w-4 text-[var(--ink2)]" />
                    <span>Share</span>
                  </>
                )}
              </button>
            )}

            {/* Speaker selector */}
            {showSpeakerSelect && (
              <div className="relative flex items-center">
                <button
                  type="button"
                  onClick={() =>
                    setOpenMenu((m) => (m === 'speaker' ? null : 'speaker'))
                  }
                  className="flex h-10 cursor-pointer items-center gap-1 bg-[var(--s1)] px-2.5 text-xs text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
                  title="Select speaker"
                  aria-label="Select speaker"
                  aria-expanded={openMenu === 'speaker'}
                >
                  <Volume2 className="h-4 w-4 text-[var(--ink2)]" />
                  <ChevronUp className="h-3.5 w-3.5 text-[var(--ink2)]" />
                </button>
                <DevicePopover
                  open={openMenu === 'speaker'}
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
              </div>
            )}

            {/* Unified Layout switcher (always in the dock, including during screen share) */}
            <div className="relative flex items-center">
              <button
                type="button"
                onClick={() =>
                  setOpenMenu((m) => (m === 'layout' ? null : 'layout'))
                }
                className="flex h-10 cursor-pointer items-center gap-1.5 bg-[var(--s1)] px-3 text-xs font-medium text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
                title="Change stage layout"
                aria-label="Change stage layout"
                aria-expanded={openMenu === 'layout'}
              >
                {layoutMode === 'grid' ? (
                  <LayoutGrid className="h-4 w-4 text-[var(--ink2)]" />
                ) : layoutMode === 'focus' ? (
                  <Square className="h-4 w-4 text-[var(--ink2)]" />
                ) : (
                  <PanelRight className="h-4 w-4 text-[var(--ink2)]" />
                )}
                <span>
                  {layoutMode === 'grid'
                    ? 'Grid'
                    : layoutMode === 'focus'
                      ? 'Spotlight'
                      : 'Sidebar'}
                </span>
                <ChevronUp className="h-3.5 w-3.5 text-[var(--ink2)]" />
              </button>

              {isLayoutMenuMounted && (
                <div
                  ref={layoutMenuRef}
                  role="menu"
                  aria-label="Stage layout"
                  className="absolute bottom-full left-0 z-30 mb-2 w-56 origin-bottom-left border border-[var(--rule)] bg-[var(--bg)] shadow-lg"
                >
                  <div className="border-b border-[var(--rule)] px-3 py-2">
                    <span className="text-xs font-medium text-[var(--ink2)]">
                      Layout
                    </span>
                  </div>
                  <div className="py-1">
                    <div onPointerLeave={layoutHover.hide} className="relative">
                      <div
                        ref={layoutHover.highlightRef}
                        aria-hidden="true"
                        className="pointer-events-none absolute inset-x-0 top-0 z-0 bg-[var(--s1)] opacity-0"
                      />
                      {[
                        {
                          id: 'sidebar',
                          label: 'Sidebar',
                          hint: hasActiveShare ? 'Screen + rail' : 'Speaker + rail',
                          icon: PanelRight,
                        },
                        {
                          id: 'focus',
                          label: 'Spotlight',
                          hint: hasActiveShare ? 'Screen only' : 'Speaker only',
                          icon: Square,
                        },
                        {
                          id: 'grid',
                          label: 'Grid',
                          hint: 'All tiles',
                          icon: LayoutGrid,
                        },
                      ].map(({ id, label, hint, icon: Icon }) => {
                        const isActive = layoutMode === id;
                        return (
                          <button
                            key={id}
                            type="button"
                            role="menuitemradio"
                            aria-checked={isActive}
                            onPointerEnter={(e) =>
                              layoutHover.moveToRow(e.currentTarget)
                            }
                            onClick={() => {
                              onLayoutModeChange?.(id);
                              setOpenMenu(null);
                            }}
                            className={`relative z-10 flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors ${
                              isActive
                                ? 'bg-[var(--s1)] font-semibold text-[var(--ink)]'
                                : 'text-[var(--ink2)] hover:text-[var(--ink)]'
                            }`}
                          >
                            <span className="flex items-center gap-2.5">
                              <Icon className="h-3.5 w-3.5 shrink-0" />
                              <span>
                                <span className="block">{label}</span>
                                <span className="block text-[11px] font-normal text-[var(--ink2)]">
                                  {hint}
                                </span>
                              </span>
                            </span>
                            {isActive && (
                              <Check className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
                            )}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                </div>
              )}
            </div>

            {isPipSupported && (
              <button
                type="button"
                onClick={togglePip}
                className={`flex h-10 w-10 cursor-pointer items-center justify-center transition-colors ${
                  isPipOpen
                    ? mutedSurfaceClass
                    : 'bg-[var(--s1)] text-[var(--ink2)] hover:bg-[var(--s2)] hover:text-[var(--ink)]'
                }`}
                title={isPipOpen ? 'Close mini controls' : 'Pop out mini controls'}
                aria-label={isPipOpen ? 'Close mini controls' : 'Pop out mini controls'}
                aria-pressed={isPipOpen}
              >
                <PictureInPicture2 className="h-4 w-4" />
              </button>
            )}

            <span aria-hidden="true" className="mx-1 h-5 w-px bg-[var(--rule)]" />

            {/* Leave meeting */}
            <div className="relative flex items-center">
              <button
                type="button"
                onClick={() =>
                  setOpenMenu((m) => (m === 'leave-desktop' ? null : 'leave-desktop'))
                }
                className={`flex h-10 cursor-pointer items-center gap-1.5 px-3.5 text-xs font-medium text-[var(--ink)] transition-colors ${
                  openMenu === 'leave-desktop'
                    ? 'bg-[var(--s2)]'
                    : 'bg-[var(--s1)] hover:bg-[var(--s2)]'
                }`}
                title="Leave meeting"
                aria-expanded={openMenu === 'leave-desktop'}
                aria-haspopup="dialog"
              >
                <LogOut className="h-4 w-4 text-[var(--ink2)]" />
                <span>Leave</span>
              </button>
              <LeaveConfirmPopover
                open={openMenu === 'leave-desktop'}
                isLastParticipant={participants.length <= 1}
                onCancel={() => setOpenMenu(null)}
                onConfirm={() => {
                  setOpenMenu(null);
                  onLeave();
                }}
              />
            </div>

            {/* Host only: End meeting for all — sole scarlet Hanko seal on the dock */}
            {isHost && (
              <button
                type="button"
                onClick={onRequestEndForAll}
                className="btn-hanko flex h-10 cursor-pointer items-center gap-1.5 bg-[var(--red)] px-4 text-xs font-semibold text-white transition-colors hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
                title="End meeting for everyone"
              >
                <PhoneOff className="h-4 w-4" />
                <span>End</span>
              </button>
            )}
          </div>

          {/* Right: Side drawer toggles */}
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => onToggleDrawerTab('people')}
              className={drawerButtonClass('people')}
              title="Participants"
              aria-label="Toggle participants panel"
              aria-pressed={activeDrawerTab === 'people'}
            >
              <Users className="h-4 w-4" />
              <span className="text-xs tabular-nums">{participants.length}</span>
              {pendingJoinCount > 0 && activeDrawerTab !== 'people' && (
                <span className="bg-[var(--red)] px-1 text-[10px] font-bold tabular-nums text-white">
                  {pendingJoinCount}
                </span>
              )}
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
              {unreadChatCount > 0 && activeDrawerTab !== 'chat' && (
                <span className="bg-[var(--red)] px-1 text-[10px] font-bold tabular-nums text-white">
                  {unreadChatCount > 99 ? '99+' : unreadChatCount}
                </span>
              )}
            </button>

            {showNotesButton && (
              <button
                type="button"
                onClick={() => onToggleDrawerTab('minutes')}
                className={drawerButtonClass('minutes')}
                title="Notes"
                aria-label="Toggle notes panel"
                aria-pressed={activeDrawerTab === 'minutes'}
              >
                <FileText className="h-4 w-4" />
                <span className="hidden xl:inline">Notes</span>
              </button>
            )}
          </div>
        </div>
      </footer>

      {/* Mobile More Bottom Sheet */}
      {isMoreSheetMounted && (
        <div
          ref={moreSheetBackdropRef}
          role="dialog"
          aria-modal="true"
          aria-label="Meeting options"
          className="fixed inset-0 z-50 flex items-end bg-black/55 md:hidden"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget) setShowMoreSheet(false);
          }}
        >
          <div
            ref={moreSheetPanelRef}
            className="w-full border-t border-[var(--rule-strong)] bg-[var(--bg)] px-5 pt-4 pb-[max(1.25rem,env(safe-area-inset-bottom))] text-[var(--ink)]"
          >
            <div className="mb-3 flex items-center justify-between">
              <span className="font-ui text-sm font-semibold text-[var(--ink)]">
                Options
              </span>
              <button
                type="button"
                onClick={() => setShowMoreSheet(false)}
                className="-mr-2 flex h-11 w-11 cursor-pointer items-center justify-center border-0 bg-transparent text-[var(--ink2)] hover:text-[var(--ink)]"
                aria-label="Close options"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <div className="space-y-2">
              {screenShareSupported && (
                <button
                  type="button"
                  disabled={
                    pendingToggle === 'screen' ||
                    (!isScreenShareEnabled && !screenShareAllowed)
                  }
                  onClick={() => {
                    setShowMoreSheet(false);
                    handleToggleScreenShare();
                  }}
                  className={`flex h-12 w-full cursor-pointer items-center justify-between px-4 text-sm font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
                    isScreenShareEnabled
                      ? 'bg-[var(--ink)] text-[var(--bg)]'
                      : 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                  }`}
                >
                  <span className="flex items-center gap-3">
                    {isScreenShareEnabled ? (
                      <MonitorOff className="h-4 w-4" />
                    ) : (
                      <MonitorUp className="h-4 w-4 text-[var(--ink2)]" />
                    )}
                    <span>
                      {isScreenShareEnabled
                        ? 'Stop sharing screen'
                        : !screenShareAllowed
                          ? 'Screen sharing restricted'
                          : 'Share screen'}
                    </span>
                  </span>
                </button>
              )}

              <div className="space-y-1.5">
                <span className="block text-xs text-[var(--ink2)]">Layout</span>
                <div className="grid grid-cols-3 gap-1.5">
                  {[
                    { id: 'sidebar', label: 'Sidebar', icon: PanelRight },
                    { id: 'focus', label: 'Spotlight', icon: Square },
                    { id: 'grid', label: 'Grid', icon: LayoutGrid },
                  ].map(({ id, label, icon: Icon }) => {
                    const isActive = layoutMode === id;
                    return (
                      <button
                        key={id}
                        type="button"
                        aria-pressed={isActive}
                        onClick={() => {
                          onLayoutModeChange?.(id);
                          setShowMoreSheet(false);
                        }}
                        className={`flex h-11 cursor-pointer items-center justify-center gap-1.5 text-xs font-medium transition-colors ${
                          isActive
                            ? 'bg-[var(--ink)] text-[var(--bg)]'
                            : 'bg-[var(--s1)] text-[var(--ink)] hover:bg-[var(--s2)]'
                        }`}
                      >
                        <Icon className="h-3.5 w-3.5" />
                        <span>{label}</span>
                      </button>
                    );
                  })}
                </div>
              </div>

              {onCopyLink && (
                <button
                  type="button"
                  onClick={() => {
                    onCopyLink();
                    setShowMoreSheet(false);
                  }}
                  className="flex h-12 w-full cursor-pointer items-center justify-between bg-[var(--s1)] px-4 text-sm font-medium text-[var(--ink)] hover:bg-[var(--s2)]"
                >
                  <span className="flex items-center gap-3">
                    {copiedLink ? (
                      <AnimatedCheck className="h-4 w-4 text-[var(--ok)]" />
                    ) : (
                      <Copy className="h-4 w-4 text-[var(--ink2)]" />
                    )}
                    <span>{copiedLink ? 'Link copied' : 'Copy invite link'}</span>
                  </span>
                </button>
              )}

              {/* Mobile device selectors as native full-width selects */}
              {(micSelect.devices.length > 0 ||
                camSelect.devices.length > 0 ||
                showSpeakerSelect) && (
                <div className="space-y-3 border-t border-[var(--rule)] pt-3">
                  {micSelect.devices.length > 0 && (
                    <label className="flex flex-col gap-1">
                      <span className="text-xs text-[var(--ink2)]">Microphone</span>
                      <select
                        value={micSelect.activeDeviceId}
                        onChange={(e) =>
                          handleSelectDevice(
                            micSelect.setActiveMediaDevice,
                            e.target.value,
                            'microphone',
                            'audioDeviceId'
                          )
                        }
                        className="h-11 w-full border border-[var(--rule)] bg-[var(--bg)] px-3 font-ui text-base text-[var(--ink)]"
                      >
                        {micSelect.devices.map((d, i) => (
                          <option key={d.deviceId || i} value={d.deviceId}>
                            {d.label || `Microphone ${i + 1}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}

                  {camSelect.devices.length > 0 && (
                    <label className="flex flex-col gap-1">
                      <span className="text-xs text-[var(--ink2)]">Camera</span>
                      <select
                        value={camSelect.activeDeviceId}
                        onChange={(e) =>
                          handleSelectDevice(
                            camSelect.setActiveMediaDevice,
                            e.target.value,
                            'camera',
                            'videoDeviceId'
                          )
                        }
                        className="h-11 w-full border border-[var(--rule)] bg-[var(--bg)] px-3 font-ui text-base text-[var(--ink)]"
                      >
                        {camSelect.devices.map((d, i) => (
                          <option key={d.deviceId || i} value={d.deviceId}>
                            {d.label || `Camera ${i + 1}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}

                  {showSpeakerSelect && (
                    <label className="flex flex-col gap-1">
                      <span className="text-xs text-[var(--ink2)]">Speaker</span>
                      <select
                        value={speakerSelect.activeDeviceId}
                        onChange={(e) =>
                          handleSelectDevice(
                            speakerSelect.setActiveMediaDevice,
                            e.target.value,
                            'speaker',
                            'audioOutputId'
                          )
                        }
                        className="h-11 w-full border border-[var(--rule)] bg-[var(--bg)] px-3 font-ui text-base text-[var(--ink)]"
                      >
                        {speakerSelect.devices.map((d, i) => (
                          <option key={d.deviceId || i} value={d.deviceId}>
                            {d.label || `Speaker ${i + 1}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                </div>
              )}

              {isHost && (
                <div className="border-t border-[var(--rule)] pt-3">
                  <button
                    type="button"
                    onClick={() => {
                      setShowMoreSheet(false);
                      onRequestEndForAll();
                    }}
                    className="btn-hanko flex h-12 w-full cursor-pointer items-center justify-center gap-2 bg-[var(--red)] px-4 text-sm font-semibold text-white hover:bg-[var(--red-hover)]"
                  >
                    <PhoneOff className="h-4 w-4" />
                    <span>End meeting for everyone</span>
                  </button>
                </div>
              )}
            </div>
          </div>
        </div>
      )}
      {pipPortal}
    </>
  );
}

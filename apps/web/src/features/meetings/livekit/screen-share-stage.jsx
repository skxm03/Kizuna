import { useEffect, useRef, useState } from 'react';
import { VideoTrack, useLocalParticipant } from '@livekit/components-react';
import {
  Eye,
  EyeOff,
  Maximize2,
  Minimize2,
  MonitorOff,
  MonitorUp,
} from 'lucide-react';
import { ParticipantTile } from './participant-tile';
import { getScreenShareKey } from './stage-layout';

/**
 * Shared adaptive camera rail used by both Presentation and Speaker views:
 * - Wide stage (>=1080px container): vertical rail on the right (w-48 / w-56)
 * - Narrow stage / open side drawer (<1080px container): compact horizontal strip below (h-24)
 */
export function CameraRail({
  tracks,
  overflowCount = 0,
  hostId,
  pinnedIdentity,
  onTogglePin,
  onOpenPeople,
}) {
  if (tracks.length === 0) return null;

  return (
    <div
      aria-label="Participant cameras"
      className="flex h-24 shrink-0 snap-x snap-mandatory gap-2 overflow-x-auto @[1080px]:h-auto @[1080px]:w-48 @[1080px]:snap-y @[1080px]:flex-col @[1080px]:overflow-x-hidden @[1080px]:overflow-y-auto @[1360px]:w-56"
    >
      {tracks.map((trackRef) => (
        <div
          key={`${trackRef.participant.identity}-${trackRef.source}`}
          data-flip-id={`cam-${trackRef.participant.identity}`}
          className="aspect-video h-full shrink-0 snap-start @[1080px]:h-auto @[1080px]:w-full"
        >
          <ParticipantTile
            trackRef={trackRef}
            hostId={hostId}
            isPinned={pinnedIdentity === trackRef.participant.identity}
            onTogglePin={onTogglePin}
            compact
          />
        </div>
      ))}
      {overflowCount > 0 && (
        <button
          type="button"
          onClick={onOpenPeople}
          className="flex aspect-video h-full shrink-0 cursor-pointer flex-col items-center justify-center gap-1 border border-[var(--rule-strong)] bg-[var(--s1)] text-[var(--ink)] transition-colors hover:bg-[var(--s2)] @[1080px]:h-auto @[1080px]:w-full"
          title="View all participants"
        >
          <span className="text-sm font-semibold tabular-nums">
            +{overflowCount}
          </span>
          <span className="text-xs text-[var(--ink2)]">More</span>
        </button>
      )}
    </div>
  );
}

/**
 * Compact screen-share tile rendered inside Grid view so active presentations
 * stay visible alongside participants and can be refocused in one click.
 */
export function ScreenShareGridTile({ trackRef, onFocus }) {
  const isLocal = Boolean(trackRef.participant.isLocal);
  const presenterName =
    trackRef.participant.name || trackRef.participant.identity || 'Presenter';

  return (
    <div className="group relative h-full w-full overflow-hidden border border-[var(--rule)] bg-[var(--bg)]">
      {isLocal ? (
        <div className="flex h-full w-full flex-col items-center justify-center gap-2 bg-[var(--s1)] p-4 text-center">
          <MonitorUp className="h-6 w-6 text-[var(--red)]" />
          <span className="text-xs font-semibold text-[var(--ink)]">
            You are presenting
          </span>
        </div>
      ) : (
        <VideoTrack
          trackRef={trackRef}
          className="h-full w-full bg-[var(--bg)] object-contain"
        />
      )}

      <button
        type="button"
        onClick={onFocus}
        className="absolute top-3 right-3 z-20 inline-flex h-8 cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)]/85 px-2.5 text-xs font-medium text-[var(--ink)] transition-[opacity,background-color,border-color] hover:border-[var(--rule-strong)] hover:bg-[var(--bg)] [@media(hover:hover)_and_(pointer:fine)]:opacity-0 [@media(hover:hover)_and_(pointer:fine)]:group-hover:opacity-100 [@media(hover:hover)_and_(pointer:fine)]:focus-visible:opacity-100"
        title="Expand presentation"
        aria-label={`Expand ${isLocal ? 'your screen' : `${presenterName}'s presentation`}`}
      >
        <Maximize2 className="h-3.5 w-3.5" />
        <span>Focus</span>
      </button>

      <div className="pointer-events-none absolute bottom-3 left-3 z-20 flex max-w-[calc(100%-1.5rem)] items-center gap-1.5 border border-[var(--rule)]/70 bg-[var(--bg)]/85 px-2.5 py-1 font-ui text-xs font-medium text-[var(--ink)]">
        <MonitorUp className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
        <span className="truncate">
          {isLocal ? 'Your screen' : `${presenterName} (Presenting)`}
        </span>
      </div>
    </div>
  );
}

/**
 * Dedicated Presentation stage rendered in Sidebar/Spotlight layouts when a
 * screen share is active. Keeps video edge-to-edge (no permanent top header),
 * uncropped (object-contain, never mirrored), supports presenter switching,
 * fullscreen, collapsed local self-preview, and an adaptive camera rail.
 */
export function ScreenShareStage({
  screenShares,
  activeShare,
  onSelectShare,
  cameraTracks,
  hostId,
  pinnedIdentity,
  onTogglePin,
  onOpenPeople,
  maxFilmstrip,
  hideFilmstrip = false,
}) {
  const { localParticipant } = useLocalParticipant();
  const stageRef = useRef(null);
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [showLocalPreview, setShowLocalPreview] = useState(false);
  const [isStopping, setIsStopping] = useState(false);

  const canFullscreen =
    typeof document !== 'undefined' && Boolean(document.fullscreenEnabled);

  const isLocalShare = Boolean(activeShare.participant.isLocal);
  const activeKey = getScreenShareKey(activeShare);
  const presenterName =
    activeShare.participant.name || activeShare.participant.identity || 'Presenter';

  // Reset local self-preview back to collapsed whenever the active presentation changes
  useEffect(() => {
    setShowLocalPreview(false);
  }, [activeKey]);

  useEffect(() => {
    if (typeof document === 'undefined') return undefined;
    const onFullscreenChange = () => {
      setIsFullscreen(document.fullscreenElement === stageRef.current);
    };
    document.addEventListener('fullscreenchange', onFullscreenChange);
    return () =>
      document.removeEventListener('fullscreenchange', onFullscreenChange);
  }, []);

  const handleToggleFullscreen = async () => {
    if (!stageRef.current || !canFullscreen) return;
    try {
      if (document.fullscreenElement === stageRef.current) {
        await document.exitFullscreen();
      } else {
        await stageRef.current.requestFullscreen();
      }
    } catch {
      // Ignore browser fullscreen rejection
    }
  };

  const handleStopSharing = async () => {
    setIsStopping(true);
    try {
      await localParticipant.setScreenShareEnabled(false);
    } catch {
      // Room may have disconnected while stopping
    } finally {
      setIsStopping(false);
    }
  };

  const visibleFilmstrip = cameraTracks.slice(0, maxFilmstrip);
  const overflowCount = cameraTracks.length - visibleFilmstrip.length;
  const showingPlaceholder = isLocalShare && !showLocalPreview;

  return (
    <div className="@container flex min-h-0 min-w-0 flex-1">
      <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-1.5 md:p-2 @[1080px]:flex-row">
        {/* Primary Presentation Surface — edge-to-edge video, overlay chrome only */}
        <div
          ref={stageRef}
          data-flip-id={`share-${activeKey}`}
          className={`group relative flex min-h-0 min-w-0 flex-1 items-center justify-center overflow-hidden border border-[var(--rule)] ${
            showingPlaceholder ? 'bg-[var(--s1)]' : 'bg-[var(--bg)]'
          }`}
        >
          {/* Multi-presenter switcher (only appears when 2+ screens are shared at once) */}
          {screenShares.length > 1 && (
            <div
              role="tablist"
              aria-label="Active screen shares"
              className="absolute top-3 left-3 z-20 flex max-w-[calc(100%-6rem)] items-center gap-3 overflow-x-auto border border-[var(--rule)] bg-[var(--bg)]/90 px-3 py-1.5"
            >
              {screenShares.map((share) => {
                const key = getScreenShareKey(share);
                const isActive = key === activeKey;
                const label = share.participant.isLocal
                  ? 'Your screen'
                  : share.participant.name || share.participant.identity;
                return (
                  <button
                    key={key}
                    type="button"
                    role="tab"
                    aria-selected={isActive}
                    onClick={() => onSelectShare(key)}
                    className={`shrink-0 cursor-pointer border-b-2 py-0.5 text-xs font-medium transition-colors ${
                      isActive
                        ? 'border-[var(--red)] text-[var(--ink)]'
                        : 'border-transparent text-[var(--ink2)] hover:text-[var(--ink)]'
                    }`}
                  >
                    {label}
                  </button>
                );
              })}
            </div>
          )}

          {/* Top-right tile actions (revealed on hover/focus on desktop, always accessible on touch) */}
          {((isLocalShare && showLocalPreview) ||
            (canFullscreen && (!showingPlaceholder || isFullscreen))) && (
            <div
              className={`absolute top-3 right-3 z-20 flex items-center gap-1.5 transition-opacity ${
                isFullscreen
                  ? 'opacity-100'
                  : '[@media(hover:hover)_and_(pointer:fine)]:opacity-0 [@media(hover:hover)_and_(pointer:fine)]:group-hover:opacity-100 [@media(hover:hover)_and_(pointer:fine)]:focus-within:opacity-100'
              }`}
            >
              {isLocalShare && showLocalPreview && (
                <button
                  type="button"
                  onClick={() => setShowLocalPreview(false)}
                  className="inline-flex h-8 cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)]/85 px-2.5 text-xs font-medium text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)] hover:bg-[var(--bg)]"
                >
                  <EyeOff className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">Hide preview</span>
                </button>
              )}

              {canFullscreen && (!showingPlaceholder || isFullscreen) && (
                <button
                  type="button"
                  onClick={handleToggleFullscreen}
                  className="flex h-8 w-8 cursor-pointer items-center justify-center border border-[var(--rule)] bg-[var(--bg)]/85 text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)] hover:bg-[var(--bg)]"
                  title={isFullscreen ? 'Exit fullscreen' : 'Fullscreen presentation'}
                  aria-label={
                    isFullscreen ? 'Exit fullscreen' : 'Fullscreen presentation'
                  }
                >
                  {isFullscreen ? (
                    <Minimize2 className="h-3.5 w-3.5" />
                  ) : (
                    <Maximize2 className="h-3.5 w-3.5" />
                  )}
                </button>
              )}
            </div>
          )}

          {/* Screen Share Content */}
          {showingPlaceholder ? (
            <div className="flex max-w-md flex-col items-center gap-3 p-6 text-center">
              <div className="flex h-12 w-12 items-center justify-center border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--red)]">
                <MonitorUp className="h-6 w-6" />
              </div>
              <p className="font-ui text-base font-semibold text-[var(--ink)]">
                You are presenting your screen
              </p>
              <p className="text-xs leading-relaxed text-[var(--ink2)]">
                Preview is hidden to avoid visual feedback loops. Other
                participants can see your shared screen now.
              </p>
              <div className="mt-2 flex flex-wrap items-center justify-center gap-2">
                <button
                  type="button"
                  onClick={() => setShowLocalPreview(true)}
                  className="inline-flex h-9 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-[var(--bg)] px-3.5 text-xs font-medium text-[var(--ink)] hover:bg-[var(--s2)]"
                >
                  <Eye className="h-3.5 w-3.5" />
                  <span>Show preview</span>
                </button>
                <button
                  type="button"
                  disabled={isStopping}
                  onClick={handleStopSharing}
                  className="inline-flex h-9 cursor-pointer items-center gap-1.5 bg-[var(--red)] px-4 text-xs font-semibold text-white hover:bg-[var(--red-hover)] disabled:opacity-60"
                >
                  <MonitorOff className="h-3.5 w-3.5" />
                  <span>{isStopping ? 'Stopping...' : 'Stop sharing'}</span>
                </button>
              </div>
            </div>
          ) : (
            <>
              <VideoTrack
                trackRef={activeShare}
                className="h-full w-full bg-[var(--bg)] object-contain"
              />
              {/* Bottom-left presenter badge — matches ParticipantTile identity badge */}
              <div className="pointer-events-none absolute bottom-3 left-3 z-20 flex max-w-[calc(100%-1.5rem)] items-center gap-1.5 border border-[var(--rule)]/70 bg-[var(--bg)]/85 px-2.5 py-1 font-ui text-xs font-medium text-[var(--ink)]">
                <MonitorUp className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
                <span className="truncate">
                  {isLocalShare
                    ? 'Your screen'
                    : `${presenterName} is presenting`}
                </span>
              </div>
            </>
          )}
        </div>

        {/* Adaptive Participant Camera Rail (hidden in Spotlight/focus layout) */}
        {!hideFilmstrip && (
          <CameraRail
            tracks={visibleFilmstrip}
            overflowCount={overflowCount}
            hostId={hostId}
            pinnedIdentity={pinnedIdentity}
            onTogglePin={onTogglePin}
            onOpenPeople={onOpenPeople}
          />
        )}
      </div>
    </div>
  );
}

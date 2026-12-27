import { useEffect, useRef, useState } from 'react';
import { VideoTrack, useLocalParticipant } from '@livekit/components-react';
import {
  Eye,
  EyeOff,
  LayoutGrid,
  Maximize2,
  Minimize2,
  MonitorOff,
  MonitorUp,
} from 'lucide-react';
import { ParticipantTile } from './participant-tile';
import { getScreenShareKey } from './stage-layout';

/**
 * Dedicated Presentation stage rendered whenever one or more participants
 * share their screen. Keeps video uncropped (object-contain, never mirrored),
 * supports presenter switching, fullscreen with adaptiveStream scaling,
 * collapsed local self-preview (anti hall-of-mirrors), and a bounded camera filmstrip.
 */
export function ScreenShareStage({
  screenShares,
  activeShare,
  onSelectShare,
  onSwitchToGrid,
  cameraTracks,
  hostId,
  onOpenPeople,
  maxFilmstrip,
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
    <div className="flex min-h-0 flex-1 flex-col gap-3 p-3 md:p-4">
      {/* Primary Presentation Surface */}
      <div
        ref={stageRef}
        className="flex min-h-0 flex-1 flex-col overflow-hidden border border-[var(--rule-strong)] bg-[var(--s1)]"
      >
        {/* Presenter bar + concurrent presenter switcher + actions */}
        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-[var(--rule)] bg-[var(--bg)] px-3 py-2">
          <div className="flex min-w-0 flex-wrap items-center gap-3">
            <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-[var(--ink)]">
              <MonitorUp className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
              <span className="truncate">
                {isLocalShare
                  ? 'You are presenting'
                  : `${presenterName} is presenting`}
              </span>
            </span>

            {screenShares.length > 1 && (
              <div
                role="tablist"
                aria-label="Active screen shares"
                className="flex items-center gap-3 border-l border-[var(--rule)] pl-3"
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
                      className={`cursor-pointer border-b-2 py-0.5 text-xs font-medium transition-colors ${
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
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            {isLocalShare && showLocalPreview && (
              <>
                <button
                  type="button"
                  onClick={() => setShowLocalPreview(false)}
                  className="inline-flex h-8 cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-2.5 text-xs font-medium text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)] hover:bg-[var(--s1)]"
                >
                  <EyeOff className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">Hide preview</span>
                </button>
                <button
                  type="button"
                  disabled={isStopping}
                  onClick={handleStopSharing}
                  className="inline-flex h-8 cursor-pointer items-center gap-1.5 bg-[var(--red)] px-3 text-xs font-semibold text-white transition-colors hover:bg-[var(--red-hover)] disabled:opacity-60"
                >
                  <MonitorOff className="h-3.5 w-3.5" />
                  <span>{isStopping ? 'Stopping...' : 'Stop sharing'}</span>
                </button>
              </>
            )}

            {!isFullscreen && (
              <button
                type="button"
                onClick={onSwitchToGrid}
                className="inline-flex h-8 cursor-pointer items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-2.5 text-xs font-medium text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)] hover:bg-[var(--s1)]"
                title="View participant grid"
              >
                <LayoutGrid className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">Grid</span>
              </button>
            )}

            {canFullscreen && (!showingPlaceholder || isFullscreen) && (
              <button
                type="button"
                onClick={handleToggleFullscreen}
                className="flex h-8 w-8 cursor-pointer items-center justify-center border border-[var(--rule)] bg-[var(--bg)] text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)] hover:bg-[var(--s1)]"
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
        </div>

        {/* Screen Share Canvas */}
        <div className="relative flex min-h-0 flex-1 items-center justify-center bg-[var(--s1)]">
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
            <VideoTrack
              trackRef={activeShare}
              className="h-full w-full bg-[var(--bg)] object-contain"
            />
          )}
        </div>
      </div>

      {/* Bounded Participant Camera Filmstrip */}
      {visibleFilmstrip.length > 0 && (
        <div className="flex h-24 shrink-0 snap-x snap-mandatory gap-2.5 overflow-x-auto pb-0.5 md:h-28">
          {visibleFilmstrip.map((trackRef) => (
            <div
              key={`${trackRef.participant.identity}-${trackRef.source}`}
              className="aspect-video h-full shrink-0 snap-start"
            >
              <ParticipantTile
                trackRef={trackRef}
                hostId={hostId}
                compact
              />
            </div>
          ))}
          {overflowCount > 0 && (
            <button
              type="button"
              onClick={onOpenPeople}
              className="flex aspect-video h-full shrink-0 cursor-pointer flex-col items-center justify-center gap-1 border border-[var(--rule-strong)] bg-[var(--s1)] text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
              title="View all participants"
            >
              <span className="text-sm font-semibold tabular-nums">
                +{overflowCount}
              </span>
              <span className="text-xs text-[var(--ink2)]">More</span>
            </button>
          )}
        </div>
      )}
    </div>
  );
}

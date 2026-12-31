import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  useParticipants,
  useSpeakingParticipants,
  useTracks,
} from '@livekit/components-react';
import { Track } from 'livekit-client';
import { ChevronLeft, ChevronRight, MonitorUp, PinOff } from 'lucide-react';
import { EnsoLoader } from '@/components/ui/enso-loader';
import { DURATION, EASE, Flip, clearMotionProps, gsap } from '@/lib/motion';
import { useReducedMotion } from '@/lib/use-motion';
import { ParticipantTile } from './participant-tile';
import {
  CameraRail,
  ScreenShareGridTile,
  ScreenShareStage,
} from './screen-share-stage';
import {
  DESKTOP_PAGE_SIZE,
  MOBILE_PAGE_SIZE,
  getGridDimensions,
  getScreenShareKey,
  paginateTracks,
  resolveActiveScreenShare,
  resolveSpotlightIdentity,
  resolveStageView,
  selectSpeakerCandidate,
  stabilizeTrackSlots,
} from './stage-layout';

const MAX_FLIP_TILES = 12;

function sameStringList(a, b) {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i] !== b[i]) return false;
  }
  return true;
}

/**
 * Keeps visible tile positions stable while everyone fits on screen; only swaps an
 * off-screen active speaker into the least-recently-active visible slot on overflow.
 */
function useStableTrackSlots({
  tracks,
  maxVisible,
  excludeIdentity = null,
  pinnedIdentity = null,
}) {
  const [seatedIds, setSeatedIds] = useState([]);

  const result = useMemo(
    () =>
      stabilizeTrackSlots({
        tracks,
        prevIds: seatedIds,
        maxVisible,
        excludeIdentity,
        pinnedIdentity,
      }),
    [tracks, seatedIds, maxVisible, excludeIdentity, pinnedIdentity]
  );

  useEffect(() => {
    if (!sameStringList(seatedIds, result.visibleIds)) {
      setSeatedIds(result.visibleIds);
    }
  }, [seatedIds, result.visibleIds]);

  return result.tracks;
}

function useIsMobile() {
  const [isMobile, setIsMobile] = useState(() =>
    typeof window !== 'undefined'
      ? window.matchMedia('(max-width: 767px)').matches
      : false
  );

  useEffect(() => {
    const mq = window.matchMedia('(max-width: 767px)');
    const onChange = (e) => setIsMobile(e.matches);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  return isMobile;
}

/**
 * Sticky active-speaker + pin state machine with anti-thrashing hysteresis.
 * Tracks the pending candidate across renders so repeated ActiveSpeakersChanged
 * events for the same speaker do NOT reset/starve the hold timer.
 */
function useSpotlightParticipant(participants, pinnedIdentity, onClearPin) {
  const activeSpeakers = useSpeakingParticipants();
  const [stickyIdentity, setStickyIdentity] = useState(null);
  const timerRef = useRef(null);
  const pendingRef = useRef(null); // { candidateId, delayMs } | null

  // Auto-clear pinnedIdentity when the pinned peer disconnects so rejoining doesn't silently re-pin
  useEffect(() => {
    if (!pinnedIdentity || participants.length === 0) return;
    const stillPresent = participants.some((p) => p.identity === pinnedIdentity);
    if (!stillPresent) {
      onClearPin?.();
    }
  }, [participants, pinnedIdentity, onClearPin]);

  const resolved = useMemo(
    () =>
      resolveSpotlightIdentity({
        participants,
        pinnedIdentity,
        stickyIdentity,
      }),
    [participants, pinnedIdentity, stickyIdentity]
  );

  const hasRemotes = useMemo(
    () => participants.some((p) => !p.isLocal),
    [participants]
  );

  useEffect(() => {
    const cancelPending = () => {
      if (timerRef.current) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
      pendingRef.current = null;
    };

    if (resolved.isPinned) {
      cancelPending();
      return undefined;
    }

    const decision = selectSpeakerCandidate({
      activeSpeakers,
      currentSpotlightId: resolved.identity,
      hasRemotes,
    });

    if (!decision) {
      cancelPending();
      return undefined;
    }

    // Keep the running timer intact if the same candidate is already pending
    if (
      pendingRef.current &&
      pendingRef.current.candidateId === decision.candidateId &&
      timerRef.current
    ) {
      return undefined;
    }

    cancelPending();
    pendingRef.current = decision;
    timerRef.current = window.setTimeout(() => {
      setStickyIdentity(decision.candidateId);
      timerRef.current = null;
      pendingRef.current = null;
    }, decision.delayMs);

    return undefined;
  }, [activeSpeakers, resolved.identity, resolved.isPinned, hasRemotes]);

  // Cleanup timer strictly on unmount
  useEffect(() => {
    return () => {
      if (timerRef.current) {
        window.clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    };
  }, []);

  return resolved;
}

export function VideoStage({
  layoutMode,
  onLayoutModeChange,
  hostId,
  pinnedIdentity,
  onTogglePin,
  onClearPin,
  onOpenPeople,
  onHasActiveShareChange,
}) {
  const isMobile = useIsMobile();
  const reduced = useReducedMotion();
  const pageSize = isMobile ? MOBILE_PAGE_SIZE : DESKTOP_PAGE_SIZE;
  const [page, setPage] = useState(1);

  const stageContainerRef = useRef(null);
  const lastFlipStateRef = useRef(null);
  const lastSignatureRef = useRef('');
  const flipTweenRef = useRef(null);
  const isAnimatingRef = useRef(false);

  const participants = useParticipants();
  const rawTracks = useTracks(
    [{ source: Track.Source.Camera, withPlaceholder: true }],
    { onlySubscribed: false }
  );
  // Separate screen-share subscription keeps camera pagination decoupled and avoids speaker churn
  const screenShares = useTracks([Track.Source.ScreenShare], {
    updateOnlyOn: [],
    onlySubscribed: true,
  });

  const [selectedShareKey, setSelectedShareKey] = useState(null);
  const [newestShareKey, setNewestShareKey] = useState(null);
  const seenShareKeysRef = useRef(new Set());
  const preShareLayoutRef = useRef(null);
  const layoutModeRef = useRef(layoutMode);
  const onLayoutModeChangeRef = useRef(onLayoutModeChange);
  const onClearPinRef = useRef(onClearPin);

  useEffect(() => {
    layoutModeRef.current = layoutMode;
    onLayoutModeChangeRef.current = onLayoutModeChange;
    onClearPinRef.current = onClearPin;
  }, [layoutMode, onLayoutModeChange, onClearPin]);

  // Auto-enter Sidebar presentation on a newly started share; auto-restore prior layout when all shares stop
  useEffect(() => {
    const currentKeys = screenShares.map(getScreenShareKey);

    if (currentKeys.length === 0) {
      seenShareKeysRef.current = new Set();
      setSelectedShareKey(null);
      setNewestShareKey(null);
      if (preShareLayoutRef.current !== null) {
        const previousLayout = preShareLayoutRef.current;
        preShareLayoutRef.current = null;
        onLayoutModeChangeRef.current?.(previousLayout);
      }
      return;
    }

    const hadShare = seenShareKeysRef.current.size > 0;
    const newlyAdded = currentKeys.filter((k) => !seenShareKeysRef.current.has(k));
    seenShareKeysRef.current = new Set(currentKeys);

    if (newlyAdded.length > 0) {
      const latest = newlyAdded[newlyAdded.length - 1];
      setNewestShareKey(latest);
      setSelectedShareKey(null);
      if (!hadShare) {
        preShareLayoutRef.current = layoutModeRef.current;
      }
      onClearPinRef.current?.();
      if (!hadShare || layoutModeRef.current === 'grid') {
        onLayoutModeChangeRef.current?.('sidebar');
      }
    }
  }, [screenShares]);

  const activeShare = useMemo(
    () =>
      resolveActiveScreenShare({
        screenShares,
        selectedShareKey,
        newestShareKey,
      }),
    [screenShares, selectedShareKey, newestShareKey]
  );

  const hasActiveShare = Boolean(activeShare);
  const activeShareKey = activeShare ? getScreenShareKey(activeShare) : '';

  useEffect(() => {
    onHasActiveShareChange?.(hasActiveShare);
  }, [hasActiveShare, onHasActiveShareChange]);

  const spotlight = useSpotlightParticipant(
    participants,
    pinnedIdentity,
    onClearPin
  );

  const stageView = resolveStageView({
    layoutMode,
    hasActiveShare,
    isPersonPinned: Boolean(pinnedIdentity),
  });

  const spotlightTrack =
    rawTracks.find((t) => t.participant.identity === spotlight.identity) ||
    rawTracks[0] ||
    null;

  const maxFilmstrip = Math.max(1, pageSize - 1);

  // Stable slot ordering for Grid (no reordering when everyone fits; LRU swap only on overflow)
  const stableGridCameras = useStableTrackSlots({
    tracks: rawTracks,
    maxVisible: Math.max(1, pageSize - screenShares.length),
    excludeIdentity: null,
    pinnedIdentity,
  });

  // Stable slot ordering for Side Rail (shared by Speaker & Presentation views)
  const stableRailTracks = useStableTrackSlots({
    tracks: rawTracks,
    maxVisible: maxFilmstrip,
    excludeIdentity:
      stageView === 'speaker' ? spotlightTrack?.participant?.identity || null : null,
    pinnedIdentity,
  });

  const gridTracks = useMemo(
    () => [...screenShares, ...stableGridCameras],
    [screenShares, stableGridCameras]
  );

  const totalPages = Math.max(1, Math.ceil(gridTracks.length / pageSize));
  useEffect(() => {
    if (page > totalPages) {
      setPage(totalPages);
    }
  }, [page, totalPages]);

  const { items: gridItems, currentPage } = useMemo(
    () => paginateTracks(gridTracks, page, pageSize),
    [gridTracks, page, pageSize]
  );

  // Signature representing the structural layout of visible stage tiles.
  // Normal audio activity and SideDrawer continuous width glides do not fire Flip.
  const stageSignature = useMemo(() => {
    if (rawTracks.length === 0 && screenShares.length === 0) return 'empty';
    if (stageView === 'presentation') {
      const railIds =
        layoutMode === 'focus'
          ? ''
          : stableRailTracks
              .slice(0, maxFilmstrip)
              .map((t) => t.participant.identity)
              .join(',');
      return `pres:${layoutMode}:${activeShareKey}:${railIds}`;
    }
    if (stageView === 'speaker' && spotlightTrack) {
      const railIds =
        layoutMode === 'focus'
          ? ''
          : stableRailTracks
              .slice(0, maxFilmstrip)
              .map((t) => t.participant.identity)
              .join(',');
      return `spk:${layoutMode}:${spotlightTrack.participant.identity}:${railIds}`;
    }
    const gridIds = gridItems
      .map((t) =>
        t.source === Track.Source.ScreenShare
          ? `s:${getScreenShareKey(t)}`
          : `c:${t.participant.identity}`
      )
      .join(',');
    return `grid:${currentPage}:${gridIds}`;
  }, [
    rawTracks.length,
    screenShares.length,
    stageView,
    layoutMode,
    activeShareKey,
    spotlightTrack,
    stableRailTracks,
    maxFilmstrip,
    gridItems,
    currentPage,
  ]);

  // Keep cached resting tile geometry fresh after viewport resize or Notes panel drag-resize
  useEffect(() => {
    const container = stageContainerRef.current;
    if (!container || typeof ResizeObserver === 'undefined') return undefined;

    let timerId = null;
    const ro = new ResizeObserver(() => {
      if (isAnimatingRef.current) return;
      if (timerId) window.clearTimeout(timerId);
      timerId = window.setTimeout(() => {
        if (isAnimatingRef.current || !stageContainerRef.current) return;
        const tiles = stageContainerRef.current.querySelectorAll('[data-flip-id]');
        if (tiles.length > 0 && tiles.length <= MAX_FLIP_TILES) {
          lastFlipStateRef.current = Flip.getState(tiles);
        }
      }, 120);
    });

    ro.observe(container);
    return () => {
      ro.disconnect();
      if (timerId) window.clearTimeout(timerId);
    };
  }, []);

  // GPU-composited GSAP Flip spatial continuity across Grid / Sidebar / Spotlight,
  // pinning, screen sharing, and participant joins/leaves.
  useLayoutEffect(() => {
    const container = stageContainerRef.current;
    if (!container) return undefined;

    const tiles = Array.from(container.querySelectorAll('[data-flip-id]'));

    if (tiles.length === 0 || stageSignature === 'empty') {
      lastFlipStateRef.current = null;
      lastSignatureRef.current = stageSignature;
      return undefined;
    }

    const prevState = lastFlipStateRef.current;
    const prevSignature = lastSignatureRef.current;
    lastSignatureRef.current = stageSignature;

    // Skip Flip on initial mount, identical layout, reduced motion, or >12 tiles
    if (
      !prevState ||
      !prevSignature ||
      prevSignature === 'empty' ||
      prevSignature === stageSignature ||
      reduced ||
      tiles.length > MAX_FLIP_TILES
    ) {
      lastFlipStateRef.current =
        tiles.length <= MAX_FLIP_TILES ? Flip.getState(tiles) : null;
      return undefined;
    }

    if (flipTweenRef.current) {
      flipTweenRef.current.kill();
      flipTweenRef.current = null;
      clearMotionProps(tiles, 'transform,opacity');
    }

    isAnimatingRef.current = true;

    const tween = Flip.from(prevState, {
      targets: tiles,
      duration: DURATION.flip,
      ease: EASE.shoji,
      scale: true,
      simple: true,
      prune: true,
      onEnter: (elements) =>
        gsap.fromTo(
          elements,
          { opacity: 0, scale: 0.96 },
          {
            opacity: 1,
            scale: 1,
            duration: DURATION.ui,
            ease: EASE.ink,
            clearProps: 'transform,opacity',
          }
        ),
      onComplete: () => {
        isAnimatingRef.current = false;
        if (flipTweenRef.current === tween) {
          flipTweenRef.current = null;
        }
        clearMotionProps(tiles, 'transform,opacity');
        const currentContainer = stageContainerRef.current;
        if (currentContainer) {
          const settled = currentContainer.querySelectorAll('[data-flip-id]');
          lastFlipStateRef.current =
            settled.length > 0 && settled.length <= MAX_FLIP_TILES
              ? Flip.getState(settled)
              : null;
        }
      },
    });

    flipTweenRef.current = tween;

    return undefined;
  }, [stageSignature, reduced]);

  // Clean up any active Flip animation on unmount
  useEffect(() => {
    return () => {
      flipTweenRef.current?.kill();
      flipTweenRef.current = null;
      isAnimatingRef.current = false;
    };
  }, []);

  let stageContent;

  if (rawTracks.length === 0 && screenShares.length === 0) {
    stageContent = (
      <div className="flex flex-1 items-center justify-center p-4">
        <EnsoLoader size="md" label="Connecting..." />
      </div>
    );
  } else if (stageView === 'presentation') {
    // PRESENTATION VIEW (Sidebar or Spotlight while a screen share is active)
    stageContent = (
      <ScreenShareStage
        screenShares={screenShares}
        activeShare={activeShare}
        onSelectShare={setSelectedShareKey}
        cameraTracks={stableRailTracks}
        hostId={hostId}
        pinnedIdentity={pinnedIdentity}
        onTogglePin={onTogglePin}
        onOpenPeople={onOpenPeople}
        maxFilmstrip={maxFilmstrip}
        hideFilmstrip={layoutMode === 'focus'}
      />
    );
  } else if (stageView === 'speaker' && spotlightTrack) {
    // SPEAKER / SPOTLIGHT VIEW (shares the exact same adaptive right-hand rail as Presentation)
    const visibleFilmstrip = stableRailTracks.slice(0, maxFilmstrip);
    const overflowCount = stableRailTracks.length - visibleFilmstrip.length;

    stageContent = (
      <div className="@container flex min-h-0 min-w-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-1.5 md:p-2 @[1080px]:flex-row">
          <div
            data-flip-id={`cam-${spotlightTrack.participant.identity}`}
            className="relative min-h-0 min-w-0 flex-1"
          >
            {(spotlight.isPinned || activeShare) && (
              <div className="absolute top-3 left-3 z-20 flex flex-wrap items-center gap-1.5">
                {spotlight.isPinned && (
                  <button
                    type="button"
                    onClick={() => onTogglePin(spotlight.identity)}
                    className="inline-flex cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-[var(--bg)]/90 px-2.5 py-1 text-xs font-semibold text-[var(--ink)] hover:border-[var(--red)]"
                  >
                    <PinOff className="h-3 w-3 text-[var(--red)]" />
                    <span>Unpin</span>
                  </button>
                )}
                {activeShare && (
                  <button
                    type="button"
                    onClick={() => onClearPin?.()}
                    className="inline-flex cursor-pointer items-center gap-1.5 bg-[var(--red)] px-2.5 py-1 text-xs font-semibold text-white hover:bg-[var(--red-hover)]"
                  >
                    <MonitorUp className="h-3 w-3" />
                    <span>View presentation</span>
                  </button>
                )}
              </div>
            )}
            <ParticipantTile
              trackRef={spotlightTrack}
              hostId={hostId}
              isPinned={spotlight.isPinned}
              onTogglePin={onTogglePin}
            />
          </div>

          {layoutMode !== 'focus' && (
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
  } else {
    // GRID VIEW (Viewport-fitting paginated grid: max 12 desktop, max 4 mobile; includes active shares)
    const { cols, rows } = getGridDimensions(gridItems.length, isMobile);

    stageContent = (
      <div className="flex min-h-0 flex-1 flex-col gap-2 p-1.5 md:p-2">
        <div
          className="grid min-h-0 flex-1 gap-2"
          style={{
            gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
            gridTemplateRows: `repeat(${rows}, minmax(0, 1fr))`,
          }}
        >
          {gridItems.map((trackRef) => {
            const isShare = trackRef.source === Track.Source.ScreenShare;
            const key = isShare
              ? getScreenShareKey(trackRef)
              : `${trackRef.participant.identity}-${trackRef.source}`;
            const flipId = isShare
              ? `share-${key}`
              : `cam-${trackRef.participant.identity}`;
            return (
              <div key={key} data-flip-id={flipId} className="min-h-0 min-w-0">
                {isShare ? (
                  <ScreenShareGridTile
                    trackRef={trackRef}
                    onFocus={() => {
                      setSelectedShareKey(key);
                      onClearPin?.();
                      onLayoutModeChange?.('sidebar');
                    }}
                  />
                ) : (
                  <ParticipantTile
                    trackRef={trackRef}
                    hostId={hostId}
                    isPinned={pinnedIdentity === trackRef.participant.identity}
                    onTogglePin={onTogglePin}
                    compact={gridItems.length >= 9}
                  />
                )}
              </div>
            );
          })}
        </div>

        {totalPages > 1 && (
          <div className="flex shrink-0 items-center justify-center gap-3">
            <button
              type="button"
              disabled={currentPage <= 1}
              onClick={() => setPage(currentPage - 1)}
              className="flex h-11 w-11 cursor-pointer items-center justify-center border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40 md:h-8 md:w-8"
              aria-label="Previous page"
            >
              <ChevronLeft className="h-4 w-4" />
            </button>
            <span className="text-xs tabular-nums text-[var(--ink2)]">
              Page {currentPage} / {totalPages}
            </span>
            <button
              type="button"
              disabled={currentPage >= totalPages}
              onClick={() => setPage(currentPage + 1)}
              className="flex h-11 w-11 cursor-pointer items-center justify-center border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40 md:h-8 md:w-8"
              aria-label="Next page"
            >
              <ChevronRight className="h-4 w-4" />
            </button>
          </div>
        )}
      </div>
    );
  }

  return (
    <div ref={stageContainerRef} className="flex min-h-0 min-w-0 flex-1">
      {stageContent}
    </div>
  );
}

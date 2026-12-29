import { useEffect, useMemo, useRef, useState } from 'react';
import {
  useParticipants,
  useSpeakingParticipants,
  useTracks,
  useVisualStableUpdate,
} from '@livekit/components-react';
import { Track } from 'livekit-client';
import { ChevronLeft, ChevronRight, MonitorUp, PinOff } from 'lucide-react';
import { EnsoLoader } from '@/components/ui/enso-loader';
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
  orderFilmstripTracks,
  paginateTracks,
  resolveActiveScreenShare,
  resolveSpotlightIdentity,
  resolveStageView,
  selectSpeakerCandidate,
} from './stage-layout';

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
  const pageSize = isMobile ? MOBILE_PAGE_SIZE : DESKTOP_PAGE_SIZE;
  const [page, setPage] = useState(1);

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

  useEffect(() => {
    onHasActiveShareChange?.(hasActiveShare);
  }, [hasActiveShare, onHasActiveShareChange]);

  // Stabilizes slots across pages so active speakers float onto Page 1 without thrashing
  const stableTracks = useVisualStableUpdate(rawTracks, pageSize);
  const spotlight = useSpotlightParticipant(
    participants,
    pinnedIdentity,
    onClearPin
  );

  const gridTracks = useMemo(
    () => [...screenShares, ...stableTracks],
    [screenShares, stableTracks]
  );

  const totalPages = Math.max(1, Math.ceil(gridTracks.length / pageSize));
  useEffect(() => {
    if (page > totalPages) {
      setPage(totalPages);
    }
  }, [page, totalPages]);

  if (rawTracks.length === 0 && screenShares.length === 0) {
    return (
      <div className="flex flex-1 items-center justify-center p-4">
        <EnsoLoader size="md" label="Connecting..." />
      </div>
    );
  }

  const stageView = resolveStageView({
    layoutMode,
    hasActiveShare,
    isPersonPinned: Boolean(pinnedIdentity),
  });

  // PRESENTATION VIEW (Sidebar or Spotlight while a screen share is active)
  if (stageView === 'presentation') {
    const orderedCameras = orderFilmstripTracks(rawTracks, null);
    return (
      <ScreenShareStage
        screenShares={screenShares}
        activeShare={activeShare}
        onSelectShare={setSelectedShareKey}
        cameraTracks={orderedCameras}
        hostId={hostId}
        pinnedIdentity={pinnedIdentity}
        onTogglePin={onTogglePin}
        onOpenPeople={onOpenPeople}
        maxFilmstrip={Math.max(1, pageSize - 1)}
        hideFilmstrip={layoutMode === 'focus'}
      />
    );
  }

  // SPEAKER / SPOTLIGHT VIEW (shares the exact same adaptive right-hand rail as Presentation)
  if (stageView === 'speaker') {
    const spotlightTrack =
      rawTracks.find((t) => t.participant.identity === spotlight.identity) ||
      rawTracks[0];

    const filmstripTracks = orderFilmstripTracks(
      rawTracks,
      spotlightTrack.participant.identity
    );
    const maxFilmstrip = Math.max(1, pageSize - 1);
    const visibleFilmstrip = filmstripTracks.slice(0, maxFilmstrip);
    const overflowCount = filmstripTracks.length - visibleFilmstrip.length;

    return (
      <div className="@container flex min-h-0 min-w-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-1.5 md:p-2 @[1080px]:flex-row">
          <div className="relative min-h-0 min-w-0 flex-1">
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
  }

  // GRID VIEW (Viewport-fitting paginated grid: max 12 desktop, max 4 mobile; includes active shares)
  const { items, currentPage } = paginateTracks(gridTracks, page, pageSize);
  const { cols, rows } = getGridDimensions(items.length, isMobile);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2 p-1.5 md:p-2">
      <div
        className="grid min-h-0 flex-1 gap-2"
        style={{
          gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
          gridTemplateRows: `repeat(${rows}, minmax(0, 1fr))`,
        }}
      >
        {items.map((trackRef) => {
          const isShare = trackRef.source === Track.Source.ScreenShare;
          const key = isShare
            ? getScreenShareKey(trackRef)
            : `${trackRef.participant.identity}-${trackRef.source}`;
          return (
            <div key={key} className="min-h-0 min-w-0">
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
                  compact={items.length >= 9}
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

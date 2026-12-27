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
import { ScreenShareStage } from './screen-share-stage';
import {
  DESKTOP_PAGE_SIZE,
  MOBILE_PAGE_SIZE,
  getGridDimensions,
  getScreenShareKey,
  orderFilmstripTracks,
  paginateTracks,
  resolveActiveScreenShare,
  resolveSpotlightIdentity,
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
  hostId,
  pinnedIdentity,
  onTogglePin,
  onClearPin,
  onOpenPeople,
  onPresentingChange,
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
  const [overrideView, setOverrideView] = useState(null); // null | 'grid' | 'speaker'
  const seenShareKeysRef = useRef(new Set());
  const prevPinnedRef = useRef(pinnedIdentity);

  // Auto-enter Presentation layout on newly started screen share; auto-restore when all shares stop
  useEffect(() => {
    const currentKeys = screenShares.map(getScreenShareKey);

    if (currentKeys.length === 0) {
      seenShareKeysRef.current = new Set();
      setSelectedShareKey(null);
      setNewestShareKey(null);
      setOverrideView(null);
      return;
    }

    const newlyAdded = currentKeys.filter((k) => !seenShareKeysRef.current.has(k));
    seenShareKeysRef.current = new Set(currentKeys);

    if (newlyAdded.length > 0) {
      const latest = newlyAdded[newlyAdded.length - 1];
      setNewestShareKey(latest);
      setSelectedShareKey(null);
      setOverrideView(null);
    }
  }, [screenShares]);

  // If participant pins someone while browsing Grid during a presentation, switch override to Speaker
  useEffect(() => {
    if (pinnedIdentity && pinnedIdentity !== prevPinnedRef.current && overrideView === 'grid') {
      setOverrideView('speaker');
    }
    prevPinnedRef.current = pinnedIdentity;
  }, [pinnedIdentity, overrideView]);

  const activeShare = useMemo(
    () =>
      resolveActiveScreenShare({
        screenShares,
        selectedShareKey,
        newestShareKey,
      }),
    [screenShares, selectedShareKey, newestShareKey]
  );

  const isPresenting = Boolean(activeShare && !overrideView);

  useEffect(() => {
    onPresentingChange?.(isPresenting);
  }, [isPresenting, onPresentingChange]);

  // Stabilizes slots across pages so active speakers float onto Page 1 without thrashing
  const stableTracks = useVisualStableUpdate(rawTracks, pageSize);
  const spotlight = useSpotlightParticipant(
    participants,
    pinnedIdentity,
    onClearPin
  );

  const totalPages = Math.max(1, Math.ceil(stableTracks.length / pageSize));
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

  // PRESENTATION VIEW (when any screen share is active and participant has not switched to Grid)
  if (isPresenting) {
    const orderedCameras = orderFilmstripTracks(rawTracks, null);
    return (
      <ScreenShareStage
        screenShares={screenShares}
        activeShare={activeShare}
        onSelectShare={setSelectedShareKey}
        onSwitchToGrid={() => setOverrideView('grid')}
        cameraTracks={orderedCameras}
        hostId={hostId}
        onOpenPeople={onOpenPeople}
        maxFilmstrip={Math.max(1, pageSize - 1)}
      />
    );
  }

  const returnToPresentationBanner = activeShare && overrideView && (
    <div className="flex shrink-0 items-center justify-between gap-3 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 py-2 text-xs">
      <span className="flex min-w-0 items-center gap-2 text-[var(--ink)]">
        <MonitorUp className="h-3.5 w-3.5 shrink-0 text-[var(--red)]" />
        <span className="truncate">
          {activeShare.participant.isLocal
            ? 'You are presenting your screen'
            : `${activeShare.participant.name || activeShare.participant.identity} is presenting`}
        </span>
      </span>
      <button
        type="button"
        onClick={() => setOverrideView(null)}
        className="shrink-0 cursor-pointer bg-[var(--red)] px-3 py-1 text-xs font-semibold text-white hover:bg-[var(--red-hover)]"
      >
        Return to presentation
      </button>
    </div>
  );

  const effectiveLayout = overrideView || layoutMode;

  // SPEAKER (SPOTLIGHT) VIEW
  if (effectiveLayout === 'speaker') {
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
      <div className="flex min-h-0 flex-1 flex-col gap-3 p-3 md:p-4">
        {returnToPresentationBanner}
        <div className="relative min-h-0 flex-1">
          {spotlight.isPinned && (
            <button
              type="button"
              onClick={() => onTogglePin(spotlight.identity)}
              className="absolute top-3 left-3 z-20 inline-flex cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-[var(--bg)]/90 px-2.5 py-1 text-[11px] font-semibold text-[var(--ink)] hover:border-[var(--red)]"
            >
              <PinOff className="h-3 w-3 text-[var(--red)]" />
              <span>Unpin</span>
            </button>
          )}
          <ParticipantTile
            trackRef={spotlightTrack}
            hostId={hostId}
            isPinned={spotlight.isPinned}
            onTogglePin={onTogglePin}
          />
        </div>

        {visibleFilmstrip.length > 0 && (
          <div className="flex h-24 shrink-0 snap-x snap-mandatory gap-2.5 overflow-x-auto pb-0.5 md:h-32">
            {visibleFilmstrip.map((trackRef) => (
              <div
                key={`${trackRef.participant.identity}-${trackRef.source}`}
                className="aspect-video h-full shrink-0 snap-start"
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

  // GRID VIEW (Viewport-fitting paginated grid: max 12 desktop, max 4 mobile)
  const { items, currentPage } = paginateTracks(stableTracks, page, pageSize);
  const { cols, rows } = getGridDimensions(items.length, isMobile);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 p-3 md:p-4">
      {returnToPresentationBanner}
      <div
        className="grid min-h-0 flex-1 gap-3"
        style={{
          gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
          gridTemplateRows: `repeat(${rows}, minmax(0, 1fr))`,
        }}
      >
        {items.map((trackRef) => (
          <div
            key={`${trackRef.participant.identity}-${trackRef.source}`}
            className="min-h-0 min-w-0"
          >
            <ParticipantTile
              trackRef={trackRef}
              hostId={hostId}
              isPinned={pinnedIdentity === trackRef.participant.identity}
              onTogglePin={onTogglePin}
              compact={items.length >= 9}
            />
          </div>
        ))}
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

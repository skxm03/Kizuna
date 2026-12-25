import { useEffect, useMemo, useRef, useState } from 'react';
import {
  useParticipants,
  useSpeakingParticipants,
  useTracks,
  useVisualStableUpdate,
} from '@livekit/components-react';
import { Track } from 'livekit-client';
import { ChevronLeft, ChevronRight, PinOff, Users } from 'lucide-react';
import { ParticipantTile } from './participant-tile';
import {
  DESKTOP_PAGE_SIZE,
  MOBILE_PAGE_SIZE,
  getGridDimensions,
  orderFilmstripTracks,
  paginateTracks,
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
}) {
  const isMobile = useIsMobile();
  const pageSize = isMobile ? MOBILE_PAGE_SIZE : DESKTOP_PAGE_SIZE;
  const [page, setPage] = useState(1);

  const participants = useParticipants();
  const rawTracks = useTracks(
    [{ source: Track.Source.Camera, withPlaceholder: true }],
    { onlySubscribed: false }
  );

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

  if (rawTracks.length === 0) {
    return (
      <div className="flex flex-1 items-center justify-center p-4">
        <div className="flex flex-col items-center gap-2 border border-[var(--rule)] bg-[var(--s1)] px-8 py-10 text-center">
          <Users className="h-8 w-8 text-[var(--rule-strong)]" />
          <span className="font-ui text-xs font-medium text-[var(--ink2)]">
            Connecting to room...
          </span>
        </div>
      </div>
    );
  }

  // SPEAKER (SPOTLIGHT) VIEW
  if (layoutMode === 'speaker') {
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
          <div className="flex h-24 shrink-0 gap-2.5 overflow-x-auto pb-0.5 md:h-32">
            {visibleFilmstrip.map((trackRef) => (
              <div
                key={`${trackRef.participant.identity}-${trackRef.source}`}
                className="aspect-video h-full shrink-0"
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
                <span className="font-mono text-sm font-bold">
                  +{overflowCount}
                </span>
                <span className="lbl text-[9px] text-[var(--ink2)]">More</span>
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
            className="flex h-8 w-8 cursor-pointer items-center justify-center border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
            aria-label="Previous page"
          >
            <ChevronLeft className="h-4 w-4" />
          </button>
          <span className="font-mono text-xs text-[var(--ink2)]">
            Page {currentPage} / {totalPages}
          </span>
          <button
            type="button"
            disabled={currentPage >= totalPages}
            onClick={() => setPage(currentPage + 1)}
            className="flex h-8 w-8 cursor-pointer items-center justify-center border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
            aria-label="Next page"
          >
            <ChevronRight className="h-4 w-4" />
          </button>
        </div>
      )}
    </div>
  );
}

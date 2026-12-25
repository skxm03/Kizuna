export const DESKTOP_PAGE_SIZE = 12;
export const MOBILE_PAGE_SIZE = 4;

/**
 * Classifies a participant identity into its Kizuna domain role.
 */
export function resolveParticipantRole(identity, hostId) {
  if (!identity) return 'attendee';
  if (hostId && identity === hostId) return 'host';
  if (identity.startsWith('guest-')) return 'guest';
  return 'attendee';
}

/**
 * Computes optimal (cols, rows) so all tiles on the current page fit cleanly
 * inside the viewport without vertical scrolling (desktop max 12 = 4x3, mobile max 4 = 2x2).
 */
export function getGridDimensions(count, isMobile) {
  if (count <= 1) return { cols: 1, rows: 1 };

  if (isMobile) {
    if (count === 2) return { cols: 1, rows: 2 };
    return { cols: 2, rows: 2 };
  }

  if (count === 2) return { cols: 2, rows: 1 };
  if (count <= 4) return { cols: 2, rows: 2 };
  if (count <= 6) return { cols: 3, rows: 2 };
  if (count <= 9) return { cols: 3, rows: 3 };
  return { cols: 4, rows: 3 };
}

/**
 * Slices a track list into 1-indexed pages, clamping currentPage when peers leave.
 */
export function paginateTracks(tracks, page, pageSize) {
  const safeSize = Math.max(1, pageSize);
  const totalPages = Math.max(1, Math.ceil(tracks.length / safeSize));
  const currentPage = Math.min(Math.max(1, page), totalPages);
  const start = (currentPage - 1) * safeSize;
  return {
    items: tracks.slice(start, start + safeSize),
    currentPage,
    totalPages,
  };
}

function getLastSpokeMs(participant) {
  if (!participant?.lastSpokeAt) return 0;
  return participant.lastSpokeAt instanceof Date
    ? participant.lastSpokeAt.getTime()
    : Number(participant.lastSpokeAt) || 0;
}

/**
 * Determines who belongs on the primary Spotlight stage:
 * 1. Manual pin (if still connected)
 * 2. Sticky active speaker (if still connected)
 * 3. Fallback: most recent remote speaker -> camera-on remote -> earliest remote -> local
 */
export function resolveSpotlightIdentity({ participants, pinnedIdentity, stickyIdentity }) {
  if (!participants || participants.length === 0) {
    return { identity: null, isPinned: false };
  }

  const byId = new Map(participants.map((p) => [p.identity, p]));

  if (pinnedIdentity && byId.has(pinnedIdentity)) {
    return { identity: pinnedIdentity, isPinned: true };
  }

  if (stickyIdentity && byId.has(stickyIdentity)) {
    const sticky = byId.get(stickyIdentity);
    const hasRemotes = participants.some((p) => !p.isLocal);
    // Avoid staying stuck on self once a remote participant joins
    if (!sticky.isLocal || !hasRemotes) {
      return { identity: stickyIdentity, isPinned: false };
    }
  }

  const remotes = participants.filter((p) => !p.isLocal);
  if (remotes.length > 0) {
    const sorted = [...remotes].sort((a, b) => {
      const spokeDiff = getLastSpokeMs(b) - getLastSpokeMs(a);
      if (spokeDiff !== 0) return spokeDiff;
      const camDiff = Number(Boolean(b.isCameraEnabled)) - Number(Boolean(a.isCameraEnabled));
      if (camDiff !== 0) return camDiff;
      return 0;
    });
    return { identity: sorted[0].identity, isPinned: false };
  }

  return { identity: participants[0].identity, isPinned: false };
}

/**
 * Computes whether a new remote active speaker should take over the Spotlight stage,
 * applying anti-thrashing hysteresis (1200ms while current spotlight talks, 400ms on silence).
 */
export function selectSpeakerCandidate({ activeSpeakers, currentSpotlightId, hasRemotes }) {
  if (!activeSpeakers || activeSpeakers.length === 0) return null;

  const topCandidate = hasRemotes
    ? activeSpeakers.find((p) => !p.isLocal)
    : activeSpeakers[0];

  if (!topCandidate || topCandidate.identity === currentSpotlightId) {
    return null;
  }

  const currentStillSpeaking = activeSpeakers.some(
    (p) => p.identity === currentSpotlightId
  );

  return {
    candidateId: topCandidate.identity,
    delayMs: currentStillSpeaking ? 1200 : 400,
  };
}

/**
 * Orders non-spotlight tiles for the Speaker-view filmstrip:
 * speaking remotes -> newest lastSpokeAt -> camera-on -> local last.
 */
export function orderFilmstripTracks(tracks, spotlightIdentity) {
  return tracks
    .filter((t) => t.participant.identity !== spotlightIdentity)
    .sort((a, b) => {
      const pa = a.participant;
      const pb = b.participant;

      if (Boolean(pa.isLocal) !== Boolean(pb.isLocal)) {
        return pa.isLocal ? 1 : -1;
      }
      if (Boolean(pa.isSpeaking) !== Boolean(pb.isSpeaking)) {
        return pb.isSpeaking ? 1 : -1;
      }
      const spokeDiff = getLastSpokeMs(pb) - getLastSpokeMs(pa);
      if (spokeDiff !== 0) return spokeDiff;
      return Number(Boolean(pb.isCameraEnabled)) - Number(Boolean(pa.isCameraEnabled));
    });
}

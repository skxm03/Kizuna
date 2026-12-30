export const DESKTOP_PAGE_SIZE = 12;
export const MOBILE_PAGE_SIZE = 4;
export const AVATAR_TONE_COUNT = 6;

/**
 * Extracts a 2-character monogram so participants sharing a first initial
 * (e.g. "Saksham Saini" vs "Saksham Chan") stay visually distinct.
 */
export function getParticipantInitials(name, identity) {
  const raw = String(name || identity || '').trim();
  if (!raw) return 'P';

  const parts = raw.split(/\s+/).filter(Boolean);
  if (parts.length >= 2) {
    const first = Array.from(parts[0])[0] || '';
    const last = Array.from(parts[parts.length - 1])[0] || '';
    return `${first}${last}`.toUpperCase();
  }

  return Array.from(parts[0]).slice(0, 2).join('').toUpperCase();
}

/**
 * Deterministically maps a participant identity/name to one of the 6 themed
 * mineral avatar token pairs (--av-0..5-{bg,fg}) defined in index.css.
 * Returns null while identity/name are still empty (pre-connect placeholder) so
 * tiles stay neutral instead of flashing an arbitrary empty-string hash color.
 */
export function getParticipantTone(identity, name) {
  const seed = String(identity || name || '').trim();
  if (!seed) return null;
  let hash = 2166136261;
  for (let i = 0; i < seed.length; i += 1) {
    hash ^= seed.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  const index = (hash >>> 0) % AVATAR_TONE_COUNT;
  return {
    index,
    bg: `var(--av-${index}-bg)`,
    fg: `var(--av-${index}-fg)`,
  };
}

/**
 * Classifies an authenticated participant identity into its Kizuna domain role (ADR 0004).
 */
export function resolveParticipantRole(identity, hostId) {
  if (!identity) return 'attendee';
  if (hostId && identity === hostId) return 'host';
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
 * Maintains a stable, non-thrashing visible slot order for both the Side Rail and Grid:
 * - While all eligible participants fit within `maxVisible`, tiles never reorder when people speak.
 * - When more participants exist than `maxVisible`, an off-screen active speaker swaps in-place
 *   with the least-recently-active visible tile (skipping pinned or currently speaking tiles),
 *   keeping every other visible tile anchored in its slot.
 */
export function stabilizeTrackSlots({
  tracks,
  prevIds = [],
  maxVisible,
  excludeIdentity = null,
  pinnedIdentity = null,
}) {
  const eligible = excludeIdentity
    ? tracks.filter((t) => t.participant.identity !== excludeIdentity)
    : [...tracks];

  if (eligible.length === 0) {
    return { tracks: [], visibleIds: [] };
  }

  const limit = Math.max(1, maxVisible);
  const byId = new Map(eligible.map((t) => [t.participant.identity, t]));

  // Initial priority order used only to fill newly vacated slots or rank off-screen candidates.
  const rankTracks = (list) =>
    [...list].sort((a, b) => {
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

  // 1. Preserve existing visible slots for participants still present.
  const visible = [];
  const visibleSet = new Set();
  for (const id of prevIds) {
    if (visible.length >= limit) break;
    if (byId.has(id) && !visibleSet.has(id)) {
      visible.push(id);
      visibleSet.add(id);
    }
  }

  // 2. Fill any open slots up to `limit` without disturbing already-seated tiles.
  if (visible.length < limit) {
    const unseated = rankTracks(
      eligible.filter((t) => !visibleSet.has(t.participant.identity))
    );
    for (const track of unseated) {
      if (visible.length >= limit) break;
      const id = track.participant.identity;
      visible.push(id);
      visibleSet.add(id);
    }
  }

  // 3. Only when there is overflow, swap an off-screen active speaker into the least-active visible slot.
  if (eligible.length > limit) {
    const offScreenSpeakers = rankTracks(
      eligible.filter(
        (t) =>
          !visibleSet.has(t.participant.identity) && Boolean(t.participant.isSpeaking)
      )
    );

    for (const incoming of offScreenSpeakers) {
      const incomingId = incoming.participant.identity;
      let evictIndex = -1;
      let evictScore = Infinity;

      for (let i = 0; i < visible.length; i += 1) {
        const candidate = byId.get(visible[i])?.participant;
        if (!candidate) continue;
        if (candidate.identity === pinnedIdentity || candidate.isSpeaking) continue;

        // Lower score = less active (older lastSpokeAt, camera off, remote/local).
        const spokeMs = getLastSpokeMs(candidate);
        const camBonus = candidate.isCameraEnabled ? 1 : 0;
        const score = spokeMs * 2 + camBonus;
        if (score < evictScore) {
          evictScore = score;
          evictIndex = i;
        }
      }

      if (evictIndex === -1) break;
      visibleSet.delete(visible[evictIndex]);
      visible[evictIndex] = incomingId;
      visibleSet.add(incomingId);
    }
  }

  const offScreen = rankTracks(
    eligible.filter((t) => !visibleSet.has(t.participant.identity))
  );
  const ordered = [
    ...visible.map((id) => byId.get(id)).filter(Boolean),
    ...offScreen,
  ];

  return { tracks: ordered, visibleIds: visible };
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

/**
 * Resolves which stage view to render from the unified layout mode ('grid' | 'sidebar' | 'focus').
 * Grid always renders the tiled grid; Sidebar/Focus show Presentation when a share is active
 * unless the viewer explicitly pinned a participant.
 */
export function resolveStageView({ layoutMode, hasActiveShare, isPersonPinned }) {
  if (layoutMode === 'grid') return 'grid';
  if (hasActiveShare && !isPersonPinned) return 'presentation';
  return 'speaker';
}

/**
 * Stable identifier for a published screen-share track reference.
 */
export function getScreenShareKey(trackRef) {
  if (!trackRef?.participant) return '';
  const sid = trackRef.publication?.trackSid || trackRef.source || 'screen_share';
  return `${trackRef.participant.identity}:${sid}`;
}

/**
 * Picks which active screen share to show on the Presentation stage:
 * 1. Participant's explicit selection (if still active)
 * 2. Newest incoming screen share (if still active)
 * 3. First active screen share
 */
export function resolveActiveScreenShare({
  screenShares,
  selectedShareKey,
  newestShareKey,
}) {
  if (!screenShares || screenShares.length === 0) return null;

  if (selectedShareKey) {
    const selected = screenShares.find((s) => getScreenShareKey(s) === selectedShareKey);
    if (selected) return selected;
  }

  if (newestShareKey) {
    const newest = screenShares.find((s) => getScreenShareKey(s) === newestShareKey);
    if (newest) return newest;
  }

  return screenShares[0];
}

/**
 * Maps screen-capture / LiveKit publish errors to user-facing copy.
 * Returns null when the user simply dismissed the browser picker (no error toast).
 */
export function classifyScreenShareError(err) {
  if (!err) return 'Unable to start screen sharing. Please try again.';

  const name = err.name || '';
  const msg = err.message || '';

  if (name === 'DeviceUnsupportedError' || /getDisplayMedia not supported/i.test(msg)) {
    return 'Screen sharing is not supported in this browser.';
  }

  if (name === 'AbortError') {
    return null;
  }

  if (name === 'NotAllowedError') {
    if (/by system|permissions? policy|disallowed/i.test(msg)) {
      return 'Screen sharing is blocked by system permissions. Enable Screen Recording in your OS privacy settings.';
    }
    // Standard browser picker dismissal
    return null;
  }

  if (err.status === 403 || /permission|insufficient|forbidden/i.test(msg)) {
    return 'Screen sharing is currently restricted by the host.';
  }

  return 'Could not start screen sharing. Check browser permissions and try again.';
}

/**
 * Feature-detects browser screen capture support (hides Share on iOS Safari / insecure HTTP).
 */
export function canBrowserShareScreen(nav = typeof navigator !== 'undefined' ? navigator : undefined) {
  return Boolean(nav?.mediaDevices && typeof nav.mediaDevices.getDisplayMedia === 'function');
}

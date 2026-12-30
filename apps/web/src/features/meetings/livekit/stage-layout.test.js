import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
  resolveParticipantRole,
  getParticipantInitials,
  getParticipantTone,
  AVATAR_TONE_COUNT,
  getGridDimensions,
  paginateTracks,
  resolveSpotlightIdentity,
  selectSpeakerCandidate,
  orderFilmstripTracks,
  stabilizeTrackSlots,
  resolveStageView,
  getScreenShareKey,
  resolveActiveScreenShare,
  classifyScreenShareError,
  canBrowserShareScreen,
} from './stage-layout.js';

describe('resolveParticipantRole', () => {
  it('identifies host and authenticated attendee (ADR 0004)', () => {
    assert.equal(resolveParticipantRole('usr-host-1', 'usr-host-1'), 'host');
    assert.equal(resolveParticipantRole('usr-attendee-2', 'usr-host-1'), 'attendee');
    assert.equal(resolveParticipantRole('', 'usr-host-1'), 'attendee');
  });
});

describe('getParticipantInitials', () => {
  it('builds distinct 2-letter monograms from multi-word and single-word names', () => {
    assert.equal(getParticipantInitials('Saksham Saini', 'u1'), 'SS');
    assert.equal(getParticipantInitials('Saksham Chan', 'u2'), 'SC');
    assert.equal(getParticipantInitials('Alice', 'u3'), 'AL');
    assert.equal(getParticipantInitials('', 'usr-9'), 'US');
    assert.equal(getParticipantInitials('', ''), 'P');
  });
});

describe('getParticipantTone', () => {
  it('deterministically maps participants onto the mineral palette range and returns null when empty', () => {
    const a1 = getParticipantTone('usr-1', 'Saksham Saini');
    const a2 = getParticipantTone('usr-1', 'Saksham Saini');
    assert.deepEqual(a1, a2);
    assert.ok(a1.index >= 0 && a1.index < AVATAR_TONE_COUNT);
    assert.equal(a1.bg, `var(--av-${a1.index}-bg)`);
    assert.equal(a1.fg, `var(--av-${a1.index}-fg)`);
    assert.equal(getParticipantTone('', ''), null);
    assert.equal(getParticipantTone(undefined, undefined), null);
  });
});

describe('getGridDimensions', () => {
  it('computes viewport-fitting desktop grids up to 12 tiles (4x3)', () => {
    assert.deepEqual(getGridDimensions(1, false), { cols: 1, rows: 1 });
    assert.deepEqual(getGridDimensions(2, false), { cols: 2, rows: 1 });
    assert.deepEqual(getGridDimensions(3, false), { cols: 2, rows: 2 });
    assert.deepEqual(getGridDimensions(4, false), { cols: 2, rows: 2 });
    assert.deepEqual(getGridDimensions(5, false), { cols: 3, rows: 2 });
    assert.deepEqual(getGridDimensions(6, false), { cols: 3, rows: 2 });
    assert.deepEqual(getGridDimensions(7, false), { cols: 3, rows: 3 });
    assert.deepEqual(getGridDimensions(9, false), { cols: 3, rows: 3 });
    assert.deepEqual(getGridDimensions(10, false), { cols: 4, rows: 3 });
    assert.deepEqual(getGridDimensions(12, false), { cols: 4, rows: 3 });
  });

  it('computes mobile grids up to 4 tiles (2x2)', () => {
    assert.deepEqual(getGridDimensions(1, true), { cols: 1, rows: 1 });
    assert.deepEqual(getGridDimensions(2, true), { cols: 1, rows: 2 });
    assert.deepEqual(getGridDimensions(3, true), { cols: 2, rows: 2 });
    assert.deepEqual(getGridDimensions(4, true), { cols: 2, rows: 2 });
  });
});

describe('paginateTracks', () => {
  it('slices tracks by 1-indexed page and clamps out-of-range pages', () => {
    const tracks = Array.from({ length: 15 }, (_, i) => ({ id: i + 1 }));

    const p1 = paginateTracks(tracks, 1, 12);
    assert.equal(p1.currentPage, 1);
    assert.equal(p1.totalPages, 2);
    assert.equal(p1.items.length, 12);
    assert.equal(p1.items[0].id, 1);

    const p2 = paginateTracks(tracks, 2, 12);
    assert.equal(p2.currentPage, 2);
    assert.equal(p2.items.length, 3);
    assert.equal(p2.items[0].id, 13);

    // Page shrinks after participants leave
    const clamped = paginateTracks(tracks.slice(0, 5), 3, 12);
    assert.equal(clamped.currentPage, 1);
    assert.equal(clamped.totalPages, 1);
    assert.equal(clamped.items.length, 5);
  });
});

describe('resolveSpotlightIdentity', () => {
  const local = { identity: 'me', isLocal: true, isCameraEnabled: true };
  const alice = { identity: 'alice', isLocal: false, isCameraEnabled: false, lastSpokeAt: new Date(1000) };
  const bob = { identity: 'bob', isLocal: false, isCameraEnabled: true, lastSpokeAt: new Date(2000) };

  it('prioritizes manual pin when pinned participant is still present', () => {
    const res = resolveSpotlightIdentity({
      participants: [local, alice, bob],
      pinnedIdentity: 'alice',
      stickyIdentity: 'bob',
    });
    assert.deepEqual(res, { identity: 'alice', isPinned: true });
  });

  it('falls back to sticky speaker when pin disconnects', () => {
    const res = resolveSpotlightIdentity({
      participants: [local, bob],
      pinnedIdentity: 'alice',
      stickyIdentity: 'bob',
    });
    assert.deepEqual(res, { identity: 'bob', isPinned: false });
  });

  it('falls back to most recent remote speaker, then camera-on remote, then local', () => {
    const bySpoke = resolveSpotlightIdentity({
      participants: [local, alice, bob],
      pinnedIdentity: null,
      stickyIdentity: 'gone',
    });
    assert.deepEqual(bySpoke, { identity: 'bob', isPinned: false });

    const charlie = { identity: 'charlie', isLocal: false, isCameraEnabled: false };
    const dana = { identity: 'dana', isLocal: false, isCameraEnabled: true };
    const byCam = resolveSpotlightIdentity({
      participants: [local, charlie, dana],
      pinnedIdentity: null,
      stickyIdentity: null,
    });
    assert.deepEqual(byCam, { identity: 'dana', isPinned: false });

    const alone = resolveSpotlightIdentity({
      participants: [local],
      pinnedIdentity: null,
      stickyIdentity: null,
    });
    assert.deepEqual(alone, { identity: 'me', isPinned: false });
  });
});

describe('selectSpeakerCandidate', () => {
  const local = { identity: 'me', isLocal: true };
  const alice = { identity: 'alice', isLocal: false };
  const bob = { identity: 'bob', isLocal: false };

  it('ignores silence and ignores local participant when remotes exist', () => {
    assert.equal(
      selectSpeakerCandidate({ activeSpeakers: [], currentSpotlightId: 'alice', hasRemotes: true }),
      null
    );
    assert.equal(
      selectSpeakerCandidate({ activeSpeakers: [local], currentSpotlightId: 'alice', hasRemotes: true }),
      null
    );
  });

  it('uses 1200ms hold when current spotlight is still speaking, and 400ms when silent', () => {
    assert.deepEqual(
      selectSpeakerCandidate({ activeSpeakers: [bob, alice], currentSpotlightId: 'alice', hasRemotes: true }),
      { candidateId: 'bob', delayMs: 1200 }
    );
    assert.deepEqual(
      selectSpeakerCandidate({ activeSpeakers: [bob], currentSpotlightId: 'alice', hasRemotes: true }),
      { candidateId: 'bob', delayMs: 400 }
    );
    assert.equal(
      selectSpeakerCandidate({ activeSpeakers: [alice, bob], currentSpotlightId: 'alice', hasRemotes: true }),
      null
    );
  });
});

describe('orderFilmstripTracks', () => {
  it('excludes spotlight and orders speaking -> lastSpokeAt -> camera -> local last', () => {
    const tracks = [
      { participant: { identity: 'me', isLocal: true, isSpeaking: false, isCameraEnabled: true } },
      { participant: { identity: 'alice', isLocal: false, isSpeaking: false, isCameraEnabled: false, lastSpokeAt: new Date(500) } },
      { participant: { identity: 'bob', isLocal: false, isSpeaking: true, isCameraEnabled: false, lastSpokeAt: new Date(1000) } },
      { participant: { identity: 'spot', isLocal: false, isSpeaking: true, isCameraEnabled: true } },
    ];
    const ordered = orderFilmstripTracks(tracks, 'spot');
    assert.deepEqual(
      ordered.map((t) => t.participant.identity),
      ['bob', 'alice', 'me']
    );
  });
});

describe('resolveStageView', () => {
  it('respects grid mode even while a screen share is active', () => {
    assert.equal(
      resolveStageView({ layoutMode: 'grid', hasActiveShare: true, isPersonPinned: false }),
      'grid'
    );
    assert.equal(
      resolveStageView({ layoutMode: 'grid', hasActiveShare: false, isPersonPinned: false }),
      'grid'
    );
  });

  it('shows presentation in sidebar/focus when sharing unless a person is pinned', () => {
    assert.equal(
      resolveStageView({ layoutMode: 'sidebar', hasActiveShare: true, isPersonPinned: false }),
      'presentation'
    );
    assert.equal(
      resolveStageView({ layoutMode: 'focus', hasActiveShare: true, isPersonPinned: false }),
      'presentation'
    );
    assert.equal(
      resolveStageView({ layoutMode: 'sidebar', hasActiveShare: true, isPersonPinned: true }),
      'speaker'
    );
    assert.equal(
      resolveStageView({ layoutMode: 'sidebar', hasActiveShare: false, isPersonPinned: false }),
      'speaker'
    );
  });
});

describe('resolveActiveScreenShare', () => {
  const shareA = { participant: { identity: 'alice' }, publication: { trackSid: 'TR_A' }, source: 'screen_share' };
  const shareB = { participant: { identity: 'bob' }, publication: { trackSid: 'TR_B' }, source: 'screen_share' };

  it('returns null when no screen shares are active', () => {
    assert.equal(resolveActiveScreenShare({ screenShares: [], selectedShareKey: null, newestShareKey: null }), null);
  });

  it('prefers participant selectedShareKey, then newestShareKey, then first active share', () => {
    const keyA = getScreenShareKey(shareA);
    const keyB = getScreenShareKey(shareB);

    assert.equal(
      resolveActiveScreenShare({ screenShares: [shareA, shareB], selectedShareKey: keyA, newestShareKey: keyB }),
      shareA
    );
    assert.equal(
      resolveActiveScreenShare({ screenShares: [shareA, shareB], selectedShareKey: 'gone', newestShareKey: keyB }),
      shareB
    );
    assert.equal(
      resolveActiveScreenShare({ screenShares: [shareA, shareB], selectedShareKey: null, newestShareKey: 'gone' }),
      shareA
    );
  });
});

describe('classifyScreenShareError', () => {
  it('returns null when user cancels the browser picker', () => {
    assert.equal(classifyScreenShareError({ name: 'NotAllowedError', message: 'Permission denied' }), null);
    assert.equal(classifyScreenShareError({ name: 'AbortError', message: 'User aborted' }), null);
  });

  it('returns actionable message on OS-level or permissions-policy denial', () => {
    const msg = classifyScreenShareError({
      name: 'NotAllowedError',
      message: 'Permission denied by system',
    });
    assert.ok(msg && /system|permission|screen recording/i.test(msg));
  });

  it('handles unsupported browser and generic capture errors', () => {
    const unsupported = classifyScreenShareError({ name: 'DeviceUnsupportedError', message: 'getDisplayMedia not supported' });
    assert.ok(unsupported && /not supported/i.test(unsupported));

    const generic = classifyScreenShareError({ name: 'NotReadableError', message: 'Could not start video source' });
    assert.ok(generic && /screen/i.test(generic));
  });
});

describe('canBrowserShareScreen', () => {
  it('checks navigator.mediaDevices.getDisplayMedia safely', () => {
    assert.equal(canBrowserShareScreen(undefined), false);
    assert.equal(canBrowserShareScreen({}), false);
    assert.equal(canBrowserShareScreen({ mediaDevices: {} }), false);
    assert.equal(canBrowserShareScreen({ mediaDevices: { getDisplayMedia: () => {} } }), true);
  });
});

describe('stabilizeTrackSlots', () => {
  const makeTrack = (identity, overrides = {}) => ({
    participant: {
      identity,
      isLocal: false,
      isSpeaking: false,
      isCameraEnabled: true,
      lastSpokeAt: null,
      ...overrides,
    },
  });

  it('never reorders visible tiles when all participants fit within capacity', () => {
    const initial = [
      makeTrack('alice', { lastSpokeAt: 100 }),
      makeTrack('bob', { lastSpokeAt: 200 }),
      makeTrack('carol', { lastSpokeAt: 50 }),
    ];
    const first = stabilizeTrackSlots({ tracks: initial, prevIds: [], maxVisible: 4 });
    assert.deepEqual(first.visibleIds, ['bob', 'alice', 'carol']);

    // Carol starts speaking — because everyone fits (3 <= 4), order must stay locked
    const nextTracks = [
      makeTrack('alice', { lastSpokeAt: 100 }),
      makeTrack('bob', { lastSpokeAt: 200 }),
      makeTrack('carol', { isSpeaking: true, lastSpokeAt: 500 }),
    ];
    const second = stabilizeTrackSlots({
      tracks: nextTracks,
      prevIds: first.visibleIds,
      maxVisible: 4,
    });
    assert.deepEqual(second.visibleIds, ['bob', 'alice', 'carol']);
  });

  it('swaps an off-screen speaker into the least-recently-active visible slot in-place', () => {
    const tracks = [
      makeTrack('alice', { lastSpokeAt: 300 }),
      makeTrack('bob', { lastSpokeAt: 100 }), // least active visible
      makeTrack('carol', { lastSpokeAt: 400 }),
      makeTrack('dave', { isSpeaking: true, lastSpokeAt: 500 }), // off-screen speaker
    ];
    const result = stabilizeTrackSlots({
      tracks,
      prevIds: ['alice', 'bob', 'carol'],
      maxVisible: 3,
    });
    // Dave replaces Bob at index 1; Alice (0) and Carol (2) stay anchored
    assert.deepEqual(result.visibleIds, ['alice', 'dave', 'carol']);
    assert.equal(result.tracks[3].participant.identity, 'bob');
  });

  it('does not evict a pinned or currently speaking visible participant', () => {
    const tracks = [
      makeTrack('alice', { lastSpokeAt: 10 }), // pinned -> protected
      makeTrack('bob', { isSpeaking: true, lastSpokeAt: 20 }), // speaking -> protected
      makeTrack('carol', { lastSpokeAt: 200 }), // only evictable slot
      makeTrack('dave', { isSpeaking: true, lastSpokeAt: 500 }),
    ];
    const result = stabilizeTrackSlots({
      tracks,
      prevIds: ['alice', 'bob', 'carol'],
      maxVisible: 3,
      pinnedIdentity: 'alice',
    });
    assert.deepEqual(result.visibleIds, ['alice', 'bob', 'dave']);
  });
});

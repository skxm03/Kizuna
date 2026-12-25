import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
  resolveParticipantRole,
  getGridDimensions,
  paginateTracks,
  resolveSpotlightIdentity,
  selectSpeakerCandidate,
  orderFilmstripTracks,
} from './stage-layout.js';

describe('resolveParticipantRole', () => {
  it('identifies host, guest, and authenticated attendee', () => {
    assert.equal(resolveParticipantRole('usr-host-1', 'usr-host-1'), 'host');
    assert.equal(resolveParticipantRole('guest-abc-123', 'usr-host-1'), 'guest');
    assert.equal(resolveParticipantRole('usr-member-2', 'usr-host-1'), 'attendee');
    assert.equal(resolveParticipantRole('', 'usr-host-1'), 'attendee');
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

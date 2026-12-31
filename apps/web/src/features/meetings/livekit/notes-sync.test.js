import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import * as Y from 'yjs';
import { Awareness, encodeAwarenessUpdate } from 'y-protocols/awareness';
import {
  applyRemoteNotesFrame,
  base64ToUint8,
  canUserEditNotes,
  uint8ToBase64,
} from './notes-sync.js';

describe('canUserEditNotes', () => {
  it('blocks everyone including host when notesMode is off', () => {
    assert.equal(
      canUserEditNotes({ notesMode: 'off', isHost: true, editors: ['u1'], currentUserId: 'u1' }),
      false
    );
    assert.equal(
      canUserEditNotes({ notesMode: 'off', isHost: false, editors: ['u2'], currentUserId: 'u2' }),
      false
    );
  });

  it('allows host and explicitly granted editors in host_only mode', () => {
    assert.equal(
      canUserEditNotes({ notesMode: 'host_only', isHost: true, editors: [], currentUserId: 'host' }),
      true
    );
    assert.equal(
      canUserEditNotes({ notesMode: 'host_only', isHost: false, editors: ['u2'], currentUserId: 'u2' }),
      true
    );
    assert.equal(
      canUserEditNotes({ notesMode: 'host_only', isHost: false, editors: ['u2'], currentUserId: 'u3' }),
      false
    );
    assert.equal(
      canUserEditNotes({ notesMode: 'host_only', isHost: false, editors: null, currentUserId: null }),
      false
    );
  });

  it('allows any participant in all mode', () => {
    assert.equal(
      canUserEditNotes({ notesMode: 'all', isHost: false, editors: [], currentUserId: 'u9' }),
      true
    );
  });
});

describe('uint8ToBase64 / base64ToUint8', () => {
  it('roundtrips small and multi-chunk (> 32 KB) binary payloads identically', () => {
    const small = new Uint8Array([0, 1, 2, 127, 128, 254, 255]);
    assert.deepEqual(base64ToUint8(uint8ToBase64(small)), small);

    const large = new Uint8Array(70_000);
    for (let i = 0; i < large.length; i += 1) {
      large[i] = i % 256;
    }
    assert.deepEqual(base64ToUint8(uint8ToBase64(large)), large);
  });
});

describe('applyRemoteNotesFrame (CRDT convergence & sync)', () => {
  it('converges two peers with concurrent edits via notes.update frames', () => {
    const docA = new Y.Doc();
    const docB = new Y.Doc();
    const awA = new Awareness(docA);
    const awB = new Awareness(docB);

    const updatesFromA = [];
    const updatesFromB = [];
    docA.on('update', (u, origin) => {
      if (origin !== 'remote') updatesFromA.push(uint8ToBase64(u));
    });
    docB.on('update', (u, origin) => {
      if (origin !== 'remote') updatesFromB.push(uint8ToBase64(u));
    });

    docA.getText('notes').insert(0, 'Agenda: ');
    docB.getText('notes').insert(0, 'Action items');

    for (const u of updatesFromA) {
      applyRemoteNotesFrame({
        ydoc: docB,
        awareness: awB,
        currentUserId: 'user-b',
        frame: { type: 'notes.update', sender_id: 'user-a', update: u },
      });
    }
    for (const u of updatesFromB) {
      applyRemoteNotesFrame({
        ydoc: docA,
        awareness: awA,
        currentUserId: 'user-a',
        frame: { type: 'notes.update', sender_id: 'user-b', update: u },
      });
    }

    assert.equal(docA.getText('notes').toString(), docB.getText('notes').toString());
    assert.ok(docA.getText('notes').toString().includes('Agenda: '));
    assert.ok(docA.getText('notes').toString().includes('Action items'));

    awA.destroy();
    awB.destroy();
    docA.destroy();
    docB.destroy();
  });

  it('replays notes.sync deltas onto a hydrated snapshot while skipping malformed entries', () => {
    const hostDoc = new Y.Doc();
    hostDoc.getText('notes').insert(0, 'Snapshot line');
    const persistedSnapshotB64 = uint8ToBase64(Y.encodeStateAsUpdate(hostDoc));

    const bufferedDeltas = [];
    hostDoc.on('update', (u) => bufferedDeltas.push(uint8ToBase64(u)));
    hostDoc.getText('notes').insert(13, ' + live delta');

    const lateDoc = new Y.Doc();
    const lateAw = new Awareness(lateDoc);
    Y.applyUpdate(lateDoc, base64ToUint8(persistedSnapshotB64), 'remote');

    applyRemoteNotesFrame({
      ydoc: lateDoc,
      awareness: lateAw,
      currentUserId: 'late-user',
      frame: {
        type: 'notes.sync',
        updates: ['!!!corrupted!!!', ...bufferedDeltas, ''],
      },
    });

    assert.equal(lateDoc.getText('notes').toString(), 'Snapshot line + live delta');

    lateAw.destroy();
    lateDoc.destroy();
    hostDoc.destroy();
  });

  it('suppresses self-echoed notes.update and applies remote notes.awareness cursors', () => {
    const docA = new Y.Doc();
    const docB = new Y.Doc();
    const awA = new Awareness(docA);
    const awB = new Awareness(docB);

    docA.getText('notes').insert(0, 'Hello');
    const updateB64 = uint8ToBase64(Y.encodeStateAsUpdate(docA));

    // Self-echoed update from same user is ignored
    const appliedSelf = applyRemoteNotesFrame({
      ydoc: docB,
      awareness: awB,
      currentUserId: 'user-a',
      frame: { type: 'notes.update', sender_id: 'user-a', update: updateB64 },
    });
    assert.equal(appliedSelf, false);
    assert.equal(docB.getText('notes').toString(), '');

    // Remote awareness from peer populates awareness state
    awA.setLocalStateField('user', { id: 'user-a', name: 'Saksham', color: '#E80C0C' });
    const awBytes = encodeAwarenessUpdate(awA, [docA.clientID]);
    const appliedAw = applyRemoteNotesFrame({
      ydoc: docB,
      awareness: awB,
      currentUserId: 'user-b',
      frame: { type: 'notes.awareness', sender_id: 'user-a', payload: uint8ToBase64(awBytes) },
    });
    assert.equal(appliedAw, true);
    assert.equal(awB.getStates().get(docA.clientID)?.user?.name, 'Saksham');

    awA.destroy();
    awB.destroy();
    docA.destroy();
    docB.destroy();
  });
});

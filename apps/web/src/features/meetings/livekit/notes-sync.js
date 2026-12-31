import * as Y from 'yjs';
import { applyAwarenessUpdate } from 'y-protocols/awareness';

export function canUserEditNotes({ notesMode, isHost, editors, currentUserId }) {
  if (notesMode === 'off') return false;
  if (isHost) return true;
  if (notesMode === 'all') return true;
  if (!currentUserId || !Array.isArray(editors)) return false;
  return editors.includes(currentUserId);
}

export function uint8ToBase64(bytes) {
  let binary = '';
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}

export function base64ToUint8(b64) {
  const binary = atob(b64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

/**
 * Applies an inbound WebSocket notes frame (`notes.sync`, `notes.update`, or
 * `notes.awareness`) to the local Yjs document or Awareness instance.
 * Returns true when state was applied, false when ignored or malformed.
 */
export function applyRemoteNotesFrame({ ydoc, awareness, frame, currentUserId }) {
  if (!frame || !frame.type) return false;

  if (frame.type === 'notes.sync' && Array.isArray(frame.updates)) {
    let appliedAny = false;
    ydoc.transact(() => {
      for (const b64 of frame.updates) {
        if (!b64) continue;
        try {
          Y.applyUpdate(ydoc, base64ToUint8(b64), 'remote');
          appliedAny = true;
        } catch {
          // skip malformed delta
        }
      }
    }, 'remote');
    return appliedAny;
  }

  if (frame.type === 'notes.update' && frame.update) {
    if (frame.sender_id && frame.sender_id === currentUserId) return false;
    try {
      Y.applyUpdate(ydoc, base64ToUint8(frame.update), 'remote');
      return true;
    } catch {
      return false;
    }
  }

  if (frame.type === 'notes.awareness' && frame.payload && awareness) {
    if (frame.sender_id && frame.sender_id === currentUserId) return false;
    try {
      applyAwarenessUpdate(awareness, base64ToUint8(frame.payload), 'remote');
      return true;
    } catch {
      return false;
    }
  }

  return false;
}

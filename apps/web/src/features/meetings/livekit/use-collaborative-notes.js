import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import * as Y from 'yjs';
import {
  Awareness,
  encodeAwarenessUpdate,
  removeAwarenessStates,
} from 'y-protocols/awareness';
import { apiClient } from '@/lib/api-client';
import { getParticipantTone } from './stage-layout';
import {
  applyRemoteNotesFrame,
  base64ToUint8,
  canUserEditNotes,
  uint8ToBase64,
} from './notes-sync';

export { canUserEditNotes };

const SAVE_DEBOUNCE_MS = 4000;

// 6-digit hex mineral accents matching --av-0..5 tile hues (required by Tiptap CollaborationCaret).
const CURSOR_HEX_PALETTE = [
  '#4A77A8', // av-0 slate blue
  '#46885E', // av-1 pine moss
  '#A87938', // av-2 warm ochre
  '#855E99', // av-3 wisteria plum
  '#37858A', // av-4 celadon teal
  '#B55444', // av-5 terracotta
];

/**
 * Deep module managing the room's Yjs CRDT document, Awareness cursors,
 * WebSocket delta relay, and debounced PostgreSQL snapshot persistence.
 */
export function useCollaborativeNotes({
  roomId,
  isHost,
  currentUserId,
  currentUserName,
  notesMode,
  editors,
  onSyncEditors,
  wsStatus,
  sendFrame,
  notesFrameRef,
}) {
  const [isLoaded, setIsLoaded] = useState(false);
  const [saveState, setSaveState] = useState('idle'); // 'idle' | 'saving' | 'saved' | 'error'
  const [collaboratorCount, setCollaboratorCount] = useState(1);

  const canEdit = canUserEditNotes({ notesMode, isHost, editors, currentUserId });
  const canEditRef = useRef(canEdit);
  const sendFrameRef = useRef(sendFrame);
  const getMarkdownRef = useRef(null);
  const lastMarkdownRef = useRef('');
  const dirtyRef = useRef(false);
  const saveTimerRef = useRef(null);
  const isSavingRef = useRef(false);

  useEffect(() => {
    canEditRef.current = canEdit;
  }, [canEdit]);

  useEffect(() => {
    sendFrameRef.current = sendFrame;
  }, [sendFrame]);

  // One Y.Doc + Awareness instance per roomId.
  const { ydoc, awareness, provider } = useMemo(() => {
    const doc = new Y.Doc();
    const aw = new Awareness(doc);
    return { ydoc: doc, awareness: aw, provider: { awareness: aw } };
  }, [roomId]); // eslint-disable-line react-hooks/exhaustive-deps

  const cursorColor = useMemo(() => {
    const tone = getParticipantTone(currentUserId, currentUserName);
    if (tone && Number.isInteger(tone.index)) {
      return CURSOR_HEX_PALETTE[tone.index] || '#E80C0C';
    }
    return '#E80C0C';
  }, [currentUserId, currentUserName]);

  // Set local collaborator identity for cursor flags.
  useEffect(() => {
    awareness.setLocalStateField('user', {
      id: currentUserId || 'me',
      name: currentUserName || 'Participant',
      color: cursorColor,
    });
  }, [awareness, currentUserId, currentUserName, cursorColor]);

  // Track active collaborator count in Notes.
  useEffect(() => {
    const updateCount = () => {
      const states = awareness.getStates();
      setCollaboratorCount(Math.max(1, states.size));
    };
    updateCount();
    awareness.on('change', updateCount);
    return () => awareness.off('change', updateCount);
  }, [awareness]);

  const flushSnapshot = useCallback(async () => {
    if (!roomId || !dirtyRef.current || !canEditRef.current || isSavingRef.current) {
      return;
    }
    if (saveTimerRef.current) {
      window.clearTimeout(saveTimerRef.current);
      saveTimerRef.current = null;
    }
    dirtyRef.current = false;
    isSavingRef.current = true;
    setSaveState('saving');
    try {
      const stateUpdate = Y.encodeStateAsUpdate(ydoc);
      const yjsStateB64 = uint8ToBase64(stateUpdate);
      const contentMarkdown = getMarkdownRef.current
        ? getMarkdownRef.current()
        : lastMarkdownRef.current;
      lastMarkdownRef.current = contentMarkdown;
      await apiClient.put(`/api/v1/meetings/${encodeURIComponent(roomId)}/notes`, {
        yjs_state_b64: yjsStateB64,
        content_markdown: contentMarkdown,
      });
      setSaveState('saved');
    } catch {
      dirtyRef.current = true;
      setSaveState('error');
    } finally {
      isSavingRef.current = false;
    }
  }, [roomId, ydoc]);

  const scheduleSave = useCallback(() => {
    dirtyRef.current = true;
    if (saveTimerRef.current) {
      window.clearTimeout(saveTimerRef.current);
    }
    saveTimerRef.current = window.setTimeout(() => {
      saveTimerRef.current = null;
      flushSnapshot();
    }, SAVE_DEBOUNCE_MS);
  }, [flushSnapshot]);

  // Hydrate initial persisted snapshot from PostgreSQL.
  useEffect(() => {
    if (!roomId || (notesMode === 'off' && !isHost)) {
      setIsLoaded(true);
      return undefined;
    }

    let cancelled = false;
    setIsLoaded(false);

    apiClient
      .get(`/api/v1/meetings/${encodeURIComponent(roomId)}/notes`)
      .then((res) => {
        if (cancelled) return;
        const notes = res.data?.notes;
        if (notes?.yjs_state_b64) {
          try {
            Y.applyUpdate(ydoc, base64ToUint8(notes.yjs_state_b64), 'remote');
          } catch {
            // ignore corrupted snapshot
          }
        }
        if (notes?.content_markdown) {
          lastMarkdownRef.current = notes.content_markdown;
        }
        if (Array.isArray(notes?.editors)) {
          onSyncEditors?.(notes.editors);
        }
      })
      .catch(() => {
        // Non-fatal: fresh empty Y.Doc still works via live WS sync
      })
      .finally(() => {
        if (!cancelled) setIsLoaded(true);
      });

    return () => {
      cancelled = true;
    };
  }, [roomId, notesMode, isHost, ydoc]); // eslint-disable-line react-hooks/exhaustive-deps

  // Request buffered Redis deltas whenever the WebSocket connects / reconnects.
  useEffect(() => {
    if (wsStatus === 'connected' && notesMode !== 'off') {
      sendFrameRef.current?.({ type: 'notes.sync_request' });
    }
  }, [wsStatus, notesMode]);

  // Broadcast local Yjs document edits & awareness cursors over the shared WebSocket.
  useEffect(() => {
    const handleDocUpdate = (update, origin) => {
      if (origin === 'remote') return;
      if (!canEditRef.current) return;
      if (getMarkdownRef.current) {
        lastMarkdownRef.current = getMarkdownRef.current();
      }
      sendFrameRef.current?.({
        type: 'notes.update',
        update: uint8ToBase64(update),
      });
      scheduleSave();
    };

    const handleAwarenessUpdate = ({ added, updated, removed }, origin) => {
      if (origin === 'remote') return;
      const changed = [...added, ...updated, ...removed];
      if (changed.length === 0) return;
      const encoded = encodeAwarenessUpdate(awareness, changed);
      sendFrameRef.current?.({
        type: 'notes.awareness',
        payload: uint8ToBase64(encoded),
      });
    };

    ydoc.on('update', handleDocUpdate);
    awareness.on('update', handleAwarenessUpdate);

    return () => {
      ydoc.off('update', handleDocUpdate);
      awareness.off('update', handleAwarenessUpdate);
    };
  }, [ydoc, awareness, scheduleSave]);

  // Wire inbound WebSocket notes frames into Yjs + Awareness.
  useEffect(() => {
    if (!notesFrameRef) return undefined;

    const handler = (frame) => {
      applyRemoteNotesFrame({ ydoc, awareness, frame, currentUserId });
    };

    notesFrameRef.current = handler;
    return () => {
      if (notesFrameRef.current === handler) {
        notesFrameRef.current = null;
      }
    };
  }, [notesFrameRef, ydoc, awareness, currentUserId]);

  // Flush unsaved snapshot and clear local awareness on teardown.
  useEffect(() => {
    return () => {
      if (saveTimerRef.current) {
        window.clearTimeout(saveTimerRef.current);
        saveTimerRef.current = null;
      }
      if (dirtyRef.current && canEditRef.current) {
        flushSnapshot();
      }
      try {
        removeAwarenessStates(awareness, [ydoc.clientID], 'local');
      } catch {
        // ignore teardown errors
      }
    };
  }, [ydoc, awareness, flushSnapshot]);

  const registerMarkdownSerializer = useCallback((fn) => {
    if (typeof fn === 'function') {
      getMarkdownRef.current = fn;
      return;
    }
    if (getMarkdownRef.current) {
      try {
        lastMarkdownRef.current = getMarkdownRef.current();
      } catch {
        // editor may already be tearing down; keep last captured markdown
      }
    }
    getMarkdownRef.current = null;
  }, []);

  const cursorUser = useMemo(
    () => ({ name: currentUserName || 'Participant', color: cursorColor }),
    [currentUserName, cursorColor]
  );

  return {
    ydoc,
    provider,
    canEdit,
    isLoaded,
    saveState,
    collaboratorCount,
    cursorUser,
    registerMarkdownSerializer,
    flushSnapshot,
  };
}

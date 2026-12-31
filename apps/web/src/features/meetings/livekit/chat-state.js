export const MAX_CHAT_LENGTH = 2000;
export const WS_CLOSE_UNAUTHORIZED = 4001;
export const WS_CLOSE_REMOVED = 4003;
export const WS_CLOSE_MEETING_ENDED = 4004;
export const WS_CLOSE_TOO_MANY_CONNS = 4008;

const MAX_LOCAL_MESSAGES = 500;
const CHAT_GROUP_MAX_MESSAGES = 5;
const CHAT_GROUP_MAX_GAP_MS = 3 * 60_000;
const CHAT_GROUP_MAX_SPAN_MS = 5 * 60_000;

/**
 * Inserts a live chat message deduplicated by id/seq and sorted canonically by server seq.
 * Caps retained in-memory messages so long meetings stay lightweight.
 */
export function mergeChatMessage(messages, incoming) {
  if (!incoming || typeof incoming.seq !== 'number') return messages;

  const exists = messages.some(
    (m) => (incoming.id && m.id === incoming.id) || m.seq === incoming.seq
  );
  if (exists) return messages;

  const next = [...messages, incoming].sort((a, b) => a.seq - b.seq);
  if (next.length > MAX_LOCAL_MESSAGES) {
    return next.slice(next.length - MAX_LOCAL_MESSAGES);
  }
  return next;
}

/**
 * Validates and trims outbound chat message text against the 2,000-char limit.
 */
export function validateChatInput(raw) {
  const content = typeof raw === 'string' ? raw.trim() : '';
  if (!content) {
    return { ok: false, error: null };
  }
  if (Array.from(content).length > MAX_CHAT_LENGTH) {
    return {
      ok: false,
      error: `Message exceeds ${MAX_CHAT_LENGTH.toLocaleString()} character limit.`,
    };
  }
  return { ok: true, content };
}

/**
 * Formats an ISO UTC timestamp into local 24h HH:MM.
 */
export function formatChatTime(sentAt) {
  const date = sentAt ? new Date(sentAt) : new Date();
  if (Number.isNaN(date.getTime())) return '';
  return date.toTimeString().slice(0, 5);
}

function isSameLocalDay(a, b) {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

/**
 * Groups consecutive messages from the same sender (Discord-style) within a
 * per-message gap, total group time span, and max message count.
 */
export function groupChatMessages(
  messages,
  {
    maxMessages = CHAT_GROUP_MAX_MESSAGES,
    maxGapMs = CHAT_GROUP_MAX_GAP_MS,
    maxSpanMs = CHAT_GROUP_MAX_SPAN_MS,
  } = {}
) {
  if (!Array.isArray(messages) || messages.length === 0) return [];

  const groups = [];
  let firstMs = NaN;
  let lastMs = NaN;

  for (const msg of messages) {
    const prevGroup = groups[groups.length - 1];
    const msgDate = msg.sent_at ? new Date(msg.sent_at) : null;
    const msgMs =
      msgDate && !Number.isNaN(msgDate.getTime()) ? msgDate.getTime() : NaN;

    const canAppend =
      prevGroup &&
      msg.sender_id &&
      prevGroup.sender_id === msg.sender_id &&
      prevGroup.sender_role === msg.sender_role &&
      prevGroup.messages.length < maxMessages &&
      Number.isFinite(msgMs) &&
      Number.isFinite(firstMs) &&
      Number.isFinite(lastMs) &&
      msgMs >= lastMs &&
      msgMs - lastMs <= maxGapMs &&
      msgMs - firstMs <= maxSpanMs &&
      isSameLocalDay(new Date(firstMs), msgDate);

    if (canAppend) {
      prevGroup.messages.push(msg);
      lastMs = msgMs;
    } else {
      groups.push({
        key: msg.id || msg.seq,
        sender_id: msg.sender_id,
        sender_name: msg.sender_name,
        sender_role: msg.sender_role,
        sent_at: msg.sent_at,
        messages: [msg],
      });
      firstMs = msgMs;
      lastMs = msgMs;
    }
  }

  return groups;
}

// Static import.meta.env.VITE_API_URL access is required for Vite's build-time replacement;
// optional chaining (import.meta?.env?.VITE_API_URL) bypasses replacement and breaks prod WS URLs.
function getDefaultApiBaseUrl() {
  try {
    return import.meta.env.VITE_API_URL || '';
  } catch {
    return '';
  }
}

/**
 * Builds the room-scoped WebSocket endpoint URL from VITE_API_URL (if configured)
 * or the current window location.
 */
export function buildChatWebSocketURL(
  roomName,
  loc = typeof window !== 'undefined' ? window.location : null,
  apiBaseUrl = getDefaultApiBaseUrl()
) {
  if (!roomName) return '';
  const path = `/ws/meetings/${encodeURIComponent(roomName)}`;
  if (apiBaseUrl) {
    try {
      const parsed = new URL(apiBaseUrl);
      const proto = parsed.protocol === 'https:' ? 'wss:' : 'ws:';
      return `${proto}//${parsed.host}${path}`;
    } catch {
      // Fall back to window.location if apiBaseUrl is relative or malformed
    }
  }
  if (!loc) return '';
  const proto = loc.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${loc.host}${path}`;
}

/**
 * Classifies server-authorized Control Events for the current participant.
 * Returns null for non-control frames or target-scoped frames meant for another user.
 */
export function classifyControlFrame(frame, currentUserId) {
  if (!frame || typeof frame.type !== 'string') return null;

  switch (frame.type) {
    case 'control.participant_muted':
      if (!frame.target_id || frame.target_id !== currentUserId) return null;
      return {
        action: 'muted',
        notice: 'The host muted your microphone. You can unmute yourself anytime.',
      };
    case 'control.participant_removed':
      if (!frame.target_id || frame.target_id !== currentUserId) return null;
      return { action: 'removed' };
    case 'control.meeting_ended':
      return { action: 'meeting_ended' };
    case 'control.screen_share_policy':
      if (typeof frame.allow_screen_share !== 'boolean') return null;
      return {
        action: 'screen_share_policy',
        allowScreenShare: frame.allow_screen_share,
      };
    case 'control.access_mode_policy':
      if (frame.access_mode !== 'open' && frame.access_mode !== 'approval') return null;
      return {
        action: 'access_mode_policy',
        accessMode: frame.access_mode,
      };
    case 'control.notes_policy':
      if (
        frame.notes_mode !== 'off' &&
        frame.notes_mode !== 'host_only' &&
        frame.notes_mode !== 'all'
      ) {
        return null;
      }
      return {
        action: 'notes_policy',
        notesMode: frame.notes_mode,
      };
    case 'control.notes_editor_updated':
      if (!frame.target_id || typeof frame.can_edit_notes !== 'boolean') return null;
      return {
        action: 'notes_editor_updated',
        userId: frame.target_id,
        canEdit: frame.can_edit_notes,
      };
    case 'control.join_requested':
      if (!frame.target_id || frame.target_id !== currentUserId || !frame.requester_id) {
        return null;
      }
      return {
        action: 'join_requested',
        userId: frame.requester_id,
        displayName: frame.requester_name || 'Attendee',
      };
    case 'control.join_request_resolved':
      if (!frame.target_id || frame.target_id !== currentUserId || !frame.requester_id) {
        return null;
      }
      return {
        action: 'join_request_resolved',
        userId: frame.requester_id,
        decision: frame.decision || '',
      };
    default:
      return null;
  }
}

/**
 * Maps terminal WebSocket close codes so the client stops reconnecting and reacts cleanly.
 */
export function classifyTerminalCloseCode(code) {
  switch (code) {
    case WS_CLOSE_REMOVED:
      return 'removed';
    case WS_CLOSE_MEETING_ENDED:
      return 'meeting_ended';
    case WS_CLOSE_UNAUTHORIZED:
      return 'unauthorized';
    case WS_CLOSE_TOO_MANY_CONNS:
      return 'too_many_connections';
    default:
      return null;
  }
}

/**
 * Classifies LiveKit DisconnectReason numeric values into terminal vs recoverable outcomes.
 * livekit-client@2.23.0 emits reason === undefined on reconnect exhaustion and expired tokens,
 * so undefined is explicitly treated as recoverable (ADR 0006).
 */
export function classifyDisconnectReason(reason) {
  switch (reason) {
    case 1: // DisconnectReason.CLIENT_INITIATED
      return 'client_initiated';
    case 2: // DisconnectReason.DUPLICATE_IDENTITY
      return 'duplicate_identity';
    case 4: // DisconnectReason.PARTICIPANT_REMOVED
      return 'removed';
    case 5: // DisconnectReason.ROOM_DELETED
      return 'ended';
    default:
      return 'recoverable';
  }
}

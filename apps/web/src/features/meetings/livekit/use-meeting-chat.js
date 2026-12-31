import { useCallback, useEffect, useRef, useState } from 'react';
import {
  buildChatWebSocketURL,
  classifyControlFrame,
  classifyTerminalCloseCode,
  mergeChatMessage,
  validateChatInput,
} from './chat-state';

const BASE_RECONNECT_MS = 1000;
const MAX_RECONNECT_MS = 15000;

/**
 * Deep WebSocket client module for ephemeral in-meeting chat and Control Events.
 * Handles first-frame Realtime Token authentication, monotonic seq ordering,
 * control event dispatch, unread tracking, jittered exponential reconnect, and React 19 StrictMode teardown.
 */
export function useMeetingChat({
  roomName,
  realtimeToken,
  currentUserId,
  isChatOpen,
  enabled = true,
  onControlEvent,
  onUnreadMessage,
  onNotesFrame,
}) {
  const [messages, setMessages] = useState([]);
  const [status, setStatus] = useState('connecting'); // 'connecting' | 'connected' | 'reconnecting' | 'error'
  const [error, setError] = useState('');
  const [unreadCount, setUnreadCount] = useState(0);

  const wsRef = useRef(null);
  const isChatOpenRef = useRef(isChatOpen);
  const unreadCountRef = useRef(0);
  const currentUserIdRef = useRef(currentUserId);
  const onControlEventRef = useRef(onControlEvent);
  const onUnreadMessageRef = useRef(onUnreadMessage);
  const onNotesFrameRef = useRef(onNotesFrame);
  const errorTimerRef = useRef(null);
  const seenKeysRef = useRef(new Set());

  const clearErrorTimer = useCallback(() => {
    if (errorTimerRef.current) {
      window.clearTimeout(errorTimerRef.current);
      errorTimerRef.current = null;
    }
  }, []);

  useEffect(() => {
    isChatOpenRef.current = isChatOpen;
    if (isChatOpen) {
      unreadCountRef.current = 0;
      setUnreadCount(0);
    }
  }, [isChatOpen]);

  useEffect(() => {
    currentUserIdRef.current = currentUserId;
  }, [currentUserId]);

  useEffect(() => {
    onControlEventRef.current = onControlEvent;
  }, [onControlEvent]);

  useEffect(() => {
    onUnreadMessageRef.current = onUnreadMessage;
  }, [onUnreadMessage]);

  useEffect(() => {
    onNotesFrameRef.current = onNotesFrame;
  }, [onNotesFrame]);

  useEffect(() => {
    seenKeysRef.current = new Set();
    unreadCountRef.current = 0;
    setMessages([]);
    setUnreadCount(0);
  }, [roomName]);

  const showTransientError = useCallback(
    (msg) => {
      setError(msg);
      clearErrorTimer();
      errorTimerRef.current = window.setTimeout(() => {
        setError('');
        errorTimerRef.current = null;
      }, 4000);
    },
    [clearErrorTimer]
  );

  useEffect(() => {
    if (!enabled) {
      clearErrorTimer();
      setStatus('error');
      return undefined;
    }
    if (!roomName || !realtimeToken) {
      clearErrorTimer();
      setStatus('error');
      return undefined;
    }

    let disposed = false;
    let terminalNotified = false;
    let attempt = 0;
    let reconnectTimer = null;

    const notifyTerminalOnce = (action) => {
      if (terminalNotified) return;
      terminalNotified = true;
      onControlEventRef.current?.({ action });
    };

    const connect = () => {
      if (disposed) return;

      const url = buildChatWebSocketURL(roomName);
      if (!url) return;

      setStatus(attempt === 0 ? 'connecting' : 'reconnecting');

      const ws = new WebSocket(url);
      wsRef.current = ws;

      ws.onopen = () => {
        if (disposed) {
          ws.close();
          return;
        }
        // First-frame auth keeps Realtime Token out of URLs and proxy logs (ADR 0004)
        ws.send(JSON.stringify({ type: 'auth', token: realtimeToken }));
      };

      ws.onmessage = (event) => {
        if (disposed) return;
        let frame;
        try {
          frame = JSON.parse(event.data);
        } catch {
          return;
        }

        if (frame.type === 'auth.ok') {
          attempt = 0;
          clearErrorTimer();
          setStatus('connected');
          setError('');
          return;
        }

        const control = classifyControlFrame(frame, currentUserIdRef.current);
        if (control) {
          if (control.action === 'removed' || control.action === 'meeting_ended') {
            notifyTerminalOnce(control.action);
          } else {
            onControlEventRef.current?.(control);
          }
          return;
        }

        if (
          frame.type === 'notes.sync' ||
          frame.type === 'notes.update' ||
          frame.type === 'notes.awareness'
        ) {
          onNotesFrameRef.current?.(frame);
          return;
        }

        if (frame.type === 'chat.message') {
          const key = frame.id ? `id:${frame.id}` : `seq:${frame.seq}`;
          const isNew = !seenKeysRef.current.has(key);
          if (isNew) {
            seenKeysRef.current.add(key);
            if (seenKeysRef.current.size > 1000) {
              const first = seenKeysRef.current.values().next().value;
              seenKeysRef.current.delete(first);
            }
          }
          setMessages((prev) => mergeChatMessage(prev, frame));
          if (
            isNew &&
            !isChatOpenRef.current &&
            frame.sender_id &&
            frame.sender_id !== currentUserIdRef.current
          ) {
            // Ping only on 0 -> 1 unread; subsequent messages update badge silently until Chat opens
            const isFirstUnread = unreadCountRef.current === 0;
            unreadCountRef.current += 1;
            setUnreadCount(unreadCountRef.current);
            if (isFirstUnread) {
              onUnreadMessageRef.current?.(frame);
            }
          }
          return;
        }

        if (frame.type === 'error') {
          if (frame.code === 'notes_read_only' || frame.code === 'notes_disabled') {
            onNotesFrameRef.current?.(frame);
            return;
          }
          showTransientError(frame.message || 'Chat error');
        }
      };

      ws.onclose = (event) => {
        if (wsRef.current === ws) {
          wsRef.current = null;
        }
        if (disposed) return;

        const terminal = classifyTerminalCloseCode(event.code);
        if (terminal === 'removed') {
          clearErrorTimer();
          setStatus('error');
          notifyTerminalOnce('removed');
          return;
        }

        if (terminal === 'meeting_ended') {
          clearErrorTimer();
          setStatus('error');
          notifyTerminalOnce('meeting_ended');
          return;
        }

        if (terminal === 'unauthorized') {
          clearErrorTimer();
          setStatus('error');
          setError('Chat session unauthorized. Rejoin the meeting to reconnect.');
          return;
        }

        if (terminal === 'too_many_connections') {
          clearErrorTimer();
          setStatus('error');
          setError('Too many active chat connections. Close extra tabs and rejoin.');
          return;
        }

        setStatus('reconnecting');
        const delay = Math.min(
          MAX_RECONNECT_MS,
          BASE_RECONNECT_MS * 2 ** attempt
        );
        const jitter = Math.floor(Math.random() * 400);
        attempt += 1;
        reconnectTimer = window.setTimeout(connect, delay + jitter);
      };

      ws.onerror = () => {
        // Browser always follows onerror with onclose; let onclose drive backoff
      };
    };

    connect();

    return () => {
      disposed = true;
      if (reconnectTimer) window.clearTimeout(reconnectTimer);
      clearErrorTimer();
      const active = wsRef.current;
      wsRef.current = null;
      if (active && active.readyState <= WebSocket.OPEN) {
        active.close(1000, 'leaving meeting');
      }
    };
  }, [roomName, realtimeToken, enabled, clearErrorTimer, showTransientError]);

  const sendMessage = useCallback(
    (rawContent) => {
      const check = validateChatInput(rawContent);
      if (!check.ok) {
        if (check.error) showTransientError(check.error);
        return false;
      }

      const ws = wsRef.current;
      if (!ws || ws.readyState !== WebSocket.OPEN || status !== 'connected') {
        showTransientError('Chat is reconnecting. Please try again in a moment.');
        return false;
      }

      ws.send(JSON.stringify({ type: 'chat.send', content: check.content }));
      setError('');
      return true;
    },
    [status, showTransientError]
  );

  const sendFrame = useCallback((frame) => {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      return false;
    }
    try {
      ws.send(JSON.stringify(frame));
      return true;
    } catch {
      return false;
    }
  }, []);

  return {
    messages,
    status,
    error,
    unreadCount,
    sendMessage,
    sendFrame,
  };
}

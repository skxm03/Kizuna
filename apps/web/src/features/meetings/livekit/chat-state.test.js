import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
  MAX_CHAT_LENGTH,
  WS_CLOSE_REMOVED,
  WS_CLOSE_MEETING_ENDED,
  mergeChatMessage,
  validateChatInput,
  buildChatWebSocketURL,
  classifyControlFrame,
  classifyTerminalCloseCode,
  classifyDisconnectReason,
} from './chat-state.js';
import { sanitizeRedirectPath } from '../../auth/auth-redirect.js';

describe('mergeChatMessage', () => {
  it('orders incoming messages canonically by seq and deduplicates by id', () => {
    let list = [];
    list = mergeChatMessage(list, { id: 'm2', seq: 2, content: 'second' });
    list = mergeChatMessage(list, { id: 'm1', seq: 1, content: 'first' });
    list = mergeChatMessage(list, { id: 'm2', seq: 2, content: 'second' });
    list = mergeChatMessage(list, { id: 'm3', seq: 3, content: 'third' });

    assert.deepEqual(
      list.map((m) => m.seq),
      [1, 2, 3]
    );
  });
});

describe('validateChatInput', () => {
  it('trims valid messages and rejects empty or oversized input', () => {
    assert.deepEqual(validateChatInput('   hello  '), { ok: true, content: 'hello' });
    assert.deepEqual(validateChatInput('   \n '), { ok: false, error: null });

    const tooLong = validateChatInput('a'.repeat(MAX_CHAT_LENGTH + 1));
    assert.equal(tooLong.ok, false);
    assert.ok(tooLong.error && /2,000|2000/.test(tooLong.error));
  });
});

describe('buildChatWebSocketURL', () => {
  it('uses wss for https and ws for http with encoded room name', () => {
    assert.equal(
      buildChatWebSocketURL('abc-defg-hij', { protocol: 'https:', host: 'kizuna.app' }),
      'wss://kizuna.app/ws/meetings/abc-defg-hij'
    );
    assert.equal(
      buildChatWebSocketURL('abc-defg-hij', { protocol: 'http:', host: 'localhost:5173' }),
      'ws://localhost:5173/ws/meetings/abc-defg-hij'
    );
    assert.equal(
      buildChatWebSocketURL(
        'abc-defg-hij',
        { protocol: 'https:', host: 'app.kizuna.app' },
        'https://api.kizuna.app'
      ),
      'wss://api.kizuna.app/ws/meetings/abc-defg-hij'
    );
  });
});

describe('sanitizeRedirectPath', () => {
  it('allows safe internal paths and rejects open redirects', () => {
    assert.equal(sanitizeRedirectPath('/meetings/abc-defg-hij'), '/meetings/abc-defg-hij');
    assert.equal(sanitizeRedirectPath('https://evil.com'), null);
    assert.equal(sanitizeRedirectPath('//evil.com/meetings/abc'), null);
    assert.equal(sanitizeRedirectPath('/\\evil.com'), null);
    assert.equal(sanitizeRedirectPath('/login'), null);
    assert.equal(sanitizeRedirectPath(''), null);
  });
});

describe('classifyControlFrame', () => {
  it('classifies mute and removal frames only for the targeted user', () => {
    const muteForMe = classifyControlFrame(
      { type: 'control.participant_muted', target_id: 'usr_1' },
      'usr_1'
    );
    assert.equal(muteForMe?.action, 'muted');
    assert.ok(muteForMe?.notice);

    assert.equal(
      classifyControlFrame(
        { type: 'control.participant_muted', target_id: 'usr_other' },
        'usr_1'
      ),
      null
    );

    assert.deepEqual(
      classifyControlFrame(
        { type: 'control.participant_removed', target_id: 'usr_1' },
        'usr_1'
      ),
      { action: 'removed' }
    );
    assert.equal(
      classifyControlFrame(
        { type: 'control.participant_removed', target_id: 'usr_other' },
        'usr_1'
      ),
      null
    );
    assert.equal(
      classifyControlFrame({ type: 'control.participant_muted' }, 'usr_1'),
      null
    );
    assert.equal(
      classifyControlFrame({ type: 'control.participant_removed', target_id: '' }, 'usr_1'),
      null
    );
  });

  it('classifies meeting_ended and screen_share_policy for all participants', () => {
    assert.deepEqual(
      classifyControlFrame({ type: 'control.meeting_ended' }, 'usr_1'),
      { action: 'meeting_ended' }
    );
    assert.deepEqual(
      classifyControlFrame(
        { type: 'control.screen_share_policy', allow_screen_share: false },
        'usr_1'
      ),
      { action: 'screen_share_policy', allowScreenShare: false }
    );
    assert.deepEqual(
      classifyControlFrame(
        { type: 'control.access_mode_policy', access_mode: 'approval' },
        'usr_1'
      ),
      { action: 'access_mode_policy', accessMode: 'approval' }
    );
    assert.deepEqual(
      classifyControlFrame(
        { type: 'control.notes_policy', notes_mode: 'off' },
        'usr_1'
      ),
      { action: 'notes_policy', notesMode: 'off' }
    );
    assert.deepEqual(
      classifyControlFrame(
        { type: 'control.notes_editor_updated', target_id: 'usr_2', can_edit_notes: true },
        'usr_1'
      ),
      { action: 'notes_editor_updated', userId: 'usr_2', canEdit: true }
    );
    assert.deepEqual(
      classifyControlFrame(
        {
          type: 'control.join_requested',
          target_id: 'usr_host',
          requester_id: 'usr_2',
          requester_name: 'Alice',
        },
        'usr_host'
      ),
      { action: 'join_requested', userId: 'usr_2', displayName: 'Alice' }
    );
    assert.equal(
      classifyControlFrame(
        {
          type: 'control.join_requested',
          target_id: 'usr_host',
          requester_id: 'usr_2',
          requester_name: 'Alice',
        },
        'usr_other'
      ),
      null
    );
    assert.equal(
      classifyControlFrame({ type: 'chat.message', content: 'hi' }, 'usr_1'),
      null
    );
  });

  it('rejects malformed policy enums and routes join_request_resolved only to target host', () => {
    assert.equal(
      classifyControlFrame({ type: 'control.notes_policy', notes_mode: 'chaos' }, 'usr_1'),
      null
    );
    assert.equal(
      classifyControlFrame({ type: 'control.access_mode_policy', access_mode: 'public' }, 'usr_1'),
      null
    );
    assert.equal(
      classifyControlFrame(
        { type: 'control.notes_editor_updated', target_id: 'usr_2', can_edit_notes: 'yes' },
        'usr_1'
      ),
      null
    );
    assert.deepEqual(
      classifyControlFrame(
        { type: 'control.join_requested', target_id: 'usr_host', requester_id: 'usr_2' },
        'usr_host'
      ),
      { action: 'join_requested', userId: 'usr_2', displayName: 'Attendee' }
    );
    assert.deepEqual(
      classifyControlFrame(
        {
          type: 'control.join_request_resolved',
          target_id: 'usr_host',
          requester_id: 'usr_2',
          decision: 'approved',
        },
        'usr_host'
      ),
      { action: 'join_request_resolved', userId: 'usr_2', decision: 'approved' }
    );
    assert.equal(
      classifyControlFrame(
        {
          type: 'control.join_request_resolved',
          target_id: 'usr_host',
          requester_id: 'usr_2',
          decision: 'approved',
        },
        'usr_other'
      ),
      null
    );
  });
});

describe('classifyTerminalCloseCode', () => {
  it('maps 4003/4004/4001/4008 to terminal reasons and returns null for transient closes', () => {
    assert.equal(classifyTerminalCloseCode(WS_CLOSE_REMOVED), 'removed');
    assert.equal(classifyTerminalCloseCode(WS_CLOSE_MEETING_ENDED), 'meeting_ended');
    assert.equal(classifyTerminalCloseCode(4001), 'unauthorized');
    assert.equal(classifyTerminalCloseCode(4008), 'too_many_connections');
    assert.equal(classifyTerminalCloseCode(1006), null);
  });
});

describe('classifyDisconnectReason', () => {
  it('separates terminal reasons from recoverable disconnects including undefined', () => {
    assert.equal(classifyDisconnectReason(1), 'client_initiated');
    assert.equal(classifyDisconnectReason(5), 'ended');
    assert.equal(classifyDisconnectReason(4), 'removed');
    assert.equal(classifyDisconnectReason(2), 'duplicate_identity');

    // Reconnect exhaustion & expired token emit reason === undefined in livekit-client@2.23.0
    assert.equal(classifyDisconnectReason(undefined), 'recoverable');
    assert.equal(classifyDisconnectReason(0), 'recoverable');
    assert.equal(classifyDisconnectReason(7), 'recoverable');
    assert.equal(classifyDisconnectReason(9), 'recoverable');
    assert.equal(classifyDisconnectReason(10), 'recoverable');
    assert.equal(classifyDisconnectReason(14), 'recoverable');
    assert.equal(classifyDisconnectReason(15), 'recoverable');
  });
});

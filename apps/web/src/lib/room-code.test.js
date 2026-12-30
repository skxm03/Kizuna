import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { formatRoomCodeInput } from './room-code.js';

describe('formatRoomCodeInput', () => {
  it('formats 10-character room codes into 3-4-3 hyphenated lowercase in real time', () => {
    assert.equal(formatRoomCodeInput('a'), 'a');
    assert.equal(formatRoomCodeInput('abc'), 'abc');
    assert.equal(formatRoomCodeInput('abcd', 'abc'), 'abc-d');
    assert.equal(formatRoomCodeInput('abcdefg', 'abcdef'), 'abc-defg');
    assert.equal(formatRoomCodeInput('abcdefgh', 'abc-defg'), 'abc-defg-h');
    assert.equal(formatRoomCodeInput('abcdefghij', 'abc-defg-hi'), 'abc-defg-hij');
  });

  it('lowercases uppercase letters and normalizes spaces', () => {
    assert.equal(formatRoomCodeInput('Abcdefghij'), 'abc-defg-hij');
    assert.equal(formatRoomCodeInput('ABC DEFG HIJ'), 'abc-defg-hij');
  });

  it('does not re-insert hyphen when backspacing past a boundary', () => {
    assert.equal(formatRoomCodeInput('abc', 'abc-'), 'abc');
    assert.equal(formatRoomCodeInput('abc-defg', 'abc-defg-'), 'abc-defg');
  });

  it('leaves pasted meeting URLs, invite links, and UUIDs untouched', () => {
    const meetingUrl = 'https://kizuna.devclubxnst.com/meetings/abc-defg-hij';
    const inviteUrl = 'https://kizuna.devclubxnst.com/invite/tok_12345';
    const uuid = '11111111-1111-4111-8111-111111111111';
    assert.equal(formatRoomCodeInput(meetingUrl), meetingUrl);
    assert.equal(formatRoomCodeInput(inviteUrl), inviteUrl);
    assert.equal(formatRoomCodeInput(uuid), uuid);
  });
});

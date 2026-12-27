import test from 'node:test';
import assert from 'node:assert/strict';
import { normalizeApiError, parseInviteEmails } from './api-error.js';

test('normalizeApiError maps backend JSON envelope and request_id', () => {
  const res = normalizeApiError({
    response: {
      status: 410,
      headers: { 'x-request-id': 'req-abc' },
      data: { error: 'invitation_revoked', message: 'this invitation has been revoked by the host' },
    },
  });

  assert.equal(res.code, 'invitation_revoked');
  assert.equal(res.message, 'this invitation has been revoked by the host');
  assert.equal(res.status, 410);
  assert.equal(res.retryable, false);
  assert.equal(res.requestId, 'req-abc');
});

test('normalizeApiError marks 429, 5xx, timeouts, and network drops retryable', () => {
  const rateLimited = normalizeApiError({ response: { status: 429, data: {} } });
  assert.equal(rateLimited.code, 'rate_limited');
  assert.equal(rateLimited.retryable, true);

  const serverErr = normalizeApiError({ response: { status: 502, data: { error: 'meeting_service_unavailable', message: 'try again' } } });
  assert.equal(serverErr.code, 'meeting_service_unavailable');
  assert.equal(serverErr.retryable, true);

  const timeout = normalizeApiError({ code: 'ECONNABORTED' });
  assert.equal(timeout.code, 'request_timeout');
  assert.equal(timeout.retryable, true);

  const offline = normalizeApiError(new Error('Network Error'));
  assert.equal(offline.code, 'network_error');
  assert.equal(offline.retryable, true);
});

test('parseInviteEmails deduplicates, separates invalid entries, and caps batch size', () => {
  const parsed = parseInviteEmails('Alice@Club.edu, alice@club.edu\nbob@club.edu; not-an-email', 2);
  assert.deepEqual(parsed.emails, ['alice@club.edu', 'bob@club.edu']);
  assert.deepEqual(parsed.invalid, ['not-an-email']);
  assert.equal(parsed.truncated, 0);

  const capped = parseInviteEmails('a@x.com b@x.com c@x.com', 2);
  assert.deepEqual(capped.emails, ['a@x.com', 'b@x.com']);
  assert.equal(capped.truncated, 1);
});

import test from 'node:test';
import assert from 'node:assert/strict';
import {
  buildGoogleCalendarUrl,
  combineLocalDateTimeToIso,
  getDefaultScheduleInputs,
} from './calendar.js';

test('getDefaultScheduleInputs rounds up to next 30-minute boundary at least 15m ahead', () => {
  const sample = new Date(2027, 0, 15, 10, 5, 0, 0);
  const res = getDefaultScheduleInputs(sample);
  assert.equal(res.date, '2027-01-15');
  assert.equal(res.time, '10:30');

  const sample2 = new Date(2027, 0, 15, 10, 20, 0, 0);
  const res2 = getDefaultScheduleInputs(sample2);
  assert.equal(res2.date, '2027-01-15');
  assert.equal(res2.time, '11:00');
});

test('combineLocalDateTimeToIso validates date/time and rejects impossible dates', () => {
  const iso = combineLocalDateTimeToIso('2027-01-15', '14:30');
  assert.ok(iso && iso.endsWith('Z'));
  assert.equal(combineLocalDateTimeToIso('2027-02-31', '14:30'), null);
  assert.equal(combineLocalDateTimeToIso('', '14:30'), null);
});

test('buildGoogleCalendarUrl constructs valid Google Calendar template URL', () => {
  const url = buildGoogleCalendarUrl({
    title: 'Design Sync',
    scheduledFor: '2027-01-15T14:30:00Z',
    durationMinutes: 45,
    joinUrl: 'https://kizuna.app/meetings/abc-defg-hij',
    roomName: 'abc-defg-hij',
  });
  const parsed = new URL(url);
  assert.equal(parsed.origin, 'https://calendar.google.com');
  assert.equal(parsed.pathname, '/calendar/render');
  assert.equal(parsed.searchParams.get('action'), 'TEMPLATE');
  assert.equal(parsed.searchParams.get('text'), 'Design Sync');
  assert.equal(parsed.searchParams.get('dates'), '20270115T143000Z/20270115T151500Z');
  assert.equal(parsed.searchParams.get('location'), 'https://kizuna.app/meetings/abc-defg-hij');
});

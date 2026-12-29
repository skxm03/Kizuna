function pad2(n) {
  return String(n).padStart(2, '0');
}

function toUtcCalendarStamp(date) {
  return (
    date.getUTCFullYear() +
    pad2(date.getUTCMonth() + 1) +
    pad2(date.getUTCDate()) +
    'T' +
    pad2(date.getUTCHours()) +
    pad2(date.getUTCMinutes()) +
    pad2(date.getUTCSeconds()) +
    'Z'
  );
}

/**
 * Formats a Date as local YYYY-MM-DD for <input type="date">.
 */
export function formatLocalDateInput(date = new Date()) {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
}

function formatLocalTimeInput(date = new Date()) {
  return `${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

/**
 * Returns default local date/time inputs rounded up to the next 30-minute slot
 * at least 15 minutes from now.
 */
export function getDefaultScheduleInputs(now = new Date()) {
  const target = new Date(now.getTime() + 15 * 60 * 1000);
  target.setSeconds(0, 0);
  const remainder = target.getMinutes() % 30;
  if (remainder !== 0) {
    target.setMinutes(target.getMinutes() + (30 - remainder));
  }
  return {
    date: formatLocalDateInput(target),
    time: formatLocalTimeInput(target),
  };
}

/**
 * Combines local YYYY-MM-DD and HH:MM strings into an ISO-8601 UTC timestamp.
 */
export function combineLocalDateTimeToIso(dateStr, timeStr) {
  if (!dateStr || !timeStr) return null;
  const dateMatch = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateStr.trim());
  const timeMatch = /^(\d{2}):(\d{2})$/.exec(timeStr.trim());
  if (!dateMatch || !timeMatch) return null;

  const year = Number(dateMatch[1]);
  const month = Number(dateMatch[2]);
  const day = Number(dateMatch[3]);
  const hour = Number(timeMatch[1]);
  const minute = Number(timeMatch[2]);

  const local = new Date(year, month - 1, day, hour, minute, 0, 0);
  if (
    Number.isNaN(local.getTime()) ||
    local.getFullYear() !== year ||
    local.getMonth() !== month - 1 ||
    local.getDate() !== day ||
    local.getHours() !== hour ||
    local.getMinutes() !== minute
  ) {
    return null;
  }
  return local.toISOString();
}

/**
 * Formats an ISO timestamp into a concise local date & time label.
 */
export function formatScheduledDateTime(isoString) {
  if (!isoString) return '';
  const date = new Date(isoString);
  if (Number.isNaN(date.getTime())) return '';
  return date.toLocaleString(undefined, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  });
}

/**
 * Formats a past meeting timestamp for editorial ledger scanning
 * ("Today, 11:20 PM" / "Yesterday, 11:20 PM" / "29 Dec, 11:20 PM" / "29 Dec 2025").
 */
export function formatPastMeetingDate(isoString, now = new Date()) {
  if (!isoString) return '';
  const date = new Date(isoString);
  if (Number.isNaN(date.getTime())) return '';

  const startOfDay = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const dayDiff = Math.round((startOfDay(now) - startOfDay(date)) / 86400000);
  const timeStr = date.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
  });

  if (dayDiff === 0) return `Today, ${timeStr}`;
  if (dayDiff === 1) return `Yesterday, ${timeStr}`;

  if (date.getFullYear() === now.getFullYear()) {
    const dayMonth = date.toLocaleDateString(undefined, {
      day: 'numeric',
      month: 'short',
    });
    return `${dayMonth}, ${timeStr}`;
  }

  return date.toLocaleDateString(undefined, {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  });
}

/**
 * Computes human-readable elapsed duration between startedAt and endedAt.
 * Returns null if either timestamp is missing/invalid or endedAt precedes startedAt.
 */
export function formatMeetingDuration(startedAt, endedAt) {
  if (!startedAt || !endedAt) return null;
  const startMs = new Date(startedAt).getTime();
  const endMs = new Date(endedAt).getTime();
  if (Number.isNaN(startMs) || Number.isNaN(endMs) || endMs < startMs) return null;

  const totalMinutes = Math.round((endMs - startMs) / 60000);
  if (totalMinutes < 1) return '< 1 min';
  if (totalMinutes < 60) return `${totalMinutes} min`;

  const hours = Math.floor(totalMinutes / 60);
  const mins = totalMinutes % 60;
  return mins === 0 ? `${hours}h` : `${hours}h ${mins}m`;
}

/**
 * Builds a pre-populated Google Calendar "Add event" URL for a scheduled meeting.
 */
export function buildGoogleCalendarUrl({
  title,
  scheduledFor,
  durationMinutes = 60,
  joinUrl,
  roomName,
}) {
  if (!scheduledFor) return '';
  const start = new Date(scheduledFor);
  if (Number.isNaN(start.getTime())) return '';
  const mins = Number(durationMinutes) > 0 ? Number(durationMinutes) : 60;
  const end = new Date(start.getTime() + mins * 60 * 1000);

  const detailsParts = ['Join Kizuna meeting:'];
  if (joinUrl) detailsParts.push(joinUrl);
  if (roomName) detailsParts.push(`Room: ${roomName}`);

  const params = new URLSearchParams({
    action: 'TEMPLATE',
    text: title || 'Kizuna Meeting',
    dates: `${toUtcCalendarStamp(start)}/${toUtcCalendarStamp(end)}`,
    details: detailsParts.join('\n'),
  });
  if (joinUrl) {
    params.set('location', joinUrl);
  }
  return `https://calendar.google.com/calendar/render?${params.toString()}`;
}

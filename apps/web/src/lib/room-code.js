/**
 * Auto-formats a room code as the user types (e.g. "abcdefghij" -> "abc-defg-hij")
 * while leaving pasted URLs, invite paths, and UUIDs untouched.
 */
export function formatRoomCodeInput(rawValue, prevValue = '') {
  if (!rawValue) return '';

  // Leave URLs, invite paths, and UUID-length strings untouched.
  if (/[/:.?#]/.test(rawValue) || rawValue.length > 14) {
    return rawValue;
  }

  const isDeleting = rawValue.length < prevValue.length;
  const cleaned = rawValue.toLowerCase().replace(/[^a-z0-9]/g, '').slice(0, 10);
  if (cleaned.length === 0) return '';

  if (cleaned.length <= 3) {
    if (!isDeleting && cleaned.length === 3 && rawValue.endsWith('-')) {
      return `${cleaned}-`;
    }
    return cleaned;
  }

  if (cleaned.length <= 7) {
    if (!isDeleting && cleaned.length === 7 && rawValue.endsWith('-')) {
      return `${cleaned.slice(0, 3)}-${cleaned.slice(3)}-`;
    }
    return `${cleaned.slice(0, 3)}-${cleaned.slice(3)}`;
  }

  return `${cleaned.slice(0, 3)}-${cleaned.slice(3, 7)}-${cleaned.slice(7)}`;
}

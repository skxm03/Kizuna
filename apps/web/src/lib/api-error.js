const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
export const MAX_INVITE_BATCH = 20;

/**
 * Normalizes Axios, network, and backend error payloads into a consistent UI shape.
 */
export function normalizeApiError(err, fallback = 'Something went wrong. Please try again.') {
  if (!err) {
    return {
      code: 'unknown_error',
      message: fallback,
      status: 0,
      retryable: false,
      requestId: '',
    };
  }

  const response = err.response;
  const status = response?.status || 0;
  const data = response?.data;
  const headers = response?.headers || {};
  const requestId =
    (typeof data?.request_id === 'string' && data.request_id) ||
    headers['x-request-id'] ||
    headers['X-Request-ID'] ||
    '';

  if (!response) {
    const isTimeout = err.code === 'ECONNABORTED';
    return {
      code: isTimeout ? 'request_timeout' : 'network_error',
      message: isTimeout
        ? 'The request timed out. Check your connection and try again.'
        : 'Unable to reach Kizuna right now. Check your connection and try again.',
      status: 0,
      retryable: true,
      requestId,
    };
  }

  const backendCode =
    (typeof data?.error === 'string' && data.error) ||
    (typeof data?.code === 'string' && data.code) ||
    '';
  const backendMessage = typeof data?.message === 'string' && data.message.trim() ? data.message.trim() : '';

  if (status === 429) {
    return {
      code: backendCode || 'rate_limited',
      message: backendMessage || 'Too many requests. Wait a moment and try again.',
      status,
      retryable: true,
      requestId,
    };
  }

  if (status >= 500) {
    return {
      code: backendCode || 'server_error',
      message: backendMessage || 'The server encountered a temporary error. Please try again.',
      status,
      retryable: true,
      requestId,
    };
  }

  return {
    code: backendCode || `http_${status}`,
    message: backendMessage || fallback,
    status,
    retryable: false,
    requestId,
  };
}

/**
 * Splits free-form text (commas, newlines, semicolons, spaces) into deduplicated emails.
 */
export function parseInviteEmails(rawText, maxBatch = MAX_INVITE_BATCH) {
  if (typeof rawText !== 'string' || !rawText.trim()) {
    return { emails: [], invalid: [], truncated: 0 };
  }

  const tokens = rawText
    .split(/[\s,;]+/)
    .map((part) => part.trim())
    .filter(Boolean);

  const seen = new Set();
  const valid = [];
  const invalid = [];

  for (const token of tokens) {
    const normalized = token.toLowerCase();
    if (!EMAIL_PATTERN.test(normalized) || normalized.length > 254) {
      if (!invalid.includes(token)) invalid.push(token);
      continue;
    }
    if (seen.has(normalized)) continue;
    seen.add(normalized);
    valid.push(normalized);
  }

  const truncated = valid.length > maxBatch ? valid.length - maxBatch : 0;
  return {
    emails: valid.slice(0, maxBatch),
    invalid,
    truncated,
  };
}

const REDIRECT_STORAGE_KEY = 'kizuna_post_login_redirect';

/**
 * Validates an internal relative post-login redirect path (blocks open redirects).
 */
export function sanitizeRedirectPath(path) {
  if (typeof path !== 'string' || !path.startsWith('/')) return null;
  if (path.startsWith('//') || path.includes('\\')) return null;
  if (path === '/login' || path.startsWith('/login?')) return null;
  if (!/^\/[a-zA-Z0-9/_-]+$/.test(path)) return null;
  return path;
}

export function savePostLoginRedirect(path) {
  const safe = sanitizeRedirectPath(path);
  if (!safe || safe === '/') return;
  try {
    window.sessionStorage.setItem(REDIRECT_STORAGE_KEY, safe);
  } catch {
    // Ignore storage restrictions
  }
}

export function peekPostLoginRedirect() {
  try {
    return sanitizeRedirectPath(window.sessionStorage.getItem(REDIRECT_STORAGE_KEY));
  } catch {
    return null;
  }
}

export function clearPostLoginRedirect() {
  try {
    window.sessionStorage.removeItem(REDIRECT_STORAGE_KEY);
  } catch {
    // Ignore storage restrictions
  }
}

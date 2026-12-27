import { useEffect } from 'react';
import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from './use-auth';
import { EnsoLoader, InkProgressBar } from '@/components/ui/enso-loader';
import {
  clearPostLoginRedirect,
  peekPostLoginRedirect,
  sanitizeRedirectPath,
  savePostLoginRedirect,
} from './auth-redirect';

export function ProtectedRoute() {
  const { user, isLoading } = useAuth();
  const location = useLocation();

  const pendingRedirect =
    !isLoading && user && location.pathname === '/'
      ? peekPostLoginRedirect()
      : null;

  // Persist target path or clear consumed redirect in effects (safe under React 19 StrictMode)
  useEffect(() => {
    if (!isLoading && !user) {
      savePostLoginRedirect(location.pathname);
    }
  }, [isLoading, user, location.pathname]);

  useEffect(() => {
    if (pendingRedirect && pendingRedirect !== '/') {
      clearPostLoginRedirect();
    }
  }, [pendingRedirect]);

  if (isLoading) {
    return (
      <div className="flex min-h-dvh flex-col items-center justify-center bg-[var(--bg)] text-[var(--ink)]">
        <InkProgressBar className="fixed top-0 left-0 z-50" />
        <EnsoLoader size="lg" />
      </div>
    );
  }

  if (!user) {
    const safeTarget = sanitizeRedirectPath(location.pathname);
    if (safeTarget && safeTarget !== '/') {
      return (
        <Navigate
          to={`/login?redirect=${encodeURIComponent(safeTarget)}`}
          state={{ from: location }}
          replace
        />
      );
    }
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  if (pendingRedirect && pendingRedirect !== '/') {
    return <Navigate to={pendingRedirect} replace />;
  }

  return <Outlet />;
}

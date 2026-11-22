import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from './use-auth';

export function ProtectedRoute() {
  const { user, isLoading } = useAuth();
  const location = useLocation();

  if (isLoading) {
    return (
      <div className="flex min-h-screen flex-col items-center justify-center bg-[var(--bg)] text-[var(--ink)]">
        {/* Minimal 2px scarlet progress line */}
        <div className="fixed top-0 left-0 h-[2px] w-full overflow-hidden bg-[var(--rule)]">
          <div className="h-full w-1/3 animate-[pulse_1s_infinite] bg-[var(--red)]" />
        </div>
        <div className="font-ui text-xs uppercase tracking-[0.22em] text-[var(--ink2)]">
          Authenticating Session
        </div>
      </div>
    );
  }

  if (!user) {
    return <Navigate to="/login" state={{ from: location }} replace />;
  }

  return <Outlet />;
}

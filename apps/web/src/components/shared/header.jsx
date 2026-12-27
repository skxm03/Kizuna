import { Link } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { LogOut } from 'lucide-react';

export function Header() {
  const { user, logout } = useAuth();

  return (
    <header className="border-b border-[var(--rule)] bg-[var(--bg)] px-[var(--m)] pt-[env(safe-area-inset-top)] transition-colors">
      <div className="mx-auto flex h-14 max-w-6xl items-center justify-between sm:h-16">
        <Link to="/" viewTransition className="flex items-baseline gap-2 text-inherit no-underline">
          <span className="font-display text-2xl font-semibold tracking-[-0.03em] text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)]">
            絆
          </span>
        </Link>

        <div className="flex items-center gap-2 sm:gap-4">
          <ThemeToggle />

          {user && (
            <div className="flex items-center gap-2 sm:gap-3">
              {user.avatar_url ? (
                <img
                  src={user.avatar_url}
                  alt={user.name}
                  className="h-8 w-8 rounded-none object-cover sm:h-7 sm:w-7"
                />
              ) : (
                <div className="flex h-8 w-8 items-center justify-center bg-[var(--s2)] font-ui text-xs font-semibold text-[var(--ink)] sm:h-7 sm:w-7">
                  {user.name?.[0]?.toUpperCase() || 'U'}
                </div>
              )}

              <span className="hidden text-sm font-medium text-[var(--ink)] sm:inline">
                {user.name}
              </span>

              <button
                type="button"
                onClick={logout}
                title="Sign out"
                className="flex h-11 w-11 cursor-pointer items-center justify-center border-0 bg-transparent text-[var(--ink2)] transition-colors hover:text-[var(--red)] sm:h-9 sm:w-9"
                aria-label="Sign out"
              >
                <LogOut className="h-4 w-4" />
              </button>
            </div>
          )}
        </div>
      </div>
    </header>
  );
}

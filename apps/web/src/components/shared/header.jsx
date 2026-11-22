import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { LogOut } from 'lucide-react';

export function Header() {
  const { user, logout } = useAuth();
  const [timeStr, setTimeStr] = useState('');

  useEffect(() => {
    const updateTime = () => {
      const now = new Date();
      const utc = now.toUTCString().slice(17, 25);
      setTimeStr(`${utc} UTC`);
    };
    updateTime();
    const interval = setInterval(updateTime, 1000);
    return () => clearInterval(interval);
  }, []);

  return (
    <header className="border-b border-[var(--rule)] bg-[var(--bg)] px-[var(--m)] transition-colors">
      <div className="flex h-16 items-center justify-between">
        {/* Brand identity */}
        <div className="flex items-center gap-6">
          <Link to="/" className="flex items-baseline gap-2.5 text-inherit no-underline">
            <span className="font-display text-2xl font-semibold tracking-[-0.03em] text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-base font-bold text-[var(--red)]">
              絆
            </span>
          </Link>
          <div className="hidden h-4 w-[1px] bg-[var(--rule)] sm:block" />
          <span className="lbl hidden text-[var(--ink2)] sm:inline-block">
            Meeting Platform
          </span>
        </div>

        {/* Center Live Time Monospace */}
        <div className="hidden font-mono text-xs tracking-wider text-[var(--ink2)] md:block">
          {timeStr}
        </div>

        {/* Right Controls */}
        <div className="flex items-center gap-4">
          <ThemeToggle />

          {user && (
            <div className="flex items-center gap-4 pl-3 border-l border-[var(--rule)]">
              <div className="hidden text-right text-xs leading-tight sm:block">
                <div className="font-medium text-[var(--ink)]">{user.name}</div>
                <div className="text-[var(--ink2)] truncate max-w-[140px]">{user.email}</div>
              </div>

              {user.avatar_url ? (
                <img
                  src={user.avatar_url}
                  alt={user.name}
                  className="h-8 w-8 rounded-none border border-[var(--rule)] object-cover"
                />
              ) : (
                <div className="flex h-8 w-8 items-center justify-center border border-[var(--rule)] bg-[var(--s2)] font-ui text-xs font-bold text-[var(--ink)]">
                  {user.name?.[0]?.toUpperCase() || 'U'}
                </div>
              )}

              <button
                type="button"
                onClick={logout}
                title="Sign out"
                className="cursor-pointer border-0 bg-transparent p-1.5 text-[var(--ink2)] transition-colors hover:text-[var(--red)]"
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

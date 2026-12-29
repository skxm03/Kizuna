import { Link } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import {
  getParticipantInitials,
  getParticipantTone,
} from '@/features/meetings/livekit/stage-layout';
import { LogOut } from 'lucide-react';

export function Header() {
  const { user, logout } = useAuth();
  const initials = user ? getParticipantInitials(user.name, user.id) : 'U';
  const tone = user ? getParticipantTone(user.id, user.name) : null;

  return (
    <header className="border-b border-[var(--rule)] bg-[var(--bg)] px-[var(--m)] pt-[env(safe-area-inset-top)] transition-colors">
      <div className="mx-auto flex h-14 max-w-7xl items-center justify-between gap-4 sm:h-16">
        <Link
          to="/"
          viewTransition
          className="group -ml-2 inline-flex items-baseline gap-2 px-2 py-1.5 text-inherit no-underline transition-colors hover:bg-[var(--s1)]"
        >
          <span className="font-display text-2xl font-semibold tracking-[-0.03em] text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)] transition-transform duration-200 ease-[var(--ease-out)] [@media(hover:hover)_and_(pointer:fine)]:group-hover:translate-x-0.5">
            絆
          </span>
        </Link>

        <div className="flex items-center gap-2 sm:gap-3">
          <ThemeToggle />

          {user && (
            <>
              <span
                aria-hidden="true"
                className="h-5 w-px bg-[var(--rule)]"
              />

              <div className="flex items-center gap-2.5">
                {user.avatar_url ? (
                  <img
                    src={user.avatar_url}
                    alt={user.name}
                    className="h-8 w-8 rounded-none object-cover sm:h-7 sm:w-7"
                  />
                ) : (
                  <div
                    style={
                      tone
                        ? {
                            backgroundColor: tone.bg,
                            color: tone.fg,
                            borderColor:
                              'color-mix(in srgb, currentColor 22%, transparent)',
                          }
                        : undefined
                    }
                    className="flex h-8 w-8 items-center justify-center border font-display text-xs font-medium tracking-tight sm:h-7 sm:w-7"
                  >
                    {initials}
                  </div>
                )}

                <span className="hidden text-sm font-medium text-[var(--ink)] sm:inline">
                  {user.name}
                </span>
              </div>

              <button
                type="button"
                onClick={logout}
                title="Sign out"
                className="inline-flex h-11 cursor-pointer items-center justify-center gap-1.5 border border-transparent bg-transparent px-2.5 text-xs font-medium text-[var(--ink2)] transition-[background-color,border-color,color,transform] duration-150 hover:border-[var(--rule)] hover:bg-[var(--s1)] hover:text-[var(--red-text)] active:scale-[0.97] sm:h-9"
                aria-label="Sign out"
              >
                <LogOut className="h-4 w-4 sm:h-3.5 sm:w-3.5" />
                <span className="hidden md:inline">Sign out</span>
              </button>
            </>
          )}
        </div>
      </div>
    </header>
  );
}

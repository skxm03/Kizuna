import { useEffect } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useAuth } from './use-auth';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { ArrowRight } from 'lucide-react';

export function LoginPage() {
  const { user, isLoading } = useAuth();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const errorParam = searchParams.get('error');

  useEffect(() => {
    if (!isLoading && user) {
      navigate('/', { replace: true });
    }
  }, [user, isLoading, navigate]);

  const handleGoogleLogin = () => {
    window.location.href = '/api/v1/auth/google/login';
  };

  const getErrorMessage = (code) => {
    switch (code) {
      case 'unverified_email':
        return 'Google email is unverified. Please verify your email with Google first.';
      case 'session_expired':
        return 'Session expired. Please sign in again.';
      case 'invalid_state':
        return 'Verification failed. Please retry signing in.';
      case 'access_denied':
        return 'Access denied. Please grant Google OAuth permissions.';
      default:
        return 'Authentication failed. Please verify your credentials and retry.';
    }
  };

  return (
    <div className="grid min-h-screen grid-cols-1 lg:grid-cols-12 bg-[var(--bg)] text-[var(--ink)]">
      {/* Left Column: Bold Asymmetrical Field */}
      <div className="relative flex min-h-[56vh] lg:min-h-screen flex-col justify-between overflow-hidden bg-[var(--field)] p-[var(--m)] text-[var(--on-field)] lg:col-span-7">
        {/* Brand Header */}
        <div className="flex items-baseline justify-between text-[var(--on-field-small)]">
          <span className="lbl">Phase 1 / Student Clubs</span>
          <span className="lbl">Kizuna 0.1</span>
        </div>

        {/* Vertical Japanese Kanji Mark */}
        <span
          className="pointer-events-none absolute top-[calc(var(--m)*2.4)] right-[calc(var(--m)*1.1)] select-none font-jp font-extrabold text-[clamp(64px,9vw,148px)] leading-none text-[var(--mark)] tracking-[0.1em] writing-vertical"
          aria-hidden="true"
        >
          絆
        </span>

        {/* Monumental Display Headline */}
        <div className="relative z-10 mt-auto pt-16">
          <h1 className="font-display font-normal text-[clamp(88px,17vw,280px)] leading-[0.8] tracking-[-0.04em] text-[var(--on-field)] -ml-[0.04em]">
            Kizuna
          </h1>
          <p className="mt-8 max-w-[32ch] font-ui text-[clamp(16px,1.5vw,20px)] font-normal leading-relaxed text-[var(--on-field-small)]">
            High-performance audio, video and collaborative meeting infrastructure for university clubs.
          </p>
        </div>
      </div>

      {/* Right Column: Identity & Sign-In Form */}
      <div className="flex flex-col justify-between p-[var(--m)] lg:col-span-5 [html[data-theme=dark]_&]:lg:border-l [html[data-theme=dark]_&]:lg:border-[var(--red)]">
        {/* Navigation & Theme Header */}
        <div className="flex items-center justify-between gap-6 pb-6">
          <span className="lbl text-[var(--ink2)]">Tokyo / Kyoto</span>
          <ThemeToggle />
        </div>

        {/* Sign-In Body */}
        <div className="my-auto max-w-[420px] py-12">
          <div className="lbl--rule mb-8">
            <span className="lbl text-[var(--ink2)]">Single Sign-On</span>
          </div>

          <h2 className="font-display text-[clamp(32px,3.4vw,52px)] font-semibold leading-[1.05] tracking-[-0.02em] text-[var(--ink)]">
            Sign in with your university account
          </h2>

          <p className="mt-6 text-[16px] font-normal leading-relaxed text-[var(--ink2)]">
            Authenticate with your club or student email to access scheduled meetings, active streams and past minutes.
          </p>

          {errorParam && (
            <div className="mt-6 border-l-3 border-[var(--err)] bg-[var(--s1)] px-4 py-3 font-ui text-sm text-[var(--err)]">
              {getErrorMessage(errorParam)}
            </div>
          )}

          <div className="mt-10">
            <button
              type="button"
              onClick={handleGoogleLogin}
              className="group flex min-h-[56px] w-full max-w-[420px] cursor-pointer items-center justify-between gap-6 rounded-none bg-[var(--red)] px-6 font-ui text-[17px] font-bold tracking-[0.02em] text-white transition-colors duration-180 hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
            >
              <span>Sign in with Google</span>
              <ArrowRight className="h-5 w-5 transition-transform duration-240 group-hover:translate-x-2" />
            </button>
          </div>

          <p className="mt-8 border-t border-[var(--rule)] pt-4 text-sm text-[var(--ink2)]">
            Single-tenant for your university club. Use your authorized institution email.
          </p>
        </div>

        {/* Footer Meta */}
        <div className="flex items-center justify-between border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
          <span className="lbl">Kizuna 絆</span>
          <span>&copy; {new Date().getFullYear()} Kizuna</span>
        </div>
      </div>
    </div>
  );
}

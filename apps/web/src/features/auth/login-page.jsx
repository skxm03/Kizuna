import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { useAuth } from './use-auth';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { SakuraDrift } from '@/components/ui/sakura-drift';
import { KizunaIntroOverlay, KizunaKanji } from '@/components/ui/kizuna-kanji';
import {
  EASE,
  clearMotionProps,
  gsap,
  prefersReducedMotion,
} from '@/lib/motion';
import {
  clearPostLoginRedirect,
  sanitizeRedirectPath,
  savePostLoginRedirect,
} from './auth-redirect';
import { ArrowRight } from 'lucide-react';

export function LoginPage() {
  const { user, isLoading } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [searchParams] = useSearchParams();
  const errorParam = searchParams.get('error');
  const redirectTarget = sanitizeRedirectPath(
    searchParams.get('redirect') || location.state?.from?.pathname
  );

  // 'drawing' -> full-screen stroke-by-stroke 絆
  // 'flying'  -> 絆 Flip-glides to its resting slot while the page choreographs in
  // 'settled' -> overlay unmounted, resting 絆 visible
  const [introPhase, setIntroPhase] = useState(() =>
    prefersReducedMotion() || errorParam ? 'settled' : 'drawing'
  );
  const pageRef = useRef(null);
  const kanjiSlotRef = useRef(null);
  const revealPlayedRef = useRef(introPhase === 'settled');
  const revealTlRef = useRef(null);

  useEffect(() => {
    if (!isLoading && user) {
      clearPostLoginRedirect();
      navigate(redirectTarget || '/', { replace: true });
    }
  }, [user, isLoading, navigate, redirectTarget]);

  const handleFlightStart = useCallback(() => {
    setIntroPhase('flying');
  }, []);

  const handleIntroComplete = useCallback(() => {
    setIntroPhase('settled');
  }, []);

  // Choreograph page arrival once as the veil dissolves:
  // Lead: display wordmark rises out of its baseline mask.
  // Support: tagline + sign-in block overlap 80ms later.
  // Decoration: mobile theme toggle + footer fade quietly in place.
  // Stored in revealTlRef so 'flying' -> 'settled' never kills an in-flight reveal.
  useLayoutEffect(() => {
    if (introPhase !== 'flying' || revealPlayedRef.current) return undefined;
    revealPlayedRef.current = true;

    const root = pageRef.current;
    if (!root) return undefined;

    const headline = root.querySelector('[data-login-lead]');
    const support = root.querySelectorAll('[data-login-support]');
    const decoration = root.querySelectorAll('[data-login-deco]');

    const tl = gsap.timeline({
      onComplete: () => {
        if (revealTlRef.current === tl) {
          revealTlRef.current = null;
        }
        clearMotionProps(
          [headline, ...support, ...decoration].filter(Boolean),
          'transform,opacity'
        );
      },
    });
    revealTlRef.current = tl;

    if (headline) {
      tl.fromTo(
        headline,
        { yPercent: 105, opacity: 0.01 },
        { yPercent: 0, opacity: 1, duration: 0.56, ease: EASE.brush },
        0.1
      );
    }

    if (support.length > 0) {
      tl.fromTo(
        support,
        { y: 12, opacity: 0 },
        {
          y: 0,
          opacity: 1,
          duration: 0.44,
          ease: EASE.brush,
          stagger: 0.05,
        },
        0.18
      );
    }

    if (decoration.length > 0) {
      tl.fromTo(
        decoration,
        { opacity: 0 },
        { opacity: 1, duration: 0.36, ease: EASE.ink },
        0.14
      );
    }

    return undefined;
  }, [introPhase]);

  useEffect(() => {
    return () => {
      revealTlRef.current?.kill();
      revealTlRef.current = null;
    };
  }, []);

  const handleKaelLogin = () => {
    if (redirectTarget && redirectTarget !== '/') {
      savePostLoginRedirect(redirectTarget);
    } else {
      clearPostLoginRedirect();
    }
    const apiBase = (import.meta.env.VITE_API_URL || '').replace(/\/+$/, '');
    window.location.href = `${apiBase}/api/v1/auth/login`;
  };

  const getErrorMessage = (code) => {
    switch (code) {
      case 'unverified_email':
        return 'Your Kael account email is not verified yet.';
      case 'session_expired':
        return 'Your session expired. Sign in again.';
      case 'invalid_state':
        return 'Sign-in could not be verified. Try again.';
      case 'access_denied':
        return 'Sign-in was cancelled or your account does not have access.';
      case 'rate_limited':
        return 'Too many sign-in attempts. Wait a moment and try again.';
      case 'temporarily_unavailable':
        return 'Kael is temporarily unavailable. Try again shortly.';
      case 'auth_not_configured':
        return 'Sign-in is temporarily unavailable. Contact your administrator.';
      default:
        return 'Sign-in failed. Try again.';
    }
  };

  const pageRevealed = introPhase !== 'drawing';
  const hiddenWhileDrawing = pageRevealed ? undefined : { opacity: 0 };

  return (
    <div
      ref={pageRef}
      className="relative flex min-h-dvh flex-col bg-[var(--bg)] text-[var(--ink)] lg:grid lg:grid-cols-12"
    >
      {/* Full-screen stroke-by-stroke 絆 calligraphy opening + Flip flight */}
      {introPhase !== 'settled' && (
        <KizunaIntroOverlay
          targetRef={kanjiSlotRef}
          onFlightStart={handleFlightStart}
          onComplete={handleIntroComplete}
        />
      )}

      {/* Top (mobile) / Left (desktop): Bold Asymmetrical Brand Field */}
      <div className="relative flex min-h-[38dvh] flex-col justify-between overflow-hidden bg-[var(--field)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-7 text-[var(--on-field)] sm:min-h-[42dvh] lg:col-span-7 lg:min-h-dvh lg:justify-end lg:p-[var(--m)]">
        {/* Petals start only once the page begins revealing */}
        {pageRevealed && <SakuraDrift />}

        {/* Mobile ThemeToggle in top-left of hero band (opposite 絆) */}
        <div
          data-login-deco
          style={hiddenWhileDrawing}
          className="relative z-10 flex items-center justify-start lg:hidden"
        >
          <ThemeToggle className="-ml-2 text-[var(--on-field)] hover:bg-white/10 hover:text-[var(--on-field)]" />
        </div>

        {/* Resting Japanese Kanji Mark slot — becomes visible the exact frame the flying kanji lands */}
        <div
          ref={kanjiSlotRef}
          className="pointer-events-none absolute top-[max(var(--m),env(safe-area-inset-top))] right-[var(--m)] h-[clamp(62px,15vw,152px)] w-[clamp(62px,15vw,152px)] select-none text-[var(--mark)] lg:top-[var(--m)] lg:right-[calc(var(--m)*1.1)]"
          style={{ opacity: introPhase === 'settled' ? 1 : 0 }}
          aria-hidden="true"
        >
          <KizunaKanji className="h-full w-full" />
        </div>

        {/* Monumental Display Headline — rises cleanly out of a baseline mask */}
        <div className="relative z-10 pt-10 lg:pt-24">
          <div className="overflow-clip pb-[0.08em] -mb-[0.08em]">
            <h1
              data-login-lead
              style={hiddenWhileDrawing}
              className="font-display -ml-[0.04em] text-[clamp(64px,17vw,260px)] leading-[0.82] font-normal tracking-[-0.04em] text-[var(--on-field)]"
            >
              Kizuna
            </h1>
          </div>
          <p
            data-login-support
            style={hiddenWhileDrawing}
            className="mt-4 font-ui text-[15px] leading-relaxed font-normal text-[var(--on-field-small)] sm:mt-6 sm:text-[clamp(16px,1.4vw,19px)] lg:mt-8"
          >
            Video meetings and notes, together.
          </p>
        </div>
      </div>

      {/* Bottom (mobile thumb-zone) / Right (desktop): Sign-In */}
      <div className="flex flex-1 flex-col justify-between px-[var(--m)] pt-8 pb-[max(var(--m),env(safe-area-inset-bottom))] lg:col-span-5 lg:p-[var(--m)] [html[data-theme=dark]_&]:border-t [html[data-theme=dark]_&]:border-[var(--red)] [html[data-theme=dark]_&]:lg:border-t-0 [html[data-theme=dark]_&]:lg:border-l">
        {/* Desktop ThemeToggle */}
        <div
          data-login-deco
          style={hiddenWhileDrawing}
          className="hidden justify-end lg:flex"
        >
          <ThemeToggle />
        </div>

        <div
          data-login-support
          style={hiddenWhileDrawing}
          className="my-auto w-full max-w-[380px] py-4 sm:py-8 lg:mx-auto lg:py-12"
        >
          <h2 className="font-display text-[clamp(32px,7vw,52px)] leading-[1.05] font-semibold tracking-[-0.02em] text-[var(--ink)]">
            Sign in
          </h2>

          <p className="mt-3 text-[15px] leading-relaxed text-[var(--ink2)] sm:mt-4 sm:text-base">
            Use your Kael account.
          </p>

          {errorParam && (
            <div className="mt-5 bg-[var(--s1)] px-4 py-3 font-ui text-sm text-[var(--err)]">
              {getErrorMessage(errorParam)}
            </div>
          )}

          <div className="mt-7 sm:mt-8">
            <button
              type="button"
              onClick={handleKaelLogin}
              className="btn-hanko flex min-h-[56px] w-full cursor-pointer items-center justify-between gap-6 rounded-none bg-[var(--red)] px-6 font-ui text-[16px] font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
            >
              <span>Sign in with Kael</span>
              <ArrowRight className="btn-hanko-arrow h-5 w-5" />
            </button>
          </div>
        </div>

        <div
          data-login-deco
          style={hiddenWhileDrawing}
          className="pt-4 text-xs text-[var(--ink2)]"
        >
          &copy; {new Date().getFullYear()} Kizuna
        </div>
      </div>
    </div>
  );
}

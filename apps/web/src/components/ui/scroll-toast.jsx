import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { X } from 'lucide-react';
import { DURATION, EASE, gsap, prefersReducedMotion } from '@/lib/motion';

const CLIP_CLOSED = 'inset(-6px 0 -6px 100%)';
const CLIP_OPEN = 'inset(-6px -2px -6px -4px)';

/**
 * Makimono-inspired horizontal scroll toast anchored bottom-right.
 * Driven by a single interruptible GSAP timeline: unfurls smoothly from the right
 * roller via GPU-composited clip-path + transform, drains the hairline progress bar,
 * pauses natively on hover/focus via tl.pause()/tl.resume(), and rolls cleanly back
 * into the roller on timeout or manual dismiss.
 */
export function ScrollToast({ toast, onDismiss }) {
  const [rendered, setRendered] = useState(toast);
  const toastElRef = useRef(null);
  const progressRef = useRef(null);
  const tlRef = useRef(null);
  const closingRef = useRef(false);
  const onDismissRef = useRef(onDismiss);
  onDismissRef.current = onDismiss;

  const runCloseAnimation = useCallback((notifyParent) => {
    if (closingRef.current) return;
    closingRef.current = true;

    tlRef.current?.kill();
    tlRef.current = null;

    const el = toastElRef.current;
    const finish = () => {
      closingRef.current = false;
      setRendered(null);
      if (notifyParent) onDismissRef.current?.();
    };

    if (!el) {
      finish();
      return;
    }

    const reduced = prefersReducedMotion();
    tlRef.current = gsap.to(
      el,
      reduced
        ? {
            opacity: 0,
            duration: DURATION.exitFast,
            ease: EASE.ink,
            onComplete: finish,
          }
        : {
            opacity: 0.15,
            clipPath: CLIP_CLOSED,
            x: 14,
            duration: 0.21,
            ease: EASE.ink,
            onComplete: finish,
          }
    );
  }, []);

  // Sync incoming toast changes cleanly (handles rapid replacement or external clearing)
  useEffect(() => {
    if (!toast) {
      if (rendered && !closingRef.current) {
        runCloseAnimation(false);
      }
      return;
    }

    closingRef.current = false;
    const duration =
      toast.duration ?? (toast.tone === 'warn' || toast.tone === 'err' ? 7000 : 5000);
    setRendered({ ...toast, duration });
  }, [toast, runCloseAnimation]); // eslint-disable-line react-hooks/exhaustive-deps

  // Master Makimono timeline: Unfurl -> Drain hairline -> Fold back
  useLayoutEffect(() => {
    if (!rendered || !toastElRef.current) return undefined;

    tlRef.current?.kill();
    closingRef.current = false;

    const el = toastElRef.current;
    const bar = progressRef.current;
    const reduced = prefersReducedMotion();
    const holdSec = Math.max(0.4, (rendered.duration || 5000) / 1000);

    const tl = gsap.timeline({
      onComplete: () => {
        closingRef.current = false;
        setRendered(null);
        onDismissRef.current?.();
      },
    });
    tlRef.current = tl;

    if (bar) {
      gsap.set(bar, { scaleX: 1, transformOrigin: 'left center' });
    }

    // 1. Unfurl
    if (reduced) {
      tl.fromTo(
        el,
        { opacity: 0, clipPath: 'none', x: 0 },
        { opacity: 1, duration: DURATION.reduced, ease: EASE.ink }
      );
    } else {
      tl.fromTo(
        el,
        { opacity: 0.35, clipPath: CLIP_CLOSED, x: 14 },
        {
          opacity: 1,
          clipPath: CLIP_OPEN,
          x: 0,
          duration: DURATION.scroll,
          ease: EASE.ink,
        }
      );
    }

    // 2. Hold while bottom progress hairline drains smoothly
    if (bar) {
      tl.to(bar, { scaleX: 0, duration: holdSec, ease: EASE.linear });
    } else {
      tl.to({}, { duration: holdSec });
    }

    // 3. Fold back into the right roller
    tl.add(() => {
      closingRef.current = true;
    });

    if (reduced) {
      tl.to(el, { opacity: 0, duration: DURATION.exitFast, ease: EASE.fold });
    } else {
      tl.to(el, {
        opacity: 0.15,
        clipPath: CLIP_CLOSED,
        x: 14,
        duration: 0.21,
        ease: EASE.fold,
      });
    }

    return () => {
      tl.kill();
      if (tlRef.current === tl) {
        tlRef.current = null;
      }
    };
  }, [rendered]);

  // Ensure imperative close tweens are killed if the component unmounts mid-exit
  useEffect(() => {
    return () => {
      tlRef.current?.kill();
      tlRef.current = null;
    };
  }, []);

  if (!rendered) return null;

  const isAlert = rendered.tone === 'warn' || rendered.tone === 'err';
  const sheetTone = isAlert
    ? 'border-[var(--red)]/55 bg-[color-mix(in_srgb,var(--red)_10%,var(--bg))] [html[data-theme=dark]_&]:bg-[color-mix(in_srgb,var(--red)_16%,var(--s1))]'
    : 'border-[var(--ok)]/45 bg-[color-mix(in_srgb,var(--ok)_11%,var(--bg))] [html[data-theme=dark]_&]:bg-[color-mix(in_srgb,var(--ok)_14%,var(--s1))]';
  const accentFill = isAlert ? 'bg-[var(--red)]' : 'bg-[var(--ok)]';
  const leadingEdgeTone = isAlert ? 'bg-[var(--red)]/75' : 'bg-[var(--ok)]/70';

  const handlePause = () => {
    if (!closingRef.current) {
      tlRef.current?.pause();
    }
  };

  const handleResume = () => {
    if (!closingRef.current) {
      tlRef.current?.resume();
    }
  };

  return (
    <div
      className="pointer-events-none fixed right-4 bottom-[max(16px,env(safe-area-inset-bottom))] z-50 flex max-w-[min(390px,calc(100vw-2rem))] justify-end sm:right-6 sm:bottom-6"
      aria-live={isAlert ? 'assertive' : 'polite'}
    >
      <div
        ref={toastElRef}
        key={rendered.id || rendered.text}
        role={isAlert ? 'alert' : 'status'}
        onMouseEnter={handlePause}
        onMouseLeave={handleResume}
        onFocus={handlePause}
        onBlur={handleResume}
        className="pointer-events-auto relative flex items-stretch will-change-transform"
      >
        {/* Unfurling scroll sheet tinted by status */}
        <div
          className={`relative flex min-w-0 items-center gap-3 border-y border-l py-3.5 pr-3 pl-4 shadow-[0_12px_30px_-10px_rgba(26,23,21,0.28)] [html[data-theme=dark]_&]:shadow-[0_14px_34px_-8px_rgba(0,0,0,0.62)] ${sheetTone}`}
        >
          {/* Leading left roller edge */}
          <span
            aria-hidden="true"
            className={`pointer-events-none absolute top-[-2px] bottom-[-2px] left-[-2px] w-[3px] ${leadingEdgeTone}`}
          />

          <p className="min-w-0 flex-1 font-ui text-[13px] leading-snug text-[var(--ink)]">
            {rendered.text}
          </p>

          <button
            type="button"
            onClick={() => runCloseAnimation(true)}
            aria-label="Dismiss notification"
            className="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center text-[var(--ink2)] transition-colors hover:text-[var(--ink)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--focus)]"
          >
            <X className="h-3.5 w-3.5" />
          </button>

          {/* 1.5px bottom progress hairline */}
          <span
            ref={progressRef}
            aria-hidden="true"
            className={`pointer-events-none absolute right-0 bottom-0 left-0 h-[1.5px] origin-left ${accentFill}`}
          />
        </div>

        {/* Right scroll roller (jiku) with status-tinted end-caps */}
        <div
          aria-hidden="true"
          className="relative my-[-3px] w-[6px] shrink-0 bg-[var(--ink)]"
        >
          <span className={`absolute top-0 right-0 left-0 h-[3px] ${accentFill}`} />
          <span className={`absolute right-0 bottom-0 left-0 h-[3px] ${accentFill}`} />
        </div>
      </div>
    </div>
  );
}

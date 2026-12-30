import { useCallback, useEffect, useRef, useState } from 'react';
import { X } from 'lucide-react';

const EXIT_DURATION_MS = 280;

/**
 * Makimono-inspired horizontal scroll toast anchored bottom-right.
 * Unfurls smoothly from the right roller via GPU-composited clip-path + transform,
 * pauses auto-dismiss on hover/focus, and rolls back cleanly on exit.
 */
export function ScrollToast({ toast, onDismiss }) {
  const [rendered, setRendered] = useState(toast);
  const [state, setState] = useState(toast ? 'open' : 'closed');
  const [paused, setPaused] = useState(false);

  const dismissTimerRef = useRef(null);
  const exitTimerRef = useRef(null);
  const remainingRef = useRef(0);
  const startedAtRef = useRef(0);

  const clearTimers = useCallback(() => {
    if (dismissTimerRef.current) {
      clearTimeout(dismissTimerRef.current);
      dismissTimerRef.current = null;
    }
    if (exitTimerRef.current) {
      clearTimeout(exitTimerRef.current);
      exitTimerRef.current = null;
    }
  }, []);

  const triggerClose = useCallback(() => {
    clearTimers();
    setState('closing');
    exitTimerRef.current = setTimeout(() => {
      setRendered(null);
      setState('closed');
      onDismiss?.();
    }, EXIT_DURATION_MS);
  }, [clearTimers, onDismiss]);

  // Sync incoming toast changes cleanly (handles rapid replacement without stacking timers).
  useEffect(() => {
    clearTimers();
    if (!toast) {
      if (rendered) {
        setState('closing');
        exitTimerRef.current = setTimeout(() => {
          setRendered(null);
          setState('closed');
        }, EXIT_DURATION_MS);
      }
      return;
    }

    const duration = toast.duration ?? (toast.tone === 'warn' || toast.tone === 'err' ? 7000 : 5000);
    remainingRef.current = duration;
    setPaused(false);
    setRendered({ ...toast, duration });
    setState('open');
  }, [toast, clearTimers]); // eslint-disable-line react-hooks/exhaustive-deps

  // Auto-dismiss timer with hover/focus pause.
  useEffect(() => {
    if (!rendered || state !== 'open' || paused) return;

    startedAtRef.current = Date.now();
    dismissTimerRef.current = setTimeout(triggerClose, Math.max(0, remainingRef.current));

    return () => {
      if (dismissTimerRef.current) {
        clearTimeout(dismissTimerRef.current);
        dismissTimerRef.current = null;
      }
    };
  }, [rendered, state, paused, triggerClose]);

  useEffect(() => clearTimers, [clearTimers]);

  if (!rendered) return null;

  const isAlert = rendered.tone === 'warn' || rendered.tone === 'err';
  const sheetTone = isAlert
    ? 'border-[var(--red)]/55 bg-[color-mix(in_srgb,var(--red)_10%,var(--bg))] [html[data-theme=dark]_&]:bg-[color-mix(in_srgb,var(--red)_16%,var(--s1))]'
    : 'border-[var(--ok)]/45 bg-[color-mix(in_srgb,var(--ok)_11%,var(--bg))] [html[data-theme=dark]_&]:bg-[color-mix(in_srgb,var(--ok)_14%,var(--s1))]';
  const accentFill = isAlert ? 'bg-[var(--red)]' : 'bg-[var(--ok)]';
  const leadingEdgeTone = isAlert ? 'bg-[var(--red)]/75' : 'bg-[var(--ok)]/70';

  const handlePause = () => {
    if (state !== 'open' || paused) return;
    const elapsed = Date.now() - startedAtRef.current;
    remainingRef.current = Math.max(400, remainingRef.current - elapsed);
    setPaused(true);
  };

  const handleResume = () => {
    if (state !== 'open' || !paused) return;
    setPaused(false);
  };

  return (
    <div
      className="pointer-events-none fixed right-4 bottom-[max(16px,env(safe-area-inset-bottom))] z-50 flex max-w-[min(390px,calc(100vw-2rem))] justify-end sm:right-6 sm:bottom-6"
      aria-live={isAlert ? 'assertive' : 'polite'}
    >
      <div
        key={rendered.id || rendered.text}
        role={isAlert ? 'alert' : 'status'}
        data-state={state}
        onMouseEnter={handlePause}
        onMouseLeave={handleResume}
        onFocus={handlePause}
        onBlur={handleResume}
        className="kizuna-scroll-toast pointer-events-auto relative flex items-stretch"
      >
        {/* Unfurling scroll sheet tinted by status */}
        <div
          className={`kizuna-scroll-sheet relative flex min-w-0 items-center gap-3 border-y border-l py-3.5 pr-3 pl-4 shadow-[0_12px_30px_-10px_rgba(26,23,21,0.28)] [html[data-theme=dark]_&]:shadow-[0_14px_34px_-8px_rgba(0,0,0,0.62)] ${sheetTone}`}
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
            onClick={triggerClose}
            aria-label="Dismiss notification"
            className="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center text-[var(--ink2)] transition-colors hover:text-[var(--ink)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--focus)]"
          >
            <X className="h-3.5 w-3.5" />
          </button>

          {/* 1.5px bottom progress hairline */}
          <span
            aria-hidden="true"
            className={`kizuna-scroll-progress pointer-events-none absolute right-0 bottom-0 left-0 h-[1.5px] origin-left ${accentFill}`}
            style={{
              animationDuration: `${rendered.duration}ms`,
              animationPlayState: paused || state === 'closing' ? 'paused' : 'running',
            }}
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

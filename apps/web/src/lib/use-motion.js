import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import {
  DURATION,
  EASE,
  MOTION_QUERIES,
  clearMotionProps,
  gsap,
  hasFinePointer,
  prefersReducedMotion,
  useGSAP,
} from './motion';

function chainOnComplete(anim, callback) {
  const prev = anim.eventCallback('onComplete');
  anim.eventCallback('onComplete', () => {
    if (typeof prev === 'function') prev();
    callback();
  });
}

/**
 * Reactive subscription to the user's `prefers-reduced-motion: reduce` setting.
 */
export function useReducedMotion() {
  const [reduced, setReduced] = useState(prefersReducedMotion);

  useEffect(() => {
    if (
      typeof window === 'undefined' ||
      typeof window.matchMedia !== 'function'
    ) {
      return undefined;
    }

    const mq = window.matchMedia(MOTION_QUERIES.reduced);
    const onChange = (event) => setReduced(event.matches);
    setReduced(mq.matches);

    if (typeof mq.addEventListener === 'function') {
      mq.addEventListener('change', onChange);
      return () => mq.removeEventListener('change', onChange);
    }
    mq.addListener(onChange);
    return () => mq.removeListener(onChange);
  }, []);

  return reduced;
}

/**
 * Runs a GSAP `matchMedia()` setup inside `useGSAP()` with standard Kizuna
 * breakpoint, pointer, and reduced-motion conditions and automatic React 19 cleanup.
 */
export function useMotionMatchMedia(setup, { scope, dependencies = [] } = {}) {
  useGSAP(
    () => {
      const mm = gsap.matchMedia();
      mm.add(
        {
          isReduced: MOTION_QUERIES.reduced,
          isMotion: MOTION_QUERIES.motion,
          isDesktop: MOTION_QUERIES.desktop,
          isMobile: MOTION_QUERIES.mobile,
          hasFinePointer: MOTION_QUERIES.finePointer,
        },
        (context) => setup(context.conditions, context)
      );
      return () => mm.revert();
    },
    { scope, dependencies }
  );
}

function animateIn(target, fromVars, toVars, interrupted) {
  if (interrupted) {
    return gsap.to(target, toVars);
  }
  return gsap.fromTo(target, fromVars, toVars);
}

function createPopoverPreset(enterY, exitY) {
  return {
    enter({ panel, reduced, interrupted = false }) {
      if (!panel) return null;
      if (reduced) {
        return animateIn(
          panel,
          { opacity: 0 },
          {
            opacity: 1,
            duration: DURATION.reduced,
            ease: EASE.ink,
            onComplete: () => clearMotionProps(panel, 'opacity'),
          },
          interrupted
        );
      }
      return animateIn(
        panel,
        { opacity: 0, scale: 0.96, y: enterY },
        {
          opacity: 1,
          scale: 1,
          y: 0,
          duration: DURATION.popover,
          ease: EASE.ink,
          onComplete: () => clearMotionProps(panel, 'transform,opacity'),
        },
        interrupted
      );
    },
    exit({ panel, reduced }) {
      if (!panel) return null;
      return gsap.to(
        panel,
        reduced
          ? { opacity: 0, duration: DURATION.exitFast, ease: EASE.ink }
          : {
              opacity: 0,
              scale: 0.97,
              y: exitY,
              duration: DURATION.exitFast,
              ease: EASE.ink,
            }
      );
    },
  };
}

/**
 * Built-in Japanese-calibrated enter/exit GSAP recipes for surfaces.
 * Every recipe strictly animates GPU-composited properties (transform, opacity),
 * retargets smoothly on mid-exit interruption, and collapses spatial motion to a
 * calm fade under `prefers-reduced-motion`.
 */
export const MOTION_PRESETS = Object.freeze({
  modal: {
    enter({ panel, backdrop, reduced, interrupted = false }) {
      const tl = gsap.timeline();
      if (backdrop) {
        tl.add(
          animateIn(
            backdrop,
            { opacity: 0 },
            {
              opacity: 1,
              duration: reduced ? DURATION.reduced : DURATION.ui,
              ease: EASE.ink,
            },
            interrupted
          ),
          0
        );
      }
      if (panel) {
        tl.add(
          reduced
            ? animateIn(
                panel,
                { opacity: 0 },
                {
                  opacity: 1,
                  duration: DURATION.reduced,
                  ease: EASE.ink,
                  onComplete: () => clearMotionProps(panel, 'opacity'),
                },
                interrupted
              )
            : animateIn(
                panel,
                { opacity: 0, scale: 0.96, y: 6 },
                {
                  opacity: 1,
                  scale: 1,
                  y: 0,
                  duration: DURATION.ui,
                  ease: EASE.ink,
                  onComplete: () => clearMotionProps(panel, 'transform,opacity'),
                },
                interrupted
              ),
          0
        );
      }
      return tl;
    },
    exit({ panel, backdrop, reduced }) {
      const tl = gsap.timeline();
      const d = reduced ? DURATION.exitFast : DURATION.exit;
      if (panel) {
        tl.to(
          panel,
          reduced
            ? { opacity: 0, duration: d, ease: EASE.ink }
            : { opacity: 0, scale: 0.97, y: 4, duration: d, ease: EASE.ink },
          0
        );
      }
      if (backdrop) {
        tl.to(backdrop, { opacity: 0, duration: d, ease: EASE.ink }, 0);
      }
      return tl;
    },
  },

  sheet: {
    enter({ panel, backdrop, reduced, interrupted = false }) {
      const tl = gsap.timeline();
      if (backdrop) {
        tl.add(
          animateIn(
            backdrop,
            { opacity: 0 },
            {
              opacity: 1,
              duration: reduced ? DURATION.reduced : DURATION.ui,
              ease: EASE.ink,
            },
            interrupted
          ),
          0
        );
      }
      if (panel) {
        tl.add(
          reduced
            ? animateIn(
                panel,
                { opacity: 0 },
                {
                  opacity: 1,
                  duration: DURATION.reduced,
                  ease: EASE.ink,
                  onComplete: () => clearMotionProps(panel, 'opacity'),
                },
                interrupted
              )
            : animateIn(
                panel,
                { opacity: 0.9, yPercent: 100 },
                {
                  opacity: 1,
                  yPercent: 0,
                  duration: DURATION.drawer,
                  ease: EASE.shoji,
                  onComplete: () => clearMotionProps(panel, 'transform,opacity'),
                },
                interrupted
              ),
          0
        );
      }
      return tl;
    },
    exit({ panel, backdrop, reduced }) {
      const tl = gsap.timeline();
      const d = reduced ? DURATION.exitFast : 0.2;
      if (panel) {
        tl.to(
          panel,
          reduced
            ? { opacity: 0, duration: d, ease: EASE.ink }
            : { yPercent: 100, opacity: 0.92, duration: d, ease: EASE.shoji },
          0
        );
      }
      if (backdrop) {
        tl.to(backdrop, { opacity: 0, duration: d, ease: EASE.ink }, 0);
      }
      return tl;
    },
  },

  popoverUp: createPopoverPreset(6, 4),
  popoverDown: createPopoverPreset(-6, -4),
});

function resolvePreset(preset) {
  if (!preset) return MOTION_PRESETS.modal;
  if (typeof preset === 'string') {
    return MOTION_PRESETS[preset] || MOTION_PRESETS.modal;
  }
  return preset;
}

/**
 * Interruptible mount/unmount presence hook for `open`-controlled surfaces
 * (modals, drawers, popovers, mobile bottom sheets, floating toolbars).
 *
 * Keeps the DOM mounted while exiting and retargets cleanly from the current
 * mid-flight value if `open` flips back before the exit completes.
 */
export function usePresence(
  open,
  { preset = 'modal', enter, exit, onEntered, onExited } = {}
) {
  const [isMounted, setIsMounted] = useState(Boolean(open));
  const panelRef = useRef(null);
  const backdropRef = useRef(null);
  const animRef = useRef(null);
  const isExitingRef = useRef(false);
  const callbacksRef = useRef({ enter, exit, onEntered, onExited });
  const reduced = useReducedMotion();

  callbacksRef.current = { enter, exit, onEntered, onExited };

  useEffect(() => {
    if (open) {
      setIsMounted(true);
    }
  }, [open]);

  useLayoutEffect(() => {
    if (!isMounted) return undefined;

    const interrupted = isExitingRef.current;
    isExitingRef.current = false;

    animRef.current?.kill();
    animRef.current = null;

    const panel = panelRef.current;
    const backdrop = backdropRef.current;
    const recipe = resolvePreset(preset);
    const {
      enter: customEnter,
      exit: customExit,
      onEntered: handleEntered,
      onExited: handleExited,
    } = callbacksRef.current;

    if (open) {
      const enterFn = customEnter || recipe.enter;
      const anim = enterFn?.({ panel, backdrop, reduced, interrupted });
      if (anim) {
        animRef.current = anim;
        chainOnComplete(anim, () => {
          if (animRef.current === anim) {
            animRef.current = null;
          }
          handleEntered?.();
        });
      } else {
        handleEntered?.();
      }
      return () => {
        anim?.kill();
      };
    }

    isExitingRef.current = true;
    const exitFn = customExit || recipe.exit;
    const anim = exitFn?.({ panel, backdrop, reduced });
    if (anim) {
      animRef.current = anim;
      chainOnComplete(anim, () => {
        isExitingRef.current = false;
        if (animRef.current === anim) {
          animRef.current = null;
        }
        setIsMounted(false);
        handleExited?.();
      });
      return () => {
        anim.kill();
      };
    }

    isExitingRef.current = false;
    setIsMounted(false);
    handleExited?.();
    return undefined;
  }, [open, isMounted, preset, reduced]);

  return {
    isMounted,
    panelRef,
    backdropRef,
  };
}

/**
 * Mount-enter + imperative exit controller for parent-mounted dialogs
 * (e.g. `{showDialog && <Dialog onClose={...} />}`).
 *
 * Call `requestClose()` instead of `onClose()` directly to run the symmetric
 * exit animation once before unmounting.
 */
export function useExitController(
  onClose,
  { preset = 'modal', enter, exit } = {}
) {
  const panelRef = useRef(null);
  const backdropRef = useRef(null);
  const animRef = useRef(null);
  const closingRef = useRef(false);
  const fallbackTimerRef = useRef(null);
  const callbacksRef = useRef({ onClose, enter, exit });
  const reduced = useReducedMotion();

  callbacksRef.current = { onClose, enter, exit };

  useLayoutEffect(() => {
    const recipe = resolvePreset(preset);
    const enterFn = callbacksRef.current.enter || recipe.enter;
    const anim = enterFn?.({
      panel: panelRef.current,
      backdrop: backdropRef.current,
      reduced,
      interrupted: false,
    });
    animRef.current = anim || null;

    return () => {
      animRef.current?.kill();
      animRef.current = null;
      if (fallbackTimerRef.current) {
        window.clearTimeout(fallbackTimerRef.current);
        fallbackTimerRef.current = null;
      }
    };
  }, [preset, reduced]);

  const requestClose = useCallback(() => {
    if (closingRef.current) return;
    closingRef.current = true;

    animRef.current?.kill();
    animRef.current = null;

    const finish = () => {
      if (fallbackTimerRef.current) {
        window.clearTimeout(fallbackTimerRef.current);
        fallbackTimerRef.current = null;
      }
      callbacksRef.current.onClose?.();
    };

    const recipe = resolvePreset(preset);
    const exitFn = callbacksRef.current.exit || recipe.exit;
    const anim = exitFn?.({
      panel: panelRef.current,
      backdrop: backdropRef.current,
      reduced: prefersReducedMotion(),
    });

    if (!anim) {
      finish();
      return;
    }

    animRef.current = anim;
    chainOnComplete(anim, finish);
    // Safety net so a detached DOM node can never strand a dialog open
    fallbackTimerRef.current = window.setTimeout(
      finish,
      Math.ceil(anim.duration() * 1000) + 80
    );
  }, [preset]);

  return {
    panelRef,
    backdropRef,
    requestClose,
  };
}

/**
 * GPU-composited audio / progress meter using `gsap.quickTo()`.
 * Animates `scaleX` (or `scaleY`) instead of layout-triggering `width` / `height`,
 * and automatically binds/cleans up when the target ref mounts conditionally.
 */
export function useQuickMeter(
  ref,
  ratio,
  { axis = 'scaleX', duration = 0.08, ease = 'power2.out' } = {}
) {
  const quickRef = useRef(null);
  const boundElRef = useRef(null);
  const configKeyRef = useRef('');
  const reduced = useReducedMotion();

  useLayoutEffect(() => {
    const el = ref.current;
    const configKey = `${axis}:${duration}:${ease}:${reduced}`;

    if (!el) {
      if (boundElRef.current) {
        gsap.killTweensOf(boundElRef.current);
        boundElRef.current = null;
        quickRef.current = null;
        configKeyRef.current = '';
      }
      return;
    }

    if (boundElRef.current !== el || configKeyRef.current !== configKey) {
      if (boundElRef.current) {
        gsap.killTweensOf(boundElRef.current);
      }
      boundElRef.current = el;
      configKeyRef.current = configKey;

      gsap.set(el, {
        transformOrigin: axis === 'scaleY' ? 'bottom center' : 'left center',
        [axis]: 0,
      });

      quickRef.current = reduced
        ? (val) => gsap.set(el, { [axis]: val })
        : gsap.quickTo(el, axis, { duration, ease });
    }

    const clamped = Number.isFinite(ratio)
      ? Math.max(0, Math.min(1, ratio))
      : 0;
    quickRef.current?.(clamped);
  });

  useEffect(() => {
    return () => {
      if (boundElRef.current) {
        gsap.killTweensOf(boundElRef.current);
        boundElRef.current = null;
        quickRef.current = null;
        configKeyRef.current = '';
      }
    };
  }, []);
}

/**
 * Shared magnetic hover highlight surface for list views.
 * - Snaps cleanly in place on initial list entry (never swoops in from row 0).
 * - Glides magnetically between rows on hover with crisp Shoji deceleration.
 * - Fades cleanly on list exit.
 * - Strictly gated to fine pointers (`hover: hover` + `pointer: fine`) and
 *   collapses movement under `prefers-reduced-motion: reduce`.
 */
export function useMagneticListHover({ duration = 0.2 } = {}) {
  const highlightRef = useRef(null);
  const boundHighlightRef = useRef(null);
  const activeRef = useRef(false);
  const activeRowRef = useRef(null);
  const reduced = useReducedMotion();

  const hide = useCallback(() => {
    if (!activeRef.current) return;
    activeRef.current = false;
    activeRowRef.current = null;

    const highlight = highlightRef.current;
    if (!highlight) return;

    gsap.killTweensOf(highlight);
    gsap.to(highlight, {
      opacity: 0,
      duration: reduced ? 0.09 : 0.13,
      ease: EASE.ink,
    });
  }, [reduced]);

  const moveToRow = useCallback(
    (row) => {
      if (!row || !hasFinePointer()) return;
      if (
        row.hasAttribute('disabled') ||
        row.getAttribute('aria-disabled') === 'true'
      ) {
        hide();
        return;
      }

      const highlight = highlightRef.current;
      if (!highlight) return;

      const top = row.offsetTop;
      const height = row.offsetHeight;

      gsap.killTweensOf(highlight);

      const wasActive =
        activeRef.current && boundHighlightRef.current === highlight;
      activeRef.current = true;
      activeRowRef.current = row;
      boundHighlightRef.current = highlight;

      if (!wasActive || reduced) {
        gsap.set(highlight, { y: top, height });
        gsap.to(highlight, {
          opacity: 1,
          duration: reduced ? 0.1 : 0.13,
          ease: EASE.ink,
        });
        return;
      }

      gsap.to(highlight, {
        y: top,
        height,
        opacity: 1,
        duration,
        ease: EASE.shoji,
      });
    },
    [reduced, duration, hide]
  );

  useEffect(() => {
    const onResize = () => {
      if (
        !activeRef.current ||
        !activeRowRef.current ||
        !activeRowRef.current.isConnected ||
        !highlightRef.current
      ) {
        return;
      }
      gsap.set(highlightRef.current, {
        y: activeRowRef.current.offsetTop,
        height: activeRowRef.current.offsetHeight,
      });
    };
    window.addEventListener('resize', onResize);
    return () => {
      window.removeEventListener('resize', onResize);
      if (boundHighlightRef.current) {
        gsap.killTweensOf(boundHighlightRef.current);
      }
      activeRef.current = false;
      activeRowRef.current = null;
      boundHighlightRef.current = null;
    };
  }, []);

  return {
    highlightRef,
    moveToRow,
    hide,
  };
}

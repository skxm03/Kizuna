import gsap from 'gsap';
import { Flip } from 'gsap/Flip';
import { CustomEase } from 'gsap/CustomEase';
import { DrawSVGPlugin } from 'gsap/DrawSVGPlugin';
import { useGSAP } from '@gsap/react';

/**
 * Kizuna Motion System — unified GSAP foundation.
 *
 * Aesthetic language: Japanese editorial restraint (shibui / ma).
 * - Immediate, crisp onset with calm calligraphic deceleration (zero rubbery bounce).
 * - Product UI transitions stay under 300ms; exits run ~30% faster than entrances.
 * - All motion respects prefers-reduced-motion by collapsing spatial travel to gentle fades.
 */

export const EASE_CURVES = Object.freeze({
  // Swift calligraphic onset, long serene brush settle (hero reveals, calligraphy, sumi-e art)
  brush: 'M0,0 C0.19,1 0.22,1 1,1',
  // Weighted sliding paper door — matches CSS --ease-drawer (drawers, sheets, Flip stage glides)
  shoji: 'M0,0 C0.32,0.72 0,1 1,1',
  // Crisp UI ease-out — matches CSS --ease-out (modals, popovers, toasts, routine state changes)
  ink: 'M0,0 C0.23,1 0.32,1 1,1',
  // Symmetric on-screen travel — matches CSS --ease-in-out (kanji flight, cross-screen moves)
  glide: 'M0,0 C0.77,0 0.175,1 1,1',
  // Quiet, decisive exit curve (dismissals, closing overlays, folding scroll toast)
  fold: 'M0,0 C0.55,0.06 0.68,0.19 1,1',
});

export const EASE = Object.freeze({
  brush: 'kizuna.brush',
  shoji: 'kizuna.shoji',
  ink: 'kizuna.ink',
  glide: 'kizuna.glide',
  fold: 'kizuna.fold',
  linear: 'none',
});

/**
 * Duration scale in seconds (GSAP native unit).
 * Operate-mode UI stays <= 0.30s; focal/brand moments live on the rare tier.
 */
export const DURATION = Object.freeze({
  exitFast: 0.12,
  reduced: 0.14,
  exit: 0.15,
  popover: 0.16,
  ui: 0.2,
  drawer: 0.26,
  flip: 0.28,
  scroll: 0.3,
  reveal: 0.48,
  flight: 0.62,
});

export const MOTION_QUERIES = Object.freeze({
  reduced: '(prefers-reduced-motion: reduce)',
  motion: '(prefers-reduced-motion: no-preference)',
  desktop: '(min-width: 768px)',
  mobile: '(max-width: 767px)',
  finePointer: '(hover: hover) and (pointer: fine)',
});

let isRegistered = false;

/**
 * Idempotent one-time registration of GSAP plugins and Kizuna CustomEases.
 * Safe to call in both browser and Node test environments.
 */
export function initKizunaMotion() {
  if (isRegistered) return;
  isRegistered = true;

  gsap.registerPlugin(useGSAP, Flip, CustomEase, DrawSVGPlugin);

  Object.entries(EASE_CURVES).forEach(([key, path]) => {
    CustomEase.create(EASE[key], path);
  });

  gsap.defaults({
    ease: EASE.ink,
    duration: DURATION.ui,
    overwrite: 'auto',
  });

  gsap.config({
    nullTargetWarn: false,
  });

  if (typeof gsap.ticker?.lagSmoothing === 'function') {
    gsap.ticker.lagSmoothing(500, 33);
  }
}

initKizunaMotion();

/**
 * Returns true when the user prefers reduced motion. Safe during SSR/Node tests.
 */
export function prefersReducedMotion() {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia(MOTION_QUERIES.reduced).matches
  );
}

/**
 * Returns true on devices with real hover + fine pointer (prevents sticky touch hovers).
 */
export function hasFinePointer() {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia(MOTION_QUERIES.finePointer).matches
  );
}

/**
 * Non-uniform shrinking stagger for list entrances (never metronomic, always capped).
 * Items beyond `maxAnimated` arrive with the last animated beat so long lists never queue.
 */
export function computeKizunaStaggerDelay(
  index,
  { maxAnimated = 5, maxDelay = 0.12, power = 1.6, reduced = false } = {}
) {
  if (reduced || index <= 0 || maxAnimated <= 1 || maxDelay <= 0) {
    return 0;
  }
  const capped = Math.min(index, maxAnimated - 1);
  const progress = capped / (maxAnimated - 1);
  // Ease-out distribution: early gaps are slightly wider, later gaps shrink naturally
  const eased = 1 - Math.pow(1 - progress, power);
  return Number((eased * maxDelay).toFixed(4));
}

/**
 * GSAP-compatible function-based stagger callback using Kizuna's non-uniform cadence.
 */
export function createKizunaStagger(options = {}) {
  return (index) => computeKizunaStaggerDelay(index, options);
}

/**
 * Clears GSAP inline styles after an entrance settles so responsive CSS remains authoritative.
 */
export function clearMotionProps(
  targets,
  props = 'transform,opacity,clipPath,height,willChange'
) {
  if (!targets) return;
  gsap.set(targets, { clearProps: props });
}

export { gsap, Flip, CustomEase, DrawSVGPlugin, useGSAP };

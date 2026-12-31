import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { KIZUNA_STROKES } from './kizuna-strokes';
import { DURATION, EASE, Flip, gsap, useGSAP } from '@/lib/motion';

const TIME_COMPRESSION = 0.84;
const SETTLE_BREATH_S = 0.05;

export function KizunaKanji({ animated = false, className = '' }) {
  const uid = useId().replace(/:/g, '');

  return (
    <svg
      viewBox="0 0 109 109"
      fill="none"
      aria-hidden="true"
      className={`overflow-visible ${className}`}
    >
      {animated && (
        <defs>
          {KIZUNA_STROKES.map((stroke) => (
            <mask
              key={stroke.id}
              id={`kizuna-mask-${uid}-${stroke.id}`}
              maskUnits="userSpaceOnUse"
              x="-10"
              y="-10"
              width="129"
              height="129"
            >
              <path
                data-kanji-stroke={stroke.id}
                d={stroke.d}
                stroke="#ffffff"
                strokeWidth={stroke.maskWidth}
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </mask>
          ))}
        </defs>
      )}
      {KIZUNA_STROKES.map((stroke) => (
        <g
          key={stroke.id}
          fill="currentColor"
          mask={animated ? `url(#kizuna-mask-${uid}-${stroke.id})` : undefined}
        >
          {stroke.bristles.map((bristle, idx) => (
            <path
              key={idx}
              d={bristle.d}
              fillOpacity={bristle.opacity < 1 ? bristle.opacity : undefined}
            />
          ))}
        </g>
      ))}
    </svg>
  );
}

/**
 * Full-screen opening calligraphy stage powered by GSAP DrawSVG + Flip:
 * 1. Writes 絆 stroke by stroke with calligraphic brush deceleration.
 * 2. Computes live target geometry via Flip.fit() at takeoff and glides seamlessly
 *    into the resting corner slot while dissolving the full-screen field veil.
 * 3. Clicking or pressing Escape smoothly accelerates the remaining strokes into
 *    flight instead of snapping abruptly.
 */
export function KizunaIntroOverlay({ targetRef, onFlightStart, onComplete }) {
  const overlayRef = useRef(null);
  const veilRef = useRef(null);
  const stageKanjiRef = useRef(null);

  const drawTlRef = useRef(null);
  const flightTlRef = useRef(null);
  const flyingRef = useRef(false);
  const completedRef = useRef(false);
  const [isFlying, setIsFlying] = useState(false);

  const callbacksRef = useRef({ onFlightStart, onComplete });
  callbacksRef.current = { onFlightStart, onComplete };

  const startFlight = useCallback(() => {
    if (flyingRef.current || completedRef.current) return;
    flyingRef.current = true;
    setIsFlying(true);
    callbacksRef.current.onFlightStart?.();

    const sourceEl = stageKanjiRef.current;
    const targetEl = targetRef?.current;
    const veilEl = veilRef.current;

    const finish = () => {
      if (completedRef.current) return;
      completedRef.current = true;
      callbacksRef.current.onComplete?.();
    };

    const flightTl = gsap.timeline({ onComplete: finish });
    flightTlRef.current = flightTl;

    if (veilEl) {
      flightTl.to(
        veilEl,
        {
          opacity: 0,
          duration: 0.52,
          ease: EASE.brush,
        },
        0
      );
    }

    if (sourceEl && targetEl) {
      // Fit directly onto the live resting slot geometry at takeoff
      const fitTween = Flip.fit(sourceEl, targetEl, {
        scale: true,
        duration: DURATION.flight,
        ease: EASE.glide,
      });
      if (fitTween) {
        flightTl.add(fitTween, 0);
      }
    }
  }, [targetRef]);

  const handleAccelerate = useCallback(() => {
    if (completedRef.current) return;
    if (flyingRef.current) {
      flightTlRef.current?.timeScale(2.4);
      return;
    }
    if (drawTlRef.current) {
      // Sweep remaining brush strokes briskly into flight instead of snapping
      drawTlRef.current.timeScale(4.5);
    } else {
      startFlight();
    }
  }, [startFlight]);

  useGSAP(
    () => {
      const container = overlayRef.current;
      if (!container) return undefined;

      const strokePaths = KIZUNA_STROKES.map((stroke) => ({
        stroke,
        el: container.querySelector(`[data-kanji-stroke="${stroke.id}"]`),
      })).filter((entry) => entry.el);

      // Set all mask paths to 0% before first paint
      gsap.set(
        strokePaths.map((entry) => entry.el),
        { drawSVG: '0%', opacity: 0 }
      );

      const drawTl = gsap.timeline({
        onComplete: startFlight,
      });
      drawTlRef.current = drawTl;

      strokePaths.forEach(({ stroke, el }) => {
        const startSec = (stroke.delay / 1000) * TIME_COMPRESSION;
        const durSec = Math.max(0.08, (stroke.duration / 1000) * TIME_COMPRESSION);

        drawTl.set(el, { opacity: 1 }, startSec);
        drawTl.to(
          el,
          {
            drawSVG: '100%',
            duration: durSec,
            ease: EASE.brush,
          },
          startSec
        );
      });

      // Brief calligraphic breath before takeoff
      drawTl.to({}, { duration: SETTLE_BREATH_S });

      return () => {
        drawTl.kill();
        flightTlRef.current?.kill();
        drawTlRef.current = null;
        flightTlRef.current = null;
      };
    },
    { scope: overlayRef, dependencies: [startFlight] }
  );

  // Allow brisk skip via Escape
  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === 'Escape') handleAccelerate();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handleAccelerate]);

  // Keep landing exact if the viewport resizes mid-flight
  useEffect(() => {
    if (!isFlying) return undefined;
    const handleResize = () => {
      const sourceEl = stageKanjiRef.current;
      const targetEl = targetRef?.current;
      if (!sourceEl || !targetEl || completedRef.current) return;

      const prevTl = flightTlRef.current;
      const remaining = prevTl
        ? Math.max(0.16, prevTl.duration() * (1 - prevTl.progress()))
        : DURATION.ui;

      prevTl?.kill();

      const nextTl = gsap.timeline({
        onComplete: () => {
          if (completedRef.current) return;
          completedRef.current = true;
          callbacksRef.current.onComplete?.();
        },
      });
      flightTlRef.current = nextTl;

      if (veilRef.current) {
        nextTl.to(veilRef.current, { opacity: 0, duration: remaining * 0.8, ease: EASE.brush }, 0);
      }

      const fitTween = Flip.fit(sourceEl, targetEl, {
        scale: true,
        duration: remaining,
        ease: EASE.glide,
      });
      if (fitTween) {
        nextTl.add(fitTween, 0);
      }
    };
    window.addEventListener('resize', handleResize);
    return () => window.removeEventListener('resize', handleResize);
  }, [isFlying, targetRef]);

  return (
    <div
      ref={overlayRef}
      onClick={handleAccelerate}
      className={`fixed inset-0 z-40 flex items-center justify-center ${
        isFlying ? 'pointer-events-none' : 'cursor-pointer'
      }`}
    >
      {/* Full-screen scarlet (light) / sumi (dark) veil that dissolves as the kanji glides home */}
      <div
        ref={veilRef}
        aria-hidden="true"
        className="absolute inset-0 bg-[var(--field)]"
      />

      {/* Calligraphic 絆 SVG — writes centered via DrawSVG, then Flip-glides to its resting spot */}
      <div
        ref={stageKanjiRef}
        className="relative z-10 h-[clamp(168px,28vw,270px)] w-[clamp(168px,28vw,270px)] text-[var(--mark)] will-change-transform"
      >
        <KizunaKanji animated className="h-full w-full" />
      </div>
    </div>
  );
}

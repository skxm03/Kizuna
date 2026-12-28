import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { KIZUNA_STROKES } from './kizuna-strokes';

// Last stroke ends at 1305 + 215 = 1520ms; brief 60ms settle before flying into place
const DRAW_COMPLETE_MS = 1580;
const FLIGHT_DURATION_MS = 720;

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
                d={stroke.d}
                stroke="#ffffff"
                strokeWidth={stroke.maskWidth}
                strokeLinecap="round"
                strokeLinejoin="round"
                pathLength="100"
                className="kizuna-kanji-stroke"
                style={{
                  '--stroke-delay': `${stroke.delay}ms`,
                  '--stroke-duration': `${stroke.duration}ms`,
                }}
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
 * Full-screen opening calligraphy stage:
 * 1. Writes 絆 stroke by stroke in the center of the viewport.
 * 2. Measures the resting kanji slot (`targetRef`) and flies seamlessly via
 *    GPU-composited FLIP transform while revealing the landing page underneath.
 */
export function KizunaIntroOverlay({ targetRef, onFlightStart, onComplete }) {
  const stageKanjiRef = useRef(null);
  const [flightStyle, setFlightStyle] = useState(null);
  const [isFlying, setIsFlying] = useState(false);
  const completedRef = useRef(false);

  const triggerFlight = () => {
    if (isFlying || completedRef.current) return;

    const sourceEl = stageKanjiRef.current;
    const targetEl = targetRef?.current;

    if (sourceEl && targetEl) {
      const src = sourceEl.getBoundingClientRect();
      const dst = targetEl.getBoundingClientRect();

      const dx = dst.left + dst.width / 2 - (src.left + src.width / 2);
      const dy = dst.top + dst.height / 2 - (src.top + src.height / 2);
      const scale = src.width > 0 ? dst.width / src.width : 1;

      setFlightStyle({
        transform: `translate3d(${dx.toFixed(2)}px, ${dy.toFixed(2)}px, 0) scale(${scale.toFixed(4)})`,
      });
    }

    setIsFlying(true);
    onFlightStart?.();
  };

  // Start flight right after stroke 11 finishes
  useEffect(() => {
    const drawTimer = window.setTimeout(triggerFlight, DRAW_COMPLETE_MS);
    return () => window.clearTimeout(drawTimer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Unmount cleanly when flight finishes
  useEffect(() => {
    if (!isFlying) return undefined;
    const doneTimer = window.setTimeout(() => {
      if (!completedRef.current) {
        completedRef.current = true;
        onComplete?.();
      }
    }, FLIGHT_DURATION_MS + 40);
    return () => window.clearTimeout(doneTimer);
  }, [isFlying, onComplete]);

  // Allow skipping on Escape
  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === 'Escape') triggerFlight();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isFlying]);

  // Recalculate if window resizes mid-flight so landing stays exact
  useLayoutEffect(() => {
    if (!isFlying) return undefined;
    const handleResize = () => {
      const sourceEl = stageKanjiRef.current;
      const targetEl = targetRef?.current;
      if (!sourceEl || !targetEl) return;
      const dst = targetEl.getBoundingClientRect();
      const cx = window.innerWidth / 2;
      const cy = window.innerHeight / 2;
      const baseSize = sourceEl.offsetWidth || 1;
      const dx = dst.left + dst.width / 2 - cx;
      const dy = dst.top + dst.height / 2 - cy;
      const scale = dst.width / baseSize;
      setFlightStyle({
        transform: `translate3d(${dx.toFixed(2)}px, ${dy.toFixed(2)}px, 0) scale(${scale.toFixed(4)})`,
      });
    };
    window.addEventListener('resize', handleResize);
    return () => window.removeEventListener('resize', handleResize);
  }, [isFlying, targetRef]);

  return (
    <div
      onClick={triggerFlight}
      className={`fixed inset-0 z-40 flex items-center justify-center ${
        isFlying ? 'pointer-events-none' : 'cursor-pointer'
      }`}
    >
      {/* Full-screen scarlet (light) / sumi (dark) veil that dissolves as the kanji flies home */}
      <div
        aria-hidden="true"
        className="absolute inset-0 bg-[var(--field)] transition-opacity duration-[620ms] ease-[var(--ease-out)]"
        style={{ opacity: isFlying ? 0 : 1 }}
      />

      {/* Calligraphic 絆 SVG — writes centered, then FLIP-glides to its resting spot */}
      <div
        ref={stageKanjiRef}
        className="relative z-10 h-[clamp(168px,28vw,270px)] w-[clamp(168px,28vw,270px)] text-[var(--mark)] will-change-transform"
        style={{
          transition: isFlying
            ? `transform ${FLIGHT_DURATION_MS}ms var(--ease-in-out)`
            : 'none',
          transform: flightStyle?.transform || 'translate3d(0, 0, 0) scale(1)',
        }}
      >
        <KizunaKanji animated={!isFlying} className="h-full w-full" />
      </div>
    </div>
  );
}

import { useEffect, useLayoutEffect, useRef, useState } from 'react';

/**
 * Authentic 11-stroke calligraphy paths for 絆 (U+7D46, Kizuna — "the bond").
 * Stroke paths from KanjiVG (http://kanjivg.tagaini.net) by Ulrich Apel,
 * licensed under Creative Commons Attribution-Share Alike 3.0 (CC BY-SA 3.0).
 */
const KIZUNA_STROKES = [
  // Left radical: 糸 (Thread, strokes 1–6)
  {
    id: 's1',
    d: 'M28.4,12.17c0.36,1.42,0.1,2.82-0.68,4.26c-3.96,7.31-8.96,14.06-13.78,19.51c-1.12,1.27-0.66,3.31,0.81,3.84c3.79,1.38,9.06,3.16,12.1,5.58',
    delay: 60,
    duration: 165,
    width: 5.4,
  },
  {
    id: 's2',
    d: 'M39.18,23.86c0.87,1.74,0.12,3.21-0.82,4.66c-6.09,9.36-15.57,22.48-22.77,30.55c-1.05,1.18-0.66,3.92,2.03,2.99c4.76-1.64,15.58-5.06,21.71-6.63',
    delay: 205,
    duration: 210,
    width: 5.8,
  },
  {
    id: 's3',
    d: 'M34.25,46.25c3.35,2.43,8.66,9.97,9.5,13.75',
    delay: 395,
    duration: 95,
    width: 5.1,
  },
  {
    id: 's4',
    d: 'M28.89,61.62c0.87,0.87,1.23,2.51,1.23,3.84c0,8.21-0.07,21.26-0.1,28.67c-0.01,2.34-0.02,4.12-0.02,5',
    delay: 475,
    duration: 145,
    width: 5.7,
  },
  {
    id: 's5',
    d: 'M21.35,72.6c0.27,1.4,0.02,2.28-0.41,3.47c-1.61,4.49-6.3,12.35-8.95,16.12',
    delay: 605,
    duration: 105,
    width: 5.1,
  },
  {
    id: 's6',
    d: 'M37.38,69.88c4.27,3.33,7.55,11.08,8.55,14.1',
    delay: 695,
    duration: 100,
    width: 5.1,
  },
  // Right component: 半 (Half, strokes 7–11) — brief brush-lift breath after 糸
  {
    id: 's7',
    d: 'M60.49,22.75c0.13,1.11-0.04,2.17-0.61,3.12c-2.62,4.38-7.47,9.8-13.88,14.88',
    delay: 845,
    duration: 115,
    width: 5.2,
  },
  {
    id: 's8',
    d: 'M81.09,21.04c5.34,2.68,13.81,11.01,15.15,15.17',
    delay: 945,
    duration: 110,
    width: 5.2,
  },
  {
    id: 's9',
    d: 'M55.31,45.2c1.72,0.46,3.56,0.26,5.3,0.12c8.13-0.64,17.87-1.38,26.02-1.66c1.66-0.06,3.25-0.06,4.89,0.21',
    delay: 1040,
    duration: 145,
    width: 5.6,
  },
  {
    id: 's10',
    d: 'M49,65.23c1.94,0.61,4.14,0.6,6.12,0.48c9.85-0.6,30.11-2.14,37.88-2.56c1.88-0.1,4.25-0.03,5.5,0.5',
    delay: 1165,
    duration: 160,
    width: 5.8,
  },
  {
    id: 's11',
    d: 'M69.62,11.75c1.13,1.13,1.46,2.62,1.46,3.69c0,0.84,0.02,53.37,0.03,75.31c0,4.3,0,7.42,0,8.75',
    delay: 1305,
    duration: 215,
    width: 6.0,
  },
];

// Last stroke ends at 1305 + 215 = 1520ms; brief 60ms settle before flying into place
const DRAW_COMPLETE_MS = 1580;
const FLIGHT_DURATION_MS = 720;

export function KizunaKanji({ animated = false, className = '' }) {
  return (
    <svg
      viewBox="0 0 109 109"
      fill="none"
      aria-hidden="true"
      className={className}
    >
      {KIZUNA_STROKES.map((stroke) => (
        <path
          key={stroke.id}
          d={stroke.d}
          stroke="currentColor"
          strokeWidth={stroke.width}
          strokeLinecap="round"
          strokeLinejoin="round"
          pathLength={animated ? '100' : undefined}
          className={animated ? 'kizuna-kanji-stroke' : undefined}
          style={
            animated
              ? {
                  '--stroke-delay': `${stroke.delay}ms`,
                  '--stroke-duration': `${stroke.duration}ms`,
                }
              : undefined
          }
        />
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

import { useRef } from 'react';
import { gsap } from '@/lib/motion';
import { useMotionMatchMedia, useReducedMotion } from '@/lib/use-motion';

/**
 * Ambient monochrome drifting sakura petals strictly clipped to the login brand field.
 * Uses decoupled GSAP loops (vertical fall, independent sinusoidal wind sway, and
 * gentle 3D flutter) with incommensurate periods so petals drift organically without
 * robotic repetition. Automatically hidden under prefers-reduced-motion: reduce and
 * paused when the browser tab is hidden.
 */
const PETALS = [
  { id: 'p1', left: '12%', size: 16, fallDur: 12.6, delay: 0.0, drift: -54, sway: 22, swayDur: 3.7, flutterDur: 2.9, rot: 145, opacity: 0.36 },
  { id: 'p2', left: '64%', size: 20, fallDur: 11.9, delay: 0.3, drift: -46, sway: -24, swayDur: 4.1, flutterDur: 3.3, rot: 125, opacity: 0.42 },
  { id: 'p3', left: '36%', size: 18, fallDur: 13.4, delay: 0.7, drift: -58, sway: 20, swayDur: 3.3, flutterDur: 2.7, rot: 160, opacity: 0.38 },
  { id: 'p4', left: '84%', size: 15, fallDur: 12.9, delay: 1.2, drift: -62, sway: -19, swayDur: 4.4, flutterDur: 3.1, rot: 175, opacity: 0.34 },
  { id: 'p5', left: '22%', size: 13, fallDur: 14.3, delay: 1.8, drift: -66, sway: 23, swayDur: 3.9, flutterDur: 2.5, rot: 190, opacity: 0.30 },
  { id: 'p6', left: '50%', size: 19, fallDur: 12.2, delay: 2.4, drift: -50, sway: -26, swayDur: 4.6, flutterDur: 3.5, rot: 140, opacity: 0.40 },
  { id: 'p7', left: '74%', size: 14, fallDur: 13.8, delay: 3.1, drift: -64, sway: 21, swayDur: 3.5, flutterDur: 2.8, rot: 200, opacity: 0.32 },
  { id: 'p8', left: '8%', size: 12, fallDur: 15.2, delay: 3.8, drift: -70, sway: -18, swayDur: 4.2, flutterDur: 2.6, rot: 210, opacity: 0.28 },
  { id: 'p9', left: '92%', size: 19, fallDur: 12.1, delay: 4.5, drift: -56, sway: 19, swayDur: 3.8, flutterDur: 3.2, rot: 145, opacity: 0.42 },
  { id: 'p10', left: '43%', size: 15, fallDur: 13.5, delay: 5.2, drift: -48, sway: -18, swayDur: 4.3, flutterDur: 2.9, rot: 160, opacity: 0.36 },
  { id: 'p11', left: '28%', size: 21, fallDur: 11.7, delay: 6.0, drift: -44, sway: 21, swayDur: 4.7, flutterDur: 3.6, rot: 120, opacity: 0.44 },
  { id: 'p12', left: '78%', size: 17, fallDur: 12.4, delay: 6.8, drift: -52, sway: -20, swayDur: 3.6, flutterDur: 3.0, rot: 155, opacity: 0.38 },
  { id: 'p13', left: '57%', size: 12, fallDur: 14.8, delay: 7.6, drift: -74, sway: 17, swayDur: 4.0, flutterDur: 2.4, rot: 220, opacity: 0.28 },
  { id: 'p14', left: '16%', size: 14, fallDur: 14.1, delay: 8.4, drift: -68, sway: -22, swayDur: 3.4, flutterDur: 2.8, rot: 185, opacity: 0.32 },
  { id: 'p15', left: '68%', size: 11, fallDur: 15.7, delay: 9.2, drift: -78, sway: 16, swayDur: 4.5, flutterDur: 2.3, rot: 235, opacity: 0.26 },
  { id: 'p16', left: '96%', size: 16, fallDur: 13.0, delay: 10.0, drift: -62, sway: -21, swayDur: 3.9, flutterDur: 3.1, rot: 180, opacity: 0.34 },
];

export function SakuraDrift() {
  const layerRef = useRef(null);
  const reduced = useReducedMotion();

  useMotionMatchMedia(
    ({ isReduced, isMobile }) => {
      if (isReduced || !layerRef.current) return undefined;

      const tracks = [];
      const container = layerRef.current;

      PETALS.forEach((p, idx) => {
        // Keep mobile lighter (8 petals) matching hidden sm:block
        if (isMobile && idx % 2 === 1) return;

        const carrier = container.querySelector(`[data-petal-carrier="${p.id}"]`);
        const leaf = container.querySelector(`[data-petal-leaf="${p.id}"]`);
        if (!carrier || !leaf) return;

        gsap.set(carrier, { y: '-10vh', x: 0, opacity: 0 });
        gsap.set(leaf, { x: 0, rotation: 0, scaleX: 1 });

        // 1. Continuous diagonal fall with soft fade-in/out envelope
        const fallTl = gsap.timeline({ repeat: -1, delay: p.delay });
        fallTl
          .to(
            carrier,
            {
              y: '112vh',
              x: p.drift,
              duration: p.fallDur,
              ease: 'none',
            },
            0
          )
          .to(
            carrier,
            {
              opacity: p.opacity,
              duration: p.fallDur * 0.12,
              ease: 'power1.out',
            },
            0
          )
          .to(
            carrier,
            {
              opacity: 0,
              duration: p.fallDur * 0.14,
              ease: 'power1.in',
            },
            p.fallDur * 0.86
          );

        // 2. Decoupled horizontal wind sway
        const swayTween = gsap.to(leaf, {
          x: p.sway,
          duration: p.swayDur,
          ease: 'sine.inOut',
          yoyo: true,
          repeat: -1,
          delay: p.delay * 0.35,
        });

        // 3. Gentle organic tumble & width flutter
        const flutterTween = gsap.to(leaf, {
          rotation: `+=${p.rot}`,
          scaleX: 0.62,
          duration: p.flutterDur,
          ease: 'sine.inOut',
          yoyo: true,
          repeat: -1,
          delay: p.delay * 0.2,
        });

        tracks.push(fallTl, swayTween, flutterTween);
      });

      const handleVisibility = () => {
        const paused = document.hidden;
        tracks.forEach((t) => (paused ? t.pause() : t.resume()));
      };
      document.addEventListener('visibilitychange', handleVisibility);

      return () => {
        document.removeEventListener('visibilitychange', handleVisibility);
        tracks.forEach((t) => t.kill());
      };
    },
    { scope: layerRef, dependencies: [reduced] }
  );

  if (reduced) return null;

  return (
    <div
      ref={layerRef}
      aria-hidden="true"
      className="kizuna-petals-layer pointer-events-none absolute inset-0 overflow-hidden select-none"
    >
      {PETALS.map((p, idx) => (
        <div
          key={p.id}
          data-petal-carrier={p.id}
          className={`absolute -top-8 opacity-0 will-change-transform ${
            idx % 2 === 1 ? 'hidden sm:block' : ''
          }`}
          style={{ left: p.left }}
        >
          <svg
            data-petal-leaf={p.id}
            viewBox="0 0 20 24"
            fill="currentColor"
            width={p.size}
            height={Math.round(p.size * 1.2)}
            className="block text-[var(--mark)] transition-colors duration-300 ease-[var(--ease-out)] will-change-transform"
          >
            {/* Minimal notched sakura petal silhouette */}
            <path d="M10 23C5.2 19.6 1.5 14.3 1.5 8.8C1.5 4.5 4.4 1.2 8.1 1.2C9.1 1.2 9.7 2.1 10 3.3C10.3 2.1 10.9 1.2 11.9 1.2C15.6 1.2 18.5 4.5 18.5 8.8C18.5 14.3 14.8 19.6 10 23Z" />
          </svg>
        </div>
      ))}
    </div>
  );
}

/**
 * Ambient monochrome drifting sakura petals strictly clipped to the login brand field.
 * Mounted when the page reveals so petals begin falling from the top right as the page fades in.
 * Automatically hidden under prefers-reduced-motion: reduce via CSS.
 */
const PETALS = [
  { id: 'p1', left: '12%', size: 16, duration: '12s', delay: '0s', drift: '-55px', sway: '22px', rot: '150deg', opacity: 0.36 },
  { id: 'p2', left: '64%', size: 20, duration: '11.5s', delay: '0.3s', drift: '-48px', sway: '24px', rot: '130deg', opacity: 0.42 },
  { id: 'p3', left: '36%', size: 18, duration: '13s', delay: '0.7s', drift: '-58px', sway: '-20px', rot: '165deg', opacity: 0.38 },
  { id: 'p4', left: '84%', size: 15, duration: '12.5s', delay: '1.2s', drift: '-62px', sway: '20px', rot: '175deg', opacity: 0.34 },
  { id: 'p5', left: '22%', size: 13, duration: '14s', delay: '1.8s', drift: '-68px', sway: '-22px', rot: '195deg', opacity: 0.30 },
  { id: 'p6', left: '50%', size: 19, duration: '12s', delay: '2.4s', drift: '-52px', sway: '26px', rot: '140deg', opacity: 0.40 },
  { id: 'p7', left: '74%', size: 14, duration: '13.5s', delay: '3.1s', drift: '-66px', sway: '-24px', rot: '205deg', opacity: 0.32 },
  { id: 'p8', left: '8%', size: 12, duration: '15s', delay: '3.8s', drift: '-72px', sway: '18px', rot: '210deg', opacity: 0.28 },
  { id: 'p9', left: '92%', size: 19, duration: '11.8s', delay: '4.5s', drift: '-58px', sway: '-18px', rot: '145deg', opacity: 0.42 },
  { id: 'p10', left: '43%', size: 15, duration: '13.2s', delay: '5.2s', drift: '-50px', sway: '18px', rot: '160deg', opacity: 0.36 },
  { id: 'p11', left: '28%', size: 21, duration: '11.5s', delay: '6.0s', drift: '-46px', sway: '-20px', rot: '125deg', opacity: 0.44 },
  { id: 'p12', left: '78%', size: 17, duration: '12s', delay: '6.8s', drift: '-54px', sway: '20px', rot: '155deg', opacity: 0.38 },
  { id: 'p13', left: '57%', size: 12, duration: '14.5s', delay: '7.6s', drift: '-76px', sway: '-18px', rot: '225deg', opacity: 0.28 },
  { id: 'p14', left: '16%', size: 14, duration: '14s', delay: '8.4s', drift: '-70px', sway: '22px', rot: '190deg', opacity: 0.32 },
  { id: 'p15', left: '68%', size: 11, duration: '15.5s', delay: '9.2s', drift: '-82px', sway: '-16px', rot: '240deg', opacity: 0.26 },
  { id: 'p16', left: '96%', size: 16, duration: '12.8s', delay: '10.0s', drift: '-64px', sway: '-22px', rot: '185deg', opacity: 0.34 },
];

export function SakuraDrift() {
  return (
    <div
      aria-hidden="true"
      className="kizuna-petals-layer pointer-events-none absolute inset-0 overflow-hidden select-none"
    >
      {PETALS.map((p, idx) => (
        <svg
          key={p.id}
          viewBox="0 0 20 24"
          fill="currentColor"
          width={p.size}
          height={Math.round(p.size * 1.2)}
          className={`kizuna-petal absolute -top-8 text-[var(--mark)] transition-colors duration-300 ease-[var(--ease-out)] ${
            idx % 2 === 1 ? 'hidden sm:block' : ''
          }`}
          style={{
            left: p.left,
            '--petal-duration': p.duration,
            '--petal-delay': p.delay,
            '--petal-drift': p.drift,
            '--petal-sway': p.sway,
            '--petal-rot': p.rot,
            '--petal-opacity': p.opacity,
          }}
        >
          {/* Minimal notched sakura petal silhouette */}
          <path d="M10 23C5.2 19.6 1.5 14.3 1.5 8.8C1.5 4.5 4.4 1.2 8.1 1.2C9.1 1.2 9.7 2.1 10 3.3C10.3 2.1 10.9 1.2 11.9 1.2C15.6 1.2 18.5 4.5 18.5 8.8C18.5 14.3 14.8 19.6 10 23Z" />
        </svg>
      ))}
    </div>
  );
}

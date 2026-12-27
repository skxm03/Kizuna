/**
 * Enso (円相) calligraphic ink-circle loader.
 * Draws an open scarlet brush stroke smoothly on the GPU compositor.
 */
export function EnsoLoader({ size = 'md', label, className = '' }) {
  const sizes = {
    sm: 'h-4 w-4',
    md: 'h-7 w-7',
    lg: 'h-11 w-11',
  };

  const strokes = {
    sm: 3.4,
    md: 3.0,
    lg: 2.6,
  };

  return (
    <div
      role="status"
      aria-live="polite"
      className={`inline-flex items-center gap-3 ${className}`}
    >
      <svg
        viewBox="0 0 48 48"
        fill="none"
        aria-hidden="true"
        className={`shrink-0 ${sizes[size] || sizes.md}`}
      >
        {/* Subtle static paper-ink guide */}
        <circle
          cx="24"
          cy="24"
          r="18"
          stroke="var(--rule)"
          strokeWidth={strokes[size] || strokes.md}
          opacity="0.45"
        />
        {/* Open organic Enso brush stroke */}
        <path
          d="M 27.5 6.4 C 37.8 8.3 43.2 18.1 41.2 28.4 C 39.2 38.4 29.1 44.3 18.9 41.6 C 9.2 39.0 4.4 29.0 7.1 19.2 C 9.3 11.4 16.0 6.5 23.4 6.1"
          stroke="var(--red)"
          strokeWidth={strokes[size] || strokes.md}
          strokeLinecap="round"
          pathLength="100"
          className="kizuna-enso-path"
        />
      </svg>
      {label ? (
        <span className="font-ui text-sm text-[var(--ink2)]">{label}</span>
      ) : (
        <span className="sr-only">Loading</span>
      )}
    </div>
  );
}

/**
 * Tapered 2px scarlet ink progress line for top-of-viewport / top-of-header loading.
 */
export function InkProgressBar({ className = '' }) {
  return (
    <div
      aria-hidden="true"
      className={`pointer-events-none h-[2px] w-full overflow-hidden bg-[var(--rule)]/50 ${className}`}
    >
      <div className="kizuna-ink-bar h-full w-2/5 bg-[var(--red)]" />
    </div>
  );
}

/**
 * Crisp self-drawing SVG checkmark for copy confirmations.
 */
export function AnimatedCheck({ className = 'h-3.5 w-3.5 text-[var(--ok)]' }) {
  return (
    <svg
      viewBox="0 0 16 16"
      fill="none"
      aria-hidden="true"
      className={className}
    >
      <path
        d="M3.2 8.4L6.6 11.6L12.8 4.6"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
        strokeLinejoin="round"
        pathLength="100"
        className="kizuna-check-stroke"
      />
    </svg>
  );
}

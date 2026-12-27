import { useCallback, useEffect, useRef, useState } from 'react';
import { Moon, Sun } from 'lucide-react';
import { flushSync } from 'react-dom';
import { cn } from '@/lib/utils';

function polygonCollapsed(point, vertexCount) {
  const pairs = Array.from({ length: vertexCount }, () => point).join(', ');
  return `polygon(${pairs})`;
}

function getThemeTransitionClipPaths(
  variant,
  cx,
  cy,
  maxRadius,
  viewportWidth,
  viewportHeight,
) {
  const toX = (x) => `${(x / viewportWidth) * 100}%`;
  const toY = (y) => `${(y / viewportHeight) * 100}%`;
  const point = (x, y) => `${toX(x)} ${toY(y)}`;
  const cxPx = Math.round(cx);
  const cyPx = Math.round(cy);
  const rPx = Math.ceil(maxRadius * 1.12);

  switch (variant) {
    case 'circle':
      return [
        `circle(0px at ${cxPx}px ${cyPx}px)`,
        `circle(${rPx}px at ${cxPx}px ${cyPx}px)`,
      ];
    case 'square': {
      const halfW = Math.max(cx, viewportWidth - cx);
      const halfH = Math.max(cy, viewportHeight - cy);
      const halfSide = Math.max(halfW, halfH) * 1.05;
      const end = [
        point(cx - halfSide, cy - halfSide),
        point(cx + halfSide, cy - halfSide),
        point(cx + halfSide, cy + halfSide),
        point(cx - halfSide, cy + halfSide),
      ].join(', ');
      return [polygonCollapsed(point(cx, cy), 4), `polygon(${end})`];
    }
    case 'rectangle': {
      const w = Math.max(cx, viewportWidth - cx) * 1.05;
      const h = Math.max(cy, viewportHeight - cy) * 1.05;
      const end = [
        point(cx - w, cy - h),
        point(cx + w, cy - h),
        point(cx + w, cy + h),
        point(cx - w, cy + h),
      ].join(', ');
      return [polygonCollapsed(point(cx, cy), 4), `polygon(${end})`];
    }
    case 'triangle': {
      const R = maxRadius * 1.5;
      const start = [point(cx, cy), point(cx, cy), point(cx, cy)].join(', ');
      const end = [
        point(cx, cy - R),
        point(cx + R * Math.cos(Math.PI / 6), cy + R * Math.sin(Math.PI / 6)),
        point(cx - R * Math.cos(Math.PI / 6), cy + R * Math.sin(Math.PI / 6)),
      ].join(', ');
      return [`polygon(${start})`, `polygon(${end})`];
    }
    case 'diamond': {
      const R = maxRadius * 1.1;
      const end = [
        point(cx, cy - R),
        point(cx + R, cy),
        point(cx, cy + R),
        point(cx - R, cy),
      ].join(', ');
      return [polygonCollapsed(point(cx, cy), 4), `polygon(${end})`];
    }
    case 'hexagon': {
      const R = maxRadius * 1.1;
      const verts = [];
      for (let i = 0; i < 6; i++) {
        const a = (i * Math.PI) / 3 - Math.PI / 6;
        verts.push(point(cx + R * Math.cos(a), cy + R * Math.sin(a)));
      }
      return [polygonCollapsed(point(cx, cy), 6), `polygon(${verts.join(', ')})`];
    }
    case 'star': {
      const R = maxRadius * 1.25;
      const innerRatio = 0.42;
      const starPolygon = (radius) => {
        const verts = [];
        for (let i = 0; i < 5; i++) {
          const outerA = (i * 2 * Math.PI) / 5 - Math.PI / 2;
          const innerA = outerA + Math.PI / 5;
          verts.push(
            point(cx + radius * Math.cos(outerA), cy + radius * Math.sin(outerA)),
          );
          verts.push(
            point(
              cx + radius * innerRatio * Math.cos(innerA),
              cy + radius * innerRatio * Math.sin(innerA),
            ),
          );
        }
        return `polygon(${verts.join(', ')})`;
      };
      const startR = Math.max(2, R * 0.025);
      return [starPolygon(startR), starPolygon(R)];
    }
    default:
      return [
        `circle(0px at ${cxPx}px ${cyPx}px)`,
        `circle(${rPx}px at ${cxPx}px ${cyPx}px)`,
      ];
  }
}

function readIsDark() {
  const root = document.documentElement;
  return (
    root.getAttribute('data-theme') === 'dark' || root.classList.contains('dark')
  );
}

export function ThemeToggle({
  className,
  duration = 450,
  variant = 'circle',
  fromCenter = false,
  candy = false,
  theme,
  onThemeChange,
  ...props
}) {
  const shape = variant ?? 'circle';
  const isControlled = theme !== undefined;
  const [internalIsDark, setInternalIsDark] = useState(false);
  const isDark = isControlled ? theme === 'dark' : internalIsDark;
  const buttonRef = useRef(null);
  const isTransitioningRef = useRef(false);
  const activeAnimRef = useRef(null);

  const cancelAnim = useCallback(() => {
    activeAnimRef.current?.cancel();
    activeAnimRef.current = null;
  }, []);

  useEffect(() => {
    return () => {
      cancelAnim();
      const root = document.documentElement;
      if (root.dataset.magicuiThemeVt !== 'active') return;
      delete root.dataset.magicuiThemeVt;
      root.style.removeProperty('--magicui-theme-toggle-vt-duration');
      root.style.removeProperty('--magicui-theme-vt-clip-from');
    };
  }, [cancelAnim]);

  useEffect(() => {
    if (isControlled) return undefined;

    const updateTheme = () => {
      setInternalIsDark(readIsDark());
    };

    updateTheme();

    const observer = new MutationObserver(updateTheme);
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class', 'data-theme'],
    });

    const handleStorage = (e) => {
      if (e.key === 'kizuna-theme' || e.key === 'theme') {
        updateTheme();
      }
    };

    window.addEventListener('storage', handleStorage);
    window.addEventListener('theme-change', updateTheme);

    return () => {
      observer.disconnect();
      window.removeEventListener('storage', handleStorage);
      window.removeEventListener('theme-change', updateTheme);
    };
  }, [isControlled]);

  const toggleTheme = useCallback(() => {
    const button = buttonRef.current;
    if (
      !button ||
      isTransitioningRef.current ||
      document.documentElement.dataset.magicuiThemeVt === 'active'
    ) {
      return;
    }

    const viewportWidth = window.innerWidth;
    const viewportHeight = window.innerHeight;

    let cx;
    let cy;

    if (fromCenter) {
      cx = viewportWidth / 2;
      cy = viewportHeight / 2;
    } else {
      const rect = button.getBoundingClientRect();
      cx = rect.left + rect.width / 2;
      cy = rect.top + rect.height / 2;
    }

    const maxRadius = Math.hypot(
      Math.max(cx, viewportWidth - cx),
      Math.max(cy, viewportHeight - cy),
    );

    const clipPath = getThemeTransitionClipPaths(
      shape,
      cx,
      cy,
      maxRadius,
      viewportWidth,
      viewportHeight,
    );

    const applyTheme = () => {
      const nextIsDark = !readIsDark();
      const nextTheme = nextIsDark ? 'dark' : 'light';
      const root = document.documentElement;

      root.setAttribute('data-theme', nextTheme);
      root.classList.toggle('dark', nextIsDark);
      root.style.colorScheme = nextTheme;

      if (isControlled) {
        onThemeChange?.(nextTheme);
      } else {
        setInternalIsDark(nextIsDark);
      }

      try {
        localStorage.setItem('kizuna-theme', nextTheme);
        localStorage.setItem('theme', nextTheme);
      } catch {
        // Ignore storage errors
      }

      window.dispatchEvent(
        new CustomEvent('theme-change', { detail: { theme: nextTheme } }),
      );
    };

    if (
      typeof document === 'undefined' ||
      !('startViewTransition' in document) ||
      typeof document.startViewTransition !== 'function' ||
      window.matchMedia('(prefers-reduced-motion: reduce)').matches
    ) {
      applyTheme();
      return;
    }

    const canAnimatePseudo = (() => {
      try {
        const test = document.documentElement.animate(
          { opacity: [1, 1] },
          { duration: 1, pseudoElement: '::view-transition-new(root)' },
        );
        test.cancel();
        return true;
      } catch {
        return false;
      }
    })();

    if (!canAnimatePseudo) {
      try {
        document.startViewTransition(() => {
          flushSync(applyTheme);
        });
      } catch {
        applyTheme();
      }
      return;
    }

    cancelAnim();

    const root = document.documentElement;
    root.dataset.magicuiThemeVt = 'active';
    root.style.setProperty('--magicui-theme-toggle-vt-duration', `${duration}ms`);
    root.style.setProperty('--magicui-theme-vt-clip-from', clipPath[0]);

    let safetyTimer;

    const cleanup = () => {
      if (safetyTimer) {
        clearTimeout(safetyTimer);
        safetyTimer = undefined;
      }
      isTransitioningRef.current = false;
      delete root.dataset.magicuiThemeVt;
      root.style.removeProperty('--magicui-theme-toggle-vt-duration');
      root.style.removeProperty('--magicui-theme-vt-clip-from');
      cancelAnim();
    };

    isTransitioningRef.current = true;
    safetyTimer = setTimeout(cleanup, duration + 250);

    let transition;
    try {
      transition = document.startViewTransition(() => {
        flushSync(applyTheme);
      });
    } catch {
      cleanup();
      applyTheme();
      return;
    }

    if (typeof transition?.finished?.finally === 'function') {
      transition.finished.finally(cleanup).catch(() => {
        cleanup();
      });
    } else {
      cleanup();
    }

    const ready = transition?.ready;
    if (ready && typeof ready.then === 'function') {
      ready
        .then(() => {
          const anim = document.documentElement.animate(
            { clipPath },
            {
              duration,
              easing: shape === 'star' ? 'linear' : 'ease-in-out',
              fill: 'forwards',
              pseudoElement: '::view-transition-new(root)',
            },
          );
          activeAnimRef.current = anim;
        })
        .catch(() => {});
    }
  }, [shape, fromCenter, duration, isControlled, onThemeChange, cancelAnim]);

  const candyClasses = candy
    ? 'relative inline-flex items-center justify-center font-medium leading-none select-none overflow-hidden cursor-pointer transition-transform duration-200 ease-out active:scale-[0.98] bg-[var(--ink)] text-[var(--bg)]'
    : '';

  return (
    <button
      type="button"
      ref={buttonRef}
      onClick={toggleTheme}
      className={cn(
        'inline-flex h-11 w-11 cursor-pointer items-center justify-center border-0 bg-transparent text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)] sm:h-9 sm:w-9',
        className,
        candyClasses,
      )}
      aria-label={isDark ? 'Switch to light theme' : 'Switch to dark theme'}
      title={isDark ? 'Switch to light theme' : 'Switch to dark theme'}
      {...props}
    >
      <span className="relative z-10 flex items-center justify-center">
        {isDark ? (
          <Sun className="h-4 w-4 transition-transform duration-300 hover:rotate-45" />
        ) : (
          <Moon className="h-4 w-4 transition-transform duration-300 hover:-rotate-12" />
        )}
      </span>
    </button>
  );
}

export const AnimatedThemeToggler = ThemeToggle;
export default ThemeToggle;

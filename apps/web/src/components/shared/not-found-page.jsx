import { useRef } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { DURATION, EASE, gsap, useGSAP } from '@/lib/motion';
import { useReducedMotion } from '@/lib/use-motion';
import { ArrowRight } from 'lucide-react';

export function NotFoundPage() {
  const navigate = useNavigate();
  const contentRef = useRef(null);
  const reduced = useReducedMotion();

  useGSAP(
    () => {
      const el = contentRef.current;
      if (!el) return undefined;
      gsap.fromTo(
        el,
        reduced ? { opacity: 0 } : { opacity: 0, y: 10 },
        {
          opacity: 1,
          y: 0,
          duration: reduced ? DURATION.reduced : 0.26,
          ease: EASE.brush,
          clearProps: 'transform,opacity',
        }
      );
      return undefined;
    },
    { scope: contentRef, dependencies: [reduced] }
  );

  return (
    <div className="flex min-h-dvh flex-col justify-between bg-[var(--bg)] px-[var(--m)] pt-[max(var(--m),env(safe-area-inset-top))] pb-[max(var(--m),env(safe-area-inset-bottom))] text-[var(--ink)]">
      <div className="flex items-center justify-between">
        <Link to="/" viewTransition className="flex items-baseline gap-2 text-inherit no-underline">
          <span className="font-display text-2xl font-semibold tracking-[-0.03em] text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
        </Link>
        <ThemeToggle />
      </div>

      <div ref={contentRef} className="mx-auto my-auto w-full max-w-md space-y-6 text-center">
        <div className="font-display text-[clamp(72px,18vw,140px)] leading-none font-normal tracking-[-0.04em] text-[var(--red)]">
          404
        </div>
        <h1 className="font-display text-3xl font-semibold tracking-[-0.02em] text-[var(--ink)]">
          Page not found
        </h1>
        <div className="flex justify-center pt-2">
          <button
            type="button"
            onClick={() => navigate('/', { viewTransition: true })}
            className="btn-hanko inline-flex min-h-[48px] w-full cursor-pointer items-center justify-center gap-3 bg-[var(--red)] px-6 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] sm:w-auto"
          >
            <span>Back to meetings</span>
            <ArrowRight className="btn-hanko-arrow h-4 w-4" />
          </button>
        </div>
      </div>

      <div className="h-6" />
    </div>
  );
}

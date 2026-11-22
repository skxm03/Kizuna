import { useNavigate } from 'react-router-dom';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import { ArrowRight } from 'lucide-react';

export function NotFoundPage() {
  const navigate = useNavigate();

  return (
    <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
      <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
        <div className="flex items-baseline gap-2">
          <span className="font-display text-2xl font-bold text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
        </div>
        <ThemeToggle />
      </div>

      <div className="mx-auto my-auto max-w-xl text-center space-y-6">
        <div className="font-display text-[clamp(72px,12vw,140px)] font-normal leading-none tracking-[-0.04em] text-[var(--red)]">
          404
        </div>
        <div className="lbl tracking-[0.25em] text-[var(--ink2)]">
          Room or Destination Not Found
        </div>
        <p className="text-sm leading-relaxed text-[var(--ink2)] max-w-md mx-auto">
          The requested URL does not correspond to an active meeting room or valid application surface.
        </p>
        <div className="pt-4 flex justify-center">
          <button
            type="button"
            onClick={() => navigate('/')}
            className="btn-kizuna-primary cursor-pointer px-6 font-ui text-sm font-bold text-white"
          >
            <span>Return to Hub</span>
            <ArrowRight className="h-4 w-4" />
          </button>
        </div>
      </div>

      <div className="border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
        &copy; {new Date().getFullYear()} Kizuna
      </div>
    </div>
  );
}

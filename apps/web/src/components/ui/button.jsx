import { ArrowRight } from 'lucide-react';

/**
 * Kizuna Editorial Button
 * Sharp geometry (radius 0), Japanese scarlet primary, subtle arrow movement.
 */
export function Button({
  variant = 'primary',
  size = 'md',
  showArrow = false,
  children,
  className = '',
  ...props
}) {
  const baseStyles =
    'group inline-flex items-center justify-between gap-3 font-ui font-medium tracking-[0.02em] transition-all duration-200 cursor-pointer disabled:opacity-40 disabled:pointer-events-none rounded-none';

  const variants = {
    primary:
      'bg-[var(--red)] text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] font-bold',
    secondary:
      'bg-[var(--s1)] text-[var(--ink)] border border-[var(--rule)] hover:bg-[var(--s2)] hover:border-[var(--rule-strong)]',
    outline:
      'border border-[var(--rule-strong)] text-[var(--ink)] bg-transparent hover:bg-[var(--s1)]',
    ghost:
      'text-[var(--ink)] hover:bg-[var(--s1)] bg-transparent',
    link:
      'bg-transparent p-0 text-[var(--ink)] kizuna-link font-normal inline-block',
  };

  const sizes = {
    sm: 'text-xs px-3 py-1.5 min-h-[36px]',
    md: 'text-sm px-5 py-2.5 min-h-[48px]',
    lg: 'text-base px-6 py-3 min-h-[56px]',
  };

  const isLink = variant === 'link';

  return (
    <button
      className={`${baseStyles} ${variants[variant] || variants.primary} ${isLink ? '' : sizes[size] || sizes.md} ${className}`}
      {...props}
    >
      <span>{children}</span>
      {showArrow && (
        <ArrowRight className="h-4 w-4 transition-transform duration-200 group-hover:translate-x-1.5" />
      )}
    </button>
  );
}

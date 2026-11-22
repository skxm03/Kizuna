import { useEffect, useState } from 'react';

export function ThemeToggle({ className = '' }) {
  const [theme, setTheme] = useState('light');

  useEffect(() => {
    const saved = localStorage.getItem('kizuna-theme') || 'light';
    setTheme(saved);
    document.documentElement.setAttribute('data-theme', saved);
  }, []);

  const toggleTheme = () => {
    const nextTheme = theme === 'light' ? 'dark' : 'light';
    setTheme(nextTheme);
    document.documentElement.setAttribute('data-theme', nextTheme);
    localStorage.setItem('kizuna-theme', nextTheme);
  };

  return (
    <button
      type="button"
      onClick={toggleTheme}
      className={`cursor-pointer border border-[var(--rule)] bg-[var(--s1)] px-3 py-1.5 font-ui text-[11px] font-medium tracking-[0.18em] uppercase text-[var(--ink)] transition-colors hover:border-[var(--rule-strong)] hover:bg-[var(--s2)] ${className}`}
      aria-label="Toggle theme mode"
    >
      {theme === 'light' ? '墨 Dark' : '和 Light'}
    </button>
  );
}

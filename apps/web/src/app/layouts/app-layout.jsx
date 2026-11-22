import { Outlet } from 'react-router-dom';
import { Header } from '@/components/shared/header';

export function AppLayout() {
  return (
    <div className="flex min-h-screen flex-col bg-[var(--bg)] text-[var(--ink)] transition-colors">
      <Header />
      <main className="flex-1 px-[var(--m)] py-8">
        <div className="mx-auto max-w-7xl">
          <Outlet />
        </div>
      </main>
      <footer className="border-t border-[var(--rule)] px-[var(--m)] py-5 text-xs text-[var(--ink2)]">
        <div className="mx-auto flex max-w-7xl items-center justify-between">
          <span className="lbl text-[10px]">Kizuna 絆 — University Club Architecture</span>
          <span>&copy; {new Date().getFullYear()}</span>
        </div>
      </footer>
    </div>
  );
}

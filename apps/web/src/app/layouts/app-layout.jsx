import { Outlet } from 'react-router-dom';
import { Header } from '@/components/shared/header';

export function AppLayout() {
  return (
    <div className="flex min-h-dvh flex-col bg-[var(--bg)] text-[var(--ink)] transition-colors">
      <Header />
      <main className="flex-1 px-[var(--m)] pt-6 pb-[max(2.5rem,env(safe-area-inset-bottom))] sm:py-10">
        <div className="mx-auto max-w-7xl">
          <Outlet />
        </div>
      </main>
    </div>
  );
}

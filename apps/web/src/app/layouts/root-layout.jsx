import { Outlet } from 'react-router-dom';
import { Header } from '@/components/shared/header';

export function RootLayout() {
  return (
    <div className="flex min-h-screen flex-col bg-slate-950 text-slate-100">
      <Header />
      <main className="flex-1 p-6">
        <Outlet />
      </main>
      <footer className="border-t border-slate-900 py-4 text-center text-xs text-slate-500">
        Kizuna &copy; {new Date().getFullYear()} — Production Meeting Platform
      </footer>
    </div>
  );
}


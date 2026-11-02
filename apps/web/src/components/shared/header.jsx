import { Video } from 'lucide-react';

export function Header() {
  return (
    <header className="border-b border-slate-800 bg-slate-900/50 backdrop-blur px-6 py-4">
      <div className="max-w-7xl mx-auto flex items-center justify-between">
        <div className="flex items-center gap-3">
          <div className="flex h-9 w-9 items-center justify-center rounded-lg bg-blue-600 text-white">
            <Video className="h-5 w-5" />
          </div>
          <div>
            <h1 className="text-base font-semibold text-slate-100">Kizuna</h1>
            <p className="text-xs text-slate-400">Meeting Platform for Student Clubs</p>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <span className="inline-flex items-center rounded-full bg-emerald-500/10 px-2.5 py-0.5 text-xs font-medium text-emerald-400 ring-1 ring-inset ring-emerald-500/20">
            Phase 1 Foundation
          </span>
        </div>
      </div>
    </header>
  );
}


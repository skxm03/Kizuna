import { createBrowserRouter, RouterProvider } from 'react-router-dom';
import { RootLayout } from '@/app/layouts/root-layout';
import { Button } from '@/components/ui/button';
import { Sparkles, Radio, Users, Shield } from 'lucide-react';

function HomePage() {
  return (
    <div className="max-w-4xl mx-auto py-12 text-center space-y-8">
      <div className="inline-flex items-center gap-2 rounded-full border border-blue-500/30 bg-blue-500/10 px-4 py-1.5 text-sm text-blue-400">
        <Sparkles className="h-4 w-4" />
        Infrastructure Foundation Ready
      </div>

      <h2 className="text-4xl font-bold tracking-tight text-slate-100 sm:text-5xl">
        Kizuna Meeting Platform
      </h2>

      <p className="text-lg text-slate-400 max-w-2xl mx-auto">
        Phase 1 meeting infrastructure for student clubs: Audio/Video transport powered
        by LiveKit Cloud, realtime events via WebSockets, and distributed Go microservices.
      </p>

      <div className="grid grid-cols-1 sm:grid-cols-3 gap-4 pt-6 text-left">
        <div className="p-5 rounded-xl border border-slate-800 bg-slate-900/60">
          <Users className="h-6 w-6 text-blue-400 mb-2" />
          <h3 className="font-semibold text-slate-200">API Service</h3>
          <p className="text-xs text-slate-400 mt-1">
            Authentication, users, sessions, invitations (Port 8080).
          </p>
        </div>
        <div className="p-5 rounded-xl border border-slate-800 bg-slate-900/60">
          <Radio className="h-6 w-6 text-emerald-400 mb-2" />
          <h3 className="font-semibold text-slate-200">Meeting Service</h3>
          <p className="text-xs text-slate-400 mt-1">
            Lifecycle, token generation, LiveKit integration (Port 8081).
          </p>
        </div>
        <div className="p-5 rounded-xl border border-slate-800 bg-slate-900/60">
          <Shield className="h-6 w-6 text-purple-400 mb-2" />
          <h3 className="font-semibold text-slate-200">Realtime Service</h3>
          <p className="text-xs text-slate-400 mt-1">
            WebSockets, chat, presence, pub/sub broadcast (Port 8082).
          </p>
        </div>
      </div>

      <div className="pt-4 flex justify-center gap-3">
        <Button variant="primary">Get Started</Button>
        <Button variant="outline">Architecture Overview</Button>
      </div>
    </div>
  );
}

const router = createBrowserRouter([
  {
    path: '/',
    element: <RootLayout />,
    children: [
      {
        index: true,
        element: <HomePage />,
      },
    ],
  },
]);

export function AppRouter() {
  return <RouterProvider router={router} />;
}


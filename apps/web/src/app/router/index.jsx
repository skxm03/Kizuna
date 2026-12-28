import { lazy, Suspense } from 'react';
import { createBrowserRouter, RouterProvider } from 'react-router-dom';
import { AppLayout } from '@/app/layouts/app-layout';
import { ProtectedRoute } from '@/features/auth/protected-route';
import { LoginPage } from '@/features/auth/login-page';
import { MeetingsPage } from '@/features/meetings/meetings-page';
import { InviteAcceptPage } from '@/features/meetings/invite-accept-page';
import { NotFoundPage } from '@/components/shared/not-found-page';
import { RouteErrorFallback } from '@/components/shared/error-boundary';
import { EnsoLoader } from '@/components/ui/enso-loader';

const RoomPage = lazy(() =>
  import('@/features/meetings/room-page').then((m) => ({ default: m.RoomPage }))
);

function RoomLoadingFallback() {
  return (
    <div className="flex min-h-dvh items-center justify-center bg-[var(--bg)] text-[var(--ink)]">
      <EnsoLoader size="sm" label="Loading room..." />
    </div>
  );
}

const router = createBrowserRouter([
  {
    path: '/login',
    element: <LoginPage />,
    errorElement: <RouteErrorFallback />,
  },
  {
    element: <ProtectedRoute />,
    errorElement: <RouteErrorFallback />,
    children: [
      {
        path: '/invite/:token',
        element: <InviteAcceptPage />,
      },
      {
        path: '/meetings/:id',
        element: (
          <Suspense fallback={<RoomLoadingFallback />}>
            <RoomPage />
          </Suspense>
        ),
      },
      {
        path: '/',
        element: <AppLayout />,
        children: [
          {
            index: true,
            element: <MeetingsPage />,
          },
        ],
      },
    ],
  },
  {
    path: '*',
    element: <NotFoundPage />,
  },
]);

export function AppRouter() {
  return <RouterProvider router={router} />;
}

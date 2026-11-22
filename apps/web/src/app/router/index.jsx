import { createBrowserRouter, RouterProvider } from 'react-router-dom';
import { AppLayout } from '@/app/layouts/app-layout';
import { ProtectedRoute } from '@/features/auth/protected-route';
import { LoginPage } from '@/features/auth/login-page';
import { MeetingsPage } from '@/features/meetings/meetings-page';
import { RoomPage } from '@/features/meetings/room-page';
import { NotFoundPage } from '@/components/shared/not-found-page';

const router = createBrowserRouter([
  {
    path: '/login',
    element: <LoginPage />,
  },
  {
    element: <ProtectedRoute />,
    children: [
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
      {
        path: '/meetings/:id',
        element: <RoomPage />,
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

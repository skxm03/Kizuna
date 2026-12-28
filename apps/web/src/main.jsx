import React from 'react';
import ReactDOM from 'react-dom/client';
import { AuthProvider } from '@/features/auth/auth-context';
import { AppRouter } from '@/app/router';
import { ErrorBoundary } from '@/components/shared/error-boundary';
import '@/styles/index.css';

// Sync saved theme before first render (guarded for private/restricted storage contexts)
let savedTheme = 'light';
try {
  savedTheme =
    localStorage.getItem('kizuna-theme') ||
    localStorage.getItem('theme') ||
    'light';
} catch {
  // Ignore storage access failures
}
document.documentElement.setAttribute('data-theme', savedTheme);
document.documentElement.classList.toggle('dark', savedTheme === 'dark');
document.documentElement.style.colorScheme = savedTheme;

const rootElement = document.getElementById('root');
if (!rootElement) {
  throw new Error('Failed to find root element');
}

ReactDOM.createRoot(rootElement).render(
  <React.StrictMode>
    <ErrorBoundary>
      <AuthProvider>
        <AppRouter />
      </AuthProvider>
    </ErrorBoundary>
  </React.StrictMode>
);


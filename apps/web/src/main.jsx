import React from 'react';
import ReactDOM from 'react-dom/client';
import { AppProviders } from '@/app/providers/query-provider';
import { AppRouter } from '@/app/router';
import { ErrorBoundary } from '@/components/shared/error-boundary';
import '@/styles/index.css';

// Sync saved theme before first render
const savedTheme =
  localStorage.getItem('kizuna-theme') ||
  localStorage.getItem('theme') ||
  'light';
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
      <AppProviders>
        <AppRouter />
      </AppProviders>
    </ErrorBoundary>
  </React.StrictMode>
);


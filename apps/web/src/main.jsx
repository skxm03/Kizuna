import React from 'react';
import ReactDOM from 'react-dom/client';
import { AppProviders } from '@/app/providers/query-provider';
import { AppRouter } from '@/app/router';
import '@/styles/index.css';

const rootElement = document.getElementById('root');
if (!rootElement) {
  throw new Error('Failed to find root element');
}

ReactDOM.createRoot(rootElement).render(
  <React.StrictMode>
    <AppProviders>
      <AppRouter />
    </AppProviders>
  </React.StrictMode>
);


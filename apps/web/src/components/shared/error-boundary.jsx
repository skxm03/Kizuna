import React from 'react';
import { useRouteError } from 'react-router-dom';

function ErrorFallbackView({ title = 'Something went wrong', detail, onRetry }) {
  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-[var(--bg)] px-6 py-12 text-center text-[var(--ink)]">
      <div className="w-full max-w-md space-y-5 border border-[var(--rule-strong)] bg-[var(--s1)] p-8">
        <div className="flex items-baseline justify-center gap-2">
          <span className="font-display text-2xl font-semibold tracking-[-0.03em]">Kizuna</span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
        </div>
        <h1 className="font-display text-2xl font-semibold tracking-[-0.015em]">{title}</h1>
        <p className="font-ui text-sm leading-relaxed text-[var(--ink2)]">
          {detail || 'An unexpected interface error occurred. Reload to recover your session.'}
        </p>
        <div className="flex flex-col gap-2.5 pt-2 sm:flex-row sm:justify-center">
          <button
            type="button"
            onClick={onRetry || (() => window.location.reload())}
            className="btn-hanko h-11 cursor-pointer bg-[var(--red)] px-5 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)]"
          >
            Reload page
          </button>
          <a
            href="/"
            className="btn-hanko flex h-11 items-center justify-center border border-[var(--rule-strong)] px-5 font-ui text-sm font-medium text-[var(--ink)] no-underline hover:bg-[var(--bg)]"
          >
            Back to meetings
          </a>
        </div>
      </div>
    </div>
  );
}

export class ErrorBoundary extends React.Component {
  constructor(props) {
    super(props);
    this.state = { hasError: false, error: null };
  }

  static getDerivedStateFromError(error) {
    return { hasError: true, error };
  }

  componentDidCatch(error, info) {
    console.error('Unhandled UI error:', error, info);
  }

  render() {
    if (this.state.hasError) {
      return (
        <ErrorFallbackView
          detail={this.state.error?.message}
          onRetry={() => {
            this.setState({ hasError: false, error: null });
            window.location.reload();
          }}
        />
      );
    }
    return this.props.children;
  }
}

export function RouteErrorFallback() {
  const error = useRouteError();
  const detail =
    (error && typeof error === 'object' && 'statusText' in error && error.statusText) ||
    error?.message ||
    undefined;
  return <ErrorFallbackView detail={detail} />;
}

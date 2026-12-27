import { useCallback, useEffect, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import { EnsoLoader } from '@/components/ui/enso-loader';

const TERMINAL_HEADLINES = {
  invitation_revoked: 'Invitation revoked',
  invitation_expired: 'Invitation expired',
  invitation_not_found: 'Invitation not found',
  invitation_already_accepted: 'Invitation already used',
  participant_removed: 'Removed from meeting',
  meeting_ended: 'Meeting has ended',
};

// Deduplicates React StrictMode double-mount POSTs for the same token.
const inflightAccepts = new Map();

function acceptInvitationToken(token) {
  let promise = inflightAccepts.get(token);
  if (!promise) {
    promise = apiClient
      .post('/api/v1/invitations/accept', { token })
      .finally(() => {
        inflightAccepts.delete(token);
      });
    inflightAccepts.set(token, promise);
  }
  return promise;
}

export function InviteAcceptPage() {
  const { token } = useParams();
  const navigate = useNavigate();
  const [errorState, setErrorState] = useState(null);
  const [attempt, setAttempt] = useState(0);

  const redeem = useCallback(
    async (isCancelled) => {
      if (!token) {
        setErrorState({
          code: 'invitation_not_found',
          message: 'This invitation link is incomplete.',
          retryable: false,
        });
        return;
      }

      setErrorState(null);
      try {
        const res = await acceptInvitationToken(token);
        if (isCancelled()) return;
        const roomName = res.data?.meeting?.room_name || res.data?.meeting?.id;
        if (!roomName) {
          setErrorState({
            code: 'invalid_response',
            message: 'Could not resolve the meeting room for this invitation.',
            retryable: true,
          });
          return;
        }
        navigate(`/meetings/${encodeURIComponent(roomName)}`, { replace: true });
      } catch (err) {
        if (isCancelled()) return;
        setErrorState(normalizeApiError(err, 'Could not accept this invitation link.'));
      }
    },
    [token, navigate]
  );

  useEffect(() => {
    let cancelled = false;
    redeem(() => cancelled);
    return () => {
      cancelled = true;
    };
  }, [redeem, attempt]);

  if (!errorState) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-[var(--bg)] px-6">
        <EnsoLoader size="md" label="Opening your meeting invitation..." />
      </div>
    );
  }

  const headline = TERMINAL_HEADLINES[errorState.code] || 'Unable to open invitation';

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-[var(--bg)] px-6 py-12 text-center text-[var(--ink)]">
      <div className="w-full max-w-md space-y-5 border border-[var(--rule-strong)] bg-[var(--s1)] p-8">
        <div className="flex items-baseline justify-center gap-2">
          <span className="font-display text-2xl font-semibold tracking-[-0.03em]">Kizuna</span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
        </div>

        <h1 className="font-display text-2xl font-semibold tracking-[-0.015em]">{headline}</h1>
        <p className="font-ui text-sm leading-relaxed text-[var(--ink2)]">{errorState.message}</p>

        {errorState.requestId && (
          <p className="font-mono text-[11px] text-[var(--ink2)]">Ref: {errorState.requestId}</p>
        )}

        <div className="flex flex-col gap-2.5 pt-2 sm:flex-row sm:justify-center">
          {errorState.retryable && (
            <button
              type="button"
              onClick={() => setAttempt((n) => n + 1)}
              className="btn-hanko h-11 cursor-pointer bg-[var(--red)] px-5 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)]"
            >
              Try again
            </button>
          )}
          <Link
            to="/"
            className="btn-hanko flex h-11 items-center justify-center border border-[var(--rule-strong)] px-5 font-ui text-sm font-medium text-[var(--ink)] no-underline hover:bg-[var(--bg)]"
          >
            Back to meetings
          </Link>
        </div>
      </div>
    </div>
  );
}

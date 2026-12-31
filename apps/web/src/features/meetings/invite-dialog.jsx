import { useCallback, useEffect, useState } from 'react';
import { apiClient } from '@/lib/api-client';
import { MAX_INVITE_BATCH, normalizeApiError, parseInviteEmails } from '@/lib/api-error';
import { useExitController, useMagneticListHover } from '@/lib/use-motion';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { Copy, Mail, RefreshCw, Trash2, X } from 'lucide-react';

const STATUS_LABELS = {
  pending: { label: 'Sending', className: 'text-[var(--ink2)] border-[var(--rule)]' },
  sent: { label: 'Sent', className: 'text-[var(--ink)] border-[var(--rule-strong)]' },
  failed: { label: 'Failed', className: 'text-[var(--red-text)] border-[var(--red)]' },
  accepted: { label: 'Accepted', className: 'text-[var(--ok)] border-[var(--ok)]' },
  revoked: { label: 'Revoked', className: 'text-[var(--ink2)] border-[var(--rule)] line-through' },
};

export function InviteDialog({ meeting, onClose }) {
  const [rawEmails, setRawEmails] = useState('');
  const [invitations, setInvitations] = useState([]);
  const [isLoading, setIsLoading] = useState(true);
  const [isSending, setIsSending] = useState(false);
  const [busyId, setBusyId] = useState(null);
  const [errorMessage, setErrorMessage] = useState('');
  const [listError, setListError] = useState('');
  const [notice, setNotice] = useState('');
  const [copiedLink, setCopiedLink] = useState(false);
  const listHover = useMagneticListHover({ duration: 0.18 });
  const { backdropRef, panelRef, requestClose } = useExitController(onClose, {
    preset: 'modal',
  });

  const loadInvitations = useCallback(
    async ({ signal, silent = false } = {}) => {
      if (!meeting?.id) return;
      try {
        const res = await apiClient.get(
          `/api/v1/invitations?meeting_id=${encodeURIComponent(meeting.id)}`,
          { signal }
        );
        if (signal?.aborted) return;
        setInvitations(res.data?.invitations || []);
        setListError('');
      } catch (err) {
        if (signal?.aborted || err?.name === 'CanceledError' || err?.code === 'ERR_CANCELED') return;
        if (!silent) {
          setListError(normalizeApiError(err, 'Could not load invitations.').message);
        }
      } finally {
        if (!signal?.aborted) setIsLoading(false);
      }
    },
    [meeting?.id]
  );

  useEffect(() => {
    const controller = new AbortController();
    loadInvitations({ signal: controller.signal });
    return () => controller.abort();
  }, [loadInvitations]);

  const hasPending = invitations.some((inv) => inv.status === 'pending');

  // Poll while any invitation is dispatching asynchronously (capped at 30 ticks / 60s).
  useEffect(() => {
    if (!hasPending) return undefined;
    const controller = new AbortController();
    let ticks = 0;
    const timer = window.setInterval(() => {
      ticks += 1;
      if (ticks > 30) {
        window.clearInterval(timer);
        return;
      }
      loadInvitations({ signal: controller.signal, silent: true });
    }, 2000);
    return () => {
      window.clearInterval(timer);
      controller.abort();
    };
  }, [hasPending, loadInvitations]);

  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === 'Escape') requestClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [requestClose]);

  const handleSend = async (e) => {
    e.preventDefault();
    setErrorMessage('');
    setNotice('');

    const { emails, invalid, truncated } = parseInviteEmails(rawEmails, MAX_INVITE_BATCH);
    if (invalid.length > 0) {
      setErrorMessage(`Invalid email address: ${invalid.slice(0, 3).join(', ')}`);
      return;
    }
    if (emails.length === 0) {
      setErrorMessage('Enter at least one valid email address.');
      return;
    }
    if (truncated > 0) {
      setErrorMessage(`Maximum ${MAX_INVITE_BATCH} email addresses per batch.`);
      return;
    }

    setIsSending(true);
    try {
      await apiClient.post('/api/v1/invitations', {
        meeting_id: meeting.id,
        emails,
      });
      setRawEmails('');
      setNotice(`Queued ${emails.length} invitation${emails.length === 1 ? '' : 's'} for delivery.`);
      await loadInvitations();
    } catch (err) {
      const norm = normalizeApiError(err, 'Failed to queue invitations.');
      setErrorMessage(norm.message);
    } finally {
      setIsSending(false);
    }
  };

  const handleResend = async (invId) => {
    setBusyId(invId);
    setErrorMessage('');
    setNotice('');
    try {
      await apiClient.post(`/api/v1/invitations/${encodeURIComponent(invId)}/resend`);
      setNotice('Invitation re-queued for delivery.');
      await loadInvitations();
    } catch (err) {
      setErrorMessage(normalizeApiError(err, 'Failed to resend invitation.').message);
    } finally {
      setBusyId(null);
    }
  };

  const handleRevoke = async (invId) => {
    setBusyId(invId);
    setErrorMessage('');
    setNotice('');
    try {
      await apiClient.delete(`/api/v1/invitations/${encodeURIComponent(invId)}`);
      await loadInvitations();
    } catch (err) {
      setErrorMessage(normalizeApiError(err, 'Failed to revoke invitation.').message);
    } finally {
      setBusyId(null);
    }
  };

  const handleCopyRoomLink = () => {
    const url = `${window.location.origin}/meetings/${meeting.roomName}`;
    navigator.clipboard
      ?.writeText(url)
      ?.then(() => {
        setCopiedLink(true);
        window.setTimeout(() => setCopiedLink(false), 2000);
      })
      .catch(() => {});
  };

  return (
    <div
      ref={backdropRef}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
      onClick={(e) => {
        if (e.target === e.currentTarget) requestClose();
      }}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="invite-dialog-title"
        className="flex max-h-[88vh] w-full max-w-lg flex-col border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)]"
      >
        <div className="flex items-start justify-between gap-4 border-b border-[var(--rule)] px-6 py-4">
          <div className="min-w-0">
            <h2 id="invite-dialog-title" className="font-display text-xl font-semibold tracking-[-0.015em]">
              Invite people
            </h2>
            <p className="mt-0.5 truncate font-ui text-xs text-[var(--ink2)]">
              {meeting.title} &middot; {meeting.roomName}
            </p>
          </div>
          <button
            type="button"
            onClick={requestClose}
            aria-label="Close invite dialog"
            className="flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center text-[var(--ink2)] hover:text-[var(--ink)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 space-y-5 overflow-y-auto px-6 py-5">
          {/* Quick copy shareable room link */}
          <div className="flex items-center justify-between gap-3 border border-[var(--rule)] bg-[var(--s1)] px-3.5 py-2.5">
            <div className="min-w-0">
              <div className="text-[11px] font-medium text-[var(--ink2)]">Shareable meeting link</div>
              <div className="truncate font-mono text-xs text-[var(--ink)]">
                {`${window.location.origin}/meetings/${meeting.roomName}`}
              </div>
            </div>
            <button
              type="button"
              onClick={handleCopyRoomLink}
              className="btn-hanko flex h-9 shrink-0 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
            >
              {copiedLink ? (
                <>
                  <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                  <span>Copied</span>
                </>
              ) : (
                <>
                  <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                  <span>Copy</span>
                </>
              )}
            </button>
          </div>

          {/* Email batch form */}
          <form onSubmit={handleSend} className="space-y-3">
            <label htmlFor="invite-emails-input" className="block font-ui text-xs font-medium text-[var(--ink2)]">
              Send tracked email invitations (comma or line separated, up to {MAX_INVITE_BATCH})
            </label>
            <textarea
              id="invite-emails-input"
              rows={3}
              value={rawEmails}
              onChange={(e) => setRawEmails(e.target.value)}
              placeholder="alice@example.com, bob@example.com"
              className="w-full resize-none border border-[var(--rule-strong)] bg-transparent p-3 font-ui text-sm text-[var(--ink)] placeholder:text-[var(--ink2)]"
            />
            {errorMessage && (
              <p role="alert" className="font-ui text-xs text-[var(--red-text)]">
                {errorMessage}
              </p>
            )}
            {notice && (
              <p role="status" className="font-ui text-xs text-[var(--ok)]">
                {notice}
              </p>
            )}
            <button
              type="submit"
              disabled={isSending || !rawEmails.trim()}
              className="btn-hanko flex h-11 w-full cursor-pointer items-center justify-center gap-2 bg-[var(--red)] px-4 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] disabled:cursor-not-allowed disabled:opacity-50"
            >
              <Mail className="h-4 w-4" />
              <span>{isSending ? 'Queueing...' : 'Send invitations'}</span>
            </button>
          </form>

          {/* Invitation status list */}
          <div className="space-y-2 border-t border-[var(--rule)] pt-4">
            <div className="flex items-center justify-between">
              <h3 className="font-ui text-xs font-medium text-[var(--ink2)]">
                Sent invitations ({invitations.length})
              </h3>
              <button
                type="button"
                onClick={loadInvitations}
                className="flex cursor-pointer items-center gap-1 text-xs text-[var(--ink2)] hover:text-[var(--ink)]"
              >
                <RefreshCw className="h-3 w-3" />
                <span>Refresh</span>
              </button>
            </div>

            {isLoading ? (
              <div className="py-6">
                <EnsoLoader size="sm" label="Loading invitations..." />
              </div>
            ) : listError ? (
              <p role="alert" className="py-3 text-xs text-[var(--red-text)]">
                {listError}
              </p>
            ) : invitations.length === 0 ? (
              <p className="py-4 text-xs text-[var(--ink2)]">No email invitations sent for this meeting yet.</p>
            ) : (
              <div
                onPointerLeave={listHover.hide}
                className="relative border-t border-[var(--rule)]"
              >
                <div
                  ref={listHover.highlightRef}
                  aria-hidden="true"
                  className="pointer-events-none absolute top-0 -right-2 -left-2 z-0 bg-[color-mix(in_srgb,var(--s1)_68%,transparent)] opacity-0"
                />
                <div className="divide-y divide-[var(--rule)]">
                  {invitations.map((inv) => {
                    const badge = STATUS_LABELS[inv.status] || STATUS_LABELS.pending;
                    const canResend = inv.status === 'pending' || inv.status === 'sent' || inv.status === 'failed';
                    const canRevoke = inv.status !== 'accepted' && inv.status !== 'revoked';
                    const isBusy = busyId === inv.id;

                    return (
                      <div
                        key={inv.id}
                        onPointerEnter={(e) => listHover.moveToRow(e.currentTarget)}
                        className="relative z-10 flex items-center justify-between gap-3 py-3"
                      >
                        <div className="min-w-0">
                          <div className="truncate font-ui text-sm text-[var(--ink)]">{inv.email}</div>
                          <div className="mt-1 flex flex-wrap items-center gap-2">
                            <span className={`inline-block border px-1.5 py-0.5 text-[11px] font-medium ${badge.className}`}>
                              {badge.label}
                            </span>
                            {inv.last_error && (
                              <span className="truncate text-[11px] text-[var(--red-text)]" title={inv.last_error}>
                                {inv.last_error}
                              </span>
                            )}
                          </div>
                        </div>

                        <div className="flex shrink-0 items-center gap-1.5">
                          {canResend && (
                            <button
                              type="button"
                              disabled={isBusy}
                              onClick={() => handleResend(inv.id)}
                              title="Resend invitation"
                              className="flex h-8 cursor-pointer items-center gap-1 border border-[var(--rule)] px-2 text-xs text-[var(--ink)] hover:border-[var(--rule-strong)] disabled:opacity-40"
                            >
                              <RefreshCw className="h-3 w-3" />
                              <span>Resend</span>
                            </button>
                          )}
                          {canRevoke && (
                            <button
                              type="button"
                              disabled={isBusy}
                              onClick={() => handleRevoke(inv.id)}
                              title="Revoke invitation"
                              aria-label={`Revoke invitation for ${inv.email}`}
                              className="flex h-8 w-8 cursor-pointer items-center justify-center border border-[var(--rule)] text-[var(--ink2)] hover:border-[var(--red)] hover:text-[var(--red-text)] disabled:opacity-40"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

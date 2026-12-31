import { useEffect, useState } from 'react';
import { Copy, X } from 'lucide-react';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import { useExitController } from '@/lib/use-motion';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { NotesExportMenu } from './notes-export-menu';

export function PastNotesDialog({ meeting, onClose }) {
  const [content, setContent] = useState('');
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);
  const { backdropRef, panelRef, requestClose } = useExitController(onClose, {
    preset: 'modal',
  });

  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === 'Escape') requestClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [requestClose]);

  useEffect(() => {
    if (!meeting?.id) return undefined;
    let cancelled = false;
    setIsLoading(true);
    setError('');

    apiClient
      .get(`/api/v1/meetings/${encodeURIComponent(meeting.id)}/notes`)
      .then((res) => {
        if (cancelled) return;
        setContent((res.data?.notes?.content_markdown || '').trim());
      })
      .catch((err) => {
        if (cancelled) return;
        setError(normalizeApiError(err, 'Could not load meeting notes.').message);
      })
      .finally(() => {
        if (!cancelled) setIsLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [meeting?.id]);

  const handleCopy = () => {
    if (!content) return;
    navigator.clipboard
      ?.writeText(content)
      ?.then(() => {
        setCopied(true);
        window.setTimeout(() => setCopied(false), 1800);
      })
      .catch(() => {});
  };

  return (
    <div
      ref={backdropRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby="past-notes-title"
      className="fixed inset-0 z-50 flex items-end justify-center bg-black/60 p-0 sm:items-center sm:p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) requestClose();
      }}
    >
      <div
        ref={panelRef}
        className="flex max-h-[85dvh] w-full flex-col border-t border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)] sm:max-w-2xl sm:border"
      >
        <div className="flex items-start justify-between gap-4 border-b border-[var(--rule)] px-5 py-4 sm:px-6">
          <div className="min-w-0">
            <h2
              id="past-notes-title"
              className="truncate font-display text-2xl font-semibold tracking-[-0.02em] text-[var(--ink)]"
            >
              {meeting.title}
            </h2>
            <p className="mt-1 font-ui text-xs text-[var(--ink2)] tabular-nums">
              {meeting.roomName}
              {meeting.pastDateLabel ? ` · ${meeting.pastDateLabel}` : ''}
            </p>
          </div>
          <button
            type="button"
            onClick={requestClose}
            aria-label="Close notes"
            className="flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
          {isLoading ? (
            <div className="py-12">
              <EnsoLoader size="sm" label="Loading notes..." />
            </div>
          ) : error ? (
            <p role="alert" className="font-ui text-sm text-[var(--red-text)]">
              {error}
            </p>
          ) : !content ? (
            <p className="py-8 text-center font-ui text-sm text-[var(--ink2)]">
              No notes were saved for this meeting.
            </p>
          ) : (
            <pre className="whitespace-pre-wrap break-words font-ui text-sm leading-relaxed text-[var(--ink)]">
              {content}
            </pre>
          )}
        </div>

        {content && (
          <div className="flex items-center justify-end gap-2 border-t border-[var(--rule)] px-5 py-3.5 sm:px-6">
            <button
              type="button"
              onClick={handleCopy}
              className="btn-hanko flex h-9 cursor-pointer items-center gap-1.5 border border-[var(--rule-strong)] bg-transparent px-3.5 text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
            >
              {copied ? (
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
            <NotesExportMenu
              getMarkdown={() => content}
              title={meeting.title}
              subtitle={`${meeting.roomName}${meeting.pastDateLabel ? ` · ${meeting.pastDateLabel}` : ''}`}
              filenameBase={meeting.title || meeting.roomName}
              variant="primary"
              dropUp
            />
          </div>
        )}
      </div>
    </div>
  );
}

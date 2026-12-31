import { useEffect, useMemo, useState } from 'react';
import { apiClient } from '@/lib/api-client';
import { MAX_INVITE_BATCH, normalizeApiError, parseInviteEmails } from '@/lib/api-error';
import {
  combineLocalDateTimeToIso,
  formatLocalDateInput,
  getDefaultScheduleInputs,
} from '@/lib/calendar';
import { useExitController } from '@/lib/use-motion';
import { Calendar, Mail, X } from 'lucide-react';

const DURATION_OPTIONS = [
  { value: 30, label: '30 min' },
  { value: 45, label: '45 min' },
  { value: 60, label: '60 min' },
  { value: 90, label: '90 min' },
];

export function ScheduleMeetingDialog({ initialTitle = '', defaultTitle = '', onClose, onScheduled }) {
  const defaults = useMemo(() => getDefaultScheduleInputs(), []);
  const minDate = useMemo(() => formatLocalDateInput(), []);

  const [title, setTitle] = useState(initialTitle);
  const [date, setDate] = useState(defaults.date);
  const [time, setTime] = useState(defaults.time);
  const [durationMinutes, setDurationMinutes] = useState(60);
  const [requireApproval, setRequireApproval] = useState(false);
  const [notesMode, setNotesMode] = useState('host_only');
  const [rawEmails, setRawEmails] = useState('');
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [errorMessage, setErrorMessage] = useState('');
  const { backdropRef, panelRef, requestClose } = useExitController(onClose, {
    preset: 'modal',
  });

  useEffect(() => {
    const onKeyDown = (e) => {
      if (e.key === 'Escape' && !isSubmitting) requestClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [requestClose, isSubmitting]);

  const handleSubmit = async (e) => {
    e.preventDefault();
    setErrorMessage('');

    const scheduledIso = combineLocalDateTimeToIso(date, time);
    if (!scheduledIso) {
      setErrorMessage('Choose a valid date and start time.');
      return;
    }

    const scheduledMs = new Date(scheduledIso).getTime();
    if (scheduledMs < Date.now() - 60 * 1000) {
      setErrorMessage('Scheduled time must be in the future.');
      return;
    }

    let emails = [];
    if (rawEmails.trim()) {
      const parsed = parseInviteEmails(rawEmails, MAX_INVITE_BATCH);
      if (parsed.invalid.length > 0) {
        setErrorMessage(`Invalid email address: ${parsed.invalid.slice(0, 3).join(', ')}`);
        return;
      }
      if (parsed.truncated > 0) {
        setErrorMessage(`Maximum ${MAX_INVITE_BATCH} email addresses per batch.`);
        return;
      }
      emails = parsed.emails;
    }

    const meetingTitle = title.trim() || defaultTitle || 'Scheduled Meeting';

    setIsSubmitting(true);
    try {
      const createRes = await apiClient.post('/api/v1/meetings', {
        title: meetingTitle,
        scheduled_for: scheduledIso,
        duration_minutes: durationMinutes,
        access_mode: requireApproval ? 'approval' : 'open',
        notes_mode: notesMode,
      });
      const createdMeeting = createRes.data?.meeting;
      if (!createdMeeting?.id) {
        setErrorMessage('The meeting service returned an invalid response.');
        return;
      }

      let inviteError = '';
      if (emails.length > 0) {
        try {
          await apiClient.post('/api/v1/invitations', {
            meeting_id: createdMeeting.id,
            emails,
          });
        } catch (err) {
          inviteError = normalizeApiError(
            err,
            'Meeting was scheduled, but sending email invitations failed. Use Invite on the meeting card to retry.'
          ).message;
        }
      }

      onScheduled?.({
        meeting: createdMeeting,
        invitedCount: inviteError ? 0 : emails.length,
        inviteError,
      });
      requestClose();
    } catch (err) {
      setErrorMessage(normalizeApiError(err, 'Could not schedule meeting. Please try again.').message);
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div
      ref={backdropRef}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4"
      onClick={(e) => {
        if (e.target === e.currentTarget && !isSubmitting) requestClose();
      }}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="schedule-dialog-title"
        className="flex max-h-[90vh] w-full max-w-lg flex-col border border-[var(--rule-strong)] bg-[var(--bg)] text-[var(--ink)]"
      >
        <div className="flex items-start justify-between gap-4 border-b border-[var(--rule)] px-6 py-4">
          <div className="min-w-0">
            <h2 id="schedule-dialog-title" className="font-display text-xl font-semibold tracking-[-0.015em]">
              Schedule meeting
            </h2>
            <p className="mt-0.5 font-ui text-xs text-[var(--ink2)]">
              Pick a time and optionally email calendar invites to attendees.
            </p>
          </div>
          <button
            type="button"
            onClick={requestClose}
            disabled={isSubmitting}
            aria-label="Close schedule dialog"
            className="flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center text-[var(--ink2)] hover:text-[var(--ink)] disabled:opacity-40"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="flex-1 space-y-5 overflow-y-auto px-6 py-5">
          {/* Title */}
          <div className="space-y-1.5">
            <label htmlFor="schedule-title-input" className="block font-ui text-xs font-medium text-[var(--ink2)]">
              Meeting title
            </label>
            <input
              id="schedule-title-input"
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={defaultTitle || 'Weekly sync'}
              maxLength={120}
              className="h-11 w-full border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-sm text-[var(--ink)] placeholder:text-[var(--ink2)]"
            />
          </div>

          {/* Date & Time */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label htmlFor="schedule-date-input" className="block font-ui text-xs font-medium text-[var(--ink2)]">
                Date
              </label>
              <input
                id="schedule-date-input"
                type="date"
                required
                min={minDate}
                value={date}
                onChange={(e) => setDate(e.target.value)}
                className="h-11 w-full border border-[var(--rule-strong)] bg-transparent px-3 font-ui text-sm text-[var(--ink)] tabular-nums"
              />
            </div>

            <div className="space-y-1.5">
              <label htmlFor="schedule-time-input" className="block font-ui text-xs font-medium text-[var(--ink2)]">
                Start time
              </label>
              <input
                id="schedule-time-input"
                type="time"
                required
                value={time}
                onChange={(e) => setTime(e.target.value)}
                className="h-11 w-full border border-[var(--rule-strong)] bg-transparent px-3 font-ui text-sm text-[var(--ink)] tabular-nums"
              />
            </div>
          </div>

          {/* Duration */}
          <div className="space-y-1.5">
            <span className="block font-ui text-xs font-medium text-[var(--ink2)]">Duration</span>
            <div className="grid grid-cols-4 gap-2">
              {DURATION_OPTIONS.map((opt) => {
                const selected = durationMinutes === opt.value;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => setDurationMinutes(opt.value)}
                    className={`h-10 cursor-pointer border font-ui text-xs font-medium transition-colors ${
                      selected
                        ? 'border-[var(--ink)] bg-[var(--ink)] text-[var(--bg)]'
                        : 'border-[var(--rule)] bg-transparent text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)]'
                    }`}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>
          </div>

          {/* Access control */}
          <div className="flex items-center justify-between gap-3 border-t border-[var(--rule)] pt-4">
            <div>
              <div className="font-ui text-xs font-medium text-[var(--ink)]">
                Require approval to join
              </div>
              <div className="mt-0.5 font-ui text-[11px] text-[var(--ink2)]">
                Attendees ask to join before entering the room
              </div>
            </div>
            <button
              type="button"
              role="switch"
              aria-checked={requireApproval}
              aria-label="Require host approval to join"
              onClick={() => setRequireApproval((v) => !v)}
              className="kizuna-switch"
            >
              <span aria-hidden="true" className="kizuna-switch-thumb" />
            </button>
          </div>

          {/* Collaborative notes policy */}
          <div className="space-y-1.5">
            <span className="block font-ui text-xs font-medium text-[var(--ink2)]">
              Meeting notes
            </span>
            <div className="grid grid-cols-3 gap-2">
              {[
                { value: 'host_only', label: 'Host only' },
                { value: 'all', label: 'Everyone' },
                { value: 'off', label: 'Off' },
              ].map((opt) => {
                const selected = notesMode === opt.value;
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => setNotesMode(opt.value)}
                    className={`h-9 cursor-pointer border font-ui text-xs font-medium transition-colors ${
                      selected
                        ? 'border-[var(--ink)] bg-[var(--ink)] text-[var(--bg)]'
                        : 'border-[var(--rule-strong)] bg-transparent text-[var(--ink)] hover:bg-[var(--s1)]'
                    }`}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>
          </div>

          {/* Invitee emails */}
          <div className="space-y-1.5">
            <label htmlFor="schedule-emails-input" className="flex items-center gap-1.5 font-ui text-xs font-medium text-[var(--ink2)]">
              <Mail className="h-3.5 w-3.5" />
              <span>Invite people by email (optional, up to {MAX_INVITE_BATCH})</span>
            </label>
            <textarea
              id="schedule-emails-input"
              rows={3}
              value={rawEmails}
              onChange={(e) => setRawEmails(e.target.value)}
              placeholder="alice@gmail.com, bob@gmail.com"
              className="w-full resize-none border border-[var(--rule-strong)] bg-transparent p-3 font-ui text-sm text-[var(--ink)] placeholder:text-[var(--ink2)]"
            />
            <p className="font-ui text-[11px] leading-relaxed text-[var(--ink2)]">
              Each attendee receives an email with a calendar invite (.ics) and their personal join link.
            </p>
          </div>

          {errorMessage && (
            <p role="alert" className="font-ui text-xs text-[var(--red-text)]">
              {errorMessage}
            </p>
          )}

          <div className="flex items-center justify-end gap-2 border-t border-[var(--rule)] pt-4">
            <button
              type="button"
              onClick={requestClose}
              disabled={isSubmitting}
              className="btn-hanko h-11 cursor-pointer border border-[var(--rule-strong)] bg-transparent px-4 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:opacity-40"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={isSubmitting}
              className="btn-hanko flex h-11 cursor-pointer items-center gap-2 bg-[var(--red)] px-5 font-ui text-sm font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60"
            >
              <Calendar className="h-4 w-4" />
              <span>{isSubmitting ? 'Scheduling...' : 'Schedule meeting'}</span>
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

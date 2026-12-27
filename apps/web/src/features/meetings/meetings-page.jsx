import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { normalizeApiError } from '@/lib/api-error';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import { InviteDialog } from './invite-dialog';
import { ArrowRight, Copy, Mail } from 'lucide-react';

// Non-uniform shrinking stagger (caps at item 5 so long lists never queue)
const ROW_DELAYS = ['0ms', '45ms', '80ms', '105ms', '125ms'];

export function MeetingsPage() {
  const { user } = useAuth();
  const navigate = useNavigate();

  const [title, setTitle] = useState('');
  const [joinCode, setJoinCode] = useState('');
  const [isCreating, setIsCreating] = useState(false);
  const [copiedId, setCopiedId] = useState(null);
  const [meetings, setMeetings] = useState([]);
  const [isLoadingMeetings, setIsLoadingMeetings] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [createError, setCreateError] = useState('');
  const [inviteMeeting, setInviteMeeting] = useState(null);

  const loadMeetings = useCallback(async () => {
    setIsLoadingMeetings(true);
    setLoadError('');
    try {
      const res = await apiClient.get('/api/v1/meetings');
      if (res.data?.meetings) {
        const formatted = res.data.meetings.map((m) => ({
          id: m.id,
          roomName: m.room_name,
          title: m.title,
          hostId: m.host_id,
          isHost: m.host_id === user?.id,
          host: m.host_id === user?.id ? user?.name || 'You' : 'Host',
          status: m.status,
          startedAt: m.started_at
            ? new Date(m.started_at).toLocaleTimeString([], {
                hour: '2-digit',
                minute: '2-digit',
              })
            : null,
          endedAt: m.ended_at ? new Date(m.ended_at).toLocaleDateString() : null,
          createdAt: new Date(m.created_at).toLocaleDateString(),
        }));
        setMeetings(formatted);
      }
    } catch (err) {
      setLoadError(normalizeApiError(err, 'Could not load meetings.').message);
    } finally {
      setIsLoadingMeetings(false);
    }
  }, [user]);

  useEffect(() => {
    loadMeetings();
  }, [loadMeetings]);

  const activeMeetings = meetings.filter((m) => m.status !== 'ended');
  const pastMeetings = meetings.filter((m) => m.status === 'ended');

  const handleStartMeeting = async (e) => {
    e.preventDefault();
    const meetingTitle = title.trim() || `${user?.name || 'Member'}'s Room`;
    setIsCreating(true);
    setCreateError('');

    try {
      const res = await apiClient.post('/api/v1/meetings', { title: meetingTitle });
      const roomSlug = res.data?.meeting?.room_name || res.data?.meeting?.id;
      if (!roomSlug) {
        setCreateError('The meeting service returned an invalid room identifier.');
        return;
      }
      navigate(`/meetings/${roomSlug}`, { viewTransition: true });
    } catch (err) {
      setCreateError(normalizeApiError(err, 'Could not create meeting. Please try again.').message);
    } finally {
      setIsCreating(false);
    }
  };

  const handleJoinByCode = (e) => {
    e.preventDefault();
    const trimmed = joinCode.trim();
    const inviteMatch = trimmed.match(/^(?:https?:\/\/[^/]+)?\/invite\/([A-Za-z0-9_-]+)/);
    if (inviteMatch) {
      navigate(`/invite/${encodeURIComponent(inviteMatch[1])}`, { viewTransition: true });
      return;
    }
    const cleaned = trimmed
      .replace(/^https?:\/\/[^/]+\/meetings\//, '')
      .replace(/[/?#].*$/, '')
      .trim();
    if (cleaned && /^[a-zA-Z0-9-]+$/.test(cleaned)) {
      navigate(`/meetings/${encodeURIComponent(cleaned)}`, { viewTransition: true });
    }
  };

  const copyInviteLink = (roomSlug) => {
    const url = `${window.location.origin}/meetings/${roomSlug}`;
    navigator.clipboard
      ?.writeText(url)
      ?.then(() => {
        setCopiedId(roomSlug);
        setTimeout(() => setCopiedId(null), 2000);
      })
      .catch(() => {});
  };

  return (
    <div className="space-y-14 py-2 sm:py-4 lg:space-y-24">
      {/* Meetings & Quick Actions */}
      <section className="grid grid-cols-1 gap-10 lg:grid-cols-12 lg:items-start lg:gap-16">
        <div className="lg:sticky lg:top-8 lg:col-span-5">
          <h1 className="font-display text-[clamp(38px,9vw,72px)] leading-[0.98] font-semibold tracking-[-0.015em] text-[var(--ink)]">
            Meetings
          </h1>

          {/* Start a new meeting */}
          <form onSubmit={handleStartMeeting} className="mt-6 space-y-3 sm:mt-10">
            <input
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Meeting title (optional)"
              aria-label="Meeting title"
              className="h-12 w-full border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] sm:text-sm"
            />
            <button
              type="submit"
              disabled={isCreating}
              className="btn-hanko flex min-h-[52px] w-full cursor-pointer items-center justify-between bg-[var(--red)] px-5 font-ui text-base font-semibold text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)] disabled:opacity-60 sm:text-sm"
            >
              <span>{isCreating ? 'Creating...' : 'New meeting'}</span>
              <ArrowRight className="btn-hanko-arrow h-4 w-4" />
            </button>
            {createError && (
              <p role="alert" className="font-ui text-xs text-[var(--red-text)]">
                {createError}
              </p>
            )}
          </form>

          {/* Join by code or link */}
          <form onSubmit={handleJoinByCode} className="mt-4 flex gap-2 sm:mt-6">
            <input
              type="text"
              value={joinCode}
              onChange={(e) => setJoinCode(e.target.value)}
              placeholder="Enter a room name or link"
              aria-label="Room name or link"
              className="h-12 min-w-0 flex-1 border border-[var(--rule-strong)] bg-transparent px-3.5 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] sm:text-sm"
            />
            <button
              type="submit"
              disabled={!joinCode.trim()}
              className="btn-hanko h-12 shrink-0 cursor-pointer border border-[var(--rule-strong)] bg-transparent px-5 font-ui text-sm font-medium text-[var(--ink)] hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
            >
              Join
            </button>
          </form>
        </div>

        {/* Active & Scheduled List */}
        <div className="lg:col-span-7">
          {isLoadingMeetings ? (
            <div className="py-12">
              <EnsoLoader size="sm" label="Loading meetings..." />
            </div>
          ) : loadError ? (
            <div role="alert" className="flex items-center justify-between gap-4 border border-[var(--rule-strong)] bg-[var(--s1)] p-4 text-sm">
              <span className="text-[var(--red-text)]">{loadError}</span>
              <button
                type="button"
                onClick={loadMeetings}
                className="btn-hanko h-9 shrink-0 cursor-pointer border border-[var(--rule-strong)] px-3 text-xs font-medium text-[var(--ink)] hover:bg-[var(--bg)]"
              >
                Retry
              </button>
            </div>
          ) : activeMeetings.length === 0 ? (
            <div className="py-12 text-sm text-[var(--ink2)]">
              No active meetings.
            </div>
          ) : (
            <div className="divide-y divide-[var(--rule)] border-t border-[var(--rule)]">
              {activeMeetings.map((m, idx) => (
                <div
                  key={m.id}
                  className="kizuna-rise flex flex-col justify-between gap-4 py-6 sm:flex-row sm:items-center"
                  style={{
                    '--delay': ROW_DELAYS[Math.min(idx, ROW_DELAYS.length - 1)],
                    '--enter-y': '8px',
                    '--enter-duration': '260ms',
                  }}
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex items-center gap-2.5 text-[13px] text-[var(--ink2)]">
                      {m.status === 'active' ? (
                        <span className="inline-flex items-center gap-1.5 font-medium text-[var(--red-text)]">
                          <span className="h-1.5 w-1.5 rounded-full bg-[var(--red)]" />
                          Live
                        </span>
                      ) : (
                        <span>{m.status === 'ended' ? 'Ended' : 'Scheduled'}</span>
                      )}
                      <span aria-hidden="true">&middot;</span>
                      <span className="tabular-nums">{m.startedAt ? m.startedAt : m.createdAt}</span>
                    </div>

                    <h2 className="font-ui text-[18px] leading-snug font-medium tracking-[-0.01em] text-[var(--ink)]">
                      {m.title}
                    </h2>

                    <div className="text-[13px] text-[var(--ink2)]">
                      <span className="tabular-nums text-[var(--ink)]">{m.roomName}</span>
                      <span className="mx-2" aria-hidden="true">&middot;</span>
                      <span>{m.host}</span>
                    </div>
                  </div>

                  <div className="flex w-full shrink-0 flex-wrap gap-2 sm:w-auto sm:items-center">
                    {m.isHost && m.status !== 'ended' && (
                      <button
                        type="button"
                        onClick={() => setInviteMeeting(m)}
                        className="btn-hanko flex h-11 cursor-pointer items-center justify-center gap-1.5 border border-[var(--rule)] bg-transparent px-3 text-[13px] font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)] sm:h-10"
                        title="Send email invitations"
                      >
                        <Mail className="h-3.5 w-3.5 text-[var(--ink2)]" />
                        <span>Invite</span>
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => copyInviteLink(m.roomName)}
                      className="btn-hanko flex h-11 cursor-pointer items-center justify-center gap-1.5 border border-[var(--rule)] bg-transparent px-3 text-[13px] font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] hover:bg-[var(--s1)] sm:h-10"
                      title="Copy meeting link"
                    >
                      {copiedId === m.roomName ? (
                        <>
                          <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
                          <span>Copied</span>
                        </>
                      ) : (
                        <>
                          <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                          <span>Copy link</span>
                        </>
                      )}
                    </button>

                    <button
                      type="button"
                      onClick={() =>
                        navigate(`/meetings/${m.roomName}`, { viewTransition: true })
                      }
                      className={`btn-hanko flex h-11 cursor-pointer items-center justify-center gap-2 px-4 text-[13px] font-semibold sm:h-10 ${
                        m.status === 'ended'
                          ? 'border border-[var(--rule-strong)] bg-transparent text-[var(--ink)] hover:bg-[var(--s1)]'
                          : 'bg-[var(--red)] text-white hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]'
                      }`}
                    >
                      <span>
                        {m.status === 'scheduled'
                          ? 'Start'
                          : m.status === 'ended'
                            ? 'View'
                            : 'Join'}
                      </span>
                      <ArrowRight className="btn-hanko-arrow h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>

      {/* Past Meetings */}
      <section className="grid grid-cols-1 gap-8 border-t border-[var(--rule)] pt-10 lg:grid-cols-12 lg:items-start lg:gap-16 lg:pt-16">
        <div className="lg:sticky lg:top-8 lg:col-span-5">
          <h2 className="font-display text-[clamp(30px,7vw,52px)] leading-[1.0] font-semibold tracking-[-0.015em] text-[var(--ink)]">
            Past meetings
          </h2>
        </div>

        <div className="lg:col-span-7">
          {pastMeetings.length === 0 ? (
            <div className="py-8 text-sm text-[var(--ink2)]">
              Ended meetings will appear here.
            </div>
          ) : (
            <div className="divide-y divide-[var(--rule)] border-t border-[var(--rule)]">
              {pastMeetings.map((p) => (
                <div
                  key={p.id}
                  className="flex flex-col justify-between gap-2 py-5 sm:flex-row sm:items-center sm:gap-3 sm:py-6"
                >
                  <div className="min-w-0 space-y-1">
                    <h3 className="font-ui text-[17px] font-medium tracking-[-0.01em] text-[var(--ink)]">
                      {p.title}
                    </h3>
                    <div className="text-[13px] text-[var(--ink2)]">
                      <span className="tabular-nums">{p.roomName}</span>
                      <span className="mx-2" aria-hidden="true">&middot;</span>
                      <span>Ended {p.endedAt || p.createdAt}</span>
                    </div>
                  </div>
                  <span className="shrink-0 text-xs font-medium text-[var(--ink2)]">
                    Ended
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>
      {inviteMeeting && (
        <InviteDialog meeting={inviteMeeting} onClose={() => setInviteMeeting(null)} />
      )}
    </div>
  );
}

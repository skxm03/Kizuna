import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { apiClient } from '@/lib/api-client';
import { ArrowRight, Copy, Check, Radio, FileText, ChevronDown, ChevronUp } from 'lucide-react';

export function MeetingsPage() {
  const { user } = useAuth();
  const navigate = useNavigate();

  const [title, setTitle] = useState('');
  const [joinCode, setJoinCode] = useState('');
  const [isCreating, setIsCreating] = useState(false);
  const [copiedId, setCopiedId] = useState(null);
  const [expandedMeetingId, setExpandedMeetingId] = useState(null);
  const [activeMeetings, setActiveMeetings] = useState([]);
  const [isLoadingMeetings, setIsLoadingMeetings] = useState(true);

  // Fetch user meetings
  useEffect(() => {
    let isMounted = true;

    async function loadMeetings() {
      try {
        const res = await apiClient.get('/api/v1/meetings');
        if (isMounted && res.data?.meetings) {
          const formatted = res.data.meetings.map((m, idx) => ({
            index: String(idx + 1).padStart(2, '0'),
            id: m.id,
            roomName: m.room_name,
            title: m.title,
            host: m.host_id === user?.id ? (user?.name || 'You') : 'Club Host',
            status: m.status,
            startedAt: m.started_at ? new Date(m.started_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : null,
            createdAt: new Date(m.created_at).toLocaleDateString(),
          }));
          setActiveMeetings(formatted);
        }
      } catch {
        // Fallback or empty if not reachable
      } finally {
        if (isMounted) setIsLoadingMeetings(false);
      }
    }

    loadMeetings();
    return () => {
      isMounted = false;
    };
  }, [user]);

  const pastMeetings = [
    {
      index: '01',
      id: 'past-budget-review',
      title: 'Semester Budget & Laboratory Rig Allocation',
      date: '2026-11-18',
      duration: '42 min',
      attendees: 12,
      minutes: `# Semester Budget & Laboratory Rig Allocation
**Date**: November 18, 2026
**Decisions**:
- Approved $450 budget for sensor testing rigs.
- Weekly all-hands established on Wednesdays at 18:00 UTC.
**Action Items**:
- [x] Finalize camera and motor driver orders.
- [ ] Submit reservation to student council.`,
    },
    {
      index: '02',
      id: 'past-intercollegiate-prep',
      title: 'Inter-Collegiate Hackathon Judging Prep',
      date: '2026-11-12',
      duration: '55 min',
      attendees: 8,
      minutes: `# Inter-Collegiate Hackathon Judging Prep
**Date**: November 12, 2026
**Decisions**:
- Selected Kizuna WebRTC audio/video stack for remote judging panels.
- Real-time minute export configured to Markdown format.`,
    },
  ];

  const handleStartMeeting = async (e) => {
    e.preventDefault();
    const meetingTitle = title.trim() || `${user?.name || 'Member'}'s Room`;
    setIsCreating(true);

    try {
      const res = await apiClient.post('/api/v1/meetings', { title: meetingTitle });
      const roomSlug = res.data?.meeting?.room_name || res.data?.meeting?.id;
      navigate(`/meetings/${roomSlug}`);
    } catch {
      // In case backend is offline, create local room fallback
      const fallbackId = 'kzn-' + Math.random().toString(36).substring(2, 5) + '-' + Math.random().toString(36).substring(2, 5);
      navigate(`/meetings/${fallbackId}`);
    } finally {
      setIsCreating(false);
    }
  };

  const handleJoinByCode = (e) => {
    e.preventDefault();
    const cleaned = joinCode.trim().replace(/^https?:\/\/[^/]+\/meetings\//, '');
    if (cleaned) {
      navigate(`/meetings/${cleaned}`);
    }
  };

  const copyInviteLink = (roomSlug) => {
    const url = `${window.location.origin}/meetings/${roomSlug}`;
    navigator.clipboard.writeText(url);
    setCopiedId(roomSlug);
    setTimeout(() => setCopiedId(null), 2000);
  };

  const toggleMinutes = (id) => {
    setExpandedMeetingId(expandedMeetingId === id ? null : id);
  };

  return (
    <div className="space-y-24 py-6">
      {/* SECTION 1: EDITORIAL HEADER & INSTANT CREATION */}
      <section className="grid grid-cols-1 gap-12 lg:grid-cols-12 lg:items-start">
        {/* Sticky Column / Title */}
        <div className="lg:col-span-5 lg:sticky lg:top-8">
          <span className="lbl text-[var(--red-text)] block mb-3">01 / SESSIONS</span>
          <h1 className="font-display text-[clamp(40px,5vw,76px)] font-semibold leading-[0.95] tracking-[-0.03em] text-[var(--ink)]">
            Command Hub
          </h1>
          <p className="mt-6 max-w-[38ch] text-[16px] leading-relaxed text-[var(--ink2)]">
            High-performance WebRTC video rooms with Google Meet style links and host-gated access for student clubs.
          </p>

          {/* Quick Immediate Session Box */}
          <form
            onSubmit={handleStartMeeting}
            className="mt-8 border border-[var(--rule)] bg-[var(--s1)] p-6 space-y-4"
          >
            <div className="lbl--rule">
              <span className="lbl text-[var(--ink)]">Instant Session</span>
            </div>
            <input
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Session title (e.g. Avionics Review)"
              className="h-12 w-full border border-[var(--rule-strong)] bg-[var(--bg)] px-3 font-ui text-sm text-[var(--ink)] focus:outline-2 focus:outline-[var(--focus)]"
            />
            <button
              type="submit"
              disabled={isCreating}
              className="group flex min-h-[50px] w-full cursor-pointer items-center justify-between bg-[var(--red)] px-5 font-ui text-sm font-bold tracking-wide text-white transition-colors duration-180 hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
            >
              <span>{isCreating ? 'Creating Room...' : 'Start Instant Room'}</span>
              <ArrowRight className="h-4 w-4 transition-transform duration-200 group-hover:translate-x-1.5" />
            </button>
          </form>

          {/* Join Existing by Code or Link */}
          <form
            onSubmit={handleJoinByCode}
            className="mt-4 border border-[var(--rule)] bg-[var(--s1)] p-6 space-y-4"
          >
            <div className="lbl--rule">
              <span className="lbl text-[var(--ink)]">Join with Code or Link</span>
            </div>
            <div className="flex gap-2">
              <input
                type="text"
                value={joinCode}
                onChange={(e) => setJoinCode(e.target.value)}
                placeholder="e.g. abc-defg-hij or link"
                className="h-12 flex-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 font-ui text-sm text-[var(--ink)] focus:outline-2 focus:outline-[var(--focus)]"
              />
              <button
                type="submit"
                disabled={!joinCode.trim()}
                className="h-12 border border-[var(--rule-strong)] bg-[var(--bg)] px-5 font-ui text-sm font-bold text-[var(--ink)] hover:bg-[var(--s2)] transition-colors cursor-pointer disabled:opacity-50"
              >
                Join
              </button>
            </div>
          </form>
        </div>

        {/* Right Column: Active & Scheduled Meetings List */}
        <div className="lg:col-span-7 space-y-6">
          <div className="lbl--rule mb-2">
            <span className="lbl text-[var(--ink)]">
              Your Sessions ({activeMeetings.length})
            </span>
          </div>

          <div className="border-t border-[var(--rule)]">
            {isLoadingMeetings ? (
              <div className="py-12 text-center text-sm font-mono text-[var(--ink2)]">
                Loading sessions...
              </div>
            ) : activeMeetings.length === 0 ? (
              <div className="py-12 text-center text-sm text-[var(--ink2)]">
                No active or scheduled meetings. Create an instant room to get started.
              </div>
            ) : (
              activeMeetings.map((m) => (
                <div
                  key={m.id}
                  className="grid grid-cols-1 gap-4 border-b border-[var(--rule)] py-6 sm:grid-cols-12 sm:items-baseline transition-colors hover:bg-[var(--s1)]/40"
                >
                  {/* Index & Status */}
                  <div className="sm:col-span-3 space-y-1">
                    <div className="flex items-center gap-2">
                      <span className="font-display font-semibold text-lg text-[var(--ink2)]">{m.index}</span>
                      {m.status === 'active' ? (
                        <span className="inline-flex items-center gap-1.5 bg-[var(--red)] px-2 py-0.5 text-[10px] font-bold tracking-[0.16em] uppercase text-white">
                          <Radio className="h-2.5 w-2.5 animate-pulse" />
                          Live
                        </span>
                      ) : m.status === 'ended' ? (
                        <span className="inline-flex items-center gap-1 border border-[var(--rule)] bg-[var(--s2)] px-2 py-0.5 text-[10px] font-medium tracking-[0.16em] uppercase text-[var(--ink2)]">
                          Ended
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1 border border-[var(--rule)] bg-[var(--s2)] px-2 py-0.5 text-[10px] font-medium tracking-[0.16em] uppercase text-[var(--ink2)]">
                          Scheduled
                        </span>
                      )}
                    </div>
                    <div className="font-mono text-xs text-[var(--ink2)]">
                      {m.startedAt ? `Started ${m.startedAt}` : m.createdAt}
                    </div>
                  </div>

                  {/* Headline, Room Slug & Host */}
                  <div className="sm:col-span-6 space-y-1">
                    <h2 className="font-display text-2xl font-semibold tracking-[-0.01em] text-[var(--ink)] leading-snug">
                      {m.title}
                    </h2>
                    <div className="text-xs text-[var(--ink2)] font-mono">
                      Slug: <span className="text-[var(--ink)] font-semibold">{m.roomName}</span> &bull; Host: {m.host}
                    </div>
                  </div>

                  {/* Actions */}
                  <div className="flex items-center justify-start sm:justify-end gap-3 sm:col-span-3">
                    <button
                      type="button"
                      onClick={() => copyInviteLink(m.roomName)}
                      className="flex h-10 items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] cursor-pointer"
                      title="Copy room link"
                    >
                      {copiedId === m.roomName ? (
                        <>
                          <Check className="h-3.5 w-3.5 text-[var(--ok)]" />
                          <span>Copied</span>
                        </>
                      ) : (
                        <>
                          <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                          <span>Link</span>
                        </>
                      )}
                    </button>

                    <button
                      type="button"
                      onClick={() => navigate(`/meetings/${m.roomName}`)}
                      className="group flex h-10 items-center justify-between gap-2 bg-[var(--red)] px-4 text-xs font-bold text-white transition-colors hover:bg-[var(--red-hover)] cursor-pointer"
                    >
                      <span>{m.status === 'scheduled' ? 'Start' : 'Enter'}</span>
                      <ArrowRight className="h-3.5 w-3.5 transition-transform duration-200 group-hover:translate-x-1" />
                    </button>
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      </section>

      {/* SECTION 2: ARCHIVED SESSIONS & MINUTES */}
      <section className="grid grid-cols-1 gap-12 lg:grid-cols-12 lg:items-start pt-12 border-t border-[var(--rule)]">
        <div className="lg:col-span-5 lg:sticky lg:top-8">
          <span className="lbl text-[var(--red-text)] block mb-3">02 / ARCHIVE</span>
          <h2 className="font-display text-[clamp(36px,4.2vw,64px)] font-semibold leading-[0.95] tracking-[-0.03em] text-[var(--ink)]">
            Recorded Minutes
          </h2>
          <p className="mt-4 max-w-[38ch] text-[15px] leading-relaxed text-[var(--ink2)]">
            Permanent decision records, action items and summaries preserved in Markdown format.
          </p>
        </div>

        <div className="lg:col-span-7 space-y-4">
          <div className="lbl--rule mb-2">
            <span className="lbl text-[var(--ink)]">Concluded Meetings</span>
          </div>

          <div className="border-t border-[var(--rule)]">
            {pastMeetings.map((p) => {
              const isExpanded = expandedMeetingId === p.id;
              return (
                <div key={p.id} className="border-b border-[var(--rule)]">
                  <div
                    onClick={() => toggleMinutes(p.id)}
                    className="grid cursor-pointer grid-cols-1 gap-4 py-6 transition-colors hover:bg-[var(--s1)]/40 sm:grid-cols-12 sm:items-baseline"
                  >
                    <div className="sm:col-span-3 font-mono text-xs text-[var(--ink2)]">
                      <span className="font-display font-semibold text-lg text-[var(--ink2)] mr-2">{p.index}</span>
                      {p.date}
                    </div>

                    <div className="sm:col-span-6 space-y-1">
                      <h3 className="font-display text-xl font-semibold text-[var(--ink)]">
                        {p.title}
                      </h3>
                      <div className="text-xs text-[var(--ink2)]">
                        {p.duration} duration &bull; {p.attendees} attendees
                      </div>
                    </div>

                    <div className="sm:col-span-3 flex items-center justify-start sm:justify-end gap-1.5 text-xs font-semibold text-[var(--red-text)]">
                      <FileText className="h-3.5 w-3.5" />
                      <span>{isExpanded ? 'Hide Notes' : 'View Notes'}</span>
                      {isExpanded ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
                    </div>
                  </div>

                  {isExpanded && (
                    <div className="border-t border-[var(--rule)] bg-[var(--s1)] p-6 mb-4">
                      <div className="flex items-center justify-between pb-3 mb-4 border-b border-[var(--rule)]">
                        <span className="lbl text-xs text-[var(--ink2)]">Markdown Session Record</span>
                        <button
                          type="button"
                          onClick={() => {
                            navigator.clipboard.writeText(p.minutes);
                            setCopiedId(p.id + '-minutes');
                            setTimeout(() => setCopiedId(null), 2000);
                          }}
                          className="flex items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] cursor-pointer"
                        >
                          {copiedId === p.id + '-minutes' ? (
                            <>
                              <Check className="h-3.5 w-3.5 text-[var(--ok)]" />
                              <span>Copied</span>
                            </>
                          ) : (
                            <>
                              <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
                              <span>Copy Markdown</span>
                            </>
                          )}
                        </button>
                      </div>
                      <pre className="whitespace-pre-wrap font-mono text-xs leading-relaxed text-[var(--ink)]">
                        {p.minutes}
                      </pre>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </section>
    </div>
  );
}

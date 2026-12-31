import { Suspense, lazy, useEffect, useMemo, useRef, useState } from 'react';
import {
  useConnectionQualityIndicator,
  useParticipants,
} from '@livekit/components-react';
import { ConnectionQuality } from 'livekit-client';
import {
  ArrowDown,
  Copy,
  FileText,
  MessageSquare,
  MicOff,
  MonitorUp,
  MoreHorizontal,
  Pencil,
  Pin,
  PinOff,
  Search,
  Send,
  UserX,
  Users,
  VideoOff,
  WifiLow,
  WifiOff,
  X,
} from 'lucide-react';
import { AnimatedCheck, EnsoLoader } from '@/components/ui/enso-loader';
import {
  getParticipantInitials,
  getParticipantTone,
  resolveParticipantRole,
} from './stage-layout';
import { MAX_CHAT_LENGTH, formatChatTime } from './chat-state';

const CollaborativeNotesEditor = lazy(() =>
  import('./collaborative-notes-editor').then((m) => ({
    default: m.CollaborativeNotesEditor,
  }))
);

function ParticipantRow({
  participant,
  hostId,
  isHost,
  isPinned,
  isMuting,
  showNoteEditorToggle,
  isNoteEditor,
  isUpdatingNoteEditor,
  isMenuOpen,
  onToggleMenu,
  onCloseMenu,
  onTogglePin,
  onToggleNoteEditor,
  onMuteParticipant,
  onRequestRemoveParticipant,
}) {
  const { quality } = useConnectionQualityIndicator({ participant });
  const menuRef = useRef(null);

  useEffect(() => {
    if (!isMenuOpen) return undefined;
    const handlePointerDown = (e) => {
      if (menuRef.current && !menuRef.current.contains(e.target)) {
        onCloseMenu();
      }
    };
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onCloseMenu();
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [isMenuOpen, onCloseMenu]);

  const role = resolveParticipantRole(participant.identity, hostId);
  const displayName = participant.name || participant.identity || 'Participant';
  const initials = getParticipantInitials(participant.name, participant.identity);
  const tone = getParticipantTone(participant.identity, participant.name);
  const canModerate = isHost && !participant.isLocal && role !== 'host';

  return (
    <div className="flex items-center justify-between gap-2 py-2.5">
      <div className="flex min-w-0 items-center gap-2.5">
        <div
          style={
            tone
              ? {
                  backgroundColor: tone.bg,
                  color: tone.fg,
                  borderColor: 'color-mix(in srgb, currentColor 22%, transparent)',
                }
              : undefined
          }
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-[var(--rule)] bg-[var(--s1)] font-display text-xs font-medium tracking-tight text-[var(--ink)]"
        >
          {initials}
        </div>
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <span className="truncate text-xs font-medium text-[var(--ink)]">
              {displayName}
              {participant.isLocal ? ' (You)' : ''}
            </span>
            {role === 'host' && (
              <span className="shrink-0 text-[11px] text-[var(--ink2)]">
                Host
              </span>
            )}
            {isPinned && (
              <Pin
                className="h-3 w-3 shrink-0 text-[var(--ink2)]"
                aria-label="Pinned to stage"
              />
            )}
          </div>
          {participant.isScreenShareEnabled && (
            <div className="flex items-center gap-1 text-[10px] font-medium text-[var(--ink2)]">
              <MonitorUp className="h-2.5 w-2.5" />
              <span>Presenting</span>
            </div>
          )}
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-2 text-[var(--ink2)]">
        <div className="flex items-center gap-1.5">
          {quality === ConnectionQuality.Lost ? (
            <WifiOff className="h-3.5 w-3.5 text-[var(--err)]" title="Connection lost" />
          ) : quality === ConnectionQuality.Poor ? (
            <WifiLow className="h-3.5 w-3.5 text-[var(--warn)]" title="Weak connection" />
          ) : null}

          {!participant.isMicrophoneEnabled && (
            <MicOff className="h-3.5 w-3.5 text-[var(--red-text)]" aria-label="Mic muted" />
          )}

          {!participant.isCameraEnabled && (
            <VideoOff className="h-3.5 w-3.5 text-[var(--ink2)]/70" aria-label="Camera off" />
          )}
        </div>

        <div ref={menuRef} className="relative">
          <button
            type="button"
            onClick={() => onToggleMenu(participant.identity)}
            className={`flex h-8 w-8 cursor-pointer items-center justify-center transition-colors md:h-7 md:w-7 ${
              isMenuOpen
                ? 'bg-[var(--s2)] text-[var(--ink)]'
                : 'bg-transparent text-[var(--ink2)] hover:bg-[var(--s1)] hover:text-[var(--ink)]'
            }`}
            aria-label={`Actions for ${displayName}`}
            aria-expanded={isMenuOpen}
            aria-haspopup="menu"
          >
            <MoreHorizontal className="h-4 w-4" />
          </button>

          {isMenuOpen && (
            <div
              role="menu"
              className="absolute right-0 top-full z-30 mt-1 w-44 border border-[var(--rule-strong)] bg-[var(--bg)] py-1 shadow-lg"
            >
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  onTogglePin(participant.identity);
                  onCloseMenu();
                }}
                className="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-[var(--ink)] transition-colors hover:bg-[var(--s1)]"
              >
                {isPinned ? (
                  <>
                    <PinOff className="h-3.5 w-3.5 text-[var(--ink2)]" />
                    <span>Unpin from stage</span>
                  </>
                ) : (
                  <>
                    <Pin className="h-3.5 w-3.5 text-[var(--ink2)]" />
                    <span>Pin to stage</span>
                  </>
                )}
              </button>

              {canModerate && (
                <>
                  {showNoteEditorToggle && (
                    <button
                      type="button"
                      role="menuitem"
                      disabled={isUpdatingNoteEditor}
                      onClick={() => {
                        onToggleNoteEditor?.(participant.identity, !isNoteEditor);
                        onCloseMenu();
                      }}
                      className="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      <Pencil className="h-3.5 w-3.5 text-[var(--ink2)]" />
                      <span>
                        {isNoteEditor ? 'Revoke notes edit' : 'Allow notes edit'}
                      </span>
                    </button>
                  )}

                  <button
                    type="button"
                    role="menuitem"
                    disabled={!participant.isMicrophoneEnabled || isMuting}
                    onClick={() => {
                      onMuteParticipant?.(participant);
                      onCloseMenu();
                    }}
                    className="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    <MicOff className="h-3.5 w-3.5 text-[var(--ink2)]" />
                    <span>
                      {participant.isMicrophoneEnabled ? 'Mute mic' : 'Already muted'}
                    </span>
                  </button>

                  <div className="my-1 border-t border-[var(--rule)]" />

                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      onRequestRemoveParticipant?.(participant);
                      onCloseMenu();
                    }}
                    className="flex w-full cursor-pointer items-center gap-2 px-3 py-2 text-left text-xs text-[var(--red-text)] transition-colors hover:bg-[var(--s1)]"
                  >
                    <UserX className="h-3.5 w-3.5" />
                    <span>Remove</span>
                  </button>
                </>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function PeoplePanel({
  hostId,
  isHost,
  pinnedIdentity,
  onTogglePin,
  onCopyInviteLink,
  copiedLink,
  allowScreenShare = true,
  isUpdatingScreenShare = false,
  accessMode = 'open',
  isUpdatingAccessMode = false,
  notesMode = 'host_only',
  noteEditors = [],
  updatingNoteEditorIds,
  pendingJoinRequests = [],
  decidingRequestIds,
  hostActionError = '',
  mutingIds,
  onToggleScreenSharePolicy,
  onToggleAccessMode,
  onToggleNoteEditor,
  onDecideJoinRequest,
  onMuteParticipant,
  onRequestRemoveParticipant,
}) {
  const participants = useParticipants();
  const [openMenuId, setOpenMenuId] = useState(null);

  const sorted = useMemo(() => {
    return [...participants].sort((a, b) => {
      const aHost = a.identity === hostId ? 1 : 0;
      const bHost = b.identity === hostId ? 1 : 0;
      if (aHost !== bHost) return bHost - aHost;
      if (a.isLocal !== b.isLocal) return a.isLocal ? -1 : 1;
      const aName = (a.name || a.identity || '').toLowerCase();
      const bName = (b.name || b.identity || '').toLowerCase();
      return aName.localeCompare(bName);
    });
  }, [participants, hostId]);

  return (
    <div className="flex flex-1 flex-col overflow-hidden px-4 py-3">
      {isHost && (
        <div className="mb-3 space-y-2.5 border-b border-[var(--rule)] pb-3">
          <div className="flex items-center justify-between gap-3">
            <span className="text-xs text-[var(--ink)]">
              Attendee screen share
            </span>
            <button
              type="button"
              role="switch"
              aria-checked={allowScreenShare}
              aria-label="Allow attendees to share screen"
              disabled={isUpdatingScreenShare}
              onClick={() => onToggleScreenSharePolicy?.(!allowScreenShare)}
              className="kizuna-switch"
            >
              <span aria-hidden="true" className="kizuna-switch-thumb" />
            </button>
          </div>

          <div className="flex items-center justify-between gap-3">
            <span className="text-xs text-[var(--ink)]">
              Require approval to join
            </span>
            <button
              type="button"
              role="switch"
              aria-checked={accessMode === 'approval'}
              aria-label="Require host approval to join"
              disabled={isUpdatingAccessMode}
              onClick={() =>
                onToggleAccessMode?.(accessMode === 'approval' ? 'open' : 'approval')
              }
              className="kizuna-switch"
            >
              <span aria-hidden="true" className="kizuna-switch-thumb" />
            </button>
          </div>

          {hostActionError && (
            <div className="text-[11px] text-[var(--err)]">
              {hostActionError}
            </div>
          )}
        </div>
      )}

      {isHost && pendingJoinRequests.length > 0 && (
        <div className="mb-3 border-b border-[var(--rule)] pb-3">
          <div className="mb-1.5 text-xs text-[var(--ink2)] tabular-nums">
            Waiting to join &middot; {pendingJoinRequests.length}
          </div>
          <div className="divide-y divide-[var(--rule)]">
            {pendingJoinRequests.map((req) => {
              const isBusy = Boolean(decidingRequestIds?.has(req.user_id));
              return (
                <div
                  key={req.user_id}
                  className="flex items-center justify-between gap-2 py-2"
                >
                  <span className="truncate text-xs font-medium text-[var(--ink)]">
                    {req.display_name || 'Attendee'}
                  </span>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      disabled={isBusy}
                      onClick={() => onDecideJoinRequest?.(req.user_id, 'deny')}
                      className="cursor-pointer px-2 py-1 text-xs text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)] disabled:opacity-40"
                    >
                      Deny
                    </button>
                    <button
                      type="button"
                      disabled={isBusy}
                      onClick={() => onDecideJoinRequest?.(req.user_id, 'approve')}
                      className="cursor-pointer bg-[var(--ink)] px-2.5 py-1 text-xs font-medium text-[var(--bg)] transition-opacity hover:opacity-90 disabled:opacity-40"
                    >
                      Admit
                    </button>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      <div className="mb-1 flex items-center justify-between">
        <span className="text-xs text-[var(--ink2)] tabular-nums">
          In call &middot; {sorted.length}
        </span>
        <button
          type="button"
          onClick={onCopyInviteLink}
          className="inline-flex cursor-pointer items-center gap-1.5 px-1.5 py-1 text-xs text-[var(--ink2)] transition-colors hover:text-[var(--ink)]"
        >
          {copiedLink ? (
            <>
              <AnimatedCheck className="h-3 w-3 text-[var(--ok)]" />
              <span className="text-[var(--ink)]">Copied</span>
            </>
          ) : (
            <>
              <Copy className="h-3 w-3" />
              <span>Copy link</span>
            </>
          )}
        </button>
      </div>

      <div className="flex-1 divide-y divide-[var(--rule)] overflow-y-auto">
        {sorted.map((participant) => (
          <ParticipantRow
            key={participant.identity}
            participant={participant}
            hostId={hostId}
            isHost={isHost}
            isPinned={pinnedIdentity === participant.identity}
            isMuting={Boolean(mutingIds?.has(participant.identity))}
            showNoteEditorToggle={notesMode === 'host_only'}
            isNoteEditor={noteEditors.includes(participant.identity)}
            isUpdatingNoteEditor={Boolean(updatingNoteEditorIds?.has(participant.identity))}
            isMenuOpen={openMenuId === participant.identity}
            onToggleMenu={(id) =>
              setOpenMenuId((prev) => (prev === id ? null : id))
            }
            onCloseMenu={() => setOpenMenuId(null)}
            onTogglePin={onTogglePin}
            onToggleNoteEditor={onToggleNoteEditor}
            onMuteParticipant={onMuteParticipant}
            onRequestRemoveParticipant={onRequestRemoveParticipant}
          />
        ))}
      </div>
    </div>
  );
}

function NotesHostControls({
  hostId,
  notesMode,
  isUpdatingNotesMode,
  noteEditors,
  updatingNoteEditorIds,
  hostActionError,
  onUpdateNotesMode,
  onToggleNoteEditor,
}) {
  const participants = useParticipants();
  const [query, setQuery] = useState('');
  const [isPickerOpen, setIsPickerOpen] = useState(false);
  const pickerRef = useRef(null);

  useEffect(() => {
    if (!isPickerOpen) return undefined;
    const handlePointerDown = (e) => {
      if (pickerRef.current && !pickerRef.current.contains(e.target)) {
        setIsPickerOpen(false);
      }
    };
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        setIsPickerOpen(false);
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [isPickerOpen]);

  const attendees = useMemo(() => {
    return participants
      .filter((p) => !p.isLocal && p.identity !== hostId)
      .sort((a, b) => {
        const aName = (a.name || a.identity || '').toLowerCase();
        const bName = (b.name || b.identity || '').toLowerCase();
        return aName.localeCompare(bName);
      });
  }, [participants, hostId]);

  const grantedAttendees = useMemo(
    () => attendees.filter((p) => noteEditors.includes(p.identity)),
    [attendees, noteEditors]
  );

  const filteredCandidates = useMemo(() => {
    const q = query.trim().toLowerCase();
    return attendees.filter((p) => {
      if (noteEditors.includes(p.identity)) return false;
      if (!q) return true;
      const name = (p.name || p.identity || '').toLowerCase();
      return name.includes(q);
    });
  }, [attendees, noteEditors, query]);

  return (
    <div className="border-b border-[var(--rule)] px-4 py-2.5">
      <div className="flex items-center justify-between gap-3">
        <span className="text-xs text-[var(--ink2)]">Editing</span>
        <div
          className="inline-flex border border-[var(--rule)]"
          role="group"
          aria-label="Meeting notes editing access"
        >
          {[
            { id: 'off', label: 'Off' },
            { id: 'host_only', label: 'Host' },
            { id: 'all', label: 'All' },
          ].map((opt) => {
            const active = notesMode === opt.id;
            return (
              <button
                key={opt.id}
                type="button"
                disabled={isUpdatingNotesMode}
                onClick={() => onUpdateNotesMode?.(opt.id)}
                className={`cursor-pointer px-2.5 py-1 text-[11px] font-medium transition-colors disabled:opacity-50 ${
                  active
                    ? 'bg-[var(--ink)] text-[var(--bg)]'
                    : 'bg-transparent text-[var(--ink2)] hover:bg-[var(--s1)] hover:text-[var(--ink)]'
                }`}
              >
                {opt.label}
              </button>
            );
          })}
        </div>
      </div>

      {notesMode === 'host_only' && (
        <div className="mt-2.5 space-y-2">
          {grantedAttendees.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {grantedAttendees.map((p) => {
                const name = p.name || p.identity || 'Participant';
                const busy = Boolean(updatingNoteEditorIds?.has(p.identity));
                return (
                  <span
                    key={p.identity}
                    className="inline-flex max-w-full items-center gap-1 border border-[var(--rule)] bg-[var(--s1)] py-0.5 pl-2 pr-1 text-[11px] text-[var(--ink)]"
                  >
                    <span className="truncate">{name}</span>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => onToggleNoteEditor?.(p.identity, false)}
                      className="flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center text-[var(--ink2)] transition-colors hover:text-[var(--red-text)] disabled:opacity-40"
                      aria-label={`Remove ${name} from note editors`}
                      title={`Revoke notes edit from ${name}`}
                    >
                      <X className="h-3 w-3" />
                    </button>
                  </span>
                );
              })}
            </div>
          )}

          <div ref={pickerRef} className="relative">
            <div className="flex items-center gap-2 border border-[var(--rule)] bg-[var(--bg)] px-2.5 transition-colors focus-within:border-[var(--rule-strong)]">
              <Search className="h-3.5 w-3.5 shrink-0 text-[var(--ink2)]" />
              <input
                type="text"
                value={query}
                onFocus={() => setIsPickerOpen(true)}
                onChange={(e) => {
                  setQuery(e.target.value);
                  setIsPickerOpen(true);
                }}
                placeholder="Add editor by name..."
                aria-label="Add note editor by name"
                className="kizuna-notes-search h-8 w-full bg-transparent text-xs text-[var(--ink)] placeholder:text-[var(--ink2)]/70 focus:outline-none"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery('')}
                  className="cursor-pointer text-[var(--ink2)] hover:text-[var(--ink)]"
                  aria-label="Clear search"
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </div>

            {isPickerOpen && (
              <div
                role="listbox"
                aria-label="Participants"
                className="absolute left-0 right-0 top-full z-30 mt-1 max-h-44 divide-y divide-[var(--rule)] overflow-y-auto border border-[var(--rule-strong)] bg-[var(--bg)] shadow-lg"
              >
                {attendees.length === 0 ? (
                  <p className="px-3 py-2.5 text-[11px] text-[var(--ink2)]">
                    No other participants in the call yet.
                  </p>
                ) : filteredCandidates.length === 0 ? (
                  <p className="px-3 py-2.5 text-[11px] text-[var(--ink2)]">
                    {query.trim()
                      ? 'No matching participants.'
                      : 'Everyone in the call can already edit.'}
                  </p>
                ) : (
                  filteredCandidates.map((p) => {
                    const name = p.name || p.identity || 'Participant';
                    const busy = Boolean(updatingNoteEditorIds?.has(p.identity));
                    return (
                      <button
                        key={p.identity}
                        type="button"
                        role="option"
                        disabled={busy}
                        onClick={() => {
                          onToggleNoteEditor?.(p.identity, true);
                          setQuery('');
                          setIsPickerOpen(false);
                        }}
                        className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-xs text-[var(--ink)] transition-colors hover:bg-[var(--s1)] disabled:opacity-40"
                      >
                        <span className="truncate">{name}</span>
                        <span className="shrink-0 text-[11px] text-[var(--ink2)]">
                          Add
                        </span>
                      </button>
                    );
                  })
                )}
              </div>
            )}
          </div>
        </div>
      )}

      {hostActionError && (
        <div className="mt-2 text-[11px] text-[var(--err)]">
          {hostActionError}
        </div>
      )}
    </div>
  );
}

function ChatPanel({ chat, currentUserId, draft, onDraftChange }) {
  const [isNearBottom, setIsNearBottom] = useState(true);
  const [hasNewBelow, setHasNewBelow] = useState(false);

  const listRef = useRef(null);
  const lastSeqRef = useRef(0);

  const scrollToBottom = () => {
    const el = listRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
    setIsNearBottom(true);
    setHasNewBelow(false);
  };

  // Start scrolled at the latest message when opening the Chat tab
  useEffect(() => {
    scrollToBottom();
    const latest = chat.messages[chat.messages.length - 1];
    lastSeqRef.current = latest?.seq ?? 0;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Smart auto-scroll tracked by monotonic seq (keeps working past the 500-message cap)
  useEffect(() => {
    const latest = chat.messages[chat.messages.length - 1];
    const latestSeq = latest?.seq ?? 0;
    if (latestSeq > lastSeqRef.current) {
      if (isNearBottom || latest?.sender_id === currentUserId) {
        scrollToBottom();
      } else {
        setHasNewBelow(true);
      }
      lastSeqRef.current = latestSeq;
    }
  }, [chat.messages, isNearBottom, currentUserId]);

  const handleScroll = () => {
    const el = listRef.current;
    if (!el) return;
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight;
    const near = distance <= 64;
    setIsNearBottom(near);
    if (near) setHasNewBelow(false);
  };

  const handleSubmit = (e) => {
    e.preventDefault();
    if (chat.sendMessage(draft)) {
      onDraftChange('');
    }
  };

  const draftLen = Array.from(draft).length;
  const isDisconnected = chat.status !== 'connected';

  return (
    <div className="relative flex flex-1 flex-col justify-between overflow-hidden p-4">
      {isDisconnected && (
        <div className="mb-2 flex items-center gap-2 border border-[var(--rule)] bg-[var(--s1)] px-3 py-1.5 text-xs text-[var(--ink2)]">
          <WifiOff className="h-3.5 w-3.5 shrink-0 text-[var(--warn)]" />
          <span>
            {chat.status === 'connecting'
              ? 'Connecting to chat...'
              : chat.status === 'reconnecting'
                ? 'Reconnecting to chat...'
                : 'Chat disconnected'}
          </span>
        </div>
      )}

      <div
        ref={listRef}
        onScroll={handleScroll}
        className="flex-1 space-y-3 overflow-y-auto pr-1"
      >
        {chat.messages.length === 0 ? (
          <p className="py-8 text-center text-xs leading-relaxed text-[var(--ink2)]">
            Messages are visible only to people currently in the meeting and are
            cleared when the meeting ends.
          </p>
        ) : (
          chat.messages.map((m) => {
            const isSelf = m.sender_id === currentUserId;
            return (
              <div key={m.id || m.seq} className="text-xs leading-relaxed">
                <div className="mb-0.5 flex items-baseline justify-between gap-2">
                  <span className="truncate font-semibold text-[var(--ink)]">
                    {m.sender_name || 'Attendee'}
                    {isSelf ? ' (You)' : ''}
                    {m.sender_role === 'host' && (
                      <span className="ml-1.5 font-normal text-[var(--red-text)]">
                        Host
                      </span>
                    )}
                  </span>
                  <span className="shrink-0 text-[11px] tabular-nums text-[var(--ink2)]">
                    {formatChatTime(m.sent_at)}
                  </span>
                </div>
                <p className="whitespace-pre-wrap break-words text-[var(--ink)]">
                  {m.content}
                </p>
              </div>
            );
          })
        )}
      </div>

      {hasNewBelow && (
        <button
          type="button"
          onClick={scrollToBottom}
          className="absolute right-6 bottom-20 inline-flex cursor-pointer items-center gap-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-2.5 py-1 text-xs font-medium text-[var(--ink)] hover:bg-[var(--s1)]"
        >
          <ArrowDown className="h-3 w-3 text-[var(--red)]" />
          <span>New messages</span>
        </button>
      )}

      {chat.error && (
        <div className="mt-2 bg-[var(--s1)] px-3 py-1.5 text-xs text-[var(--err)]">
          {chat.error}
        </div>
      )}

      <form onSubmit={handleSubmit} className="mt-3 space-y-1">
        <div className="flex gap-1.5">
          <input
            type="text"
            value={draft}
            maxLength={MAX_CHAT_LENGTH}
            onChange={(e) => onDraftChange(e.target.value)}
            placeholder={
              chat.status === 'connected' ? 'Message everyone' : 'Connecting...'
            }
            disabled={chat.status !== 'connected'}
            className="h-11 flex-1 border border-transparent bg-[var(--s1)] px-3 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] transition-colors focus:border-[var(--rule-strong)] focus:outline-none disabled:opacity-50 md:h-10 md:text-xs"
          />
          <button
            type="submit"
            disabled={chat.status !== 'connected' || !draft.trim()}
            className="flex h-11 w-11 cursor-pointer items-center justify-center bg-[var(--ink)] text-[var(--bg)] transition-[opacity,background-color] hover:opacity-90 disabled:cursor-not-allowed disabled:bg-[var(--s2)] disabled:text-[var(--ink2)] disabled:opacity-60 md:h-10 md:w-10"
            aria-label="Send message"
          >
            <Send className="h-4 w-4 md:h-3.5 md:w-3.5" />
          </button>
        </div>
        {draftLen > MAX_CHAT_LENGTH - 200 && (
          <div className="text-right text-[10px] tabular-nums text-[var(--ink2)]">
            {draftLen} / {MAX_CHAT_LENGTH}
          </div>
        )}
      </form>
    </div>
  );
}

/**
 * Collapsible right drawer housing People (live LiveKit roster), live WebSocket Chat, and Notes.
 * Docks as a column on desktop and renders as an overlay sheet on mobile viewports.
 */
export function SideDrawer({
  activeTab,
  onSelectTab,
  onClose,
  disableEscape = false,
  hostId,
  isHost = false,
  currentUserId,
  roomName,
  pinnedIdentity,
  onTogglePin,
  onCopyInviteLink,
  copiedLink,
  allowScreenShare = true,
  isUpdatingScreenShare = false,
  accessMode = 'open',
  isUpdatingAccessMode = false,
  notesMode = 'host_only',
  isUpdatingNotesMode = false,
  noteEditors = [],
  updatingNoteEditorIds,
  pendingJoinRequests = [],
  decidingRequestIds,
  hostActionError = '',
  mutingIds,
  onToggleScreenSharePolicy,
  onToggleAccessMode,
  onUpdateNotesMode,
  onToggleNoteEditor,
  onDecideJoinRequest,
  onMuteParticipant,
  onRequestRemoveParticipant,
  chat,
  chatDraft = '',
  onChatDraftChange,
  notes,
}) {
  const [notesWidth, setNotesWidth] = useState(() => {
    try {
      const saved = Number(window.localStorage.getItem('kizuna_notes_drawer_width_v1'));
      if (Number.isFinite(saved) && saved >= 320 && saved <= 720) return saved;
    } catch {
      // ignore storage errors
    }
    return null;
  });
  const [isResizing, setIsResizing] = useState(false);
  const resizeOriginRef = useRef({ startX: 0, startWidth: 384 });

  useEffect(() => {
    if (!activeTab || disableEscape) return undefined;
    const handleKeyDown = (e) => {
      if (e.key === 'Escape' && !e.isComposing) onClose();
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [activeTab, disableEscape, onClose]);

  if (!activeTab) return null;

  const isNotesResizable = activeTab === 'minutes';

  const handleResizePointerDown = (e) => {
    if (e.button !== 0) return;
    const aside = e.currentTarget.parentElement;
    const currentWidth = aside ? aside.getBoundingClientRect().width : 384;
    resizeOriginRef.current = { startX: e.clientX, startWidth: currentWidth };
    setIsResizing(true);
    e.currentTarget.setPointerCapture?.(e.pointerId);
    e.preventDefault();
  };

  const handleResizePointerMove = (e) => {
    if (!isResizing) return;
    const delta = resizeOriginRef.current.startX - e.clientX;
    const maxW = Math.min(720, Math.round(window.innerWidth * 0.65));
    const next = Math.max(320, Math.min(maxW, Math.round(resizeOriginRef.current.startWidth + delta)));
    setNotesWidth(next);
  };

  const handleResizePointerUp = (e) => {
    if (!isResizing) return;
    setIsResizing(false);
    e.currentTarget.releasePointerCapture?.(e.pointerId);
    if (notesWidth) {
      try {
        window.localStorage.setItem('kizuna_notes_drawer_width_v1', String(notesWidth));
      } catch {
        // ignore storage errors
      }
    }
  };

  const handleResetWidth = () => {
    setNotesWidth(null);
    try {
      window.localStorage.removeItem('kizuna_notes_drawer_width_v1');
    } catch {
      // ignore
    }
  };

  const showNotesTab = notesMode !== 'off' || isHost;
  const tabs = [
    { id: 'people', label: 'People', icon: Users },
    { id: 'chat', label: 'Chat', icon: MessageSquare, badge: chat?.unreadCount || 0 },
    ...(showNotesTab ? [{ id: 'minutes', label: 'Notes', icon: FileText }] : []),
  ];
  const activeTabIndex = Math.max(
    0,
    tabs.findIndex((t) => t.id === activeTab)
  );

  return (
    <aside
      aria-label="Meeting side panel"
      style={
        isNotesResizable && notesWidth
          ? { '--kizuna-notes-w': `${notesWidth}px` }
          : undefined
      }
      className={`kizuna-drawer fixed inset-0 z-40 flex h-dvh flex-col bg-[var(--bg)] pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] md:relative md:inset-auto md:z-auto md:h-auto md:shrink-0 md:border-l md:border-[var(--rule)] md:pt-0 md:pb-0 ${
        isNotesResizable && notesWidth
          ? 'md:w-[var(--kizuna-notes-w)]'
          : 'md:w-80 lg:w-96'
      } ${isResizing ? 'select-none' : ''}`}
    >
      {isNotesResizable && (
        <div
          role="separator"
          aria-orientation="vertical"
          aria-label="Resize notes panel"
          title="Drag to resize (double-click to reset)"
          onPointerDown={handleResizePointerDown}
          onPointerMove={handleResizePointerMove}
          onPointerUp={handleResizePointerUp}
          onPointerCancel={handleResizePointerUp}
          onDoubleClick={handleResetWidth}
          className={`hidden md:block absolute inset-y-0 -left-1 z-30 w-2 cursor-col-resize transition-colors ${
            isResizing ? 'bg-[var(--rule-strong)]/50' : 'hover:bg-[var(--rule-strong)]/35'
          }`}
        />
      )}
      <div className="flex items-center justify-between border-b border-[var(--rule)]">
        {/* Desktop: single clean panel title (tabs live in the bottom dock) */}
        <h2 className="hidden px-4 py-3 font-ui text-sm font-medium text-[var(--ink)] md:block">
          {tabs[activeTabIndex]?.label}
        </h2>

        {/* Mobile overlay: tab switcher inside full-screen sheet */}
        <div
          className={`relative grid flex-1 md:hidden ${
            tabs.length === 2 ? 'grid-cols-2' : 'grid-cols-3'
          }`}
        >
          {tabs.map(({ id, label, icon: Icon, badge }) => (
            <button
              key={id}
              type="button"
              onClick={() => onSelectTab(id)}
              className={`flex min-h-[48px] cursor-pointer items-center justify-center gap-1.5 py-3.5 text-sm font-medium transition-colors ${
                activeTab === id
                  ? 'text-[var(--ink)]'
                  : 'text-[var(--ink2)] hover:text-[var(--ink)]'
              }`}
            >
              <Icon className="h-4 w-4" />
              <span>{label}</span>
              {badge > 0 && activeTab !== id && (
                <span className="bg-[var(--red)] px-1 text-[10px] font-bold tabular-nums text-white">
                  {badge > 99 ? '99+' : badge}
                </span>
              )}
            </button>
          ))}
          <span
            aria-hidden="true"
            className="pointer-events-none absolute bottom-0 left-0 h-[2px] bg-[var(--red)] transition-transform duration-200 ease-[var(--ease-out)]"
            style={{
              width: `${100 / tabs.length}%`,
              transform: `translateX(${activeTabIndex * 100}%)`,
            }}
          />
        </div>

        <button
          type="button"
          onClick={onClose}
          className="mr-1.5 flex h-11 w-11 cursor-pointer items-center justify-center text-[var(--ink2)] transition-colors hover:bg-[var(--s1)] hover:text-[var(--ink)] md:mr-2 md:h-8 md:w-8"
          aria-label="Close side panel"
          title="Close panel (Esc)"
        >
          <X className="h-5 w-5 md:h-4 md:w-4" />
        </button>
      </div>

      {activeTab === 'people' && (
        <PeoplePanel
          hostId={hostId}
          isHost={isHost}
          pinnedIdentity={pinnedIdentity}
          onTogglePin={onTogglePin}
          onCopyInviteLink={onCopyInviteLink}
          copiedLink={copiedLink}
          allowScreenShare={allowScreenShare}
          isUpdatingScreenShare={isUpdatingScreenShare}
          accessMode={accessMode}
          isUpdatingAccessMode={isUpdatingAccessMode}
          notesMode={notesMode}
          noteEditors={noteEditors}
          updatingNoteEditorIds={updatingNoteEditorIds}
          pendingJoinRequests={pendingJoinRequests}
          decidingRequestIds={decidingRequestIds}
          hostActionError={hostActionError}
          mutingIds={mutingIds}
          onToggleScreenSharePolicy={onToggleScreenSharePolicy}
          onToggleAccessMode={onToggleAccessMode}
          onToggleNoteEditor={onToggleNoteEditor}
          onDecideJoinRequest={onDecideJoinRequest}
          onMuteParticipant={onMuteParticipant}
          onRequestRemoveParticipant={onRequestRemoveParticipant}
        />
      )}

      {activeTab === 'chat' && (
        <ChatPanel
          chat={chat}
          currentUserId={currentUserId}
          draft={chatDraft}
          onDraftChange={onChatDraftChange}
        />
      )}

      {activeTab === 'minutes' && (
        <div className="flex min-h-0 flex-1 flex-col">
          {isHost && (
            <NotesHostControls
              hostId={hostId}
              notesMode={notesMode}
              isUpdatingNotesMode={isUpdatingNotesMode}
              noteEditors={noteEditors}
              updatingNoteEditorIds={updatingNoteEditorIds}
              hostActionError={hostActionError}
              onUpdateNotesMode={onUpdateNotesMode}
              onToggleNoteEditor={onToggleNoteEditor}
            />
          )}

          {notesMode === 'off' ? (
            <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center">
              <p className="font-ui text-sm font-medium text-[var(--ink)]">
                Notes are turned off
              </p>
              <p className="font-ui text-xs leading-relaxed text-[var(--ink2)]">
                Switch editing to Host or All above to resume. Previous notes stay saved.
              </p>
            </div>
          ) : (
            <Suspense
              fallback={
                <div className="flex flex-1 items-center justify-center">
                  <EnsoLoader size="sm" label="Loading editor..." />
                </div>
              }
            >
              <CollaborativeNotesEditor
                ydoc={notes.ydoc}
                provider={notes.provider}
                canEdit={notes.canEdit}
                isLoaded={notes.isLoaded}
                saveState={notes.saveState}
                collaboratorCount={notes.collaboratorCount}
                cursorUser={notes.cursorUser}
                roomName={roomName}
                registerMarkdownSerializer={notes.registerMarkdownSerializer}
              />
            </Suspense>
          )}
        </div>
      )}
    </aside>
  );
}

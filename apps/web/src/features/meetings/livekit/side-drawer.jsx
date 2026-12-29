import { useEffect, useMemo, useRef, useState } from 'react';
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
  Pin,
  PinOff,
  Send,
  UserX,
  Users,
  VideoOff,
  WifiLow,
  WifiOff,
  X,
} from 'lucide-react';
import { AnimatedCheck } from '@/components/ui/enso-loader';
import {
  getParticipantInitials,
  getParticipantTone,
  resolveParticipantRole,
} from './stage-layout';
import { MAX_CHAT_LENGTH, formatChatTime } from './chat-state';

function ParticipantRow({
  participant,
  hostId,
  isHost,
  isPinned,
  isMuting,
  onTogglePin,
  onMuteParticipant,
  onRequestRemoveParticipant,
}) {
  const { quality } = useConnectionQualityIndicator({ participant });

  const role = resolveParticipantRole(participant.identity, hostId);
  const displayName = participant.name || participant.identity || 'Participant';
  const initials = getParticipantInitials(participant.name, participant.identity);
  const tone = getParticipantTone(participant.identity, participant.name);
  const canModerate = isHost && !participant.isLocal && role !== 'host';

  return (
    <div className="group flex items-center justify-between gap-2 py-2.5">
      <div className="flex min-w-0 items-center gap-2.5">
        <div
          style={{
            backgroundColor: tone.bg,
            color: tone.fg,
            borderColor: 'color-mix(in srgb, currentColor 22%, transparent)',
          }}
          className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border font-display text-xs font-medium tracking-tight"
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
          </div>
          {participant.isScreenShareEnabled && (
            <div className="flex items-center gap-1 text-[10px] font-medium text-[var(--ink2)]">
              <MonitorUp className="h-2.5 w-2.5" />
              <span>Presenting</span>
            </div>
          )}
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-1.5 text-[var(--ink2)]">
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

        <button
          type="button"
          onClick={() => onTogglePin(participant.identity)}
          className={`flex h-9 w-9 cursor-pointer items-center justify-center transition-[opacity,background-color,color] md:h-7 md:w-7 ${
            isPinned
              ? 'bg-[var(--s2)] text-[var(--ink)] opacity-100'
              : 'bg-transparent text-[var(--ink2)] hover:bg-[var(--s1)] hover:text-[var(--ink)] [@media(hover:hover)_and_(pointer:fine)]:opacity-0 [@media(hover:hover)_and_(pointer:fine)]:group-hover:opacity-100 [@media(hover:hover)_and_(pointer:fine)]:focus-visible:opacity-100'
          }`}
          title={isPinned ? 'Unpin from stage' : 'Pin to stage'}
          aria-label={isPinned ? `Unpin ${displayName}` : `Pin ${displayName}`}
        >
          {isPinned ? (
            <PinOff className="h-3.5 w-3.5" />
          ) : (
            <Pin className="h-3.5 w-3.5" />
          )}
        </button>

        {canModerate && (
          <>
            <button
              type="button"
              disabled={!participant.isMicrophoneEnabled || isMuting}
              onClick={() => onMuteParticipant?.(participant)}
              className="flex h-9 w-9 cursor-pointer items-center justify-center bg-transparent text-[var(--ink2)] transition-[opacity,background-color,color] hover:bg-[var(--s1)] hover:text-[var(--ink)] disabled:cursor-not-allowed disabled:opacity-35 md:h-7 md:w-7 [@media(hover:hover)_and_(pointer:fine)]:opacity-0 [@media(hover:hover)_and_(pointer:fine)]:group-hover:opacity-100 [@media(hover:hover)_and_(pointer:fine)]:focus-visible:opacity-100"
              title={
                participant.isMicrophoneEnabled
                  ? `Mute ${displayName}`
                  : `${displayName} is already muted`
              }
              aria-label={`Mute ${displayName}`}
            >
              <MicOff className="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              onClick={() => onRequestRemoveParticipant?.(participant)}
              className="flex h-9 w-9 cursor-pointer items-center justify-center bg-transparent text-[var(--ink2)] transition-[opacity,background-color,color] hover:bg-[var(--s1)] hover:text-[var(--red-text)] md:h-7 md:w-7 [@media(hover:hover)_and_(pointer:fine)]:opacity-0 [@media(hover:hover)_and_(pointer:fine)]:group-hover:opacity-100 [@media(hover:hover)_and_(pointer:fine)]:focus-visible:opacity-100"
              title={`Remove ${displayName}`}
              aria-label={`Remove ${displayName}`}
            >
              <UserX className="h-3.5 w-3.5" />
            </button>
          </>
        )}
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
  pendingJoinRequests = [],
  decidingRequestIds,
  hostActionError = '',
  mutingIds,
  onToggleScreenSharePolicy,
  onToggleAccessMode,
  onDecideJoinRequest,
  onMuteParticipant,
  onRequestRemoveParticipant,
}) {
  const participants = useParticipants();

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
              className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors disabled:opacity-50 ${
                allowScreenShare ? 'bg-[var(--ink)]' : 'bg-[var(--s2)]'
              }`}
            >
              <span
                aria-hidden="true"
                className={`inline-block h-3.5 w-3.5 rounded-full transition-transform ${
                  allowScreenShare
                    ? 'translate-x-[18px] bg-[var(--bg)]'
                    : 'translate-x-[3px] bg-[var(--ink2)]'
                }`}
              />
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
              className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors disabled:opacity-50 ${
                accessMode === 'approval' ? 'bg-[var(--ink)]' : 'bg-[var(--s2)]'
              }`}
            >
              <span
                aria-hidden="true"
                className={`inline-block h-3.5 w-3.5 rounded-full transition-transform ${
                  accessMode === 'approval'
                    ? 'translate-x-[18px] bg-[var(--bg)]'
                    : 'translate-x-[3px] bg-[var(--ink2)]'
                }`}
              />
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
            onTogglePin={onTogglePin}
            onMuteParticipant={onMuteParticipant}
            onRequestRemoveParticipant={onRequestRemoveParticipant}
          />
        ))}
      </div>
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
  pinnedIdentity,
  onTogglePin,
  onCopyInviteLink,
  copiedLink,
  allowScreenShare = true,
  isUpdatingScreenShare = false,
  accessMode = 'open',
  isUpdatingAccessMode = false,
  pendingJoinRequests = [],
  decidingRequestIds,
  hostActionError = '',
  mutingIds,
  onToggleScreenSharePolicy,
  onToggleAccessMode,
  onDecideJoinRequest,
  onMuteParticipant,
  onRequestRemoveParticipant,
  chat,
  chatDraft = '',
  onChatDraftChange,
  minutesText,
  onMinutesChange,
}) {
  const [copiedMinutes, setCopiedMinutes] = useState(false);

  useEffect(() => {
    if (!activeTab || disableEscape) return undefined;
    const handleKeyDown = (e) => {
      if (e.key === 'Escape' && !e.isComposing) onClose();
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [activeTab, disableEscape, onClose]);

  if (!activeTab) return null;

  const tabs = [
    { id: 'people', label: 'People', icon: Users },
    { id: 'chat', label: 'Chat', icon: MessageSquare, badge: chat?.unreadCount || 0 },
    { id: 'minutes', label: 'Notes', icon: FileText },
  ];
  const activeTabIndex = Math.max(
    0,
    tabs.findIndex((t) => t.id === activeTab)
  );

  return (
    <aside
      aria-label="Meeting side panel"
      className="kizuna-drawer fixed inset-0 z-40 flex h-dvh flex-col bg-[var(--bg)] pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)] md:static md:inset-auto md:z-auto md:h-auto md:w-80 md:shrink-0 md:border-l md:border-[var(--rule)] md:pt-0 md:pb-0 lg:w-96"
    >
      <div className="flex items-center justify-between border-b border-[var(--rule)]">
        {/* Desktop: single clean panel title (tabs live in the bottom dock) */}
        <h2 className="hidden px-4 py-3 font-ui text-sm font-medium text-[var(--ink)] md:block">
          {tabs[activeTabIndex]?.label}
        </h2>

        {/* Mobile overlay: tab switcher inside full-screen sheet */}
        <div className="relative grid flex-1 grid-cols-3 md:hidden">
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
            className="pointer-events-none absolute bottom-0 left-0 h-[2px] w-1/3 bg-[var(--red)] transition-transform duration-200 ease-[var(--ease-out)]"
            style={{ transform: `translateX(${activeTabIndex * 100}%)` }}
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
          pendingJoinRequests={pendingJoinRequests}
          decidingRequestIds={decidingRequestIds}
          hostActionError={hostActionError}
          mutingIds={mutingIds}
          onToggleScreenSharePolicy={onToggleScreenSharePolicy}
          onToggleAccessMode={onToggleAccessMode}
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
        <div className="flex flex-1 flex-col overflow-hidden p-4">
          <div className="mb-2 flex items-center justify-between pb-1">
            <span className="text-xs font-medium text-[var(--ink2)]">Notes</span>
            <button
              type="button"
              onClick={() => {
                navigator.clipboard?.writeText(minutesText).catch(() => {});
                setCopiedMinutes(true);
                window.setTimeout(() => setCopiedMinutes(false), 2000);
              }}
              className="flex cursor-pointer items-center gap-1 bg-[var(--s1)] px-2.5 py-1 text-xs font-medium text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
            >
              {copiedMinutes ? (
                <AnimatedCheck className="h-3 w-3 text-[var(--ok)]" />
              ) : (
                <Copy className="h-3 w-3 text-[var(--ink2)]" />
              )}
              <span>{copiedMinutes ? 'Copied' : 'Copy'}</span>
            </button>
          </div>
          <textarea
            value={minutesText}
            onChange={(e) => onMinutesChange(e.target.value)}
            className="w-full flex-1 resize-none border border-transparent bg-[var(--s1)] p-3 font-ui text-base leading-relaxed text-[var(--ink)] placeholder:text-[var(--ink2)] transition-colors focus:border-[var(--rule-strong)] focus:outline-none md:text-xs"
            placeholder="Write meeting notes"
          />
        </div>
      )}
    </aside>
  );
}

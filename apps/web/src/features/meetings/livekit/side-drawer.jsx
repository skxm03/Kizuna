import { useEffect, useMemo, useRef, useState } from 'react';
import {
  useConnectionQualityIndicator,
  useIsSpeaking,
  useParticipants,
} from '@livekit/components-react';
import { ConnectionQuality } from 'livekit-client';
import {
  ArrowDown,
  Copy,
  FileText,
  Link2,
  MessageSquare,
  Mic,
  MicOff,
  MonitorUp,
  Pin,
  PinOff,
  Send,
  UserX,
  Users,
  Video,
  VideoOff,
  Wifi,
  WifiLow,
  WifiOff,
  X,
} from 'lucide-react';
import { AnimatedCheck } from '@/components/ui/enso-loader';
import { resolveParticipantRole } from './stage-layout';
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
  const isSpeaking = useIsSpeaking(participant);
  const { quality } = useConnectionQualityIndicator({ participant });

  const role = resolveParticipantRole(participant.identity, hostId);
  const displayName = participant.name || participant.identity || 'Participant';
  const initial = displayName.trim().charAt(0).toUpperCase() || 'P';
  const canModerate = isHost && !participant.isLocal && role !== 'host';

  return (
    <div className="flex items-center justify-between gap-2 border-b border-[var(--rule)] py-2.5 last:border-b-0">
      <div className="flex min-w-0 items-center gap-2.5">
        <div
          className={`flex h-8 w-8 shrink-0 items-center justify-center border font-ui text-xs font-bold ${
            isSpeaking
              ? 'border-[var(--red)] bg-[var(--red)] text-white'
              : 'border-[var(--rule)] bg-[var(--s1)] text-[var(--ink)]'
          }`}
        >
          {initial}
        </div>
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <span className="truncate text-xs font-semibold text-[var(--ink)]">
              {displayName}
              {participant.isLocal ? ' (You)' : ''}
            </span>
            {role === 'host' && (
              <span className="shrink-0 text-xs text-[var(--red-text)]">
                Host
              </span>
            )}
          </div>
          {(isSpeaking || participant.isScreenShareEnabled) && (
            <div className="flex items-center gap-2">
              {participant.isScreenShareEnabled && (
                <span className="inline-flex items-center gap-1 text-[10px] font-medium text-[var(--red-text)]">
                  <MonitorUp className="h-2.5 w-2.5" />
                  <span>Presenting</span>
                </span>
              )}
              {isSpeaking && (
                <span className="text-[10px] font-medium text-[var(--red-text)]">
                  Speaking
                </span>
              )}
            </div>
          )}
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-2 text-[var(--ink2)]">
        {quality === ConnectionQuality.Lost ? (
          <WifiOff className="h-3.5 w-3.5 text-[var(--err)]" title="Connection lost" />
        ) : quality === ConnectionQuality.Poor ? (
          <WifiLow className="h-3.5 w-3.5 text-[var(--warn)]" title="Weak connection" />
        ) : quality === ConnectionQuality.Excellent ||
          quality === ConnectionQuality.Good ? (
          <Wifi className="h-3.5 w-3.5 text-[var(--ok)]" title="Good connection" />
        ) : null}

        {participant.isMicrophoneEnabled ? (
          <Mic className="h-3.5 w-3.5 text-[var(--ink)]" aria-label="Mic on" />
        ) : (
          <MicOff className="h-3.5 w-3.5 text-[var(--red)]" aria-label="Mic muted" />
        )}

        {participant.isCameraEnabled ? (
          <Video className="h-3.5 w-3.5 text-[var(--ink)]" aria-label="Camera on" />
        ) : (
          <VideoOff className="h-3.5 w-3.5 text-[var(--ink2)]" aria-label="Camera off" />
        )}

        <button
          type="button"
          onClick={() => onTogglePin(participant.identity)}
          className={`flex h-10 w-10 cursor-pointer items-center justify-center border transition-colors md:h-7 md:w-7 ${
            isPinned
              ? 'border-[var(--red)] bg-[var(--red)] text-white'
              : 'border-[var(--rule)] bg-[var(--bg)] text-[var(--ink2)] hover:border-[var(--rule-strong)] hover:text-[var(--ink)]'
          }`}
          title={isPinned ? 'Unpin from stage' : 'Pin to stage'}
          aria-label={isPinned ? `Unpin ${displayName}` : `Pin ${displayName}`}
        >
          {isPinned ? (
            <PinOff className="h-4 w-4 md:h-3 md:w-3" />
          ) : (
            <Pin className="h-4 w-4 md:h-3 md:w-3" />
          )}
        </button>

        {canModerate && (
          <>
            <button
              type="button"
              disabled={!participant.isMicrophoneEnabled || isMuting}
              onClick={() => onMuteParticipant?.(participant)}
              className="flex h-10 w-10 cursor-pointer items-center justify-center border border-[var(--rule)] bg-[var(--bg)] text-[var(--ink2)] transition-colors hover:border-[var(--rule-strong)] hover:text-[var(--ink)] disabled:cursor-not-allowed disabled:opacity-40 md:h-7 md:w-7"
              title={
                participant.isMicrophoneEnabled
                  ? `Mute ${displayName}`
                  : `${displayName} is already muted`
              }
              aria-label={`Mute ${displayName}`}
            >
              <MicOff className="h-4 w-4 md:h-3 md:w-3" />
            </button>

            <button
              type="button"
              onClick={() => onRequestRemoveParticipant?.(participant)}
              className="flex h-10 w-10 cursor-pointer items-center justify-center border border-[var(--rule)] bg-[var(--bg)] text-[var(--ink2)] transition-colors hover:border-[var(--red)] hover:text-[var(--red)] md:h-7 md:w-7"
              title={`Remove ${displayName}`}
              aria-label={`Remove ${displayName}`}
            >
              <UserX className="h-4 w-4 md:h-3 md:w-3" />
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
  hostActionError = '',
  mutingIds,
  onToggleScreenSharePolicy,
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
    <div className="flex flex-1 flex-col overflow-hidden p-4">
      <button
        type="button"
        onClick={onCopyInviteLink}
        className="mb-3 flex w-full cursor-pointer items-center justify-between border border-[var(--rule-strong)] bg-[var(--s1)] px-3 py-2 text-xs font-medium text-[var(--ink)] transition-colors hover:bg-[var(--s2)]"
      >
        <span className="flex items-center gap-2">
          <Link2 className="h-3.5 w-3.5 text-[var(--red)]" />
          <span>{copiedLink ? 'Invite link copied' : 'Copy invite link'}</span>
        </span>
        {copiedLink ? (
          <AnimatedCheck className="h-3.5 w-3.5 text-[var(--ok)]" />
        ) : (
          <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
        )}
      </button>

      {isHost && (
        <div className="mb-3 border border-[var(--rule)] bg-[var(--s1)] p-3">
          <div className="flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-xs font-semibold text-[var(--ink)]">
                Allow screen sharing
              </div>
              <div className="mt-0.5 text-[11px] text-[var(--ink2)]">
                {allowScreenShare
                  ? 'Attendees can share their screen'
                  : 'Only you can share your screen'}
              </div>
            </div>
            <button
              type="button"
              role="switch"
              aria-checked={allowScreenShare}
              aria-label="Allow attendees to share screen"
              disabled={isUpdatingScreenShare}
              onClick={() => onToggleScreenSharePolicy?.(!allowScreenShare)}
              className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center border transition-colors disabled:opacity-50 ${
                allowScreenShare
                  ? 'border-[var(--red)] bg-[var(--red)]'
                  : 'border-[var(--rule-strong)] bg-[var(--bg)]'
              }`}
            >
              <span
                aria-hidden="true"
                className={`inline-block h-4 w-4 transition-transform ${
                  allowScreenShare
                    ? 'translate-x-5.5 bg-white'
                    : 'translate-x-0.5 bg-[var(--ink2)]'
                }`}
              />
            </button>
          </div>
          {hostActionError && (
            <div className="mt-2 border-t border-[var(--rule)] pt-2 text-[11px] text-[var(--err)]">
              {hostActionError}
            </div>
          )}
        </div>
      )}

      <div className="mb-2 flex items-center justify-between pb-1">
        <span className="text-xs font-medium text-[var(--ink2)]">
          Participants ({sorted.length})
        </span>
      </div>

      <div className="flex-1 overflow-y-auto pr-1">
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
        <div className="flex gap-2">
          <input
            type="text"
            value={draft}
            maxLength={MAX_CHAT_LENGTH}
            onChange={(e) => onDraftChange(e.target.value)}
            placeholder={
              chat.status === 'connected' ? 'Send a message...' : 'Connecting...'
            }
            disabled={chat.status !== 'connected'}
            className="h-11 flex-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 font-ui text-base text-[var(--ink)] placeholder:text-[var(--ink2)] disabled:opacity-50 md:h-10 md:text-xs"
          />
          <button
            type="submit"
            disabled={chat.status !== 'connected' || !draft.trim()}
            className="flex h-11 w-11 cursor-pointer items-center justify-center bg-[var(--red)] text-white hover:bg-[var(--red-hover)] disabled:cursor-not-allowed disabled:opacity-50 md:h-10 md:w-10"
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
  hostActionError = '',
  mutingIds,
  onToggleScreenSharePolicy,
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
        <div className="relative grid flex-1 grid-cols-3">
          {tabs.map(({ id, label, icon: Icon, badge }) => (
            <button
              key={id}
              type="button"
              onClick={() => onSelectTab(id)}
              className={`flex min-h-[48px] cursor-pointer items-center justify-center gap-1.5 py-3.5 text-sm font-medium transition-colors md:min-h-0 md:text-xs ${
                activeTab === id
                  ? 'text-[var(--ink)]'
                  : 'text-[var(--ink2)] hover:text-[var(--ink)]'
              }`}
            >
              <Icon className="h-4 w-4 md:h-3.5 md:w-3.5" />
              <span>{label}</span>
              {badge > 0 && activeTab !== id && (
                <span className="bg-[var(--red)] px-1 text-[10px] font-bold tabular-nums text-white">
                  {badge > 99 ? '99+' : badge}
                </span>
              )}
            </button>
          ))}
          {/* Sliding 2px scarlet ink tab indicator */}
          <span
            aria-hidden="true"
            className="pointer-events-none absolute bottom-0 left-0 h-[2px] w-1/3 bg-[var(--red)] transition-transform duration-200 ease-[var(--ease-out)]"
            style={{ transform: `translateX(${activeTabIndex * 100}%)` }}
          />
        </div>
        <button
          type="button"
          onClick={onClose}
          className="mr-1.5 flex h-11 w-11 cursor-pointer items-center justify-center border border-transparent text-[var(--ink2)] hover:border-[var(--rule)] hover:text-[var(--ink)] md:mr-2 md:h-8 md:w-8"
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
          hostActionError={hostActionError}
          mutingIds={mutingIds}
          onToggleScreenSharePolicy={onToggleScreenSharePolicy}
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
              className="flex cursor-pointer items-center gap-1 border border-[var(--rule)] bg-[var(--s1)] px-2.5 py-1 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]"
            >
              {copiedMinutes ? (
                <AnimatedCheck className="h-3 w-3 text-[var(--ok)]" />
              ) : (
                <Copy className="h-3 w-3" />
              )}
              <span>{copiedMinutes ? 'Copied' : 'Copy'}</span>
            </button>
          </div>
          <textarea
            value={minutesText}
            onChange={(e) => onMinutesChange(e.target.value)}
            className="w-full flex-1 resize-none border border-[var(--rule)] bg-[var(--bg)] p-3 font-mono text-base leading-relaxed text-[var(--ink)] md:text-xs"
            placeholder="Write meeting notes..."
          />
        </div>
      )}
    </aside>
  );
}

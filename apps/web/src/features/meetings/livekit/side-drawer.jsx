import { useEffect, useMemo, useState } from 'react';
import {
  useConnectionQualityIndicator,
  useIsSpeaking,
  useParticipants,
} from '@livekit/components-react';
import { ConnectionQuality } from 'livekit-client';
import {
  Check,
  Copy,
  FileText,
  Link2,
  MessageSquare,
  Mic,
  MicOff,
  Pin,
  PinOff,
  Send,
  Users,
  Video,
  VideoOff,
  Wifi,
  WifiLow,
  WifiOff,
  X,
} from 'lucide-react';
import { resolveParticipantRole } from './stage-layout';

function ParticipantRow({ participant, hostId, isPinned, onTogglePin }) {
  const isSpeaking = useIsSpeaking(participant);
  const { quality } = useConnectionQualityIndicator({ participant });

  const role = resolveParticipantRole(participant.identity, hostId);
  const displayName = participant.name || participant.identity || 'Participant';
  const initial = displayName.trim().charAt(0).toUpperCase() || 'P';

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
              <span className="shrink-0 bg-[var(--red)] px-1.5 py-0.5 text-[9px] font-bold tracking-[0.14em] uppercase text-white">
                Host
              </span>
            )}
            {role === 'guest' && (
              <span className="shrink-0 bg-[var(--s2)] px-1.5 py-0.5 text-[9px] font-semibold tracking-[0.14em] uppercase text-[var(--ink2)]">
                Guest
              </span>
            )}
          </div>
          {isSpeaking && (
            <span className="text-[10px] font-medium text-[var(--red-text)]">
              Speaking
            </span>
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
          className={`flex h-7 w-7 cursor-pointer items-center justify-center border transition-colors ${
            isPinned
              ? 'border-[var(--red)] bg-[var(--red)] text-white'
              : 'border-[var(--rule)] bg-[var(--bg)] text-[var(--ink2)] hover:border-[var(--rule-strong)] hover:text-[var(--ink)]'
          }`}
          title={isPinned ? 'Unpin from stage' : 'Pin to stage'}
          aria-label={isPinned ? `Unpin ${displayName}` : `Pin ${displayName}`}
        >
          {isPinned ? <PinOff className="h-3 w-3" /> : <Pin className="h-3 w-3" />}
        </button>
      </div>
    </div>
  );
}

function PeoplePanel({ hostId, pinnedIdentity, onTogglePin, onCopyInviteLink, copiedLink }) {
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
          <Check className="h-3.5 w-3.5 text-[var(--ok)]" />
        ) : (
          <Copy className="h-3.5 w-3.5 text-[var(--ink2)]" />
        )}
      </button>

      <div className="mb-2 flex items-center justify-between border-b border-[var(--rule)] pb-2">
        <span className="lbl text-[10px] text-[var(--ink2)]">
          In Meeting ({sorted.length})
        </span>
      </div>

      <div className="flex-1 overflow-y-auto pr-1">
        {sorted.map((participant) => (
          <ParticipantRow
            key={participant.identity}
            participant={participant}
            hostId={hostId}
            isPinned={pinnedIdentity === participant.identity}
            onTogglePin={onTogglePin}
          />
        ))}
      </div>
    </div>
  );
}

/**
 * Collapsible right drawer housing People (live LiveKit roster), Chat, and Minutes.
 * Docks as a column on desktop and renders as an overlay sheet on mobile viewports.
 */
export function SideDrawer({
  activeTab,
  onSelectTab,
  onClose,
  hostId,
  pinnedIdentity,
  onTogglePin,
  onCopyInviteLink,
  copiedLink,
  messages,
  newMessage,
  onNewMessageChange,
  onSendMessage,
  minutesText,
  onMinutesChange,
}) {
  const [copiedMinutes, setCopiedMinutes] = useState(false);

  useEffect(() => {
    if (!activeTab) return undefined;
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [activeTab, onClose]);

  if (!activeTab) return null;

  const tabs = [
    { id: 'people', label: 'People', icon: Users },
    { id: 'chat', label: 'Chat', icon: MessageSquare },
    { id: 'minutes', label: 'Minutes', icon: FileText },
  ];

  return (
    <aside
      aria-label="Meeting side panel"
      className="fixed inset-0 z-40 flex flex-col bg-[var(--bg)] md:static md:inset-auto md:z-auto md:w-80 md:shrink-0 md:border-l md:border-[var(--rule)] lg:w-96"
    >
      <div className="flex items-center justify-between border-b border-[var(--rule)]">
        <div className="grid flex-1 grid-cols-3">
          {tabs.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              type="button"
              onClick={() => onSelectTab(id)}
              className={`flex cursor-pointer items-center justify-center gap-1.5 border-b-2 py-3.5 text-[11px] font-bold tracking-[0.14em] uppercase transition-colors ${
                activeTab === id
                  ? 'border-[var(--red)] text-[var(--ink)]'
                  : 'border-transparent text-[var(--ink2)] hover:text-[var(--ink)]'
              }`}
            >
              <Icon className="h-3.5 w-3.5" />
              <span>{label}</span>
            </button>
          ))}
        </div>
        <button
          type="button"
          onClick={onClose}
          className="mr-2 flex h-8 w-8 cursor-pointer items-center justify-center border border-transparent text-[var(--ink2)] hover:border-[var(--rule)] hover:text-[var(--ink)]"
          aria-label="Close side panel"
          title="Close panel (Esc)"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {activeTab === 'people' && (
        <PeoplePanel
          hostId={hostId}
          pinnedIdentity={pinnedIdentity}
          onTogglePin={onTogglePin}
          onCopyInviteLink={onCopyInviteLink}
          copiedLink={copiedLink}
        />
      )}

      {activeTab === 'chat' && (
        <div className="flex flex-1 flex-col justify-between overflow-hidden p-4">
          <div className="flex-1 space-y-3 overflow-y-auto pr-1">
            {messages.map((m) => (
              <div
                key={m.id}
                className={`text-xs leading-relaxed ${
                  m.isSystem
                    ? 'border-l-2 border-[var(--red)] bg-[var(--s1)] p-3 text-[var(--ink2)]'
                    : ''
                }`}
              >
                {!m.isSystem && (
                  <div className="mb-1 flex items-baseline justify-between">
                    <span className="font-semibold text-[var(--ink)]">{m.sender}</span>
                    <span className="font-mono text-[10px] text-[var(--ink2)]">
                      {m.time}
                    </span>
                  </div>
                )}
                <p className="text-[var(--ink)]">{m.text}</p>
              </div>
            ))}
          </div>

          <form onSubmit={onSendMessage} className="mt-3 flex gap-2">
            <input
              type="text"
              value={newMessage}
              onChange={(e) => onNewMessageChange(e.target.value)}
              placeholder="Broadcast message..."
              className="h-10 flex-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 font-ui text-xs text-[var(--ink)]"
            />
            <button
              type="submit"
              className="flex h-10 w-10 cursor-pointer items-center justify-center bg-[var(--red)] text-white hover:bg-[var(--red-hover)]"
              aria-label="Send message"
            >
              <Send className="h-3.5 w-3.5" />
            </button>
          </form>
        </div>
      )}

      {activeTab === 'minutes' && (
        <div className="flex flex-1 flex-col overflow-hidden p-4">
          <div className="mb-2 flex items-center justify-between border-b border-[var(--rule)] pb-2">
            <span className="lbl text-[10px] text-[var(--ink2)]">
              Live MoM Scratchpad
            </span>
            <button
              type="button"
              onClick={() => {
                navigator.clipboard?.writeText(minutesText).catch(() => {});
                setCopiedMinutes(true);
                window.setTimeout(() => setCopiedMinutes(false), 2000);
              }}
              className="flex cursor-pointer items-center gap-1 border border-[var(--rule)] bg-[var(--s1)] px-2.5 py-1 text-[10px] font-medium text-[var(--ink)] hover:border-[var(--rule-strong)]"
            >
              {copiedMinutes ? (
                <Check className="h-3 w-3 text-[var(--ok)]" />
              ) : (
                <Copy className="h-3 w-3" />
              )}
              <span>{copiedMinutes ? 'Copied' : 'Copy'}</span>
            </button>
          </div>
          <textarea
            value={minutesText}
            onChange={(e) => onMinutesChange(e.target.value)}
            className="w-full flex-1 resize-none border border-[var(--rule)] bg-[var(--bg)] p-3 font-mono text-xs leading-relaxed text-[var(--ink)]"
            placeholder="Draft meeting minutes in Markdown format..."
          />
        </div>
      )}
    </aside>
  );
}

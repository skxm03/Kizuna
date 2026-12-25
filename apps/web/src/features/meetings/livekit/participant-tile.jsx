import {
  VideoTrack,
  isTrackReference,
  useConnectionQualityIndicator,
  useIsSpeaking,
  useTrackMutedIndicator,
} from '@livekit/components-react';
import { ConnectionQuality, Track } from 'livekit-client';
import { MicOff, Pin, PinOff, WifiLow, WifiOff } from 'lucide-react';
import { resolveParticipantRole } from './stage-layout';

export function ParticipantTile({
  trackRef,
  hostId,
  isPinned = false,
  onTogglePin,
  compact = false,
}) {
  const { participant } = trackRef;
  const isSpeaking = useIsSpeaking(participant);
  const { quality } = useConnectionQualityIndicator({ participant });
  const { isMuted: isMicMuted } = useTrackMutedIndicator({
    participant,
    source: Track.Source.Microphone,
  });

  const hasVideo = isTrackReference(trackRef) && !trackRef.publication.isMuted;
  const role = resolveParticipantRole(participant.identity, hostId);
  const displayName = participant.name || participant.identity || 'Participant';
  const initial = displayName.trim().charAt(0).toUpperCase() || 'P';

  const isPoorSignal =
    quality === ConnectionQuality.Poor || quality === ConnectionQuality.Lost;

  return (
    <div
      className={`group relative h-full w-full overflow-hidden bg-[var(--s1)] transition-colors ${
        isSpeaking
          ? 'border-2 border-[var(--red)]'
          : 'border border-[var(--rule)]'
      }`}
    >
      {hasVideo ? (
        <VideoTrack
          trackRef={trackRef}
          className={`h-full w-full object-cover ${
            participant.isLocal ? 'scale-x-[-1]' : ''
          }`}
        />
      ) : (
        <div className="flex h-full w-full flex-col items-center justify-center gap-2 text-[var(--ink2)]">
          <div
            className={`flex items-center justify-center border border-[var(--rule)] bg-[var(--s2)] font-ui font-bold text-[var(--ink)] ${
              compact ? 'h-10 w-10 text-base' : 'h-16 w-16 text-2xl'
            }`}
          >
            {initial}
          </div>
          {!compact && (
            <span className="lbl text-[10px] text-[var(--ink2)]">Camera Off</span>
          )}
        </div>
      )}

      {/* Top-right controls: Signal warning + Pin / Unpin */}
      <div className="absolute top-2 right-2 flex items-center gap-1.5">
        {isPoorSignal && (
          <span
            className="flex items-center gap-1 border border-[var(--rule)] bg-[var(--bg)]/90 px-2 py-1 text-[10px] font-medium text-[var(--warn)]"
            title={
              quality === ConnectionQuality.Lost
                ? 'Connection lost'
                : 'Poor connection quality'
            }
          >
            {quality === ConnectionQuality.Lost ? (
              <WifiOff className="h-3 w-3 text-[var(--err)]" />
            ) : (
              <WifiLow className="h-3 w-3 text-[var(--warn)]" />
            )}
            {!compact && (
              <span>{quality === ConnectionQuality.Lost ? 'Lost' : 'Weak'}</span>
            )}
          </span>
        )}

        {onTogglePin && (
          <button
            type="button"
            onClick={() => onTogglePin(participant.identity)}
            className={`flex h-7 w-7 cursor-pointer items-center justify-center border border-[var(--rule-strong)] transition-opacity ${
              isPinned
                ? 'bg-[var(--red)] text-white opacity-100'
                : 'bg-[var(--bg)]/90 text-[var(--ink)] opacity-0 group-hover:opacity-100 focus-visible:opacity-100'
            }`}
            title={isPinned ? 'Unpin participant' : 'Pin participant to stage'}
            aria-label={
              isPinned ? `Unpin ${displayName}` : `Pin ${displayName} to stage`
            }
          >
            {isPinned ? (
              <PinOff className="h-3.5 w-3.5" />
            ) : (
              <Pin className="h-3.5 w-3.5" />
            )}
          </button>
        )}
      </div>

      {/* Bottom-left identity & mute badge */}
      <div className="absolute bottom-2 left-2 flex max-w-[calc(100%-1rem)] items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)]/90 px-2 py-1 font-ui text-[11px] font-medium text-[var(--ink)]">
        <span className="truncate">
          {displayName}
          {participant.isLocal ? ' (You)' : ''}
        </span>

        {role === 'host' && (
          <span className="shrink-0 bg-[var(--red)] px-1.5 py-0.5 text-[9px] font-bold tracking-[0.14em] uppercase text-white">
            Host
          </span>
        )}

        {role === 'guest' && !compact && (
          <span className="shrink-0 bg-[var(--s2)] px-1.5 py-0.5 text-[9px] font-semibold tracking-[0.14em] uppercase text-[var(--ink2)]">
            Guest
          </span>
        )}

        {isMicMuted && (
          <MicOff
            className="h-3 w-3 shrink-0 text-[var(--red)]"
            aria-label="Microphone muted"
          />
        )}
      </div>
    </div>
  );
}

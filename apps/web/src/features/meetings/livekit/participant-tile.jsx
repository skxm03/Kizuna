import { useEffect, useState } from 'react';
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

const LOCAL_RMS_THRESHOLD = 0.02;
const LOCAL_HOLD_MS = 250;

function useLocalSpeaking(mediaStreamTrack) {
  const [speaking, setSpeaking] = useState(false);

  useEffect(() => {
    if (!mediaStreamTrack || mediaStreamTrack.readyState !== 'live') {
      setSpeaking(false);
      return undefined;
    }

    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx) return undefined;

    let ctx;
    let source;
    let timerId;
    let lastActiveAt = 0;

    try {
      ctx = new AudioCtx();
      if (ctx.state === 'suspended') {
        ctx.resume().catch(() => {});
      }
      source = ctx.createMediaStreamSource(new MediaStream([mediaStreamTrack]));
      const analyser = ctx.createAnalyser();
      analyser.fftSize = 256;
      source.connect(analyser);

      const data = new Uint8Array(analyser.fftSize);
      timerId = window.setInterval(() => {
        analyser.getByteTimeDomainData(data);
        let sumSq = 0;
        for (let i = 0; i < data.length; i += 1) {
          const v = (data[i] - 128) / 128;
          sumSq += v * v;
        }
        const rms = Math.sqrt(sumSq / data.length);
        const now = performance.now();
        if (rms >= LOCAL_RMS_THRESHOLD) {
          lastActiveAt = now;
          setSpeaking(true);
        } else if (now - lastActiveAt > LOCAL_HOLD_MS) {
          setSpeaking(false);
        }
      }, 40);
    } catch {
      setSpeaking(false);
    }

    return () => {
      if (timerId) window.clearInterval(timerId);
      try {
        source?.disconnect();
      } catch {
        // ignore disconnect errors during teardown
      }
      ctx?.close().catch(() => {});
      setSpeaking(false);
    };
  }, [mediaStreamTrack]);

  return speaking;
}

export function ParticipantTile({
  trackRef,
  hostId,
  isPinned = false,
  onTogglePin,
  compact = false,
}) {
  const { participant } = trackRef;
  const serverSpeaking = useIsSpeaking(participant);
  const { quality } = useConnectionQualityIndicator({ participant });
  const { isMuted: isMicMuted } = useTrackMutedIndicator({
    participant,
    source: Track.Source.Microphone,
  });

  const localMicTrack =
    participant.isLocal && !isMicMuted
      ? participant.getTrackPublication(Track.Source.Microphone)?.track?.mediaStreamTrack || null
      : null;
  const localSpeaking = useLocalSpeaking(localMicTrack);
  const isSpeaking = participant.isLocal
    ? !isMicMuted && (localSpeaking || serverSpeaking)
    : serverSpeaking;

  const hasVideo = isTrackReference(trackRef) && !trackRef.publication.isMuted;
  const role = resolveParticipantRole(participant.identity, hostId);
  const displayName = participant.name || participant.identity || 'Participant';
  const initial = displayName.trim().charAt(0).toUpperCase() || 'P';

  const isPoorSignal =
    quality === ConnectionQuality.Poor || quality === ConnectionQuality.Lost;

  return (
    <div className="group relative h-full w-full overflow-hidden bg-[var(--s1)]">
      {hasVideo ? (
        <VideoTrack
          trackRef={trackRef}
          className={`h-full w-full object-cover ${
            participant.isLocal ? 'scale-x-[-1]' : ''
          }`}
        />
      ) : (
        <div className="flex h-full w-full items-center justify-center text-[var(--ink2)]">
          <div
            className={`flex items-center justify-center rounded-full border border-[var(--rule)] bg-[var(--s2)]/70 font-display font-medium text-[var(--ink)] ${
              compact ? 'h-11 w-11 text-lg' : 'h-20 w-20 text-3xl'
            }`}
          >
            {initial}
          </div>
        </div>
      )}

      {/* Active-speaker frame rendered above VideoTrack so the border is never occluded by video */}
      <div
        aria-hidden="true"
        className={`pointer-events-none absolute inset-0 z-10 border-2 border-[var(--red)] transition-opacity ${
          isSpeaking ? 'opacity-100 duration-75' : 'opacity-0 duration-200'
        }`}
      />

      {/* Top-right controls: Signal warning + Pin / Unpin */}
      <div className="absolute top-3 right-3 flex items-center gap-1.5">
        {isPoorSignal && (
          <span
            className="flex items-center gap-1 bg-[var(--bg)]/80 px-2 py-1 text-[10px] font-medium text-[var(--warn)]"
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
            className={`hidden h-8 w-8 cursor-pointer items-center justify-center transition-[opacity,background-color,color] [@media(hover:hover)_and_(pointer:fine)]:flex ${
              isPinned
                ? 'bg-[var(--ink)] text-[var(--bg)] opacity-100'
                : 'bg-[var(--bg)]/75 text-[var(--ink2)] opacity-0 hover:bg-[var(--bg)] hover:text-[var(--ink)] group-hover:opacity-100 focus-visible:opacity-100'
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

      {/* Bottom-left identity & mute status */}
      <div className="absolute bottom-3 left-3 flex max-w-[calc(100%-1.5rem)] items-center gap-1.5 bg-[var(--bg)]/75 px-2.5 py-1 font-ui text-xs font-medium text-[var(--ink)]">
        <span className="truncate">
          {displayName}
          {participant.isLocal ? ' (You)' : ''}
        </span>

        {role === 'host' && (
          <span className="shrink-0 text-[var(--red-text)]">Host</span>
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

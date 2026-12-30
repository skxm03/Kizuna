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
import {
  getParticipantTone,
  resolveParticipantRole,
} from './stage-layout';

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
  const displayName =
    participant.name ||
    participant.identity ||
    (participant.isLocal ? 'You' : 'Participant');
  const tone = getParticipantTone(participant.identity, participant.name);

  const isPoorSignal =
    quality === ConnectionQuality.Poor || quality === ConnectionQuality.Lost;

  const cameraOffSurface =
    !hasVideo && tone
      ? {
          backgroundColor: isSpeaking
            ? `color-mix(in srgb, ${tone.bg} 55%, var(--s2))`
            : `color-mix(in srgb, ${tone.bg} 40%, var(--s1))`,
        }
      : undefined;

  return (
    <div
      style={cameraOffSurface}
      className="group relative h-full w-full overflow-hidden bg-[var(--s1)] transition-colors duration-150"
    >
      {hasVideo ? (
        <VideoTrack
          trackRef={trackRef}
          className={`h-full w-full object-cover ${
            participant.isLocal ? 'scale-x-[-1]' : ''
          }`}
        />
      ) : (
        <div
          className={`flex h-full w-full flex-col items-center justify-center text-center ${
            compact ? 'px-3 py-2' : 'px-6 py-4'
          }`}
        >
          {compact ? (
            <>
              <p className="line-clamp-2 max-w-full font-ui text-xs font-semibold leading-snug text-[var(--ink)]">
                {displayName}
                {participant.isLocal ? ' (You)' : ''}
              </p>
              {(role === 'host' || isMicMuted) && (
                <div className="mt-1.5 flex items-center justify-center gap-1.5">
                  {role === 'host' && (
                    <span className="text-[11px] font-medium text-[var(--red-text)]">
                      Host
                    </span>
                  )}
                  {isMicMuted && (
                    <span className="inline-flex items-center gap-1 bg-[var(--bg)]/60 px-2 py-0.5 text-[11px] text-[var(--ink2)]">
                      <MicOff
                        className="h-2.5 w-2.5 text-[var(--red)]"
                        aria-hidden="true"
                      />
                      <span>Muted</span>
                    </span>
                  )}
                </div>
              )}
            </>
          ) : (
            <>
              <p className="line-clamp-2 max-w-full font-display text-xl font-medium tracking-tight text-[var(--ink)] md:text-2xl">
                {displayName}
              </p>
              {(participant.isLocal || role === 'host') && (
                <div className="mt-1 flex items-center justify-center gap-2 text-xs text-[var(--ink2)]">
                  {participant.isLocal && <span>You</span>}
                  {role === 'host' && (
                    <span className="font-medium text-[var(--red-text)]">
                      Host
                    </span>
                  )}
                </div>
              )}
              {isMicMuted && (
                <span className="mt-2.5 inline-flex items-center gap-1.5 bg-[var(--bg)]/60 px-2.5 py-0.5 text-xs text-[var(--ink2)]">
                  <MicOff
                    className="h-3 w-3 text-[var(--red)]"
                    aria-hidden="true"
                  />
                  <span>Muted</span>
                </span>
              )}
            </>
          )}
        </div>
      )}

      {/* Active-speaker frame rendered above VideoTrack so the border is never occluded by video */}
      <div
        aria-hidden="true"
        className={`pointer-events-none absolute inset-0 z-10 border-2 border-[var(--red)] transition-opacity ease-[var(--ease-out)] motion-reduce:transition-none ${
          isSpeaking ? 'opacity-100 duration-[140ms]' : 'opacity-0 duration-[320ms]'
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

      {/* Bottom-left identity & mute status (only over live video; camera-off tiles use centered nameplate) */}
      {hasVideo && (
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
      )}
    </div>
  );
}

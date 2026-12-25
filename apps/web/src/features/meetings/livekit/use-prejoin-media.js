import { useCallback, useEffect, useRef, useState } from 'react';
import { supportsAudioOutputSelection } from 'livekit-client';

function stopStream(stream) {
  if (!stream) return;
  stream.getTracks().forEach((track) => track.stop());
}

/**
 * Manages pre-join webcam/mic preview, live mic input level metering (Web Audio API),
 * device enumeration, independent device switching/retry, graceful permission-denied
 * fallback, and cancellation-safe track cleanup.
 */
export function usePrejoinMedia({ active }) {
  const [stream, setStream] = useState(null);
  const [micEnabled, setMicEnabled] = useState(true);
  const [camEnabled, setCamEnabled] = useState(true);
  const [audioLevel, setAudioLevel] = useState(0);

  const [audioDevices, setAudioDevices] = useState([]);
  const [videoDevices, setVideoDevices] = useState([]);
  const [audioOutputDevices, setAudioOutputDevices] = useState([]);

  const [audioDeviceId, setAudioDeviceIdState] = useState('');
  const [videoDeviceId, setVideoDeviceIdState] = useState('');
  const [audioOutputId, setAudioOutputIdState] = useState('');

  const [permissionError, setPermissionError] = useState('');
  const [retryCount, setRetryCount] = useState(0);

  const streamRef = useRef(null);
  const activeRef = useRef(active);
  const switchSeqRef = useRef(0);
  const micEnabledRef = useRef(true);
  const camEnabledRef = useRef(true);

  const canSelectAudioOutput = supportsAudioOutputSelection();

  const refreshDevices = useCallback(async () => {
    if (!navigator.mediaDevices?.enumerateDevices) return;
    try {
      const devices = await navigator.mediaDevices.enumerateDevices();
      const mics = devices.filter((d) => d.kind === 'audioinput' && d.deviceId);
      const cams = devices.filter((d) => d.kind === 'videoinput' && d.deviceId);
      const speakers = canSelectAudioOutput
        ? devices.filter((d) => d.kind === 'audiooutput' && d.deviceId)
        : [];

      setAudioDevices(mics);
      setVideoDevices(cams);
      setAudioOutputDevices(speakers);

      setAudioDeviceIdState((prev) => prev || mics[0]?.deviceId || '');
      setVideoDeviceIdState((prev) => prev || cams[0]?.deviceId || '');
      setAudioOutputIdState((prev) => prev || speakers[0]?.deviceId || '');
    } catch {
      // Ignore enumeration errors when mediaDevices is restricted
    }
  }, [canSelectAudioOutput]);

  const stopPreview = useCallback(() => {
    activeRef.current = false;
    switchSeqRef.current += 1;
    stopStream(streamRef.current);
    streamRef.current = null;
    setStream(null);
    setAudioLevel(0);
  }, []);

  // Acquire initial preview stream when entering PREJOIN (or on manual retry)
  useEffect(() => {
    activeRef.current = active;
    if (!active) {
      stopPreview();
      return undefined;
    }

    let cancelled = false;

    async function initPreview() {
      setPermissionError('');

      if (!navigator.mediaDevices?.getUserMedia) {
        setMicEnabled(false);
        setCamEnabled(false);
        micEnabledRef.current = false;
        camEnabledRef.current = false;
        setPermissionError(
          'Media devices are unavailable in this browser. You can still join in listen-only mode.'
        );
        return;
      }

      let acquired = null;
      let partialNotice = '';

      try {
        acquired = await navigator.mediaDevices.getUserMedia({ video: true, audio: true });
      } catch {
        try {
          acquired = await navigator.mediaDevices.getUserMedia({ video: false, audio: true });
          partialNotice = 'Camera unavailable or permission denied. Joining with microphone only.';
        } catch {
          try {
            acquired = await navigator.mediaDevices.getUserMedia({ video: true, audio: false });
            partialNotice = 'Microphone unavailable or permission denied. Joining with camera only.';
          } catch {
            if (cancelled || !activeRef.current) return;
            setMicEnabled(false);
            setCamEnabled(false);
            micEnabledRef.current = false;
            camEnabledRef.current = false;
            setPermissionError(
              'Camera and microphone permissions were denied or hardware is missing. You can still join to watch and listen.'
            );
            await refreshDevices();
            return;
          }
        }
      }

      if (cancelled || !activeRef.current) {
        stopStream(acquired);
        return;
      }

      const hasAudio = acquired.getAudioTracks().length > 0;
      const hasVideo = acquired.getVideoTracks().length > 0;

      acquired.getAudioTracks().forEach((t) => {
        t.enabled = micEnabledRef.current;
      });
      acquired.getVideoTracks().forEach((t) => {
        t.enabled = camEnabledRef.current;
      });

      if (!hasAudio) {
        setMicEnabled(false);
        micEnabledRef.current = false;
      }
      if (!hasVideo) {
        setCamEnabled(false);
        camEnabledRef.current = false;
      }

      stopStream(streamRef.current);
      streamRef.current = acquired;
      setStream(acquired);
      if (partialNotice) setPermissionError(partialNotice);

      const activeAudioId = acquired.getAudioTracks()[0]?.getSettings?.().deviceId;
      const activeVideoId = acquired.getVideoTracks()[0]?.getSettings?.().deviceId;
      if (activeAudioId) setAudioDeviceIdState(activeAudioId);
      if (activeVideoId) setVideoDeviceIdState(activeVideoId);

      await refreshDevices();
    }

    initPreview();

    const onDeviceChange = () => {
      refreshDevices();
    };
    navigator.mediaDevices?.addEventListener?.('devicechange', onDeviceChange);

    return () => {
      cancelled = true;
      navigator.mediaDevices?.removeEventListener?.('devicechange', onDeviceChange);
      stopPreview();
    };
  }, [active, retryCount, refreshDevices, stopPreview]);

  // Lightweight Web Audio API mic level meter while active and unmuted
  useEffect(() => {
    const audioTracks = stream?.getAudioTracks() ?? [];
    const AudioCtx = window.AudioContext || window.webkitAudioContext;

    if (!active || !micEnabled || audioTracks.length === 0 || !AudioCtx) {
      setAudioLevel(0);
      return undefined;
    }

    let rafId = 0;
    let audioCtx = null;
    let source = null;

    try {
      audioCtx = new AudioCtx();
      const analyser = audioCtx.createAnalyser();
      analyser.fftSize = 256;
      analyser.smoothingTimeConstant = 0.6;

      source = audioCtx.createMediaStreamSource(new MediaStream([audioTracks[0]]));
      source.connect(analyser);

      const data = new Uint8Array(analyser.fftSize);
      const tick = () => {
        analyser.getByteTimeDomainData(data);
        let sum = 0;
        for (let i = 0; i < data.length; i += 1) {
          const v = (data[i] - 128) / 128;
          sum += v * v;
        }
        const rms = Math.sqrt(sum / data.length);
        setAudioLevel(Math.min(1, rms * 3.5));
        rafId = window.requestAnimationFrame(tick);
      };

      rafId = window.requestAnimationFrame(tick);
    } catch {
      setAudioLevel(0);
    }

    return () => {
      if (rafId) window.cancelAnimationFrame(rafId);
      source?.disconnect();
      if (audioCtx && audioCtx.state !== 'closed') {
        audioCtx.close().catch(() => {});
      }
      setAudioLevel(0);
    };
  }, [active, stream, micEnabled]);

  const retryMedia = useCallback(() => {
    micEnabledRef.current = true;
    camEnabledRef.current = true;
    setMicEnabled(true);
    setCamEnabled(true);
    setRetryCount((c) => c + 1);
  }, []);

  const replaceTrack = useCallback(
    async (kind, deviceId) => {
      if (!navigator.mediaDevices?.getUserMedia) return;

      const seq = ++switchSeqRef.current;
      const isAudio = kind === 'audio';
      const mediaConstraint = deviceId ? { deviceId: { exact: deviceId } } : true;
      const constraints = isAudio
        ? { audio: mediaConstraint, video: false }
        : { video: mediaConstraint, audio: false };

      try {
        const nextStream = await navigator.mediaDevices.getUserMedia(constraints);
        if (!activeRef.current || seq !== switchSeqRef.current) {
          stopStream(nextStream);
          return;
        }

        const newTrack = isAudio
          ? nextStream.getAudioTracks()[0]
          : nextStream.getVideoTracks()[0];
        if (!newTrack) {
          stopStream(nextStream);
          return;
        }

        if (isAudio) {
          micEnabledRef.current = true;
          setMicEnabled(true);
        } else {
          camEnabledRef.current = true;
          setCamEnabled(true);
        }
        newTrack.enabled = true;

        const current = streamRef.current;
        const merged = new MediaStream();
        if (current) {
          const oldTracks = isAudio ? current.getAudioTracks() : current.getVideoTracks();
          const keptTracks = isAudio ? current.getVideoTracks() : current.getAudioTracks();
          oldTracks.forEach((t) => t.stop());
          keptTracks.forEach((t) => merged.addTrack(t));
        }
        merged.addTrack(newTrack);
        streamRef.current = merged;
        setStream(merged);
        setPermissionError('');

        const activeId = newTrack.getSettings?.().deviceId;
        if (activeId) {
          if (isAudio) setAudioDeviceIdState(activeId);
          else setVideoDeviceIdState(activeId);
        }
        await refreshDevices();
      } catch {
        if (activeRef.current) {
          setPermissionError(
            `Unable to access ${isAudio ? 'microphone' : 'camera'}. Check permissions or hardware.`
          );
        }
      }
    },
    [refreshDevices]
  );

  // Independently acquire only the missing kind instead of resetting the working device
  const toggleMic = useCallback(() => {
    const tracks = streamRef.current?.getAudioTracks() ?? [];
    if (tracks.length === 0) {
      replaceTrack('audio', audioDeviceId);
      return;
    }
    const next = !micEnabledRef.current;
    micEnabledRef.current = next;
    setMicEnabled(next);
    tracks.forEach((t) => {
      t.enabled = next;
    });
  }, [replaceTrack, audioDeviceId]);

  const toggleCam = useCallback(() => {
    const tracks = streamRef.current?.getVideoTracks() ?? [];
    if (tracks.length === 0) {
      replaceTrack('video', videoDeviceId);
      return;
    }
    const next = !camEnabledRef.current;
    camEnabledRef.current = next;
    setCamEnabled(next);
    tracks.forEach((t) => {
      t.enabled = next;
    });
  }, [replaceTrack, videoDeviceId]);

  const setAudioDeviceId = useCallback(
    (deviceId) => {
      setAudioDeviceIdState(deviceId);
      if (deviceId) replaceTrack('audio', deviceId);
    },
    [replaceTrack]
  );

  const setVideoDeviceId = useCallback(
    (deviceId) => {
      setVideoDeviceIdState(deviceId);
      if (deviceId) replaceTrack('video', deviceId);
    },
    [replaceTrack]
  );

  const setAudioOutputId = useCallback((deviceId) => {
    setAudioOutputIdState(deviceId);
  }, []);

  return {
    stream,
    micEnabled,
    camEnabled,
    audioLevel,
    hasAudioTrack: (stream?.getAudioTracks().length ?? 0) > 0,
    hasVideoTrack: (stream?.getVideoTracks().length ?? 0) > 0,
    toggleMic,
    toggleCam,
    audioDevices,
    videoDevices,
    audioOutputDevices,
    canSelectAudioOutput: canSelectAudioOutput && audioOutputDevices.length > 0,
    audioDeviceId,
    videoDeviceId,
    audioOutputId,
    setAudioDeviceId,
    setVideoDeviceId,
    setAudioOutputId,
    permissionError,
    retryMedia,
    stopPreview,
  };
}

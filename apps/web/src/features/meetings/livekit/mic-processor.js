const MIC_SETTINGS_KEY = 'kizuna_mic_settings_v1';
const GATE_HOLD_MS = 280;
const GATE_HYSTERESIS = 4; // Close slightly below open threshold to prevent syllable chatter
const METER_INTERVAL_MS = 25;
const MIN_DB = -60;

export const DEFAULT_MIC_SETTINGS = Object.freeze({
  volume: 100, // 0..200 (%)
  threshold: 0, // 0..100 mapped across -60 dB..0 dB (0 = gate off / Auto)
});

function parseFiniteNumber(val) {
  if (val === null || val === undefined || val === '') return Number.NaN;
  const n = Number(val);
  return Number.isFinite(n) ? n : Number.NaN;
}

export function clampMicSettings(raw) {
  const input = raw && typeof raw === 'object' ? raw : {};
  const parsedVolume = parseFiniteNumber(input.volume);
  const parsedThreshold = parseFiniteNumber(input.threshold);
  const volume = Number.isFinite(parsedVolume)
    ? Math.min(200, Math.max(0, Math.round(parsedVolume)))
    : DEFAULT_MIC_SETTINGS.volume;
  const threshold = Number.isFinite(parsedThreshold)
    ? Math.min(90, Math.max(0, Math.round(parsedThreshold)))
    : DEFAULT_MIC_SETTINGS.threshold;
  return { volume, threshold };
}

export function loadMicSettings() {
  try {
    const raw = window.localStorage.getItem(MIC_SETTINGS_KEY);
    if (!raw) return { ...DEFAULT_MIC_SETTINGS };
    return clampMicSettings(JSON.parse(raw));
  } catch {
    return { ...DEFAULT_MIC_SETTINGS };
  }
}

export function saveMicSettings(settings) {
  try {
    window.localStorage.setItem(
      MIC_SETTINGS_KEY,
      JSON.stringify(clampMicSettings(settings))
    );
  } catch {
    // Ignore storage failures (private browsing / quota)
  }
}

/**
 * Converts linear RMS (0..1) into a perceptual 0..100 meter level mapped from -60 dBFS..0 dBFS.
 */
export function rmsToMeterLevel(rms) {
  if (!Number.isFinite(rms) || rms <= 1e-6) return 0;
  const db = 20 * Math.log10(rms);
  const normalized = ((db - MIN_DB) / Math.abs(MIN_DB)) * 100;
  return Math.min(100, Math.max(0, normalized));
}

/**
 * Formats a 0..100 sensitivity threshold as a dBFS label (0 -> "Auto").
 */
export function formatThresholdDb(threshold) {
  if (!threshold || threshold <= 0) return 'Auto';
  const db = Math.round(MIN_DB + (threshold / 100) * Math.abs(MIN_DB));
  return `${db} dB`;
}

/**
 * LiveKit LocalAudioTrack TrackProcessor implementing:
 * - Perceptual dBFS Noise Gate (8ms crisp attack, 280ms hold, 55ms smooth release, 4-unit hysteresis)
 * - Input Volume gain (0%..200%)
 * - Optional post-processed loopback monitor ("Test mic" playback)
 */
export class KizunaMicProcessor {
  constructor(initialSettings = DEFAULT_MIC_SETTINGS) {
    this.name = 'kizuna-mic-processor';
    this.processedTrack = undefined;

    const clamped = clampMicSettings(initialSettings);
    this._volume = clamped.volume;
    this._threshold = clamped.threshold;
    this._monitoring = false;
    this._onMeter = null;

    this._ctx = null;
    this._ownsCtx = false;
    this._source = null;
    this._analyser = null;
    this._gateGain = null;
    this._volumeGain = null;
    this._monitorGain = null;
    this._destination = null;
    this._timerId = null;
    this._lastAboveAt = 0;
    this._gateOpen = true;
    this._smoothLevel = 0;
  }

  setSettings({ volume, threshold }) {
    const next = clampMicSettings({
      volume: volume ?? this._volume,
      threshold: threshold ?? this._threshold,
    });
    this._volume = next.volume;
    this._threshold = next.threshold;
    this._applyGainNodes();
  }

  setMonitoring(enabled) {
    this._monitoring = Boolean(enabled);
    if (this._ctx && this._ctx.state === 'suspended' && this._monitoring) {
      this._ctx.resume().catch(() => {});
    }
    this._applyGainNodes();
  }

  setMeterListener(fn) {
    this._onMeter = typeof fn === 'function' ? fn : null;
  }

  async init(opts) {
    await this._teardownNodes();

    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    if (!AudioCtx) {
      this.processedTrack = opts.track;
      return;
    }

    if (opts.audioContext) {
      this._ctx = opts.audioContext;
      this._ownsCtx = false;
    } else {
      this._ctx = new AudioCtx();
      this._ownsCtx = true;
    }

    if (this._ctx.state === 'suspended') {
      this._ctx.resume().catch(() => {});
    }

    const inputStream = new MediaStream([opts.track]);
    this._source = this._ctx.createMediaStreamSource(inputStream);
    this._analyser = this._ctx.createAnalyser();
    this._analyser.fftSize = 512;

    this._gateGain = this._ctx.createGain();
    this._volumeGain = this._ctx.createGain();
    this._monitorGain = this._ctx.createGain();
    this._destination = this._ctx.createMediaStreamDestination();

    // Pipeline: source -> analyser -> gateGain -> volumeGain -> destination (+ optional monitorGain)
    this._source.connect(this._analyser);
    this._analyser.connect(this._gateGain);
    this._gateGain.connect(this._volumeGain);
    this._volumeGain.connect(this._destination);
    this._volumeGain.connect(this._monitorGain);
    this._monitorGain.connect(this._ctx.destination);

    this._gateOpen = this._threshold === 0;
    this._gateGain.gain.value = this._gateOpen ? 1 : 0;
    this._volumeGain.gain.value = this._volume / 100;
    this._monitorGain.gain.value = this._monitoring ? 1 : 0;
    this._smoothLevel = 0;

    this.processedTrack = this._destination.stream.getAudioTracks()[0];

    const data = new Float32Array(this._analyser.fftSize);
    this._timerId = window.setInterval(() => {
      if (!this._analyser || !this._gateGain || !this._ctx) return;
      this._analyser.getFloatTimeDomainData(data);
      let sumSq = 0;
      for (let i = 0; i < data.length; i += 1) {
        sumSq += data[i] * data[i];
      }
      const rawLevel = rmsToMeterLevel(Math.sqrt(sumSq / data.length));
      // Fast attack, smooth exponential release for fluid visual meter without flicker
      const alpha = rawLevel > this._smoothLevel ? 0.55 : 0.2;
      this._smoothLevel = this._smoothLevel + (rawLevel - this._smoothLevel) * alpha;

      const nowMs = performance.now();
      const nowAudio = this._ctx.currentTime;

      let shouldOpen;
      if (this._threshold <= 0) {
        shouldOpen = true;
      } else {
        const effectiveThreshold = this._gateOpen
          ? Math.max(0, this._threshold - GATE_HYSTERESIS)
          : this._threshold;
        if (rawLevel >= effectiveThreshold) {
          this._lastAboveAt = nowMs;
          shouldOpen = true;
        } else {
          shouldOpen = nowMs - this._lastAboveAt <= GATE_HOLD_MS;
        }
      }

      if (shouldOpen !== this._gateOpen) {
        this._gateOpen = shouldOpen;
        this._gateGain.gain.setTargetAtTime(
          shouldOpen ? 1 : 0,
          nowAudio,
          shouldOpen ? 0.008 : 0.055
        );
      }

      if (this._onMeter) {
        this._onMeter(Math.round(this._smoothLevel), this._gateOpen);
      }
    }, METER_INTERVAL_MS);
  }

  async restart(opts) {
    await this.init(opts);
  }

  async destroy() {
    this._monitoring = false;
    await this._teardownNodes();
  }

  _applyGainNodes() {
    if (!this._ctx) return;
    const now = this._ctx.currentTime;
    if (this._volumeGain) {
      this._volumeGain.gain.setTargetAtTime(this._volume / 100, now, 0.02);
    }
    if (this._monitorGain) {
      this._monitorGain.gain.setTargetAtTime(this._monitoring ? 1 : 0, now, 0.02);
    }
    if (this._threshold <= 0 && this._gateGain && !this._gateOpen) {
      this._gateOpen = true;
      this._gateGain.gain.setTargetAtTime(1, now, 0.008);
    }
  }

  async _teardownNodes() {
    if (this._timerId) {
      window.clearInterval(this._timerId);
      this._timerId = null;
    }
    for (const node of [
      this._source,
      this._analyser,
      this._gateGain,
      this._volumeGain,
      this._monitorGain,
    ]) {
      try {
        node?.disconnect();
      } catch {
        // ignore disconnect errors
      }
    }
    if (this.processedTrack) {
      try {
        this.processedTrack.stop();
      } catch {
        // ignore stop errors
      }
      this.processedTrack = undefined;
    }
    if (this._ownsCtx && this._ctx) {
      try {
        await this._ctx.close();
      } catch {
        // ignore close errors
      }
    }
    this._ctx = null;
    this._ownsCtx = false;
    this._source = null;
    this._analyser = null;
    this._gateGain = null;
    this._volumeGain = null;
    this._monitorGain = null;
    this._destination = null;
  }
}

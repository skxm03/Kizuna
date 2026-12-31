import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import {
  DEFAULT_MIC_SETTINGS,
  clampMicSettings,
  formatThresholdDb,
  rmsToMeterLevel,
} from './mic-processor.js';

describe('clampMicSettings', () => {
  it('returns defaults for missing, null, empty-string, or non-finite values', () => {
    assert.deepEqual(clampMicSettings(), DEFAULT_MIC_SETTINGS);
    assert.deepEqual(clampMicSettings(null), DEFAULT_MIC_SETTINGS);
    assert.deepEqual(
      clampMicSettings({ volume: null, threshold: '' }),
      DEFAULT_MIC_SETTINGS
    );
    assert.deepEqual(
      clampMicSettings({ volume: 'loud', threshold: Number.NaN }),
      DEFAULT_MIC_SETTINGS
    );
  });

  it('clamps and rounds volume to 0..200 and threshold to 0..90', () => {
    assert.deepEqual(clampMicSettings({ volume: -20, threshold: -5 }), {
      volume: 0,
      threshold: 0,
    });
    assert.deepEqual(clampMicSettings({ volume: 350, threshold: 100 }), {
      volume: 200,
      threshold: 90,
    });
    assert.deepEqual(clampMicSettings({ volume: 124.6, threshold: 33.4 }), {
      volume: 125,
      threshold: 33,
    });
  });
});

describe('rmsToMeterLevel', () => {
  it('maps silence, noise floor, -30 dBFS midpoint, and full scale cleanly', () => {
    assert.equal(rmsToMeterLevel(0), 0);
    assert.equal(rmsToMeterLevel(-0.5), 0);
    assert.equal(rmsToMeterLevel(Number.NaN), 0);
    assert.equal(rmsToMeterLevel(0.001), 0); // -60 dBFS floor
    assert.equal(Math.round(rmsToMeterLevel(0.0316227766)), 50); // -30 dBFS midpoint
    assert.equal(rmsToMeterLevel(1.0), 100); // 0 dBFS ceiling
    assert.equal(rmsToMeterLevel(2.5), 100); // Clamped above full scale
  });
});

describe('formatThresholdDb', () => {
  it('formats 0 or negative as Auto and positive thresholds as dB labels', () => {
    assert.equal(formatThresholdDb(0), 'Auto');
    assert.equal(formatThresholdDb(-10), 'Auto');
    assert.equal(formatThresholdDb(50), '-30 dB');
    assert.equal(formatThresholdDb(90), '-6 dB');
  });
});

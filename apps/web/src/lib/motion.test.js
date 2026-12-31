import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
  DURATION,
  EASE,
  EASE_CURVES,
  MOTION_QUERIES,
  computeKizunaStaggerDelay,
  createKizunaStagger,
  gsap,
  hasFinePointer,
  initKizunaMotion,
  prefersReducedMotion,
} from './motion.js';

describe('Kizuna GSAP motion foundation', () => {
  it('registers all custom Kizuna easings idempotently', () => {
    initKizunaMotion();
    for (const key of Object.keys(EASE_CURVES)) {
      const easeName = EASE[key];
      const parsed = gsap.parseEase(easeName);
      assert.equal(typeof parsed, 'function', `expected ${easeName} to parse as an ease function`);
      assert.equal(parsed(0), 0);
      assert.equal(parsed(1), 1);
    }
  });

  it('keeps operate-mode UI durations under 300ms and exits faster than entrances', () => {
    assert.ok(DURATION.popover <= 0.2);
    assert.ok(DURATION.ui <= 0.25);
    assert.ok(DURATION.drawer <= 0.3);
    assert.ok(DURATION.exit < DURATION.ui);
    assert.ok(DURATION.exitFast < DURATION.popover);
  });

  it('produces non-uniform shrinking stagger delays capped at maxAnimated', () => {
    const delays = [0, 1, 2, 3, 4, 5, 19].map((i) =>
      computeKizunaStaggerDelay(i, { maxAnimated: 5, maxDelay: 0.12 })
    );

    assert.equal(delays[0], 0);
    assert.equal(delays[4], 0.12);
    // Items beyond maxAnimated never queue past the cap
    assert.equal(delays[5], 0.12);
    assert.equal(delays[6], 0.12);

    // Gaps strictly shrink (non-uniform organic wave, never metronomic)
    const gap1 = delays[1] - delays[0];
    const gap2 = delays[2] - delays[1];
    const gap3 = delays[3] - delays[2];
    const gap4 = delays[4] - delays[3];
    assert.ok(gap1 > gap2 && gap2 > gap3 && gap3 > gap4);
  });

  it('collapses stagger delays to 0 under reduced motion', () => {
    const stagger = createKizunaStagger({ maxAnimated: 5, maxDelay: 0.12, reduced: true });
    assert.equal(stagger(0), 0);
    assert.equal(stagger(2), 0);
    assert.equal(stagger(4), 0);
  });

  it('handles Node/SSR environment safely without window', () => {
    assert.equal(prefersReducedMotion(), false);
    assert.equal(hasFinePointer(), false);
    assert.equal(MOTION_QUERIES.reduced, '(prefers-reduced-motion: reduce)');
  });
});

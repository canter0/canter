import test from 'node:test';
import assert from 'node:assert/strict';
import {
  ciComparison, ciPilotEstimate, ciPilotMinutes, runnerSizes, sandboxComparison, sandboxRuntimeCost, sandboxSizes,
} from '../src/lib/infrastructure-pricing.ts';

const usd = amount => amount.toFixed(2);

test('sandbox comparison excludes Runloop and prices 2x4 at 500 awake hours', () => {
  const { rows } = sandboxComparison(sandboxSizes[0], 500, 1, 100, 10);
  assert.ok(!rows.some(row => row.name === 'Runloop'));
  const byName = Object.fromEntries(rows.map(row => [row.name, row]));
  assert.equal(usd(byName.Canter.low), '6.94');
  assert.equal(usd(byName.Canter.high), '8.33');
  assert.equal(usd(byName.Daytona.low), '82.80');
  assert.equal(usd(byName.E2B.low), '82.80');
});

test('sandbox comparison prices 2x4 at 120 awake hours', () => {
  const { rows } = sandboxComparison(sandboxSizes[0], 120, 1, 100, 10);
  const byName = Object.fromEntries(rows.map(row => [row.name, row]));
  assert.equal(usd(byName.Canter.low), '1.67');
  assert.equal(usd(byName.Canter.high), '2.00');
  assert.equal(usd(byName.Daytona.low), '19.87');
  assert.equal(usd(byName.E2B.low), '19.87');
});

test('sandbox runtime cost matches the unit rate', () => {
  const total = sandboxRuntimeCost(sandboxSizes[0], 500);
  assert.equal(usd(total.low), '6.94');
  assert.equal(usd(total.high), '8.33');
});

test('CI runner rates and comparison rows', () => {
  assert.equal(runnerSizes[0].perMinute, 0.002);
  assert.equal(runnerSizes[1].perMinute, 0.004);
  const { rows } = ciComparison(runnerSizes[0], 20000);
  const byName = Object.fromEntries(rows.map(row => [row.name, row]));
  assert.equal(byName.Canter.low, 40);
  assert.equal(byName['GitHub Actions'].low, 120);
  const large = ciComparison(runnerSizes[1], 20000);
  const largeByName = Object.fromEntries(large.rows.map(row => [row.name, row]));
  assert.equal(largeByName.Canter.low, 80);
  assert.equal(largeByName['GitHub Actions'].low, 240);
});

test('CI pilot estimate is free for either runner size at one and sixty minutes', () => {
  for (const size of runnerSizes) {
    for (const minutes of [1, ciPilotMinutes]) {
      const estimate = ciPilotEstimate(size.id, minutes);
      assert.equal(estimate.total.low, 0);
      assert.equal(estimate.total.high, 0);
      assert.match(estimate.description, new RegExp(`^a ${minutes}-minute GitHub Actions job`));
      assert.match(estimate.description, new RegExp(`${size.cpu} vCPU, ${size.ram} GiB Canter runner`));
    }
  }
});

test('CI pilot estimate rejects invalid durations and runner sizes', () => {
  for (const minutes of [Number.NaN, 0, 61, 1.5]) assert.equal(ciPilotEstimate('2x8', minutes), null);
  assert.equal(ciPilotEstimate('unknown', 10), null);
});

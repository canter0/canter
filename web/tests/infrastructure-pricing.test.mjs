import test from 'node:test';
import assert from 'node:assert/strict';
import {
  ciComparison, ciDefaults, ciEstimate, ciEstimateFromParams, ciIncludedMinutes, ciMaxMinutes, runnerSizes,
  sandboxComparison, sandboxRuntimeCost, sandboxSizes,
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

test('CI runner catalog rates and comparison rows use integer-minute math', () => {
  assert.equal(runnerSizes[0].perMinute, 0.001);
  assert.equal(runnerSizes[1].perMinute, 0.002);
  const { rows } = ciComparison(runnerSizes[0], 20000);
  const byName = Object.fromEntries(rows.map(row => [row.name, row]));
  assert.equal(byName.Canter.low, 20);
  assert.equal(byName['GitHub Actions'].low, 120);
  const large = ciComparison(runnerSizes[1], 20000);
  const largeByName = Object.fromEntries(large.rows.map(row => [row.name, row]));
  assert.equal(largeByName.Canter.low, 40);
  assert.equal(largeByName['GitHub Actions'].low, 240);
});

test('CI estimate includes the first hour across supported durations and sizes', () => {
  assert.equal(ciIncludedMinutes, 60);
  for (const [size, unit] of [[runnerSizes[0], 0.001], [runnerSizes[1], 0.002]]) {
    for (const minutes of [1, 60, 61, 80, 120, 180, 360]) {
      const estimate = ciEstimate(size.id, minutes, 1);
      assert.equal(estimate.runner, size);
      assert.equal(estimate.executionMinutes, minutes);
      assert.equal(estimate.includedMinutes, Math.min(minutes, 60));
      assert.equal(estimate.billableMinutes, Math.max(0, minutes - 60));
      assert.equal(estimate.total.low, Math.max(0, minutes - 60) * unit);
      assert.equal(estimate.perJob, Math.max(0, minutes - 60) * unit);
      assert.match(estimate.description, /execution minutes/);
    }
  }
});

test('CI estimate boundary, fractional, zero-job, and invalid inputs', () => {
  assert.equal(ciMaxMinutes, 360);
  const fractional = ciEstimate('2x8', 61, 1);
  assert.equal(fractional.total.low, 0.001);
  assert.equal(fractional.total.low.toFixed(3), '0.001');
  const large80 = ciEstimate('4x16', 80, 1);
  assert.equal(large80.total.low, 0.04);
  assert.equal(large80.total.low.toFixed(2), '0.04');
  const zero = ciEstimate('2x8', ciDefaults.jobMinutes, 0);
  assert.equal(zero.executionMinutes, 0);
  assert.equal(zero.includedMinutes, 0);
  assert.equal(zero.billableMinutes, 0);
  assert.equal(zero.total.low, 0);
  for (const minutes of [Number.NaN, 0, 361, 1.5]) assert.equal(ciEstimate('2x8', minutes, 1), null);
  for (const jobs of [Number.NaN, -1, 1.5, 1000001]) assert.equal(ciEstimate('2x8', 80, jobs), null);
  assert.equal(ciEstimate('unknown', 80, 1), null);
});

test('CI estimate default quotes 80 minute jobs across a month', () => {
  const estimate = ciEstimate('2x8', ciDefaults.jobMinutes, ciDefaults.jobs);
  assert.equal(estimate.executionMinutes, 80000);
  assert.equal(estimate.includedMinutes, 60000);
  assert.equal(estimate.billableMinutes, 20000);
  assert.equal(estimate.total.low.toFixed(2), '20.00');
  const large = ciEstimate('4x16', ciDefaults.jobMinutes, ciDefaults.jobs);
  assert.equal(large.total.low.toFixed(2), '40.00');
});

test('CI comparison prices other providers on total execution, not only Canter billable minutes', () => {
  const quote = ciEstimate('2x8', 80, 1000);
  const comparison = ciComparison(quote.runner, quote.billableMinutes, quote.executionMinutes);
  const byName = Object.fromEntries(comparison.rows.map(row => [row.name, row]));
  assert.equal(byName.Canter.low, 20);
  assert.equal(byName['GitHub Actions'].low, 480);
});

test('CI estimate params support legacy one-job links and explicit jobs', () => {
  const legacy = ciEstimateFromParams(new URLSearchParams('jobMinutes=80&size=2x8'));
  assert.equal(legacy.jobs, 1);
  assert.equal(legacy.total.low, 0.02);
  const explicit = ciEstimateFromParams(new URLSearchParams('jobMinutes=80&jobs=1000&size=4x16'));
  assert.equal(explicit.runner.id, '4x16');
  assert.equal(explicit.total.low, 40);
  const zero = ciEstimateFromParams(new URLSearchParams('jobMinutes=80&jobs=0'));
  assert.equal(zero.total.low, 0);
});

test('CI estimate params reject tampered, blank, duplicate, fractional, negative, and oversized input', () => {
  const invalid = [
    '',
    'jobs=100',
    'jobMinutes=',
    'jobMinutes=80&jobs=',
    'jobMinutes=80&jobMinutes=80',
    'jobMinutes=80&jobs=1&jobs=2',
    'jobMinutes=1.5',
    'jobMinutes=-1',
    'jobMinutes=361',
    'jobMinutes=80&jobs=-1',
    'jobMinutes=80&jobs=1000001',
    'jobMinutes=80&amount=1000',
    'jobMinutes=80&size=unknown',
    'jobMinutes=80&size=2x8&size=2x8',
  ];
  for (const query of invalid) assert.equal(ciEstimateFromParams(new URLSearchParams(query)), null, query);
});

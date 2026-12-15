import test from 'node:test';
import assert from 'node:assert/strict';
import { changeSteps, changeImpact } from '../src/lib/review-summary.ts';

test('show the requested change, keep routine checks in Details', () => {
  const change = {
    summary: 'Update the checkout service',
    operations: [
      { kind: 'state.assert', description: 'check the base version', reversibility: 'read-only' },
      { kind: 'database.expand-migration', description: 'add order index', reversibility: 'irreversible-safe-residue' },
      { kind: 'release.set-desired', description: 'publish checkout v2' },
      { kind: 'http.verify', description: 'verify release', reversibility: 'read-only' },
    ],
    plan: { impact: { monthlyCostDeltaCents: 350, data: 'Schema changes remain after rollback' } },
  };
  assert.deepEqual(changeSteps(change), ['Add order index', 'Publish checkout v2']);
  assert.equal(changeImpact(change), 'Schema changes remain after rollback · +$3.50 USD/month');
  assert.deepEqual(changeSteps({ summary: change.summary }), [change.summary]);
  assert.equal(changeImpact({}), '');
});

test('temporary changes retain the restore count, time and cost impact', () => {
  const restoreAt = '2026-12-15T15:00:00Z';
  const change = {
    plan: {
      scale: { service: 'web', fromReplicas: 3, toReplicas: 1, restoreToReplicas: 3, restoreAt },
      impact: { monthlyCostDeltaCents: -100, data: 'none' },
    },
    operations: [{ kind: 'release.scale', description: 'set capacity' }],
  };
  assert.deepEqual(changeSteps(change), ['Scale web from 3 to 1 replica.']);
  assert.equal(changeImpact(change), `Restore 3 replicas at ${new Date(restoreAt).toLocaleString()}. · −$1.00 USD/month`);
});

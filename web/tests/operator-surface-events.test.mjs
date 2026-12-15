import test from 'node:test';
import assert from 'node:assert/strict';
import { turnReviews, pendingRepositoryPicker, repositoryReply } from '../src/lib/operator-surface-events.ts';

const event = (sequence, data, runId = 'run') => ({ sequence, runId, kind: 'surface', data, createdAt: '2026-10-07T12:00:00Z' });

test('only explicit proposals with enough identifiers become inline prompts', () => {
  const reads = ['repository', 'file', 'repository-changes', 'apps', 'app', 'billing', 'activity', 'agents', 'deployment', 'change', 'vps'].map((kind, index) => event(index + 1, { kind, id: 'existing', system: 'app' }));
  assert.deepEqual(turnReviews([
    ...reads,
    event(20, { kind: 'file', id: 'commit', attention: 'review' }),
    event(21, { kind: 'change', id: 'missing-system', attention: 'review' }),
    event(22, { kind: 'deployment', id: '', attention: 'review' }),
    { ...event(23, { kind: 'vps', id: 'ignored', attention: 'review' }), kind: 'tool' },
  ]), []);
});

test('a turn retains each review once, in order, across replay and later status reads', () => {
  const deploy = event(1, { kind: 'deployment', id: 'proposal', attention: 'review' });
  const change = event(2, { kind: 'change', id: 'proposal', system: 'api', attention: 'review' });
  const vps = event(3, { kind: 'vps', id: 'server', attention: 'review' });
  const events = [deploy, change, vps, event(4, { ...deploy.data }), event(5, { kind: 'vps', id: 'server' })];
  assert.deepEqual(turnReviews(events), [deploy.data, change.data, vps.data]);
  assert.deepEqual(turnReviews([...events, ...events]), turnReviews(events));
});

test('only an unresolved explicit repository input request shows the picker', () => {
  const request = event(2, { kind: 'github', attention: 'input' });
  assert.equal(pendingRepositoryPicker([event(1, { kind: 'github' })]), undefined);
  assert.equal(pendingRepositoryPicker([event(1, { kind: 'repository' }), request]), request);
  assert.equal(pendingRepositoryPicker([request, event(3, { kind: 'repository', repository: 'owner/repo' }, 'next-run')]), undefined);
  assert.equal(pendingRepositoryPicker([request, event(3, { kind: 'file', path: 'index.html' })]), undefined);
  const reconnect = event(4, { kind: 'github', attention: 'input' }, 'reconnect');
  assert.equal(pendingRepositoryPicker([request, event(3, { kind: 'repository' }), reconnect]), reconnect);
});

test('an accepted repository choice closes the picker before inspection, including after reopening', () => {
  const request = event(1, { kind: 'github', attention: 'input' });
  const queued = { ...event(2, { message: { surface: { kind: 'repository', repository: 'owner/site' } } }, 'next-run'), kind: 'queued' };
  assert.equal(pendingRepositoryPicker([request, queued]), undefined);
  assert.equal(pendingRepositoryPicker([request, { ...queued, data: { message: { content: 'How much will this cost?' } } }]), request);
});

test('only an explicit attachment answering the latest picker offers a neutral follow-up', () => {
  const repo = { kind: 'repository', repository: 'owner/site' };
  assert.equal(repositoryReply(repo, 'current', 'current'), 'Use this repository.');
  assert.equal(repositoryReply(repo, 'previous', 'current'), undefined);
  assert.equal(repositoryReply(repo, undefined, undefined), undefined);
  assert.equal(repositoryReply(repo, undefined, 'current'), undefined);
  assert.equal(repositoryReply(null, 'current', 'current'), undefined);
  assert.equal(repositoryReply({ kind: 'github' }, 'current', 'current'), undefined);
  assert.equal(repositoryReply({ kind: 'repository' }, 'current', 'current'), undefined);
});

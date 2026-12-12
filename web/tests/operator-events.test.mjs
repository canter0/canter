import test from 'node:test';
import assert from 'node:assert/strict';
import { firstRunAnswers, groupRunEvents, mergeOperatorEvents } from '../src/lib/operator-events.ts';

const event = (sequence, kind = 'text') => ({ sequence, kind, data: { content: `${kind}-${sequence}` }, createdAt: '2026-01-01T00:00:00Z' });

test('merges a sorted history with out-of-order replays and batch collisions', () => {
  const old = [event(1), event(3), event(5)];
  const replaced = event(3, 'updated');
  const actual = mergeOperatorEvents(old, [event(6), event(2), replaced, event(2, 'latest')]);
  assert.deepEqual(actual.map(item => item.sequence), [1, 2, 3, 5, 6]);
  assert.equal(actual[1].kind, 'latest');
  assert.equal(actual[2], replaced);
  assert.equal(actual[0], old[0]);
  assert.equal(mergeOperatorEvents(actual, []), actual);
});

test('transcript indexes keep run boundaries, source order, object identity and first answers', () => {
  const events = [event(1), { ...event(2), runId: 'a' }, { ...event(3), runId: 'b' }, { ...event(4), runId: 'a' }];
  const messages = [{ role: 'user', runId: 'a' }, { role: 'assistant', runId: 'a', id: 'first' }, { role: 'assistant', runId: 'a', id: 'replayed' }];
  const grouped = groupRunEvents(events);
  assert.deepEqual([...grouped.keys()], ['a', 'b']);
  assert.deepEqual(grouped.get('a'), [events[1], events[3]]);
  assert.equal(grouped.get('b')[0], events[2]);
  assert.equal(firstRunAnswers(messages).get('a'), messages[1]);
  assert.equal(firstRunAnswers(messages).has('b'), false);
});

test('unchanged workspace polls can be skipped without hiding nested changes or reordering', async () => {
  const { sameWorkspaceValue } = await import('../src/lib/workspace-data.ts');
  const data = [{ id: 'one', values: [0, false, null, { state: 'active' }] }, { id: 'two' }];
  assert.equal(sameWorkspaceValue(data, structuredClone(data)), true);
  const changed = structuredClone(data);
  changed[0].values[3].state = 'expired';
  assert.equal(sameWorkspaceValue(data, changed), false);
  assert.equal(sameWorkspaceValue(data, [...data].reverse()), false);
  assert.equal(sameWorkspaceValue([], {}), false);
  assert.equal(sameWorkspaceValue({ a: null }, { b: null }), false);
  assert.equal(sameWorkspaceValue({ agent: true }, { agent: false }), false);
});

test('groups interleaved runs after replay, keeping global events out of turns', () => {
  const one = { ...event(1), runId: 'a' };
  const two = { ...event(2), runId: 'b' };
  const three = { ...event(3), runId: 'a' };
  const updated = { ...two, kind: 'finished' };
  const history = mergeOperatorEvents([one, two, three], [event(4), updated]);
  const groups = groupRunEvents(history);
  assert.equal(groups.size, 2);
  assert.deepEqual(groups.get('a'), [one, three]);
  assert.equal(groups.get('b')[0], updated);
  assert.equal(history.length, 4);
});

// Compare the old per-turn scan and the new index, including its construction.
// Run with node --experimental-strip-types scripts/benchmark-transcript.mjs.
import assert from "node:assert/strict";
import { groupEventsByRun } from "../src/lib/operator-events.ts";

function medianMillis(group) {
  const times = [];
  for (let i = 0; i < 9; i++) {
    const start = performance.now();
    const result = group();
    times.push(performance.now() - start);
    assert.equal(result.at(-1).length, 60);
  }
  return times.sort((a, b) => a - b)[4];
}

for (const turns of [25, 250, 1000, 2000]) {
  const runs = Array.from({ length: turns }, (_, i) => "run_" + (i + 1));
  const events = Array.from({ length: turns * 60 }, (_, i) => ({
    sequence: i + 1,
    runId: runs[Math.floor(i / 60)],
    kind: "tool",
    data: { callId: "call_" + i, status: "completed", name: "canter_list_apps" },
    createdAt: "2026-01-01T00:00:00Z",
  }));
  const scan = () => runs.map(id => events.filter(event => event.runId === id));
  const indexed = () => {
    const groups = groupEventsByRun(events);
    return runs.map(id => groups.get(id) ?? []);
  };
  assert.deepEqual(indexed(), scan());
  const scanMs = medianMillis(scan);
  const indexedMs = medianMillis(indexed);
  console.log({ turns, scanMs, indexedMs, speedup: scanMs / indexedMs });
}

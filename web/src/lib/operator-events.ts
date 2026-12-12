import type { OperatorEvent, OperatorMessage } from "./operator-api";

/** Merge a sorted event history with a possibly replayed batch. Batch values win on sequence collisions. */
export function mergeOperatorEvents(current: OperatorEvent[], batch: OperatorEvent[]): OperatorEvent[] {
  if (!batch.length) return current;

  const updates = new Map<number, OperatorEvent>();
  for (const event of batch) updates.set(event.sequence, event);
  const incoming = [...updates.values()].sort((a, b) => a.sequence - b.sequence);
  if (incoming.length && (!current.length || current[current.length - 1].sequence < incoming[0].sequence)) {
    return [...current, ...incoming];
  }
  const merged: OperatorEvent[] = [];
  let left = 0;
  let right = 0;

  while (left < current.length && right < incoming.length) {
    const existing = current[left];
    const next = incoming[right];
    if (existing.sequence < next.sequence) {
      merged.push(existing);
      left++;
    } else if (existing.sequence > next.sequence) {
      merged.push(next);
      right++;
    } else {
      merged.push(next);
      left++;
      right++;
    }
  }
  while (left < current.length) merged.push(current[left++]);
  while (right < incoming.length) merged.push(incoming[right++]);
  return merged;
}

/** Preserve replay order within a run. Global events stay in the source
 * array for cross-run result names and room state. */
export function groupRunEvents(events: readonly OperatorEvent[]) {
  const groups = new Map<string, OperatorEvent[]>();
  for (const event of events) {
    if (event.runId === undefined) continue;
    const group = groups.get(event.runId);
    if (group) group.push(event);
    else groups.set(event.runId, [event]);
  }
  return groups;
}

// Preserve the transcript's first-answer rule even during replay.
export function firstRunAnswers(messages: OperatorMessage[]) {
  const answers = new Map<string, OperatorMessage>();
  for (const message of messages) {
    if (message.role === "assistant" && !answers.has(message.runId)) answers.set(message.runId, message);
  }
  return answers;
}

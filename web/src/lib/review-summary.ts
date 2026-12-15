import type { ChangeDetail } from "./canter-api";

// Keep all changes to resources and data in the prompt. Routine read-only
// checks, the digest and execution evidence are available in the full review.
export function changeSteps(change: ChangeDetail) {
  const scale = change.plan?.scale;
  const steps = change.operations?.filter(step => step.reversibility !== "read-only").map(step => {
    if (step.kind === "release.scale" && scale) {
      const count = scale.toReplicas;
      return `Scale ${scale.service} from ${scale.fromReplicas} to ${count} ${count === 1 ? "replica" : "replicas"}.`;
    }
    const description = step.description.trim();
    return description.charAt(0).toUpperCase() + description.slice(1);
  }).filter(Boolean);
  return steps?.length ? steps : [change.summary];
}

export function changeImpact(change: ChangeDetail) {
  const { impact, scale } = change.plan ?? {};
  const notes: string[] = [];
  if (scale?.restoreAt) {
    const count = scale.restoreToReplicas ?? scale.fromReplicas;
    notes.push(`Restore ${count} ${count === 1 ? "replica" : "replicas"} at ${new Date(scale.restoreAt).toLocaleString()}.`);
  }
  if (impact?.data && !/^(none|unchanged|no data migration)$/i.test(impact.data)) notes.push(impact.data);
  if (impact?.availability && !["capacity adjustment; healthy replicas remain serving", "rolling replacement; no downtime expected"].includes(impact.availability)) notes.push(impact.availability);
  const cents = impact?.monthlyCostDeltaCents;
  if (cents != null && cents !== 0) notes.push(`${cents > 0 ? "+" : "−"}$${(Math.abs(cents) / 100).toFixed(2)} USD/month`);
  return notes.join(" · ");
}

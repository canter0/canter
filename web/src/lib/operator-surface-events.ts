import type { OperatorEvent, OperatorSurface } from "./operator-api";

export type ReviewSurface = OperatorSurface & { id: string; attention: "review" } & (
  | { kind: "deployment" | "vps" }
  | { kind: "change"; system: string }
);

export function isReviewSurface(data: Record<string, unknown>): data is ReviewSurface {
  if (data.attention !== "review" || typeof data.id !== "string" || !data.id) return false;
  return data.kind === "deployment" || data.kind === "vps" ||
    (data.kind === "change" && typeof data.system === "string" && !!data.system);
}

// Derive prompts from the turn itself. Reading status later in the same turn
// must neither erase a proposal nor add a second approval control.
export function turnReviews(events: OperatorEvent[]): ReviewSurface[] {
  const reviews = new Map<string, ReviewSurface>();
  for (const event of events) {
    const data = event.data;
    if (event.kind !== "surface" || !isReviewSurface(data)) continue;
    reviews.set(`${data.kind}:${data.system ?? ""}:${data.id}`, data);
  }
  return [...reviews.values()];
}

export function pendingRepositoryPicker(events: OperatorEvent[]): OperatorEvent | undefined {
  const request = events.findLast(event => event.kind === "surface" && event.data.kind === "github" && event.data.attention === "input");
  if (!request) return;
  const resolved = events.some(event => {
    if (event.sequence <= request.sequence) return false;
    if (event.kind === "surface") return ["repository", "file", "repository-changes", "deployment"].includes(String(event.data.kind));
    // Selection is already complete when the follow-up is accepted, even if
    // repository inspection is still queued or the conversation is reopened.
    if (event.kind !== "queued") return false;
    const message = event.data.message as { surface?: OperatorSurface } | undefined;
    return !!message?.surface?.repository && ["repository", "file", "repository-changes"].includes(message.surface.kind);
  });
  return resolved ? undefined : request;
}

// A reply to a direct question can be sent with just the attachment. Picking a
// repo elsewhere (including on an older turn) still needs the user's own text.
export function repositoryReply(attachment: OperatorSurface | null | undefined, pickerRun: string | undefined, latestRun: string | undefined) {
  if (!pickerRun || pickerRun !== latestRun || attachment?.kind !== "repository" || !attachment.repository) return;
  return "Use this repository.";
}

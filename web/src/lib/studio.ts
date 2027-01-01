import type { CIJob } from "./ci";
import type { Sandbox } from "./sandboxes";

export type Server = {
  id: string; name: string; phase: string; vcpus: number; memoryMiB: number; diskGiB: number;
  createdAt?: string; expiresAt?: string; needsDevice?: boolean; region?: string;
};
export type Servers = { servers: Server[]; cliPairingEnabled?: boolean; regions?: string[] };
export type StudioItem =
  | { kind: "ci"; at: string; data: CIJob }
  | { kind: "sandboxes"; at: string; data: Sandbox }
  | { kind: "vps"; at: string; data: Server };

export function infrastructure(jobs: CIJob[], sandboxes: Sandbox[], servers: Server[]): StudioItem[] {
  const items: StudioItem[] = [
    ...jobs.map(data => ({ kind: "ci" as const, at: data.completedAt || data.startedAt || data.createdAt, data })),
    ...sandboxes.filter(item => item.phase !== "deleted").map(data => ({ kind: "sandboxes" as const, at: data.lastUsedAt || data.createdAt, data })),
    ...servers.filter(item => item.phase !== "deleted").map(data => ({ kind: "vps" as const, at: data.createdAt || "", data })),
  ];
  return items.sort((a, b) => (Date.parse(b.at) || 0) - (Date.parse(a.at) || 0));
}

export function jobHref(workspace: string, job: CIJob) {
  return `/app/ci?${new URLSearchParams({ job: job.id, workspace })}`;
}

// Newer runs supersede an older failure, even when the older run finished last.
// Another branch or another job in the matrix must not clear its sibling.
export function latestFailure(jobs: CIJob[], now = Date.now()) {
  const seen = new Set<string>();
  for (const job of [...jobs].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt) || b.githubJobId - a.githubJobId)) {
    const age = now - Date.parse(job.createdAt);
    if (!(age >= 0 && age < 48 * 3600000)) continue;
    const stream = JSON.stringify([job.repository, job.workflowName, job.ref, job.name]);
    if (seen.has(stream)) continue;
    seen.add(stream);
    if (job.status === "completed" && ["failure", "timed_out", "startup_failure"].includes(job.conclusion ?? "")) return job;
  }
}

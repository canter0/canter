import type { ChangeSummary, InitialDeploymentSummary, Installation, Me, Product, SystemRecord, WorkspaceInvitation, WorkspaceTask, WorkspaceAction } from "./canter-api";
import type { Conversation } from "./operator-api";

export type WorkspaceOverview = {
  account: Me["account"];
  workspaces?: Me["workspaces"];
  workspace: Me["workspaces"][number];
  conversations: Conversation[];
  agent: { available: boolean; model: string };
  systems: SystemRecord[];
  installations: Installation[];
  changes: ChangeSummary[];
  initialDeployments: InitialDeploymentSummary[];
  tasks: WorkspaceTask[];
  actions: WorkspaceAction[];
  invites?: WorkspaceInvitation[];
  products?: Product[];
};

export const workspaceResources = ["conversations", "systems", "installations", "changes", "initialDeployments", "tasks", "actions", "invites", "products"] as const;
export type WorkspaceResource = typeof workspaceResources[number];
export type WorkspaceBootstrap = { data: WorkspaceOverview; conversationsLoaded: boolean };

export function workspaceResourcePath(workspace: string, resource: WorkspaceResource) {
  const base = `/workspaces/${encodeURIComponent(workspace)}`;
  if (resource === "installations") return `/installations?workspaceId=${encodeURIComponent(workspace)}`;
  if (resource === "invites") return "/me/invites";
  return `${base}/${resource === "initialDeployments" ? "initial-deployments" : resource === "actions" ? "activity" : resource}`;
}

// Only a screen's own data can hold up its first render. Other lists warm in parallel.
export function requiredWorkspaceResources(pathname: string): WorkspaceResource[] {
  if (pathname === "/app/system") return ["systems"];
  if (pathname.startsWith("/app/agents") || pathname === "/app/settings/agent") return ["installations"];
  if (pathname === "/app/changes") return ["actions", "changes", "initialDeployments"];
  if (pathname.startsWith("/app/tasks/")) return ["tasks", "actions", "installations"];
  if (pathname === "/app" || pathname.startsWith("/app/wrens") || pathname.startsWith("/app/conversations/")) return ["conversations"];
  return [];
}

/** Compare the JSON returned by a poll without serializing another copy of
 * the workspace. A deeper value can always fall back to a normal refresh. */
export function sameWorkspaceValue(a: unknown, b: unknown, depth = 0): boolean {
  if (Object.is(a, b)) return true;
  if (depth > 64 || !a || !b || typeof a !== "object" || typeof b !== "object") return false;
  if (Array.isArray(a)) {
    if (!Array.isArray(b) || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) if (!sameWorkspaceValue(a[i], b[i], depth + 1)) return false;
    return true;
  }
  if (Array.isArray(b)) return false;
  const left = a as Record<string, unknown>, right = b as Record<string, unknown>;
  const keys = Object.keys(left);
  if (keys.length !== Object.keys(right).length) return false;
  for (const key of keys) {
    if (!Object.hasOwn(right, key) || !sameWorkspaceValue(left[key], right[key], depth + 1)) return false;
  }
  return true;
}

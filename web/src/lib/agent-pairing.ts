// Shared helpers for the agent pairing flow. Presence and pairing state are
// server-derived; these helpers only shape copy, storage keys, and recovery
// paths so the workspace dialog and first-run onboarding stay consistent.

export type AgentProvider = "devin" | "codex" | "claude" | "generic";

export function parseAgentProvider(value: string | null | undefined): AgentProvider | null {
  if (value === "devin" || value === "codex" || value === "claude") return value;
  return null;
}

export function providerLabel(provider: AgentProvider): string {
  if (provider === "devin") return "Devin";
  if (provider === "codex") return "Codex";
  if (provider === "claude") return "Claude Code";
  return "your agent";
}

export function providerSessionNoun(provider: AgentProvider): string {
  if (provider === "devin") return "your Devin session";
  if (provider === "codex") return "your Codex session";
  if (provider === "claude") return "your Claude Code session";
  return "your agent";
}

export const TERMINAL_PAIRING_STATUSES = ["connected", "expired", "cancelled", "disconnected"] as const;
export function terminalPairingStatus(status: string | undefined): boolean {
  return !!status && (TERMINAL_PAIRING_STATUSES as readonly string[]).includes(status);
}

// The pairing id is not a secret: reading pairing state requires the initiating
// owner's session. The one-time claim token is only ever held in memory and in
// the copied prompt — never in storage. When a page reloads before the agent
// claims, the invitation cannot be shown again and the flow offers a fresh one.
export function pairingStorageKey(workspaceId: string): string {
  return `canter-pairing:${workspaceId}`;
}

export function readStoredPairingId(workspaceId: string): string {
  try {
    return localStorage.getItem(pairingStorageKey(workspaceId)) ?? "";
  } catch {
    return "";
  }
}

export function writeStoredPairingId(workspaceId: string, pairingId: string): void {
  try {
    localStorage.setItem(pairingStorageKey(workspaceId), pairingId);
  } catch { /* Pairing still works in memory without storage. */ }
}

export function clearStoredPairingId(workspaceId: string, pairingId?: string): void {
  try {
    if (!pairingId || localStorage.getItem(pairingStorageKey(workspaceId)) === pairingId) {
      localStorage.removeItem(pairingStorageKey(workspaceId));
    }
  } catch { /* Nothing to clear. */ }
}

// Identity confirmation returns the human to the same workspace surface with
// the connection dialog reopened, so the in-flight pairing resumes instead of
// being silently abandoned.
export function reauthReturnPath(pathname: string, search: string): string {
  const params = new URLSearchParams(search);
  params.set("connectAgent", "1");
  return `${pathname}?${params.toString()}`;
}

export function reauthHref(returnPath: string): string {
  return `/sign-in?reauth=1&next=${encodeURIComponent(returnPath)}`;
}

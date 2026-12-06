"use client";

import { useCallback, useEffect, useState } from "react";
import { ConnectAgentButton } from "@/components/connect-agent-button";

import Link from "next/link";
import { AppShell } from "@/components/app-shell";
import { useWorkspace } from "@/components/workspace-context";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { agentIsConnected, canterFetch, relativeTime, type StandbyAgent } from "@/lib/canter-api";
import styles from "@/components/workspace.module.css";

function standbyStatusLabel(status: string): string {
  switch (status) {
    case "frozen": return "Frozen · Ready to wake";
    case "waking": return "Waking…";
    case "running": return "Running";
    case "freezing": return "Freezing…";
    case "awaiting_login": return "Waiting for sign-in";
    case "verifying": return "Verifying sign-in…";
    case "auth_expired": return "Auth expired";
    case "failed": return "Failed";
    default: return "Setting up…";
  }
}

function StandbyAgents({ workspaceId, onCount }: { workspaceId: string; onCount?: (count: number) => void }) {
  const [agents, setAgents] = useState<StandbyAgent[] | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(async () => {
    try {
      const result = await canterFetch<{ standbyAgents: StandbyAgent[] }>(`/workspaces/${encodeURIComponent(workspaceId)}/standby-agents`);
      setAgents(result.standbyAgents);
      onCount?.(result.standbyAgents.length);
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn’t load standby agents.");
    }
  }, [workspaceId, onCount]);
  useEffect(() => {
    void load();
    const interval = window.setInterval(() => void load(), 5000);
    return () => window.clearInterval(interval);
  }, [load]);

  async function remove(id: string) {
    try {
      await canterFetch(`/workspaces/${encodeURIComponent(workspaceId)}/standby-agents/${encodeURIComponent(id)}`, { method: "DELETE" });
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn’t remove the standby agent.");
    }
  }

  if (!agents?.length && !error) return null;
  return <>
    <h2 className={styles.sectionHeading}>Standby agents</h2>
    <div className={styles.cardGrid}>
      {(agents ?? []).map(agent => <div key={agent.id} className={styles.resourceCard} data-motion="fade" data-motion-card>
        <div className={styles.resourceCardHeader}><div><WorkspaceIcon name="agent" /><h2>{agent.name}</h2></div><button type="button" className={styles.textButton} onClick={() => void remove(agent.id)}>Remove</button></div>
        <p>{agent.provider === "claude" ? "Claude Code · private 1 GiB sandbox" : agent.provider}</p>
        <div className={styles.resourceCardFooter}><span className={styles.status}><span className={styles.connectionDot} data-connected={agent.status === "frozen" || agent.status === "running"} />{standbyStatusLabel(agent.status)}</span><span>{agent.statusDetail || (agent.lastUsedAt ? `Used ${relativeTime(agent.lastUsedAt)}` : "")}</span></div>
      </div>)}
    </div>
    {error ? <p role="alert" className={styles.error}>{error}</p> : null}
  </>;
}

export default function AgentsPage() {
  const { data, error, loading, retry } = useWorkspace();
  const [standbyCount, setStandbyCount] = useState<number | null>(null);
  const installations = data?.installations.filter(agent => agent.harness !== "canter-hosted") ?? [];
  const reportStandbyCount = useCallback((count: number) => setStandbyCount(count), []);
  const empty = !installations.length && standbyCount === 0;

  return <AppShell active="Agents"><section className={styles.contentPage}>
    <div className={styles.pageHeading} data-motion="reveal"><div><h1>Your agents</h1><p>Standby CLIs, connections, recent activity, and access to your workspace.</p></div><div className={styles.pageActions}><Link className={styles.secondaryButton} href="/app/settings/agent">Agent settings</Link><ConnectAgentButton className={styles.primaryButton}><WorkspaceIcon name="plus" width="16" height="16" />Add standby agent</ConnectAgentButton></div></div>
    {data ? <StandbyAgents workspaceId={data.workspace.id} onCount={reportStandbyCount} /> : null}
    {loading ? <p role="status" className={styles.loading}>Loading your agents…</p> : error && !data ? <div role="alert" className={styles.error}>Couldn’t load your agents. <button onClick={retry}>Try again</button></div> : installations.length ? <div className={styles.cardGrid}>{installations.map(agent => <Link href={`/app/agents/${encodeURIComponent(agent.id)}`} key={agent.id} className={styles.resourceCard} data-motion="fade" data-motion-card><div className={styles.resourceCardHeader}><div><WorkspaceIcon name="agent" /><h2>{agent.name}</h2></div><WorkspaceIcon name="external" width="16" height="16" /></div><p>{agent.harness}</p><div className={styles.resourceCardFooter}><span className={styles.status}><span className={styles.connectionDot} data-connected={agentIsConnected(agent)} />{!agentIsConnected(agent) ? agent.revokedAt ? "Access revoked" : "Access expired" : agent.expiresAt ? "Temporary access" : "Access active"}</span><span>{agent.presence?.state === "active" ? "Active now" : agent.presence?.state === "idle" ? "Idle" : agent.lastSeenAt ? `Last seen ${relativeTime(agent.lastSeenAt)}` : "Not seen yet"}</span></div>{agent.workers?.length ? <div className={styles.workerList}>{agent.workers.map(worker => <span key={worker.id}><WorkspaceIcon name="agent" width="13" height="13" />{worker.workerName}<small>{worker.workerDraft ? "Can prepare changes" : "Read only"}</small></span>)}</div> : null}</Link>)}</div> : empty ? <div className={styles.emptyState} data-motion="reveal"><span className={styles.emptyIcon}><WorkspaceIcon name="agent" width="24" height="24" /></span><h2>No standby agents yet</h2><p>Add a standby agent CLI — it signs in once inside a private sandbox, freezes to $0 idle, and wakes when you need it.</p><ConnectAgentButton className={styles.secondaryButton}>Add standby agent<WorkspaceIcon name="right" width="15" height="15" /></ConnectAgentButton></div> : null}
  </section></AppShell>;
}

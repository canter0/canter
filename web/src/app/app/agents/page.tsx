"use client";

import Link from "next/link";
import { ChevronRight, Plus, SlidersHorizontal } from "lucide-react";
import { AppShell } from "@/components/app-shell";
import { AgentMark } from "@/components/agent-mark";
import { ConnectAgentButton } from "@/components/connect-agent-button";
import { useWorkspace } from "@/components/workspace-context";
import { WorkspaceGlass } from "@/components/workspace-glass";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { agentIsConnected, relativeTime, type Installation } from "@/lib/canter-api";
import styles from "./agents.module.css";

function AgentRow({ agent }: { agent: Installation }) {
  const active = agentIsConnected(agent);
  const access = active ? (agent.expiresAt ? "Temporary access" : "Access active")
    : agent.revokedAt ? "Access revoked" : "Access expired";
  const seen = relativeTime(agent.lastSeenAt);
  const activity = active && agent.activeSessions
    ? `${agent.activeSessions} active session${agent.activeSessions === 1 ? "" : "s"}`
    : !agent.lastSeenAt ? "Not seen yet" : seen === "now" ? "Just seen" : `Last seen ${seen} ago`;

  return (
    <li>
      <Link href={`/app/agents/${encodeURIComponent(agent.id)}`} className={styles.row}>
        <span className={styles.avatar}><AgentMark harness={agent.harness} size={23} /></span>
        <span className={styles.identity}>
          <strong>{agent.name}</strong>
          <span>{agent.harness}</span>
        </span>
        <span className={styles.status}>
          <span data-active={active}>{access}</span>
          <span>{activity}</span>
        </span>
        <ChevronRight size={17} aria-hidden />
        {!!agent.workers?.length && (
          <span className={styles.workers}>
            {agent.workers.map(worker => (
              <span key={worker.id}>
                <WorkspaceIcon name="agent" width="15" height="15" />
                <span>{worker.workerName}</span>
                <small>{worker.workerDraft ? "Can prepare changes" : "Read only"}</small>
              </span>
            ))}
          </span>
        )}
      </Link>
    </li>
  );
}

export default function AgentsPage() {
  const { data, loading, error, retry } = useWorkspace();
  const installations = data?.installations.filter(agent => agent.harness !== "canter-hosted") ?? [];
  const owner = data?.workspace.role === "owner";

  const actions = (
    <div className={styles.actions}>
      {owner && <ConnectAgentButton className={styles.connect}><Plus size={17} aria-hidden />Connect your agent</ConnectAgentButton>}
      <Link href="/app/settings/agent" className={styles.permissions}><SlidersHorizontal size={15} aria-hidden />Agent permissions</Link>
    </div>
  );

  return (
    <AppShell active="Agents">
      {loading ? <p role="status" className={styles.center}>Loading agents…</p>
        : error && !data ? <div role="alert" className={styles.center}>Couldn’t load your agents. <button onClick={retry}>Try again</button></div>
        : installations.length ? (
          <section className={styles.page} data-motion="reveal">
            <header><h1>Your agents</h1>{actions}</header>
            <ul>{installations.map(agent => <AgentRow key={agent.id} agent={agent} />)}</ul>
          </section>
        ) : (
          <section className={styles.center} data-motion="reveal">
            <div className={styles.fan} aria-hidden>
              <span><AgentMark harness="opencode" size={32} /></span>
              <span><AgentMark harness="claude-code" size={32} /></span>
              <span data-glass-host><WorkspaceGlass surface="selection" /><AgentMark canter size={46} /></span>
              <span><AgentMark harness="codex" size={32} /></span>
              <span><AgentMark harness="cursor" size={32} /></span>
            </div>
            <h1>{owner ? "Bring your own agent" : "No agents connected"}</h1>
            <p>{owner ? "Deploy and manage apps in Canter from the coding agent you already use." : "An organization owner can connect a coding agent to this workspace."}</p>
            {actions}
          </section>
        )}
    </AppShell>
  );
}

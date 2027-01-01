"use client";

import Link from "next/link";
import { useState } from "react";
import { ArrowUpRight, Bot, ChevronDown, Plus } from "@/components/ui-icons";
import { AgentPermissions, permissionName, sameAuthority } from "@/components/agent-permissions";
import { ConnectAgentButton } from "@/components/connect-agent-button";
import { SettingsShell } from "@/components/settings-shell";
import { useWorkspace } from "@/components/workspace-context";
import { agentIsConnected, canterFetch, type Authority, type Installation } from "@/lib/canter-api";
import styles from "@/components/settings.module.css";
import permissions from "./permissions.module.css";

function WorkspaceDefaults({ workspaceId, value, editable, refresh, onSaved }: { workspaceId: string; value: Authority; editable: boolean; refresh: () => void; onSaved: (message: string) => void }) {
  const [authority, setAuthority] = useState(value);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function save() {
    setPending(true); setError(""); onSaved("");
    try {
      await canterFetch(`/workspaces/${encodeURIComponent(workspaceId)}/agent-settings`, { method: "PATCH", body: JSON.stringify({ authority }) });
      onSaved("Organization defaults saved."); refresh();
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Couldn’t save organization defaults."); }
    finally { setPending(false); }
  }
  const changed = !sameAuthority(value, authority);
  return <section className={styles.section} aria-label="Organization agent defaults">
    <h2>Organization defaults</h2>
    <div className={permissions.card}>
      <AgentPermissions value={authority} onChange={next => { setAuthority(next); setError(""); onSaved(""); }} disabled={!editable || pending} />
      <div className={permissions.footer}>
        <p>For new agents and agents using defaults.</p>
        {editable && <div className={permissions.actions}>
          {changed && <button type="button" className={permissions.reset} disabled={pending} onClick={() => { setAuthority(value); setError(""); }}>Cancel</button>}
          <button className={styles.primary} disabled={pending || !changed} onClick={() => void save()}>{pending ? "Saving…" : "Save defaults"}</button>
        </div>}
      </div>
      {error && <p className={`${styles.notice} ${styles.error}`} role="alert">{error}</p>}
    </div>
  </section>;
}

function AgentAccess({ agent, defaults, editable, refresh, onSaved }: { agent: Installation; defaults: Authority; editable: boolean; refresh: () => void; onSaved: (message: string) => void }) {
  const [authority, setAuthority] = useState(agent.authority);
  const [inherit, setInherit] = useState(!!agent.useWorkspaceAuthority);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const active = agentIsConnected(agent);
  const changed = inherit !== !!agent.useWorkspaceAuthority || (!inherit && !sameAuthority(authority, agent.authority));
  async function update() {
    setPending(true); setError(""); onSaved("");
    try {
      await canterFetch(`/installations/${encodeURIComponent(agent.id)}?workspaceId=${encodeURIComponent(agent.workspaceId)}`, { method: "PATCH", body: JSON.stringify({ authority, useWorkspaceAuthority: inherit }) });
      onSaved(`${agent.name}’s permissions saved.`); refresh();
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Couldn’t update this agent."); }
    finally { setPending(false); }
  }
  const access = active ? agent.expiresAt ? "Temporary access" : "Access until revoked" : agent.revokedAt ? "Revoked" : "Expired";
  const effective = agent.useWorkspaceAuthority ? defaults : agent.authority;
  return <details className={permissions.card} id={agent.id} aria-label={`${agent.name} permissions`}>
    <summary className={permissions.summary}>
      <Bot size={19} aria-hidden />
      <span><strong>{agent.name}</strong><small>{agent.harness} · {access}</small></span>
      {active && <span className={permissions.current}>{changed ? "Unsaved changes" : `${agent.useWorkspaceAuthority ? "Default · " : ""}${permissionName(effective)}`}</span>}
      <ChevronDown size={16} aria-hidden />
    </summary>
    {active ? <>
      <label className={permissions.inherit}>
        Use organization defaults
        <input type="checkbox" role="switch" checked={inherit} disabled={!editable || pending}
          onChange={event => { setInherit(event.target.checked); setError(""); onSaved(""); }} />
      </label>
      {!inherit && <AgentPermissions value={authority} onChange={next => { setAuthority(next); setError(""); onSaved(""); }} disabled={!editable || pending} />}
      <div className={permissions.footer}>
        <p>Changes take effect on the agent’s next request.</p>
        {editable && <div className={permissions.actions}>
          {changed && <button type="button" className={permissions.reset} disabled={pending} onClick={() => { setAuthority(agent.authority); setInherit(!!agent.useWorkspaceAuthority); setError(""); }}>Cancel</button>}
          <button className={styles.primary} disabled={pending || !changed} onClick={() => void update()}>{pending ? "Saving…" : "Save permissions"}</button>
        </div>}
      </div>
    </> : <p className={permissions.footer}>Reconnect this agent from <Link href="/app/agents">Your agents</Link>.</p>}
    {error && <p role="alert" className={`${styles.notice} ${styles.error}`}>{error}</p>}
  </details>;
}

export default function AgentSettingsPage() {
  const { data, error, loading, retry } = useWorkspace();
  const [notice, setNotice] = useState("");
  const agents = data?.installations.filter(agent => agent.harness !== "canter-hosted") ?? [];
  const editable = data?.workspace.role === "owner";
  return <SettingsShell active="Agents" title="Agent permissions" pageTitle="Agent permissions" description="Choose when agents can make changes in this organization.">
    {notice && <p className={styles.notice} role="status">{notice}</p>}
    {loading ? <p role="status">Loading agents…</p> : error ? <p role="alert" className={`${styles.notice} ${styles.error}`}>Couldn’t load agents. <button onClick={retry}>Try again</button></p> : data ? <>
      {!editable && <p className={styles.notice}>Only organization owners can change agent permissions.</p>}
      <WorkspaceDefaults key={`${data.workspace.id}:${JSON.stringify(data.workspace.agentAuthority)}`} workspaceId={data.workspace.id} value={data.workspace.agentAuthority} editable={editable} refresh={retry} onSaved={setNotice} />
      <section className={styles.section} aria-label="Individual agents">
        <div className={permissions.heading}>
          <h2>Individual agents</h2>
          <Link href="/app/agents">View agents <ArrowUpRight size={14} aria-hidden /></Link>
        </div>
        {agents.length ? agents.map(agent => <AgentAccess key={`${agent.id}:${JSON.stringify(agent.authority)}:${agent.useWorkspaceAuthority}:${agent.revokedAt}`} agent={agent} defaults={data.workspace.agentAuthority} editable={editable} refresh={retry} onSaved={setNotice} />) :
          <div className={`${permissions.card} ${permissions.empty}`}>
            <Bot size={22} strokeWidth={1.6} aria-hidden />
            <span>No agents connected</span>
            {editable && <ConnectAgentButton className={styles.button}><Plus size={15} aria-hidden />Connect agent</ConnectAgentButton>}
          </div>}
      </section>
    </> : null}
  </SettingsShell>;
}

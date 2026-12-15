"use client";
import Link from "next/link";
import { useState, type FormEvent } from "react";
import { SettingsShell, SettingRow } from "@/components/settings-shell";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { CopyValue } from "@/components/copy-value";
import { useWorkspace } from "@/components/workspace-context";
import { canterFetch, type Workspace } from "@/lib/canter-api";
import { workspaceDisplayName } from "@/lib/workspace-selection";
import styles from "@/components/settings.module.css";

function OrganizationName({ workspace, onRenamed }: { workspace: Workspace; onRenamed: () => void }) {
  const [name, setName] = useState(workspace.name);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  async function rename(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    setPending(true); setError(""); setSaved(false);
    try { await canterFetch(`/workspaces/${encodeURIComponent(workspace.id)}`, { method: "PATCH", body: JSON.stringify({ name }) }); setSaved(true); onRenamed(); }
    catch (cause) { setError(cause instanceof Error ? cause.message : "Couldn’t rename this organization."); }
    finally { setPending(false); }
  }
  if (workspace.role !== "owner") return <>{workspaceDisplayName(workspace.name)}</>;
  return <form onSubmit={rename} className={styles.inlineForm}>
    <input type="text" required maxLength={64} aria-label="Organization name" value={name} onChange={event => { setName(event.target.value); setSaved(false); }} />
    <button disabled={pending || !name.trim() || name === workspace.name}>{pending ? "Saving…" : "Rename"}</button>
    {saved ? <span role="status">Saved.</span> : null}
    {error ? <span role="alert">{error}</span> : null}
  </form>;
}

export default function GeneralSettingsPage() {
  const { data, error, retry } = useWorkspace();
  return <SettingsShell active="General" title="General">
    {error ? <p className={styles.notice} role="alert">{String(error)}</p> : null}
    <section className={styles.section}><h2>Organization</h2><div className={styles.card}>
      <SettingRow title="Name">{data ? <OrganizationName workspace={data.workspace} onRenamed={retry} /> : "Loading…"}</SettingRow>
      <SettingRow title="Your role">{data?.workspace.role ?? "—"}</SettingRow>
      <SettingRow title="Organization ID"><CopyValue value={data?.workspace.id} label="Organization ID" /></SettingRow>
    </div></section>
    <section className={styles.section}><h2>Resources & access</h2><div className={styles.card}>
      {([
        ["secrets", "lock", "Shared secrets"],
        ["people", "profile", "People"],
        ["agent", "agent", "Agent access"],
      ] as const).map(([path, icon, label]) =>
        <Link key={path} href={`/app/settings/${path}`} className={styles.shortcut}>
          <WorkspaceIcon name={icon} width="18" height="18" />{label}
          <WorkspaceIcon name="chevron" width="16" height="16" />
        </Link>
      )}
    </div></section>
  </SettingsShell>;
}

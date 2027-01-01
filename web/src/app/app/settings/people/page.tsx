"use client";
import Link from "next/link";
import { SettingsShell, SettingRow } from "@/components/settings-shell";
import { OrganizationPeople } from "@/components/organization-people";
import { useWorkspace } from "@/components/workspace-context";
import styles from "@/components/settings.module.css";
export default function PeopleSettingsPage() {
  const { data, error } = useWorkspace();
  const viewer = data?.workspace.role === "viewer";
  return <SettingsShell active="People" title="People" description={viewer ? "See who belongs to this organization." : "Invite teammates and manage their roles."}>
    {error ? <p className={styles.notice} role="alert">{String(error)}</p> : null}
    {data ? <OrganizationPeople settings workspaceId={data.workspace.id} /> : null}
    <section className={styles.section}><div className={styles.card}>
      <SettingRow title="Agent access" description={viewer ? "See what connected agents can do." : "Manage what connected agents can do."}><Link className={styles.button} href="/app/settings/agent">{viewer ? "View permissions" : "Manage agents"}</Link></SettingRow>
    </div></section>
  </SettingsShell>;
}

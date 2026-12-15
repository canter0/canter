"use client";
import { useState, type ReactNode } from "react";
import { SandboxSelect } from "./sandbox-controls";
import { useWorkspace } from "./workspace-context";
import { selectWorkspace, workspaceDisplayName } from "@/lib/workspace-selection";
import styles from "./sandbox-shell.module.css";

export function SandboxShell({ children }: { children: ReactNode }) {
  return <div className={styles.page}>{children}</div>;
}

export function SandboxOrganization() {
  const { data } = useWorkspace();
  const [switching, setSwitching] = useState("");
  const [switchError, setSwitchError] = useState("");
  const workspaces = data?.workspaces ?? (data ? [data.workspace] : []);

  async function chooseWorkspace(id: string) {
    if (switching || !id || id === data?.workspace.id) return;
    try {
      setSwitchError("");
      setSwitching(id);
      await selectWorkspace(id);
      // A fresh document drops the previous organisation's in-memory caches
      // and scoped state; drafts stay under their workspace-scoped keys.
      window.location.assign(new URL("/app/sandboxes", window.location.origin).href);
    } catch (cause) {
      setSwitching("");
      setSwitchError(cause instanceof Error ? cause.message : "Couldn’t switch organisations. Try again.");
    }
  }

  if (workspaces.length < 2) return null;
  return <div className={styles.organization}>
    <SandboxSelect
      label="Organisation"
      searchLabel="Find organisation"
      className={styles.orgSwitch}
      value={switching || (data?.workspace.id ?? "")}
      disabled={!data || !!switching}
      onChange={id => void chooseWorkspace(id)}
      options={workspaces.map(workspace => ({
        value: workspace.id,
        label: `${workspaceDisplayName(workspace.name)}${switching === workspace.id ? " — opening…" : ""}`,
      }))}
    />
    {switchError && <p role="alert">{switchError}</p>}
  </div>;
}

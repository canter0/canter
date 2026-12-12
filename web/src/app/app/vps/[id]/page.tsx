"use client";

import { useParams, useSearchParams } from "next/navigation";
import { AppShell } from "@/components/app-shell";
import { VPSReview } from "@/components/vps-review";
import { useWorkspace } from "@/components/workspace-context";
import styles from "@/components/workspace.module.css";

export default function VPSPage() {
  const { id } = useParams<{ id: string }>();
  const workspace = useSearchParams().get("workspace");
  const { data } = useWorkspace();
  return <AppShell active="System" pageTitle="Server access"><section className={styles.contentPage}>
    {!data ? <p role="status">Loading workspace…</p> :
      workspace !== data.workspace.id ? <p role="alert">Switch to the workspace where you requested this server, then run the command again.</p> :
        <VPSReview key={`${workspace}:${id}`} workspaceId={workspace} id={id} pairing />}
  </section></AppShell>;
}

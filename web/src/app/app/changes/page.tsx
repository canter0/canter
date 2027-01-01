"use client";

import { Suspense } from "react";
import { AppShell } from "@/components/app-shell";
import { ActivityView } from "@/components/activity-view";
import { useWorkspace } from "@/components/workspace-context";
import { ContentTransition } from "@/components/site-motion";
import styles from "@/components/workspace.module.css";

function ActivityScreen() {
  const { data } = useWorkspace();
  return <ContentTransition name="canter-activity-content">
    <ActivityView data={data} />
  </ContentTransition>;
}

export default function ActivityPage() {
  return <AppShell active="Changes"><section className={styles.contentPage}>
    <div className={styles.pageHeading} data-motion="reveal"><h1>Activity</h1></div>
    <Suspense><ActivityScreen /></Suspense>
  </section></AppShell>;
}

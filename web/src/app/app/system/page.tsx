"use client";

import Link from "next/link";
import { Rocket, Search } from "@/components/ui-icons";
import { useMemo, useRef, useState } from "react";
import { workspaceActivities, phaseTone, activityLabel, type WorkspaceActivity } from "@/lib/workspace-overview";
import { WorkspaceStart } from "@/components/workspace-start";
import { pullControl } from "@/components/control-pull";
import apps from "./apps.module.css";
import { AppShell } from "@/components/app-shell";
import { DashboardRequestAction } from "@/components/dashboard-request-action";
import { useWorkspace } from "@/components/workspace-context";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { dashboardRequestPrompts } from "@/lib/dashboard-request-prompts";
import styles from "@/components/workspace.module.css";

export default function AppsPage() {
  const { data, resources } = useWorkspace();
  const [search, setSearch] = useState("");
  const { systems, changes, initialDeployments } = data;
  const latest = useMemo(() => {
    const byApp = new Map<string, WorkspaceActivity>();
    for (const item of workspaceActivities({ changes, initialDeployments })) {
      if (!byApp.has(item.system)) byApp.set(item.system, item);
    }
    return byApp;
  }, [changes, initialDeployments]);
  const activityReady = [resources.changes, resources.initialDeployments].every(source => source.loaded && !source.error);
  const query = search.trim().toLowerCase();
  const visible = systems.filter(system => `${system.contract.metadata.name} ${system.contract.spec.intent ?? ""}`.toLowerCase().includes(query));

  const input = useRef<HTMLInputElement>(null);
  function clearSearch() {
    setSearch("");
    input.current?.focus();
  }
  const deploy = <DashboardRequestAction prompt={dashboardRequestPrompts.deployApp} surface={{ kind: "apps" }} label="Deploy an app" className={styles.primaryButton} />;

  return <AppShell active="System"><section className={`${styles.contentPage} ${apps.page}`} onPointerDownCapture={pullControl}>
    <div className={styles.pageHeading} data-motion="reveal">
      <h1>Your apps</h1>
      {systems.length > 0 && deploy}
    </div>
    {systems.length === 0 ? <WorkspaceStart icon={Rocket} title="No apps yet"
        description={data.workspace.role === "viewer" ? "Apps deployed in this organization will appear here." : "Choose a repository in chat and review the deployment plan before it runs."}>
        {deploy}
        <Link href="/app" data-pull draggable={false}>New conversation</Link>
      </WorkspaceStart>
    : <>
      <div className={apps.search}>
        <WorkspaceIcon name="search" width="16" height="16" />
        <input ref={input} aria-label="Search apps" placeholder="Search apps…" value={search} onChange={event => setSearch(event.target.value)}
          onKeyDown={event=>{if (event.key === "Escape" && !event.nativeEvent.isComposing) clearSearch();}}/>
        {search && <button type="button" aria-label="Clear app search" onClick={clearSearch}><WorkspaceIcon name="close" width="15" height="15"/></button>}
      </div>
      {visible.length ? <div className={apps.list}>
        {visible.map(system => {
          const count = system.contract.spec.services?.length ?? 0;
          const name = system.contract.metadata.name;
          const item = activityReady && latest.get(name);
          return <article key={name} className={apps.app} data-motion="fade" data-motion-card>
            <Link href={`/app/system/${encodeURIComponent(name)}`} className={apps.overview}>
              <span className={apps.icon}><WorkspaceIcon name="apps" width="21" height="21"/></span>
              <div className={apps.info}>
                <h2>{name}</h2>
                {system.contract.spec.intent && <p>{system.contract.spec.intent}</p>}
              </div>
              <span className={apps.meta}>{count} {count === 1 ? "service" : "services"} · Revision {system.revision}</span>
              <WorkspaceIcon name="right" width="16" height="16"/>
            </Link>
            {item && <Link href={item.href} className={apps.latest} aria-label={`Latest ${item.kind.toLowerCase()} for ${name}: ${item.summary}, ${activityLabel(item.phase)}`}>
              <span data-tone={["running", "queued", "applying", "verifying", "compensating"].includes(item.phase) ? "live" : phaseTone(item.phase)}>{activityLabel(item.phase)}</span>
              <span>{item.summary || item.kind}</span>
              <WorkspaceIcon name="external" width={14} height={14} />
            </Link>}
          </article>;
        })}
      </div> : <WorkspaceStart title="No matching apps" description="Try another name or description." icon={Search}>
        <button className={styles.secondaryButton} onClick={clearSearch}>Clear search</button>
      </WorkspaceStart>}
    </>}
  </section></AppShell>;
}

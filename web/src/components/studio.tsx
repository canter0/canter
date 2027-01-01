"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { ciJobActive, ciJobStateText, type CIOverview } from "@/lib/ci";
import { formatMiB, sandboxPhaseText, type SandboxListResponse } from "@/lib/sandboxes";
import { infrastructure, jobHref, type Servers, type StudioItem } from "@/lib/studio";
import { serverSizeName } from "@/lib/studio-create";
import { useWrenResource, workBase } from "@/lib/wren-work";
import { AppShell } from "./app-shell";
import { useWorkspace } from "./workspace-context";
import { StudioCreate, type OpenStudioResource } from "./studio-create";
import { relativeTime } from "@/lib/canter-api";
import { ArrowRight, Check, ChevronRight, GitBranch, Search, SlidersHorizontal, X } from "@/components/ui-icons";
import { MachineArt, MachineScene } from "./machine-art";
import { MachineSurface } from "./machine-surface";
import { StateLabel, types, WorkRow } from "./work-rows";
import styles from "./studio.module.css";

type Machine = StudioItem["kind"];

const products = { sandboxes: "Sandboxes", ci: "CI", vps: "VPS" } as const;

const poll = () => true;

function row(item: StudioItem, workspace: string) {
  const { data } = item;
  switch (item.kind) {
    case "ci":
      return { name: item.data.name || item.data.workflowName, detail: [item.data.repository, item.data.ref].filter(Boolean).join(" · "),
        label: ciJobStateText(item.data), href: jobHref(workspace, item.data) };
    case "sandboxes":
      return { name: data.name, detail: item.data.environment?.repository?.ref || "Linux sandbox", label: item.data.phase === "asleep" ? "Sleeping" : sandboxPhaseText(item.data.phase),
        href: `/app/sandboxes/${encodeURIComponent(data.id)}` };
    case "vps":
      return { name: data.name || "Server", detail: [serverSizeName(item.data), item.data.region,
        `${item.data.vcpus} vCPU · ${formatMiB(item.data.memoryMiB)} · ${item.data.diskGiB} GiB`].filter(Boolean).join(" · "),
        label: item.data.phase === "drafted" ? (item.data.needsDevice ? "Pair computer" : "Review") : item.data.phase,
        href: `/app/vps/${encodeURIComponent(data.id)}?workspace=${encodeURIComponent(workspace)}` };
  }
}

function running(item: StudioItem) {
  if (item.kind === "ci") return ciJobActive(item.data);
  return ["ready", "running", "starting", "waking", "provisioning", "creating"].includes(item.data.phase);
}

function WorkList({ items, serversOnly = false }: { items: StudioItem[]; serversOnly?: boolean }) {
  const { data: { workspace } } = useWorkspace();
  const [limit, setLimit] = useState(20);
  const [filter, setFilter] = useState<typeof types[number]>("All");
  const [query, setQuery] = useState("");
  const [live, setLive] = useState(false);
  const [selected, setSelected] = useState("");
  const matches = items.filter(item => {
    if ((filter !== "All" && filter !== products[item.kind]) || (live && !running(item))) return false;
    const { name, detail, label } = row(item, workspace.id);
    return [name, detail, label].join(" ").toLowerCase().includes(query.trim().toLowerCase());
  });
  const visible = matches.slice(0, limit);
  const current = visible.find(item => item.kind + item.data.id === selected);
  const detail = current && row(current, workspace.id);
  const panel = useRef<HTMLElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const href = detail?.href;
  useEffect(() => {
    if (!href) return;
    panel.current?.focus({ preventScroll: true });
    panel.current?.scrollIntoView({ block: "nearest" });
  }, [href]);
  function closeDetails() {
    setSelected("");
    requestAnimationFrame(() => trigger.current?.focus());
  }
  function changeFilter(filter: typeof types[number]) {
    setFilter(filter);
    setLimit(20);
    setSelected("");
  }
  return <>
    <div className={styles.toolbar}>
      {!serversOnly && <div className={styles.tabs} role="group" aria-label="Filter by product">
        {types.map(type => <button key={type} type="button" aria-pressed={filter === type} onClick={() => changeFilter(type)}>{type}</button>)}
      </div>}
      <div className={styles.find}>
        <label><Search /><input type="search" placeholder={serversOnly ? "Find a server" : "Filter resources"} aria-label="Filter resources" value={query}
          onChange={event => { setQuery(event.target.value); setSelected(""); }} /></label>
        <button type="button" title="Running only" aria-label="Running only" aria-pressed={live} onClick={() => { setLive(!live); setSelected(""); }}>
          {live ? <Check /> : <SlidersHorizontal />}
        </button>
      </div>
    </div>
    <div className={styles.columns} data-inspect={!!detail || undefined}>
      <div className={styles.list}>
        {visible.map(item => {
          const entry = row(item, workspace.id);
          const key = item.kind + item.data.id;
          return <div key={key} className={styles.item} data-current={current === item || undefined}>
            <Link href={entry.href} prefetch={false}>
              <WorkRow item={{ title: entry.name, type: products[item.kind], detail: entry.detail, state: entry.label, time: item.at ? relativeTime(item.at) : "" }} />
            </Link>
            <button type="button" aria-label={`Details for ${entry.name}`} title="Show details" aria-expanded={current === item} onClick={event => {
              trigger.current = event.currentTarget;
              setSelected(current === item ? "" : key);
            }}>
              <ChevronRight />
            </button>
          </div>;
        })}
        {!matches.length && <div className={styles.noMatches}>No matches
          <button type="button" onClick={() => { changeFilter("All"); setLive(false); setQuery(""); }}>Clear filters</button>
        </div>}
        {matches.length > limit && <button type="button" className={styles.more} onClick={() => setLimit(l => l + 20)}>Show more</button>}
      </div>
      {current && detail && <aside ref={panel} tabIndex={-1} className={styles.detail} key={detail.href} aria-label="Resource details" onKeyDown={event => {
        if (event.key === "Escape") closeDetails();
      }}>
        <header>{products[current.kind]}<button type="button" aria-label="Close details" onClick={closeDetails}><X /></button></header>
        <div className={styles.inspectorArt}><MachineArt kind={current.kind} active={running(current)} /></div>
        <h2>{detail.name}</h2>
        <StateLabel state={detail.label} />
        <p>{current.kind === "ci" && <GitBranch />}{detail.detail}</p>
        {current.at && <time dateTime={current.at}>{new Date(current.at).toLocaleString()}</time>}
        {current.kind === "sandboxes" && current.data.hasCheckpoint && <p>Checkpoint saved</p>}
        <Link className={styles.plan} href={detail.href}>Open {current.kind === "ci" ? "job" : current.kind === "vps" ? "server" : "sandbox"} <ArrowRight /></Link>
      </aside>}
    </div>
  </>;
}

const descriptions = { sandboxes: "Run a project in a Linux workspace.", ci: "Run your GitHub Actions workflows.", vps: "Set up a private server." };

export function Studio() {
  const { data: { workspace } } = useWorkspace();
  const openResource = useRef<OpenStudioResource>(null);
  const base = workBase(workspace.id);
  const boxes = useWrenResource<SandboxListResponse>(base + "/sandboxes", 20000, poll);
  const ci = useWrenResource<CIOverview>(base + "/ci", 20000, poll);
  const vps = useWrenResource<Servers>(base + "/vps", 20000, poll);
  const work = infrastructure(ci.data?.jobs ?? [], boxes.data?.sandboxes ?? [], vps.data?.servers ?? []);
  const queries = { sandboxes: boxes, ci, vps };
  const failed = Object.values(queries).filter(q => q.error);
  const loading = Object.values(queries).some(q => q.loading);
  return <AppShell active="Studio" pageTitle="Overview"
    workspaceCommands={workspace.role === "owner" || workspace.role === "operator" ? [
      { id: "new-sandbox", title: "New sandbox", icon: "sandbox", run: () => openResource.current?.("sandbox") },
      { id: "new-vps", title: "New VPS", icon: "serverStack", run: () => openResource.current?.("vps") },
    ] : []}>
    <section className={styles.page} aria-labelledby="studio-name">
      <header className={styles.heading}>
        <h1 id="studio-name">{workspace.name === "default" ? "Personal workspace" : workspace.name}</h1>
        <StudioCreate kind="overview" boxes={boxes} servers={vps} openResource={openResource} />
      </header>
      {!!failed.length && <p className={styles.notice} role="status">Some resources couldn’t refresh. <button onClick={() => failed.forEach(q => q.refresh())}>Retry</button></p>}
      {work.length ? <WorkList items={work} /> : loading ? <p className={styles.notice} role="status">Loading resources…</p> :
        <nav className={styles.products} aria-label="Infrastructure">
          {(Object.keys(products) as Machine[]).map(kind =>
            <Link key={kind} href={`/app/${kind}`} className={styles.product} data-kind={kind}>
              <MachineSurface className={styles.illustration}><MachineArt kind={kind} /></MachineSurface>
              <h2>{products[kind]}<ArrowRight /></h2>
              <p>{descriptions[kind]}</p>
            </Link>
          )}
        </nav>}
    </section>
  </AppShell>;
}

export function ServerList() {
  const { data: { workspace } } = useWorkspace();
  const vps = useWrenResource<Servers>(workBase(workspace.id) + "/vps", 20000, poll);
  const servers = infrastructure([], [], vps.data?.servers ?? []);
  const empty = !servers.length && !!vps.data && !vps.error;
  const canCreate = workspace.role === "owner" || workspace.role === "operator";
  return <AppShell active="Studio" pageTitle="VPS">
    <section className={styles.page} aria-label="Virtual private servers">
      <header className={styles.heading}>
        <h1>VPS</h1>
        {!empty && <StudioCreate kind="vps" servers={vps} />}
      </header>
      {vps.error && <p className={styles.notice} role="status">Couldn’t refresh servers. <button onClick={vps.refresh}>Retry</button></p>}
      {vps.loading && <p role="status" className={styles.notice}>Loading servers…</p>}
      {servers.length ? <WorkList items={servers} serversOnly /> : empty && <div className={styles.empty}>
        <MachineScene kind="vps" />
        <h2>{canCreate ? "Create your first server" : "No servers yet"}</h2>
        <p>{canCreate ? "Choose a size and pair your computer. You’ll see the price before you approve." : "An owner or operator can create a VPS here."}</p>
        <StudioCreate kind="vps" servers={vps} />
      </div>}
    </section>
  </AppShell>;
}

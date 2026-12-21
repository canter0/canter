"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { JobLinkWorkspace } from "@/components/job-link-workspace";
import { ProductTour } from "@/components/product-tour";
import { AppShell } from "@/components/app-shell";
import { useWorkspace } from "@/components/workspace-context";
import { useRequestScope } from "@/components/use-request-scope";
import { ArrowLeft, Check, GitBranch, Server, TriangleAlert } from "lucide-react";
import { ProviderIcon } from "@/components/provider-icon";
import { CiJobList, CiNavigation } from "./ci-jobs";
import { CiJobDetail } from "./ci-job-detail";
import { CIStarter, CiRunners, CiSettings } from "./ci-settings";
import { CanterAPIError, canterFetch, type Workspace } from "@/lib/canter-api";
import { existingCIPath, freePeriodText, safeGitHubURL, type CIExistingInstallation, type CIJob, type CIOverview } from "@/lib/ci";
import styles from "@/components/workspace.module.css";
import ci from "./ci.module.css";

export default function CiPage() {
  const { data, error, loading } = useWorkspace();
  const productName = data?.products?.find(product => product.id === "ci")?.name ?? "CI";
  if (!data) return <AppShell active="CI" sidebarContent={close => <CiNavigation onNavigate={close} />} pageTitle="CI"><section className={styles.contentPage}>
    <p role={error ? "alert" : "status"}>{loading ? "Loading CI…" : "Couldn’t load this organization."}</p>
  </section></AppShell>;
  return <Suspense fallback={<AppShell active="CI" sidebarContent={close => <CiNavigation onNavigate={close} />} pageTitle={productName}><p role="status">Loading CI…</p></AppShell>}><CiDashboard key={data.workspace.id} workspace={data.workspace} memberships={data.workspaces} productName={productName} /></Suspense>;
}

function CiDashboard({ workspace, memberships, productName }: { workspace: Workspace; memberships?: Workspace[]; productName: string }) {
  const { signal: requestSignal } = useRequestScope();
  const writer = workspace.role === "owner" || workspace.role === "operator";
  const owner = workspace.role === "owner";
  const [overview, setOverview] = useState<CIOverview | null>(null);
  const [loadError, setLoadError] = useState("");
  const params = useSearchParams();
  const selected = params.get("job");
  const requestedWorkspace = params.get("workspace");
  const linkedElsewhere = Boolean(selected && requestedWorkspace && requestedWorkspace !== workspace.id);
  const repository = params.get("repository") ?? "";
  const status = params.get("status") ?? "";
  const line = params.get("line");
  const anchor = line && /^\d{1,7}$/.test(line) ? Number(line) : undefined;
  const tab = params.get("view");
  const view = !selected && (tab === "settings" || tab === "runners") ? tab : "jobs";

  function href(changes: Record<string, string | null>) {
    const search = new URLSearchParams(params.toString());
    for (const [key, value] of Object.entries(changes)) {
      if (value) search.set(key, value);
      else search.delete(key);
    }
    return search.size ? `/app/ci?${search}` : "/app/ci";
  }

  function setUrl(changes: Record<string, string | null>) {
    const path = href(changes);
    if (path !== window.location.pathname + window.location.search) window.history.pushState(null, "", path);
  }

  const [jobFilter, setJobFilter] = useState("");
  const [connecting, setConnecting] = useState(false);
  const [existing, setExisting] = useState<{ install: CIExistingInstallation; path: string; github: string } | null>(null);
  const [connectError, setConnectError] = useState("");
  const loadSequence = useRef(0);
  const base = `/workspaces/${encodeURIComponent(workspace.id)}/ci`;

  const load = useCallback(async () => {
    const signal = requestSignal();
    if (signal.aborted || linkedElsewhere) return;
    const sequence = ++loadSequence.current;
    try {
      const next = await canterFetch<CIOverview>(base, { signal });
      if (signal.aborted || sequence !== loadSequence.current) return;
      setOverview(next);
      setLoadError("");
    } catch (cause) {
      if (signal.aborted || sequence !== loadSequence.current) return;
      if (cause instanceof CanterAPIError && [401, 403, 404].includes(cause.status)) setOverview(null);
      setLoadError(cause instanceof Error ? cause.message : "Couldn’t load CI.");
    }
  }, [base, linkedElsewhere, requestSignal]);

  useEffect(() => {
    queueMicrotask(() => void load());
    const interval = window.setInterval(() => void load(), 10000);
    return () => window.clearInterval(interval);
  }, [load]);

  const applyJob = useCallback((updated: CIJob) => {
    setOverview(current => current ? { ...current, jobs: current.jobs.map(job => job.id === updated.id ? updated : job) } : current);
  }, []);

  async function connectGitHub() {
    const signal = requestSignal();
    if (signal.aborted || !owner || connecting) return;
    setConnecting(true);
    setConnectError("");
    try {
      const result = await canterFetch<{ url: string; existing?: CIExistingInstallation }>(`${base}/github/connect`, { method: "POST", signal });
      if (signal.aborted) return;
      const url = safeGitHubURL(result.url);
      if (!url) {
        setConnectError("The server returned an unexpected GitHub connect URL.");
        return;
      }
      if (result.existing && !overview?.installations.length) {
        const path = existingCIPath(url, result.existing);
        if (path) { setExisting({ install: result.existing, path, github: url }); return; }
      }
      window.location.assign(url);
    } catch (cause) {
      if (!signal.aborted) setConnectError(cause instanceof Error ? cause.message : "Couldn’t start the GitHub connection.");
    } finally {
      if (!signal.aborted) setConnecting(false);
    }
  }

  if (linkedElsewhere && requestedWorkspace) return <AppShell active="CI" pageTitle={productName} sidebarContent={close => <CiNavigation onNavigate={close} />}>
    <section className={styles.contentPage}><JobLinkWorkspace id={requestedWorkspace} memberships={memberships} /></section>
  </AppShell>;

  const connected = overview?.enabled && !!overview.installations.length;
  const ready = (id: string) => overview?.features.some(feature => feature.id === id && feature.status === "available") === true;
  const githubReady = ready("github-app");
  const connection = owner ? <>
    {existing && !connected ? <div role="status" className={ci.installChoice}>
      <p>Connect {existing.install.selection === "all" ? "all repositories" : "selected repositories"} from @{existing.install.owner} to {workspace.name}?</p>
      <button className={styles.primaryButton} onClick={() => window.location.assign(existing.path)}>Connect installation</button>
      <button className={styles.secondaryButton} onClick={() => window.location.assign(existing.github)}>Manage on GitHub</button>
    </div> : <button className={connected ? styles.secondaryButton : styles.primaryButton} disabled={connecting || !githubReady} onClick={() => void connectGitHub()}>
      <ProviderIcon provider="github" />{connecting ? "Connecting…" : connected ? "Manage GitHub connection" : "Connect GitHub"}
    </button>}
    {!githubReady && <p role="status">GitHub connections aren’t available yet.</p>}
    {connectError && <p role="alert" className={styles.error}>{connectError}</p>}
  </> : !connected && <p>Ask a workspace owner to connect GitHub.</p>;

  return <AppShell active="CI" pageTitle={productName} sidebarContent={close => <>
    <CiNavigation onNavigate={close} view={view} repository={repository} jobs={connected ? overview.jobs : []} />
    {overview && <ProductTour key={workspace.id} product="CI" pricing={overview.pricing} onOpen={close} />}
  </>}>
    <section className={ci.page} key={selected ? `job-${selected}` : view} data-motion="reveal">
      {loadError && <div role="alert" className={styles.error}>{loadError} <button onClick={() => void load()}>Try again</button></div>}
      {!overview ? !loadError && <p role="status" className={styles.loading}>Loading CI…</p> : <>
        {connected && !overview.pool.ready && view !== "runners" && !selected && <div className={ci.warning} role="alert">
          <TriangleAlert size={16} />Jobs can’t start until the runner pool is ready. Keep required checks on your current runners.
          <Link href="/app/ci?view=runners">View runners</Link>
        </div>}
        {view === "runners" ? <CiRunners overview={overview} loadError={loadError} /> :
          view === "settings" ? <CiSettings base={base} overview={overview} owner={owner} connection={connection}
            overrunReady={ready("paid-overrun")} cacheReady={ready("cache")}
            onSaved={settings => {
              setOverview(current => current ? { ...current, settings, starterWorkflow: undefined, paidOverrunActive: settings.paidOverrunEnabled ? undefined : false } : current);
              void load();
            }} /> :
          !connected ? <CiSetup connection={connection} freeSeconds={overview.pricing.freeSecondsPerRun} /> :
          selected ? <>
            <Link className={ci.back} href={href({ job: null, workspace: null, line: null, view: null })}><ArrowLeft size={15} />Recent jobs</Link>
            <CiJobDetail base={base} workspaceId={workspace.id} jobId={selected} anchor={anchor} onAnchor={offset => setUrl({ line: String(offset) })}
              currency={overview.pricing.currency} sizes={overview.pricing.sizes} writer={writer} canAsk={ready("agent-inspect")}
              canCancel={ready("job-cancel")} onJobUpdate={applyJob} />
          </> : !overview.jobs.length ? <>
            <h1>Recent jobs</h1>
            {!loadError && overview.pool.ready && overview.starterWorkflow ? <CIStarter overview={overview} /> : <div className={ci.empty}>
              <Server size={24} />
              <h2>No jobs yet</h2>
              {loadError ? <p>Refresh CI to check runner availability.</p> : overview.pool.ready ?
                <p>Check that a personal repository is connected and the default runner is available.</p> :
                <p>Set <code>runs-on</code> in your GitHub Actions workflow to use a Canter runner after the pool is ready.</p>}
              <Link className={ci.back} href="/app/ci?view=runners">View runner labels</Link>
            </div>}
          </> : <CiJobList jobs={overview.jobs} currency={overview.pricing.currency} query={jobFilter} onSearch={setJobFilter} status={status} repository={repository} onFilter={setUrl}
            hrefForJob={job => href({ job, workspace: workspace.id, line: null, view: null })} />}
      </>}
    </section>
  </AppShell>;
}

function CiSetup({ connection, freeSeconds }: { connection: ReactNode; freeSeconds: number }) {
  return <div className={ci.empty}>
    <div className={ci.pipeline} aria-hidden="true">
      <span><GitBranch size={20} /></span><span><Server size={22} /></span><span><Check size={20} /></span>
    </div>
    <h1>Run GitHub Actions on Canter</h1>
    <p>Connect a personal repository to run your workflows here.{freeSeconds > 0 && <> Each job includes {freePeriodText(freeSeconds)} free.</>}</p>
    {connection}
  </div>;
}

"use client";

import Link from "next/link";
import { useContext, useMemo, useState, useSyncExternalStore, type ReactNode } from "react";
import { Bot, CircleX, BookMarked } from "@/components/ui-icons";
import { agentIsConnected } from "@/lib/canter-api";
import { type CIOverview, type CIJobDetail } from "@/lib/ci";
import { jobHref, latestFailure } from "@/lib/studio";
import { useWrenResource, workBase } from "@/lib/wren-work";
import { CanterSelect } from "./canter-select";
import { ConnectAgentButton } from "./connect-agent-button";
import { workspaceHome, type HomeItem } from "@/lib/activity-timeline";
import { ComposerSessions } from "./session-dots";
import { useWorkspace } from "./workspace-context";
import { WorkspaceIcon } from "./workspace-icon";
import { sessionUpdatedAt } from "./conversation-list";
import styles from "./workspace-home.module.css";

const filters = { overview: "Recent", sessions: "Chats", active: "In progress", review: "Review" };
const poll = () => true;
const stateNames = { running: "In progress", queued: "Queued", review: "Review", failed: "Failed", recent: "" };
const kindIcons = { session: "message", task: "agent", deployment: "apps", change: "changes" } as const;
const noSubscription = () => () => {};

export function WorkspaceHome({ starter, onDraft, onAddRepository, hasDraft }: { onAddRepository: () => void; starter: ReactNode; hasDraft: boolean; onDraft?: (text: string) => void }) {
  const { data, resources, retry, prefetchConversation } = useWorkspace();
  const sessions = useContext(ComposerSessions);
  const [view, setView] = useState<keyof typeof filters>("overview");
  const [limit, setLimit] = useState(5);
  const client = useSyncExternalStore(noSubscription, () => true, () => false);
  const { conversations, workspace, changes, initialDeployments, tasks } = data;
  const work = useMemo(() => workspaceHome({ workspace, conversations, changes, initialDeployments, tasks }),
    [workspace, conversations, changes, initialDeployments, tasks]);
  const sources = [resources.tasks, resources.changes, resources.initialDeployments];
  const failed = sources.some(resource => resource.error);
  const loading = sources.some(resource => !resource.loaded && !resource.error);
  const connected = data.installations?.some(agent => agent.harness !== "canter-hosted" && agentIsConnected(agent));
  const ciBase = workBase(workspace.id) + "/ci";
  const ci = useWrenResource<CIOverview>(data.products?.some(p => p.id === "ci" && p.enabled) ? ciBase : "", 30000, poll);
  const job = ci.data?.jobs && !ci.error ? latestFailure(ci.data.jobs) : undefined;
  const diagnostic = useWrenResource<CIJobDetail>(job ? `${ciBase}/jobs/${encodeURIComponent(job.id)}?logs=range` : "");
  const step = diagnostic.data?.steps?.find(step => step.conclusion === "failure" || step.conclusion === "timed_out");
  const rows = view === "overview" ? [...work.review, ...work.active, ...work.recent.filter(row => row.state === "recent" || row.state === "failed")] : work[view];
  const starting = !work.recent.length && !loading && !failed;
  const waiting = loading && view !== "sessions";
  const reveal = (item: HomeItem) => { if (item.sessionId) prefetchConversation(item.sessionId); };

  return <section className={styles.home} data-starting={starting || undefined} aria-label="Workspace overview" onClick={sessions?.onTabClick} onAuxClick={sessions?.onTabClick}>
    {job && <div className={styles.attention} role="status">
      <CircleX />
      <Link href={jobHref(workspace.id, job)} prefetch={false}>
        <strong>{job.name || job.workflowName} {job.conclusion === "timed_out" ? "timed out" : "failed"}</strong>
        <span>{[job.repository, job.ref, step?.name].filter(Boolean).join(" · ")}</span>
      </Link>
      {onDraft && !hasDraft && <button type="button" onClick={() => onDraft(
        `Investigate the failed GitHub Actions job ${job.githubJobId} in ${job.repository} (run ${job.githubRunId}). Check the logs and the change that triggered it. Explain the cause and suggest a fix before making changes.`
      )}>Investigate</button>}
    </div>}
    {starting ? <div className={styles.first}>
      {onDraft && <button type="button" onClick={onAddRepository}><BookMarked />Add repository</button>}
      {!connected && workspace.role === "owner" ?
        <ConnectAgentButton><Bot />Connect your agent</ConnectAgentButton> :
        <Link href="/app/agents"><Bot />Agents</Link>}
      {starter}
    </div> : <>
      <div className={styles.filters}>
        <CanterSelect inline ariaLabel="Filter work" value={view}
          onChange={value => { setView(value as keyof typeof filters); setLimit(5); }}
          options={Object.entries(filters).map(([value, label]) => {
            const count = value === "review" || value === "active" ? work[value].length : 0;
            return { value, label: count ? `${label} (${count})` : label };
          })} />
      </div>
      {failed && view !== "sessions" && <div role="status" className={styles.notice}>Some activity couldn’t refresh. <button type="button" onClick={retry}>Retry</button></div>}
      {waiting ? <div className={styles.pending} role="status">
        <span className="sr-only">Checking activity…</span><div /><div /><div />
      </div> : <div key={view} className={styles.list}>
        {rows.slice(0, limit).map(item => <Link key={item.href} href={item.href} prefetch={false} className={styles.row} title={item.title}
          onFocus={() => reveal(item)} onPointerEnter={() => reveal(item)} onTouchStart={() => reveal(item)} data-state={item.state}>
          <WorkspaceIcon name={kindIcons[item.kind]} width={18} height={18} />
          <span className={styles.title}>{item.title}</span>
          <span className={styles.context}>{item.context === "Conversation" ? null : item.context}</span>
          {stateNames[item.state] ? <span className={styles.state}>{stateNames[item.state]}</span> :
            client && item.at && Number.isFinite(Date.parse(item.at)) && <time dateTime={item.at} title={new Date(item.at).toLocaleString()}>{sessionUpdatedAt(item.at)}</time>}
          <WorkspaceIcon name="right" width={14} height={14} />
        </Link>)}
        {!rows.length && <p role="status" className={styles.notice}>{view === "sessions" ? "Your conversations will appear here." :
          failed ? "Activity is incomplete." : view === "review" ? "No changes waiting for review." : "No active conversations, tasks or changes."}</p>}
        {rows.length > limit && <button className={styles.more} type="button" onClick={event => {
          const list = event.currentTarget.parentElement;
          setLimit(value => value + 10);
          if (event.detail === 0) requestAnimationFrame(() => list?.querySelectorAll("a")[limit]?.focus());
        }}>
          Show more <WorkspaceIcon name="down" width={14} height={14} /></button>}
      </div>}
      {starter && <div className={styles.offer}>{starter}</div>}
    </>}
  </section>;
}

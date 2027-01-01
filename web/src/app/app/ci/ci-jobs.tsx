import Link from "next/link";
import { Ban, BookMarked, Check, ChevronRight, CircleDashed, LockKeyhole, CircleHelp, Clock3, GitBranch, LoaderCircle, Search, Server, Settings2, Workflow, X } from "@/components/ui-icons";
import { StatusFilters } from "@/components/status-filters";
import { CanterSelect } from "@/components/canter-select";
import { MotionNav } from "@/components/motion-nav";
import { relativeTime } from "@/lib/canter-api";
import { ciStateText, filterCIFJobs, formatDurationSeconds, formatMoneyMicros, type CIJob } from "@/lib/ci";
import styles from "@/components/workspace.module.css";
import ci from "./ci.module.css";

const views = [
  { id: "jobs", name: "Recent jobs", icon: Workflow, href: "/app/ci" },
  { id: "runners", name: "Runners", icon: Server, href: "/app/ci?view=runners" },
  { id: "settings", name: "CI settings", icon: Settings2, href: "/app/ci?view=settings" },
];

function statusKind(state: string) {
  switch (state) {
    case "success": case "passed": return "success";
    case "failure": case "failed": case "timed_out": case "action_required": return "failure";
    case "in_progress": case "running": case "started": return "running";
    case "queued": case "requested": case "waiting": case "pending": return "queued";
    case "cancelled": case "canceled": return "cancelled";
    case "skipped": case "neutral": return "skipped";
    default: return "unknown";
  }
}

const outcomeTones = { failure: "bad", running: "live", queued: "waiting", success: "good", cancelled: undefined, skipped: undefined, unknown: undefined } as const;
const stateIcons = { success: Check, failure: X, running: LoaderCircle, queued: Clock3, cancelled: Ban, skipped: CircleDashed, unknown: CircleHelp };

export function StatusIcon({ state }: { state: string }) {
  const kind = statusKind(state);
  const Icon = stateIcons[kind];
  const label = ciStateText(state);
  return <span className={ci.statusIcon} data-kind={kind} role="img" aria-label={label} title={label}>
    <Icon aria-hidden="true" />
  </span>;
}

export function branchName(ref: string) {
  return ref.replace(/^refs\/(heads|tags)\//, "") || "—";
}

export function createdAgo(date: string) {
  const age = relativeTime(date);
  if (age === "now" || age === "never") return age;
  return `${age === "1 days" ? "1 day" : age} ago`;
}

export function CiNavigation({ view = "jobs", jobs = [], repository = "", onNavigate }: {
  view?: string; jobs?: CIJob[]; repository?: string; onNavigate: () => void;
}) {
  const histories = new Map<string, string[]>();
  for (const job of jobs) {
    if (!job.repository) continue;
    const history = histories.get(job.repository) ?? [];
    if (history.length < 10) history.push(job.conclusion || job.status);
    histories.set(job.repository, history);
  }
  return <MotionNav name="ci" label="Continuous integration" className={`${styles.navigation} ${ci.navigation}`}>
    <h2>Continuous integration</h2>
    {views.map(({ id, name, icon: Icon, href }) => <Link onNavigate={onNavigate} key={id} href={href} prefetch={false}
      aria-label={name} title={name} className={styles.navLink} aria-current={view === id && !(id === "jobs" && histories.has(repository)) ? "page" : undefined}>
      <Icon aria-hidden="true" /><span>{name}</span>
    </Link>)}
    {histories.size > 0 && <div className={ci.repos}>
      <h2>Repositories</h2>
      {[...histories.keys()].sort().map(name => {
        const history = histories.get(name)!.slice().reverse();
        return <Link onNavigate={onNavigate} key={name} href={`/app/ci?repository=${encodeURIComponent(name)}`} prefetch={false} title={name}
          className={styles.navLink} aria-current={view === "jobs" && repository === name ? "page" : undefined}>
          <BookMarked aria-hidden="true" /><span className={ci.truncate}>{name}</span>
          <span className={ci.history} role="img" aria-label={`Recent jobs, oldest first: ${history.map(ciStateText).join(", ")}`}
            title={history.map(ciStateText).join(" · ")}>
            {history.map((state, index) => <i key={index} data-kind={statusKind(state)} />)}
          </span>
        </Link>;
      })}
    </div>}
  </MotionNav>;
}

export function CiJobList({ jobs, currency, query, onSearch, repository, status, onFilter, hrefForJob }: {
  jobs: CIJob[]; currency: string; query: string; onSearch: (query: string) => void; repository: string; status: string;
  onFilter: (fields: { repository?: string; status?: string }) => void;
  hrefForJob: (id: string) => string;
}) {
  const repositories = [...new Set([repository, ...jobs.map(job => job.repository)].filter(Boolean))].sort();
  const statuses = [...new Set([status, ...jobs.map(job => job.conclusion || job.status)].filter(Boolean))].sort();
  const matches = filterCIFJobs(jobs, query).filter(job => !repository || job.repository === repository);
  const visible = matches.filter(job => !status || (job.conclusion || job.status) === status);
  const counts = new Map<string, number>();
  for (const job of matches) {
    const state = job.conclusion || job.status;
    counts.set(state, (counts.get(state) ?? 0) + 1);
  }
  const priority = ["failure", "running", "queued", "success", "cancelled", "skipped", "unknown"];
  statuses.sort((a, b) => priority.indexOf(statusKind(a)) - priority.indexOf(statusKind(b)));
  return <>
    <header className={ci.jobsHeader}>
      <h1>Recent jobs</h1>
      <div className={ci.filters}>
        <label className={ci.search}>
          <Search size={15} aria-hidden="true" />
          <input aria-label="Filter recent jobs" placeholder="Search jobs…" type="search" value={query} onChange={event => onSearch(event.target.value)} />
        </label>
        <CanterSelect ariaLabel="Repository" value={repository} onChange={repository => onFilter({ repository })}
          options={[{ value: "", label: <span className={ci.option}><BookMarked size={14} />All repositories</span> },
            ...repositories.map(name => ({ value: name, label: name }))]} />
      </div>
    </header>
    {repository && <div className={ci.scope}>
      <BookMarked size={14} aria-hidden="true" /><strong>{repository}</strong>
      <button type="button" aria-label="Show all repositories" onClick={() => onFilter({ repository: "" })}><X size={14} /></button>
    </div>}
    <StatusFilters label="Filter by job status" value={status} onChange={status => onFilter({ status })}
      options={[{ value: "", label: "All", count: matches.length }, ...statuses.map(state => ({
        value: state, label: ciStateText(state), count: counts.get(state) ?? 0, tone: outcomeTones[statusKind(state)],
      }))]} />
    {visible.length > 0 ? <>
      <div className={ci.columns} aria-hidden="true">
        <span>Job</span><span>Repository</span><span>Branch</span><span>Duration</span><span>Created</span>
      </div>
      <ul className={ci.jobList} aria-label="Recent jobs">
        {visible.map(job => <li key={job.id}>
          <Link href={hrefForJob(job.id)} prefetch={false} className={ci.jobRow}>
            <StatusIcon state={job.conclusion || job.status} />
            <span className={ci.jobTitle}>
              <strong className={ci.truncate} title={job.name}>{job.name || job.workflowName || "Untitled job"}</strong>
              {job.name && job.workflowName && job.workflowName !== job.name && <span className={ci.truncate} title={job.workflowName}>{job.workflowName}</span>}
              {job.billingPending ? <span>Usage pending settlement</span> : job.billableSeconds > 0 ?
                <span>{formatDurationSeconds(job.billableSeconds)} billable · {formatMoneyMicros(job.costMicros, currency)}</span> : null}
            </span>
            <span className={`${ci.repository} ${ci.truncate}`} title={job.repository}>{job.repository}</span>
            <span className={ci.branch} title={`${job.ref} · ${job.headSha}`}>
              <GitBranch size={14} aria-hidden="true" /><span className={ci.truncate}>{branchName(job.ref)}</span>
              {job.headSha && <code>{job.headSha.slice(0, 7)}</code>}
            </span>
            <span className={ci.duration} aria-label={`Duration: ${formatDurationSeconds(job.elapsedSeconds)}`}>{!job.startedAt && !job.elapsedSeconds ? "—" : formatDurationSeconds(job.elapsedSeconds)}</span>
            <time dateTime={job.createdAt} title={new Date(job.createdAt).toLocaleString()}>{createdAgo(job.createdAt)}</time>
            <ChevronRight size={15} className={ci.arrow} aria-hidden="true" />
          </Link>
        </li>)}
      </ul>
      <p className={ci.visibility}><LockKeyhole size={12} aria-hidden="true" />Private jobs follow your GitHub repository access.</p>
    </> : <div className={ci.empty} role="status">
      <Search size={24} /><h2>No matching jobs</h2>
      <button className={styles.secondaryButton} onClick={() => { onSearch(""); onFilter({ repository: "", status: "" }); }}>Clear filters</button>
    </div>}
  </>;
}

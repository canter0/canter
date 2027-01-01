import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { ResourceIcon } from "@/components/work-rows";
import { Clock3, ExternalLink, GitBranch, Sparkles, Terminal } from "@/components/ui-icons";
import { ProviderIcon } from "@/components/provider-icon";
import { useRequestScope } from "@/components/use-request-scope";
import { CanterAPIError, canterFetch, relativeTime } from "@/lib/canter-api";
import { formatBytes } from "@/lib/sandboxes";
import {
  ciJobActive, ciJobStateText, ciSizeLabel, ciStateText, ciRunnerEvidenceRows, ciLogCollectionNotice,
  formatDurationSeconds, formatMoneyMicros, formatReportedDurationMs, formatRatePerMinute,
  metricText, safeGitHubURL, shortSha, type CIJob, type CIJobDetail, type CIPricingSize,
} from "@/lib/ci";
import styles from "@/components/workspace.module.css";
import { branchName, createdAgo, StatusIcon } from "./ci-jobs";
import { CiLogReader } from "./ci-log-reader";
import ci from "./ci.module.css";

type CiJobDetailProps = {
  base: string;
  workspaceId: string;
  jobId: string;
  summary?: CIJob;
  anchor?: number;
  onAnchor: (offset: number) => void;
  currency: string;
  sizes: CIPricingSize[];
  writer: boolean;
  canAsk: boolean;
  canCancel: boolean;
  onJobUpdate: (job: CIJob) => void;
};

export function CiJobDetail({
  base, workspaceId, jobId, summary, anchor, onAnchor, currency, sizes, writer, canAsk, canCancel, onJobUpdate,
}: CiJobDetailProps) {
  const { signal: requestSignal } = useRequestScope();
  const [detail, setDetail] = useState<CIJobDetail | null>(null);
  const [loadError, setLoadError] = useState("");
  const [actionError, setActionError] = useState("");
  const [cancelling, setCancelling] = useState(false);
  const sequence = useRef(0);
  const [confirm, setConfirm] = useState(false);

  const load = useCallback(async () => {
    const signal = requestSignal();
    if (signal.aborted) return;
    const current = ++sequence.current;
    try {
      const value = await canterFetch<CIJobDetail>(`${base}/jobs/${encodeURIComponent(jobId)}?logs=range`, { signal });
      if (signal.aborted || current !== sequence.current || value.job.id !== jobId) return;
      setDetail(value);
      setLoadError("");
    } catch (cause) {
      if (signal.aborted || current !== sequence.current) return;
      if (cause instanceof CanterAPIError && [401, 403, 404].includes(cause.status)) setDetail(null);
      setLoadError(cause instanceof Error ? cause.message : "Couldn’t load this job.");
    }
  }, [base, jobId, requestSignal]);

  useEffect(() => {
    queueMicrotask(() => void load());
    const interval = window.setInterval(() => { if (!document.hidden) void load(); }, 10000);
    return () => window.clearInterval(interval);
  }, [load]);

  async function cancel() {
    const signal = requestSignal();
    if (signal.aborted || !writer || !canCancel || !confirm || cancelling || !detail || !ciJobActive(detail.job)) return;
    setConfirm(false);
    setCancelling(true);
    setActionError("");
    try {
      const result = await canterFetch<{ job: CIJob }>(`${base}/jobs/${encodeURIComponent(jobId)}/cancel`, { method: "POST", signal });
      if (signal.aborted) return;
      setDetail(current => current ? { ...current, job: result.job } : current);
      onJobUpdate(result.job);
    } catch (cause) {
      if (!signal.aborted) setActionError(cause instanceof Error ? cause.message : "Couldn’t cancel this job.");
    } finally {
      if (!signal.aborted) setCancelling(false);
    }
  }

  if (loadError && !detail) return <div role="alert" className={styles.error}>{loadError} <button onClick={() => void load()}>Try again</button></div>;
  if (!detail) return <>
    <header className={ci.detailHeader}><h1><ResourceIcon type="CI" />{summary?.name || summary?.workflowName || "Job details"}</h1></header>
    {summary && <div className={ci.context}><span>{summary.repository}</span><span><GitBranch size={14} />{branchName(summary.ref)}</span></div>}
    <p role="status" className={styles.loading}>Loading steps and logs…</p>
  </>;
  const { job, steps, logs, metrics, tests, runnerDiagnostics, logCollection, rangeLogs, pinnedRate } = detail;
  const githubURL = safeGitHubURL(job.githubURL);
  const askPrompt = `Inspect Canter CI job ${job.id} in this organization. Explain the result using its logs; do not make changes.`;
  const orderedLogs = [...logs].sort((a, b) => a.sequence - b.sequence);
  const streams = new Map<string, string[]>();
  for (const entry of orderedLogs) {
    const bucket = streams.get(entry.stream) ?? [];
    bucket.push(entry.text);
    streams.set(entry.stream, bucket);
  }
  const latest = metrics.length ? metrics[metrics.length - 1] : null;
  const samples = metrics.slice(-10).reverse();
  const active = ciJobActive(job);
  const runnerRows = ciRunnerEvidenceRows(runnerDiagnostics);
  const logNotice = ciLogCollectionNotice(logCollection);
  return <>
    <header className={ci.detailHeader}>
      <h1><ResourceIcon type="CI" />{job.name || job.workflowName}</h1>
      <div className={ci.detailActions}>
        {githubURL && <a className={styles.secondaryButton} href={githubURL} target="_blank" rel="noreferrer"><ProviderIcon provider="github" />GitHub <ExternalLink size={13} /></a>}
        {writer && canAsk && <Link className={styles.secondaryButton} href={`/app?compose=1&prompt=${encodeURIComponent(askPrompt)}`}><Sparkles size={14} />Ask Canter</Link>}
        {writer && canCancel && active && <div className={ci.cancelActions} onKeyDown={event => {
          if (event.key === "Escape") { event.currentTarget.querySelector("button")?.focus(); setConfirm(false); }
        }} onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setConfirm(false); }}>
          <button className={styles.secondaryButton} data-danger={confirm} disabled={cancelling}
            onClick={event => { if (confirm) void cancel(); else { event.currentTarget.focus(); setConfirm(true); } }}>
            {cancelling ? "Cancelling…" : confirm ? "Confirm cancellation" : "Cancel job"}
          </button>
          {confirm && <button className={styles.secondaryButton} onClick={() => setConfirm(false)}>Keep running</button>}
        </div>}
      </div>
    </header>
    <div className={ci.context}>
      <span><StatusIcon state={job.conclusion || job.status} />{ciJobStateText(job)}</span>
      <span>{job.repository}</span>
      <span><GitBranch size={14} /><b className={ci.ref}>{branchName(job.ref)}</b> <code title={job.headSha}>{job.headSha.slice(0, 7)}</code></span>
      <span><Clock3 size={14} />{formatDurationSeconds(job.elapsedSeconds)}</span>
      <span>{createdAgo(job.createdAt)}</span>
    </div>
    {job.queueReason && <p className={ci.jobMeta}>{job.queueReason}</p>}
    {active && !canCancel && <p className={ci.jobMeta}>Cancel this job on GitHub.</p>}
    {loadError && <p role="alert" className={styles.error}>Showing previously loaded job details. {loadError}</p>}
    {actionError && <p role="alert" className={styles.error}>{actionError}</p>}
    <div className={ci.inspector}>
      {steps.length > 0 && <section className={ci.steps}>
        <h2>Steps <span>{steps.length}</span></h2>
        <ol className={ci.stepList}>{steps.map(step => <li key={step.number} data-failed={step.conclusion === "failure" || step.conclusion === "timed_out"}>
          <StatusIcon state={step.conclusion || step.status} />
          <span>{step.name}</span>
          {step.startedAt && step.completedAt && <span className={ci.stepDuration} title={`${new Date(step.startedAt).toLocaleString()} – ${new Date(step.completedAt).toLocaleString()}`}>
            {formatDurationSeconds((Date.parse(step.completedAt) - Date.parse(step.startedAt)) / 1000)}
          </span>}
        </li>)}</ol>
      </section>}
      {rangeLogs ? <CiLogReader workspaceId={workspaceId} endpoint={`${base}/jobs/${encodeURIComponent(jobId)}/logs`} anchor={anchor} onAnchor={onAnchor} active={active} collection={logCollection} githubURL={githubURL} /> : null}
      {!rangeLogs ? <section className={ci.detailSection}><h2>Logs</h2>
        {logNotice ? <p className={ci.jobMeta}>{logNotice}</p> : null}
        {streams.size ? [...streams.entries()].map(([stream, chunks]) => <div key={stream}>
          <p className={ci.logLabel}>{stream === "stdout" ? "Standard output" : stream === "stderr" ? "Standard error" : ciStateText(stream)}</p>
          <pre className={ci.log}>{chunks.join("") || "(no output)"}</pre>
        </div>) : <p role="status" className={ci.emptyOutput}>
          <Terminal size={18} />{active ? "Waiting for output…" : "No logs available."}
        </p>}
      </section> : null}
    </div>
    {tests.length ? <details className={ci.disclosure}><summary>Tests</summary>
      {tests.some(test => test.source === "workflow") ? <p className={ci.jobMeta}>Test results are reported by the workflow and do not replace the GitHub job conclusion.</p> : null}
      <ul className={ci.testList}>{tests.map(test => <li key={test.id} className={ci.testRow}>
        <span className={ci.testName}>{test.name}{test.suite ? <span className={ci.jobMeta}> · {test.suite}</span> : null}</span>
        <span className={styles.status} data-phase={test.status === "passed" || test.status === "success" ? "succeeded" : test.status === "failed" || test.status === "failure" ? "failed" : "drafted"}>{ciStateText(test.status)}</span>
        <span className={ci.testMeta}>{formatReportedDurationMs(test.durationMs)}</span>
        {test.message ? <p className={ci.testMessage}>{test.message}</p> : null}
      </li>)}</ul>
    </details> : null}
    {metrics.length ? <details className={ci.disclosure}><summary>Resources</summary>
      {metrics.some(metric => metric.source === "guest") ? <p className={ci.jobMeta}>Guest usage samples are separate from billing.</p> : null}
      {latest ? <div className={ci.metricGrid}>
        <div className={ci.metric}><span>CPU</span><strong>{metricText(latest.cpuPercent, value => `${value}%`)}</strong></div>
        <div className={ci.metric}><span>Memory</span><strong>{metricText(latest.memoryBytes, formatBytes)}{latest.memoryLimitBytes != null ? ` / ${formatBytes(latest.memoryLimitBytes)}` : ""}</strong></div>
        <div className={ci.metric}><span>Network in</span><strong>{metricText(latest.networkRxBytes, formatBytes)}</strong></div>
        <div className={ci.metric}><span>Network out</span><strong>{metricText(latest.networkTxBytes, formatBytes)}</strong></div>
        <div className={ci.metric}><span>OOM kills</span><strong>{metricText(latest.oomKills, value => String(value))}</strong></div>
      </div> : null}
      {samples.length > 1 ? <div className={ci.samplesWrap}><table className={ci.samples}><thead><tr><th>Time</th><th>CPU</th><th>Memory</th><th>Net in</th><th>Net out</th><th>OOM</th></tr></thead>
        <tbody>{samples.map((sample, index) => <tr key={`${sample.at}-${index}`}><td>{relativeTime(sample.at)}</td><td>{metricText(sample.cpuPercent, value => `${value}%`)}</td><td>{metricText(sample.memoryBytes, formatBytes)}</td><td>{metricText(sample.networkRxBytes, formatBytes)}</td><td>{metricText(sample.networkTxBytes, formatBytes)}</td><td>{metricText(sample.oomKills, value => String(value))}</td></tr>)}</tbody></table></div> : null}
    </details> : null}
    <details className={ci.disclosure}><summary>Job details</summary>
      <dl className={ci.detailMeta}>
        <div><dt>Repository</dt><dd>{job.repository}</dd></div>
        <div><dt>Workflow</dt><dd>{job.workflowName}</dd></div>
        <div><dt>Ref</dt><dd>{job.ref}</dd></div>
        <div><dt>Commit</dt><dd><code>{shortSha(job.headSha)}</code></dd></div>
        <div><dt>Size</dt><dd>{ciSizeLabel(sizes, job.size)}</dd></div>
        {job.runnerId ? <div><dt>Runner</dt><dd>{job.runnerId}</dd></div> : null}
        <div><dt>Created</dt><dd>{relativeTime(job.createdAt)}</dd></div>
        {job.startedAt ? <div><dt>Started</dt><dd>{relativeTime(job.startedAt)}</dd></div> : null}
        {job.completedAt ? <div><dt>Completed</dt><dd>{relativeTime(job.completedAt)}</dd></div> : null}
      </dl>
      <p className={ci.jobMeta}>{formatDurationSeconds(job.elapsedSeconds)} elapsed · {job.billingPending ? "Usage pending settlement" : `${formatDurationSeconds(job.billableSeconds)} billable · ${formatMoneyMicros(job.costMicros, currency)}`}</p>
      {pinnedRate && pinnedRate.microsPerMinute ? <p className={ci.logNotice}>Job overrun rate {formatRatePerMinute(pinnedRate.microsPerMinute, currency)}</p> : null}
    </details>
    <details className={ci.disclosure}><summary>Runner lifecycle</summary>
      {runnerDiagnostics ? <>
        {runnerDiagnostics.association === "provisioning_attempt" ? <p className={ci.jobMeta}>This provisioning attempt has not been assigned to this job.</p> : null}
        <dl className={ci.detailMeta}>{runnerRows.map(row => <div key={row.label}><dt>{row.label}</dt><dd>{row.value}</dd></div>)}</dl>
        <p className={ci.jobMeta}>A stop request is not proof that execution stopped or resources were deleted.</p>
      </> : <p className={ci.jobMeta}>No managed runner evidence recorded for this job.</p>}
    </details>
  </>;
}

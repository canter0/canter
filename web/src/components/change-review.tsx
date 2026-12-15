"use client";
import {getSelectedWorkspace} from "@/lib/workspace-selection";

import { useEffect, useState } from "react";
import { useSurfaceWorkspace } from "./embedded-app-surface";
import Link from "next/link";
import { AppShell } from "@/components/app-shell";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./detail-page.module.css";
import { activityLabel, phaseTone } from "@/lib/workspace-overview";
import { changeImpact, changeSteps } from "@/lib/review-summary";
import { ReviewPrompt, type InlineReview } from "./review-prompt";
import { canterFetch, CanterAPIError, relativeTime, type ChangeDetail } from "@/lib/canter-api";

type ChangeProps = { id: string; system: string; inline?: InlineReview };

export function ChangeReview({ id, system, inline }: ChangeProps) {
  const scopedWorkspace = useSurfaceWorkspace();
  return <ChangeReviewContent key={`${scopedWorkspace ?? ""}:${system}:${id}`} id={id} system={system} scopedWorkspace={scopedWorkspace} inline={inline} />;
}

function ChangeReviewContent({ id, system, scopedWorkspace, inline }: ChangeProps & { scopedWorkspace?: string }) {
  const [workspaceId, setWorkspaceId] = useState("");
  const [change, setChange] = useState<ChangeDetail | null>(null);
  const [execution, setExecution] = useState<ChangeDetail["execution"]>();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const currentExecution = change?.execution ?? execution;
  const staleExecution = currentExecution?.phase === "failed" && currentExecution.failure === "deployment_approval_stale";
  const isStale = stale || staleExecution;
  const executionActive = currentExecution?.phase === "queued" || currentExecution?.phase === "running";

  async function load(cancelled?: () => boolean) {
    const workspace = scopedWorkspace ? { id: scopedWorkspace } : (await getSelectedWorkspace()).workspace;
    if (!workspace) throw new Error("No organization is available.");
    const result = await canterFetch<ChangeDetail>(`/workspaces/${workspace.id}/systems/${encodeURIComponent(system)}/changes/${encodeURIComponent(id)}`);
    if (cancelled?.()) return;
    setWorkspaceId(workspace.id);
    setChange(result);
  }

  useEffect(() => {
    if (inline?.detailsOpen) return;
    let cancelled = false;
    void (async () => {
      try {
        const workspace = scopedWorkspace ? { id: scopedWorkspace } : (await getSelectedWorkspace()).workspace;
        if (!workspace) throw new Error("No organization is available.");
        const result = await canterFetch<ChangeDetail>(`/workspaces/${workspace.id}/systems/${encodeURIComponent(system)}/changes/${encodeURIComponent(id)}`);
        if (cancelled) return;
        setWorkspaceId(workspace.id);
        setChange(result);
        setError("");
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? cause.message : "Canter could not load this Change.");
      }
    })();
    return () => { cancelled = true; };
  }, [id, system, scopedWorkspace, inline?.detailsOpen]);

  useEffect(() => {
    if (!workspaceId || !executionActive || inline?.detailsOpen) return;
    const controller = new AbortController();
    let timer: number;
    const refresh = async () => {
      try {
        const result = await canterFetch<ChangeDetail>(`/workspaces/${workspaceId}/systems/${encodeURIComponent(system)}/changes/${encodeURIComponent(id)}`, { signal: controller.signal });
        if (!controller.signal.aborted) { setChange(result); setError(""); }
      } catch (cause) {
        if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Canter could not refresh execution state.");
      } finally {
        if (!controller.signal.aborted) timer = window.setTimeout(refresh, 2_000);
      }
    };
    timer = window.setTimeout(refresh, 2_000);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [workspaceId, system, id, executionActive, inline?.detailsOpen]);

  async function authorize() {
    if (!change || !workspaceId || pending || isStale) return;
    setPending(true);
    setError("");
    try {
      const result = await canterFetch<ChangeDetail>(`/workspaces/${workspaceId}/systems/${encodeURIComponent(system)}/changes/${encodeURIComponent(id)}/authorize`, { method: "POST", body: JSON.stringify({ digest: change.digest }) });
      setChange(result);
    } catch (cause) {
      if (cause instanceof CanterAPIError && cause.code === "deployment_approval_stale") setStale(true);
      else setError(cause instanceof Error ? cause.message : "Canter could not authorize this Change.");
    } finally {
      setPending(false);
    }
  }

  async function apply() {
    if (!change || !workspaceId || pending || isStale || executionActive) return;
    setPending(true);
    setError("");
    try {
      const result = await canterFetch<NonNullable<ChangeDetail["execution"]>>(`/workspaces/${workspaceId}/systems/${encodeURIComponent(system)}/changes/${encodeURIComponent(id)}/apply`, { method: "POST" });
      setExecution(result);
      try { await load(); } catch { setError("Execution was accepted. Reload the review to see its latest state."); }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Canter could not start this execution.");
    } finally {
      setPending(false);
    }
  }

  if (inline) {
    const action = !isStale && !executionActive && change?.phase === "drafted" && change.digest
      ? { label: "Approve change", pendingLabel: "Approving…", run: authorize }
      : !isStale && !executionActive && change?.phase === "authorized"
        ? { label: "Apply approved change", pendingLabel: "Applying…", run: apply }
        : undefined;
    const status = !action && change ? activityLabel(currentExecution?.phase ?? change.phase) : undefined;
    const steps = change ? changeSteps(change) : [];
    const note = change && changeImpact(change);
    return <ReviewPrompt inline={inline} icon="pipeline" target={system}
      title={change?.phase === "authorized" ? "Approved change" : "What will happen"}
      status={status} action={action} pending={pending}
      error={isStale ? "This change is out of date. Ask Canter for a new proposal." : error}>
      {!change && !error && <p role="status">Loading change…</p>}
      {steps.length > 1 ? <ol>{steps.map((step, index) => <li key={index}>{step}</li>)}</ol> : <p>{steps[0]}</p>}
      {note && <small>{note}</small>}
    </ReviewPrompt>;
  }

  const impact = change?.plan?.impact;
  const assessment = change ? [
    ["digest", change.digest],
    ["base release", change.plan?.baseVersion ?? "none"],
	...(change.plan?.scale ? [["replica transition", `${change.plan.scale.service}: ${change.plan.scale.fromReplicas} → ${change.plan.scale.toReplicas}`]] : []),
	...(change.plan?.scale?.restoreAt ? [["automatic restore", `${change.plan.scale.restoreToReplicas} replicas at ${new Date(change.plan.scale.restoreAt).toLocaleString()}`]] : []),
    ["availability", impact?.availability ?? "not assessed"],
    ["data", impact?.data ?? "not assessed"],
    ["estimated monthly change (USD)", impact?.monthlyCostDeltaCents == null ? "not assessed" : `${impact.monthlyCostDeltaCents >= 0 ? "+" : "−"}$${Math.abs(impact.monthlyCostDeltaCents / 100).toFixed(2)}`],
  ] : [];

  const reload = () => { setError(""); void load().catch(cause => setError(cause instanceof Error ? cause.message : "Could not reload this change.")); };

  return (
    <AppShell active="Changes" context={`canter / default / ${id}`} pageTitle={change?.summary ?? "Change review"}>
      <section className={styles.page}><div className={styles.inner}>
        <header className={styles.header}>
          <div><div className={styles.eyebrow}>{system ? `${system} · ` : ""}Drafted by {change?.draftedBy?.displayName ?? change?.draftedBy?.id ?? "agent"}</div><h1>{change?.summary ?? "Loading change…"}</h1></div>
          {change ? <span className={styles.status} data-tone={phaseTone(isStale ? "failed" : change.phase)}><span />{isStale ? "Approval out of date" : activityLabel(change.phase)}</span> : null}
        </header>
        {error ? <div role="alert" className={styles.error}>{error} <button onClick={reload}>Reload</button></div> : null}
        {isStale ? <div role="alert" className={styles.error}>{staleExecution ? "The deployment changed after you approved it. Your approval does not apply to the new version." : "This change is based on an outdated version. Ask your agent to draft a new proposal."} <Link href="/app/changes">Review deployment proposals</Link></div> : null}
        <div className={styles.grid}>
          <section className={styles.section}><h2>What will happen<small>{change?.operations?.length ?? 0} steps</small></h2>
            {change?.operations?.length ? <ol className={styles.steps}>{change.operations.map((operation, index) => <li key={operation.id}><span className={styles.stepIndex}>{index + 1}</span><div>{operation.description}<small>{operation.kind}</small></div><span className={styles.stepPhase} data-tone={phaseTone(operation.phase)}>{activityLabel(operation.phase)}</span></li>)}</ol> : <p className={styles.empty}>{change ? "No steps recorded." : "Loading…"}</p>}
          </section>
          <section className={styles.section}><h2>Assessment</h2>
            <dl className={styles.rows}>{assessment.map(([key, value]) => <div key={key}><dt>{key.charAt(0).toUpperCase() + key.slice(1)}</dt><dd className={key === "digest" ? styles.mono : undefined}>{value}</dd></div>)}</dl>
          </section>
        </div>
        <div className={styles.stack}>
          <section className={styles.section}><h2>Execution evidence<small>{change?.evidence?.length ?? 0}</small></h2>
            {change?.evidence?.length ? <ul className={styles.list}>{change.evidence.map((record) => <li key={`${record.operationId}-${record.observedAt}`}><div>{record.statement}<small>{record.operationId}</small></div><small>{relativeTime(record.observedAt)}</small></li>)}</ul> : <p className={styles.empty}>No execution evidence yet.</p>}
          </section>
        </div>
        {currentExecution ? <p role="status" className={styles.notice}>Execution {currentExecution.phase}</p> : null}
        <div className={styles.actions}>
          {change ? <Link href={`/app/system/${encodeURIComponent(system)}/policies?from=${encodeURIComponent(change.id)}`} className={styles.link}>Create a standing policy from this change<WorkspaceIcon name="right" width="14" height="14" /></Link> : <span />}
          <div className={styles.buttons}>
            {!isStale && change?.phase === "drafted" ? <button onClick={() => void authorize()} disabled={pending} className={styles.primary}>{pending ? "Approving…" : "Approve this change"}</button> : null}
            {!isStale && !executionActive && change?.phase === "authorized" ? <button onClick={() => void apply()} disabled={pending} className={styles.primary}>{pending ? "Starting…" : "Apply approved change"}<WorkspaceIcon name="right" width="16" height="16" /></button> : null}
          </div>
        </div>
      </div></section>
    </AppShell>
  );
}

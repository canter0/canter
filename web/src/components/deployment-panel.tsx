"use client";

import { WorkspaceIcon } from "./workspace-icon";
import { ReviewPrompt, type InlineReview } from "./review-prompt";
import Link from "next/link";
import { useEffect, useRef } from "react";
import type { InitialDeploymentDetail, InitialDeploymentExecution } from "@/lib/canter-api";
import { deploymentSource } from "@/lib/deployment-approval";
import styles from "./deployment-panel.module.css";

type Props = {
  inline?: InlineReview;
  deployment: InitialDeploymentDetail | null;
  execution: InitialDeploymentExecution | null;
  error: string;
  pending: boolean;
  canRetry: boolean;
  explanation: string;
  stale: boolean;
  staleAuthorized: boolean;
  comparisonHref?: string;
  onApprove: () => void;
  onApply: () => void;
};

export function DeploymentPanel({ deployment, execution, error, pending, canRetry, explanation, stale, staleAuthorized, comparisonHref, onApprove, onApply, inline }: Props) {
  const details = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const disclosure = details.current;
    if (!deployment?.id || !disclosure || window.location.hash !== "#deployment-details") return;
    disclosure.open = true;
    const frame = window.requestAnimationFrame(() => disclosure.scrollIntoView());
    return () => window.cancelAnimationFrame(frame);
  }, [deployment?.id]);
  const staleNotice = stale ? <div className={styles.staleNotice} role="alert">
    <p>{staleAuthorized ? "The deployment changed after you approved it. Your approval does not apply to the new version." : "This deployment changed since you opened it. Review the current proposal before approving."}</p>
    <div className={styles.staleActions}>
      {deployment?.replacementDeploymentId ? <Link href={`/app/changes/initial/${encodeURIComponent(deployment.replacementDeploymentId)}#deployment-details`}>Review newer deployment<WorkspaceIcon name="right" width="14" height="14" /></Link> : <Link href="/app/changes">Review deployment proposals<WorkspaceIcon name="right" width="14" height="14" /></Link>}
      {deployment?.replacementDeploymentId && comparisonHref ? <a href={comparisonHref} target="_blank" rel="noopener noreferrer">View source diff<WorkspaceIcon name="external" width="14" height="14" /></a> : null}
    </div>
  </div> : null;
  if (inline && !deployment) return <ReviewPrompt inline={inline} target="Deployment" icon="apps"
    error={stale ? "This proposal is out of date. Open Details for the current version." : error}>
    {!error && !stale && <p role="status">Loading deployment…</p>}
  </ReviewPrompt>;
  if (!deployment) return <div className={styles.panel}>{staleNotice ?? <p className={styles.description} role={error ? "alert" : "status"}>{error || "Loading deployment…"}</p>}</div>;
  const plan = deployment.plan;
  const host = plan.system.spec.constraints?.host;
  const source = deploymentSource(plan.system.spec.intent);
  const phase = deployment.phase;
  const status = stale ? "Approval out of date" : ({ drafted: "Ready for review", authorized: "Approved", queued: "Starting", running: "Deploying", succeeded: "Deployed", failed: "Needs attention" } as Record<string, string>)[phase] ?? phase;
  const descriptions: Record<string, string> = {
    drafted: "Your app is prepared. Review the details and deploy when you’re ready.",
    authorized: "This deployment is approved and ready to start.",
    queued: "Canter is starting your approved deployment.",
    running: "Canter is deploying your app and checking that it responds.",
    succeeded: "The deployment completed and its endpoint passed verification.",
    failed: "The deployment needs attention. The details below show what happened.",
  };
  const memory = host?.memoryMiB ? host.memoryMiB >= 1024 ? `${host.memoryMiB / 1024} GB memory` : `${host.memoryMiB} MB memory` : "";
  const action = stale ? undefined : phase === "drafted" ? onApprove : phase === "authorized" || canRetry ? onApply : undefined;
  const actionLabel = phase === "drafted" ? "Approve and deploy" : canRetry ? "Retry deployment" : "Start deployment";

  if (inline) {
    const count = host?.count ?? 1;
    return <ReviewPrompt inline={inline} target={deployment.system} icon="apps"
      title={stale ? status : phase === "failed" ? "Deployment failed" : "What will happen"}
      status={!action ? status : undefined} pending={pending}
      action={action && deployment.digest ? { label: actionLabel, pendingLabel: "Starting…", run: action } : undefined}
      error={stale ? "This version changed. Review the latest proposal in Details." : error || deployment.failure}>
      <p>{source ? <>Deploy <strong>{source.repository}</strong> at <code>{source.commit.slice(0, 7)}</code>.</> : deployment.summary}</p>
      <small>{count} {count === 1 ? "host" : "hosts"}{memory && ` · ${memory}`} · Public port {plan.release.publicPort}</small>
    </ReviewPrompt>;
  }

  return <div className={styles.panel}>
    <div className={styles.identity}>
      <span className={styles.appIcon}><WorkspaceIcon name="apps" width="21" height="21" /></span>
      <div className={styles.identityText}>
        <h1>{deployment.system}</h1>
        <span className={styles.status} data-phase={stale ? "failed" : phase}><span />{status}</span>
      </div>
    </div>
    {staleNotice ?? <p className={styles.description}>{descriptions[phase] ?? deployment.summary}</p>}
    {source ? <a className={styles.source} href={`https://github.com/${source.repository}/tree/${source.commit}`} target="_blank" rel="noreferrer"><WorkspaceIcon name="folder" /><span>{source.repository}<small>Commit {source.commit.slice(0, 7)}</small></span><WorkspaceIcon name="external" width="16" height="16" /></a> : <p className={`${styles.description} ${styles.sourceSummary}`}>{deployment.summary}</p>}
    <div className={styles.facts}>
      <div><span>Compute</span><strong>{host?.count ?? 1} host{(host?.count ?? 1) === 1 ? "" : "s"}</strong><small>{[host?.class, memory].filter(Boolean).join(" · ")}</small></div>
      <div><span>Application</span><strong>{(plan.system.spec.services ?? []).map(service => service.name).join(", ") || "Not specified"}</strong><small>Port {plan.release.publicPort}</small></div>
    </div>
    {!stale && (error || deployment.failure) ? <p className={styles.error} role="alert">{error || deployment.failure}</p> : null}
    {action ? <div className={styles.approval}><button className={styles.primary} disabled={pending} onClick={action}>{pending ? "Starting deployment…" : actionLabel}<WorkspaceIcon name="right" width="17" height="17" /></button><p>{phase === "drafted" ? "Approves this exact version and starts the deployment." : explanation}</p></div> : null}
    {execution ? <p className={styles.description} role="status">Attempt {execution.attempts} · {execution.phase}</p> : null}
    <details ref={details} id="deployment-details" className={styles.details}><summary>Deployment details<WorkspaceIcon name="down" width="15" height="15" /></summary><div>
      <h2>What will happen</h2>
      <ol className={styles.steps}>{deployment.operations.map((operation, index) => <li key={operation.id}><span className={styles.stepIndex}>{index + 1}</span><div>{operation.description}<small>{operation.failure || operation.phase}</small></div></li>)}</ol>
      <h2>Release</h2><dl className={styles.metadata}><div><dt>Command</dt><dd>{plan.release.command.join(" ")}</dd></div><div><dt>Health check</dt><dd>{plan.release.healthPath}</dd></div><div><dt>Verification</dt><dd>{plan.verification.method || "GET"} {plan.verification.path} → {plan.verification.expectedStatus}</dd></div><div><dt>Deployment ID</dt><dd>{deployment.id}</dd></div><div><dt>Approval digest</dt><dd>{deployment.digest}</dd></div><div><dt>Artifact digest</dt><dd>{plan.artifactSha256}</dd></div><div><dt>Approved by</dt><dd>{deployment.authorization?.authorizedBy?.displayName ?? deployment.authorization?.authorizedBy?.id ?? "Awaiting approval"}</dd></div></dl>
      {deployment.evidence?.length ? <><h2>Execution evidence</h2><ul className={styles.evidence}>{deployment.evidence.map(record => <li key={`${record.operationId}-${record.observedAt}`}>{record.statement}<small>{new Date(record.observedAt).toLocaleString()}</small></li>)}</ul></> : null}
    </div></details>
  </div>;
}

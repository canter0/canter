"use client";
import {getSelectedWorkspace} from "@/lib/workspace-selection";

import { useEffect, useState } from "react";
import { useSurfaceWorkspace } from "./embedded-app-surface";
import { DeploymentPanel } from "./deployment-panel";
import type { InlineReview } from "./review-prompt";
import { AppShell } from "@/components/app-shell";
import styles from "./detail-page.module.css";
import { canterFetch, CanterAPIError, type InitialDeploymentDetail, type InitialDeploymentExecution } from "@/lib/canter-api";
import { deploymentCompareHref, deploymentSource, isStaleDeploymentFailure } from "@/lib/deployment-approval";

const terminalPhases = new Set(["succeeded", "failed"]);

export function InitialDeploymentReview({ id, inline }: { id: string; inline?: InlineReview }) {
  const scopedWorkspace = useSurfaceWorkspace();
  return <InitialDeploymentReviewContent key={`${scopedWorkspace ?? ""}:${id}`} id={id} scopedWorkspace={scopedWorkspace} inline={inline} />;
}

function InitialDeploymentReviewContent({ id, scopedWorkspace, inline }: { id: string; scopedWorkspace?: string; inline?: InlineReview }) {
  const [workspaceId, setWorkspaceId] = useState("");
  const [deployment, setDeployment] = useState<InitialDeploymentDetail | null>(null);
  const [execution, setExecution] = useState<InitialDeploymentExecution | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState<{ authorized: boolean } | null>(null);
  const [comparison, setComparison] = useState<{ id: string; intent: string; href: string } | null>(null);

  useEffect(() => {
    if (inline?.detailsOpen) return;
    let cancelled = false;
    void (async () => {
      try {
        const workspace = scopedWorkspace ? { id: scopedWorkspace } : (await getSelectedWorkspace()).workspace;
        if (!workspace) throw new Error("No workspace is available.");
        const result = await canterFetch<InitialDeploymentDetail>(`/workspaces/${workspace.id}/initial-deployments/${encodeURIComponent(id)}`);
        if (cancelled) return;
        setWorkspaceId(workspace.id);
        setDeployment(result);
        setError("");
      } catch (cause) {
        if (!cancelled) {
          if (cause instanceof CanterAPIError && cause.code === "deployment_approval_stale") setStale({ authorized: false });
          else setError(cause instanceof Error ? cause.message : "Canter could not load this proposal.");
        }
      }
    })();
    return () => { cancelled = true; };
  }, [id, scopedWorkspace, inline?.detailsOpen]);

  useEffect(() => {
    if (inline?.detailsOpen || !workspaceId || !deployment || stale || terminalPhases.has(deployment.phase) || !["queued", "running"].includes(deployment.phase)) return;
    const timer = window.setInterval(() => {
      void (async () => {
        try {
          const [nextDeployment, nextExecution] = await Promise.all([
            canterFetch<InitialDeploymentDetail>(`/workspaces/${workspaceId}/initial-deployments/${encodeURIComponent(id)}`),
            execution ? canterFetch<InitialDeploymentExecution>(`/initial-deployment-executions/${encodeURIComponent(execution.id)}`) : Promise.resolve(null),
          ]);
          setDeployment(nextDeployment);
          setError("");
          if (nextExecution) setExecution(nextExecution);
        } catch (cause) {
          if (cause instanceof CanterAPIError && cause.code === "deployment_approval_stale") setStale({ authorized: !!deployment.authorization });
          else setError(cause instanceof Error ? cause.message : "Canter could not refresh execution state.");
        }
      })();
    }, 2_000);
    return () => window.clearInterval(timer);
  }, [deployment, execution, id, workspaceId, stale, inline?.detailsOpen]);

  async function handleActionError(cause: unknown, authorized: boolean, fallback: string) {
    if (cause instanceof CanterAPIError && cause.code === "deployment_approval_stale") {
      setStale({ authorized });
      try {
        const latest = await canterFetch<InitialDeploymentDetail>(`/workspaces/${workspaceId}/initial-deployments/${encodeURIComponent(id)}`);
        setDeployment(latest);
        if (latest.authorization) setStale({ authorized: true });
      } catch { /* Keep the stale state even if refresh fails. */ }
    } else setError(cause instanceof Error ? cause.message : fallback);
  }

  async function authorizeAndApply() {
    if (!deployment || !workspaceId || pending || stale) return;
    setPending(true);
    setError("");
    let approved = false;
    try {
      const authorized = await canterFetch<InitialDeploymentDetail>(`/workspaces/${workspaceId}/initial-deployments/${encodeURIComponent(id)}/authorize`, {
        method: "POST",
        body: JSON.stringify({ digest: deployment.digest }),
      });
      setDeployment(authorized);
      approved = true;
      const result = await canterFetch<InitialDeploymentExecution>(`/workspaces/${workspaceId}/initial-deployments/${encodeURIComponent(id)}/apply`, { method: "POST" });
      setExecution(result);
      setDeployment({ ...authorized, phase: "queued" });
    } catch (cause) {
      await handleActionError(cause, approved || !!deployment.authorization, "Canter could not approve and start this deployment.");
    } finally {
      setPending(false);
    }
  }

  async function apply() {
    if (!deployment || !workspaceId || pending || stale) return;
    setPending(true);
    setError("");
    try {
      const result = await canterFetch<InitialDeploymentExecution>(`/workspaces/${workspaceId}/initial-deployments/${encodeURIComponent(id)}/apply`, { method: "POST" });
      setExecution(result);
      setDeployment({ ...deployment, phase: "queued" });
    } catch (cause) {
      await handleActionError(cause, !!deployment.authorization, "Canter could not enqueue this deployment.");
    } finally {
      setPending(false);
    }
  }

  const plan = deployment?.plan;
  const host = plan?.system.spec.constraints?.host;
  const authorization = deployment?.authorization;
  const staleFailure = isStaleDeploymentFailure(deployment?.failure) || !!deployment?.operations.some(operation => isStaleDeploymentFailure(operation.failure));
  const isStale = !!stale || staleFailure;
  const replacementId = deployment?.replacementDeploymentId;
  const sourceIntent = deployment?.plan.system.spec.intent;
  useEffect(() => {
    if (!isStale || !replacementId || !workspaceId || !sourceIntent || !deploymentSource(sourceIntent)) return;
    const controller = new AbortController();
    void canterFetch<InitialDeploymentDetail>(`/workspaces/${workspaceId}/initial-deployments/${encodeURIComponent(replacementId)}`, { signal: controller.signal })
      .then(next => {
        if (controller.signal.aborted) return;
        const href = deploymentCompareHref(sourceIntent, next.plan.system.spec.intent);
        if (href) setComparison({ id: replacementId, intent: sourceIntent, href });
      }).catch(() => {});
    return () => controller.abort();
  }, [isStale, replacementId, workspaceId, sourceIntent]);
  const unsupportedClassFailure = [deployment?.failure, ...(deployment?.operations.map((operation) => operation.failure) ?? [])]
    .find((failure) => failure?.startsWith("unsupported_compute_class:"));
  const canRetry = deployment?.phase === "failed" && authorization?.digest === deployment.digest && !unsupportedClassFailure && !isStale;
  const actionExplanation = deployment?.phase === "drafted"
    ? "Records approval of this exact digest, then starts that unchanged deployment."
    : deployment?.phase === "authorized"
      ? "Approval is recorded. Starting creates the server-owned execution."
      : unsupportedClassFailure
        ? `This immutable proposal used ${host?.class ?? "an unsupported class"}. Ask the agent to draft a corrected c1 proposal; this record remains failed history.`
      : canRetry
        ? "Retries the same approved digest; it does not broaden the proposal."
        : "";
  const panel = <DeploymentPanel inline={inline} deployment={deployment} execution={execution} error={error} pending={pending} canRetry={!!canRetry} explanation={actionExplanation} stale={isStale} staleAuthorized={!!stale?.authorized || !!authorization} comparisonHref={comparison && comparison.id === replacementId && comparison.intent === sourceIntent ? comparison.href : undefined} onApprove={() => void authorizeAndApply()} onApply={() => void apply()} />;
  if (scopedWorkspace) return panel;

  return (
    <AppShell active="Changes" context={`canter / default / ${id}`} pageTitle={deployment?.summary ?? "Deployment review"}>
      <section className={styles.page}>{panel}</section>
    </AppShell>
  );
}

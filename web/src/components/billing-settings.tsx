"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { ArrowUpRight, Building2 } from "@/components/ui-icons";
import { AppShell } from "./app-shell";
import { BillingUsageView } from "./billing-usage";
import { BillingInvoices, BillingNavigation, planName } from "./billing-overview";
import { BillingPlans } from "./billing-plans";
import { useSurfaceWorkspace } from "./embedded-app-surface";
import { MorphLabel } from "./conversation-motion";
import { CanterSelect } from "./canter-select";
import { selectWorkspace, workspaceDisplayName } from "@/lib/workspace-selection";
import { useWorkspace } from "./workspace-context";
import { canterFetch } from "@/lib/canter-api";
import { billingPath, billingStarted, billingTitles, defaultBillingPlan, type BillingAction, type BillingState, type BillingView } from "@/lib/billing";
import type { PlanID } from "@/lib/pricing";
import shell from "./workspace.module.css";
import styles from "@/app/app/billing/billing.module.css";

export function BillingSettings({ initialPlan, checkoutReturned, checkoutUnavailable, returnWorkspace, section = "usage" }: {
  initialPlan?: PlanID;
  checkoutReturned: boolean;
  checkoutUnavailable?: boolean;
  returnWorkspace?: { id: string; name: string };
  section?: BillingView;
}) {
  const { data } = useWorkspace();
  const scopedWorkspace = useSurfaceWorkspace();
  const workspaceID = returnWorkspace?.id ?? scopedWorkspace ?? data?.workspace.id;
  return <WorkspaceBillingSettings key={workspaceID} workspaceID={workspaceID} initialPlan={initialPlan}
    checkoutReturned={checkoutReturned} checkoutUnavailable={checkoutUnavailable} workspaceName={returnWorkspace?.name}
    canManage={(data?.workspaces ?? (data ? [data.workspace] : [])).some(workspace => workspace.id === workspaceID && workspace.role === "owner")}
    view={section} />;
}

function WorkspaceBillingSettings({ workspaceID, workspaceName, initialPlan, checkoutReturned, checkoutUnavailable, canManage, view }: {
  workspaceID?: string;
  workspaceName?: string;
  initialPlan?: PlanID;
  checkoutReturned: boolean;
  checkoutUnavailable?: boolean;
  canManage: boolean;
  view: BillingView;
}) {
  const [state, setState] = useState<BillingState | null>(null);
  const [selection, setSelection] = useState<{ plan: PlanID; attempt?: string } | null>(null);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [loadError, setLoadError] = useState("");
  const [action, setAction] = useState<BillingAction | null>(null);
  const busy = action !== null;
  const [switching, setSwitching] = useState(false);
  const { data } = useWorkspace();
  const embeddedWorkspace = useSurfaceWorkspace();
  const organizations = data?.workspaces ?? (data ? [data.workspace] : []);
  const scopeName = workspaceName ?? workspaceDisplayName(organizations.find(org => org.id === workspaceID)?.name);
  async function switchBillingWorkspace(id: string) {
    if (switching || busy || id === workspaceID || !organizations.some(org => org.id === id)) return;
    setSwitching(true);
    try {
      await selectWorkspace(id);
      // Drop the previous checkout parameters and in-memory billing state together.
      window.location.replace(billingPath(view));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not switch billing organization.");
      setSwitching(false);
    }
  }
  const paymentRequest = useRef<AbortController | null>(null);
  const [reload, setReload] = useState(0);
  const [pollEndedAttempt, setPollEndedAttempt] = useState("");
  const attempt = state?.checkout;
  const started = state && billingStarted(state);
  const selected = selection && selection.attempt === attempt?.id ? selection.plan : defaultBillingPlan(state, initialPlan);

  useEffect(() => {
    if (!workspaceID) return;
    const controller = new AbortController();
    void canterFetch<BillingState>("/workspaces/" + encodeURIComponent(workspaceID) + "/billing", { signal: controller.signal })
      .then((result) => { if (!controller.signal.aborted) { setState(result); setLoadError(""); } })
      .catch((cause: unknown) => { if (!controller.signal.aborted) setLoadError(cause instanceof Error ? cause.message : "Billing could not be loaded."); });
    return () => controller.abort();
  }, [workspaceID, reload]);

  const checking = attempt?.status === "checking" || attempt?.status === "confirming";
  useEffect(() => {
    if (!checking || !attempt?.id) return;
    const attemptId = attempt.id;
    let ticks = 0;
    const timer = window.setInterval(() => {
      setReload(value => value + 1);
      if (++ticks >= 8) { window.clearInterval(timer); setPollEndedAttempt(attemptId); }
    }, 8000);
    return () => window.clearInterval(timer);
  }, [checking, attempt?.id]);
  useEffect(() => {
    const refresh = () => setReload(value => value + 1);
    window.addEventListener("focus", refresh);
    window.addEventListener("online", refresh);
    const restore = (event: PageTransitionEvent) => { if (event.persisted) refresh(); };
    window.addEventListener("pageshow", restore);
    return () => {
      window.removeEventListener("focus", refresh);
      window.removeEventListener("online", refresh);
      window.removeEventListener("pageshow", restore);
      paymentRequest.current?.abort();
    };
  }, []);

  async function openPayment(action: "checkout" | "portal", plan = selected, attemptId?: string, replaceAttemptId?: string) {
    if (!workspaceID || !canManage || busy || switching || paymentRequest.current) return;
    const controller = new AbortController();
    paymentRequest.current = controller;
    setAction(action); setError("");
    try {
      const result = await canterFetch<{ url: string }>("/workspaces/" + encodeURIComponent(workspaceID) + "/billing/" + action, {
        method: "POST", body: JSON.stringify(action === "checkout" ? { planId: plan, attemptId, replaceAttemptId } : {}), signal: controller.signal,
      });
      const target = new URL(result.url);
      if (target.protocol !== "https:" || !["checkout.stripe.com", "billing.stripe.com"].includes(target.hostname)) throw new Error("The payment provider returned an invalid link.");
      if (!controller.signal.aborted) {
        window.location.assign(target.href);
      }
    } catch (cause) {
      if (!controller.signal.aborted) {
        setError(cause instanceof Error ? cause.message : "The payment provider could not be reached.");
        if (action === "checkout") setReload(value => value + 1);
      }
    } finally {
      if (!controller.signal.aborted) setAction(null);
      paymentRequest.current = null;
    }
  }
  async function schedulePlan() {
    if (!workspaceID || !canManage || busy || switching || !state?.periodEnd) return;
    setAction("plan-change"); setError(""); setNotice("");
    try {
      await canterFetch("/workspaces/" + encodeURIComponent(workspaceID) + "/billing/plan-change", { method: "POST", body: JSON.stringify({ planId: selected, periodEnd: Math.floor(new Date(state.periodEnd).getTime() / 1000) }) });
      setNotice(selected === state.planId ? "Scheduled plan change canceled. Your current plan will continue." : "Your plan change is scheduled for renewal. Nothing was charged today.");
      setReload(value => value + 1);
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Plan change could not be scheduled."); }
    finally { setAction(null); }
  }

  const title = billingTitles[view];
  const scopedID = workspaceName || (embeddedWorkspace && canManage) ? workspaceID : undefined;
  const portal = state?.hasBillingAccount && canManage ? <button
    className={view === "invoices" ? shell.primaryButton : shell.secondaryButton}
    disabled={busy || !state.checkoutEnabled}
    onClick={() => openPayment("portal")}>
    {action === "portal" ? "Opening…" : view === "invoices" ? "Open invoices" : "Manage billing"}
    <ArrowUpRight size={14} aria-hidden="true" />
  </button> : null;
  return <AppShell active="Billing" pageTitle={title} sidebarContent={close =>
    <BillingNavigation state={state} view={view} workspace={scopedID} onNavigate={close} />}>
    <section className={styles.page} inert={switching} data-motion="reveal">
      <header className={styles.heading}>
        <h1>{title}</h1>
        <div className={styles.tools}>
          {scopeName && (!embeddedWorkspace && organizations.length > 1
            ? <CanterSelect className={styles.organization} ariaLabel={`Billing organization: ${scopeName}`} value={workspaceID ?? ""}
                options={organizations.map(org => ({ value: org.id, label: workspaceDisplayName(org.name) }))}
                disabled={busy || switching} onChange={id => void switchBillingWorkspace(id)} />
            : <span className={styles.scope} title={scopeName}><Building2 size={14} aria-hidden="true" /><span>{scopeName}</span></span>)}
          {view !== "invoices" && portal}
        </div>
      </header>
      {checkoutUnavailable ? <p className={styles.notice} role="status">This checkout belongs to an organization you can no longer manage.</p> : null}
      {state?.providerUnavailable ? <p className={styles.notice} role="status">Live payment details are temporarily unavailable. <button onClick={() => setReload(value => value + 1)}>Refresh</button></p> : null}
      {attempt && canManage && state?.checkoutEnabled && (attempt.status === "open" || attempt.status === "expired" || checking || attempt.status === "needs_review") ? <div className={styles.notice} role="status">
        {attempt.status === "open" ? <>Your {planName(attempt.planId)} checkout is open. <button disabled={busy} onClick={() => openPayment("checkout", attempt.planId, attempt.id)}>Resume checkout</button></> :
          attempt.status === "expired" ? <>Your {planName(attempt.planId)} checkout expired. {view !== "plans" ? <Link href={billingPath("plans", scopedID)}>View plans</Link> : null}</> :
          attempt.status === "needs_review" ? <>Canter could not verify the earlier checkout. Contact support before starting another. <button onClick={() => setReload(value => value + 1)}>Refresh status</button></> :
          <>{attempt.status === "confirming" ? "Confirming your payment." : "Checking your earlier checkout."}{pollEndedAttempt === attempt.id ? " This is taking longer than usual." : ""} <button onClick={() => setReload(value => value + 1)}>Refresh status</button>{attempt.status === "checking" ? <> <button disabled={busy} onClick={() => openPayment("checkout", attempt.planId, attempt.id)}>Retry checkout</button></> : null}</>}
      </div> : null}
      {loadError && <div className={styles.notice} role="alert">{loadError} <button onClick={() => setReload(value => value + 1)}>Retry</button></div>}
      {error && <div className={styles.notice} role="alert">{error} <button onClick={() => setError("")}>Dismiss</button></div>}
      {!state && !loadError && <p className={styles.loading} role="status"><MorphLabel text="Loading billing…" shimmer /></p>}
      {state && !state.checkoutEnabled && <p className={styles.notice} role="status">Payments are unavailable right now.</p>}
      {state?.meteringIssue && <p className={styles.notice} role="status">{state.meteringIssue}</p>}
      {state && view === "usage" && <BillingUsageView state={state} workspace={scopedID} workspaceID={workspaceID} canManage={canManage} />}
      {state && view === "invoices" && <BillingInvoices state={state} portal={portal} canManage={canManage} workspace={scopedID} />}
      {state && view === "plans" && <>
        {checkoutReturned && started && state.paymentReady && <p className={styles.notice} role="status">Your billing is active.</p>}
        {notice && <p className={styles.notice} role="status">{notice}</p>}
        <BillingPlans state={state} selected={selected} canManage={canManage} action={action}
          onSelect={plan => { setSelection({ plan, attempt: attempt?.id }); setNotice(""); }}
          onSchedule={schedulePlan}
          onCheckout={() => openPayment("checkout", selected, undefined, attempt?.status === "open" ? attempt.id : undefined)} />
      </>}
    </section>
  </AppShell>;
}

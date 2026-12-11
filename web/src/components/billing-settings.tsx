"use client";

import Link from "next/link";
import { BillingUsageView, type BillingUsage } from "./billing-usage";
import { WrenAIUsageSection } from "./wren-ai-usage";
import { useSurfaceWorkspace } from "./embedded-app-surface";
import { startTransition, useEffect, useId, useRef, useState } from "react";
import { MotionNav } from "./motion-nav";
import { ContentTransition } from "./site-motion";
import { MorphLabel } from "./conversation-motion";
import { SettingsShell } from "@/components/settings-shell";
import { CanterSelect } from "./canter-select";
import { selectWorkspace, workspaceDisplayName } from "@/lib/workspace-selection";
import settings from "@/components/settings.module.css";
import { useWorkspace } from "@/components/workspace-context";
import { canterFetch } from "@/lib/canter-api";
import { dollars, estimateBill, type PlanID } from "@/lib/pricing";
import styles from "@/app/app/billing/billing.module.css";

type BillingCheckout = {
  id: string;
  planId: PlanID;
  status: "open" | "checking" | "confirming" | "expired" | "needs_review";
};

type BillingState = {
  checkout?: BillingCheckout;
  providerUnavailable?: boolean;
  meteringIssue?: string; meteredAt?: string;
 usage: BillingUsage;
  pendingPlanId?: PlanID; pendingPlanAt?: string;
  paymentReady: boolean; paymentMethod: { brand: string; last4: string } | null;
  planId: PlanID; status: string; checkoutEnabled: boolean; hasBillingAccount: boolean; periodStart: string | null; periodEnd: string | null; cancelAtPeriodEnd: boolean;
  bill: ReturnType<typeof estimateBill> & { creditRemainingCents: number }; pendingEvents: number; reconciliationEvents: number;
};

export function BillingSettings({ initialPlan, checkoutReturned, checkoutUnavailable, returnWorkspace, showPlan = false, section = "usage" }: {
  initialPlan: PlanID;
  checkoutReturned: boolean;
  checkoutUnavailable?: boolean;
  returnWorkspace?: { id: string; name: string };
  showPlan?: boolean;
  section?: "usage" | "plans" | "invoices";
}) {
  const { data } = useWorkspace();
  const scopedWorkspace = useSurfaceWorkspace();
  const workspaceID = returnWorkspace?.id ?? scopedWorkspace ?? data?.workspace.id;
  return <WorkspaceBillingSettings key={workspaceID} workspaceID={workspaceID} initialPlan={initialPlan}
    checkoutReturned={checkoutReturned} checkoutUnavailable={checkoutUnavailable} workspaceName={returnWorkspace?.name}
    canManage={(data?.workspaces ?? (data ? [data.workspace] : [])).some(workspace => workspace.id === workspaceID && workspace.role === "owner")}
    showPlan={showPlan} section={section} />;
}

function WorkspaceBillingSettings({ workspaceID, workspaceName, initialPlan, checkoutReturned, checkoutUnavailable, canManage, showPlan, section }: {
  workspaceID?: string;
  workspaceName?: string;
  initialPlan: PlanID;
  checkoutReturned: boolean;
  checkoutUnavailable?: boolean;
  canManage: boolean;
  showPlan: boolean;
  section: "usage" | "plans" | "invoices";
}) {
  const [state, setState] = useState<BillingState | null>(null);
  const [selection, setSelection] = useState<{ plan: PlanID; attempt?: string } | null>(null);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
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
      window.location.replace("/app/billing?view=plans");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Could not switch billing organization.");
      setSwitching(false);
    }
  }
  const paymentRequest = useRef<AbortController | null>(null);
  const [reload, setReload] = useState(0);
  const [pollEndedAttempt, setPollEndedAttempt] = useState("");
  const attempt = state?.checkout;
  const selected = selection && selection.attempt === attempt?.id ? selection.plan : attempt?.planId ?? initialPlan;
  const view = showPlan || checkoutReturned ? "plans" : section;
  const [usageTab, setUsageTab] = useState<"overview" | "history">("overview");
  const viewID = useId();

  useEffect(() => {
    if (!workspaceID) return;
    const controller = new AbortController();
    void canterFetch<BillingState>("/workspaces/" + encodeURIComponent(workspaceID) + "/billing", { signal: controller.signal })
      .then((result) => { if (!controller.signal.aborted) { setState(result); setError(""); } })
      .catch((cause: unknown) => { if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Billing could not be loaded."); });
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
    if (!workspaceID || paymentRequest.current) return;
    const controller = new AbortController();
    paymentRequest.current = controller;
    setBusy(true); setError("");
    try {
      const result = await canterFetch<{ url: string }>("/workspaces/" + encodeURIComponent(workspaceID) + "/billing/" + action, {
        method: "POST", body: JSON.stringify(action === "checkout" ? { planId: plan, attemptId, replaceAttemptId } : {}), signal: controller.signal,
      });
      const target = new URL(result.url);
      if (target.protocol !== "https:" || !["checkout.stripe.com", "billing.stripe.com"].includes(target.hostname)) throw new Error("The payment provider returned an invalid link.");
      if (!controller.signal.aborted) {
        setBusy(false);
        window.location.assign(target.href);
      }
    } catch (cause) {
      if (!controller.signal.aborted) {
        setError(cause instanceof Error ? cause.message : "The payment provider could not be reached.");
        if (action === "checkout") setReload(value => value + 1);
        setBusy(false);
      }
    } finally {
      paymentRequest.current = null;
    }
  }
  async function schedulePlan() {
    if (!workspaceID || !state?.periodEnd) return;
    setBusy(true); setError(""); setNotice("");
    try {
      await canterFetch("/workspaces/" + encodeURIComponent(workspaceID) + "/billing/plan-change", { method: "POST", body: JSON.stringify({ planId: selected, periodEnd: Math.floor(new Date(state.periodEnd).getTime() / 1000) }) });
      setNotice(selected === state.planId ? "Scheduled plan change canceled. Your current plan will continue." : "Your plan change is scheduled for renewal. Nothing was charged today.");
      setReload(value => value + 1);
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Plan change could not be scheduled."); }
    finally { setBusy(false); }
  }
  const started = !!state && !["not_started", "canceled", "incomplete_expired"].includes(state.status);
  const currentPlan: PlanID = started && state?.planId === "pro" ? "pro" : "payg";
  const planName = currentPlan === "pro" ? "Pro" : "Pay as you go";
  const money = (cents: number) => (cents / 100).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const title = view === "plans" ? "Plans" : view === "invoices" ? "Invoices" : "Usage";
  const scope = view === "plans" && scopeName ? (!embeddedWorkspace && organizations.length > 1
    ? <CanterSelect className="canter-select-compact" ariaLabel={`Billing organization: ${scopeName}`} value={workspaceID ?? ""} options={organizations.map(org => ({ value: org.id, label: workspaceDisplayName(org.name) }))} disabled={busy || switching} onChange={id => void switchBillingWorkspace(id)} />
    : <span className={settings.badge}>{scopeName}</span>) : undefined;
  return <SettingsShell active={title} title={title} titleAction={scope} description={view === "plans" ? "Manage usage billing and your saved payment method." : view === "invoices" ? "Finalized invoices and payment details for your workspace." : "Your current plan, usage credit, and spending history."}><div className={styles.page} inert={switching}>
    {view === "usage" ? <MotionNav name="billing-usage" className={styles.tabs} role="tablist" label="Usage views">{(["overview", "history"] as const).map(tab => <button key={tab} id={`${viewID}-${tab}-tab`} role="tab" aria-selected={usageTab === tab} aria-controls={`${viewID}-${tab}`} tabIndex={usageTab === tab ? 0 : -1} onClick={() => startTransition(() => setUsageTab(tab))} onKeyDown={event => {
      if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
      event.preventDefault();
      const next = event.key === "Home" ? "overview" : event.key === "End" ? "history" : tab === "overview" ? "history" : "overview";
      startTransition(() => setUsageTab(next)); document.getElementById(`${viewID}-${next}-tab`)?.focus();
    }}>{tab === "overview" ? "Overview" : "Usage history"}</button>)}</MotionNav> : null}
    {checkoutUnavailable ? <p className={styles.notice} role="status">This checkout belongs to an organization you can no longer manage.</p> : null}
    {workspaceName && view !== "plans" ? <p className={styles.notice}>Billing for {workspaceName}</p> : null}
    {state?.providerUnavailable ? <p className={styles.notice} role="status">Live payment details are temporarily unavailable. <button onClick={() => setReload(value => value + 1)}>Refresh</button></p> : null}
    {attempt && canManage && state?.checkoutEnabled && (attempt.status === "open" || attempt.status === "expired" || checking || attempt.status === "needs_review") ? <div className={styles.notice} role="status">
      {attempt.status === "open" ? <>Your {attempt.planId === "pro" ? "Pro" : "Pay as you go"} checkout is open. <button disabled={busy} onClick={() => openPayment("checkout", attempt.planId, attempt.id)}>Resume checkout</button></> :
        attempt.status === "expired" ? <>Your {attempt.planId === "pro" ? "Pro" : "Pay as you go"} checkout expired. {view !== "plans" ? <Link href="/app/billing?view=plans">View plans</Link> : null}</> :
        attempt.status === "needs_review" ? <>Canter could not verify the earlier checkout. Contact support before starting another. <button onClick={() => setReload(value => value + 1)}>Refresh status</button></> :
        <>{attempt.status === "confirming" ? "Confirming your payment." : "Checking your earlier checkout."}{pollEndedAttempt === attempt.id ? " This is taking longer than usual." : ""} <button onClick={() => setReload(value => value + 1)}>Refresh status</button>{attempt.status === "checking" ? <> <button disabled={busy} onClick={() => openPayment("checkout", attempt.planId, attempt.id)}>Retry checkout</button></> : null}</>}
    </div> : null}
    {error ? <div className={styles.notice} role="alert">{error} <button onClick={() => setReload((value) => value + 1)}>Retry</button></div> : null}
    {!state && !error ? <p className={styles.loading} role="status"><MorphLabel text="Loading billing…" shimmer /></p> : null}
    {view === "usage" && state ? <ContentTransition name="canter-billing-content">
      <div id={`${viewID}-overview`} role="tabpanel" aria-labelledby={`${viewID}-overview-tab`} hidden={usageTab !== "overview"}>
        <section className={styles.current} aria-label="Current plan"><div><span className={styles.badge}>Current plan</span><h2>{planName}</h2><p>{started ? `${state.planId === "pro" ? "$20/month" : "Usage-based billing"}${state.periodEnd ? ` · ${state.cancelAtPeriodEnd ? "Ends" : "Renews"} ${new Date(state.periodEnd).toLocaleDateString()}` : ""}` : attempt && attempt.status !== "expired" ? "Checkout in progress." : "$0/month + resource usage. Add a payment method before deploying apps."}</p><div className={styles.planActions}><Link className={settings.primary} href="/app/billing?view=plans">{started ? "View billing" : attempt ? "View plans" : "Add payment method"}</Link>{state.hasBillingAccount ? <button className={settings.button} disabled={busy || !state.checkoutEnabled || !canManage} onClick={() => openPayment("portal")}>Manage billing</button> : null}</div></div></section>
        {started && state.planId === "pro" ? <section className={styles.creditCard} aria-label="Included usage credit"><h2>Your included usage</h2><div><span>Monthly usage credit</span><strong>${money(state.bill.creditAppliedCents)} / $20.00</strong></div><progress aria-label="Monthly usage credit used" max={2000} value={state.bill.creditAppliedCents} /><p>${money(state.bill.creditRemainingCents)} remaining{state.periodEnd ? ` · Resets ${new Date(state.periodEnd).toLocaleDateString()}` : ""}</p></section> : null}
        <section className={styles.creditCard} aria-label="Period spending"><h2>This billing period</h2><div><span>Recorded resource usage</span><strong>${money(state.bill.usageCents)}</strong></div><div><span>Estimated total, before tax</span><strong>{started ? `$${money(state.bill.totalCents)}` : "Billing not started"}</strong></div><p>{started ? "After credits. USD, before tax." : "Totals appear once billing is active."}{state.meteredAt ? ` Last checked ${new Date(state.meteredAt).toLocaleString()}.` : ""}</p>{state.meteringIssue ? <p role="status">{state.meteringIssue}</p> : null}</section>
        <WrenAIUsageSection workspaceId={workspaceID} />
      </div>
      <div id={`${viewID}-history`} role="tabpanel" aria-labelledby={`${viewID}-history-tab`} hidden={usageTab !== "history"}>
        {!state.usage?.eventCount ? <div className={styles.historyEmpty}><h2>No recorded usage yet</h2><p>Spending will appear here as resource usage is recorded.</p></div> : null}
        {state.usage ? <BillingUsageView usage={state.usage} /> : null}
      </div>
    </ContentTransition> : null}
    {state?.paymentMethod && view !== "plans" ? <p className={styles.small}>{state.paymentMethod.brand.toUpperCase()} •••• {state.paymentMethod.last4}{state.paymentReady ? " · Ready for usage billing" : " · Payment setup needs attention"}</p> : null}
    {view === "invoices" && state ? <section className={styles.creditCard}><h2>{state.hasBillingAccount ? "Workspace invoices" : "No invoices yet"}</h2><p>{state.hasBillingAccount ? "View and download finalized invoices, receipts, and payment methods in the secure billing portal." : "Invoices will be available after you set up billing. Your usage estimate is not an invoice."}</p>{state.hasBillingAccount ? <button className={settings.primary} disabled={busy || !state.checkoutEnabled || !canManage} onClick={() => openPayment("portal")}>{busy ? "Opening…" : "Open invoices"}</button> : <Link className={settings.button} href="/app/billing?view=plans">View plans</Link>}{!canManage ? <p>Only a workspace owner can open billing documents.</p> : null}</section> : null}
    {view === "plans" ? <div>
    {state && !state.checkoutEnabled ? <div className={styles.notice} role="status">Payments aren’t available yet.</div> : null}
    {checkoutReturned && started && state?.paymentReady ? <p className={styles.notice} role="status">Your billing is active.</p> : null}
    {state && started ? <>
      <section className={styles.current}><div><span className={styles.badge}>Current plan</span><h2>{state.planId === "pro" ? "Pro" : "Pay as you go"}</h2><p>{state.status === "active" ? "Active" : state.status.replaceAll("_", " ")}{state.cancelAtPeriodEnd ? " · Ends at the close of this billing period" : state.periodEnd ? ` · Renews ${new Date(state.periodEnd).toLocaleDateString()}` : ""}{state.paymentMethod ? ` · ${state.paymentMethod.brand.toUpperCase()} •••• ${state.paymentMethod.last4}${state.paymentReady ? "" : " (needs attention)"}` : ""}</p></div><button disabled={busy || !state.checkoutEnabled || !canManage} onClick={() => openPayment("portal")}>{busy ? "Opening…" : "Manage billing"}</button></section>
      <section className={styles.statement} aria-label="Current billing period"><header><h2>This billing period</h2><p>{state.periodStart ? new Date(state.periodStart).toLocaleDateString() : "—"} – {state.periodEnd ? new Date(state.periodEnd).toLocaleDateString() : "—"}</p></header>
        <dl><div><dt>Subscription</dt><dd>{dollars(state.bill.subscriptionCents)}</dd></div><div><dt>Recorded usage</dt><dd>{dollars(state.bill.usageCents)}</dd></div><div><dt>Usage credit applied</dt><dd>−{dollars(state.bill.creditAppliedCents)}</dd></div><div><dt>Additional usage</dt><dd>{dollars(state.bill.additionalUsageCents)}</dd></div><div className={styles.total}><dt>Estimated total, before tax</dt><dd>{dollars(state.bill.totalCents)}</dd></div></dl>
        {state.pendingEvents > 0 || state.reconciliationEvents > 0 ? <p className={styles.small}>{state.reconciliationEvents > 0 ? "Some usage needs reconciliation before the invoice can be confirmed." : "Some recorded usage is still syncing to your invoice."}</p> : null}
      </section>
    </> : null}
    {notice ? <p className={styles.notice} role="status">{notice}</p> : null}
    {state?.meteringIssue ? <p className={styles.notice} role="status">{state.meteringIssue}</p> : null}
    {state?.pendingPlanId && state.pendingPlanAt ? <p className={styles.notice} role="status">Switching to {state.pendingPlanId === "pro" ? "Pro ($20/month)" : "Pay as you go ($0/month + usage)"} on {new Date(state.pendingPlanAt).toLocaleDateString()}. Your current plan and included credit remain until then.</p> : null}
    <section className={styles.selection} aria-labelledby="choose-plan"><h2 id="choose-plan">{started ? "Change plan" : "Choose your plan"}</h2>
      <div className={styles.plans} role="group" aria-label="Billing plan">{(["payg", "pro"] as const).map(plan => <button key={plan} aria-pressed={selected === plan} onClick={() => setSelection({ plan, attempt: attempt?.id })}><span className={styles.planName}>{plan === "pro" ? "Pro" : "Pay as you go"}{currentPlan === plan ? <em>Current</em> : null}</span><strong>{plan === "pro" ? "$20" : "$0"}<small>/month</small></strong><p>{plan === "pro" ? "Includes $20 of usage each month." : "No subscription. Pay only for what your apps use."}</p></button>)}</div>
      <div className={styles.planAction}>
        {started ? selected === currentPlan && !state?.pendingPlanId ? null : <button className={styles.checkout} disabled={busy || !state?.checkoutEnabled || !canManage || !state?.periodEnd || state?.status !== "active" || state?.cancelAtPeriodEnd || selected === state?.pendingPlanId} onClick={schedulePlan}>{busy ? "Saving…" : selected === currentPlan ? "Cancel scheduled plan change" : selected === "pro" ? "Switch to Pro at renewal" : "Switch to pay as you go at renewal"}</button> : checking || attempt?.status === "needs_review" || (attempt?.status === "open" && selected === attempt.planId) ? null : <button className={styles.checkout} disabled={busy || !state?.checkoutEnabled || !canManage} onClick={() => openPayment("checkout", selected, undefined, attempt?.status === "open" ? attempt.id : undefined)}>{busy ? "Opening secure checkout…" : attempt?.status === "open" ? selected === "pro" ? "Switch checkout to Pro" : "Switch checkout to Pay as you go" : selected === "pro" ? "Subscribe to Pro" : "Add payment method"}</button>}
        {!started && state?.hasBillingAccount ? <button className={styles.secondary} disabled={busy || !state.checkoutEnabled || !canManage} onClick={() => openPayment("portal")}>Invoices & payment methods</button> : null}
        <Link className={styles.pricingLink} href="/pricing">Resource pricing ↗</Link>
      </div>
      <p className={styles.small}>{started ? `Changes take effect at renewal${state?.periodEnd ? ` on ${new Date(state.periodEnd).toLocaleDateString()}` : ""}.` : selected === "pro" ? "Usage above $20 is billed monthly." : "Your card is saved securely with Stripe."} Prices in USD, before tax.{!canManage ? " Only a workspace owner can change the plan or manage payments." : ""}</p>
      <details className={styles.fineprint}><summary>Billing details</summary>
        <p>Pro: $20 is paid each month and deducted from that month’s usage bill, so $21 of usage costs $21 total. Unused credit expires at renewal. Pay as you go has no subscription fee; recorded usage is charged monthly.</p>
        <p>Compute costs $3 per 720 hours for each allocated 1 vCPU / 1 GiB bundle, scaled by whichever resource requires more bundles. Stored objects cost $0.014 per GB per 720 hours. Reads, writes and direct downloads are free. Fractional cents accumulate within the billing period.</p>
        <p>Cancellation takes effect at renewal. New paid provisioning is blocked after cancellation or a payment failure. Existing resources and data are retained for owner review; time while billing is inactive is not charged. Contact support to arrange resource removal.</p>
        {started ? <p>This month’s usage and credit stay on your current plan. Usage may take time to arrive; finalized invoices are available under Manage billing.</p> : null}
      </details>
    </section>
    </div> : null}
  </div></SettingsShell>;
}

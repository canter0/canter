import Link from "next/link";
import type { ReactNode } from "react";
import { ArrowRight, ChartNoAxesColumn, CreditCard, Layers3, ReceiptText } from "@/components/ui-icons";
import { billingPath, billingStarted, money, periodLabel, usageDate, type BillingState, type BillingView } from "@/lib/billing";
import { dollars, type PlanID } from "@/lib/pricing";
import { MotionNav } from "./motion-nav";
import { WorkspaceIcon } from "./workspace-icon";
import shell from "./workspace.module.css";
import styles from "@/app/app/billing/billing.module.css";

const views = [
  { id: "usage", name: "Usage", icon: ChartNoAxesColumn },
  { id: "invoices", name: "Invoices", icon: ReceiptText },
  { id: "plans", name: "Plans", icon: Layers3 },
] as const;

export const planName = (id: PlanID) => id === "pro" ? "Pro" : "Pay as you go";

export function PlanStatus({ state }: { state: BillingState }) {
  const status = state.status.replaceAll("_", " ");
  return <span className={styles.status} data-active={status === "active" && !state.cancelAtPeriodEnd}>
    {state.cancelAtPeriodEnd ? "Ending" : status.charAt(0).toUpperCase() + status.slice(1)}
  </span>;
}

export function Renewal({ state }: { state: BillingState }) {
  if (!state.periodEnd) return null;
  return <>{state.cancelAtPeriodEnd ? "Ends" : state.status === "active" ? "Renews" : "Period ends"} {usageDate(state.periodEnd, true)}</>;
}

export function BillingNavigation({ view, state, workspace, onNavigate }: {
  view: BillingView; state: BillingState | null; workspace?: string; onNavigate: () => void;
}) {
  const credit = state ? state.bill.creditAppliedCents + state.bill.creditRemainingCents : 0;
  return <MotionNav name="billing" label="Billing" className={`${shell.navigation} ${styles.navigation}`}>
    <h2 className={styles.billingHeading} aria-label="Billing">
      <Link className={shell.navLink} href="/app/settings" onNavigate={onNavigate} aria-label="Back to settings" title="Back to settings">
        <WorkspaceIcon name="right" width="16" height="16" />
        <span>Billing</span>
      </Link>
    </h2>
    {views.map(({ id, name, icon: Icon }) => <Link key={id} className={shell.navLink} href={billingPath(id, workspace)}
      onNavigate={onNavigate} aria-label={name} title={name} aria-current={view === id ? "page" : undefined}>
      <Icon aria-hidden="true" /><span>{name}</span>
    </Link>)}
    {state && billingStarted(state) && <div className={styles.sidebarPlan}>
      <h2>Current plan</h2>
      <div className={styles.line}><strong>{planName(state.planId)}</strong><PlanStatus state={state} /></div>
      <span><Renewal state={state} /></span>
      {credit > 0 && <>
        <progress value={state.bill.creditAppliedCents} max={credit} aria-label="Monthly usage credit used" />
        <span>{money(state.bill.creditAppliedCents)} of {dollars(credit)} credit used</span>
      </>}
    </div>}
  </MotionNav>;
}

export function BillingStatement({ state }: { state: BillingState }) {
  const { bill } = state;
  return <>
    <dl className={styles.statement}>
      <div><dt>{planName(state.planId)} subscription</dt><dd>{money(bill.subscriptionCents)}</dd></div>
      <div><dt>Resource usage</dt><dd>{money(bill.usageCents)}</dd></div>
      {state.planId === "pro" && <div>
        <dt>Usage credit applied</dt>
        <dd className={styles.credit}>{bill.creditAppliedCents ? "−" : ""}{money(bill.creditAppliedCents)}</dd>
      </div>}
      <div className={styles.total}><dt>Estimated total <span>USD, before tax</span></dt><dd>{money(bill.totalCents)}</dd></div>
    </dl>
    {(state.pendingEvents > 0 || state.reconciliationEvents > 0) && <p className={styles.note} role="status">
      {state.reconciliationEvents > 0 ? "Some usage needs reconciliation before the invoice can be confirmed." : "Some usage is still syncing to your invoice."}
    </p>}
  </>;
}

export function PaymentMethod({ state }: { state: BillingState }) {
  const card = state.paymentMethod;
  if (!card) return null;
  return <div className={styles.payment}>
    <CreditCard size={18} aria-hidden="true" />
    <span>{card.brand.toUpperCase()} •••• {card.last4}</span>
    <span className={styles.status} data-active={state.paymentReady}>{state.paymentReady ? "Ready" : "Needs attention"}</span>
  </div>;
}

export function BillingInvoices({ state, portal, canManage, workspace }: {
  state: BillingState; portal: ReactNode; canManage: boolean; workspace?: string;
}) {
  if (!state.hasBillingAccount) return <div className={styles.empty}>
    <ReceiptText aria-hidden="true" size={30} strokeWidth={1.4} />
    <h2>No invoices yet</h2>
    <p>Invoices and receipts will appear in Stripe once billing starts.</p>
    <Link className={shell.secondaryButton} href={billingPath("plans", workspace)}>View plans <ArrowRight size={14} /></Link>
  </div>;
  return <>
    <section className={styles.history}>
      <ReceiptText aria-hidden="true" size={22} strokeWidth={1.6} />
      <div>
        <h2>Invoice history</h2>
        <p>{canManage ? "View and download finalized invoices and receipts in Stripe." : "Only a workspace owner can open invoices and receipts in Stripe."}</p>
      </div>
      {portal}
    </section>
    {billingStarted(state) && <section className={styles.section} aria-label="Current billing period">
      <header className={styles.line}>
        <h2>Current period</h2><span className={styles.note}>{periodLabel(state.usage)}</span>
      </header>
      <BillingStatement state={state} />
      <Link className={styles.textLink} href={billingPath("usage", workspace)}>View usage <ArrowRight size={14} aria-hidden="true" /></Link>
    </section>}
    {state.paymentMethod && <section className={styles.section}>
      <h2>Payment method</h2>
      <PaymentMethod state={state} />
    </section>}
  </>;
}

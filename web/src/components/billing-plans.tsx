import Link from "next/link";
import { ArrowUpRight, Check, ChevronDown } from "lucide-react";
import { billingStarted, money, periodLabel, usageDate, type BillingAction, type BillingState } from "@/lib/billing";
import { dollars, pricingCatalog, type PlanID } from "@/lib/pricing";
import { BillingStatement, PaymentMethod, PlanStatus, Renewal, planName } from "./billing-overview";
import shell from "./workspace.module.css";
import styles from "@/app/app/billing/billing.module.css";

type PlansProps = {
  state: BillingState;
  selected: PlanID;
  canManage: boolean;
  action: BillingAction | null;
  onSelect: (plan: PlanID) => void;
  onCheckout: () => void;
  onSchedule: () => void;
};

function PlanMark({ pro }: { pro: boolean }) {
  const layers = pro ? [24, 12, 0] : [12];
  return <svg width="82" height="70" viewBox="0 0 82 70" className={styles.planMark} aria-hidden="true" fill="none" stroke="currentColor" strokeLinejoin="round">
    {layers.map(y => <g key={y} transform={`translate(0 ${y})`}>
      <path d="M4 22 41 3 78 22v5L41 46 4 27Z" fill="var(--plane)" />
      <path d="M4 22 41 41 78 22M41 41v5" />
      <path d="M4 22 41 3 78 22 41 41Z" fill="currentColor" opacity=".13" />
      <path d="M13 22 41 8 69 22 41 36Z" strokeDasharray="1.7 2.5" opacity=".65" />
    </g>)}
  </svg>;
}

export function BillingPlans({ state, selected, canManage, action, onSelect, onCheckout, onSchedule }: PlansProps) {
  const busy = action !== null;
  const started = billingStarted(state);
  const attempt = state.checkout;
  const changing = started && (selected !== state.planId || !!state.pendingPlanId);
  const canStart = !started && (!attempt || attempt.status === "expired" || (attempt.status === "open" && selected !== attempt.planId));
  const scheduled = selected === state.pendingPlanId;
  const canSwitch = state.periodEnd && state.status === "active" && !state.cancelAtPeriodEnd && !scheduled;
  return <>
    {state.pendingPlanId && state.pendingPlanAt && <p className={styles.notice} role="status">
      Switching to {planName(state.pendingPlanId)} on {usageDate(state.pendingPlanAt, true)}. Your current plan and credit stay in place until then.
    </p>}
    <div role="group" aria-label="Billing plan" className={styles.choices}>
      {(["payg", "pro"] as const).map(id => {
        const plan = pricingCatalog.plans.find(item => item.id === id)!;
        const current = started && state.planId === id;
        const selectedPlan = selected === id;
        return <button type="button" key={id} aria-pressed={selectedPlan} onClick={() => onSelect(id)} disabled={busy} className={styles.plan}>
          <span className={styles.planTitle}>{plan.name}{current && <span className={styles.tag}>Current</span>}</span>
          <PlanMark pro={id === "pro"} />
          <span className={styles.price}>{dollars(plan.monthlyCents)} <small>/ month</small></span>
          <span className={styles.feature}><Check size={14} />{id === "pro" ? `${dollars(plan.includedUsageCents)} in monthly usage credit` : "No monthly subscription"}</span>
          <span className={styles.feature}><Check size={14} />{id === "pro" ? "Pay for usage above the credit" : "Pay for what you use"}</span>
          <span className={styles.choice} aria-hidden="true">{selectedPlan && <Check size={12} strokeWidth={2.5} />}</span>
        </button>;
      })}
    </div>
    <div className={styles.planActions}>
      <div>
        {canManage && changing && !scheduled && <button className={shell.primaryButton} disabled={busy || !state.checkoutEnabled || !canSwitch} onClick={onSchedule}>
          {action === "plan-change" ? "Saving…" : selected === state.planId ? "Cancel scheduled plan change" : `Switch to ${planName(selected)} at renewal`}
        </button>}
        {canManage && canStart && <button className={shell.primaryButton} disabled={busy || !state.checkoutEnabled} onClick={onCheckout}>
          {action === "checkout" ? "Opening secure checkout…" : attempt?.status === "open" ? `Switch checkout to ${planName(selected)}` : selected === "pro" ? "Subscribe to Pro" : "Add payment method"}
        </button>}
        <p className={styles.note}>
          {!canManage ? "Only a workspace owner can change the plan or manage payments."
            : started ? state.cancelAtPeriodEnd ? "Your subscription ends this period." : "Plan changes take effect at renewal."
            : selected === "pro" ? "Usage above the credit is billed monthly." : "Stripe securely saves your payment method."}
          {" "}Prices in USD, before tax.
        </p>
      </div>
      <Link className={styles.textLink} href="/pricing">Resource pricing <ArrowUpRight size={14} aria-hidden="true" /></Link>
    </div>
    {started && <section className={styles.section} aria-label="Current subscription">
      <h2>Subscription</h2>
      <div className={styles.subscription}>
        <div><strong>{planName(state.planId)}</strong><PlanStatus state={state} /></div>
        <span className={styles.note}><Renewal state={state} /></span>
      </div>
      <PaymentMethod state={state} />
      <details className={styles.details}>
        <summary>This billing period <span>{money(state.bill.totalCents)} estimated</span><ChevronDown size={15} /></summary>
        <p className={styles.note}>{periodLabel(state.usage)} · {money(state.bill.additionalUsageCents)} in usage after credits</p>
        <BillingStatement state={state} />
      </details>
    </section>}
    <details className={styles.details}>
      <summary>Billing details <ChevronDown size={15} /></summary>
      <div className={styles.fineprint}>
        <p>Pay as you go has no subscription fee. Recorded usage is charged monthly. Pro costs $20 a month and includes $20 of usage, so $21 of usage costs $21 total. Unused credit expires at renewal.</p>
        <p>App compute costs $3 per 720 hours for each allocated 1 vCPU and 1 GiB bundle. The larger requirement sets the number of bundles. Stored objects cost $0.014 per GB per 720 hours. Reads, writes and direct downloads are free. Fractional cents accumulate within the billing period.</p>
        <p>Cancellation takes effect at renewal. A cancellation or payment failure blocks new paid resources. Existing resources and data stay available for owner review. Inactive billing time is free. Contact support to arrange removal.</p>
        <p>Usage can take time to arrive. Finalized invoices are available in Stripe.</p>
      </div>
    </details>
  </>;
}

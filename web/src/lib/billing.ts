import type { estimateBill, PlanID } from "./pricing";

export type BillingView = "usage" | "invoices" | "plans";
export type BillingAction = "portal" | "checkout" | "plan-change";
export const billingTitles = { usage: "Usage", invoices: "Invoices", plans: "Plans" };

export function billingView(view?: string | null, plan?: string | null, checkout?: string | null): BillingView {
  if (view === "plans" || plan === "payg" || plan === "pro" || checkout === "complete" || checkout === "canceled") return "plans";
  return view === "invoices" ? "invoices" : "usage";
}

export type BillingUsage = {
  start: string;
  end: string;
  asOf: string;
  recordedCents: number;
  eventCount: number;
  days: { date: string; cents: number; events: number }[];
  resources: { resource: string; cents: number; recentCents: number; previousCents: number }[];
  capacity: { name: string; hosts: number; memoryMiB: number; vcpu: number; instances: number }[];
  forecast: { usageCents: number; totalCents: number; dailyCents: number; sampleDays: number; remainingDays: number } | null;
  trendReady: boolean;
};

export type BillingState = {
  checkout?: {
    id: string;
    planId: PlanID;
    status: "open" | "checking" | "confirming" | "expired" | "needs_review";
  };
  providerUnavailable?: boolean;
  meteringIssue?: string;
  meteredAt?: string;
  usage: BillingUsage;
  pendingPlanId?: PlanID;
  pendingPlanAt?: string;
  paymentReady: boolean;
  paymentMethod: { brand: string; last4: string } | null;
  planId: PlanID;
  status: string;
  checkoutEnabled: boolean;
  hasBillingAccount: boolean;
  periodStart: string | null;
  periodEnd: string | null;
  cancelAtPeriodEnd: boolean;
  bill: ReturnType<typeof estimateBill> & { creditRemainingCents: number };
  pendingEvents: number;
  reconciliationEvents: number;
};

export function billingStarted(state: BillingState) {
  return !["not_started", "canceled", "incomplete_expired"].includes(state.status);
}

export function defaultBillingPlan(state: BillingState | null, requested?: PlanID): PlanID {
  if (state?.checkout) return state.checkout.planId;
  if (requested) return requested;
  return state && billingStarted(state) ? state.planId : "payg";
}

export function billingPath(view: BillingView, workspace?: string) {
  const params = new URLSearchParams();
  if (view !== "usage") params.set("view", view);
  if (workspace) params.set("workspace", workspace);
  return params.size ? `/app/billing?${params}` : "/app/billing";
}

const currency = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });
export function money(cents: number) {
  return currency.format(cents / 100);
}

// Metering days and the downloadable report use UTC, including at month boundaries.
export function usageDate(value: string, year = false) {
  return new Date(value).toLocaleDateString("en-US", {
    month: "short", day: "numeric", year: year ? "numeric" : undefined, timeZone: "UTC",
  });
}

export function periodLabel({ start, end }: BillingUsage) {
  return `${usageDate(start, start.slice(0, 4) !== end.slice(0, 4))} – ${usageDate(end, true)}`;
}

export function usageDays(usage: BillingUsage, range: string) {
  if (range === "period") return usage.days;
  const cutoff = new Date(usage.asOf);
  cutoff.setUTCDate(cutoff.getUTCDate() - (range === "7" ? 6 : 29));
  const first = cutoff.toISOString().slice(0, 10);
  return usage.days.filter(day => day.date >= first);
}

// Four equal intervals, with whole-cent labels even for very small workloads.
export function dailyScale(days: BillingUsage["days"]) {
  const peak = Math.max(...days.map(day => day.cents), 1);
  const step = Math.max(1, 10 ** Math.floor(Math.log10(peak / 4)));
  const interval = Math.ceil(peak / (4 * step)) * step;
  return [4, 3, 2, 1, 0].map(value => interval * value);
}

export function usageCSV(days: BillingUsage["days"]) {
  return ["Date (UTC),Recorded usage (USD),Usage records", ...days.map(day =>
    `${day.date},${(day.cents / 100).toFixed(2)},${day.events}`
  )].join("\r\n");
}

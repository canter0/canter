"use client";

import Link from "next/link";
import { useState } from "react";
import {
  ArrowRight, Box, CalendarDays, ChartNoAxesColumn, ChevronDown, Database, Download, Server, Workflow,
} from "@/components/ui-icons";
import {
  billingPath, billingStarted, dailyScale, money, periodLabel, usageCSV, usageDate, usageDays,
  type BillingUsage, type BillingState,
} from "@/lib/billing";
import { dollars } from "@/lib/pricing";
import { PaymentMethod, planName } from "./billing-overview";
import { CanterSelect } from "./canter-select";
import { WrenAIUsageSection } from "./wren-ai-usage";
import shell from "./workspace.module.css";
import styles from "@/app/app/billing/billing.module.css";

const ranges = [
  { value: "period", label: "This billing period" },
  { value: "7", label: "Last 7 days" },
  { value: "30", label: "Last 30 days" },
].map(({ value, label }) => ({ value, label: <span className={styles.range}><CalendarDays size={14} aria-hidden="true" />{label}</span> }));

function exportUsage(days: BillingUsage["days"]) {
  const url = URL.createObjectURL(new Blob([usageCSV(days)], { type: "text/csv;charset=utf-8;" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = `canter-usage-${days[0].date}-${days.at(-1)!.date}.csv`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function DailySpend({ usage }: { usage: BillingUsage }) {
  const [range, setRange] = useState("period");
  const [hovered, setHovered] = useState<string | null>(null);
  const [focused, setFocused] = useState<string | null>(null);
  const days = usageDays(usage, range);
  const records = days.some(day => day.events);
  const ticks = dailyScale(days);
  const selected = days.findIndex(day => day.date === (hovered ?? focused));
  const axis = new Set(Array.from({ length: 7 }, (_, i) => Math.round((days.length - 1) * i / 6)));
  const position = (index: number) => `${(index + 0.5) / days.length * 100}%`;
  return <section className={styles.daily} aria-label="Daily usage chart">
    <header className={styles.line}>
      <h2>Daily spend <span>UTC</span></h2>
      <div className={styles.tools}>
        <CanterSelect ariaLabel="Usage date range" value={range} options={ranges}
          onChange={value => { setRange(value); setHovered(null); setFocused(null); }} />
        <button type="button" className={shell.secondaryButton} disabled={!days.length} onClick={() => exportUsage(days)}>
          <Download size={14} aria-hidden="true" />Export CSV
        </button>
      </div>
    </header>
    {records ? <div className={styles.plot}>
      <div className={styles.grid} aria-hidden="true">{ticks.map(value =>
        <div key={value}><span>{value >= 100000 ? `$${value / 100000}k` : money(value)}</span></div>
      )}</div>
      <div className={styles.bars} role="group" aria-label="Daily recorded spend" onMouseLeave={() => setHovered(null)}>
        {days.map((day, index) => <button type="button" key={day.date}
          aria-label={`${usageDate(day.date)}: ${money(day.cents)} recorded usage, ${day.events} records`}
          data-selected={index === selected} tabIndex={focused ? (focused === day.date ? 0 : -1) : index === 0 ? 0 : -1}
          onMouseEnter={() => setHovered(day.date)} onFocus={() => setFocused(day.date)} onBlur={() => setFocused(null)}
          onClick={() => setFocused(day.date)}
          onKeyDown={event => {
            if (event.key === "Escape") { setHovered(null); setFocused(null); return; }
            if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
            event.preventDefault();
            setHovered(null);
            const next = event.key === "Home" ? 0 : event.key === "End" ? days.length - 1 : index + (event.key === "ArrowLeft" ? -1 : 1);
            const target = event.currentTarget.parentElement?.children[next];
            if (target instanceof HTMLButtonElement) target.focus();
          }}>
          <span style={{ height: `${day.cents / ticks[0] * 100}%` }} />
        </button>)}
        {selected >= 0 && <div className={styles.tooltip} style={{ left: `clamp(76px, ${position(selected)}, 100% - 76px)` }} aria-hidden="true">
          <span>{usageDate(days[selected].date)}</span><strong>{money(days[selected].cents)}</strong>
          <span>{days[selected].events.toLocaleString()} usage records</span>
        </div>}
      </div>
      <div className={styles.axis} aria-hidden="true">{[...axis].map((index, i) =>
        <span key={index} style={{ left: `clamp(12px, ${position(index)}, 100% - 14px)` }} data-optional={i % 2 === 1 && i !== axis.size - 1}>{usageDate(days[index].date)}</span>
      )}</div>
    </div> : <p className={styles.noRange}>No recorded usage in this range.</p>}
  </section>;
}

function Resources({ usage }: { usage: BillingUsage }) {
  const { resources, capacity, trendReady } = usage;
  const total = capacity.reduce((sum, item) => ({
    hosts: sum.hosts + item.hosts, memory: sum.memory + item.memoryMiB,
    vcpu: sum.vcpu + item.vcpu, instances: sum.instances + item.instances,
  }), { hosts: 0, memory: 0, vcpu: 0, instances: 0 });
  const memory = (mib: number) => `${Number((mib / 1024).toFixed(1))} GiB`;
  return <>
    {resources.length > 0 && <section className={styles.resources}>
      <header className={styles.line}><h2>Resources</h2><span className={styles.note}>This billing period</span></header>
      <table aria-label="Resource usage">
        <thead><tr>
          <th>Resource</th><th className={styles.share}>Share of spend</th>
          {trendReady && <th title="Last 7 complete days compared with the previous 7 days">7-day change</th>}<th>Cost</th>
        </tr></thead>
        <tbody>{resources.map(item => {
          const { resource, cents } = item;
          const share = usage.recordedCents ? cents / usage.recordedCents : 0;
          const delta = item.recentCents - item.previousCents;
          const Icon = resource === "ci" ? Workflow : resource === "compute-rounding" || resource.startsWith("compute/") ? Server : resource.startsWith("storage/") ? Database : Box;
          const label = resource === "ci" ? "CI" : resource === "compute-rounding" ? "Combined compute fractions" : resource === "sandbox-storage/rounding" ? "Sandbox storage" : resource;
          return <tr key={resource}>
            <th scope="row"><span className={styles.resourceName} title={resource}><Icon size={16} aria-hidden="true" />{label}</span></th>
            <td className={styles.share}><div><i aria-hidden="true"><span style={{ width: `${share * 100}%` }} /></i>{Math.round(share * 100)}%</div></td>
            {trendReady && <td>{delta === 0 ? "No change" : `${delta > 0 ? "+" : "−"}${money(Math.abs(delta))}`}</td>}
            <td>{money(cents)}</td>
          </tr>;
        })}</tbody>
      </table>
    </section>}
    {capacity.length > 0 && <details className={styles.details}>
      <summary>Configured capacity <span>{capacity.length} {capacity.length === 1 ? "app" : "apps"}</span><ChevronDown size={15} /></summary>
      <ul className={styles.capacity}>
        <li><strong>Total</strong><span>{total.hosts} hosts · {total.instances} instances · {total.vcpu} vCPU · {memory(total.memory)}</span></li>
        {capacity.map(item => <li key={item.name}><strong>{item.name}</strong>
          <span>{item.hosts} {item.hosts === 1 ? "host" : "hosts"} · {item.instances} {item.instances === 1 ? "instance" : "instances"} · {item.vcpu} vCPU · {memory(item.memoryMiB)}</span>
        </li>)}
      </ul>
    </details>}
  </>;
}

export function BillingUsageView({ state, workspace, workspaceID, canManage }: {
  state: BillingState; workspace?: string; workspaceID?: string; canManage: boolean;
}) {
  const { usage, bill } = state;
  const started = billingStarted(state);
  const credit = bill.creditAppliedCents + bill.creditRemainingCents;
  return <>
    {started && <dl className={styles.metrics} aria-label="This billing period">
      <div><dt>Recorded usage</dt><dd>{money(bill.usageCents)}</dd><dd>{periodLabel(usage)}</dd></div>
      {credit > 0 ? <div><dt>Credit remaining</dt><dd>{money(bill.creditRemainingCents)}</dd>
        <dd>of {dollars(credit)} {planName(state.planId)} credit</dd></div>
        : usage.forecast && <div><dt>Projected usage</dt><dd>{money(usage.forecast.usageCents)}</dd>
          <dd>Based on the last {usage.forecast.sampleDays} days</dd></div>}
      <div><dt>Estimated total</dt><dd>{money(bill.totalCents)}</dd>
        <dd><Link href={billingPath("invoices", workspace)} aria-label="View estimate in invoices, USD before tax">USD, before tax <ArrowRight size={13} aria-hidden="true" /></Link></dd></div>
    </dl>}
    {!started && usage.eventCount > 0 && <p className={styles.notice}>Billing is inactive. <Link href={billingPath("plans", workspace)}>View plans</Link></p>}
    {usage.eventCount > 0 ? <DailySpend usage={usage} /> : <div className={styles.empty}>
      <ChartNoAxesColumn size={30} strokeWidth={1.5} aria-hidden="true" />
      <h2>No recorded usage yet</h2>
      <p>{started ? "Daily spending will appear here as your resources run."
        : !state.checkoutEnabled ? "Daily spending will appear here when you start using resources."
        : !canManage ? "A workspace owner can set up billing to start using paid resources."
        : state.checkout && state.checkout.status !== "expired" ? "Finish setting up billing to start using paid resources."
        : "Choose a plan and add a payment method to start using paid resources."}</p>
      {!started && <Link href={billingPath("plans", workspace)} className={shell.primaryButton}>View plans <ArrowRight size={14} aria-hidden="true" /></Link>}
    </div>}
    <Resources usage={usage} />
    <WrenAIUsageSection workspaceId={workspaceID} />
    <footer className={styles.usageFooter}>
      <PaymentMethod state={state} />
      {state.meteredAt && (started || usage.eventCount > 0) && <span className={styles.note}>Last checked {new Date(state.meteredAt).toLocaleString("en-US", { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" })}</span>}
    </footer>
  </>;
}

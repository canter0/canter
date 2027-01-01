"use client";

import { Minus, Plus } from "@/components/ui-icons";
import { ciComparison, ciEstimate, entrySandboxSize, runnerSizes, sandboxComparison, type ComparisonRow } from "@/lib/infrastructure-pricing";
import styles from "./workspace-setup.module.css";

export type Example = { type: "ci" | "sandbox"; units: number };
const money = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD" });

export function estimate({ type, units }: Example) {
  const ci = type === "ci";
  const count = units * (ci ? 5 : 1);
  const quote = ci ? ciEstimate(runnerSizes[0].id, 80, count)! : null;
  const rows: ComparisonRow[] = quote
    ? ciComparison(runnerSizes[0], quote.billableMinutes, quote.executionMinutes).rows.filter(row => ["Canter", "Blacksmith", "GitHub Actions"].includes(row.name))
    : sandboxComparison(entrySandboxSize, 1, count, 100, 1).rows.filter(row => ["Canter", "Daytona"].includes(row.name));
  const amount = count.toLocaleString("en-US") + (ci ? (count === 1 ? " job" : " jobs") : count === 1 ? " hour" : " hours");
  const prices = rows.map(row => ({
    ...row,
    value: money.format(row.low) + (row.high > row.low ? "–" + money.format(row.high) : ""),
  }));
  return {
    amount,
    summary: (ci ? "CI reference" : "Sandbox") + " · " + amount + " · " + prices[0].value + " estimated",
    shape: ci ? "2 vCPU Linux runner · 80 minutes each" : "1 vCPU, 2 GiB of RAM",
    rows: prices,
  };
}

export function PricingControls({ example, update }: { example: Example; update: (next: Example) => void }) {
  const { amount, shape, rows } = estimate(example);
  return (
    <div className={styles.pricing}>
      <div className={styles.segment} role="group" aria-label="Example workload">
        {(["ci", "sandbox"] as const).map(type => (
          <button key={type} type="button" aria-pressed={type === example.type} onClick={() => update({ type, units: example.units })}>
            {type === "ci" ? "CI" : "Sandbox"}
          </button>
        ))}
      </div>
      <div className={styles.runtime} role="group" aria-label="Paid runtime">
        <span>{example.type === "ci" ? "Jobs / month" : "Awake time"}<small>{shape}</small></span>
        <div>
          <button type="button" aria-label="Decrease runtime" disabled={example.units <= 1}
            onClick={() => update({ ...example, units: example.units - 1 })}><Minus size={15} /></button>
          <strong>{amount}</strong>
          <button type="button" aria-label="Increase runtime" disabled={example.units >= 50}
            onClick={() => update({ ...example, units: example.units + 1 })}><Plus size={15} /></button>
        </div>
      </div>
      <p className={styles.estimate} aria-live="polite">
        {example.type === "ci" ? <>Reference rate: <strong>{rows[0].value}</strong> for {amount} of 80 minutes each, after the included hour. Paid execution is limited access.</> : <>On Canter, {amount} of sandbox time would cost <strong>{rows[0].value}</strong> before credits.</>}
      </p>
      <details className={styles.sources}>
        <summary>Rates and sources</summary>
        <p>{example.type === "ci" ? "Each job includes the first hour; other providers use total execution at list rates." : "Count only hours the sandbox is awake. The range reflects Canter’s different sandbox rates."} Estimates exclude plan fees and credits.</p>
        {rows.map(row => <a key={row.name} target="_blank" rel="noreferrer" href={row.source ?? "/pricing/infra"}>
          {row.name}<span className="sr-only"> {row.value}, see rates</span>
        </a>)}
      </details>
    </div>
  );
}

export function PricingPreview({ example, compact }: { example: Example; compact?: boolean }) {
  const { amount, rows } = estimate(example);
  // A fixed scale per workload lets the bars respond to the selected runtime.
  const ceiling = Math.max(...rows.map(row => row.high)) * 50 / example.units;
  return <div className={styles.chart} data-compact={compact || undefined}>
    <p>{example.type === "ci" ? "CI" : "Sandbox"} · {amount}<small>Estimated USD before credits</small></p>
    {rows.map(row => <div key={row.name}>
      <span>{row.name}</span><strong>{row.value}</strong>
      <i style={{ transform: `scaleX(${row.high / ceiling})` }} />
    </div>)}
  </div>;
}

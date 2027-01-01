"use client";

import { useState } from "react";
import { CIEstimateBreakdown } from "@/components/ci-estimate-breakdown";
import { ciDefaults, ciEstimate, ciEstimateFromParams, ciMaxJobs, ciMaxMinutes, ciMoney, ciRate } from "@/lib/infrastructure-pricing";
import { MachineArt } from "@/components/machine-art";
import { PriceHint } from "@/components/price-hint";
import { ArrowRight, ChevronDown } from "@/components/ui-icons";
import {
  infraEstimate, infraEstimateLabel, infraEstimateParams, infraSizeLabel, infraWorkloads,
  isInfraWorkload, maxInstances, vpsRuntimeOptions, type InfraWorkload,
} from "@/lib/pricing-estimate";
import controls from "@/components/price-controls.module.css";
import styles from "../pricing.module.css";

function Choices({ name, label, options, value, onChange }: {
  name: string; label: string; options: { id: string; label: string }[]; value: string; onChange: (value: string) => void;
}) {
  return <fieldset>
    <legend className={name === "workload" ? "sr-only" : undefined}>{label}</legend>
    <div className={name === "workload" ? controls.tabs : styles.choices}>
      {options.map(option => <label key={option.id}>
        <input type="radio" className="sr-only" name={name} value={option.id} checked={value === option.id} onChange={() => onChange(option.id)} />
        <span>{option.label}</span>
      </label>)}
    </div>
  </fieldset>;
}

function defaults(workload: InfraWorkload) {
  const { sizes, defaultAmount } = infraWorkloads[workload];
  return {
    size: sizes[0].id, amount: String(defaultAmount), instances: "1",
    perJob: workload === "ci", jobMinutes: String(ciDefaults.jobMinutes), jobs: String(ciDefaults.jobs),
  };
}

// Keep the last valid quote shareable without adding a history entry for each digit.
function updateAddress(workload: InfraWorkload, { size, amount, instances, perJob, jobMinutes, jobs }: ReturnType<typeof defaults>) {
  const params = perJob
    ? new URLSearchParams({ workload, size, jobMinutes, jobs })
    : infraEstimateParams(workload, size, Number(amount), Number(instances));
  if (perJob ? !ciEstimateFromParams(params) : !infraEstimate(workload, size, Number(amount), Number(instances))) return;
  const url = new URL(window.location.href);
  for (const key of ["instances", "jobMinutes", "jobs", "amount"]) url.searchParams.delete(key);
  params.forEach((value, key) => {
    url.searchParams.set(key, value);
  });
  window.history.replaceState(null, "", url);
}

const terms = {
  ci: "Each job includes one free hour. Eligible owners can enable paid time in CI settings and set a monthly cap.",
  vps: "Billing continues until deletion, even while stopped. Review the exact quote before approval.",
  sandboxes: "Compute pauses during sleep. The range covers both sandbox rates.",
};

export function PricingCalculator({ initial, preset }: {
  initial: InfraWorkload; preset?: Partial<ReturnType<typeof defaults>>;
}) {
  const [workload, setWorkload] = useState(initial);
  const [choices, setChoices] = useState(() => ({
    sandboxes: defaults("sandboxes"), ci: defaults("ci"), vps: defaults("vps"),
    [initial]: { ...defaults(initial), ...preset },
  }));
  const config = infraWorkloads[workload];
  const { size, amount, instances, perJob, jobMinutes, jobs } = choices[workload];
  const quote = perJob && /^\d+$/.test(jobMinutes) && /^\d+$/.test(jobs)
    ? ciEstimate(size, Number(jobMinutes), Number(jobs)) : null;
  const estimate = perJob ? quote : infraEstimate(workload, size, Number(amount), Number(instances));
  const price = workload === "ci" && estimate ? ciMoney(estimate.total.low) : estimate ? infraEstimateLabel(estimate.total) : "—";
  const level = config.sizes.findIndex(option => option.id === size) + 1;

  function update(change: Partial<ReturnType<typeof defaults>>) {
    const next = { ...choices[workload], ...change };
    setChoices({ ...choices, [workload]: next });
    updateAddress(workload, next);
  }

  function switchWorkload(value: string) {
    if (!isInfraWorkload(value)) return;
    setWorkload(value);
    updateAddress(value, choices[value]);
  }

  return (
    <form action="/pricing/infra/start" method="get" className={styles.calculatorForm} aria-label="Estimate your setup">
      <div className={styles.fields}>
        <Choices name="workload" label="Workload" value={workload} onChange={switchWorkload}
          options={(["sandboxes", "ci", "vps"] as const).map(id => ({ id, label: infraWorkloads[id].label }))} />
        {workload === "vps" ? (
          <div className={styles.servers}>
            <label className={styles.input}>
              <span>Server size</span>
              <span className={styles.select}>
                <select name="size" value={size} onChange={event => update({ size: event.target.value })}>
                  {infraWorkloads.vps.sizes.map(option => (
                    <option key={option.id} value={option.id}>{option.name} · {infraSizeLabel(option)}</option>
                  ))}
                </select>
                <ChevronDown size={17} />
              </span>
            </label>
            <label className={styles.input}>
              <span>Instances</span>
              <input name="instances" type="number" inputMode="numeric" value={instances}
                min={1} max={maxInstances} step={1} required onChange={event => update({ instances: event.target.value })}
                aria-invalid={!estimate} aria-describedby={!estimate ? "instances-error" : undefined} />
            </label>
            {!estimate && <span id="instances-error" className={styles.amountError} role="alert">
              Enter a whole number from 1 to {maxInstances}.
            </span>}
          </div>
        ) : (
          <Choices name="size" label={workload === "ci" ? "Runner size" : "Sandbox size"} value={size}
            onChange={size => update({ size })}
            options={config.sizes.map(option => ({ id: option.id, label: infraSizeLabel(option) }))} />
        )}
        {workload === "vps" ? (
          <Choices name="amount" label={config.amountLabel} value={amount} onChange={amount => update({ amount })}
            options={vpsRuntimeOptions.map(hours => ({ id: String(hours), label: hours + " hours" }))} />
        ) : perJob ? (
          <div className={styles.jobs}>
            <label className={styles.input}>
              <span>Minutes per job</span>
              <input name="jobMinutes" type="number" inputMode="numeric" min={1} max={ciMaxMinutes} step={1} required
                value={jobMinutes} onChange={event => update({ jobMinutes: event.target.value })} />
            </label>
            <label className={styles.input}>
              <span>Jobs per month</span>
              <input name="jobs" type="number" inputMode="numeric" min={0} max={ciMaxJobs} step={1} required
                value={jobs} onChange={event => update({ jobs: event.target.value })} />
            </label>
            {!quote && <span role="alert" className={styles.amountError}>
              Enter 1–{ciMaxMinutes} minutes per job and 0–{ciMaxJobs.toLocaleString("en-US")} jobs.
            </span>}
          </div>
        ) : (
          <label className={styles.input}>
            <span>{config.amountLabel}</span>
            <input name="amount" type="number" inputMode="numeric" value={amount}
              aria-invalid={!estimate} aria-describedby={!estimate ? "amount-error" : undefined}
              min={1} max={config.max} step={1} onChange={event => update({ amount: event.target.value })} required />
            {!estimate && <span className={styles.amountError} role="alert" id="amount-error">
              Enter a whole number from 1 to {config.max.toLocaleString("en-US")}.
            </span>}
          </label>
        )}
        <p className={styles.condition}>
          {terms[workload]}
          {workload === "ci" && <button type="button" className={styles.mode} onClick={() => update({
            perJob: !perJob, ...(quote && quote.billableMinutes > 0 && quote.billableMinutes <= config.max
              ? { amount: String(quote.billableMinutes) } : {}),
          })}>{perJob ? "Enter paid minutes instead" : "Estimate by job length"}</button>}
        </p>
      </div>
      <div className={styles.result} data-kind={workload}>
        <div key={workload} className={styles.art}>
          <MachineArt kind={workload} level={workload === "ci" ? level * 2 : level} />
        </div>
        <div className={styles.resultTitle}>
          Monthly compute
          <PriceHint>Estimate in USD before taxes. Plan fees, credits, storage and transfer are separate.</PriceHint>
        </div>
        <div className={styles.estimate} data-long={price.length > 13} role="status" aria-atomic="true">
          {price}
        </div>
        {quote && <>
          <p className={styles.ciRate}>{ciMoney(quote.perJob)} / job · {ciRate(quote.runner)} after the first hour</p>
          <CIEstimateBreakdown quote={quote} />
        </>}
        <button type="submit" className={styles.primaryButton} disabled={!estimate}>
          Ask Canter <ArrowRight size={17} />
        </button>
      </div>
    </form>
  );
}

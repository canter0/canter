"use client";

import { useState } from "react";
import { CIEstimateBreakdown } from "@/components/ci-estimate-breakdown";
import { WorkspaceIcon } from "@/components/workspace-icon";
import {
  ciAvailability, ciDefaults, ciEstimate, ciMaxJobs, ciMaxMinutes, ciMoney, ciRate,
} from "@/lib/infrastructure-pricing";
import { infraEstimate, infraEstimateLabel, infraSizeLabel, infraWorkloads, isInfraWorkload, vpsRuntimeOptions, type InfraWorkload } from "@/lib/pricing-estimate";
import styles from "../pricing.module.css";

const wholeNumber = /^\d+$/;

export function PricingCalculator() {
  const [workload, setWorkload] = useState<InfraWorkload>("vps");
  const config = infraWorkloads[workload];
  const [size, setSize] = useState(infraWorkloads.vps.sizes[0].id);
  const [amount, setAmount] = useState(String(infraWorkloads.vps.defaultAmount));
  const [jobMinutes, setJobMinutes] = useState<string>(String(ciDefaults.jobMinutes));
  const [jobs, setJobs] = useState<string>(String(ciDefaults.jobs));
  const isCI = workload === "ci";
  const quote = wholeNumber.test(jobMinutes) && wholeNumber.test(jobs)
    ? ciEstimate(size, Number(jobMinutes), Number(jobs))
    : null;
  const estimate = isCI ? quote : infraEstimate(workload, size, Number(amount));
  const minutesError = isCI && !quote
    ? !wholeNumber.test(jobMinutes) || Number(jobMinutes) < 1 || Number(jobMinutes) > ciMaxMinutes
      ? `Enter minutes per job as a whole number from 1 to ${ciMaxMinutes}.`
      : `Enter jobs per month as a whole number from 0 to ${ciMaxJobs.toLocaleString("en-US")}.`
    : "";

  function changeWorkload(value: string) {
    if (!isInfraWorkload(value)) return;
    const next = infraWorkloads[value];
    setWorkload(value);
    setSize(next.sizes[0].id);
    setAmount(String(next.defaultAmount));
    setJobMinutes(String(ciDefaults.jobMinutes));
    setJobs(String(ciDefaults.jobs));
  }

  return (
    <section className={styles.calculator} aria-labelledby="estimate-title">
      <h2 id="estimate-title">Estimate your setup</h2>
      <form action="/pricing/infra/start" method="get" className={styles.calculatorForm}>
        <div className={styles.fields}>
          <label>
            <span>Workload</span>
            <select name="workload" value={workload} onChange={event => changeWorkload(event.target.value)}>
              {Object.entries(infraWorkloads).map(([id, option]) => <option key={id} value={id}>{option.label}</option>)}
            </select>
          </label>
          <label>
            <span>{isCI ? "Runner size" : "Size"}</span>
            <select name="size" value={size} onChange={event => setSize(event.target.value)}>
              {config.sizes.map(option => <option key={option.id} value={option.id}>{infraSizeLabel(option)}</option>)}
            </select>
          </label>
          {isCI ? <>
            <label>
              <span>Minutes per job</span>
              <input name="jobMinutes" aria-label="Minutes per job" type="number" inputMode="numeric" min={1} max={ciMaxMinutes} step={1} value={jobMinutes} onChange={event => setJobMinutes(event.target.value)} required />
            </label>
            <label>
              <span>Jobs per month</span>
              <input name="jobs" aria-label="Jobs per month" type="number" inputMode="numeric" min={0} max={ciMaxJobs} step={1} value={jobs} onChange={event => setJobs(event.target.value)} required />
            </label>
          </> : <label>
            <span>{config.amountLabel}</span>
            {workload === "vps" ? (
              <select name="amount" value={amount} onChange={event => setAmount(event.target.value)}>
                {vpsRuntimeOptions.map(hours => <option key={hours} value={hours}>{hours} hours</option>)}
              </select>
            ) : (
              <input name="amount" type="number" inputMode="numeric" value={amount} min={1} max={config.max} step={1} onChange={event => setAmount(event.target.value)} required />
            )}
          </label>}
        </div>
        <div className={styles.result}>
          <div role="status">
            <p>Estimated compute</p>
            {isCI ? quote ? <>
              <div className={styles.estimate}>
                {ciMoney(quote.total.low)} <span>/ month</span>
              </div>
              <p className={styles.ciRate}>{ciMoney(quote.perJob)} / job · {ciRate(quote.runner)} after the first hour</p>
              <CIEstimateBreakdown quote={quote} />
            </> : <>
              <div className={styles.estimate}>—</div>
              {minutesError && <p role="alert" className={styles.inputError}>{minutesError}</p>}
            </> : <>
              <div className={styles.estimate}>
                {estimate ? <>{infraEstimateLabel(estimate.total)} <span>/ month</span></> : "—"}
              </div>
            </>}
          </div>
          <button type="submit" className={styles.primaryButton} disabled={!estimate}>
            Ask Canter <WorkspaceIcon name="external" width={19} height={19} />
          </button>
        </div>
      </form>
      <p className={styles.note}>
        Compute estimate in USD, before tax.
        {workload === "sandboxes" ? " Sandbox rates vary by configuration and tariff." : null}
        {isCI ? " Execution excludes queue time and assumes every job runs the same duration." : null}
        {isCI && quote && quote.billableMinutes > 0 ? ` ${ciAvailability}` : null}
        {isCI && quote && quote.executionMinutes > 31 * 24 * 60 ? " This volume requires parallel runners." : null}
      </p>
    </section>
  );
}

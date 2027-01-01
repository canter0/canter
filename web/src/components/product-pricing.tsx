import Link from "next/link";
import { useState } from "react";
import {
  ciFreeMinutes, ciPaidMinutes, monthHours, runnerSizes, sandboxSizes, vpsMonthly, vpsPresets,
} from "@/lib/infrastructure-pricing";
import {
  infraEstimate, infraEstimateHref, infraEstimateLabel, infraSizeLabel, infraWorkloads, type InfraWorkload,
} from "@/lib/pricing-estimate";
import { PriceHint } from "./price-hint";
import { ArrowRight, Check } from "./ui-icons";
import home from "@/app/home.module.css";
import styles from "./product-pricing.module.css";

type Selection = { index: number; setIndex: (index: number) => void };

function ServerSizes({ index, setIndex }: Selection) {
  return (
    <fieldset className={styles.sizes}>
      <legend className="sr-only">Compare server sizes</legend>
      <div className={styles.row} aria-hidden="true">
        <span>Size</span><span>vCPU</span><span>RAM</span><span>Disk</span><span>{monthHours} h</span>
      </div>
      {vpsPresets.map((size, i) => (
        <label className={styles.row} key={size.id}>
          <input type="radio" name="server-preset" className="sr-only" checked={index === i}
            onChange={() => setIndex(i)}
            aria-label={`${size.name}, ${infraSizeLabel(size)}, ${size.disk} GiB disk, ${infraEstimateLabel(vpsMonthly(size))} per ${monthHours} hours`} />
          <span><i><Check size={12} /></i>{size.name}</span>
          <span>{size.cpu}</span>
          <span>{size.ram < 1 ? `${size.ram * 1024} MiB` : `${size.ram} GiB`}</span>
          <span>{size.disk} GiB</span>
          <span>{infraEstimateLabel(vpsMonthly(size))}</span>
        </label>
      ))}
    </fieldset>
  );
}

const repetitions = 20;
const ticks = 24;

function TimeDial({ ci, value, onChange }: {
  ci: boolean; value: number; onChange: (value: number) => void;
}) {
  const step = ci ? 5 : 1;
  const label = ci ? "Time per job" : "Time awake per day";
  const duration = ci ? `${value} min` : `${value} ${value === 1 ? "hour" : "hours"}`;
  return (
    <div className={styles.dial}>
      <div className={styles.title}>
        <span>{label}</span>
        <strong>{duration}</strong>
      </div>
      <div className={styles.ruler}>
        <div className={styles.bars} aria-hidden="true">
          {Array.from({ length: ticks }, (_, i) => {
            const end = (i + 1) * step;
            return <i key={i} data-used={end <= value} data-included={ci && end <= ciFreeMinutes} />;
          })}
        </div>
        <input aria-label={label} aria-valuetext={duration} type="range" value={value}
          min={step} step={step} max={ticks * step} onChange={e => onChange(e.currentTarget.valueAsNumber)} />
      </div>
      <div className={styles.legend}>
        {ci ? <>
          <span data-included>{Math.min(value, ciFreeMinutes)} min free</span>
          <span>{ciPaidMinutes(value, 1)} min paid</span>
        </> : <>
          <span>{value} h awake</span>
          <span data-idle>{24 - value} h asleep</span>
        </>}
      </div>
    </div>
  );
}

const terms = {
  sandboxes: "Compute pauses during sleep. Saved storage is billed separately.",
  ci: "Each job gets its own free hour. Paid runtime requires an owner to opt in.",
  vps: "Billing continues while stopped and ends when deletion is verified.",
};

export function ProductPricing({ kind, index, setIndex }: Selection & { kind: InfraWorkload }) {
  const ci = kind === "ci";
  const server = kind === "vps";
  const [duration, setDuration] = useState(ci ? 110 : 5);
  const size = server ? vpsPresets[index] : ci ? runnerSizes[index] : sandboxSizes[0];
  const amount = server ? monthHours : ci ? ciPaidMinutes(duration, repetitions) : duration * repetitions * 60;
  const unit = server ? `per ${monthHours} hours` : ci
    ? `for ${amount.toLocaleString("en-US")} paid minutes` : `for ${amount / 60} awake hours`;
  const estimate = infraEstimate(kind, size.id, amount);
  // The full calculator takes positive billable minutes. Free jobs need no paid quote.
  const free = ci && amount === 0;

  return (
    <section className={styles.pricing} aria-label={`${infraWorkloads[kind].label} pricing`}>
      <div className={styles.quote}>
        <div className={styles.caption}>
          {server ? `${vpsPresets[index].name} server` : ci ? `${repetitions} CI jobs` : `${repetitions} workdays`}
          <PriceHint>
            Estimates in USD before tax and plan credits.
            {server && " Sizes are minimums. Confirm the available machine and final price before approval."}
            {ci && " Only execution time counts. Paid time is metered by the second."}
            {kind === "sandboxes" && " Your resource class determines which rate applies."}
          </PriceHint>
        </div>
        <h2 aria-live="polite" aria-atomic="true">
          {estimate ? infraEstimateLabel(estimate.total) : free ? "$0" : "—"}
          <span>{free ? "within the free hour per job" : unit}</span>
        </h2>
      </div>
      {server ? <ServerSizes index={index} setIndex={setIndex} />
        : <TimeDial ci={ci} value={duration} onChange={setDuration} />}
      <div className={styles.terms}>
        <p>{infraSizeLabel(size)}{server && ` · ${vpsPresets[index].disk} GiB disk`}</p>
        <p>{terms[kind]}</p>
        {estimate ? (
          <Link className={home.secondary} href={infraEstimateHref(kind, size.id, amount)} prefetch={false}>
            Estimate cost <ArrowRight size={17} />
          </Link>
        ) : free && (
          <Link className={home.secondary} href="/docs/ci/runners">How billing works <ArrowRight size={17} /></Link>
        )}
      </div>
    </section>
  );
}

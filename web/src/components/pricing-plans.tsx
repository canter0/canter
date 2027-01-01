"use client";

import Link from "next/link";
import { useState, type CSSProperties } from "react";
import { dollars, estimateBill, planStartURL, pricingCatalog, type PlanID } from "@/lib/pricing";
import { PriceHint } from "./price-hint";
import { ArrowRight } from "./ui-icons";
import controls from "./price-controls.module.css";
import styles from "@/app/pricing/pricing.module.css";

export function PricingPlans() {
  const [usage, setUsage] = useState(800);
  const limit = 10000;
  return (
    <>
      <section className={styles.planGrid} aria-label="Pricing plans">
        {pricingCatalog.plans.map(plan => {
          const id = plan.id as PlanID;
          const isPro = id === "pro";
          return (
            <article key={id} className={styles.planCard} aria-labelledby={id + "-title"}>
              <div className={styles.paint} aria-hidden="true" />
              <div className={styles.planBody}>
                <h2 id={id + "-title"}>{plan.name}</h2>
                <div className={styles.planPrice}>{dollars(plan.monthlyCents)} <span>/ month</span></div>
                <p>{isPro
                  ? `Includes ${dollars(plan.includedUsageCents)} in monthly credit toward eligible usage.`
                  : "No subscription fee. Pay for the resources you use."}</p>
                <Link href={planStartURL(id)} className={isPro ? styles.primaryButton : styles.secondaryButton}>
                  {isPro ? "Start with Pro" : "Pay as you go"} <ArrowRight size={17} />
                </Link>
              </div>
            </article>
          );
        })}
      </section>
      <section className={styles.bill} aria-labelledby="bill-title" id="compare">
        <div className={styles.spend}>
          <div className={styles.sectionTitle}>
            <h2 id="bill-title">Compare your bill</h2>
            <PriceHint>Monthly estimates in USD before tax. Pro credit applies to eligible usage up to the included amount. Your model provider bills separately.</PriceHint>
          </div>
          <label>
            <span>Eligible usage per month <strong>{dollars(usage)}</strong></span>
            <input className={controls.range} type="range" min={0} max={limit} step={100}
              value={usage} aria-valuetext={dollars(usage)} aria-label="Eligible usage per month"
              style={{ "--value": `${100 * usage / limit}%` } as CSSProperties}
              onChange={event => setUsage(event.currentTarget.valueAsNumber)} />
          </label>
          <Link className={styles.textLink} href="/pricing/infra">Infrastructure rates <ArrowRight size={17} /></Link>
        </div>
        <div className={styles.totals} role="status" aria-atomic="true">
          {pricingCatalog.plans.map(plan => {
            const bill = estimateBill(plan.id as PlanID, usage);
            return (
              <div key={plan.id} className={styles.row}>
                <div>
                  <strong>{plan.name}</strong>
                  <p>{bill.subscriptionCents
                    ? `${dollars(bill.subscriptionCents)} plan + ${dollars(bill.additionalUsageCents)} beyond credit`
                    : `${dollars(usage)} in usage`}</p>
                </div>
                <span>{dollars(bill.totalCents)}</span>
              </div>
            );
          })}
        </div>
      </section>
    </>
  );
}

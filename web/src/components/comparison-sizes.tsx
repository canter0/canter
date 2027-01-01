"use client";

import { useState, type ReactNode } from "react";
import { PriceHint } from "./price-hint";
import styles from "./comparison.module.css";

type Option = { name: string; table: ReactNode };

export function ComparisonSizes({ options, notes, heading }: { options: Option[]; notes: string; heading: string }) {
  const [selected, choose] = useState(0);
  return (
    <section className={styles.prices} aria-labelledby="comparison-heading">
      <div className={styles.toolbar}>
        <div className={styles.label}>
          <h2 id="comparison-heading">{heading}</h2>
          <PriceHint label="How these estimates work">{notes}</PriceHint>
        </div>
        {options.length > 1 && (
          <div className={styles.sizes} role="group" aria-label="Machine size">
            {options.map(({ name }, index) => (
              <button type="button" key={name} aria-pressed={selected === index} onClick={() => choose(index)}>{name}</button>
            ))}
          </div>
        )}
      </div>
      <div aria-live="polite">
        {options.map(({ name, table }, index) => <div key={name} hidden={selected !== index}>{table}</div>)}
      </div>
    </section>
  );
}

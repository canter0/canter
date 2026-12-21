import type { ciEstimate } from "@/lib/infrastructure-pricing";
import styles from "./ci-estimate-breakdown.module.css";

const number = new Intl.NumberFormat("en-US");

export function CIEstimateBreakdown({ quote }: { quote: NonNullable<ReturnType<typeof ciEstimate>> }) {
  const rows = [
    ["Execution", quote.executionMinutes],
    ["Included", quote.includedMinutes],
    ["Billable", quote.billableMinutes],
  ] as const;
  return <dl className={styles.breakdown}>
    {rows.map(([label, minutes]) => <div key={label}>
      <dt>{label}</dt>
      <dd>{number.format(minutes)} min</dd>
    </div>)}
  </dl>;
}

import Link from "next/link";
import type { ReactNode } from "react";
import type { AcquisitionLandingPath } from "@/lib/acquisition";
import type { ComparisonRow, Estimate } from "@/lib/infrastructure-pricing";
import { infraEstimateHref } from "@/lib/pricing-estimate";
import { AcquisitionVisit } from "./acquisition-visit";
import { JsonLd } from "./json-ld";
import { LandingFooter } from "./landing-closing";
import { SiteHeader } from "./site-header";
import { WorkspaceIcon } from "./workspace-icon";
import home from "@/app/home.module.css";
import styles from "./comparison.module.css";

const moneyFormatters = new Map<number, Intl.NumberFormat>();

export function money(amount: number, digits = 2) {
  let formatter = moneyFormatters.get(digits);
  if (!formatter) {
    formatter = new Intl.NumberFormat("en-US", {
      style: "currency", currency: "USD", minimumFractionDigits: digits, maximumFractionDigits: digits,
    });
    moneyFormatters.set(digits, formatter);
  }
  return formatter.format(amount);
}

export function priceLabel(estimate: Estimate, digits = 2) {
  const low = money(estimate.low, digits);
  const high = money(estimate.high, digits);
  return low === high ? low : `${low}–${high}`;
}

export function faqJsonLd(questions: readonly { question: string; answer: string }[]) {
  return {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    mainEntity: questions.map(({ question, answer }) => ({
      "@type": "Question",
      name: question,
      acceptedAnswer: { "@type": "Answer", text: answer },
    })),
  };
}

export function ComparisonPage({ landingPath, title, description, jsonLd, children }: {
  landingPath: AcquisitionLandingPath;
  title: string;
  description: string;
  jsonLd?: Record<string, unknown>;
  children: ReactNode;
}) {
  return (
    <div className={home.landing}>
      <AcquisitionVisit landingPath={landingPath} />
      {jsonLd ? <JsonLd data={jsonLd} /> : null}
      <div className={home.frame}>
        <SiteHeader sticky />
        <main className={styles.main}>
          <header className={styles.heading}>
            <h1>{title}</h1>
            <p>{description}</p>
          </header>
          {children}
        </main>
        <LandingFooter />
      </div>
    </div>
  );
}

// Match the same provider in both columns even if the two lists sort differently.
export function compareUsage(light: ComparisonRow[], heavy: ComparisonRow[]) {
  return light.flatMap(row => {
    const match = heavy.find(other => other.name === row.name);
    return match ? [{ name: row.name, source: row.source ?? match.source, costs: [row, match] as [Estimate, Estimate] }] : [];
  });
}

export function DualCostTable({ label, workload, size, rows }: {
  label: string;
  workload: "ci" | "sandboxes";
  size: string;
  rows: { name: string; source?: string; costs: [Estimate, Estimate] }[];
}) {
  const columns = workload === "ci"
    ? [{ label: "5,000 paid minutes", amount: 5000 }, { label: "20,000 paid minutes", amount: 20000 }]
    : [{ label: "120 awake hours", amount: 120 * 60 }, { label: "500 awake hours", amount: 500 * 60 }];
  return (
    <div className={styles.tableFrame}>
      <table className={styles.table}>
        <caption className="sr-only">{label}</caption>
        <thead>
          <tr><th scope="col">Provider</th>{columns.map(column => <th key={column.amount} scope="col">{column.label}</th>)}</tr>
        </thead>
        <tbody>
          {rows.map(({ name, source, costs }) => (
            <tr key={name} data-canter={name === "Canter" || undefined}>
              <th scope="row">{source ? <a href={source}>{name}</a> : name}</th>
              {columns.map(({ label: duration, amount }, index) => (
                <td key={amount}>
                  {name === "Canter" ? (
                    <Link href={infraEstimateHref(workload, size, amount)} aria-label={`${priceLabel(costs[index])} for ${duration}. Edit estimate`}>
                      {priceLabel(costs[index])}
                    </Link>
                  ) : priceLabel(costs[index])}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function ComparisonFAQ({ questions }: { questions: readonly { question: string; answer: string }[] }) {
  return (
    <section className={`${styles.section} ${styles.faq}`} aria-labelledby="faq-title">
      <JsonLd data={faqJsonLd(questions)} />
      <h2 id="faq-title">Frequently asked questions</h2>
      {questions.map(({ question, answer }) => (
        <details key={question}>
          <summary>{question}<WorkspaceIcon name="plus" width={18} height={18} /></summary>
          <div className={styles.answer}><p>{answer}</p></div>
        </details>
      ))}
    </section>
  );
}

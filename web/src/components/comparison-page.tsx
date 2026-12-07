import type { ReactNode } from "react";
import type { AcquisitionLandingPath } from "@/lib/acquisition";
import type { ComparisonRow, Estimate } from "@/lib/infrastructure-pricing";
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

export function ProviderTable({ label, rows, costHeading }: {
  label: string;
  rows: ComparisonRow[];
  costHeading: string;
}) {
  return (
    <div className={styles.tableFrame}>
      <table className={styles.table}>
        <caption className="sr-only">{label}</caption>
        <thead>
          <tr><th scope="col">Provider</th><th scope="col">{costHeading}</th></tr>
        </thead>
        <tbody>
          {rows.map(({ name, source, low, high }) => (
            <tr key={name} data-canter={name === "Canter" || undefined}>
              <th scope="row">{source ? <a href={source}>{name}</a> : name}</th>
              <td>{priceLabel({ low, high })}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function DualCostTable({ label, columns, rows }: {
  label: string;
  columns: [string, string];
  rows: { name: string; source?: string; costs: [Estimate, Estimate] }[];
}) {
  return (
    <div className={styles.tableFrame}>
      <table className={styles.table}>
        <caption className="sr-only">{label}</caption>
        <thead>
          <tr><th scope="col">Provider</th><th scope="col">{columns[0]}</th><th scope="col">{columns[1]}</th></tr>
        </thead>
        <tbody>
          {rows.map(({ name, source, costs }) => (
            <tr key={name} data-canter={name === "Canter" || undefined}>
              <th scope="row">{source ? <a href={source}>{name}</a> : name}</th>
              <td>{priceLabel(costs[0])}</td>
              <td>{priceLabel(costs[1])}</td>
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

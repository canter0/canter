import Link from "next/link";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { ciComparison, ciRate, runnerSizes, type Estimate } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/github-actions-runners", "GitHub Actions Runner Pricing — Canter", "Compare reference list rates for Canter managed GitHub Actions runners against GitHub-hosted and third-party runners. Canter includes the first hour of each job.");

function compare(index: number) {
  const size = runnerSizes[index];
  const light = ciComparison(size, 5000);
  const heavy = ciComparison(size, 20000);
  const rows = light.rows.flatMap(row => {
    const high = heavy.rows.find(other => other.name === row.name);
    return high ? [{ name: row.name, source: row.source, costs: [{ low: row.low, high: row.high }, { low: high.low, high: high.high }] as [Estimate, Estimate] }] : [];
  });
  return { size, rows };
}

const sizes = [compare(0), compare(1)];

const faq = [
  {
    question: "How do Canter runner prices compare to GitHub-hosted runners?",
    answer: `These are reference list rates for paid usage. Canter's rates are ${ciRate(runnerSizes[0])} for 2 vCPUs / 8 GiB and ${ciRate(runnerSizes[1])} for 4 vCPUs / 16 GiB after each job's included hour, versus published GitHub Actions Linux rates of $0.006 and $0.012 for comparable sizes. Longer jobs require paid execution in CI settings; access is limited.`,
  },
  {
    question: "When are GitHub-hosted runners a better fit?",
    answer: "GitHub-hosted runners include monthly minutes with GitHub plans and need no separate account. If your usage stays inside included minutes or you want zero additional vendors, staying on GitHub-hosted runners can be simpler.",
  },
  {
    question: "When is Canter a better fit?",
    answer: "Try Canter for jobs that finish within an hour. Longer jobs require paid execution in CI settings; access is limited, so check settings before moving required checks.",
  },
  {
    question: "Do I have to rewrite my workflows?",
    answer: "No. You keep the workflow and point the jobs you want to move at a Canter runner label. Check that the runner has the tools and environment those steps expect.",
  },
];

const pageJsonLd = {
  "@context": "https://schema.org",
  "@type": "WebPage",
  name: "GitHub Actions Runner Pricing — Canter",
  url: `${siteOrigin}/compare/github-actions-runners`,
  description: "Compare reference list rates for Canter managed GitHub Actions runners against GitHub-hosted and third-party runners. Canter includes the first hour of each job.",
  isPartOf: { "@type": "WebSite", name: "Canter", url: siteOrigin },
};

export default function CompareRunnersPage() {
  return (
    <ComparisonPage
      landingPath="/compare/github-actions-runners"
      title="GitHub Actions runner pricing"
      description="The first hour of each job is included. The tables compare paid-use reference rates; longer jobs require paid execution in CI settings and access is limited."
      jsonLd={pageJsonLd}
    >
      {sizes.map(({ size, rows }) => (
        <section key={size.id} className={styles.section} aria-labelledby={`compare-${size.id}`}>
          <h2 id={`compare-${size.id}`}>{size.cpu} vCPUs · {size.ram} GiB runner</h2>
          <DualCostTable
            label={`Estimated monthly cost for a ${size.cpu} vCPU, ${size.ram} GiB GitHub Actions runner`}
            columns={["5,000 paid minutes", "20,000 paid minutes"]}
            rows={rows}
          />
        </section>
      ))}
      <section className={styles.section} aria-labelledby="runner-notes">
        <h2 id="runner-notes">Included minutes and trade-offs</h2>
        <p className={styles.copy}>
          Rates checked December 6, 2026, from each provider&apos;s public pricing page. GitHub-hosted runners include monthly minutes with GitHub plans;
          the estimate above applies the published per-minute rates to paid usage. Plan fees, storage, and concurrency limits are separate.
        </p>
        <p className={styles.copy}>
          GitHub-hosted runners can fit better when your usage stays inside included minutes or you want no additional vendor. Try Canter for jobs that finish within an hour.
          Longer jobs require paid execution in CI settings; check availability before moving required checks.
        </p>
        <div className={styles.ctaRow}>
          <a href="/products/start?product=ci" className={styles.primaryButton}>Set up a Canter runner</a>
          <Link href="/ci" className={styles.secondaryButton}>CI overview<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/pricing/infra" className={styles.secondaryButton}>Infrastructure pricing<WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

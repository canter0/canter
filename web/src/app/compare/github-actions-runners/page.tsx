import Link from "next/link";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { ciComparison, runnerSizes, type Estimate } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/github-actions-runners", "GitHub Actions Runner Pricing — Canter", "Compare reference list rates for Canter managed GitHub Actions runners against GitHub-hosted and third-party runners. The pilot stops each job at 60 free minutes.");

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
    answer: "These are reference list rates only, not charges available in the pilot. Canter's reference rates are $0.002 per paid minute for 2 vCPUs / 8 GiB and $0.004 for 4 vCPUs / 16 GiB, versus published GitHub Actions Linux rates of $0.006 and $0.012 for comparable sizes.",
  },
  {
    question: "When are GitHub-hosted runners a better fit?",
    answer: "GitHub-hosted runners include monthly minutes with GitHub plans and need no separate account. If your usage stays inside included minutes or you want zero additional vendors, staying on GitHub-hosted runners can be simpler.",
  },
  {
    question: "When is Canter a better fit?",
    answer: "Try Canter for jobs that finish within an hour. Keep longer jobs on your current runners while paid overrun is unavailable.",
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
  description: "Compare reference list rates for Canter managed GitHub Actions runners against GitHub-hosted and third-party runners. The pilot stops each job at 60 free minutes.",
  isPartOf: { "@type": "WebSite", name: "Canter", url: siteOrigin },
};

export default function CompareRunnersPage() {
  return (
    <ComparisonPage
      landingPath="/compare/github-actions-runners"
      title="GitHub Actions runner pricing"
      description="The personal-repository pilot includes 60 free minutes per job. Jobs stop at that limit. The tables compare reference rates, not charges you can incur in the pilot."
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
          Keep longer jobs on your current runners while paid overrun is unavailable.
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

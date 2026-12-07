import Link from "next/link";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable, priceLabel,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { ciComparison, runnerSizes, type Estimate } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/github-actions-runners", "GitHub Actions Runner Pricing — Canter", "Compare Canter managed GitHub Actions runners against GitHub-hosted and third-party runners at 5,000 and 20,000 paid minutes per month.");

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
    answer: "Canter's default rates are $0.002 per paid minute for 2 vCPUs / 8 GiB and $0.004 for 4 vCPUs / 16 GiB, versus published GitHub Actions Linux rates of $0.006 and $0.012 for comparable sizes. At 20,000 paid minutes that is $40 or $80 on Canter versus $120 or $240 on GitHub Actions.",
  },
  {
    question: "When are GitHub-hosted runners a better fit?",
    answer: "GitHub-hosted runners include monthly minutes with GitHub plans and need no separate account. If your usage stays inside included minutes or you want zero additional vendors, staying on GitHub-hosted runners can be simpler.",
  },
  {
    question: "When is Canter a better fit?",
    answer: "Canter can fit better when paid minutes are the bottleneck: you keep your workflow files and point chosen jobs at a Canter runner label.",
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
  description: "Compare Canter managed GitHub Actions runners against GitHub-hosted and third-party runners at 5,000 and 20,000 paid minutes per month.",
  isPartOf: { "@type": "WebSite", name: "Canter", url: siteOrigin },
};

export default function CompareRunnersPage() {
  return (
    <ComparisonPage
      landingPath="/compare/github-actions-runners"
      title="GitHub Actions runner pricing"
      description={`Canter managed Linux runners: ${priceLabel({ low: runnerSizes[0].perMinute, high: runnerSizes[0].perMinute }, 3)} per paid minute at 2 vCPUs · 8 GiB and ${priceLabel({ low: runnerSizes[1].perMinute, high: runnerSizes[1].perMinute }, 3)} at 4 vCPUs · 16 GiB.`}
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
          GitHub-hosted runners can fit better when your usage stays inside included minutes or you want no additional vendor. Canter can fit better when
          paid minutes dominate: keep your workflows and point chosen jobs at a Canter runner label.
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

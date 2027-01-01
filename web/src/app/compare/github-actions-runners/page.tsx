import Link from "next/link";
import { ComparisonSizes } from "@/components/comparison-sizes";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable, compareUsage, priceLabel,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { ciComparison, runnerSizes } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/github-actions-runners", "GitHub Actions Runner Pricing — Canter", "Compare reference list rates for Canter managed GitHub Actions runners against GitHub-hosted and third-party runners. Canter includes the first hour of each job.");

function compare(index: number) {
  const size = runnerSizes[index];
  const light = ciComparison(size, 5000);
  const heavy = ciComparison(size, 20000);
  const rows = compareUsage(light.rows, heavy.rows);
  return { size, rows };
}

const sizes = [compare(0), compare(1)];

const faq = [
  {
    question: "How do Canter runner prices compare to GitHub-hosted runners?",
    answer: `For 20,000 paid minutes, Canter costs ${priceLabel(sizes[0].rows[0].costs[1])} on a 2 vCPU runner or ${priceLabel(sizes[1].rows[0].costs[1])} on 4 vCPUs. The corresponding GitHub Linux rates come to $120 and $240. Each provider’s free time applies before this comparison.`,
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
      description="Compare paid Linux runtime after each provider’s free time and credits."
      jsonLd={pageJsonLd}
    >
      <ComparisonSizes
        heading="Monthly runner cost"
        notes="USD list rates for the same paid minutes. Subtract each provider’s allowance first. Sengi Basic pools credits across jobs. Plan fees, storage and taxes are separate."
        options={sizes.map(({ size, rows }) => ({
          name: `${size.cpu} vCPUs · ${size.ram} GiB`,
          table: <DualCostTable
            label={`Estimated monthly compute for a ${size.cpu} vCPU, ${size.ram} GiB runner`}
            workload="ci" size={size.id}
            rows={rows}
          />,
        }))}
      />
      <section className={styles.section} aria-labelledby="github-actions-runners-notes">
        <h2 id="github-actions-runners-notes">The first hour is free</h2>
        <p className={styles.copy}>Canter includes 60 minutes per job. Additional time costs ${runnerSizes[0].perMinute.toFixed(4)}/min on 2 vCPUs or ${runnerSizes[1].perMinute.toFixed(4)}/min on 4 vCPUs when paid runtime is enabled. Check availability in CI settings before moving longer jobs.</p>
        <div className={styles.ctaRow}>
          <a href="/products/start?product=ci" className={styles.primaryButton}>Set up a Canter runner</a>
          <Link href="/ci" className={styles.secondaryButton}>CI overview<WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

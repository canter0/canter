import Link from "next/link";
import { ComparisonSizes } from "@/components/comparison-sizes";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable, compareUsage,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { sandboxComparison, sandboxSizes } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/e2b", "Canter vs E2B Sandbox Pricing — Canter", "Compare Canter and E2B Linux sandbox compute for 2 vCPU / 4 GiB and 2 vCPU / 8 GiB at 120 and 500 awake hours per month, including E2B Pro plan fees.");

const names = ["Canter", "E2B"];

function compare(sizeId: string) {
  const size = sandboxSizes.find(shape => shape.id === sizeId)!;
  const light = sandboxComparison(size, 120, 1, 100, 10);
  const heavy = sandboxComparison(size, 500, 1, 100, 10);
  const rows = compareUsage(light.rows, heavy.rows).filter(row => names.includes(row.name));
  return { size, rows };
}

const sizes = [compare("2x4"), compare("2x8")];

const faq = [
  {
    question: "Is E2B cheaper than Canter for sandbox compute?",
    answer: "At published list rates, E2B compute for a 2 vCPU / 4 GiB sandbox at 500 awake hours is about $82.80 per month, compared with Canter's $6.94–$8.33 estimate. E2B configurations like these may also require E2B Pro, which starts at $150 per month before usage.",
  },
  {
    question: "When is E2B a better fit?",
    answer: "E2B offers a mature sandbox SDK and per-second billing granularity. If your workloads depend on E2B's template ecosystem or you already standardize on its SDK, those advantages can outweigh the price difference.",
  },
  {
    question: "When is Canter a better fit?",
    answer: "Canter is built for agents operating infrastructure under human approval. Sandboxes bill per unit of awake time with no required plan tier, can sleep and resume from saved environments, and share a control plane with VPS hosting and CI runners.",
  },
  {
    question: "Do these estimates include storage and transfer?",
    answer: "No. The tables compare listed compute usage only. Storage, transfer, model charges, plan fees, and taxes are separate and differ by provider.",
  },
];

const pageJsonLd = {
  "@context": "https://schema.org",
  "@type": "WebPage",
  name: "Canter vs E2B Sandbox Pricing",
  url: `${siteOrigin}/compare/e2b`,
  description: "Compare Canter and E2B Linux sandbox compute for 2 vCPU / 4 GiB and 2 vCPU / 8 GiB at 120 and 500 awake hours per month.",
  isPartOf: { "@type": "WebSite", name: "Canter", url: siteOrigin },
};

export default function CompareE2BPage() {
  return (
    <ComparisonPage
      landingPath="/compare/e2b"
      title="Canter vs E2B"
      description="Compare monthly compute costs for the same sandbox size and awake time."
      jsonLd={pageJsonLd}
    >
      <ComparisonSizes
        heading="Monthly sandbox cost"
        notes="Compute only, in USD before tax. Rates checked December 6, 2026. Plan fees, credits, storage, transfer and concurrency limits vary. The range reflects Canter’s two sandbox rates."
        options={sizes.map(({ size, rows }) => ({
          name: `${size.cpu} vCPUs · ${size.ram} GiB`,
          table: <DualCostTable
            label={`Estimated monthly compute for a ${size.cpu} vCPU, ${size.ram} GiB sandbox`}
            workload="sandboxes" size={size.id}
            rows={rows}
          />,
        }))}
      />
      <section className={styles.section} aria-labelledby="e2b-notes">
        <h2 id="e2b-notes">What changes the bill?</h2>
        <p className={styles.copy}>E2B Pro adds a $150 monthly subscription for comparable configurations. On Canter, compute pauses while your sandbox sleeps. Keeping files can still incur storage charges.</p>
        <div className={styles.ctaRow}>
          <a href="/sandboxes/cost/start" className={styles.primaryButton}>Try a test run</a>
          <Link href="/sandboxes/cost" className={styles.secondaryButton}>Full cost breakdown<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/compare/daytona" className={styles.secondaryButton}>Compare Daytona<WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

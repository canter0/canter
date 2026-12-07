import Link from "next/link";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable, priceLabel,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { sandboxComparison, sandboxSizes, type Estimate } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/e2b", "Canter vs E2B Sandbox Pricing — Canter", "Compare Canter and E2B Linux sandbox compute for 2 vCPU / 4 GiB and 2 vCPU / 8 GiB at 120 and 500 awake hours per month, including E2B Pro plan fees.");

const names = ["Canter", "E2B"];

function compare(sizeId: string) {
  const size = sandboxSizes.find(shape => shape.id === sizeId)!;
  const light = sandboxComparison(size, 120, 1, 100, 10);
  const heavy = sandboxComparison(size, 500, 1, 100, 10);
  const rows = names.flatMap(name => {
    const low = light.rows.find(row => row.name === name);
    const high = heavy.rows.find(row => row.name === name);
    return low && high ? [{ name, source: low.source ?? high.source, costs: [low, high] as [Estimate, Estimate] }] : [];
  });
  return { size, rows };
}

const sizes = [compare("2x4"), compare("2x8")];
const hero = sizes[0].rows[0];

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
      description={`Estimated monthly compute for a 2 vCPU · 4 GiB sandbox: ${priceLabel(hero.costs[0])} at 120 awake hours and ${priceLabel(hero.costs[1])} at 500 on Canter.`}
      jsonLd={pageJsonLd}
    >
      {sizes.map(({ size, rows }) => (
        <section key={size.id} className={styles.section} aria-labelledby={`compare-${size.id}`}>
          <h2 id={`compare-${size.id}`}>{size.cpu} vCPUs · {size.ram} GiB</h2>
          <DualCostTable
            label={`Estimated monthly compute for a ${size.cpu} vCPU, ${size.ram} GiB sandbox on Canter and E2B`}
            columns={["120 awake hours", "500 awake hours"]}
            rows={rows}
          />
        </section>
      ))}
      <section className={styles.section} aria-labelledby="e2b-notes">
        <h2 id="e2b-notes">Plan fees and trade-offs</h2>
        <p className={styles.copy}>
          Rates checked December 6, 2026, from each provider&apos;s public pricing page. E2B charges $150 per month for Pro plus usage for comparable
          configurations; plan fees, credits, session limits, and concurrency limits are not included in the compute estimates above.
        </p>
        <p className={styles.copy}>
          E2B can fit better when you want its SDK ecosystem and per-second billing granularity. Canter can fit better when an agent operates the
          infrastructure for you: sandboxes bill per awake unit with no required plan tier, sleep and wake from saved environments, and sit alongside VPS
          app hosting and managed CI runners under the same human-approval boundary.
        </p>
        <div className={styles.ctaRow}>
          <a href="/sandboxes/cost/start" className={styles.primaryButton}>Run one test job on your repo</a>
          <Link href="/sandboxes/cost" className={styles.secondaryButton}>Full cost breakdown<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/compare/daytona" className={styles.secondaryButton}>Compare Daytona<WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

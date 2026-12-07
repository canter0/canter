import Link from "next/link";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable, priceLabel,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { sandboxComparison, sandboxSizes, type Estimate } from "@/lib/infrastructure-pricing";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/compare/daytona", "Canter vs Daytona Sandbox Pricing — Canter", "Compare Canter and Daytona Linux sandbox compute for 2 vCPU / 4 GiB, 2 vCPU / 8 GiB, and 4 vCPU / 16 GiB at 120 and 500 awake hours per month.");

const names = ["Canter", "Daytona"];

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

const sizes = [compare("2x4"), compare("2x8"), compare("4x16")];
const hero = sizes[0].rows[0];

const faq = [
  {
    question: "Is Daytona cheaper than Canter for sandbox compute?",
    answer: "At published list rates, Daytona compute for a 2 vCPU / 4 GiB sandbox at 500 awake hours is about $82.80 per month, compared with Canter's $6.94–$8.33 estimate. The gap holds across the 2x8 and 4x16 sizes at both hour levels.",
  },
  {
    question: "When is Daytona a better fit?",
    answer: "Daytona is open source and can be self-hosted, which suits teams that want to run sandbox infrastructure on their own compute and operate it themselves.",
  },
  {
    question: "When is Canter a better fit?",
    answer: "Canter is built for agents operating infrastructure under human approval. Sandboxes bill per unit of awake time, can sleep and resume from saved environments, and share a control plane with VPS app hosting and managed CI runners.",
  },
  {
    question: "Do these estimates include storage and transfer?",
    answer: "No. The tables compare listed compute usage only. Storage, transfer, model charges, plan fees, and taxes are separate and differ by provider.",
  },
];

const pageJsonLd = {
  "@context": "https://schema.org",
  "@type": "WebPage",
  name: "Canter vs Daytona Sandbox Pricing",
  url: `${siteOrigin}/compare/daytona`,
  description: "Compare Canter and Daytona Linux sandbox compute for 2 vCPU / 4 GiB, 2 vCPU / 8 GiB, and 4 vCPU / 16 GiB at 120 and 500 awake hours per month.",
  isPartOf: { "@type": "WebSite", name: "Canter", url: siteOrigin },
};

export default function CompareDaytonaPage() {
  return (
    <ComparisonPage
      landingPath="/compare/daytona"
      title="Canter vs Daytona"
      description={`Estimated monthly compute for a 2 vCPU · 4 GiB sandbox: ${priceLabel(hero.costs[0])} at 120 awake hours and ${priceLabel(hero.costs[1])} at 500 on Canter.`}
      jsonLd={pageJsonLd}
    >
      {sizes.map(({ size, rows }) => (
        <section key={size.id} className={styles.section} aria-labelledby={`compare-${size.id}`}>
          <h2 id={`compare-${size.id}`}>{size.cpu} vCPUs · {size.ram} GiB</h2>
          <DualCostTable
            label={`Estimated monthly compute for a ${size.cpu} vCPU, ${size.ram} GiB sandbox on Canter and Daytona`}
            columns={["120 awake hours", "500 awake hours"]}
            rows={rows}
          />
        </section>
      ))}
      <section className={styles.section} aria-labelledby="daytona-notes">
        <h2 id="daytona-notes">Plan fees and trade-offs</h2>
        <p className={styles.copy}>
          Rates checked December 6, 2026, from each provider&apos;s public pricing page. Plan fees, credits, session limits, and concurrency limits are not
          included in the compute estimates above.
        </p>
        <p className={styles.copy}>
          Daytona can fit better when you want open-source, self-hosted sandbox infrastructure. Canter can fit better when an agent operates the
          infrastructure for you: sandboxes bill per awake unit, sleep and wake from saved environments, and sit alongside VPS app hosting and managed
          CI runners under the same human-approval boundary.
        </p>
        <div className={styles.ctaRow}>
          <a href="/sandboxes/cost/start" className={styles.primaryButton}>Run one test job on your repo</a>
          <Link href="/sandboxes/cost" className={styles.secondaryButton}>Full cost breakdown<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/compare/e2b" className={styles.secondaryButton}>Compare E2B<WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

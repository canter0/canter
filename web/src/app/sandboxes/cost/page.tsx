import Link from "next/link";
import { ComparisonSizes } from "@/components/comparison-sizes";
import {
  ComparisonFAQ, ComparisonPage, DualCostTable, compareUsage, priceLabel,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { entrySandboxSize, monthHours, sandboxComparison, sandboxHourly, sandboxSizes } from "@/lib/infrastructure-pricing";
import { infraEstimateHref } from "@/lib/pricing-estimate";
import { publicPageMetadata, siteOrigin } from "@/lib/seo";
import styles from "@/components/comparison.module.css";

export const metadata = publicPageMetadata("/sandboxes/cost", "AI Sandbox Pricing for 2 vCPUs and 4 GiB — Canter", "Compare 2 vCPU / 4 GiB Linux sandbox compute pricing across Canter, Daytona, E2B, Modal, Freestyle, and Railway. See how awake hours and plan fees affect your bill.");

const size = sandboxSizes[0];
const units = Math.max(size.cpu, size.ram);
const entryUnits = Math.max(entrySandboxSize.cpu, entrySandboxSize.ram);
const sandboxUnitMonth = {
  low: sandboxHourly(entrySandboxSize).low * monthHours / entryUnits,
  high: sandboxHourly(entrySandboxSize).high * monthHours / entryUnits,
};

const hero = sandboxComparison(size, 500, 1, 100, 10);
const light = sandboxComparison(size, 120, 1, 100, 10);
const canterRate = `${units} units × ${priceLabel(sandboxUnitMonth)} per ${monthHours} awake hours`;

const faq = [
  {
    question: "What counts as an awake hour?",
    answer: "A sandbox bills for compute only while it is awake. It can sleep when idle and wake later, resuming from a saved environment. Retained storage is billed separately from awake time.",
  },
  {
    question: "Does the estimate include storage or transfer?",
    answer: "No. The tables compare listed compute usage for the stated sizes and hours. Storage, transfer, model charges, and taxes are separate and differ by provider.",
  },
  {
    question: "Do provider plans add fees?",
    answer: "They can. Some providers charge a monthly plan fee on top of usage or gate configurations behind a paid tier. Plan fees, credits, session limits, and concurrency limits are listed separately from the compute estimates.",
  },
  {
    question: "How do I check the cost on my own workload?",
    answer: "Run one existing test job from a repository you own in a single sandbox. The agent shows the proposed size and estimated compute cost before you approve, and reports the exit code and elapsed time afterward.",
  },
];

const pageJsonLd = {
  "@context": "https://schema.org",
  "@type": "WebPage",
  name: "AI Sandbox Pricing for 2 vCPUs and 4 GiB — Canter",
  url: `${siteOrigin}/sandboxes/cost`,
  description: "Compare 2 vCPU / 4 GiB Linux sandbox compute pricing across Canter, Daytona, E2B, Modal, Freestyle, and Railway.",
  isPartOf: { "@type": "WebSite", name: "Canter", url: siteOrigin },
};

export default function SandboxCostPage() {
  return (
    <ComparisonPage
      landingPath="/sandboxes/cost"
      title="Sandbox costs"
      description={`A ${size.cpu} vCPU sandbox with ${size.ram} GiB of RAM costs ${priceLabel(hero.total)} on Canter for 500 awake hours.`}
      jsonLd={pageJsonLd}
    >
      <ComparisonSizes
        heading="Monthly compute"
        notes={`USD before tax, checked December 6, 2026. Canter uses ${canterRate}. The lower rate applies where enabled. Storage, transfer and plan fees are separate.`}
        options={[{
          name: "2 vCPUs · 4 GiB",
          table: <DualCostTable label="Monthly compute for a 2 vCPU, 4 GiB sandbox"
            workload="sandboxes" size={size.id} rows={compareUsage(light.rows, hero.rows)} />,
        }]}
      />
      {hero.planNotes.map(note => <p key={note} className={styles.note}>{note}</p>)}
      <section className={styles.section} aria-labelledby="cost-start">
        <h2 id="cost-start">Try your own test</h2>
        <p className={styles.copy}>Choose a repository, revision and test command in Chat. Review the sandbox size and estimated cost before you approve the run.</p>
        <div className={styles.ctaRow}>
          <a href="/sandboxes/cost/start" className={styles.primaryButton}>Try a test run</a>
          <Link href={infraEstimateHref("sandboxes", size.id, hero.hours * 60)} className={styles.secondaryButton}>Estimate cost <WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/sandboxes/computers" className={styles.secondaryButton}>Explore sandboxes <WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

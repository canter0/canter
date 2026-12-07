import Link from "next/link";
import {
  ComparisonFAQ, ComparisonPage, ProviderTable, priceLabel,
} from "@/components/comparison-page";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { entrySandboxSize, monthHours, sandboxComparison, sandboxHourly, sandboxSizes } from "@/lib/infrastructure-pricing";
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
      title="What does it cost to run a 2 vCPU sandbox?"
      description={`At ${size.cpu} vCPUs, ${size.ram} GiB of RAM and 500 awake hours, the Canter estimate is ${priceLabel(hero.total)} in compute usage. The rate depends on the resource class.`}
      jsonLd={pageJsonLd}
    >
      <section className={styles.section} aria-labelledby="cost-500">
        <h2 id="cost-500">500 awake hours per month</h2>
        <ProviderTable label="Estimated monthly compute for a 2 vCPU, 4 GiB sandbox awake 500 hours" rows={hero.rows} costHeading="Compute for 500 awake hours" />
        <p className={styles.note}>Canter rate used: {canterRate}. The upper end is the default; the lower rate applies only where the lower sandbox tariff is enabled. Provider names link to their public pricing pages.</p>
        {hero.planNotes.map(note => <p key={note} className={styles.note}>{note}</p>)}
        <p className={styles.note}>
          Rates checked December 6, 2026. Provider plans can add fees, credits, session or concurrency limits. This table compares listed compute usage for these
          sizes and hours; storage and transfer differ by provider. Throughput, setup time, and sandbox behavior depend on your workload. USD estimates before tax.
        </p>
      </section>
      <section className={styles.section} aria-labelledby="cost-120">
        <h2 id="cost-120">120 awake hours per month</h2>
        <p className={styles.copy}>
          How many hours are you paying for? If a sandbox stays awake while it waits for a model or a test, that time bills too. At ten minutes per hour over
          30 days, awake time is about 120 hours.
        </p>
        <div className={styles.tableGroup}>
          <ProviderTable label="Estimated monthly compute for a 2 vCPU, 4 GiB sandbox awake 120 hours" rows={light.rows} costHeading="Compute for 120 awake hours" />
        </div>
        <p className={styles.note}>Same providers, sizes, and rate date as the 500-hour table. Check stop/wake behavior and retained storage separately.</p>
      </section>
      <section className={styles.section} aria-labelledby="cost-start">
        <h2 id="cost-start">Check it on your own workload</h2>
        <p className={styles.copy}>
          Run one existing test from a repository you own in a single Canter sandbox. The agent asks for the repo, Git revision, and test command, shows the
          proposed size and estimated compute cost before you approve, and reports the exit code and elapsed time afterward.
        </p>
        <div className={styles.ctaRow}>
          <a href="/sandboxes/cost/start" className={styles.primaryButton}>Run one test job on your repo</a>
          <Link href="/pricing/infra" className={styles.secondaryButton}>Estimate your workload<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/sandboxes/computers" className={styles.secondaryButton}>Sandbox quickstart<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/compare/e2b" className={styles.secondaryButton}>Compare E2B<WorkspaceIcon name="external" width={16} height={16} /></Link>
          <Link href="/compare/daytona" className={styles.secondaryButton}>Compare Daytona<WorkspaceIcon name="external" width={16} height={16} /></Link>
        </div>
      </section>
      <ComparisonFAQ questions={faq} />
    </ComparisonPage>
  );
}

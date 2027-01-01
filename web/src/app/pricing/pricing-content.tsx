import Link from "next/link";
import { WorkspaceIcon } from "@/components/workspace-icon";
import controls from "@/components/price-controls.module.css";
import styles from "./pricing.module.css";

export function PricingHeading({ infra = false }: { infra?: boolean }) {
  return (
    <div className={styles.heading}>
      <h1>{infra ? "Infrastructure" : "Pricing"}</h1>
      <nav className={controls.tabs} aria-label="Pricing pages">
        <Link aria-current={!infra ? "page" : undefined} href="/pricing">Plans</Link>
        <Link aria-current={infra ? "page" : undefined} href="/pricing/infra">Infrastructure</Link>
      </nav>
    </div>
  );
}

export function PricingQuestions({ infra = false }: { infra?: boolean }) {
  return (
    <details className={styles.questions}>
      <summary>Billing questions <WorkspaceIcon name="down" width={18} height={18} /></summary>
      <div className={styles.answers}>
        {infra ? <>
          <h3>What does the estimate cover?</h3>
          <p>The calculator estimates VPS time until deletion, time awake across all sandboxes or paid CI runtime for the size you choose. Longer CI jobs require paid execution in CI settings. Plan credits, storage, transfer, and tax are separate.</p>
          <h3>What do object storage requests cost?</h3>
          <p>Object storage charges for data stored. Reads, writes, and direct object downloads are included.</p>
          <Link className={styles.textLink} href="/#compare-costs">Compare infrastructure costs <WorkspaceIcon name="external" width={16} height={16} /></Link>
        </> : <>
          <h3>When do I add a payment method?</h3>
          <p>Every organization starts on pay as you go. The owner adds a card through Stripe before deploying paid resources or subscribing to Pro.</p>
          <h3>Is pay as you go free?</h3>
          <p>There is no monthly subscription fee. You pay for the resources your apps use or reserve.</p>
          <h3>Is my coding agent included?</h3>
          <p>Bring your own coding agent. Your agent or model provider bills you separately from Canter hosting.</p>
        </>}
      </div>
    </details>
  );
}

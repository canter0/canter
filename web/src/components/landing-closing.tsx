import Link from "next/link";
import { AgentList } from "./agent-list";
import { CLIInstallCommand } from "./cli-install-command";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./landing-closing.module.css";

export function LandingGetStarted() {
  return (
    <section className={styles.section} id="get-started" aria-labelledby="get-started-title">
      <div className={styles.content}>
        <div>
          <h2 id="get-started-title">Bring your agent.</h2>
          <Link className={styles.account} href="/create-account">Create an account <WorkspaceIcon name="external" width={18} height={18} /></Link>
        </div>
        <div className={styles.install}>
          <p>Install the Canter CLI</p>
          <CLIInstallCommand />
          <Link href="/docs/get-started/authentication">Connect your agent <WorkspaceIcon name="external" width={15} height={15} /></Link>
        </div>
      </div>
      <AgentList />
    </section>
  );
}

export function LandingFooter() {
  return (
    <footer className={styles.footer}>
      <div className={styles.footerInner}>
        <Link className={`wordmark ${styles.wordmark}`} href="/" aria-label="Canter home">canter</Link>
        <nav aria-label="Product">
          <h2>Product</h2>
          <Link href="/vps">VPS</Link>
          <Link href="/sandboxes/computers">Sandboxes</Link>
          <Link href="/ci">CI</Link>
          <Link href="/pricing">Pricing</Link>
        </nav>
        <nav aria-label="Resources">
          <h2>Resources</h2>
          <Link href="/docs">Docs</Link>
          <Link href="/pricing/infra">Infrastructure pricing</Link>
          <Link href="/sandboxes/cost">Sandbox cost</Link>
          <Link href="/llms.txt">llms.txt</Link>
        </nav>
        <nav aria-label="Compare">
          <h2>Compare</h2>
          <Link href="/compare/e2b">E2B</Link>
          <Link href="/compare/daytona">Daytona</Link>
          <Link href="/compare/github-actions-runners">CI runners</Link>
        </nav>
        <nav aria-label="Social">
          <h2>Social</h2>
          <a href="https://cal.com/y9090">Book a call</a>
          <a href="https://discord.gg/JdnuhEEe7G">Discord</a>
          <a href="https://x.com/canterdev">X</a>
        </nav>
        <nav aria-label="Legal">
          <h2>Legal</h2>
          <a href="/terms">Terms of Service</a>
          <a href="/privacy">Privacy Policy</a>
        </nav>
      </div>
    </footer>
  );
}

import Link from "next/link";
import { SettingsShell } from "@/components/settings-shell";
import { SignInAccounts, RepositoryAccess, AppAccountConnections } from "@/components/connected-accounts";
import { appsPageHref } from "@/lib/wren-apps";
import styles from "@/components/settings.module.css";

export default async function ConnectionsPage({ searchParams }: { searchParams: Promise<{ from?: string }> }) {
  const fromChat = (await searchParams).from === "github";
  const repositories = <section id="repositories" className={styles.section}>
    <h2>Repository access</h2>
    <div className={styles.card}><RepositoryAccess /></div>
  </section>;
  return <SettingsShell active="Connections" title="Connections" description="Only you can use these connections. Teammates link their own accounts.">
    {fromChat && repositories}
    <section className={styles.section}>
      <h2>Sign-in</h2>
      <div className={styles.card}><SignInAccounts /></div>
    </section>
    {!fromChat && repositories}
    <section className={styles.section}>
      <h2>Linear accounts</h2>
      <p className="text-sm text-[var(--muted)]">Canter only reads Linear when you make a request.</p>
      <div className={styles.card}><AppAccountConnections /></div>
    </section>
    <p className="text-sm text-[var(--muted)]"><Link className="rule-link" href={appsPageHref()}>Manage apps in Customize</Link> — pick which chat or room can use each connection.</p>
  </SettingsShell>;
}

import Link from "next/link";
import type { ReactNode } from "react";
import { LoginShowcase } from "./login-showcase";
import styles from "./login-shell.module.css";

export function LoginShell({ create = false, title, description, children }: { create?: boolean; title?: string; description?: string; children: ReactNode }) {
  return (
    <main className={styles.shell}>
      <header><Link href="/" aria-label="Canter home" className="wordmark">canter</Link></header>
      <section className={styles.form} aria-labelledby="auth-title">
        <h1 id="auth-title">{title ?? (create ? "Create your Canter account" : "Sign in to Canter")}</h1>
        {description && <p className={styles.description}>{description}</p>}
        {children}
      </section>
      <footer><Link href="/terms">Terms of use</Link><Link href="/privacy">Privacy</Link></footer>
      <div className={styles.art}><LoginShowcase /></div>
    </main>
  );
}

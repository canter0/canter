import Link from "next/link";
import type { ReactNode } from "react";
import { LoginShowcase } from "./login-showcase";
import styles from "./login-shell.module.css";

export function LoginShell({ create = false, title, description, children }: { create?: boolean; title?: string; description?: string; children: ReactNode }) {
  return (
    <main className={`dashboard-theme ${styles.shell}`}>
      <header><Link href="/" aria-label="Canter home" className="wordmark">canter</Link></header>
      <div className={styles.form}>
        <h1>{title ?? (create ? "Create your account" : "Welcome back")}</h1>
        {description && <p className={styles.description}>{description}</p>}
        {children}
      </div>
      <div className={styles.art}><LoginShowcase /></div>
    </main>
  );
}

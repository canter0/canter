"use client";

import Link from "next/link";
import { type ReactNode } from "react";
import { AppShell } from "./app-shell";
import { WorkspaceIcon } from "./workspace-icon";
import { settingsIcon, SettingsNavigation } from "./settings-navigation";
import { WorkspaceGlass } from "./workspace-glass";
import { MorphLabel } from "./conversation-motion";
import styles from "./settings.module.css";

export function SettingsShell({ active, title, description, titleAction, children, pageTitle }: { active: string; title: string; pageTitle?: string; description?: string; titleAction?: ReactNode; children: ReactNode }) {
  return <AppShell active="Account" pageTitle={pageTitle ?? `${title} settings`} settingsNavigation={<SettingsNavigation active={active} />}>
    <div className={styles.page} data-settings-page={active}>
      <header className={styles.heading} data-motion="reveal">
        {title === "API keys" ? <Link href="/app/account/api" aria-label="Back to API" className={styles.headingMark} data-glass-host>
          <WorkspaceGlass /><WorkspaceIcon name="right" className={styles.backIcon} />
        </Link> : <span className={styles.headingMark} data-glass-host aria-hidden="true">
          <WorkspaceGlass surface="selection" /><WorkspaceIcon name={settingsIcon(active)} width="23" height="23" />
        </span>}
        <div className={styles.headingLine}>
          <h1><MorphLabel text={title} /></h1>
          {description && <p>{description}</p>}
        </div>
        {titleAction}
      </header>
      {children}
    </div>
  </AppShell>;
}

export function SettingRow({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return <div className={styles.row}><div className={styles.rowLabel}><h3>{title}</h3>{description ? <p>{description}</p> : null}</div><div className={styles.rowValue}>{children}</div></div>;
}

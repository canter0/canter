"use client";

import type { ReactNode } from "react";
import { WorkspaceIcon, type WorkspaceIconName } from "./workspace-icon";
import styles from "./review-prompt.module.css";

export type InlineReview = {
  onDetails: () => void;
  onCollapse: () => void;
  toggleId: string;
  detailsOpen: boolean;
};

type ReviewAction = { label: string; run: () => void; pendingLabel: string };

export function ReviewPrompt({ inline, target, icon, title = "What will happen", pending, action, error, children, status }: {
  inline: InlineReview;
  target: string;
  icon: WorkspaceIconName;
  title?: string;
  pending?: boolean;
  action?: ReviewAction;
  error?: string;
  children?: ReactNode;
  status?: string;
}) {
  if (status && !error) return <button id={inline.toggleId} className={styles.folded} type="button" onClick={inline.onDetails} aria-haspopup="dialog">
    <WorkspaceIcon name={icon} width="16" height="16" />
    <span role="status">{target} · {status}</span>
    <WorkspaceIcon name="chevron" width="14" height="14" />
  </button>;

  return <section className={styles.prompt} aria-label={`${target} review`}>
    <button id={inline.toggleId} type="button" className={styles.heading} aria-expanded="true" disabled={pending} onClick={inline.onCollapse}>
      <WorkspaceIcon name={icon} width="17" height="17" />
      <strong>{title}</strong>
      <span title={target}>{target}</span>
      <WorkspaceIcon name="down" width="14" height="14" />
    </button>
    <div className={styles.body}>{children}</div>
    {error && <p role="alert" className={styles.error}>{error}</p>}
    <div className={styles.actions}>
      {action && <button type="button" className={styles.action} disabled={pending || inline.detailsOpen} onClick={action.run}>
        {pending ? action.pendingLabel : action.label}
      </button>}
      <button type="button" className={styles.details} aria-haspopup="dialog" disabled={pending} onClick={inline.onDetails}>
        Details <WorkspaceIcon name="external" width="14" height="14" />
      </button>
    </div>
  </section>;
}

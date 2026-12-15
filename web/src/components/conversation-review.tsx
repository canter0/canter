"use client";

import { useId, useState } from "react";
import type { ReviewSurface } from "@/lib/operator-surface-events";
import { ChangeReview } from "./change-review";
import { InitialDeploymentReview } from "./initial-deployment-review";
import { VPSReview } from "./vps-review";
import { EmbeddedAppSurface } from "./embedded-app-surface";
import { MotionHeight } from "./motion-height";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./review-prompt.module.css";

const labels = { change: "Review change", deployment: "Review deployment", vps: "Review VPS" };
const icons = { change: "pipeline", deployment: "apps", vps: "cloudServer" } as const;

export function ConversationReview({ surface, workspaceId, latest, detailsOpen, onDetails }: {
  surface: ReviewSurface;
  workspaceId: string;
  latest: boolean;
  detailsOpen: boolean;
  onDetails: () => void;
}) {
  // History remains cheap to replay. Only load the active proposal and ones
  // the user has explicitly expanded, especially for live VPS status.
  const [expanded, setExpanded] = useState<boolean>();
  const open = expanded ?? latest;
  const toggleId = useId();
  function toggle() {
    setExpanded(!open);
    // Switching between the small and expanded controls replaces the button.
    requestAnimationFrame(() => document.getElementById(toggleId)?.focus({ preventScroll: true }));
  }
  const inline = { onDetails, detailsOpen, toggleId, onCollapse: toggle };
  return <MotionHeight className={styles.slot}>
    {open ? <EmbeddedAppSurface workspaceId={workspaceId}>
      {surface.kind === "change" ? <ChangeReview id={surface.id} system={surface.system} inline={inline} />
        : surface.kind === "deployment" ? <InitialDeploymentReview id={surface.id} inline={inline} />
        : <VPSReview id={surface.id} workspaceId={workspaceId} inline={inline} />}
    </EmbeddedAppSurface> : <button id={toggleId} type="button" className={styles.folded} aria-expanded={false} onClick={toggle}>
      <WorkspaceIcon name={icons[surface.kind]} width="16" height="16" />
      <span>{labels[surface.kind]}{surface.system ? ` · ${surface.system}` : ""}</span>
      <WorkspaceIcon name="down" width="14" height="14" />
    </button>}
  </MotionHeight>;
}

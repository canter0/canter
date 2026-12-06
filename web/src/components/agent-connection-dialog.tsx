"use client";

import { useRef } from "react";
import { type Authority } from "@/lib/canter-api";
import { StandbyOnboardingFlow, type StandbyFlowControl } from "./standby-onboarding";
import { WorkspaceIcon } from "./workspace-icon";
import { useDialog } from "./use-dialog";
import styles from "./agent-connection-dialog.module.css";

export function AgentConnectionDialog({ workspaceId, defaultAuthority, onClose, onConnected }: { workspaceId: string; defaultAuthority: Authority; onClose: () => void; onConnected: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const control = useRef<StandbyFlowControl>({});
  const dismiss = useDialog(dialog);
  const close = () => control.current.close?.();

  return <dialog ref={dialog} className={styles.dialog} aria-labelledby="connect-agent-title" onCancel={event => { event.preventDefault(); close(); }}>
    <button className={styles.close} aria-label="Close agent connection" onClick={() => close()}><WorkspaceIcon name="close" width="17" height="17" /></button>
    <StandbyOnboardingFlow
      workspaceId={workspaceId}
      onDone={() => { onConnected(); dismiss(onClose); }}
      onCancel={() => dismiss(onClose)}
      controlRef={control}
    />
  </dialog>;
}

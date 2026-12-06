"use client";

import { useRef } from "react";
import { type Authority } from "@/lib/canter-api";
import { reauthReturnPath } from "@/lib/agent-pairing";
import { AgentPairingFlow, type PairingFlowControl } from "./agent-pairing-flow";
import { WorkspaceIcon } from "./workspace-icon";
import { useDialog } from "./use-dialog";
import styles from "./agent-connection-dialog.module.css";

export function AgentConnectionDialog({ workspaceId, defaultAuthority, onClose, onConnected }: { workspaceId: string; defaultAuthority: Authority; onClose: () => void; onConnected: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const control = useRef<PairingFlowControl>({});
  const dismiss = useDialog(dialog);
  const close = () => control.current.close?.();

  return <dialog ref={dialog} className={styles.dialog} aria-labelledby="connect-agent-title" onCancel={event => { event.preventDefault(); close(); }}>
    <button className={styles.close} aria-label="Close agent connection" onClick={() => close()}><WorkspaceIcon name="close" width="17" height="17" /></button>
    <AgentPairingFlow
      workspaceId={workspaceId}
      defaultAuthority={defaultAuthority}
      resumePath={typeof window === "undefined" ? "/app/agents?connectAgent=1" : reauthReturnPath(window.location.pathname, window.location.search)}
      onConnected={onConnected}
      onClose={() => dismiss(onClose)}
      controlRef={control}
    />
  </dialog>;
}

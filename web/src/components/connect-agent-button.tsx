"use client";

import type { ReactNode } from "react";
import { useWorkspace } from "./workspace-context";

export function ConnectAgentButton({ children, className }: { children: ReactNode; className?: string }) {
  const { connectAgent, data } = useWorkspace();
  const owner = data?.workspace.role === "owner";
  return (
    <button type="button" className={className} aria-label="Connect your agent"
      title={owner ? "Connect your agent" : "Only organization owners can connect agents"}
      disabled={!owner} onClick={connectAgent}>
      {children}
    </button>
  );
}

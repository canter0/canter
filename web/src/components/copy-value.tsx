"use client";

import { useState, useEffect } from "react";
import { WorkspaceIcon } from "./workspace-icon";
import { MorphLabel } from "./conversation-motion";
import styles from "./settings.module.css";

export function CopyValue({ value, label }: { value?: string; label: string }) {
  const [status, setStatus] = useState("");
  useEffect(() => {
    if (!status) return;
    const timeout = setTimeout(() => setStatus(""), 2400);
    return () => clearTimeout(timeout);
  }, [status]);
  return <div className={styles.copyValue}><code>{value ?? "—"}</code>{value ? <button type="button" className={styles.copyButton} aria-label={`Copy ${label}`} title={`Copy ${label}`} onClick={async () => {
    try { await navigator.clipboard.writeText(value); setStatus(`${label} copied`); }
    catch { setStatus("Couldn’t copy. Select and copy the value above."); }
  }}><WorkspaceIcon name={status.endsWith("copied") ? "check" : "copy"} width="15" height="15" /></button> : null}<span data-copied={status.endsWith("copied")} className={styles.copyStatus} role="status">{status ? <MorphLabel text={status} /> : null}</span></div>;
}

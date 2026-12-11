"use client";

import { useEffect, useRef, useState } from "react";
import styles from "@/app/home.module.css";

const installCommand = "curl -fsSL https://canter.dev/install | sh";

export function CLIInstallCommand({ className }: { className?: string }) {
  const [status, setStatus] = useState<"idle" | "copied" | "manual">("idle");
  const commandRef = useRef<HTMLTextAreaElement>(null);
  const resetTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => () => {
    if (resetTimer.current) clearTimeout(resetTimer.current);
  }, []);

  async function copyCommand() {
    if (resetTimer.current) clearTimeout(resetTimer.current);
    try {
      await navigator.clipboard.writeText(installCommand);
      setStatus("copied");
      resetTimer.current = setTimeout(() => setStatus("idle"), 3500);
    } catch {
      commandRef.current?.focus();
      commandRef.current?.select();
      setStatus("manual");
    }
  }

  return (
    <div className={className ? `${styles.onboarding} ${className}` : styles.onboarding} data-motion="fade" data-motion-delay="200">
      <div className={styles.promptField}>
        <textarea ref={commandRef} className={styles.prompt} readOnly rows={1} value={installCommand} spellCheck={false} aria-label="Canter CLI install command" />
        <button type="button" className={styles.copyButton} aria-label="Copy CLI install command" title="Copy CLI install command" onClick={copyCommand}>
          <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            {status === "copied" ? <path d="m5 12 4 4L19 6" /> : <><rect x="8" y="8" width="12" height="13" rx="2" /><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3" /></>}
          </svg>
        </button>
      </div>
      <span className={status === "manual" ? styles.copyStatus : "sr-only"} role="status">
        {status === "copied" ? "Command copied" : status === "manual" ? "Command selected. Press Ctrl+C or Command+C to copy." : ""}
      </span>
    </div>
  );
}

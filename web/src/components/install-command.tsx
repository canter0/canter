"use client";

import { useEffect, useRef, useState } from "react";
import { MorphLabel } from "./conversation-motion";
import styles from "@/app/home.module.css";

// The landing call-to-action is the install command itself: one line in a
// terminal installs the CLI, and `canter agent setup` takes it from there.
export function InstallCommand({ className }: { className?: string }) {
  const [origin, setOrigin] = useState("https://canter.dev");
  const [status, setStatus] = useState<"idle" | "copied" | "manual">("idle");
  const commandRef = useRef<HTMLInputElement>(null);
  const resetTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    if (window.location.hostname !== "canter.dev") setOrigin(window.location.origin);
    return () => {
      if (resetTimer.current) clearTimeout(resetTimer.current);
    };
  }, []);

  const command = `curl -fsSL ${origin}/install | sh`;

  async function copyCommand() {
    if (resetTimer.current) clearTimeout(resetTimer.current);
    try {
      await navigator.clipboard.writeText(command);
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
        <input ref={commandRef} className={styles.prompt} readOnly value={command} spellCheck={false} aria-label="Command to install the Canter CLI" />
      </div>
      <button type="button" className={styles.copyButton} onClick={copyCommand}>
        <MorphLabel text={status === "copied" ? "Copied — paste in your terminal" : status === "manual" ? "Command selected. Press ⌘C or Ctrl+C" : "Copy the install command"} />
        <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          {status === "copied" ? <path d="m5 12 4 4L19 6" /> : <><rect x="8" y="8" width="12" height="13" rx="2" /><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3" /></>}
        </svg>
      </button>
    </div>
  );
}

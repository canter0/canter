"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { canterFetch, CanterAPIError, type StandbyAgent } from "@/lib/canter-api";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./agent-connection-dialog.module.css";
import local from "./standby-onboarding.module.css";

type StandbyCreateResult = { agent: StandbyAgent; setupCode: string; expiresAt: string };

type ProviderChoice = "claude" | "devin" | "codex";

const setupStatuses: Record<string, string> = {
  pending_cli: "Waiting for you to run the command…",
  provisioning: "Booting your 1 GiB sandbox…",
  installing: "Pre-installing Claude Code…",
  awaiting_login: "Finish signing in inside your terminal, then exit to freeze…",
  verifying: "Verifying sign-in…",
  freezing: "Freezing sandbox ($0 while asleep)…",
  waking: "Waking your sandbox…",
};

function isLoopbackHost(hostname: string): boolean {
  return hostname === "localhost" || hostname.endsWith(".localhost") || hostname === "127.0.0.1" || hostname === "::1";
}

function CopyCommand({ label, hint, command }: { label: string; hint?: string; command: string }) {
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(command);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch { /* The command stays visible for manual selection. */ }
  }
  return <div>
    <div className={local.commandLabel}><span>{label}</span>{hint ? <code>{hint}</code> : null}</div>
    <div className={local.commandRow}>
      <code aria-label={label}>{command}</code>
      <button type="button" className={local.copyButton} aria-label={`Copy ${label}`} onClick={() => void copy()}>
        <WorkspaceIcon name={copied ? "check" : "copy"} width="14" height="14" />
      </button>
    </div>
  </div>;
}

/**
 * Standby CLI onboarding: pick an agent, copy two terminal commands, watch a
 * truthful status line while the sandbox provisions and the CLI installs. The
 * one-time setup code only ever lives in this component's memory and the
 * copied command — it is never persisted or re-displayed after a reload.
 * Shared by /onboarding/agent (embedded) and the workspace agent dialog.
 */
export type StandbyFlowControl = { close?: () => void };

export function StandbyOnboardingFlow({ workspaceId, provider: fixedProvider, embedded = false, onDone, onCancel, controlRef }: {
  workspaceId?: string;
  provider?: ProviderChoice | null;
  embedded?: boolean;
  onDone?: () => void;
  onCancel?: () => void;
  controlRef?: React.MutableRefObject<StandbyFlowControl>;
}) {
  const [provider, setProvider] = useState<ProviderChoice | null>(fixedProvider ?? null);
  const [agent, setAgent] = useState<StandbyAgent | null>(null);
  const [setupCode, setSetupCode] = useState("");
  const [codeExpiresAt, setCodeExpiresAt] = useState("");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const createAttempt = useRef(0);

  // Mint the one-time setup code exactly once per selection. A replaced code
  // simply supersedes the agent row the status poller is following.
  const startSetup = useCallback(async () => {
    const attempt = ++createAttempt.current;
    setPending(true); setError("");
    setAgent(null); setSetupCode(""); setCodeExpiresAt("");
    try {
      const result = await canterFetch<StandbyCreateResult>(`/workspaces/${encodeURIComponent(workspaceId!)}/standby-agents`, {
        method: "POST",
        body: JSON.stringify({ provider: "claude" }),
      });
      if (attempt !== createAttempt.current) return;
      setAgent(result.agent);
      setSetupCode(result.setupCode);
      setCodeExpiresAt(result.expiresAt);
    } catch (cause) {
      if (attempt === createAttempt.current) setError(cause instanceof Error ? cause.message : "Couldn’t create the setup. Try again.");
    } finally {
      if (attempt === createAttempt.current) setPending(false);
    }
  }, [workspaceId]);

  useEffect(() => {
    if (provider === "claude" && workspaceId && !agent && !pending && !setupCode && !error) {
      void startSetup();
    }
  }, [provider, workspaceId, agent, pending, setupCode, error, startSetup]);

  // Live status line: poll the agent row until a terminal state. Reads are
  // owner-scoped and carry no secrets.
  useEffect(() => {
    if (!agent?.id || !workspaceId || agent.status === "frozen" || agent.status === "failed") return;
    const controller = new AbortController();
    let running = false;
    async function poll() {
      if (running || controller.signal.aborted) return;
      running = true;
      try {
        const next = await canterFetch<{ agent: StandbyAgent }>(`/workspaces/${encodeURIComponent(workspaceId!)}/standby-agents/${encodeURIComponent(agent!.id)}`, { signal: controller.signal });
        if (!controller.signal.aborted) setAgent(current => current ? { ...current, ...next.agent } : current);
      } catch (cause) {
        if (!controller.signal.aborted && cause instanceof CanterAPIError && cause.status === 404) setAgent(current => current ? { ...current, status: "failed", statusDetail: "This setup was replaced or removed." } : current);
      } finally { running = false; }
    }
    const interval = window.setInterval(() => void poll(), 2000);
    void poll();
    return () => { controller.abort(); window.clearInterval(interval); };
  }, [agent?.id, agent?.status, workspaceId]);

  async function cancelSetup() {
    if (!agent) { setProvider(null); onCancel?.(); return; }
    try {
      await canterFetch(`/workspaces/${encodeURIComponent(workspaceId!)}/standby-agents/${encodeURIComponent(agent.id)}`, { method: "DELETE" });
    } catch { /* Discarding is best-effort; the sandbox lease still bounds cost. */ }
    setAgent(null); setSetupCode(""); setProvider(null);
    onCancel?.();
  }

  // Dialog hosts route their own close affordances through the same path so
  // an in-flight setup is discarded rather than left dangling.
  useEffect(() => {
    if (!controlRef) return;
    controlRef.current.close = () => { void cancelSetup(); };
    return () => { if (controlRef.current.close) controlRef.current.close = undefined; };
  });

  const loopback = typeof window !== "undefined" && isLoopbackHost(window.location.hostname);
  const origin = typeof window === "undefined" ? "" : window.location.origin;
  const installCommand = `curl -fsSL ${origin}/install | sh`;
  const setupCommand = `canter agent setup claude --code ${setupCode}` + (loopback ? ` --api-url ${origin}/api/canter` : "");

  if (!provider) {
    return <>
      {!embedded ? <h2 id="connect-agent-title">Connect your agent</h2> : null}
      <p>Pick how you want to work. Claude Code runs in a private 1 GiB sandbox — sign in once, Canter freezes it to $0 idle and wakes it on demand.</p>
      <div className={styles.providerList}>
        <button type="button" className={styles.providerRow} onClick={() => setProvider("claude")}>
          <span><strong>Claude Code</strong><small>Runs in a private 1 GiB sandbox. Sign in once in your terminal, then Canter freezes it ($0 idle) and wakes it on demand.</small></span>
          <span className={local.badge}>Free · 1 GiB</span>
        </button>
        <button type="button" className={styles.providerRow} disabled>
          <span><strong>Devin</strong><small>Cloud trigger via Devin API — coming next.</small></span>
        </button>
        <button type="button" className={styles.providerRow} disabled>
          <span><strong>Codex</strong><small>Local standby or BYO API key (OpenAI restricts hosted ChatGPT login).</small></span>
        </button>
        <Link href="/app" className={styles.providerRow}>
          <span><strong>Canter chat</strong><small>Start directly in Canter without an external CLI.</small></span>
          <WorkspaceIcon name="right" width="14" height="14" />
        </Link>
      </div>
      {onCancel ? <button type="button" className={styles.dismiss} onClick={onCancel}>Not now</button> : null}
    </>;
  }

  const frozen = agent?.status === "frozen";
  const failed = agent?.status === "failed" || !!error;
  const statusText = agent ? (setupStatuses[agent.status] ?? (agent.status === "frozen" ? "Claude Code is frozen and ready." : agent.statusDetail || "Working…")) : "";

  return <>
    {!embedded ? <h2 id="connect-agent-title">Install Claude Code</h2> : null}
    <p>Run these two commands in your terminal. The sandbox only starts after the CLI exchanges the code — nothing provisions until then.</p>
    <div className={local.commandGroup}>
      <CopyCommand label="1 · Install the Canter CLI" command={installCommand} />
      <CopyCommand label="2 · Sign in &amp; freeze" hint={codeExpiresAt ? "one-time code" : undefined} command={setupCommand} />
    </div>
    {agent ? <div className={local.statusBar} data-live={!frozen && !failed} data-done={frozen} data-failed={failed} role="status">
      <span className={local.statusDot} />
      <span>{failed ? (agent.statusDetail || "Setup failed.") : statusText}</span>
    </div> : <div className={local.statusBar} data-live="true" role="status"><span className={local.statusDot} /><span>{pending ? "Creating your setup code…" : "Waiting to start…"}</span></div>}
    {error ? <p className={styles.error} role="alert">{error}</p> : null}
    <div className={local.actionRow}>
      {frozen ? <Link href="/app" className={styles.primary} onClick={onDone}>Continue to Canter</Link> : null}
      {failed ? <button type="button" className={styles.primary} disabled={pending} onClick={() => { setError(""); void startSetup(); }}>Try again</button> : null}
      {!frozen ? <button type="button" className={styles.dismiss} disabled={pending} onClick={() => void cancelSetup()}>Cancel</button> : null}
      {agent && !frozen && !failed ? <button type="button" className={styles.dismiss} disabled={pending} onClick={() => { void startSetup(); }}>New code</button> : null}
    </div>
  </>;
}

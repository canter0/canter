"use client";

import { useEffect, useRef, useState } from "react";
import { canterFetch, CanterAPIError, type Authority } from "@/lib/canter-api";
import {
  providerLabel,
  providerSessionNoun,
  terminalPairingStatus,
  readStoredPairingId,
  writeStoredPairingId,
  clearStoredPairingId,
  reauthHref,
  type AgentProvider,
} from "@/lib/agent-pairing";
import { AgentPermissions } from "./agent-permissions";
import { WorkspaceIcon } from "./workspace-icon";
import { MorphLabel } from "./conversation-motion";
import styles from "./agent-connection-dialog.module.css";

export type Pairing = {
  id: string;
  token?: string;
  status: "waiting" | "ready" | "approved" | "connected" | "expired" | "cancelled" | "disconnected";
  name?: string;
  harness?: string;
  expiresAt: string;
};

const providerChoices: Array<{ id: AgentProvider; label: string; hint: string }> = [
  { id: "devin", label: "Devin", hint: "Use your current Devin conversation" },
  { id: "codex", label: "Codex", hint: "Use your current Codex session" },
  { id: "claude", label: "Claude Code", hint: "Use your current Claude Code session" },
];

/**
 * The shared agent pairing state machine: create an invitation, hand the
 * one-time prompt to the agent, poll for claim/approval, and approve with
 * remembered or scoped permissions. Used inside the workspace dialog and
 * inline on the first-run onboarding page. The one-time token only lives in
 * memory and the copied prompt; the pairing id is persisted so a reload or an
 * identity-confirmation round trip resumes the same attempt instead of
 * silently abandoning it.
 */
export type PairingFlowControl = { close?: () => void };

export function AgentPairingFlow({ workspaceId, defaultAuthority, provider: fixedProvider, resumePath, onConnected, onClose, embedded = false, controlRef }: {
  workspaceId: string;
  defaultAuthority: Authority;
  provider?: AgentProvider;
  resumePath: string;
  onConnected: () => void;
  onClose?: () => void;
  embedded?: boolean;
  controlRef?: React.MutableRefObject<PairingFlowControl>;
}) {
  const callbacks = useRef({ onConnected, onClose });
  useEffect(() => { callbacks.current = { onConnected, onClose }; }, [onConnected, onClose]);
  const [provider, setProvider] = useState<AgentProvider | null>(fixedProvider ?? null);
  const [pairing, setPairing] = useState<Pairing | null>(null);
  const [restored, setRestored] = useState(false);
  const [prompt, setPrompt] = useState("");
  const [copied, setCopied] = useState(false);
  const [manualCopy, setManualCopy] = useState(false);
  const [override, setOverride] = useState<Authority | null>(null);
  const authority = override ?? defaultAuthority;
  const [remember, setRemember] = useState(false);
  const [pending, setPending] = useState(false);
  const [confirmCancel, setConfirmCancel] = useState(false);
  const [reauthRequired, setReauthRequired] = useState(false);
  const [error, setError] = useState("");
  const keepConnecting = useRef<HTMLButtonElement>(null);
  const id = pairing?.id;
  const terminal = pairing ? terminalPairingStatus(pairing.status) : false;

  // Resume an in-flight invitation after a reload or identity confirmation.
  // The one-time token cannot be recovered; an unclaimed restored invitation
  // keeps polling (the agent may already hold the pasted prompt) and offers an
  // explicit fresh start instead of pretending the prompt still exists.
  useEffect(() => {
    if (pairing) return;
    const stored = readStoredPairingId(workspaceId);
    if (!stored) return;
    let cancelled = false;
    void (async () => {
      try {
        const existing = await canterFetch<Pairing>(`/agent-pairings/${encodeURIComponent(stored)}`);
        if (cancelled) return;
        if (terminalPairingStatus(existing.status)) {
          clearStoredPairingId(workspaceId, stored);
          return;
        }
        setPairing(existing);
        setRestored(true);
        if (!fixedProvider) setProvider("generic");
      } catch {
        if (!cancelled) clearStoredPairingId(workspaceId, stored);
      }
    })();
    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- restore runs once per workspace mount
  }, [workspaceId]);

  useEffect(() => {
    if (!id || terminal) return;
    const controller = new AbortController();
    let running = false;
    async function poll() {
      if (running || controller.signal.aborted) return;
      running = true;
      try {
        const next = await canterFetch<Pairing>(`/agent-pairings/${encodeURIComponent(id!)}`, { signal: controller.signal });
        if (controller.signal.aborted) return;
        setPairing(current => ({ ...current, ...next }));
        setError("");
        if (terminalPairingStatus(next.status)) clearStoredPairingId(workspaceId, next.id);
        if (next.status === "connected") callbacks.current.onConnected();
      } catch { if (!controller.signal.aborted) setError("Connection interrupted. Retrying…"); }
      finally { running = false; }
    }
    const interval = window.setInterval(() => void poll(), 1500);
    void poll();
    return () => { controller.abort(); window.clearInterval(interval); };
  }, [id, terminal, workspaceId]);

  async function copyPrompt() {
    if (pending) return;
    setPending(true); setError("");
    try {
      let text = prompt;
      if (!pairing) {
        const next = await canterFetch<Pairing>("/agent-pairings", { method: "POST", body: JSON.stringify({ workspaceId }) });
        const base = `${window.location.origin}/api/canter`;
        const session = providerSessionNoun(provider ?? "generic");
        text = `Connect to my Canter workspace. Read the connection instructions at ${base}/agent-pairings/instructions and use this one-time pairing code: ${next.token}. Identify yourself with a name I will recognize, then wait for me to click Connect in Canter. Keep all returned credentials private. If you use subagents, give them scoped worker access through your connection.`;
        setPairing(next);
        setPrompt(text);
        writeStoredPairingId(workspaceId, next.id);
      }
      try { await navigator.clipboard.writeText(text); setCopied(true); setManualCopy(false); }
      catch { setManualCopy(true); }
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Couldn’t start the connection. Try again."); }
    finally { setPending(false); }
  }

  useEffect(() => { if (confirmCancel) keepConnecting.current?.focus(); }, [confirmCancel]);

  function finish() {
    callbacks.current.onClose?.();
  }

  async function close(cancel = false) {
    if (pending) return;
    if (pairing && !terminal && !cancel) {
      setConfirmCancel(true);
      return;
    }
    setPending(true); setError("");
    try {
      if (cancel && pairing && !terminal) await canterFetch(`/agent-pairings/${encodeURIComponent(pairing.id)}`, { method: "DELETE" });
      if (pairing) clearStoredPairingId(workspaceId, pairing.id);
      finish();
    } catch { setError("Couldn’t cancel the connection. Try again."); setPending(false); }
  }

  // Hosts route their own close affordances (dialog X, Escape) through the same
  // path so cancel confirmation and storage cleanup can never diverge.
  useEffect(() => {
    if (!controlRef) return;
    controlRef.current.close = () => { void close(); };
    return () => { if (controlRef.current.close) controlRef.current.close = undefined; };
  });

  async function approve() {
    if (!pairing || pending) return;
    setPending(true); setError("");
    try {
      await canterFetch(`/agent-pairings/${encodeURIComponent(pairing.id)}/approve`, { method: "POST", body: JSON.stringify({ remember, ...(override ? { authority: override } : {}) }) });
      setPairing(current => current ? { ...current, status: "approved" } : current);
      setReauthRequired(false);
    } catch (cause) {
      if (cause instanceof CanterAPIError && cause.status === 428) {
        setReauthRequired(true);
      } else {
        setError(cause instanceof Error ? cause.message : "Couldn’t connect. Try again.");
      }
    }
    finally { setPending(false); }
  }

  async function startFresh() {
    if (pending) return;
    setPending(true); setError("");
    try {
      if (pairing && !terminal) await canterFetch(`/agent-pairings/${encodeURIComponent(pairing.id)}`, { method: "DELETE" }).catch(() => undefined);
      if (pairing) clearStoredPairingId(workspaceId, pairing.id);
      setPairing(null); setPrompt(""); setCopied(false); setManualCopy(false);
      setRemember(false); setConfirmCancel(false); setRestored(false); setReauthRequired(false);
    } finally { setPending(false); }
  }

  const name = pairing?.name || providerLabel(provider ?? "generic");
  const ended = pairing && ["expired", "cancelled", "disconnected"].includes(pairing.status);
  const session = providerSessionNoun(provider ?? "generic");

  // Step 0: who are you connecting? Shown when the host did not fix a provider.
  if (!provider) {
    return <>
      {!embedded ? <h2 id="connect-agent-title">Connect your agent</h2> : null}
      <p>Choose the agent you already use. You’ll paste one message into its session, then approve the connection here.</p>
      <div className={styles.providerList}>
        {providerChoices.map(choice => (
          <button key={choice.id} type="button" className={styles.providerRow} disabled={pending} onClick={() => setProvider(choice.id)}>
            <span><strong>{choice.label}</strong><small>{choice.hint}</small></span>
            <WorkspaceIcon name="right" width="14" height="14" />
          </button>
        ))}
        <button type="button" className={styles.providerRow} disabled={pending} onClick={() => setProvider("generic")}>
          <span><strong>Another agent</strong><small>Any agent that can open a link</small></span>
          <WorkspaceIcon name="right" width="14" height="14" />
        </button>
      </div>
      {onClose ? <button type="button" disabled={pending} onClick={() => void close()}>Not now</button> : null}
    </>;
  }

  if (confirmCancel && pairing && !terminal) {
    return <>
      <h2 id="connect-agent-title">Cancel this connection?</h2>
      <p>Cancelling ends this invitation. To connect later, copy a new connection prompt.</p>
      <button ref={keepConnecting} type="button" className={styles.primary} disabled={pending} onClick={() => setConfirmCancel(false)}>Keep connecting</button>
      <button type="button" disabled={pending} onClick={() => void close(true)}>Cancel connection</button>
      {error ? <p className={styles.error} role="alert">{error}</p> : null}
    </>;
  }

  let body: React.ReactNode;
  if (!pairing || pairing.status === "waiting") {
    body = <>
      <p>Paste this message into {session}, then come back here. Your agent will introduce itself and wait for your approval.</p>
      {restored && pairing && !prompt ? <p role="status">Reloading can’t show the original prompt again. If you already pasted it into {session}, keep waiting below — otherwise start a fresh invitation.</p> : null}
      <p>{override ? "Custom permissions for this agent." : "Using workspace defaults."}{override ? <button type="button" onClick={() => setOverride(null)} disabled={pending}> Use workspace defaults</button> : null}</p>
      <AgentPermissions value={authority} onChange={setOverride} disabled={pending} />
      <button className={styles.primary} disabled={pending} onClick={() => void copyPrompt()}><WorkspaceIcon name={copied ? "check" : "copy"} width="15" height="15" /><MorphLabel text={pending ? "Preparing…" : copied ? "Copy again" : `Copy prompt for ${providerLabel(provider)}`} shimmer={pending} /></button>
      {manualCopy ? <><p>Copy this message:</p><textarea aria-label="Connection prompt" readOnly value={prompt} onFocus={event => event.currentTarget.select()} /></> : null}
      {pairing ? <>
        <p className={styles.waiting} role="status"><span />Waiting for {name}…</p>
        {restored ? <button type="button" disabled={pending} onClick={() => void startFresh()}>Start a fresh invitation</button> : null}
      </> : null}
    </>;
  } else if (pairing.status === "ready") {
    body = <>
      <p>{pairing.name} ({pairing.harness}) is ready to connect. Approve only if this is the agent you invited.</p>
      <p>{override ? "Custom permissions for this agent." : "Using workspace defaults."}{override ? <button type="button" onClick={() => setOverride(null)} disabled={pending}> Use workspace defaults</button> : null}</p>
      <AgentPermissions value={authority} onChange={setOverride} disabled={pending} />
      <label className={styles.remember}><input type="checkbox" checked={remember} onChange={event => setRemember(event.target.checked)} disabled={pending} />Remember this agent</label>
      <details className={styles.details}><summary>Connection details</summary><p>{remember ? "This agent can reconnect until you disconnect it." : "Access ends after its task, or after 8 hours."} Workers stay under this connection. Connecting is a live session: Canter cannot wake the agent when it goes offline.</p></details>
      {reauthRequired ? <>
        <p role="status">Confirm your identity to finish connecting. You’ll return to this connection — nothing is lost.</p>
        <a className={styles.primary} href={reauthHref(resumePath)}>Confirm your identity</a>
      </> : <button className={styles.primary} disabled={pending} onClick={() => void approve()}>{pending ? "Connecting…" : `Connect ${pairing.name}`}</button>}
    </>;
  } else if (pairing.status === "approved") {
    body = <p className={styles.waiting} role="status"><span />Approved. Waiting for {name} to finish connecting…</p>;
  } else if (pairing.status === "connected") {
    body = <>
      <p>{name} is connected as a live session. It acts while its own session is active — Canter can’t wake it when it goes offline. You’ll see its actions in Activity.</p>
      <button className={styles.primary} onClick={() => finish()}>Done</button>
    </>;
  } else {
    body = <>
      <p>{pairing.status === "expired" ? "The invitation expired before the agent connected. Start a fresh one to try again — your agent may need a new prompt." : pairing.status === "cancelled" ? "This invitation was cancelled." : "This connection ended. Start again whenever you’re ready."}</p>
      <button className={styles.primary} onClick={() => void startFresh()}>Start again</button>
    </>;
  }

  return <>
    {!embedded ? <div className={styles.icon}><WorkspaceIcon name={pairing?.status === "connected" ? "check" : "terminal"} width="23" height="23" /></div> : null}
    {!embedded ? <h2 id="connect-agent-title"><MorphLabel text={pairing?.status === "connected" ? `${name} connected` : pairing?.status === "ready" ? `${name} is ready to connect` : ended ? "Connection ended" : `Connect ${providerLabel(provider)}`} /></h2> : null}
    {body}
    {onClose && pairing?.status !== "connected" ? <button type="button" className={styles.dismiss} disabled={pending} onClick={() => void close()}>{pairing && !terminal ? "Close" : "Not now"}</button> : null}
    {error ? <p className={styles.error} role="alert">{error}</p> : null}
  </>;
}

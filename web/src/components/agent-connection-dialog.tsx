"use client";

import { useEffect, useRef, useState } from "react";
import { ArrowUpRight, Check, ChevronDown, Copy, ShieldCheck, X } from "lucide-react";
import { CanterAPIError, canterFetch, type Authority, type Workspace } from "@/lib/canter-api";
import { workspaceDisplayName } from "@/lib/workspace-selection";
import { pullControl } from "./control-pull";
import { AgentMark } from "./agent-mark";
import { AgentPermissions, permissionLevel, permissionName } from "./agent-permissions";
import { WorkspaceGlass } from "./workspace-glass";
import { MotionHeight } from "./motion-height";
import { useDialog } from "./use-dialog";
import styles from "./agent-pairing.module.css";

type Pairing = {
  id: string;
  workspaceId: string;
  status: "waiting" | "ready" | "approved" | "connected" | "expired" | "cancelled" | "disconnected";
  name?: string;
  harness?: string;
  expiresAt: string;
};
type Stage = Pairing["status"] | "start" | "confirm";

type Review = { pairing: Pairing; override: Authority | null; remember: boolean };
const reviewKey = "canter:agent-review";

// If the original tab reloads during sign-in, recover only the human's choices.
// The agent identity and connection status always come from a fresh server read.
export function useAgentConnection(accountId: string, workspaceId: string) {
  const [connection, setConnection] = useState<{ review?: Review } | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    async function restore() {
      try {
        const raw = sessionStorage.getItem(reviewKey);
        if (!raw) return;
        const saved = JSON.parse(raw);
        if (saved?.accountId !== accountId || saved.workspaceId !== workspaceId ||
          saved.path !== location.pathname || !(Date.parse(saved.expiresAt) > Date.now()) ||
          typeof saved.id !== "string" || !/^pair_[a-zA-Z0-9_-]+$/.test(saved.id)) return;
        const override = saved.override === null ? null : permissionLevel(saved.override)?.grant;
        if (override === undefined) return;
        const pairing = await canterFetch<Pairing>(`/agent-pairings/${saved.id}`, { signal: controller.signal });
        if (controller.signal.aborted || pairing.workspaceId !== workspaceId || pairing.status !== "ready") return;
        setConnection(current => current ?? { review: { pairing, override, remember: saved.remember === true } });
      } catch {
        // A stale invitation or inaccessible tab storage cannot block a fresh connection.
      } finally {
        if (!controller.signal.aborted) {
          try { sessionStorage.removeItem(reviewKey); } catch { /* Storage unavailable. */ }
        }
      }
    }
    void restore();
    return () => controller.abort();
  }, [accountId, workspaceId]);
  return { connection, openConnection: () => setConnection({}), closeConnection: () => setConnection(null) };
}

function connectionCopy(stage: Stage, workspace: string, pairing: Pairing | null, manual: boolean) {
  const agent = pairing?.name || "Your agent";
  switch (stage) {
    case "start":
      return { title: "Connect your agent", detail: "Paste the prompt into your coding agent, then return here to review its access." };
    case "waiting":
      return {
        title: "Waiting for your agent",
        detail: manual ? "Clipboard unavailable. Copy the text below and paste it into your agent’s chat."
          : "Prompt copied. Paste it into your agent’s chat and leave this window open.",
      };
    case "ready":
      return { title: <>Connect <bdi>{agent}</bdi>?</>, detail: <><bdi>{pairing?.harness}</bdi> is requesting access to <bdi>{workspace}</bdi>.</> };
    case "approved":
      return { title: "Finishing connection", detail: <>Waiting for <bdi>{agent}</bdi> to pick up the connection.</> };
    case "connected":
      return { title: <><bdi>{agent}</bdi> connected</>, detail: <>You can now work in <bdi>{workspace}</bdi> from your agent’s chat.</> };
    case "confirm":
      return { title: "Cancel connection?", detail: "This prompt will stop working. You can create a new one anytime." };
    case "expired":
      return { title: "Prompt expired", detail: "Create a new prompt to continue connecting your agent." };
    case "cancelled":
    case "disconnected":
      return { title: "Connection ended", detail: "You can start a new connection whenever you’re ready." };
  }
}

export function ConnectionGraphic({ stage, harness }: { stage: Stage; harness?: string }) {
  return (
    <div className={styles.graphic} data-stage={stage} aria-hidden>
      <div className={styles.tile} data-glass-host><WorkspaceGlass surface="selection" /><AgentMark canter size={33} /></div>
      <div className={styles.path}>
        {stage === "connected" ? <Check size={16} strokeWidth={2.5} /> : <span />}
      </div>
      <div className={styles.tile} data-glass-host><WorkspaceGlass surface="selection" /><AgentMark harness={harness} size={28} /></div>
    </div>
  );
}

export function AgentConnectionDialog({ accountId, workspace, review, onClose, onConnected }: {
  accountId: string;
  workspace: Workspace;
  review?: Review;
  onClose: () => void;
  onConnected: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const dismiss = useDialog(dialog, "[data-copy]");
  const callbacks = useRef({ onClose, onConnected });
  useEffect(() => { callbacks.current = { onClose, onConnected }; }, [onClose, onConnected]);

  const [pairing, setPairing] = useState<Pairing | null>(review?.pairing ?? null);
  const [prompt, setPrompt] = useState("");
  const [manualCopy, setManualCopy] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [override, setOverride] = useState<Authority | null>(review?.override ?? null);
  const [remember, setRemember] = useState(review?.remember ?? false);
  const [action, setAction] = useState<"copy" | "approve" | "cancel" | null>(null);
  const [confirmCancel, setConfirmCancel] = useState(false);
  const [error, setError] = useState("");
  const [interrupted, setInterrupted] = useState(false);
  const [reauth, setReauth] = useState(false);

  const authority = override ?? workspace.agentAuthority;
  const pending = action !== null;
  const active = pairing?.status === "waiting" || pairing?.status === "ready" || pairing?.status === "approved";
  const stage: Stage = active && confirmCancel ? "confirm" : pairing?.status ?? "start";
  const { title, detail } = connectionCopy(stage, workspaceDisplayName(workspace.name), pairing, manualCopy);
  useEffect(() => {
    if ((!reauth && !review) || !pairing || stage !== "ready") return;
    const { id, workspaceId, expiresAt } = pairing;
    const saveReview = () => {
      try {
        sessionStorage.setItem(reviewKey, JSON.stringify({
          id, accountId, workspaceId, expiresAt, override, remember, path: location.pathname,
        }));
      } catch { /* The dialog still works without tab storage. */ }
    };
    window.addEventListener("pagehide", saveReview);
    return () => window.removeEventListener("pagehide", saveReview);
  }, [accountId, reauth, review, stage, pairing, override, remember]);

  // Stop in-flight status reads before a mutation. A late "ready" must never
  // replace an approval or race a cancellation.
  const pollId = active && !pending ? pairing.id : null;
  useEffect(() => {
    if (!pollId) return;
    const controller = new AbortController();
    let timer: number;
    async function poll(id: string) {
      try {
        const next = await canterFetch<Pairing>(`/agent-pairings/${encodeURIComponent(id)}`, { signal: controller.signal });
        if (controller.signal.aborted) return;
        setInterrupted(false);
        setPairing(next);
        if (next.status !== "waiting") setPrompt("");
        if (next.status === "connected") callbacks.current.onConnected();
      } catch (cause) {
        if (controller.signal.aborted) return;
        if (cause instanceof CanterAPIError && cause.status === 404) {
          setPairing(current => current && { ...current, status: "cancelled" });
          setPrompt("");
          return;
        }
        setInterrupted(true);
      }
      timer = window.setTimeout(() => void poll(id), 1500);
    }
    void poll(pollId);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [pollId]);

  useEffect(() => {
    const element = dialog.current;
    if (!element) return;
    if (stage === "confirm") element.querySelector<HTMLButtonElement>("[data-keep]")?.focus();
    else if (stage === "waiting" && manualCopy) element.querySelector("textarea")?.focus();
    else if (!element.contains(document.activeElement)) {
      // Never put a new approval under the user's Enter key as the agent arrives.
      element.querySelector<HTMLElement>("h2")?.focus({ preventScroll: true });
    }
  }, [stage, manualCopy]);

  async function copyPrompt() {
    if (pending) return;
    setAction("copy");
    setError("");
    try {
      let text = prompt;
      let invitation = pairing;
      if (!pairing) {
        const { token, ...next } = await canterFetch<Pairing & { token: string }>("/agent-pairings", {
          method: "POST", body: JSON.stringify({ workspaceId: workspace.id }),
        });
        const base = `${window.location.origin}/api/canter`;
        text = `Connect to my Canter workspace. Read the connection instructions at ${base}/agent-pairings/instructions and use this one-time pairing code: ${token}. Identify yourself with a name I will recognize, then wait for me to click Connect in Canter. Keep all returned credentials private. If you use subagents, give them scoped worker access through your connection.`;
        setPrompt(text);
        invitation = next;
      }
      try {
        await navigator.clipboard.writeText(text);
        setManualCopy(false);
      } catch {
        setManualCopy(true);
      }
      if (!pairing) setPairing(invitation);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn’t start the connection. Try again.");
    } finally {
      setAction(null);
    }
  }

  async function close(cancel = false) {
    if (pending) return;
    if (active && !cancel) {
      setConfirmCancel(true);
      return;
    }
    setAction("cancel");
    setError("");
    try {
      if (cancel && active) await canterFetch(`/agent-pairings/${encodeURIComponent(pairing.id)}`, { method: "DELETE" });
      dismiss(() => callbacks.current.onClose());
    } catch {
      setError("Couldn’t cancel the connection. Try again.");
      setAction(null);
    }
  }

  async function approve() {
    if (pairing?.status !== "ready" || pending) return;
    setAction("approve");
    setError("");
    setReauth(false);
    try {
      await canterFetch(`/agent-pairings/${encodeURIComponent(pairing.id)}/approve`, {
        method: "POST", body: JSON.stringify({ remember, ...(override ? { authority: override } : {}) }),
      });
      setPairing({ ...pairing, status: "approved" });
    } catch (cause) {
      if (cause instanceof CanterAPIError && cause.status === 428) setReauth(true);
      else setError(cause instanceof Error ? cause.message : "Couldn’t connect. Try again.");
    } finally {
      setAction(null);
    }
  }

  function reset() {
    setPairing(null);
    setPrompt("");
    setManualCopy(false);
    setRemember(false);
    setConfirmCancel(false);
    setExpanded(false);
    setError("");
    setReauth(false);
    setInterrupted(false);
  }

  function requestClose() {
    if (pending) return;
    if (stage === "confirm") setConfirmCancel(false);
    else void close();
  }

  return (
    <dialog onPointerDownCapture={pullControl} ref={dialog} className={`dashboard-theme ${styles.dialog}`}
      aria-labelledby="connect-agent-title" aria-describedby="connect-agent-detail"
      onCancel={event => { event.preventDefault(); requestClose(); }}>
      <button className={styles.close} aria-label={stage === "confirm" ? "Back to connection" : "Close agent connection"}
        disabled={pending} onClick={requestClose}><X size={17} aria-hidden /></button>
      <MotionHeight>
        <div className={styles.body}>
          <ConnectionGraphic stage={stage} harness={pairing?.harness} />
          <div aria-live="polite" aria-atomic="true">
            <div key={stage} className={styles.intro}>
              <h2 id="connect-agent-title" tabIndex={-1}>{title}</h2>
              <p id="connect-agent-detail">{detail}</p>
            </div>
          </div>

          {stage === "waiting" && manualCopy && (
            <textarea aria-label="Connection prompt" readOnly value={prompt}
              onFocus={event => event.currentTarget.select()} />
          )}

          {(stage === "start" || stage === "waiting" || stage === "ready") && (
            <div className={styles.controls}>
              <button className={styles.permissions} aria-expanded={expanded} disabled={pending}
                onClick={() => setExpanded(!expanded)}>
                <ShieldCheck size={18} aria-hidden />
                <span>Permissions</span>
                <span className={styles.value}>{permissionName(authority)}</span>
                <ChevronDown size={15} aria-hidden />
              </button>
              {stage === "ready" && !expanded && (
                <p className={styles.scope}>{permissionLevel(authority)?.description}</p>
              )}
              {expanded && (
                <div className={styles.choices}>
                  <AgentPermissions value={authority} onChange={setOverride} disabled={pending} />
                  {stage === "ready" && <p>Workers share this connection.</p>}
                  {override ? <button disabled={pending} className={styles.reset} onClick={() => setOverride(null)}>Use workspace defaults</button>
                    : <p>Using workspace defaults</p>}
                </div>
              )}
              {stage === "ready" && (
                <label className={styles.remember}>
                  <span>Remember this agent
                    <small id="connection-duration">{remember ? "Access lasts until you disconnect it." : "Access ends with this task or after 8 hours."}</small>
                  </span>
                  <input type="checkbox" role="switch" aria-label="Remember this agent" aria-describedby="connection-duration" checked={remember}
                    onChange={event => setRemember(event.target.checked)} disabled={pending} />
                </label>
              )}
            </div>
          )}

          {stage === "ready" && reauth && <p role="alert" className={styles.reauth}>
            <a href="/sign-in?reauth=1&next=%2Fapp%2Fagents" target="_blank" rel="noopener noreferrer">
              Confirm your identity <ArrowUpRight size={14} aria-hidden />
            </a> in a new tab, then return here and click Connect again.
          </p>}
          {active && interrupted && <p role="status" className={styles.notice}>Connection interrupted. Retrying…</p>}
          {error && (active || !pairing) && <p className={styles.error} role="alert">{error}</p>}

          {stage === "confirm" ? (
            <>
              <button data-keep className={styles.primary} disabled={pending} onClick={() => setConfirmCancel(false)}>Keep connecting</button>
              <button className={styles.cancel} disabled={pending} onClick={() => void close(true)}>
                {pending ? "Cancelling…" : "Cancel connection"}
              </button>
            </>
          ) : stage === "start" || stage === "waiting" ? (
            <button data-copy className={stage === "start" ? styles.primary : styles.secondary} disabled={pending}
              onClick={() => void copyPrompt()}>
              <Copy size={16} aria-hidden />
              {action === "copy" ? "Copying…" : stage === "waiting" && !manualCopy ? "Copy again" : "Copy connection prompt"}
            </button>
          ) : stage === "ready" ? (
            <button className={styles.primary} disabled={pending || interrupted} onClick={() => void approve()}>
              {action === "approve" ? "Connecting…" : "Connect"}
            </button>
          ) : stage === "connected" ? (
            <button className={styles.primary} onClick={() => void close()}>Done</button>
          ) : stage !== "approved" && <button className={styles.primary} onClick={reset}>Start again</button>}
        </div>
      </MotionHeight>
    </dialog>
  );
}

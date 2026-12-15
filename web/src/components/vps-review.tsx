"use client";

import { useEffect, useState } from "react";
import { canterFetch } from "@/lib/canter-api";
import { ReviewPrompt, type InlineReview } from "./review-prompt";
import styles from "./vps-review.module.css";

type VPS = {
  id: string; name: string; phase: string; digest: string;
  vcpus: number; memoryMiB: number; diskGiB: number; os: string;
  monthlyCents: number; estimatedCents?: number; forSeconds: number;
  sshCidr: string; sshPublicKey: string; username: string; address: string;
  expiresAt: string | null; hostFingerprint: string; failure: string; deleteRequested?: boolean;
  cliAccess?: boolean; needsDevice?: boolean; deviceFingerprint?: string;
};
const phaseLabel: Record<string, string> = { drafted: "Ready for review", queued: "Waiting to start", creating: "Preparing your server", ready: "Ready", deleting: "Deleting server", deleted: "Deleted" };
const validServerId = /^vps_[A-Za-z0-9_-]{16}$/;
const duration = (seconds: number) => seconds % 3600 === 0 ? `${seconds / 3600} hour${seconds === 3600 ? "" : "s"}` : `${Math.round(seconds / 60)} minutes`;
const cost = (cents: number) => cents < 100 ? `${Number(cents.toFixed(2))}¢` : `$${(cents / 100).toFixed(2)}`;

function Command({ text }: { text: string }) {
  const [status, setStatus] = useState("");
  useEffect(() => {
    if (!status) return;
    const timeout = setTimeout(() => setStatus(""), 3500);
    return () => clearTimeout(timeout);
  }, [status]);
  async function copy() {
    try { await navigator.clipboard.writeText(text); setStatus("Copied"); }
    catch { setStatus("Select the command to copy it manually."); }
  }
  return <>
    <div className={styles.command}><code>{text}</code><button type="button" aria-label={`Copy ${text}`} onClick={() => void copy()}>{status === "Copied" ? status : "Copy"}</button></div>
    <span role="status" className={status === "Copied" ? "sr-only" : styles.muted}>{status}</span>
  </>;
}

function Connect({ id, ready }: { id: string; ready: boolean }) {
  if (!validServerId.test(id)) return <p role="alert">Invalid server ID.</p>;
  return <>
    <h3>{ready ? "Connect to your server" : "Pair your computer"}</h3>
    <p className={styles.muted}>{ready ? "Run this on the computer you paired, using the approved network." : "Run this in your terminal. Canter opens a browser tab to confirm this computer. Your private key stays on this device."}</p>
    <Command text={`canter vps connect ${id}`} />
    <details><summary>Install or update the CLI</summary>
      <p className={styles.muted}>In a macOS or Linux terminal, install Canter. The connection command will prompt you to sign in if needed.</p>
      <Command text="curl -fsSL https://canter.dev/install | sh" />
    </details>
  </>;
}

function Pair({ vm, base, onPaired }: { vm: VPS; base: string; onPaired: (vm: VPS) => void }) {
  const [code, setCode] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function pair() {
    if (busy) return;
    setBusy(true); setError("");
    try {
      const fragment = new URLSearchParams(window.location.hash.slice(1));
      const publicKey = fragment.get("key");
      const source = fragment.get("source");
      if (!publicKey || !source) throw new Error("Run the connection command again to open a new pairing tab.");
      const bytes = new TextEncoder().encode(`${vm.id}\n${publicKey}\n${source}`);
      const digest = await crypto.subtle.digest("SHA-256", bytes);
      const expected = Array.from(new Uint8Array(digest).slice(0, 4), byte => byte.toString(16).padStart(2, "0")).join("");
      if (expected !== code.trim().toLowerCase()) throw new Error("That code doesn’t match. Check the terminal on this computer.");
      const updated = await canterFetch<VPS>(base + "/pair", { method: "POST", body: JSON.stringify({ publicKey, source, digest: vm.digest }) });
      window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search);
      onPaired(updated);
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Could not pair this device."); }
    finally { setBusy(false); }
  }
  return <form onSubmit={event => { event.preventDefault(); void pair(); }}>
    <h3>Confirm this computer</h3>
    <p className={styles.muted}>Only enter the code from your own terminal. This computer will have administrator access. Pairing does not start the server.</p>
    <label>Terminal code<input className={styles.code} autoComplete="off" autoCapitalize="none" spellCheck={false} required pattern="[a-fA-F0-9]{8}" maxLength={8} value={code} onChange={event => setCode(event.target.value)} /></label>
    <button className={styles.primary} disabled={busy}>{busy ? "Checking…" : "Pair and review price"}</button>
    {error ? <p role="alert" className={styles.error}>{error}</p> : null}
  </form>;
}

export function VPSReview({ id, workspaceId, pairing = false, inline }: { id: string; workspaceId: string; pairing?: boolean; inline?: InlineReview }) {
  const [vm, setVM] = useState<VPS | null>(null);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState("");
  const [pending, setPending] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const inChat = !!inline;
  const base = `/workspaces/${encodeURIComponent(workspaceId)}/vps/${encodeURIComponent(id)}`;
  useEffect(() => {
    if (inline?.detailsOpen) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function refresh() {
      try {
        const next = await canterFetch<VPS>(base, { signal: controller.signal });
        if (controller.signal.aborted) return;
        setVM(next); setError("");
        if (next.phase === "deleted" || (inChat && !next.deleteRequested && ["ready", "failed"].includes(next.phase))) return;
      } catch (cause) {
        if (controller.signal.aborted) return;
        setError(cause instanceof Error ? cause.message : "Could not refresh your server.");
      }
      timer = setTimeout(() => void refresh(), 3000);
    }
    void refresh();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [base, attempt, inline?.detailsOpen, inChat]);

  async function act(action: "approve" | "delete") {
    if (!vm || pending) return;
    setPending(true); setActionError("");
    try {
      const updated = await canterFetch<VPS>(base + "/" + action, { method: "POST", body: JSON.stringify(action === "approve" ? { digest: vm.digest } : {}) });
      if (action === "approve") setVM(updated);
      setConfirmDelete(false);
      setAttempt(value => value + 1);
    } catch (cause) { setActionError(cause instanceof Error ? cause.message : "Could not update your server."); }
    finally { setPending(false); }
  }
  if (inline) {
    const target = vm?.name ?? "VPS";
    const issue = actionError || error || vm?.failure;
    if (!vm) return <ReviewPrompt inline={inline} icon="cloudServer" target={target} error={issue}>
      {!issue && <p role="status">Loading server…</p>}
    </ReviewPrompt>;
    if (vm.needsDevice) return <ReviewPrompt inline={inline} icon="cloudServer" title="Pair your computer" target={target} error={issue}>
      <p>Run this in your terminal to review the price and access.</p>
      {validServerId.test(vm.id) ? <Command text={`canter vps connect ${vm.id}`} /> : <p role="alert">Invalid server ID.</p>}
    </ReviewPrompt>;
    const draft = vm.phase === "drafted" && !vm.deleteRequested;
    const status = vm.deleteRequested && vm.phase !== "deleted" ? "Deletion requested" : phaseLabel[vm.phase] ?? vm.phase;
    return <ReviewPrompt inline={inline} icon={vm.phase === "ready" ? "check" : "cloudServer"} target={target}
      status={draft ? undefined : status} error={issue} pending={pending}
      action={draft && vm.digest && !error ? { label: "Approve and create VPS", pendingLabel: "Creating…", run: () => act("approve") } : undefined}>
      {draft && <>
        <p>Create a {vm.vcpus} vCPU {vm.os} server with {vm.memoryMiB / 1024} GiB RAM and {vm.diskGiB} GiB disk.</p>
        <small>{vm.cliAccess ? "Paired computer" : `SSH as ${vm.username}`} · {vm.sshCidr}</small>
        <small><strong>{cost(vm.estimatedCents ?? vm.monthlyCents)} {vm.forSeconds ? `estimated for ${duration(vm.forSeconds)}` : "per 720 hours"}</strong>
          {vm.forSeconds ? " from approval, including setup. The server and local data are permanently deleted at expiry." : ". Billing continues while stopped until deletion is verified."}</small>
      </>}
    </ReviewPrompt>;
  }
  return <section className={styles.card} aria-label="VPS review">
    {actionError ? <p role="alert" className={styles.error}>{actionError}</p> : null}
    {error ? <p role="alert" className={styles.error}>{error} <button onClick={() => setAttempt(value => value + 1)}>Retry</button></p> : null}
    {!vm ? <p role="status">Loading your server…</p> : <>
      <header><h2>{vm.name}</h2><span role="status">{vm.needsDevice ? "Waiting for device" : vm.deleteRequested && vm.phase !== "deleted" ? "Deletion requested" : phaseLabel[vm.phase] ?? vm.phase}</span></header>
      <p>{vm.vcpus} vCPU · {vm.memoryMiB / 1024} GiB RAM · {vm.diskGiB} GiB disk</p>
      {vm.cliAccess && vm.phase === "ready" && !vm.deleteRequested ? <Connect id={vm.id} ready /> : null}
      {vm.needsDevice ? <>
        {pairing ? <Pair vm={vm} base={base} onPaired={next => { setVM(next); setAttempt(value => value + 1); }} /> : <Connect id={vm.id} ready={false} />}
        <p className={styles.muted}>Requested size only. Review the available machine, price and network before you approve.</p>
      </> : <>
      <p className={styles.muted}>{vm.os}</p>
      <div className={styles.price}><strong>{vm.estimatedCents === undefined ? cost(vm.monthlyCents) : cost(vm.estimatedCents)}</strong><span>{vm.forSeconds ? `estimated for ${duration(vm.forSeconds)}` : "per 720 hours"}</span></div>
      <p className={styles.muted}>Canter compute usage, including local disk and one public IPv4. Taxes and separate storage are additional; applicable plan credits may reduce the bill.</p>
      <dl><dt>{vm.cliAccess ? "Access" : "SSH user"}</dt><dd>{vm.cliAccess ? "Paired computer" : vm.username}</dd><dt>Allowed source</dt><dd>{vm.sshCidr}</dd><dt>Lifetime</dt><dd>{vm.forSeconds ? `${duration(vm.forSeconds)} from approval, including setup time` : "Until you delete it"}</dd></dl>
      {vm.expiresAt && vm.phase !== "deleted" ? <p>Scheduled deletion: <strong>{new Date(vm.expiresAt).toLocaleString()}</strong></p> : null}
      {vm.failure ? <p role="status" className={styles.error}>{vm.failure}</p> : null}
      {vm.phase === "drafted" ? <>
        {vm.cliAccess ? <details><summary>Paired device fingerprint</summary><code className={styles.key}>{vm.deviceFingerprint}</code></details> : <details><summary>Review SSH public key</summary><code className={styles.key}>{vm.sshPublicKey}</code></details>}
        <p>{vm.forSeconds ? "Approving starts billed provisioning and schedules permanent deletion of this server and its local data at expiry. Save anything you need before then." : "Approving starts billed provisioning. Compute remains allocated until deletion is verified, including when the VM is stopped."}</p>
        <button className={styles.primary} disabled={pending} onClick={() => void act("approve")}>{pending ? "Submitting…" : "Approve and create VPS"}</button>
      </> : null}
      {vm.phase === "ready" && !vm.deleteRequested ? <>
        {!vm.cliAccess ? <>
          <h3>Connect</h3><code className={styles.key}>ssh {vm.username}@{vm.address}</code>
          <p className={styles.muted}>Use the private key matching your public key.</p>
        </> : null}
        <details><summary>Server fingerprint</summary><code className={styles.key}>{vm.hostFingerprint}</code></details>
      </> : null}
      {!["drafted", "deleted", "deleting"].includes(vm.phase) && !vm.deleteRequested ? <div className={styles.delete}>
        {confirmDelete ? <><p>Delete this server and permanently erase its local data?</p><button disabled={pending} onClick={() => void act("delete")}>{pending ? "Requesting deletion…" : "Delete server and data"}</button><button disabled={pending} onClick={() => setConfirmDelete(false)}>Keep server</button></> : <button disabled={pending} onClick={() => setConfirmDelete(true)}>Delete server…</button>}
      </div> : null}
      {vm.phase === "deleted" ? <p>Removal verified. This server no longer has an active compute allocation.</p> : null}
      </>}
    </>}
  </section>;
}

"use client";

import { useEffect, useState } from "react";
import { canterFetch } from "@/lib/canter-api";
import { serverSizeName, serverSpecs } from "@/lib/studio-create";
import { cost, duration, phaseLabel, validServerId, type VPS } from "@/lib/vps";
import { ReviewPrompt, type InlineReview } from "./review-prompt";
import { Trash } from "./ui-icons";
import { Command, InstallCLI, StudioVPS } from "./vps-setup";
import styles from "./vps-review.module.css";

function Connect({ id, ready }: { id: string; ready: boolean }) {
  if (!validServerId.test(id)) return <p role="alert">Invalid server ID.</p>;
  return <>
    <h3>{ready ? "Connect to your server" : "Pair your computer"}</h3>
    <p className={styles.muted}>{ready ? "Run this on the computer you paired, using the approved network." : "Run this in your terminal. The Canter CLI opens a browser tab to confirm this computer."}</p>
    <Command text={`canter vps connect ${id}`} />
    <InstallCLI />
  </>;
}

export function VPSReview({ id, workspaceId, standalone = false, writable = true, inline }: { id: string; workspaceId: string; standalone?: boolean; writable?: boolean; inline?: InlineReview }) {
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
    if (!vm || pending || !writable) return;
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
    const target = vm ? [vm.name, vm.region].filter(Boolean).join(" · ") : "VPS";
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
  const feedback = <>
    {actionError && <p role="alert" className={styles.error}>{actionError}</p>}
    {error && <p role="alert" className={styles.error}>{error} <button onClick={() => setAttempt(value => value + 1)}>Retry</button></p>}
  </>;
  if (!vm) return <div className={standalone ? styles.loading : styles.card}>
    {feedback}
    {!error && <p role="status">Loading your server…</p>}
  </div>;

  const canApprove = writable && !pending && !error && !!vm.digest && !vm.deleteRequested;
  const deleteControl = writable && !["drafted", "deleted", "deleting"].includes(vm.phase) && !vm.deleteRequested
    ? <div className={styles.delete} data-confirming={confirmDelete || undefined}>
        {confirmDelete ? <>
          <p>Delete this server and permanently erase its local data?</p>
          <button disabled={pending} onClick={() => void act("delete")}>{pending ? "Requesting deletion…" : "Delete server and data"}</button>
          <button disabled={pending} onClick={() => setConfirmDelete(false)}>Keep server</button>
        </> : <button disabled={pending} onClick={() => setConfirmDelete(true)}><Trash aria-hidden="true" size={15} /> Delete server…</button>}
      </div>
    : null;
  if (standalone) return <StudioVPS vm={vm} base={base} writable={writable}
    canApprove={canApprove} pending={pending} approve={() => void act("approve")}
    onPaired={next => { setVM(next); setAttempt(value => value + 1); }}
    feedback={feedback} deleteControl={deleteControl} />;

  return <section className={styles.card} aria-label="VPS review">
    {feedback}
    <header><h2>{vm.name}</h2><span role="status">{vm.needsDevice ? "Waiting for device" : vm.deleteRequested && vm.phase !== "deleted" ? "Deletion requested" : phaseLabel[vm.phase] ?? vm.phase}</span></header>
    <p className={styles.spec}>{[serverSizeName(vm), vm.region, serverSpecs(vm), !vm.needsDevice && vm.os].filter(Boolean).join(" · ")}</p>
    {vm.cliAccess && vm.phase === "ready" && !vm.deleteRequested ? <Connect id={vm.id} ready /> : null}
    {vm.needsDevice ? <>
      {!writable ? <p>An owner or operator can pair this server.</p> : <Connect id={vm.id} ready={false} />}
      <p className={styles.muted}>After pairing, review the available size, price and network before you approve.</p>
    </> : <>
      <div className={styles.price}><strong>{vm.estimatedCents === undefined ? cost(vm.monthlyCents) : cost(vm.estimatedCents)}</strong><span>{vm.forSeconds ? `estimated for ${duration(vm.forSeconds)}` : "per 720 hours"}</span></div>
      <p className={styles.muted}>Includes local disk and one public IPv4 address. Taxes and extra storage cost more. Plan credits may apply.</p>
      <dl><dt>{vm.cliAccess ? "Access" : "SSH user"}</dt><dd>{vm.cliAccess ? "Paired computer" : vm.username}</dd><dt>Allowed source</dt><dd>{vm.sshCidr}</dd><dt>Lifetime</dt><dd>{vm.forSeconds ? `${duration(vm.forSeconds)} from approval, including setup time` : "Until you delete it"}</dd></dl>
      {vm.expiresAt && vm.phase !== "deleted" ? <p>Scheduled deletion: <strong>{new Date(vm.expiresAt).toLocaleString()}</strong></p> : null}
      {vm.failure ? <p role="status" className={styles.error}>{vm.failure}</p> : null}
      {writable && vm.phase === "drafted" ? <>
        {vm.cliAccess ? <details><summary>Paired device fingerprint</summary><code className={styles.key}>{vm.deviceFingerprint}</code></details> : <details><summary>Review SSH public key</summary><code className={styles.key}>{vm.sshPublicKey}</code></details>}
        <p>{vm.forSeconds ? "Billing starts when you approve. At expiry, Canter permanently deletes the server and its local data." : "Billing starts when you approve and continues until deletion is verified, even while the server is stopped."}</p>
        <button className={styles.primary} disabled={!canApprove} onClick={() => void act("approve")}>{pending ? "Submitting…" : "Approve and create VPS"}</button>
      </> : null}
      {vm.phase === "ready" && !vm.deleteRequested ? <>
        {!vm.cliAccess ? <>
          <h3>Connect</h3><code className={styles.key}>ssh {vm.username}@{vm.address}</code>
          <p className={styles.muted}>Use the private key matching your public key.</p>
        </> : null}
        <details><summary>Server fingerprint</summary><code className={styles.key}>{vm.hostFingerprint}</code></details>
      </> : null}
      {deleteControl}
      {vm.phase === "deleted" ? <p>Removal verified. This server no longer has an active compute allocation.</p> : null}
    </>}
  </section>;
}

"use client";

import Link from "next/link";
import { useEffect, useState, type ReactNode } from "react";
import { canterFetch } from "@/lib/canter-api";
import { serverSizeName } from "@/lib/studio-create";
import { cost, duration, serverStep, validServerId, type VPS } from "@/lib/vps";
import { ArrowLeft, ArrowRight, Check, ChevronDown, CircleCheck, Copy, LoaderCircle } from "./ui-icons";
import { MachinePreview, ServerProgress } from "./machine-sheet";
import sheet from "./machine-sheet.module.css";
import styles from "./vps-review.module.css";
import setup from "./vps-setup.module.css";

export function Command({ text, terminal = false }: { text: string; terminal?: boolean }) {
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
    <div className={terminal ? setup.terminal : styles.command}>
      {terminal && <span aria-hidden="true">$</span>}
      <code>{text}</code>
      <button type="button" data-copied={status === "Copied" || undefined} aria-label={`Copy ${text}`} title={status === "Copied" ? status : "Copy command"} onClick={() => void copy()}>
        {terminal ? (status === "Copied" ? <Check /> : <Copy />) : (status === "Copied" ? status : "Copy")}
      </button>
    </div>
    <span role="status" className={!status || status === "Copied" ? "sr-only" : styles.muted}>{status}</span>
  </>;
}

export function InstallCLI({ terminal = false }: { terminal?: boolean }) {
  async function revealCommand(details: HTMLDetailsElement) {
    if (!details.open) return;
    // Wait for the disclosure to reach its full height before measuring the scroll.
    await Promise.allSettled(details.getAnimations({ subtree: true }).map(animation => animation.finished));
    if (!details.open || !details.isConnected) return;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    details.scrollIntoView({ block: "nearest", behavior: reduced ? "instant" : "smooth" });
  }
  return <details className={terminal ? setup.install : undefined}
    onToggle={terminal ? event => void revealCommand(event.currentTarget) : undefined}>
    <summary>Install or update the CLI {terminal && <ChevronDown />}</summary>
    <p className={styles.muted}>Use Canter CLI 0.4.0 or later. This installs the latest release on macOS or Linux.</p>
    <Command terminal={terminal} text="curl -fsSL https://canter.dev/install | sh" />
  </details>;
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
  return <form className={setup.confirm} onSubmit={event => { event.preventDefault(); void pair(); }}>
    <label>Terminal code
      <input autoComplete="off" autoCapitalize="none" spellCheck={false} required pattern="[a-fA-F0-9]{8}"
        maxLength={8} value={code} placeholder="········" aria-invalid={!!error}
        onChange={event => { setCode(event.target.value); setError(""); }} />
    </label>
    {error ? <p role="alert" className={styles.error}>{error}</p> : null}
    <button className={setup.primary} disabled={busy || code.length !== 8}>{busy ? "Checking…" : "Pair and review price"} <ArrowRight /></button>
  </form>;
}

function ServerFacts({ vm }: { vm: VPS }) {
  return <dl className={setup.facts}>
    {(vm.needsDevice || vm.os) && <div><dt>Image</dt><dd>{vm.needsDevice ? "Ubuntu 24.04 LTS" : vm.os}</dd></div>}
    {vm.expiresAt && vm.phase !== "deleted"
      ? <div><dt>Deletes at</dt><dd>{new Date(vm.expiresAt).toLocaleString()}</dd></div>
      : <div><dt>Lifetime</dt><dd>{vm.forSeconds ? `${duration(vm.forSeconds)} from approval, including setup` : "Until you delete it"}</dd></div>}
    {!vm.needsDevice && <>
      <div><dt>Allowed source</dt><dd className={setup.address}>{vm.sshCidr}</dd></div>
      {vm.cliAccess ? <div><dt>Access</dt><dd>
        {vm.deviceFingerprint ? <details>
          <summary>Paired computer<span className="sr-only"> fingerprint</span> <ChevronDown /></summary>
          <div className={setup.fingerprint}>Device fingerprint<code>{vm.deviceFingerprint}</code></div>
        </details> : "Paired computer"}
      </dd></div> : <div><dt>SSH user</dt><dd>{vm.username}</dd></div>}
    </>}
    {vm.phase === "ready" && vm.hostFingerprint && <div>
      <dt>Server key</dt>
      <dd><details>
        <summary>View fingerprint <ChevronDown /></summary>
        <code className={setup.fingerprint}>{vm.hostFingerprint}</code>
      </details></dd>
    </div>}
  </dl>;
}

function Price({ vm }: { vm: VPS }) {
  return <details className={setup.quote}>
    <summary>
      <span>Price</span>
      <span className={setup.price}>
        <strong>{cost(vm.estimatedCents ?? vm.monthlyCents)}</strong>
        <span className={setup.period}>{vm.forSeconds ? `estimated for ${duration(vm.forSeconds)}` : "per 720 hours"}&nbsp;<ChevronDown /></span>
        <span className="sr-only">Price details</span>
      </span>
    </summary>
    <p>Local disk and one public IPv4 address are included. Taxes and extra storage cost more. Plan credits may apply.</p>
  </details>;
}

function ConnectCommand({ id }: { id: string }) {
  return validServerId.test(id)
    ? <Command terminal text={`canter vps connect ${id}`} />
    : <p role="alert">Invalid server ID.</p>;
}

type SetupProps = {
  vm: VPS;
  base: string;
  writable: boolean;
  canApprove: boolean;
  pending: boolean;
  onPaired: (next: VPS) => void;
  approve: () => void;
  feedback: ReactNode;
  deleteControl: ReactNode;
};

export function StudioVPS({ vm, base, writable, canApprove, pending, onPaired, approve, feedback, deleteControl }: SetupProps) {
  const pairingLink = writable && !!vm.needsDevice && new URLSearchParams(window.location.hash.slice(1)).has("key");
  const { name: step, title } = serverStep(vm, pairingLink);
  const pairing = step === "pair" || step === "confirm";
  const ready = step === "ready";
  const starting = step === "status" && (vm.phase === "queued" || vm.phase === "creating");
  const review = step === "review";
  const configuring = pairing || (review && vm.cliAccess);
  const size = serverSizeName(vm) ?? "Custom";
  return <section className={setup.page} aria-label="VPS review" data-step={step}>
    <Link href="/app/vps" className={setup.back}><ArrowLeft /> All servers</Link>
    <div className={setup.stage}>
      <div className={sheet.sheet}>
        <MachinePreview kind="vps" title={vm.name} detail={[size, vm.region].filter(Boolean).join(" · ")}
          machine={step === "removed" ? undefined : vm} ready={ready}
          paired={configuring ? review : undefined} />
        <div className={setup.body}>
          <h1 aria-live="polite">
            <span key={title}>{title}</span>
            {starting && <LoaderCircle className={setup.starting} aria-hidden="true" size={22} />}
            {ready && <CircleCheck className={setup.ready} aria-hidden="true" size={23} />}
          </h1>
          {configuring && <ServerProgress step={pairing ? 1 : 2} />}
          <div key={step} className={setup.step}>
            {feedback}
            {vm.failure && <p role="alert" className={styles.error}>{vm.failure}</p>}
            {pairing ? <>
              <p className={setup.intro}>{!writable ? "An owner or operator can pair this server." : step === "confirm"
                ? "Only use the code from your own terminal. This computer will have administrator access. Pairing won’t start the server."
                : "Run this in your terminal, then enter the code in the tab that opens."}</p>
              {writable && (step === "confirm"
                ? <Pair vm={vm} base={base} onPaired={onPaired} />
                : <ConnectCommand id={vm.id} />)}
              {writable && step === "pair" && <InstallCLI terminal />}
              <details className={setup.configuration}>
                <summary>Server details <ChevronDown /></summary>
                <ServerFacts vm={vm} />
              </details>
            </> : step === "removed" ? <p className={setup.intro}>Canter verified the removal of <strong>{vm.name}</strong>. There is no active allocation.</p> : <>
              {starting && <p className={setup.awaiting}>Your connection command will appear here when the server is ready.</p>}
              {ready && vm.cliAccess && <p className={setup.intro}>Connect from your paired computer on the approved network.</p>}
              {ready && vm.cliAccess && <ConnectCommand id={vm.id} />}
              {ready && vm.cliAccess && <InstallCLI terminal />}
              {ready && !vm.cliAccess && <details className={setup.legacy}>
                <summary>Connection details <ChevronDown /></summary>
                <p>Use the private key you chose for this server.</p>
                <code>ssh {vm.username}@{vm.address}</code>
              </details>}
              <Price vm={vm} />
              <ServerFacts vm={vm} />
              {review && !vm.cliAccess && writable && <details className={setup.legacy}>
                <summary>Review SSH public key <ChevronDown /></summary>
                <code>{vm.sshPublicKey}</code>
              </details>}
              {review && <>
                <p className={setup.billing}>{vm.forSeconds
                  ? "Billing starts on approval. At expiry, Canter permanently deletes this server and its local data."
                  : "You’re billed from approval until deletion is confirmed, even if you stop the server."}</p>
                {writable ? <button className={setup.primary} disabled={!canApprove} onClick={approve}>
                  {pending ? "Submitting…" : "Approve and create VPS"} <ArrowRight />
                </button> : <p className={setup.billing}>An owner or operator can approve this server.</p>}
              </>}
              {deleteControl}
            </>}
          </div>
        </div>
      </div>
    </div>
  </section>;
}

"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useRef, useState } from "react";
import { CanterAPIError, canterFetch } from "@/lib/canter-api";
import {
  compatibleSandboxSizes, formatMiB, freeTime, sandboxDesktopEligible, sandboxHourlyCents,
  type Sandbox, type SandboxCreateSource, type SandboxListResponse,
} from "@/lib/sandboxes";
import { workBase, useWrenResource } from "@/lib/wren-work";
import { useWorkspace } from "./workspace-context";
import { useRequestScope } from "./use-request-scope";
import { CanterSelect } from "./canter-select";
import { MachinePreview } from "./machine-sheet";
import { ResourceDialog } from "./resource-dialog";
import { Box } from "./ui-icons";
import SandboxEnvironmentFields, { emptyEnvironmentDraft, parseSandboxEnvironmentDraft } from "./sandbox-environment-fields";
import styles from "./resource-dialog.module.css";

type Props = {
  workspaceId: string;
  catalog: SandboxListResponse;
  source?: SandboxCreateSource;
  onClose: () => void;
};

export function SandboxCreateDialog(props: Props) {
  const { data, resources, retry } = useWorkspace();
  const { workspaceId, catalog, onClose, source } = props;
  const products = resources.products;
  const off = data.products?.some(product => product.id === "sandboxes" && !product.enabled);
  // A personal workspace can explicitly opt into its first free machine.
  // Organization-wide changes stay in Settings.
  const offer = useWrenResource<{ available: boolean }>(off && !source && catalog.enabled
    ? workBase(workspaceId) + "/sandboxes/free-offer" : "");
  const reason = !catalog.enabled ? "New sandboxes are unavailable on this server."
    : products.error ? <>Couldn’t load workspace settings. <button type="button" onClick={retry}>Retry</button></>
    : !products.loaded || offer.loading ? "Checking availability…"
    : offer.error ? <>Couldn’t check availability. <button type="button" onClick={offer.refresh}>Retry</button></>
    : off && !offer.data?.available ? <>An owner can turn on Sandboxes in <Link href="/app/settings/products">Settings → Products</Link>.</>
    : null;
  if (reason) return <ResourceDialog icon={Box} title="New sandbox" onClose={onClose}><p role="status">{reason}</p></ResourceDialog>;
  return <SandboxForm {...props} enableOnCreate={!!off} />;
}

function SandboxForm({ workspaceId, catalog: initialCatalog, source, onClose, enableOnCreate }: Props & { enableOnCreate: boolean }) {
  // Background refreshes must not change the machine or price under an open form.
  const [catalog] = useState(initialCatalog);
  const { signal } = useRequestScope();
  const { retry } = useWorkspace();
  const router = useRouter();
  const sizes = compatibleSandboxSizes(catalog.sizes ?? [], source?.diskGiB ?? 0)
    .filter(size => !enableOnCreate || size.free);
  const preferred = sizes.find(size => size.id === source?.sourceSize) ?? sizes.find(size => size.free) ?? sizes[0];
  const [name, setName] = useState("");
  const [size, setSize] = useState(preferred?.id ?? "");
  const [desktop, setDesktop] = useState(false);
  const [environment, setEnvironment] = useState(emptyEnvironmentDraft);
  const [submitted, setSubmitted] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const pendingRef = useRef(false);
  const locked = submitted !== null;
  const selected = sizes.find(entry => entry.id === size);
  const usage = catalog.freeUsage;
  const exhausted = selected?.free && usage && !usage.unlimited && usage.usedSeconds >= usage.limitSeconds;
  const canUseDesktop = sandboxDesktopEligible(selected);
  const disabled = pending || locked;

  async function submit() {
    const requestSignal = signal();
    if (pendingRef.current || requestSignal.aborted) return;
    pendingRef.current = true;
    setPending(true);
    setError("");
    try {
      // An ambiguous response can be retried without allocating a second machine.
      const body = submitted ?? JSON.stringify({
        name: name.trim(), size, desktop: canUseDesktop && desktop,
        ...(enableOnCreate && { enableIfNeeded: true }),
        ...(source?.templateId ? { templateId: source.templateId, templateVersion: source.templateVersion } : { snapshotId: source?.snapshotId }),
        idempotencyKey: crypto.randomUUID(),
        environment: parseSandboxEnvironmentDraft(environment, !!source),
      });
      setSubmitted(body);
      const created = await canterFetch<Sandbox>(workBase(workspaceId) + "/sandboxes", {
        method: "POST", body, signal: requestSignal,
      });
      if (requestSignal.aborted) return;
      if (!created.id) throw new Error("Check your sandbox list before trying again.");
      if (enableOnCreate) retry();
      router.push("/app/sandboxes/" + encodeURIComponent(created.id));
    } catch (cause) {
      if (requestSignal.aborted) return;
      if (cause instanceof CanterAPIError && [400, 403, 409, 422, 429].includes(cause.status)) setSubmitted(null);
      setError(cause instanceof Error ? cause.message : "Couldn’t create the sandbox.");
      pendingRef.current = false;
      setPending(false);
    }
  }

  const action = pending ? "Creating…" : locked ? "Retry request" : enableOnCreate ? "Enable and create" : "Create sandbox";
  return <ResourceDialog icon={Box} title="New sandbox" onClose={onClose} onSubmit={submit}
    preview={<MachinePreview kind="sandboxes" title={name.trim() || "Sandbox"} machine={selected}
      detail={canUseDesktop && desktop ? "Linux desktop" : "Linux"} />}
    pending={pending} action={action} error={error} disabled={!locked && (!name.trim() || !selected || !!exhausted)}>
    {source && <p>Start with a copy of {source.label}.</p>}
    <label className={styles.field}>Name
      <input name="name" value={name} onChange={event => setName(event.target.value)}
        maxLength={80} placeholder="storefront-preview" autoComplete="off" required disabled={disabled} />
    </label>
    <div className={styles.field}>Machine
      <CanterSelect inline value={size} ariaLabel="Machine" className={styles.select} disabled={disabled || !sizes.length}
        onChange={next => {
          setSize(next);
          if (!sandboxDesktopEligible(sizes.find(entry => entry.id === next))) setDesktop(false);
        }}
        options={sizes.map(entry => ({ value: entry.id,
          label: entry.vcpus + " vCPU · " + formatMiB(entry.memoryMiB) + " RAM · " + entry.diskGiB + " GiB disk",
          description: entry.free ? "Free" : sandboxHourlyCents(entry.monthlyCents),
        }))} />
    </div>
    {!selected ? <p role="status">No compatible machine available.</p> :
      <div className={styles.price} aria-live="polite">
        <strong>{selected.free ? "Free" : sandboxHourlyCents(selected.monthlyCents)}</strong>
        <small>{selected.free ? usage?.unlimited ? "Unlimited hours" : usage ? freeTime(usage.limitSeconds - usage.usedSeconds) + " left this month" : ""
          : "Saved storage billed separately"}</small>
      </div>}
    {enableOnCreate && <p>This turns on Sandboxes in your personal workspace.</p>}
    {canUseDesktop && <label className={styles.check}><input type="checkbox" checked={desktop}
      onChange={event => setDesktop(event.target.checked)} disabled={disabled} />Include a graphical desktop</label>}
    <SandboxEnvironmentFields workspaceId={workspaceId} draft={environment} onChange={setEnvironment} restoring={!!source} disabled={disabled} />
    {locked && !pending && <p>Retry uses the same request. Check the sandbox list before you{" "}
      <button type="button" onClick={() => { setSubmitted(null); setError(""); }}>edit as a new request</button>.</p>}
  </ResourceDialog>;
}

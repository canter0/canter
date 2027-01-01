"use client";

import { useRouter } from "next/navigation";
import { useId, useRef, useState, type CSSProperties, type FormEvent } from "react";
import { canterFetch, CanterAPIError } from "@/lib/canter-api";
import { serverDraft, serverLifetimes, serverSizes } from "@/lib/studio-create";
import { workBase } from "@/lib/wren-work";
import { CanterSelect } from "./canter-select";
import { ResourceDialog } from "./resource-dialog";
import { MachinePreview, ServerProgress, type Configuration } from "./machine-sheet";
import { Server } from "./ui-icons";
import { useRequestScope } from "./use-request-scope";
import styles from "./resource-dialog.module.css";

export function VPSCreateDialog({ workspaceId, pairing, regions = [], onClose }: {
  workspaceId: string; pairing: boolean; regions?: string[]; onClose: () => void;
}) {
  const router = useRouter();
  const sizeId = useId();
  const { signal } = useRequestScope();
  const lock = useRef(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [lifetime, setLifetime] = useState(0);
  const [preset, setPreset] = useState("Medium");
  const [editingSize, setEditingSize] = useState(false);
  const size = editingSize ? "Custom" : preset;
  const [customDraft, setCustom] = useState<Configuration | null>(null);
  const index = serverSizes.findIndex(entry => entry.name === preset);
  const custom = customDraft ?? serverSizes[index];
  const selected = editingSize ? custom : serverSizes[index];
  const [selectedRegion, setRegion] = useState<string>();
  const region = selectedRegion ?? regions[0] ?? "";

  if (!pairing) return <ResourceDialog icon={Server} title="New VPS" onClose={onClose}>
    <p>CLI pairing is unavailable. An administrator needs to enable it before you can create a VPS.</p>
  </ResourceDialog>;

  async function submit(event: FormEvent<HTMLFormElement>) {
    const requestSignal = signal();
    if (lock.current || requestSignal.aborted) return;
    const form = new FormData(event.currentTarget);
    const text = (field: string) => String(form.get(field) ?? "");
    let draft;
    try {
      draft = serverDraft({
        name: text("name"), size, region, forSeconds: lifetime,
        custom: size === "Custom" ? {
          vcpus: Number(text("cpu")), memoryMiB: Number(text("ram")) * 1024, diskGiB: Number(text("disk")),
        } : undefined,
      }, regions);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Check the server details.");
      return;
    }
    lock.current = true;
    setPending(true);
    setError("");
    try {
      const server = await canterFetch<{ id: string }>(workBase(workspaceId) + "/vps", {
        method: "POST", signal: requestSignal, body: JSON.stringify(draft),
      });
      if (requestSignal.aborted) return;
      if (!server.id) throw new Error();
      router.push("/app/vps/" + encodeURIComponent(server.id) + "?workspace=" + encodeURIComponent(workspaceId));
    } catch (cause) {
      if (requestSignal.aborted) return;
      setError(cause instanceof CanterAPIError ? cause.message : "Couldn’t confirm the draft. Check the VPS list before retrying.");
      lock.current = false;
      setPending(false);
    }
  }

  return <ResourceDialog icon={Server} title="New VPS" onClose={onClose} onSubmit={submit}
    preview={<MachinePreview kind="vps" title={name.trim() || size} detail={name.trim() ? `${size} · Ubuntu 24.04 LTS` : "Ubuntu 24.04 LTS"} machine={selected} />}
    progress={<ServerProgress step={0} />}
    action={pending ? "Preparing…" : "Continue to pairing"} pending={pending} error={error}>
    <label className={styles.field}>Name
      <input name="name" value={name} onChange={event => setName(event.target.value)} placeholder="api-staging" disabled={pending} maxLength={48} autoCapitalize="none" autoComplete="off" spellCheck={false} required />
    </label>
    <div>
      <div className={styles.sizeLabel}>Size
        <button type="button" onClick={() => setEditingSize(current => !current)} disabled={pending}>
          {size === "Custom" ? "Use preset" : "Custom"}
        </button>
      </div>
      {size === "Custom" ? <div className={styles.row}>
        <label className={styles.field}>vCPUs<input type="number" name="cpu" defaultValue={custom.vcpus} min="1" max="32" required disabled={pending}
          onChange={e => setCustom({ ...custom, vcpus: Number(e.target.value) })} /></label>
        <label className={styles.field}>RAM (GiB)<input type="number" name="ram" defaultValue={custom.memoryMiB / 1024} min="0.5" step="0.5" max="128" required disabled={pending}
          onChange={e => setCustom({ ...custom, memoryMiB: Number(e.target.value) * 1024 })} /></label>
        <label className={styles.field}>Disk (GiB)<input type="number" name="disk" defaultValue={custom.diskGiB} min="10" max="2048" required disabled={pending}
          onChange={e => setCustom({ ...custom, diskGiB: Number(e.target.value) })} /></label>
      </div> : <div className={styles.sizes} role="radiogroup" aria-label="Size"
        style={{ "--index": index, "--column": index % 3, "--row": Math.floor(index / 3) } as CSSProperties}>
        {serverSizes.map(machine => <label key={machine.name}>
          <input type="radio" name="size" value={machine.name} checked={machine.name === size}
            aria-describedby={sizeId + machine.name}
            disabled={pending} onChange={() => setPreset(machine.name)} />
          <span>{machine.name}</span>
          <small hidden id={sizeId + machine.name}>{machine.vcpus} vCPU, {machine.memoryMiB / 1024} GiB RAM, {machine.diskGiB} GiB disk</small>
        </label>)}
      </div>}
    </div>
    <div className={styles.options}>
      <div className={styles.field}>Region
        {regions.length > 1 ? <CanterSelect inline className={styles.select} ariaLabel="Region" disabled={pending} value={region}
          onChange={setRegion} options={regions.map(code => ({ value: code, label: code }))} />
          : <span className={styles.fixedValue}>{regions[0] ?? "Automatic"}</span>}
      </div>
      <div className={styles.field}>Lifetime
        <CanterSelect inline className={styles.select} ariaLabel="Lifetime" disabled={pending} value={lifetime}
          onChange={value => setLifetime(Number(value))} options={serverLifetimes} />
      </div>
    </div>
    <p>{lifetime > 0 ? "At expiry, Canter deletes this server and its data." : "Pair with the CLI to see the price before you create the server."}</p>
  </ResourceDialog>;
}

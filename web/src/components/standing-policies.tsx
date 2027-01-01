"use client";
import { useWorkspace } from "./workspace-context";
import { CanterSelect } from "./canter-select";
import { policyBounds, policyExpiry } from "@/lib/policy-presentation";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import { AppShell } from "@/components/app-shell";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./detail-page.module.css";
import { canterFetch, agentIsConnected, type ChangeDetail, type Installation, type StandingPolicy, type StandingPolicyEnvelope } from "@/lib/canter-api";

function unique(values: Array<string | undefined>) {
  return [...new Set(values.filter((value): value is string => Boolean(value)))].sort();
}

export function StandingPolicies({ system, fromChange }: { system: string; fromChange?: string }) {
  const { data } = useWorkspace();
  const workspaceId = data?.workspace.id;
  return <AppShell active="System" context={`${system} / policies`} pageTitle={`${system} policies`}>
    <section className={styles.page}><div className={styles.inner}>
      <header className={styles.header}>
        <div>
          <Link href={`/app/system/${encodeURIComponent(system)}`} className={styles.link}>← {system}</Link>
          <h1>Standing policies</h1>
          <p>Allow a connected agent to make specific changes without asking each time.</p>
        </div>
      </header>
      {workspaceId && <PolicyList key={JSON.stringify([workspaceId, system, fromChange])}
        base={`/workspaces/${encodeURIComponent(workspaceId)}/systems/${encodeURIComponent(system)}`}
        workspaceId={workspaceId} fromChange={fromChange} />}
    </div></section>
  </AppShell>;
}

type Snapshot = { policies: StandingPolicy[]; installations: Installation[]; change: ChangeDetail | null };

function PolicyList({ base, workspaceId, fromChange }: { base: string; workspaceId: string; fromChange?: string }) {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [failure, setFailure] = useState("");
  const [refresh, setRefresh] = useState(0);
  const [result, setResult] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const init = { signal: controller.signal };
    void Promise.all([
      canterFetch<{ policies: StandingPolicy[] | null }>(`${base}/policies`, init),
      fromChange ? canterFetch<{ installations: Installation[] | null }>(`/installations?workspaceId=${encodeURIComponent(workspaceId)}`, init) : null,
      fromChange ? canterFetch<ChangeDetail>(`${base}/changes/${encodeURIComponent(fromChange)}`, init) : null,
    ]).then(([list, agents, change]) => {
      if (init.signal.aborted) return;
      if (list.policies !== null && !Array.isArray(list.policies)) throw new Error("Couldn’t read the policy list.");
      setSnapshot({ policies: list.policies ?? [], installations: agents?.installations?.filter(agentIsConnected) ?? [], change });
    }).catch(cause => {
      if (!init.signal.aborted) setFailure(cause instanceof Error ? cause.message : "Couldn’t load policies.");
    });
    return () => controller.abort();
  }, [workspaceId, base, fromChange, refresh]);

  function reload(message: string) {
    setSnapshot(null);
    setResult(message);
    setFailure("");
    setRefresh(n => n + 1);
  }
  return <>
    {result && <p role="status" className={styles.notice}>{result}</p>}
    {failure ? <p role="alert" className={styles.error}>{failure} <button onClick={() => reload(result)}>Retry</button></p>
      : snapshot ? <PolicyDetails {...snapshot} base={base} reload={reload} />
      : <p role="status" className={styles.empty}>Checking standing policies…</p>}
  </>;
}

function PolicyDetails({ policies, installations, change, base, reload }: Snapshot & { base: string; reload: (message: string) => void }) {
  const scale = change?.plan?.scale;
  const [installationId, setInstallationId] = useState(installations[0]?.id ?? "");
  const [name, setName] = useState("bounded-release");
  const [hours, setHours] = useState("2");
  const [maxCost, setMaxCost] = useState(String(Math.max(0, change?.plan?.impact?.monthlyCostDeltaCents ?? 0)));
  const [scaleMin, setScaleMin] = useState(String(scale ? Math.min(scale.fromReplicas, scale.toReplicas) : 1));
  const [scaleMax, setScaleMax] = useState(String(scale ? Math.max(scale.fromReplicas, scale.toReplicas) : 1));
  const [pending, setPending] = useState("");
  const [confirmRevoke, setConfirmRevoke] = useState("");
  const [error, setError] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const invalid = policyBounds(hours, maxCost, scale ? [scaleMin, scaleMax] : undefined);
  const valid = name.trim() && !Object.values(invalid).some(Boolean) && installations.some(item => item.id === installationId && agentIsConnected(item));
  const active = policies.filter(item => !item.revokedAt && Date.parse(item.expiresAt) > now);

  useEffect(() => {
    const next = Math.min(...policies.map(item => item.revokedAt ? 0 : Date.parse(item.expiresAt)).filter(time => time > now));
    if (!Number.isFinite(next)) return;
    const tick = () => setNow(Date.now());
    const timer = setTimeout(tick, Math.max(10, Math.min(next - Date.now(), next - now <= 60000 ? 1000 : 30000)));
    window.addEventListener("focus", tick);
    return () => { clearTimeout(timer); window.removeEventListener("focus", tick); };
  }, [policies, now]);

  const envelope = useMemo<StandingPolicyEnvelope | null>(() => {
    if (!change || !installationId) return null;
    return {
      allowedInstallationIds: [installationId],
      affectedServices: unique(change.plan?.impact?.affectedServices ?? []),
      operationKinds: unique(change.operations?.map((operation) => operation.kind) ?? []),
      availability: unique([change.plan?.impact?.availability]),
      data: unique([change.plan?.impact?.data]),
      allowedReversibility: unique(change.operations?.map((operation) => operation.reversibility) ?? []),
      maxAdditionalMonthlyCostCents: Number(maxCost),
      maxOperations: change.operations?.length ?? 0,
      scaleLimits: change.plan?.scale ? { [change.plan.scale.service]: { min: Number(scaleMin), max: Number(scaleMax) } } : undefined,
      maxScaleDurationSeconds: change.plan?.scale?.leaseSeconds || undefined,
      allowPermanentScale: Boolean(change.plan?.scale && !change.plan.scale.leaseSeconds),
    };
  }, [change, installationId, maxCost, scaleMin, scaleMax]);

  const derived: Array<[string, string]> = change && envelope ? [
    ["Services", envelope.affectedServices.join(", ")],
    ["Operations", envelope.operationKinds.join(", ")],
    ["Availability", envelope.availability.join(", ")],
    ["Data", envelope.data.join(", ")],
    ["Reversibility", envelope.allowedReversibility.join(", ")],
  ] : [];
  if (scale) {
    derived.push(
      ["Capacity", `${scale.fromReplicas} → ${scale.toReplicas} replicas`],
      ["Duration", scale.leaseSeconds ? `${scale.leaseSeconds} seconds, then restore ${scale.restoreToReplicas}` : "Permanent"],
    );
  }

  async function submit(submittedAt: number, policy?: StandingPolicy) {
    if (pending) return;
    if (policy && (confirmRevoke !== policy.id || Date.parse(policy.expiresAt) <= submittedAt)) return;
    if (!policy && (!valid || !envelope || !change)) return;
    setPending(policy ? "revoke" : "create");
    setError("");
    try {
      const path = `${base}/policies`;
      if (policy) await canterFetch(`${path}/${encodeURIComponent(policy.id)}/revoke`, { method: "POST" });
      else await canterFetch(path, {
        method: "POST",
        body: JSON.stringify({
          name: name.trim(), envelope,
          description: `Derived from Change ${change?.id}. Permits only the displayed server-generated envelope.`,
          expiresAt: new Date(submittedAt + Number(hours) * 3600000).toISOString(),
        }),
      });
      reload(policy ? "Policy revoked." : "Policy created.");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn’t save this change.");
      setPending("");
    }
  }

  return <>
    <section className={styles.section}>
      <h2>Policies<small>{active.length} active · {policies.length} total</small></h2>
      {policies.length ? <ul className={styles.list}>{policies.map(policy => {
        const limits = Object.entries(policy.envelope.scaleLimits ?? {}).map(([service, range]) => `${service} ${range.min}–${range.max}`).join(", ");
        const confirm = confirmRevoke === policy.id;
        const current = active.includes(policy);
        return <li key={policy.id}>
          <div>{policy.name}
            <small>{limits || policy.envelope.operationKinds?.join(", ")} · ${(policy.envelope.maxAdditionalMonthlyCostCents / 100).toFixed(2)} USD/month max</small>
            <small>Revision {policy.systemRevision} · <span className={styles.mono}>{policy.digest.slice(0, 16)}</span></small>
          </div>
          <div className={styles.buttons} onBlur={event => {
            if (confirm && !event.currentTarget.contains(event.relatedTarget)) setConfirmRevoke("");
          }} onKeyDown={event => {
            if (event.key === "Escape" && confirm) {
              event.currentTarget.querySelector("button")?.focus();
              setConfirmRevoke("");
            }
          }}>
            <time className={styles.stepPhase} data-tone={current ? "good" : undefined} dateTime={policy.revokedAt || policy.expiresAt} title={new Date(policy.revokedAt || policy.expiresAt).toLocaleString()}>
              {policyExpiry(policy.expiresAt, now, policy.revokedAt)}
            </time>
            {current && <button disabled={!!pending} onClick={event => {
              if (confirm) void submit(Date.now(), policy);
              else { event.currentTarget.focus(); setConfirmRevoke(policy.id); }
            }} className={styles.textButton} data-confirm={confirm}>{confirm ? "Confirm revoke" : "Revoke"}</button>}
            {current && confirm && <button disabled={!!pending} className={styles.textButton} onClick={() => setConfirmRevoke("")}>Cancel</button>}
          </div>
        </li>;
      })}</ul> : <p className={styles.empty}>No standing policies for this system.</p>}
    </section>
    {error && <p role="alert" className={styles.error}>{error}</p>}
    {change && !envelope ? <p className={styles.notice}><Link href="/app/agents" className={styles.link}>Connect an agent</Link> to create a policy for this change.</p> : change && envelope ? <div className={`${styles.grid} ${styles.spaced}`}>
          <section className={styles.section}><h2>Derived from change<small className={styles.mono}>{change.id}</small></h2>
            <dl className={styles.rows}>{derived.map(([key, value]) => <div key={key}><dt>{key}</dt><dd>{value || "—"}</dd></div>)}</dl>
          </section>
          <section className={styles.section}><h2>Your bounds</h2>
            <div className={styles.fields}>
              <label><span>Policy name</span><input value={name} onChange={(event) => setName(event.target.value)} /></label>
              <div><span className={styles.fieldLabel}>Allowed installation</span><CanterSelect ariaLabel="Allowed installation" value={installationId} onChange={setInstallationId}
                options={installations.map(item => ({ value: item.id, label: item.name, description: item.harness }))} /></div>
              {scale && <>
                <div className={styles.pair}>
                  <label><span>Minimum replicas</span><input type="number" min={1} aria-invalid={!!invalid.replicas} value={scaleMin} onChange={event => setScaleMin(event.target.value)} /></label>
                  <label><span>Maximum replicas</span><input type="number" min={1} aria-invalid={!!invalid.replicas} value={scaleMax} onChange={event => setScaleMax(event.target.value)} /></label>
                </div>
                {invalid.replicas && <span role="alert">{invalid.replicas}</span>}
              </>}
              <label><span>Additional monthly cost ceiling (USD cents)</span><input type="number" min={0} aria-invalid={!!invalid.cents} value={maxCost} onChange={event => setMaxCost(event.target.value)} /></label>
              {invalid.cents && <span role="alert">{invalid.cents}</span>}
              <label><span>Expires after (hours)</span><input type="number" min={1} max={8760} aria-invalid={!!invalid.hours} value={hours} onChange={event => setHours(event.target.value)} /></label>
              {invalid.hours && <span role="alert">{invalid.hours}</span>}
              <button onClick={() => void submit(Date.now())} disabled={!!pending || !valid} className={styles.primary}>{pending === "create" ? "Creating…" : "Create policy"}</button>
            </div>
          </section>
        </div> : <p className={styles.notice}>Start a policy from a proposed change. <Link href="/app/changes" className={styles.link}>Choose a change<WorkspaceIcon name="right" width="14" height="14" /></Link></p>}
  </>;
}

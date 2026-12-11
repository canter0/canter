"use client";
import { useCallback, useEffect, useRef, useState } from "react";
import { SettingsShell } from "@/components/settings-shell";
import { CanterSelect } from "@/components/canter-select";
import { useWorkspace } from "@/components/workspace-context";
import { canterFetch, relativeTime } from "@/lib/canter-api";
import { auditActionPhrase, type AuditEvent } from "@/lib/audit";
import styles from "@/components/settings.module.css";

const activityOptions = [{ value: "", label: "All activity" }, { value: "access", label: "Access changes" }];

export default function AuditSettingsPage() {
  const { data, error } = useWorkspace();
  const [category, setCategory] = useState("");
  const base = data ? `/workspaces/${encodeURIComponent(data.workspace.id)}/audit` : "";
  return <SettingsShell active="Audit log" title="Audit log" description="Who did what in this organization.">
    {error ? <p className={styles.notice} role="alert">{String(error)}</p> : null}
    <div className={styles.form}><label>Activity <CanterSelect ariaLabel="Activity" value={category} onChange={setCategory} options={activityOptions} /></label></div>
    {base ? <AuditList key={`${base}:${category}`} base={base} category={category} /> : null}
  </SettingsShell>;
}

function AuditList({ base, category }: { base: string; category: string }) {
  const [events, setEvents] = useState<AuditEvent[] | null>(null);
  const [cursor, setCursor] = useState("");
  const [busy, setBusy] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [failedRequest, setFailedRequest] = useState<{ before: string; append: boolean } | null>(null);
  const controller = useRef<AbortController | null>(null);
  const load = useCallback(async (before: string, append: boolean, signal?: AbortSignal) => {
    const params = new URLSearchParams({ limit: "50" });
    if (before) params.set("before", before);
    if (category) params.set("category", category);
    try {
      const page = await canterFetch<{ events: AuditEvent[]; nextCursor?: string }>(`${base}?${params}`, { signal });
      if (signal?.aborted) return;
      setCursor(page.nextCursor ?? "");
      setEvents(current => append ? [...(current ?? []), ...page.events] : page.events);
      setFailedRequest(null);
      setLoadError("");
    } catch (cause) { if (!signal?.aborted) { setFailedRequest({ before, append }); setLoadError(cause instanceof Error ? cause.message : "Couldn’t load the audit log."); } }
    finally { if (!signal?.aborted) setBusy(false); }
  }, [base, category]);
  useEffect(() => { const current = new AbortController(); controller.current = current; queueMicrotask(() => { if (!current.signal.aborted) void load("", false, current.signal); }); return () => current.abort(); }, [load]);
  function retryOrAppend(before: string, append: boolean) {
    setBusy(true);
    void load(before, append, controller.current?.signal);
  }
  return <>
    {loadError ? <p className={styles.notice} role="alert">{loadError} <button className={styles.button} disabled={busy} onClick={() => retryOrAppend(failedRequest?.before ?? "", failedRequest?.append ?? false)}>Retry</button></p> : null}
    <section className={styles.section}><div className={styles.card}>
      {events === null ? <div className={styles.row}>Loading…</div> : events.length === 0 ? <div className={styles.row}>{category === "access" ? "No access changes recorded yet." : "Nothing recorded yet."}</div> : events.map(event => <div className={styles.row} key={event.id}>
        <div className={styles.rowLabel}>
          <h3><strong>{event.actor.displayName || event.actor.id}</strong>{event.actor.kind === "agent" ? <span className={styles.badge}>{event.actor.harness ? `${event.actor.harness} agent` : "agent"}</span> : null} {auditActionPhrase(event.action)} <span className={styles.muted}>{event.subjectLabel ?? event.subject}</span></h3>
          <p>{event.occurredAt ? (relativeTime(event.occurredAt) === "now" ? "just now" : `${relativeTime(event.occurredAt)} ago`) : ""}</p>
        </div>
      </div>)}
      {cursor ? <div className={styles.row}><button className={styles.button} disabled={busy} onClick={() => retryOrAppend(cursor, true)}>{busy ? "Loading…" : "Load more"}</button></div> : null}
    </div></section>
  </>;
}

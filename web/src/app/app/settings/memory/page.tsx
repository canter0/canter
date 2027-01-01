"use client";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { SettingsShell, SettingRow } from "@/components/settings-shell";
import { useWorkspace } from "@/components/workspace-context";
import { canterFetch } from "@/lib/canter-api";
import styles from "@/components/settings.module.css";

type MemoryEntry = { id: string; title: string; content: string; revision: number; createdAt: string; updatedAt: string };

export default function MemorySettingsPage() {
  const { data, error } = useWorkspace();
  const writer = data?.workspace.role === "owner" || data?.workspace.role === "operator";
  return <SettingsShell active="Memory" title="Memory" description="Shared notes agents see as organization background.">
    {error ? <p className={styles.notice} role="alert">{String(error)}</p> : null}
    {data ? <OrganizationNotes key={data.workspace.id} base={`/workspaces/${encodeURIComponent(data.workspace.id)}/memory`} writer={writer} />
      : !error && <p role="status">Loading notes…</p>}
  </SettingsShell>;
}

function OrganizationNotes({ base, writer }: { base: string; writer: boolean }) {
  const [entries, setEntries] = useState<MemoryEntry[] | null>(null);
  const [loadError, setLoadError] = useState("");
  const [revision, setRevision] = useState(0);
  const load = () => { setLoadError(""); setRevision(value => value + 1); };
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    void canterFetch<{ memory: MemoryEntry[] | null }>(base, { signal }).then(({ memory }) => {
      if (!signal.aborted) setEntries(memory ?? []);
    }).catch(cause => {
      if (!signal.aborted) setLoadError(cause instanceof Error ? cause.message : "Couldn’t load organization notes.");
    });
    return () => controller.abort();
  }, [base, revision]);
  return <>
    {loadError ? <p className={styles.notice} role="alert">{loadError} <button className={styles.button} onClick={load}>Retry</button></p> : null}
    <section className={styles.section}><h2>Organization notes</h2>
      {!writer ? <p className={styles.muted}>You have read-only access to this organization.</p> : null}
      {writer ? <MemoryEditor onSaved={entry => { setEntries(current => entry ? [entry, ...(current ?? [])] : current); load(); }} base={base} /> : null}
      {entries === null && !loadError ? <p className={styles.muted} role="status">Loading notes…</p> : null}
      {entries && <div className={styles.card}>
        {entries.length === 0 ? <SettingRow title="No notes yet" description="Notes written here appear as shared background in agent conversations.">{null}</SettingRow> : entries.map(entry => <MemoryRow key={entry.id} entry={entry} base={base} writer={writer} onDeleted={() => { setEntries(current => current?.filter(item => item.id !== entry.id) ?? null); load(); }} onSaved={entry => setEntries(current => (current ?? []).map(item => item.id === entry.id ? entry : item))} />)}
      </div>}
    </section>
  </>;
}

function MemoryEditor({ base, entry, onSaved, onCancel }: { base: string; entry?: MemoryEntry; onSaved: (entry: MemoryEntry | null) => void; onCancel?: () => void }) {
  const [title, setTitle] = useState(entry?.title ?? "");
  const [content, setContent] = useState(entry?.content ?? "");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function save(event: FormEvent) {
    event.preventDefault();
    if (pending) return;
    setPending(true); setError("");
    try {
      const saved = await canterFetch<MemoryEntry>(entry ? `${base}/${encodeURIComponent(entry.id)}` : base, { method: entry ? "PATCH" : "POST", body: JSON.stringify({ title, content, ...(entry ? { baseRevision: entry.revision } : {}) }) });
      onSaved(saved);
      if (!entry) { setTitle(""); setContent(""); }
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "Couldn’t save this note.";
      setError(message.toLowerCase().includes("conflict") ? "Someone else edited this; reload." : message);
    } finally { setPending(false); }
  }
  return <form className={entry ? `${styles.form} ${styles.noteEditor}` : styles.form} aria-label={entry ? "Edit note" : "New note"} onSubmit={save}>
    {entry && <h3>Edit note</h3>}
    <label>Title<input autoFocus={!!entry} required maxLength={120} value={title} onChange={event => setTitle(event.target.value)} placeholder="Deploy process" /></label>
    <label>Note<textarea required maxLength={4000} value={content} onChange={event => setContent(event.target.value)} /></label>
    {error ? <p className={styles.error} role="alert">{error}</p> : null}
    <div className={styles.actions}><button className={styles.primary} disabled={pending || !title.trim() || !content.trim()}>{pending ? "Saving…" : entry ? "Save" : "Add note"}</button>{onCancel ? <button type="button" className={styles.button} onClick={onCancel}>Cancel</button> : null}</div>
  </form>;
}

function MemoryRow({ entry, base, writer, onSaved, onDeleted }: { entry: MemoryEntry; base: string; writer: boolean; onSaved: (entry: MemoryEntry) => void; onDeleted: () => void }) {
  const [editing, setEditing] = useState(false);
  const editButton = useRef<HTMLButtonElement>(null);
  function closeEditor() {
    setEditing(false);
    requestAnimationFrame(() => editButton.current?.focus({ preventScroll: true }));
  }
  const [confirm, setConfirm] = useState(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function remove() {
    if (pending) return;
    setPending(true); setError("");
    try { await canterFetch(`${base}/${encodeURIComponent(entry.id)}`, { method: "DELETE", body: JSON.stringify({ baseRevision: entry.revision }) }); onDeleted(); }
    catch (cause) {
      const message = cause instanceof Error ? cause.message : "Couldn’t delete this note.";
      setError(message.toLowerCase().includes("conflict") ? "Someone else edited this; reload." : message);
    } finally { setPending(false); }
  }
  if (editing) return <MemoryEditor base={base} entry={entry} onSaved={entry => { if (entry) onSaved(entry); closeEditor(); }} onCancel={closeEditor} />;
  return <SettingRow title={entry.title} description={entry.content}>{writer ? <span className={styles.actions}>
    <button ref={editButton} className={styles.button} disabled={pending} onClick={() => { setConfirm(false); setEditing(true); setError(""); }}>Edit</button>
    {confirm ? <button className={styles.button} disabled={pending} onClick={() => void remove()}>{pending ? "Deleting…" : "Confirm delete"}</button> : <button className={styles.button} onClick={() => setConfirm(true)}>Delete</button>}
    {confirm ? <button className={styles.button} onClick={() => setConfirm(false)}>Cancel</button> : null}
    {error ? <span role="alert">{error}</span> : null}
  </span> : null}</SettingRow>;
}

"use client";

import Link from "next/link";
import { WorkspaceGlass } from "./workspace-glass";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { canterFetch } from "@/lib/canter-api";
import { ProviderIcon } from "./provider-icon";
import { WorkspaceIcon } from "./workspace-icon";
import { useDialog } from "./use-dialog";
import palette from "./conversation-search.module.css";
import styles from "./github-repositories.module.css";

import type { GitHubRepositoryResult } from "@/lib/github-connection";

const connectionErrors: Record<string, string> = {
  access_denied: "GitHub connection was cancelled. You can try again or use a public repository link.",
  session_expired: "Your connection request expired. Please try again.",
  access_restricted: "You no longer have access to this workspace.",
  repository_access_required: "GitHub repository access is needed to list your repositories. Please reconnect and grant access.",
  provider_unavailable: "GitHub connection is not configured on this server.",
  connection_failed: "GitHub could not be connected. Please try again.",
};

export function GitHubPickerButton({ attached, onOpen }: { attached?: boolean; onOpen: () => void }) {
  return <button type="button" className={styles.trigger} data-glass-host aria-haspopup="dialog" onClick={onOpen}>
    <WorkspaceGlass surface="selection" />
    <ProviderIcon provider="github" />
    {attached ? "Change repository" : "Choose a repository"}
    <WorkspaceIcon name="chevron" width="14" height="14" />
  </button>;
}

type PickerProps = {
  workspaceId: string;
  settingsHref: string;
  result?: string;
  initialFilter?: string;
  busy: boolean;
  onAttach: (repository: string) => void;
  onClose: () => void;
};

export function GitHubRepositories({ workspaceId, settingsHref, result, initialFilter, busy, onAttach, onClose }: PickerProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const close = useDialog(dialog);
  const search = useRef<HTMLInputElement>(null);
  const link = useRef<HTMLInputElement>(null);
  const closeButton = useRef<HTMLButtonElement>(null);
  const [expanded, setExpanded] = useState(false);
  const optionsId = useId();
  const [data, setData] = useState<GitHubRepositoryResult | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [retry, setRetry] = useState(0);
  const [filterInput, setFilter] = useState<string>();
  const filter = filterInput ?? initialFilter ?? "";
  const [repository, setRepository] = useState("");
  const base = `/workspaces/${encodeURIComponent(workspaceId)}/github`;

  useEffect(() => {
    const controller = new AbortController();
    canterFetch<GitHubRepositoryResult>(`${base}/repositories`, { signal: controller.signal }).then(value => {
      if (!controller.signal.aborted) { setData(value); setError(""); }
    }).catch(cause => { if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Could not load repositories."); });
    return () => controller.abort();
  }, [base, retry]);

  useEffect(() => {
    const refresh = () => setRetry(value => value + 1);
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, []);

  async function more() {
    if (!data || loading) return;
    setLoading(true);
    try {
      const value = await canterFetch<GitHubRepositoryResult>(`${base}/repositories?page=${data.page + 1}`);
      setData({ ...value, repositories: value.connection.connected ? [...new Map([...data.repositories, ...value.repositories].map(repo => [repo.full_name, repo])).values()] : [] });
      setError("");
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Could not load more repositories."); }
    finally { setLoading(false); }
  }
  function attach(repository: string) {
    if (!busy && !loading) close(() => onAttach(repository));
  }
  function submit(event: FormEvent) {
    event.preventDefault();
    const value = repository.trim().replace(/^@/, "").replace(/^https:\/\/github\.com\//, "").replace(/\/$/, "").replace(/\.git$/, "");
    if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(value) || value.includes("..") || value.length > 200) { setError("Enter a GitHub link or owner/repository."); return; }
    attach(value);
  }
  const connection = data?.connection;
  const repos = data?.repositories.filter(repo => repo.full_name.toLowerCase().includes(filter.toLowerCase())) ?? [];
  const connected = connection?.connected && !connection.reconnect;
  const showOptions = expanded || !connected;
  const failure = result && Object.hasOwn(connectionErrors, result) ? connectionErrors[result] : undefined;

  useEffect(() => {
    // The search field mounts after the connection check. Leave focus alone
    // if the user has already moved to another control.
    if (connected && document.activeElement === closeButton.current) search.current?.focus({ preventScroll: true });
  }, [connected]);

  return <dialog ref={dialog} data-glass-host className={`dashboard-theme ${palette.dialog} ${styles.dialog}`} aria-label="Choose a repository" onCancel={event => { event.preventDefault(); close(onClose); }} onClick={event => { if (event.target === event.currentTarget) close(onClose); }}>
    <WorkspaceGlass surface="frost" />
    <div className={palette.searchBar}>
      <ProviderIcon provider="github" />
      {connected ? <label className={palette.inputWrap}>
        <input ref={search} type="search" aria-label="Filter repositories" placeholder="Find a repository…" value={filter} onChange={event => setFilter(event.target.value)} onKeyDown={event => {
          if (event.key === "ArrowDown") {
            event.preventDefault();
            dialog.current?.querySelector<HTMLButtonElement>('[data-repo]:not(:disabled)')?.focus();
          }
        }} />
      </label> : <h2 className={styles.heading}>Choose a repository</h2>}
      <button ref={closeButton} className={palette.close} aria-label="Close repository picker" onClick={() => close(onClose)}><WorkspaceIcon name="close" width="16" height="16" /></button>
    </div>
    <div className={styles.body}>
      {failure && <p className={styles.error} role="alert">{failure}</p>}
      {!data && !error && <p className={styles.muted} role="status">Checking GitHub connection…</p>}
      {connection && !connected && (connection.enabled ?
        <Link href={settingsHref} className={styles.connect}>
          <WorkspaceIcon name="settings" width="19" height="19" />
          <span>{connection.reconnect ? "Reconnect GitHub" : "Connect GitHub"}<small>Settings → Connections</small></span>
          <WorkspaceIcon name="chevron" width="16" height="16" />
        </Link> : <p className={styles.muted}>GitHub is unavailable here. You can still attach a public repository.</p>)}
      {connected && <>
        <div className={styles.repositories} onKeyDown={event => {
          if (!(event.target instanceof HTMLButtonElement) || !["ArrowDown","ArrowUp"].includes(event.key)) return;
          event.preventDefault();
          const next = event.key === "ArrowDown" ? event.target.nextElementSibling : event.target.previousElementSibling;
          if (next instanceof HTMLButtonElement) next.focus();
          else if (event.key === "ArrowUp") search.current?.focus();
        }}>
          {repos.map(repo => <button data-repo disabled={busy || loading} key={repo.full_name} className={styles.repository} onClick={() => attach(repo.full_name)}>
            <WorkspaceIcon name={repo.private ? "lock" : "folder"} width="17" height="17" />
            <span><strong>{repo.full_name}</strong><small>{repo.private ? "Private" : "Public"} · {repo.default_branch}</small>{repo.description && <p>{repo.description}</p>}</span>
            <WorkspaceIcon name="plus" width="16" height="16" />
          </button>)}
        </div>
        {!repos.length && <p className={styles.muted}>{filter ? "No matching repositories in this list." : "No repositories shared yet."}</p>}
        {data?.hasMore && <button disabled={loading} className={styles.secondary} onClick={() => void more()}>{loading ? "Loading…" : "Load more repositories"}</button>}
      </>}
      {error && <p className={styles.error} role="alert">{error} <button onClick={() => { setRetry(value => value + 1); setError(""); }}>Try again</button></p>}
      {busy && <p className={styles.muted} role="status">Sending your message…</p>}
    </div>
    <section className={styles.options} id={optionsId} hidden={!showOptions || (!data && !error)} aria-label="Repository options">
      <form className={styles.linkForm} onSubmit={submit}>
        <label htmlFor={`${optionsId}-link`}>{connected ? "Repository link" : "Public repository link"}</label>
        <div>
          <input ref={link} id={`${optionsId}-link`} aria-label="Use a repository link" placeholder="https://github.com/owner/repo" autoComplete="off" autoCapitalize="none" spellCheck={false} value={repository} onChange={event => setRepository(event.target.value)} maxLength={240} disabled={busy} />
          <button type="submit" aria-label="Attach repository" disabled={busy || loading || !repository.trim()}><WorkspaceIcon name="plus" width="18" height="18" /></button>
        </div>
      </form>
    </section>
    {connected && <div className={styles.accountActions}>
      <button type="button" aria-expanded={expanded} aria-controls={optionsId} onClick={() => {
        setExpanded(!expanded);
        if (!expanded) requestAnimationFrame(() => link.current?.focus());
      }}>Use a link</button>
      <button disabled={loading} onClick={() => setRetry(value => value + 1)}>Refresh</button>
      <Link href={settingsHref} title={connection.login ? `Connected as ${connection.login}` : undefined}>Manage access <WorkspaceIcon name="chevron" width="13" height="13" /></Link>
    </div>}
  </dialog>;
}

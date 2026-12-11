"use client";

import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { canterFetch } from "@/lib/canter-api";
import { ProviderIcon } from "./provider-icon";
import { WorkspaceIcon } from "./workspace-icon";
import { useDialog } from "./use-dialog";
import palette from "./conversation-search.module.css";
import styles from "./github-repositories.module.css";

import { githubConnectURL, type GitHubConnection as Connection } from "@/lib/github-connection";
type Repository = { full_name: string; description: string; private: boolean; default_branch: string };
type Result = { connection: Connection; repositories: Repository[]; page: number; hasMore: boolean };
const connectionErrors: Record<string, string> = {
  access_denied: "GitHub connection was cancelled. You can try again or use a public repository link.",
  session_expired: "Your connection request expired. Please try again.",
  access_restricted: "You no longer have access to this workspace.",
  repository_access_required: "GitHub repository access is needed to list your repositories. Please reconnect and grant access.",
  provider_unavailable: "GitHub connection is not configured on this server.",
  connection_failed: "GitHub could not be connected. Please try again.",
};

export function GitHubRepositories({ workspaceId, conversationId, result, busy, onDeploy, onClose, sendError }: { workspaceId: string; conversationId?: string; result?: string; busy: boolean; onDeploy: (repository: string) => Promise<void>; onClose: () => void; sendError: string }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const close = useDialog(dialog, 'input[type="search"]');
  const [expanded, setExpanded] = useState(false);
  const optionsId = useId();
  const [data, setData] = useState<Result | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [retry, setRetry] = useState(0);
  const [filter, setFilter] = useState("");
  const [repository, setRepository] = useState("");
  const base = `/workspaces/${encodeURIComponent(workspaceId)}/github`;
  const next = conversationId ? `/app/conversations/${encodeURIComponent(conversationId)}` : "/app";
  const connectURL = githubConnectURL(data?.connection, workspaceId, next);

  useEffect(() => {
    const controller = new AbortController();
    canterFetch<Result>(`${base}/repositories`, { signal: controller.signal }).then(value => {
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
      const value = await canterFetch<Result>(`${base}/repositories?page=${data.page + 1}`);
      setData({ ...value, repositories: value.connection.connected ? [...new Map([...data.repositories, ...value.repositories].map(repo => [repo.full_name, repo])).values()] : [] });
      setError("");
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Could not load more repositories."); }
    finally { setLoading(false); }
  }
  async function disconnect() {
    if (loading || busy) return;
    setLoading(true);
    try {
      const connection = await canterFetch<Connection>(base, { method: "DELETE" });
      setData({ connection, repositories: [], hasMore: false, page: 1 }); setError("");
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Could not disconnect GitHub."); }
    finally { setLoading(false); }
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    let value = repository.trim().replace(/^@/, "").replace(/^https:\/\/github\.com\//, "").replace(/\/$/, "").replace(/\.git$/, "");
    if (!/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(value) || value.includes("..")) { setError("Enter a GitHub link or owner/repository."); return; }
    value = value.slice(0, 200);
    setError(""); await onDeploy(value);
  }
  const connection = data?.connection;
  const repos = data?.repositories.filter(repo => repo.full_name.toLowerCase().includes(filter.toLowerCase())) ?? [];
  const showOptions = expanded || !connection?.connected;
  return <dialog ref={dialog} className={`dashboard-theme ${palette.dialog} ${styles.dialog}`} aria-label="Choose a repository" onCancel={event => { event.preventDefault(); close(onClose); }} onClick={event => { if (event.target === event.currentTarget) close(onClose); }}>
    <div className={palette.searchBar}><ProviderIcon provider="github" />
      {connection && !connection.connected ? <h2 className={styles.heading}>Choose a repository</h2> : <label className={palette.inputWrap}><input type="search" aria-label="Filter repositories" placeholder="Find a repository…" value={filter} onChange={event => setFilter(event.target.value)} onKeyDown={event => { if (event.key === "ArrowDown") { event.preventDefault(); dialog.current?.querySelector<HTMLButtonElement>('[data-repo]:not(:disabled)')?.focus(); } }} /></label>}
      {connection?.connected && <button className={palette.close} aria-label="Repository options" title="Repository options" aria-expanded={expanded} aria-controls={optionsId} onClick={() => setExpanded(value => !value)}><WorkspaceIcon className={styles.chevron} name="down" width="16" height="16" /></button>}
      <button className={palette.close} aria-label="Close repository picker" onClick={() => close(onClose)}><WorkspaceIcon name="close" width="16" height="16" /></button>
    </div>
    <div className={styles.body}>
    <p className={styles.description}>{connection?.connected ? `Choose a repository · ${connection.login}` : "Connect GitHub or use a public repository link."}</p>
    {result && connectionErrors[result] ? <p className={styles.error} role="alert">{connectionErrors[result]}</p> : null}
    {!data && !error ? <p className={styles.muted} role="status">Checking GitHub connection…</p> : null}
    {connection && !connection.connected ? <div className={styles.connect}>
      {connection.enabled ? <a className={styles.primary} href={connectURL}><ProviderIcon provider="github" />{connection.reconnect ? "Reconnect GitHub" : "Connect GitHub"}<WorkspaceIcon name="external" width="15" height="15" /></a> : <p className={styles.error}>GitHub connection is not configured on this server. You can still use a public repository below.</p>}
      {connection.reconnect ? <p className={styles.muted}>Your saved connection needs to be renewed.</p> : null}
      {connection.enabled ? <p className={styles.permission}>{connection.appEnabled ? "Authorize Canter, then select private repositories it can read. Public repositories are also available. Access is read-only." : "GitHub requests repository access, including write permission. Canter uses this connection to read your source for deployment."}</p> : null}
    </div> : null}
    {connection?.connected ? <>
      <div className={styles.repositories} onKeyDown={event => {
        if (!(event.target instanceof HTMLButtonElement) || !["ArrowDown","ArrowUp"].includes(event.key)) return;
        event.preventDefault();
        const next = event.key === "ArrowDown" ? event.target.nextElementSibling : event.target.previousElementSibling;
        if (next instanceof HTMLButtonElement) next.focus();
        else if (event.key === "ArrowUp") dialog.current?.querySelector<HTMLInputElement>('input[type="search"]')?.focus();
      }}>{repos.map(repo => <button data-repo disabled={busy || loading} key={repo.full_name} className={styles.repository} onClick={() => void onDeploy(repo.full_name)}><WorkspaceIcon name="folder" width="17" height="17" /><span><strong>{repo.full_name}</strong><small>{repo.private ? "Private" : "Public"} · {repo.default_branch}</small>{repo.description ? <p>{repo.description}</p> : null}</span><WorkspaceIcon name="chevron" width="16" height="16" /></button>)}</div>
      {!repos.length ? <p className={styles.muted}>{filter ? "No matching repositories in this list." : "No repositories are available to this GitHub connection."}</p> : null}
      {data?.hasMore ? <button disabled={loading} className={styles.secondary} onClick={() => void more()}>{loading ? "Loading…" : "Load more repositories"}</button> : null}
    </> : null}
    {error ? <p className={styles.error} role="alert">{error} <button onClick={() => { setRetry(value => value + 1); setError(""); }}>Try again</button></p> : null}
    {sendError && <p className={styles.error} role="alert">{sendError}</p>}
    {busy ? <p className={styles.muted} role="status">Canter is working. You can choose a repository when it finishes.</p> : null}
    </div>
    <section className={styles.options} id={optionsId} hidden={!showOptions || (!data && !error)} aria-label="Repository options">
      <form className={styles.linkForm} onSubmit={event => void submit(event)}><label htmlFor={`${optionsId}-link`}>Use a repository link</label><div><input id={`${optionsId}-link`} placeholder="https://github.com/owner/repository" autoComplete="off" autoCapitalize="none" spellCheck={false} value={repository} onChange={event => setRepository(event.target.value)} maxLength={240} disabled={busy} /><button type="submit" aria-label="Deploy repository" disabled={busy || !repository.trim()}><WorkspaceIcon name="arrow" width="18" height="18" /></button></div></form>
      {connection?.connected && <div className={styles.accountActions}>{connection.installUrl ? <a href={connection.installUrl} target="_blank" rel="noopener noreferrer">Select repositories ↗</a> : null}<button disabled={loading} onClick={() => setRetry(value => value + 1)}>Refresh</button><a href={connectURL}>{connection.provider === "github" && connection.appEnabled ? "Switch to GitHub App" : "Reconnect"}</a><button disabled={loading || busy} onClick={() => void disconnect()}>Disconnect</button></div>}
    </section>
  </dialog>;
}

"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useWorkspace } from "./workspace-context";
import { canterFetch } from "@/lib/canter-api";
import { githubChatReturn, githubConnectURL, type GitHubConnection } from "@/lib/github-connection";
import { authError, type AuthProviders } from "@/lib/auth";
import { ProviderIcon } from "./provider-icon";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./settings.module.css";
import { WrenAppAccounts } from "./wren-app-accounts";
import {useWrenResource,workBase} from "@/lib/wren-work";

function useAuthProviders() {
  const [data, setData] = useState<AuthProviders | null>(null);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let cancelled = false;
    const callbackError = authError(new URLSearchParams(window.location.search).get("error") ?? "");
    canterFetch<AuthProviders>("/auth/providers").then(result => { if (!cancelled) { setData(result); setError(callbackError); } }).catch(() => { if (!cancelled) setError("Could not load sign-in connections."); });
    return () => { cancelled = true; };
  }, [attempt]);
  return { data, error, retry: () => setAttempt(value => value + 1) };
}

function useRepositoryConnection() {
  const { data: workspace } = useWorkspace();
  const workspaceId = workspace?.workspace.id;
  const resource=useWrenResource<GitHubConnection>(workspaceId?`${workBase(workspaceId)}/github`:"");
  return { workspace, connection:resource.data, error:resource.error?"Could not load repository connection.":"", retry:resource.refresh };
}

function ConnectionError({ error, onRetry }: { error: string; onRetry: () => void }) {
  if (!error) return null;
  return <div role="alert" className="mt-4 rounded-lg border border-[#624040] bg-[#291f1f] p-4 leading-5 text-[#e5b3b3]"><p>{error}</p><button type="button" className="mt-2 min-h-8 underline underline-offset-4" onClick={onRetry}>Retry</button></div>;
}

export function SignInAccounts() {
  const { data, error, retry } = useAuthProviders();
  return <div>
    {!data && !error ? <p role="status" className="py-4 text-sm text-[var(--muted)]">Loading sign-in connections…</p> : null}
    {data?.providers.map(provider => <div key={provider.id} className="flex h-14 items-center justify-between"><span>{provider.id === "google" ? "Google" : "GitHub"}</span>{provider.connected ? <span className="text-[var(--muted)]">Connected</span> : provider.enabled ? <a href={`/api/canter/auth/oauth/${provider.id}?mode=link&next=%2Fapp%2Faccount%2Fconnections`} className="rule-link">Connect ↗</a> : <span className="text-[var(--muted)]">Unavailable</span>}</div>)}
    <ConnectionError error={error} onRetry={retry} />
  </div>;
}

export function RepositoryAccess() {
  const { workspace, connection, error, retry } = useRepositoryConnection();
  const chat = githubChatReturn(useSearchParams());
  const [confirm, setConfirm] = useState(false);
  const [disconnecting, setDisconnecting] = useState(false);
  const [disconnectError, setDisconnectError] = useState("");
  const connected = connection?.connected && !connection.reconnect;
  const useApp = connected && connection.appEnabled && connection.provider === "github";
  const connectLabel = useApp ? "Switch to GitHub App" : connected || connection?.reconnect ? "Reconnect" : "Connect GitHub";
  const manage = connection?.provider === "github-app" ? connection.installUrl : "https://github.com/settings/applications";

  async function disconnect() {
    if (!workspace || disconnecting) return;
    setDisconnecting(true);
    setDisconnectError("");
    try {
      await canterFetch(`${workBase(workspace.workspace.id)}/github`, { method: "DELETE" });
      retry();
      setConfirm(false);
    } catch {
      setDisconnectError("Couldn’t disconnect GitHub. Please try again.");
    } finally {
      setDisconnecting(false);
    }
  }

  return <div className={styles.githubAccess}>
    <div className={styles.githubRow}>
      <ProviderIcon provider="github" />
      <div className={styles.rowLabel}>
        <h3>{connection?.provider === "github-app" ? "GitHub App" : "GitHub repositories"}</h3>
        <p>{connection?.reconnect ? "Reconnect to see your repositories." : connected ? `Connected as ${connection.login}` : "Access private repositories in chat."}</p>
        {connected && <p>Read-only in Canter · {connection.provider === "github-app" ? "Repositories selected in GitHub" : "Repositories available to your GitHub account"}</p>}
      </div>
      {connection?.enabled && workspace ? <a className={connected ? styles.button : styles.primary} href={githubConnectURL(connection, workspace.workspace.id, chat ?? "/app/account/connections")}>
        {connectLabel}<WorkspaceIcon name="external" width="14" height="14" />
      </a> : <span className={styles.muted}>{connection ? "Unavailable" : "Loading…"}</span>}
    </div>
    {connection?.enabled && !connected && <p className={styles.muted}>{connection.appEnabled ? "Choose which repositories Canter can read on GitHub." : "GitHub requests write permission. Canter uses this connection to read source files."}</p>}
    {(chat || connected || connection?.installUrl) && <div className={styles.githubLinks}>
      {chat && <Link href={`${chat}${chat.includes("?") ? "&" : "?"}github=picker`}><WorkspaceIcon className={styles.backIcon} name="right" width="15" height="15" />Back to chat</Link>}
      {connected && manage && <a href={manage} target="_blank" rel="noopener noreferrer">Manage access in GitHub ↗</a>}
      {!connected && !connection?.reconnect && connection?.installUrl && <a href={connection.installUrl} target="_blank" rel="noopener noreferrer">Select repositories in GitHub ↗</a>}
      {connected && !confirm && <button type="button" onClick={() => setConfirm(true)}>Disconnect</button>}
    </div>}
    {connected && confirm && <div className={styles.githubLinks}>
      <span>Remove your GitHub access from this workspace?</span>
      <button type="button" disabled={disconnecting} onClick={() => { setConfirm(false); setDisconnectError(""); }}>Cancel</button>
      <button className={styles.button} type="button" disabled={disconnecting} onClick={disconnect}>{disconnecting ? "Disconnecting…" : "Disconnect GitHub"}</button>
    </div>}
    {disconnectError && <p role="alert">{disconnectError}</p>}
    <ConnectionError error={error} onRetry={retry} />
  </div>;
}

export function AppAccountConnections() {
  const { data: workspace } = useWorkspace();
  const query = useSearchParams();
  const origin = query.get("conversation") ?? "";
  const accountId = workspace?.account.id ?? "";
  const workspaceId = workspace?.workspace.id ?? "";
  if (!workspace) return <p role="status" className="py-4 text-sm text-[var(--muted)]">Loading app connections…</p>;
  return <div>
    {/* Keyed by person and workspace so saved form state never leaks across accounts. */}
    <WrenAppAccounts key={`${accountId}:${workspaceId}`} bare workspaceId={workspaceId} target={null} />
    {origin ? <p className="mt-3"><Link className="rule-link" href={`/app/conversations/${encodeURIComponent(origin)}`}>Return to the conversation you came from</Link></p> : null}
  </div>;
}

export function ConnectedAccounts() {
  return <div>
    <p className="text-sm text-[var(--muted)]">Sign-in accounts</p>
    <SignInAccounts />
    <p className="mt-6 text-sm text-[var(--muted)]">Repository access</p>
    <RepositoryAccess />
  </div>;
}

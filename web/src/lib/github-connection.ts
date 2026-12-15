export type GitHubConnection = { enabled: boolean; connected: boolean; reconnect?: boolean; login?: string; provider?: string; appEnabled?: boolean; installUrl?: string };

export function githubConnectURL(connection: GitHubConnection | undefined | null, workspace: string, next: string) {
  return `/api/canter/auth/oauth/${connection?.appEnabled ? "github-app" : "github"}?${new URLSearchParams({ mode: "repository", workspace, next })}`;
}

// Only pass the chat identity and (for a typed shortcut) the cursor position.
// Draft text, filters and files stay in the scoped composer storage.
export function githubSettingsHref(conversationId?: string, draftTab?: string, mentionAt?: number) {
  const query = new URLSearchParams({ from: "github" });
  if (conversationId) query.set("chat", conversationId);
  else if (draftTab) query.set("draftTab", draftTab);
  if (mentionAt) query.set("githubAt", String(mentionAt));
  return `/app/account/connections?${query}#repositories`;
}

export function githubChatReturn(query: Pick<URLSearchParams, "get">) {
  if (query.get("from") !== "github") return null;
  const chat = query.get("chat");
  const tab = query.get("draftTab");
  if (chat !== null && !/^[a-z0-9_-]{1,160}$/i.test(chat)) return null;
  if (tab !== null && !/^[a-z0-9-]{1,80}$/i.test(tab)) return null;
  const path = chat ? `/app/conversations/${chat}` : "/app";
  const params = new URLSearchParams();
  if (!chat) {
    params.set("compose", "1");
    if (tab) params.set("draftTab", tab);
  }
  const at = query.get("githubAt");
  if (at && /^[1-9]\d{0,4}$/.test(at) && Number(at) <= 20000) params.set("githubAt", at);
  return params.size ? `${path}?${params}` : path;
}

export type GitHubRepositorySummary = { full_name: string; description: string; private: boolean; default_branch: string };
export type GitHubRepositoryResult = { connection: GitHubConnection; repositories: GitHubRepositorySummary[]; page: number; hasMore: boolean };

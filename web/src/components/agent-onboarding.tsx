"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import { CanterAPIError } from "@/lib/canter-api";
import { getSelectedWorkspace, type WorkspaceSelection } from "@/lib/workspace-selection";
import { parseAgentProvider, providerLabel, type AgentProvider } from "@/lib/agent-pairing";
import { AgentPairingFlow } from "./agent-pairing-flow";
import { AgentConnection } from "./agent-connection";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./agent-connection-dialog.module.css";

const providers: Array<{ id: AgentProvider; label: string; hint: string }> = [
  { id: "devin", label: "Devin", hint: "Use your current Devin conversation" },
  { id: "codex", label: "Codex", hint: "Use your current Codex session" },
  { id: "claude", label: "Claude Code", hint: "Use your current Claude Code session" },
];

export function AgentOnboarding() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const provider = parseAgentProvider(searchParams.get("provider"));
  const [selection, setSelection] = useState<WorkspaceSelection | null>(null);
  const [signedOut, setSignedOut] = useState(false);
  const [loadError, setLoadError] = useState("");

  useEffect(() => {
    let cancelled = false;
    getSelectedWorkspace().then(value => {
      if (!cancelled) setSelection(value);
    }).catch(cause => {
      if (cancelled) return;
      if (cause instanceof CanterAPIError && cause.status === 401) setSignedOut(true);
      else setLoadError(cause instanceof Error ? cause.message : "Canter could not load your workspace.");
    });
    return () => { cancelled = true; };
  }, []);

  function choose(next: AgentProvider) {
    router.replace(`/onboarding/agent?provider=${next}`);
  }

  const selfPath = provider ? `/onboarding/agent?provider=${provider}` : "/onboarding/agent";

  // Canter chat needs no pairing at all: the hosted operator works in the
  // workspace conversation directly.
  const canterChat = searchParams.get("provider") === "canter-chat";
  useEffect(() => {
    if (canterChat) router.replace("/app");
  }, [canterChat, router]);
  if (canterChat) return null;

  if (!provider) {
    return <>
      <div className="mt-12">
        <p className="meta">CHOOSE YOUR AGENT</p>
        <div className="mt-5 grid gap-3">
          {providers.map(choice => (
            <button key={choice.id} type="button" onClick={() => choose(choice.id)} className="flex items-center justify-between border border-[var(--rule)] px-5 py-4 text-left transition-colors hover:border-[var(--ink)]">
              <span><span className="block text-[16px]">{choice.label}</span><span className="mt-1 block text-[13px] text-[var(--muted)]">{choice.hint}</span></span>
              <WorkspaceIcon name="right" width="15" height="15" />
            </button>
          ))}
          <button type="button" onClick={() => router.replace("/onboarding/agent?provider=canter-chat")} className="flex items-center justify-between border border-[var(--rule)] px-5 py-4 text-left transition-colors hover:border-[var(--ink)]">
            <span><span className="block text-[16px]">Canter chat</span><span className="mt-1 block text-[13px] text-[var(--muted)]">Design and run infrastructure directly here</span></span>
            <WorkspaceIcon name="right" width="15" height="15" />
          </button>
        </div>
      </div>
      <details className="mt-10">
        <summary className="cursor-pointer text-[var(--muted)]">Already have a code?</summary>
        <AgentConnection />
      </details>
      <div className="mt-8"><Link href="/app" className="rule-link text-[var(--muted)]">Continue without an agent ↗</Link></div>
    </>;
  }

  if (signedOut) {
    return <>
      <div className="mt-12">
        <p className="meta">SIGN IN TO CONTINUE</p>
        <p className="mt-5 leading-6">Sign in to connect {providerLabel(provider)} to your workspace. Canter returns you to this step afterwards — nothing is lost.</p>
        <div className="mt-8 grid grid-cols-2 gap-3">
          <Link href={`/sign-in?next=${encodeURIComponent(selfPath)}`} className="flex h-11 items-center justify-center bg-[var(--ink)] text-[var(--paper)]">Sign in</Link>
          <Link href={`/create-account?next=${encodeURIComponent(selfPath)}`} className="flex h-11 items-center justify-center border border-[var(--ink)]">Create account</Link>
        </div>
        <button type="button" onClick={() => router.replace("/onboarding/agent")} className="rule-link mt-7 text-[var(--muted)]">← Choose a different agent</button>
      </div>
    </>;
  }

  if (!selection) {
    return <p role="status" className="mt-12 text-[var(--muted)]">{loadError || "Loading your workspace…"}</p>;
  }

  return <>
    <div className="mt-10">
      <button type="button" onClick={() => router.replace("/onboarding/agent")} className="rule-link text-[var(--muted)]">← {providerLabel(provider)}</button>
    </div>
    <div className={styles.embeddedSurface}>
      <AgentPairingFlow
        workspaceId={selection.workspace.id}
        defaultAuthority={selection.workspace.agentAuthority}
        provider={provider}
        resumePath={selfPath}
        embedded
        onConnected={() => undefined}
        onClose={() => router.replace("/onboarding/agent")}
      />
    </div>
  </>;
}

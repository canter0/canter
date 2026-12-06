"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import { CanterAPIError } from "@/lib/canter-api";
import { getSelectedWorkspace, type WorkspaceSelection } from "@/lib/workspace-selection";
import { StandbyOnboardingFlow } from "./standby-onboarding";
import { AgentConnection } from "./agent-connection";
import styles from "./agent-connection-dialog.module.css";

export function AgentOnboarding() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const provider = searchParams.get("provider");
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

  const selfPath = provider ? `/onboarding/agent?provider=${provider}` : "/onboarding/agent";

  // Canter chat needs no standby setup at all: the hosted operator works in
  // the workspace conversation directly.
  const canterChat = provider === "canter-chat";
  useEffect(() => {
    if (canterChat) router.replace("/app");
  }, [canterChat, router]);
  if (canterChat) return null;

  if (signedOut) {
    return <>
      <div className="mt-12">
        <p className="meta">SIGN IN TO CONTINUE</p>
        <p className="mt-5 leading-6">Sign in to set up your agent in your workspace. Canter returns you to this step afterwards — nothing is lost.</p>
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
    <div className={styles.embeddedSurface}>
      <StandbyOnboardingFlow
        workspaceId={selection.workspace.id}
        provider={provider === "claude" ? "claude" : null}
        embedded
        onDone={() => router.push("/app")}
      />
    </div>
    <details className="mt-10">
      <summary className="cursor-pointer text-[var(--muted)]">Already have a code?</summary>
      <AgentConnection />
    </details>
    <div className="mt-8"><Link href="/app" className="rule-link text-[var(--muted)]">Continue without an agent ↗</Link></div>
  </>;
}

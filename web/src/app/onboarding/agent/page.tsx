import type { Metadata } from "next";
import { Suspense } from "react";
import { AuthShell, AuthTitle } from "@/components/auth-shell";
import { AgentOnboarding } from "@/components/agent-onboarding";

export const metadata: Metadata = { title: "Connect an agent" };

export default function ConnectAgentPage() {
  return (
    <AuthShell>
      <AuthTitle title="Connect your agent." description="Choose the agent you already use — or start directly in Canter chat." />
      <Suspense><AgentOnboarding /></Suspense>
    </AuthShell>
  );
}

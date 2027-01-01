import type { Metadata } from "next";
import { AuthorizeAgent } from "@/components/authorize-agent";
import Link from "next/link";
import { AuthShell, AuthTitle } from "@/components/auth-shell";

export const metadata: Metadata = { title: "Authorize agent" };

export default async function AuthorizeAgentPage({ searchParams }: { searchParams: Promise<{ code?: string | string[] }> }) {
  const { code } = await searchParams;
  const requestCode = typeof code === "string" ? code.trim() : "";
  return (
    <AuthShell>
      {requestCode ? <AuthorizeAgent key={requestCode} code={requestCode} /> : <>
        <AuthTitle title="This link is incomplete." description="Open the full link from your agent or enter its connection code." />
        <Link className="mt-8 flex h-11 items-center justify-center bg-[var(--ink)] text-[var(--paper)]" href="/onboarding/agent">Enter connection code</Link>
      </>}
    </AuthShell>
  );
}

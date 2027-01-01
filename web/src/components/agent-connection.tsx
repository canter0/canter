"use client";

import { useRouter } from "next/navigation";
import { type FormEvent, useState } from "react";

export function AgentConnection() {
  const router = useRouter();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  function review(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    const data = new FormData(event.currentTarget);
    const code = String(data.get("code") ?? "").replace(/[\s-]/g, "").toUpperCase();
    if (!/^[A-Z0-9]{8}$/.test(code)) {
      setError("Enter the eight characters from your agent, for example ABCD-EFGH.");
      return;
    }
    const formatted = code.slice(0, 4) + "-" + code.slice(4);
    setPending(true);
    router.push(`/onboarding/authorize?code=${formatted}`);
  }

  return (
    <form onSubmit={review} className="mt-12">
      <label className="block border-y border-[var(--rule)] py-5">
        <span className="meta block">CONNECTION CODE</span>
        <div className="mt-3 flex items-center gap-4">
          <input name="code" required autoCapitalize="characters" autoComplete="one-time-code" spellCheck={false} placeholder="ABCD-EFGH" readOnly={pending} onChange={() => setError("")} aria-invalid={!!error}
            className="min-w-0 flex-1 rounded-lg border border-[var(--rule)] bg-white px-3 py-2.5 text-[16px]! uppercase tracking-[0.08em] placeholder:text-[var(--muted)]" />
          <span className="signal" />
        </div>
      </label>
      {error ? <p role="alert" className="mt-5 border-l-2 border-[var(--ink)] pl-4 leading-5">{error}</p> : null}
      <button disabled={pending} className="mt-8 h-11 w-full bg-[var(--ink)] text-[var(--paper)] disabled:opacity-60">{pending ? "Finding agent…" : "Review agent"}</button>
      <div className="mt-7 text-[var(--muted)]">Ask your agent to connect to Canter. Enter the one-time code it returns.</div>
    </form>
  );
}

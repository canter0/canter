"use client";

import { useRouter } from "next/navigation";
import { type FormEvent, useState } from "react";
import { canterFetch, CanterAPIError, type DeviceAuthorization } from "@/lib/canter-api";

export function AgentConnection() {
  const router = useRouter();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  async function review(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setError("");
    const data = new FormData(event.currentTarget);
    const code = String(data.get("code") ?? "").trim().toUpperCase();
    const reviewPath = `/onboarding/authorize?code=${encodeURIComponent(code)}`;
    try {
      await canterFetch<DeviceAuthorization>(`/device/authorizations/${encodeURIComponent(code)}`);
      // The review page renders the truthful state for pending, authorized,
      // denied, and expired requests alike; never second-guess it here.
      router.push(reviewPath);
    } catch (cause) {
      if (cause instanceof CanterAPIError && cause.status === 401) {
        // The review page owns the sign-in gate and returns here afterwards.
        router.push(reviewPath);
        return;
      }
      setError(cause instanceof Error ? cause.message : "Canter could not find that connection.");
      setPending(false);
    }
  }

  return (
    <form onSubmit={review} className="mt-8">
      <label className="block border-y border-[var(--rule)] py-5">
        <span className="meta block">CONNECTION CODE</span>
        <div className="mt-3 flex items-center gap-4">
          <input name="code" required autoCapitalize="characters" autoComplete="off" placeholder="XXXX-XXXX" className="min-w-0 flex-1 bg-transparent text-[16px] uppercase tracking-[0.08em] outline-none placeholder:text-[var(--muted)]" />
          <span className="signal" />
        </div>
      </label>
      {error ? <p role="alert" className="mt-5 border-l-2 border-[var(--ink)] pl-4 leading-5">{error}</p> : null}
      <button disabled={pending} className="mt-8 h-11 w-full bg-[var(--ink)] text-[var(--paper)] disabled:opacity-60">{pending ? "Finding agent…" : "Review agent"}</button>
      <div className="mt-7 text-[var(--muted)]">Your agent shows this one-time code after you give it Canter’s connection instructions.</div>
    </form>
  );
}

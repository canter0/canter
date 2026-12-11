"use client";

import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { LoginShell } from "./login-shell";
import { canterFetch, CanterAPIError } from "@/lib/canter-api";
import { requestSignOut, clearLocalSessionData, signOutUnconfirmedHref } from "@/lib/sign-out";
import { validCLIFlowID, trustedCallbackURL } from "@/lib/cli-activate-flow";

type Activation = { email: string; recentAuth: boolean; needsPersonalWorkspace: boolean };
type Approval = { requestId: string; status: string; checkoutUrl?: string; callbackUrl?: string };
type Phase =
  | "loading"      // confirming the browser session
  | "unavailable"  // the service has CLI sign-in disabled
  | "broken"       // the session check failed transiently
  | "entry"        // code entry for a fresh approval
  | "approving"    // automatic request approval in flight
  | "approve-error"// the automatic approval failed transiently
  | "working"      // bound request pending the card step; never left Canter
  | "redirecting"  // verified Checkout redirect in flight
  | "checking"     // returned from Checkout; reconciling the card
  | "card-canceled"// returned from Checkout with a cancel marker
  | "finishing"    // ready: handing the proof to the loopback or landing in /app
  | "ended";       // terminal denial/cancel/expiry/unresumable binding

// The active request survives the hosted card step through sessionStorage so a
// newer /cli/activate visit (for a different terminal login) can still resume
// this browser's open Stripe session on return.
const FLOW_STORAGE_KEY = "canter-cli-active-flow";
const STATUS_POLL_MS = 2000;
const MAX_STATUS_POLLS = 60;

function storedFlow(): string {
  try {
    const value = sessionStorage.getItem(FLOW_STORAGE_KEY) ?? "";
    return validCLIFlowID(value) ? value : "";
  } catch {
    return "";
  }
}

function persistFlow(id: string) {
  try { sessionStorage.setItem(FLOW_STORAGE_KEY, id); } catch { /* Storage can be unavailable. */ }
}

function clearStoredFlow() {
  try { sessionStorage.removeItem(FLOW_STORAGE_KEY); } catch { /* ignore */ }
}

// replaceFlow keeps the latest request in the URL so a transient reload
// resumes the same binding; it carries no secret.
function replaceFlow(id: string) {
  try { history.replaceState(null, "", `/cli/activate?flow=${encodeURIComponent(id)}`); } catch { /* ignore */ }
}

// safeContinuation preserves the flow across a sign-in redirect. Only the path
// plus the opaque parameters survive; nothing else is carried over.
function safeContinuation(flow: string, checkout: string) {
  const params = new URLSearchParams();
  if (flow) params.set("flow", flow);
  if (checkout) params.set("checkout", checkout);
  const query = params.toString();
  return `/cli/activate${query ? `?${query}` : ""}`;
}

// trustedCheckoutURL only redirects to Stripe Checkout over HTTPS: no other
// origin, no credentials, no nonstandard port.
function trustedCheckoutURL(raw: string): string | null {
  try {
    const url = new URL(raw);
    if (url.origin !== "https://checkout.stripe.com") return null;
    if (url.username || url.password || url.port) return null;
    return url.toString();
  } catch {
    return null;
  }
}

// bindingGone maps statuses that mean a resumed binding can never succeed.
function bindingGone(status: number): boolean {
  return status === 403 || status === 404 || status === 409 || status === 428;
}

export function CLIActivate({ flow, checkout, request }: { flow: string; checkout: string; request: string }) {
  const [phase, setPhase] = useState<Phase>("loading");
  const [email, setEmail] = useState("");
  const [needsPersonalWorkspace, setNeedsPersonalWorkspace] = useState(false);
  const [code, setCode] = useState("");
  const [requestId, setRequestId] = useState("");
  const [pendingCheckout, setPendingCheckout] = useState<string | null>(null);
  const [finishingCallback, setFinishingCallback] = useState("");
  const [error, setError] = useState("");
  const [end, setEnd] = useState<{ title: string; detail: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [pollEpoch, setPollEpoch] = useState(0);
  const cancelled = useRef(false);
  // The resume continuation keeps its own flow/checkout parameters; the
  // automatic handoff carries its opaque request reference; a bare visit is
  // the plain page.
  const continuation = useRef(
    flow || checkout ? safeContinuation(flow, checkout) : request ? `/cli/activate?request=${encodeURIComponent(request)}` : "/cli/activate",
  );

  const goSignIn = useCallback(() => {
    window.location.assign(`/sign-in?next=${encodeURIComponent(continuation.current)}`);
  }, []);

  // A signed-out visitor starting fresh goes through the normal signup; the
  // preserved continuation returns here once authenticated.
  const goCreate = useCallback(() => {
    window.location.assign(`/create-account?next=${encodeURIComponent(continuation.current)}`);
  }, []);

  const goReauth = useCallback(() => {
    window.location.assign(`/sign-in?reauth=1&next=${encodeURIComponent(continuation.current)}`);
  }, []);

  const endWith = useCallback((title: string, detail: string) => {
    clearStoredFlow();
    setEnd({ title, detail });
    setPhase("ended");
  }, []);

  const endUnresumable = useCallback(() => {
    endWith("This sign-in request can no longer be resumed.", "Run canter login again from your terminal to start a new request.");
  }, [endWith]);

  // applyStatus consumes one verified server response. autoOpen may follow a
  // verified Checkout URL, which is allowed only while the tab has never left
  // Canter; return/cancel resumes never auto-redirect.
  const applyStatus = useCallback((result: Approval, autoOpen: boolean): boolean => {
    if (!validCLIFlowID(result.requestId ?? "")) {
      endWith("The service returned an unexpected response.", "Run canter login again from your terminal to start a new request.");
      return true;
    }
    setRequestId(result.requestId);
    switch (result.status) {
      case "ready": {
        clearStoredFlow();
        // Automatic requests hand the one-time proof to the CLI's loopback
        // listener, which itself forwards to the dashboard; the proof is
        // validated to the literal loopback shape before any navigation.
        if (result.callbackUrl) {
          const callback = trustedCallbackURL(result.callbackUrl);
          if (!callback) {
            endWith("The service returned an unusable callback address.", "Run canter login again from your terminal to start a new request.");
            return true;
          }
          setFinishingCallback(callback);
          setPhase("finishing");
          window.location.replace(callback);
          return true;
        }
        setPhase("finishing");
        window.location.replace("/app?cli=1");
        return true;
      }
      case "completed":
        clearStoredFlow();
        setPhase("finishing");
        window.location.replace("/app?cli=1");
        return true;
      case "denied":
        endWith("This sign-in request was denied.", "You can close this tab. Run canter login again to restart.");
        return true;
      case "canceled":
        endWith("This sign-in request was canceled.", "You can close this tab. Run canter login again to restart.");
        return true;
      case "expired":
        endWith("This sign-in request expired.", "Run canter login again from your terminal to start a new request.");
        return true;
      case "pending_card": {
        if (result.checkoutUrl && !trustedCheckoutURL(result.checkoutUrl)) {
          setError("The card provider returned an unusable link. Run canter login again to restart.");
          endWith("The card provider returned an unusable link.", "Run canter login again from your terminal to start a new request.");
          return true;
        }
        setPendingCheckout(result.checkoutUrl ? trustedCheckoutURL(result.checkoutUrl) : null);
        if (autoOpen && result.checkoutUrl) {
          persistFlow(result.requestId);
          replaceFlow(result.requestId);
          setPhase("redirecting");
          window.location.assign(result.checkoutUrl);
          return true;
        }
        return false;
      }
      default:
        return false;
    }
  }, [endWith]);

  const statusError = useCallback((cause: unknown): boolean => {
    if (cause instanceof CanterAPIError) {
      if (cause.status === 401) { goSignIn(); return true; }
      if (bindingGone(cause.status)) { endUnresumable(); return true; }
    }
    return false;
  }, [goSignIn, endUnresumable]);

  // Initial check: resumes (return/cancel) are decided by the bound status
  // API; a fresh approval additionally requires recent authentication.
  useEffect(() => {
    cancelled.current = false;
    let active = true;
    const resume = checkout ? storedFlow() || flow : flow;
    canterFetch<Activation>("/cli/activation")
      .then(activation => {
        if (!active || cancelled.current) return;
        setEmail(activation.email);
        setNeedsPersonalWorkspace(activation.needsPersonalWorkspace === true);
        if (resume) {
          // Resumed bindings are checked by the bound status API; nothing
          // auto-redirects from a reload, back navigation, return or cancel.
          setRequestId(resume);
          setPhase(checkout === "cancel" ? "card-canceled" : "checking");
          if (checkout === "cancel") {
            // One immediate lookup decides whether a retry can reuse the
            // still-open Checkout session.
            canterFetch<Approval>("/cli/activation/status", { method: "POST", body: JSON.stringify({ requestId: resume }) })
              .then(result => { if (active && !cancelled.current && !applyStatus(result, false)) setPhase("card-canceled"); })
              .catch(cause => { if (active && !cancelled.current && !statusError(cause)) setPhase("card-canceled"); });
          }
        } else if (!activation.recentAuth) {
          goReauth();
        } else if (request && !activation.needsPersonalWorkspace) {
          // Automatic same-machine handoff: the opaque request selects the
          // device request; approval needs a fresh session but no typed code.
          setPhase("approving");
          void canterFetch<Approval>("/cli/activation/approve", { method: "POST", body: JSON.stringify({ requestId: request }) })
            .then(result => {
              if (!active || cancelled.current) return;
              if (result.requestId !== request) { endUnresumable(); return; }
              persistFlow(result.requestId);
              replaceFlow(result.requestId);
              if (!applyStatus(result, true)) setPhase("working");
            })
            .catch(cause => {
              if (!active || cancelled.current) return;
              if (cause instanceof CanterAPIError && cause.status === 428) { goReauth(); return; }
              if (cause instanceof CanterAPIError && cause.status === 401) { goCreate(); return; }
              setError(cause instanceof CanterAPIError && cause.status === 409 ? cause.message : "Could not start CLI sign-in. Try again from your terminal.");
              setPhase("approve-error");
            });
        } else {
          setPhase("entry");
        }
      })
      .catch(cause => {
        if (!active || cancelled.current) return;
        if (cause instanceof CanterAPIError) {
          if (cause.status === 401) {
            if (resume) goSignIn();
            else goCreate();
            return;
          }
          if (cause.status === 404) { setPhase("unavailable"); return; }
        }
        setPhase("broken");
      });
    return () => { active = false; };
  }, [flow, checkout, request, applyStatus, statusError, goSignIn, goReauth, goCreate, endUnresumable]);

  // Serial status polling: a settled call schedules the next, never overlaps,
  // and stops after the bound so a lost request does not poll forever.
  useEffect(() => {
    if ((phase !== "working" && phase !== "checking") || !requestId) return;
    const controller = new AbortController();
    const autoOpen = phase === "working";
    let timer = 0;
    let attempts = 0;
    const step = async () => {
      attempts += 1;
      try {
        const result = await canterFetch<Approval>("/cli/activation/status", { method: "POST", body: JSON.stringify({ requestId }), signal: controller.signal });
        if (controller.signal.aborted || cancelled.current) return;
        if (applyStatus(result, autoOpen)) return;
      } catch (cause) {
        if (controller.signal.aborted || cancelled.current) return;
        if (statusError(cause)) return;
        // Transient failures stay retryable until the bound is reached.
      }
      if (attempts >= MAX_STATUS_POLLS) {
        setError("The card step is still pending. Check again or cancel this request.");
        return;
      }
      timer = window.setTimeout(() => void step(), STATUS_POLL_MS);
    };
    timer = window.setTimeout(() => void step(), 0);
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [phase, requestId, pollEpoch, applyStatus, statusError]);

  async function approve(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const userCode = code.trim();
    if (!request && !userCode) {
      setError("Enter the code shown in your terminal.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const selector = request ? { requestId: request } : { userCode };
      const result = await canterFetch<Approval>("/cli/activation/approve", {
        method: "POST",
        body: JSON.stringify({ ...selector, createPersonalWorkspace: needsPersonalWorkspace }),
      });
      if (cancelled.current) return;
      if (request && result.requestId !== request) {
        endUnresumable();
        return;
      }
      if (validCLIFlowID(result.requestId ?? "")) {
        setRequestId(result.requestId);
        if (request) persistFlow(result.requestId);
        replaceFlow(result.requestId);
      }
      if (!applyStatus(result, true)) setPhase("working");
    } catch (cause) {
      if (cause instanceof CanterAPIError) {
        if (cause.status === 428) { goReauth(); return; }
        if (cause.status === 401) { goSignIn(); return; }
        if (cause.status === 410) setError("This sign-in request expired. Run canter login again.");
        else if (cause.status === 503) setError("Card setup is not available right now. Try again later.");
        else if ((cause.status === 409 || cause.status === 429) && cause.message) setError(cause.message);
        else setError("The code could not be approved. Check it and try again.");
      } else {
        setError("The code could not be approved. Check it and try again.");
      }
    } finally {
      setBusy(false);
    }
  }

  async function cancel() {
    if (busy || !requestId) return;
    setBusy(true);
    setError("");
    try {
      await canterFetch(`/cli/activation/cancel`, { method: "POST", body: JSON.stringify({ requestId }) });
      if (!cancelled.current) endWith("This sign-in request was canceled.", "You can close this tab. Run canter login again to restart.");
    } catch (cause) {
      if (cause instanceof CanterAPIError && bindingGone(cause.status)) { endUnresumable(); return; }
      setError("Could not cancel this request. Try again.");
    } finally {
      setBusy(false);
    }
  }

  async function retryCard() {
    if (busy || !requestId) return;
    if (pendingCheckout) {
      persistFlow(requestId);
      replaceFlow(requestId);
      setPhase("redirecting");
      window.location.assign(pendingCheckout);
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await canterFetch<Approval>("/cli/activation/status", { method: "POST", body: JSON.stringify({ requestId }) });
      if (!cancelled.current && !applyStatus(result, false)) setPhase("working");
    } catch (cause) {
      if (!statusError(cause)) setError("Could not check the card step. Try again.");
    } finally {
      setBusy(false);
    }
  }

  async function switchAccount() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const outcome = await requestSignOut();
      await clearLocalSessionData();
      window.location.assign(outcome.revocationConfirmed
        ? `/sign-in?next=${encodeURIComponent(continuation.current)}`
        : signOutUnconfirmedHref(continuation.current));
    } catch {
      // Revocation is unconfirmed: keep drafts and let the owner retry.
      setError("Sign-out did not finish. Try again.");
      setBusy(false);
    }
  }

  return <LoginShell title="Confirm your identity" description="Authorize the Canter CLI on this account">
    {phase === "loading" ? <p role="status" className="text-center text-[14px] text-[#aaa]">Checking this browser session…</p> : null}
    {phase === "unavailable" ? <div role="status" className="rounded-md border border-[#2a2a2a] bg-[#1b1b1b] p-4 text-center text-[14px]">
      <p className="text-[#e5e5e5]">CLI sign-in is not available on this Canter service.</p>
      <p className="mt-2 text-[#aaa]">Your terminal keeps waiting; contact the service owner or try again later.</p>
    </div> : null}
    {phase === "broken" ? <div className="text-center">
      <p role="alert" className="rounded-md border border-[#7a2e2e] bg-[#2a1616] p-3 text-[13px] text-[#f0a8a8]">Canter could not confirm this browser session.</p>
      <button type="button" className="mt-3 text-[13px] text-[#aaa] underline" onClick={() => window.location.reload()}>Try again</button>
    </div> : null}
    {phase === "approving" ? <p role="status" className="text-center text-[14px] text-[#aaa]">Confirming this sign-in request…</p> : null}
    {phase === "approve-error" ? <div className="text-center">
      <p role="alert" className="rounded-md border border-[#7a2e2e] bg-[#2a1616] p-3 text-[13px] text-[#f0a8a8]">{error}</p>
      <button type="button" className="mt-3 text-[13px] text-[#aaa] underline" onClick={() => window.location.reload()}>Try again</button>
    </div> : null}
    {phase === "finishing" ? <div className="text-center">
      <p role="status" className="text-[14px] text-[#aaa]">Finishing sign-in…</p>
      {finishingCallback ? <a className="mt-3 inline-block text-[13px] text-[#aaa] underline" href={finishingCallback}>If nothing happens, continue the sign-in</a> : null}
    </div> : null}
    {phase === "ended" ? <div role="status" className="rounded-md border border-[#2a2a2a] bg-[#1b1b1b] p-4 text-center text-[14px]">
      <p className="text-[#e5e5e5]">{end?.title}</p>
      <p className="mt-2 text-[#aaa]">{end?.detail}</p>
    </div> : null}
    {phase === "redirecting" ? <p role="status" className="text-center text-[14px] text-[#aaa]">Opening the secure card setup…</p> : null}
    {phase === "checking" ? <div className="text-center">
      <p role="status" className="text-[14px] text-[#aaa]">Checking your card…</p>
      {pendingCheckout ? <button type="button" disabled={busy} onClick={() => void retryCard()} className="mt-4 w-full rounded-md bg-[#e5e5e5] px-3 py-2 text-[14px] font-medium text-[#131313] disabled:opacity-60">Continue to Stripe</button> : null}
      {error ? <p role="alert" className="mt-3 rounded-md border border-[#7a2e2e] bg-[#2a1616] p-3 text-[13px] text-[#f0a8a8]">{error}</p> : null}
      {error ? <button type="button" disabled={busy} onClick={() => { setError(""); setPollEpoch(n => n + 1); }} className="mt-3 text-[13px] text-[#aaa] underline">Check again</button> : null}
      <button type="button" disabled={busy} onClick={() => void cancel()} className="mt-3 block w-full text-[13px] text-[#aaa] underline">Cancel sign-in</button>
    </div> : null}
    {phase === "card-canceled" ? <div className="text-center">
      <p className="text-[14px] text-[#e5e5e5]">Card not added.</p>
      <p className="mt-2 text-[13px] text-[#aaa]">The secure card step was canceled. Your personal workspace still needs a confirmed card before the CLI can sign in.</p>
      {error ? <p role="alert" className="mt-3 rounded-md border border-[#7a2e2e] bg-[#2a1616] p-3 text-[13px] text-[#f0a8a8]">{error}</p> : null}
      <button type="button" disabled={busy} onClick={() => void retryCard()} className="mt-4 w-full rounded-md bg-[#e5e5e5] px-3 py-2 text-[14px] font-medium text-[#131313] disabled:opacity-60">Try again</button>
      <button type="button" disabled={busy} onClick={() => void cancel()} className="mt-3 text-[13px] text-[#aaa] underline">Cancel sign-in</button>
    </div> : null}
    {phase === "working" || phase === "entry" ? <>
      {error ? <p role="alert" className="mb-3 rounded-md border border-[#7a2e2e] bg-[#2a1616] p-3 text-[13px] text-[#f0a8a8]">{error}</p> : null}
      <p className="mb-3 text-[14px] text-[#aaa]">Signed in as <span className="text-[#e5e5e5]">{email}</span>.{" "}
        {phase === "entry" ? <button type="button" className="underline" disabled={busy} onClick={() => void switchAccount()}>Use a different account</button> : null}
      </p>
      {phase === "entry" ? <form onSubmit={approve}>
        {!request ? <>
          <label className="mb-1 block text-[13px] text-[#aaa]" htmlFor="cli-code">Code shown in your terminal</label>
          <input id="cli-code" value={code} onChange={event => setCode(event.target.value)} autoComplete="one-time-code" inputMode="text" autoFocus
            className="mb-3 w-full rounded-md border border-[#2a2a2a] bg-[#1b1b1b] px-3 py-2 text-[16px] tracking-[0.2em] text-[#e5e5e5]" />
        </> : null}
        {needsPersonalWorkspace ? <p className="mb-3 text-[13px] text-[#aaa]">Create a personal workspace for CLI billing before continuing to card setup.</p> : null}
        <p className="mb-4 text-[13px] text-[#aaa]">If your personal workspace has no confirmed card, our payment provider will ask you to add one. You will not be charged and your plan does not change.</p>
        <button type="submit" disabled={busy} className="w-full rounded-md bg-[#e5e5e5] px-3 py-2 text-[14px] font-medium text-[#131313] disabled:opacity-60">{busy ? "Confirming…" : needsPersonalWorkspace ? "Create personal workspace and continue" : "Confirm and continue"}</button>
      </form> : <div className="text-center">
        <p role="status" className="text-[14px] text-[#aaa]">Waiting for the card step…</p>
        {error ? <button type="button" disabled={busy} onClick={() => { setError(""); setPollEpoch(n => n + 1); }} className="mt-3 text-[13px] text-[#aaa] underline">Check again</button> : null}
        <button type="button" disabled={busy} onClick={() => void cancel()} className="mt-3 block w-full text-[13px] text-[#aaa] underline">Cancel sign-in</button>
      </div>}
    </> : null}
  </LoginShell>;
}

"use client";

import { useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { usePathname } from "next/navigation";
import { ArrowLeft, ArrowRight, Check, CirclePlay, GitBranch, Pause, Play, X } from "@/components/ui-icons";
import { freePeriodText, monthlyQuotaText, type CIPricing } from "@/lib/ci";
import { entrySandboxSize, sandboxHourly } from "@/lib/infrastructure-pricing";
import { useWorkspace } from "./workspace-context";
import { useDialog } from "./use-dialog";
import { useMediaQuery } from "./use-media-query";
import { MachineArt } from "./machine-art";
import styles from "./product-tour.module.css";

const tours = {
  Sandboxes: [
    { title: "Your own Linux sandbox", text: "Run code, edit files, or let your agent test a change in an isolated workspace." },
    { title: "Pick up where you left off", text: "Put the sandbox to sleep between runs. Your files stay with it when you come back." },
  ],
  CI: [
    { title: "Run GitHub Actions on Canter", text: "Connect a repository and choose a job. Follow each step and read its logs here in Studio." },
    { title: "Try a single job", text: "Copy the manual workflow from Runners into a connected test repository. Start it from GitHub Actions and follow it in Recent jobs." },
  ],
};

type Product = keyof typeof tours;
type Tour = { product: "Sandboxes"; pricing?: never } | { product: "CI"; pricing: CIPricing };
const rate = sandboxHourly(entrySandboxSize);
const cents = (dollars: number) => (100 * dollars).toFixed(2);

function pricingSlide(pricing?: CIPricing) {
  if (!pricing) return {
    title: rate.high < 0.01 ? "Under 1¢ an hour" : "Pay for awake time",
    text: `Start free. A paid ${entrySandboxSize.cpu} vCPU, ${entrySandboxSize.ram} GiB sandbox costs ${cents(rate.low)}–${cents(rate.high)}¢ per hour while awake. Storage is separate.`,
  };
  const free = pricing.freeSecondsPerRun;
  return {
    title: free === 3600 ? "A free hour for every job" : free ? `${freePeriodText(free)} free per job` : "Runner usage",
    text: free ? `Free time resets with every job. ${monthlyQuotaText(pricing.monthlyMinuteLimit)} ${free === 3600 ? "A 45-minute build and a separate 38-minute test both run free. " : ""}Longer execution requires paid access in CI settings when available.` :
      "Check Runners for the current usage rates and limits.",
  };
}

// Only a direct visit should interrupt the user. Job, machine and callback links
// need to open their target immediately, even before someone has taken the tour.
export function ProductTour({ onOpen, ...tour }: Tour & { onOpen: () => void }) {
  const { data } = useWorkspace();
  const { product } = tour;
  const [open, setOpen] = useState(false);
  const pathname = usePathname();
  const key = `canter:tour:v2:${product}:${data?.account.id}:${data?.workspace.id}`;
  useEffect(() => {
    if (!data || pathname !== (product === "CI" ? "/app/ci" : "/app/sandboxes") || window.location.search || window.location.hash) return;
    try { if (localStorage.getItem(key)) return; } catch { return; }
    const frame = requestAnimationFrame(() => setOpen(true));
    return () => cancelAnimationFrame(frame);
  }, [key, pathname, product, data]);

  function dismiss() {
    try { localStorage.setItem(key, "seen"); } catch { /* Private browsing can disable storage. */ }
    setOpen(false);
  }
  return <>
    <button className={styles.replay} aria-label={`Take the ${product} tour`} title={`${product} tour`}
      onClick={() => { onOpen(); setOpen(true); }}>
      <CirclePlay size={16} /><span>{product} tour</span>
    </button>
    {open && createPortal(<TourDialog {...tour} onDismiss={dismiss} />, document.body)}
  </>;
}

function TourDialog({ product, pricing, onDismiss }: Tour & { onDismiss: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const next = useRef<HTMLButtonElement>(null);
  const close = useDialog(dialog, "[data-intro]");
  const [step, setStep] = useState(0);
  const reduced = useMediaQuery("(prefers-reduced-motion: reduce)");
  const [paused, setPaused] = useState(false);
  const slide = step === 1 ? pricingSlide(pricing) : tours[product][step === 0 ? 0 : 1];
  const dismiss = () => close(onDismiss);
  return <dialog ref={dialog} data-desk="day" data-product={product} className={`dashboard-theme ${styles.tour}`} aria-label={`${product} tour`}
    aria-describedby="product-tour-copy" onCancel={event => { event.preventDefault(); dismiss(); }}
    onClick={event => { if (event.target === event.currentTarget) dismiss(); }}>
    <div className={styles.sheet} data-intro tabIndex={-1}>
      <div className={styles.scene} data-paused={paused || reduced || undefined} aria-hidden="true" key={slide.title}>
        {step === 0 ? <ProductScene product={product} /> :
          step === 1 ? <PricingExample pricing={pricing} /> : <Example product={product} />}
      </div>
      <button className={styles.close} aria-label="Close tour" onClick={dismiss}><X size={18} /></button>
      {!reduced && <button className={styles.play} aria-label={paused ? "Play animation" : "Pause animation"} onClick={() => setPaused(value => !value)}>
        {paused ? <Play size={14} /> : <Pause size={14} />}
      </button>}
      <div className={styles.copy} id="product-tour-copy" aria-live="polite">
        <span className="sr-only">Step {step + 1} of 3</span>
        <h1 key={step}>{slide.title}</h1>
        <p>{slide.text}</p>
      </div>
      <div className={styles.actions}>
        {step > 0 ? <button onClick={() => { setStep(step - 1); next.current?.focus(); }}><ArrowLeft size={15} />Back</button> :
          <button onClick={dismiss}>Skip tour</button>}
        <button ref={next} data-advance onClick={() => step === 2 ? dismiss() : setStep(step + 1)}>
          {step === 0 ? "See pricing" : step === 1 ? "See an example" : `Open ${product}`}<ArrowRight size={16} />
        </button>
      </div>
    </div>
  </dialog>;
}

function ProductScene({ product }: { product: Product }) {
  const ci = product === "CI";
  return <div className={styles.object}>
    {ci && <span><GitBranch size={17} /></span>}
    <MachineArt kind={ci ? "ci" : "sandboxes"} />
    {ci && <span><Check size={17} /></span>}
  </div>;
}

function PricingExample({ pricing }: { pricing?: CIPricing }) {
  const clock = useId();
  if (pricing) {
    const minutes = pricing.freeSecondsPerRun / 60;
    if (!minutes) return <ProductScene product="CI" />;
    return <div className={styles.jobs}>
      {([["Build", .75], ["Test", 38 / 60]] as const).map(([name, fraction]) =>
        <div key={name} className={styles.job}>
          <div><strong>{name}</strong><span>{Math.floor(minutes * fraction)} / {minutes} min</span><strong>$0</strong></div>
          <div className={styles.meter}><i style={{ width: `${fraction * 100}%` }} /></div>
        </div>)}
    </div>;
  }
  return <div className={styles.dial}>
    <svg viewBox="0 0 220 220" fill="none">
      <circle cx="110" cy="110" r="99" stroke="#18898832" strokeWidth="12" strokeDasharray="1 5" pathLength="360" />
      <mask id={clock}>
        <circle className={styles.elapsed} cx="110" cy="110" r="99" stroke="white" strokeWidth="14" strokeDasharray="360" pathLength="360" />
      </mask>
      <circle mask={`url(#${clock})`} cx="110" cy="110" r="99" stroke="currentColor" strokeWidth="12" strokeDasharray="1 5" pathLength="360" />
    </svg>
    <strong>{cents(rate.high)}¢</strong>
    <small>1 hour awake</small>
  </div>;
}

function Example({ product }: { product: Product }) {
  const ci = product === "CI";
  const lines = ci
    ? ["jobs:", "  test:", "    runs-on: canter-2vcpu-ubuntu-2404", "    steps:", "      - run: uname -s"]
    : ["$ npm test", "✓ 12 tests passed", "$ canter sandbox list", "  web-tests     asleep"];
  return <div className={styles.terminal}>
    <div><span /><span /><span /><small>{ci ? "test.yml" : "Terminal"}</small></div>
    <pre>{lines.map((line, i) => <code key={line} style={{ animationDelay: `${i * .72}s` }}>{line}</code>)}</pre>
  </div>;
}

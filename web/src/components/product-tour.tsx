"use client";

import { useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { usePathname } from "next/navigation";
import { ArrowLeft, ArrowRight, Check, CirclePlay, GitBranch, Hammer, Pause, Play, TestTubeDiagonal, X } from "lucide-react";
import { freePeriodText, monthlyQuotaText, type CIPricing } from "@/lib/ci";
import { entrySandboxSize, sandboxHourly } from "@/lib/infrastructure-pricing";
import { useWorkspace } from "./workspace-context";
import { useDialog } from "./use-dialog";
import { useMediaQuery } from "./use-media-query";
import { WorkspaceGlass } from "./workspace-glass";
import styles from "./product-tour.module.css";

const tours = {
  Sandboxes: [
    { title: "A computer for your agent", text: "Give your agent an isolated Linux machine to edit files, run tests, and try changes. You approve the size and cost first." },
    { title: "Pick up where you left off", text: "Ask Canter to run your tests, then put the machine to sleep. Your files stay ready for the next run. Find it again with the CLI or Go SDK." },
  ],
  CI: [
    { title: "Your workflow, on Canter", text: "Connect a GitHub repository and choose which jobs run on Canter. Follow each run from the first command to the final check." },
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
    text: `Start on the free tier. A paid ${entrySandboxSize.cpu} vCPU, ${entrySandboxSize.ram} GiB sandbox costs ${cents(rate.low)}–${cents(rate.high)}¢ per hour while awake. Storage is separate.`,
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
  return <dialog ref={dialog} className={`dashboard-theme ${styles.tour}`} aria-label={`${product} tour`}
    aria-describedby="product-tour-copy" onCancel={event => { event.preventDefault(); dismiss(); }}
    onClick={event => { if (event.target === event.currentTarget) dismiss(); }}>
    <div className={styles.sheet} data-intro tabIndex={-1}>
      <div className={styles.scene} data-paused={paused || undefined} aria-hidden="true" key={slide.title}>
        {step === 0 ? (product === "Sandboxes" ? <Machine /> : <Pipeline />) :
          step === 1 ? <PricingExample pricing={pricing} /> : <Example product={product} />}
      </div>
      <button className={styles.close} aria-label="Close tour" onClick={dismiss}><X size={18} /></button>
      {!reduced && <button className={styles.play} aria-label={paused ? "Play animation" : "Pause animation"} onClick={() => setPaused(value => !value)}>
        {paused ? <Play size={14} /> : <Pause size={14} />}
      </button>}
      <div className={styles.copy} id="product-tour-copy" aria-live="polite">
        <h1>{slide.title}</h1>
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

function Machine() {
  const id = useId();
  const slab = "M-101 -7 Q-113 0 -101 7 L-14 53 Q0 60 14 53 L101 7 Q113 0 101 -7 L14 -53 Q0 -60 -14 -53 Z";
  return <svg className={styles.machine} viewBox="0 0 420 282" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id={id+"face"} x1="0" y1="0" x2="1" y2=".8">
        <stop stopColor="#aaa" /><stop offset=".38" stopColor="#474747"/><stop offset=".72" stopColor="#222"/><stop offset="1" stopColor="#696969"/>
      </linearGradient>
      <linearGradient id={id+"edge"}>
        <stop stopColor="#999"/><stop offset=".05" stopColor="#303030"/><stop offset=".44" stopColor="#565656"/>
        <stop offset=".5" stopColor="#888"/><stop offset=".56" stopColor="#151515"/><stop offset=".94" stopColor="#262626"/><stop offset="1" stopColor="#777"/>
      </linearGradient>
      <linearGradient id={id+"rim"}><stop stopColor="#fff"/><stop offset=".25" stopColor="#fff" stopOpacity=".25"/><stop offset=".5" stopColor="#fff"/><stop offset=".8" stopColor="#fff" stopOpacity=".35"/><stop offset="1" stopColor="#eee"/></linearGradient>
      <g id={id+"tile"}>
        <path d="M-107 0v11q0 4 6 7l87 46q14 7 28 0l87-46q6-3 6-7V0" fill={`url(#${id}edge)`} stroke="#eee" strokeOpacity=".42"/>
        <path d={slab} fill={`url(#${id}face)`} stroke={`url(#${id}rim)`} strokeWidth="1.3"/>
        <path d={slab} transform="scale(.945)" stroke="white" strokeOpacity=".15" strokeWidth=".7"/>
        <path d="m-89 19 16 8.5m5 2.5 3 1.6" stroke="white" strokeWidth="2" strokeLinecap="round"/>
      </g>
    </defs>
    <g transform="translate(210 190)">
      <path className={styles.orbit} d={slab} transform="scale(1.64)" stroke="#fff" strokeOpacity=".22" strokeDasharray="2 6"/>
      <path d={slab} transform="scale(1.32)" stroke="#fff" strokeOpacity=".13"/>
      <use href={`#${id}tile`} />
      <path className={styles.light} d={slab} stroke="white" strokeWidth="3"/>
    </g>
    <g transform="translate(210 146)">
      <g className={styles.middle}><use href={`#${id}tile`}/><path className={styles.light} d={slab} stroke="white" strokeWidth="3"/></g>
    </g>
    <g transform="translate(210 102)">
      <g className={styles.top}>
        <use href={`#${id}tile`}/>
        <g transform="matrix(1 .52 -1 .52 0 0)" stroke="#fff" strokeWidth="5" strokeLinecap="round" strokeLinejoin="round">
          <path d="m-21 -11 12 11 -12 11"/><path className={styles.caret} d="M-1 11h20" />
        </g>
      </g>
    </g>
  </svg>;
}

function Pipeline() {
  return <div className={styles.pipeline}>
    <svg viewBox="0 0 400 260" fill="none" stroke="currentColor">
      {["M56 130 H90 Q119 130 119 101 V89 Q119 60 148 60 H252 Q281 60 281 89 V101 Q281 130 310 130 H344",
        "M56 130 H90 Q119 130 119 159 V171 Q119 200 148 200 H252 Q281 200 281 171 V159 Q281 130 310 130 H344"].map(d =>
        <g key={d}><path d={d} opacity=".24" /><path d={d} pathLength="100" className={styles.signal} /></g>)}
    </svg>
    {[GitBranch, Hammer, TestTubeDiagonal, Check].map((Icon, index) =>
      <div className={styles.node} key={index} data-glass-host><WorkspaceGlass surface="selection" /><Icon strokeWidth={1.6} /></div>)}
  </div>;
}

function PricingExample({ pricing }: { pricing?: CIPricing }) {
  if (pricing) {
    const minutes = pricing.freeSecondsPerRun / 60;
    if (!minutes) return <Pipeline />;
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
      <circle cx="110" cy="110" r="99" stroke="#ffffff30" strokeWidth="12" strokeDasharray="1 5" pathLength="360" />
      <circle className={styles.elapsed} cx="110" cy="110" r="99" stroke="white" strokeWidth="12" strokeDasharray="1 5" pathLength="360" />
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
  return <div className={styles.terminal} data-glass-host>
    <WorkspaceGlass surface="selection" />
    <div><span /><span /><span /><small>{ci ? "test.yml" : "Terminal"}</small></div>
    <pre>{lines.map((line, i) => <code key={line} style={{ animationDelay: `${i * .72}s` }}>{line}</code>)}</pre>
  </div>;
}

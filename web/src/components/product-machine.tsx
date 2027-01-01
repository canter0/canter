"use client";

import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { runnerSizes, sandboxSizes, vpsMonthly, vpsPresets } from "@/lib/infrastructure-pricing";
import { infraEstimateLabel, infraSizeLabel, type InfraWorkload } from "@/lib/pricing-estimate";
import { MachineArt } from "./machine-art";
import { MachineSurface } from "./machine-surface";
import { Check, Copy, Pause, Play } from "./ui-icons";
import { ProductPricing } from "./product-pricing";
import controls from "./price-controls.module.css";
import styles from "./public-product.module.css";

function Sandbox() {
  const [awake, setAwake] = useState(true);
  return (
    <>
      <MachineSurface disabled={!awake} className={styles.drawing}><MachineArt kind="sandboxes" level={awake ? 3 : 0} active={awake} /></MachineSurface>
      <div className={styles.console}>
        <div role="status">
          <strong>cart-tests</strong>
          <span>{awake ? `Running · ${infraSizeLabel(sandboxSizes[0])}` : "Sleeping · Files saved"}</span>
        </div>
        <button type="button" className={styles.control} onClick={() => setAwake(!awake)}>
          {awake ? <><Pause size={15} /> Sleep</> : <><Play size={15} /> Wake</>}
        </button>
      </div>
    </>
  );
}

type Selection = { index: number; setIndex: (index: number) => void };

function Runner({ index, setIndex }: Selection) {
  const [copied, setCopied] = useState("");
  const size = runnerSizes[index];
  const line = `runs-on: ${size.label}`;
  useEffect(() => {
    if (!copied) return;
    const timeout = window.setTimeout(() => setCopied(""), 1900);
    return () => window.clearTimeout(timeout);
  }, [copied]);
  async function copy() {
    try {
      await navigator.clipboard.writeText(line);
      setCopied(line);
    } catch { setCopied("error"); }
  }
  return (
    <>
      <MachineSurface className={styles.drawing}><MachineArt kind="ci" level={size.cpu} /></MachineSurface>
      <div className={styles.console}>
        <div role="group" aria-label="Runner size" className={styles.runner}>
          {runnerSizes.map((runner, i) => <button key={runner.id} type="button" aria-pressed={i === index}
            onClick={() => { setIndex(i); setCopied(""); }}>{runner.cpu} vCPUs</button>)}
        </div>
        <div className={styles.snippet}>
          <code>runs-on: <span>{size.label}</span></code>
          <button type="button" className={styles.control} aria-label="Copy workflow line" onClick={copy}>
            {copied === line ? <Check size={17} /> : <Copy size={17} />}
          </button>
          <span role="status" className={copied === "error" ? styles.error : "sr-only"}>
            {copied === line ? "Copied" : copied === "error" ? "Select the line to copy" : ""}
          </span>
        </div>
      </div>
    </>
  );
}

function Server({ index, setIndex }: Selection) {
  const size = vpsPresets[index];
  return (
    <>
      <MachineSurface className={styles.drawing}><MachineArt kind="vps" level={index + 1} /></MachineSurface>
      <div className={styles.console}>
        <div><strong>{size.name}</strong><span>{infraSizeLabel(size)}</span></div>
        <label className={styles.dial}>
          <span className="sr-only">Server size</span>
          <input className={controls.range} type="range" min={0} max={vpsPresets.length - 1}
            style={{ "--value": `${100 * index / (vpsPresets.length - 1)}%` } as CSSProperties}
            value={index} aria-valuetext={`${size.name}, ${infraSizeLabel(size)}`}
            onChange={event => setIndex(event.currentTarget.valueAsNumber)} />
        </label>
        <div className={styles.cost} role="status">
          <strong>{infraEstimateLabel(vpsMonthly(size))}</strong>
          <span>per 720 hours</span>
        </div>
      </div>
    </>
  );
}

export function ProductMachine({ kind, intro, children }: {
  kind: InfraWorkload; intro: ReactNode; children: ReactNode;
}) {
  const [index, setIndex] = useState(kind === "vps" ? 2 : 0);
  return (
    <>
      <section className={styles.hero} aria-labelledby="product-title">
        {intro}
        <div className={styles.stage} role="group" aria-label="Interactive example">
          {kind === "ci" ? <Runner index={index} setIndex={setIndex} />
            : kind === "vps" ? <Server index={index} setIndex={setIndex} /> : <Sandbox />}
        </div>
      </section>
      {children}
      <ProductPricing kind={kind} index={index} setIndex={setIndex} />
    </>
  );
}

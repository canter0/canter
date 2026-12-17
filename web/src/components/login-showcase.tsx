"use client";

import { useEffect, useRef, useState } from "react";
import { Check, Pause, Play, Terminal } from "lucide-react";
import { DitherBackground } from "./dither-background";
import { estimate } from "./setup-pricing";
import { useMediaQuery } from "./use-media-query";
import styles from "./login-showcase.module.css";

const durations = [4800, 6400, 5200, 5200];

function CommandDemo() {
  return <div className={styles.terminal}>
    <span><Terminal size={17} aria-hidden />Canter CLI</span>
    <div><b>$</b><code>canter login</code></div>
    <p><Check size={16} aria-hidden />Signed in</p>
    <div><b>$</b><code>canter sandbox list --workspace demo</code></div>
    <p><Check size={16} aria-hidden />web-preview <span>Running</span></p>
  </div>;
}

function Costs({ ci, paused }: { ci: boolean; paused: boolean }) {
  const [units, setUnits] = useState(10);
  const type = ci ? "ci" : "sandbox";
  const { rows, amount, shape } = estimate({ type, units });
  const max = Math.max(...rows.map(row => row.high)) * 50 / units;
  useEffect(() => {
    if (paused) return;
    const timer = setInterval(() => setUnits(n => Math.min(50, n + 1)), 108);
    return () => clearInterval(timer);
  }, [paused]);
  return <div className={styles.cost}>
    <h2>{amount} of {ci ? "CI" : "sandbox time"}</h2>
    <p>{shape} · Estimated USD before credits</p>
    {rows.map(row => <div key={row.name}>
      <a href={row.source || "/pricing/infra"} target="_blank" rel="noreferrer">{row.name}</a>
      <strong>{row.value}</strong>
      <i style={{ transform: `scaleX(${row.high / max})` }} />
    </div>)}
  </div>;
}

export function LoginShowcase() {
  const [scene, setScene] = useState(0);
  const [hold, setHold] = useState(false);
  const [focused, setFocused] = useState(false);
  const [hidden, setHidden] = useState(false);
  const small = useMediaQuery("(max-width: 760px)");
  const reduced = useMediaQuery("(prefers-reduced-motion: reduce)");
  const paused = hold || focused || reduced || hidden;
  const pulse = useRef(0);
  useEffect(() => {
    function visibility() { setHidden(document.hidden); }
    document.addEventListener("visibilitychange", visibility);
    return () => document.removeEventListener("visibilitychange", visibility);
  }, []);

  return <section className={styles.stage} data-paused={paused} data-scene={scene} aria-label="Explore Canter">
    <DitherBackground className={styles.flow} night paused={paused} pulse={pulse} />
    {!small && <>
      <div className={styles.show} key={scene} style={{ animationDuration: durations[scene] + "ms" }}
        onFocus={() => setFocused(true)} onBlur={() => setFocused(false)}
        onAnimationEnd={event => {
          if (event.target !== event.currentTarget) return;
          pulse.current = performance.now();
          setScene(current => (current + 1) % durations.length);
        }}>
        {scene === 0 ? <span className={`wordmark ${styles.logo}`}>canter</span>
          : scene === 1 ? <CommandDemo />
          : <Costs ci={scene === 2} paused={paused} />}
      </div>
      {!reduced && <button type="button" className={styles.pause} aria-label={hold ? "Play animations" : "Pause animations"} onClick={() => setHold(!hold)}>
        {hold ? <Play size={15} /> : <Pause size={15} />}
      </button>}
    </>}
  </section>;
}

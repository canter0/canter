"use client";

import { useRef, useState } from "react";
import { Activity, ArrowLeft, Bell, Check, ChevronDown, ChevronRight, CircleHelp, Command, Gauge, GitBranch, LayoutGrid, PanelLeft, Search, Settings2, SlidersHorizontal } from "@/components/ui-icons";
import { WorkRow, StateLabel, resourceIcons, types, type WorkEntry } from "./work-rows";
import { WorkspaceEdge } from "./workspace-edge";
import styles from "./login-showcase.module.css";

// Public product tour only. Nothing in a signed-in workspace uses these examples.
const examples: (WorkEntry & { branch: string; info: string; output: string[] })[] = [
  { title: "Checkout tests", type: "CI", detail: "acme/storefront · fix/cart", state: "Running", time: "1m", branch: "fix/cart", info: "Run #284", output: ["Install dependencies", "Run unit tests", "Run browser tests"] },
  { title: "storefront-preview", type: "Sandboxes", detail: "acme/storefront · main", state: "Ready", time: "4m", branch: "main", info: "Linux sandbox", output: ["Restore saved files", "Install packages", "Start preview on port 3000"] },
  { title: "Build documentation", type: "CI", detail: "acme/docs · guides", state: "Passed", time: "8m", branch: "guides", info: "Run #283", output: ["Check links", "Build pages", "Upload artifacts"] },
  { title: "api-staging", type: "VPS", detail: "Ubuntu 24.04 · 4 GiB", state: "Ready", time: "19m", branch: "staging", info: "Virtual private server", output: ["Provision disk", "Start server", "Verify connection"] },
  { title: "Type check", type: "CI", detail: "acme/api · main", state: "Passed", time: "28m", branch: "main", info: "Run #282", output: ["Install dependencies", "Check types"] },
  { title: "docs-search", type: "Sandboxes", detail: "acme/docs · search", state: "Sleeping", time: "41m", branch: "search", info: "Linux sandbox", output: ["Run indexer", "Save files", "Sleep"] },
  { title: "Build API client", type: "CI", detail: "acme/sdk · main", state: "Passed", time: "1h", branch: "main", info: "Run #281", output: ["Build SDK", "Run integration tests"] },
  { title: "worker-dev", type: "VPS", detail: "Ubuntu 24.04 · 2 GiB", state: "Ready", time: "2h", branch: "dev", info: "Virtual private server", output: ["Start server", "Start worker"] },
  { title: "preview-auth", type: "Sandboxes", detail: "acme/api · sign-in", state: "Sleeping", time: "3h", branch: "sign-in", info: "Linux sandbox", output: ["Run tests", "Save files", "Sleep"] },
  { title: "Build storefront", type: "CI", detail: "acme/storefront · main", state: "Passed", time: "4h", branch: "main", info: "Run #280", output: ["Install packages", "Build site"] },
];
type Filter = typeof types[number];

export function LoginShowcase({ interactive = false, initial = "All" }: { interactive?: boolean; initial?: Filter }) {
  const [filter, setFilter] = useState<Filter>(initial);
  const [focus, setFocus] = useState(() => initial === "All" ? 0 : examples.findIndex(item => item.type === initial));
  const returnTo = useRef<HTMLButtonElement>(null);
  const back = useRef<HTMLButtonElement>(null);
  const [query, setQuery] = useState("");
  const [condensed, setCondensed] = useState(false);
  const [inspect, setInspect] = useState(false);
  const [live, setLive] = useState(false);
  const matches = examples.filter(item => (!live || item.state === "Running") && (filter === "All" || item.type === filter)
    && (item.title + " " + item.detail).toLowerCase().includes(query.trim().toLowerCase()));
  const selected = matches.includes(examples[focus]) ? examples[focus] : matches[0];
  function closeDetail() {
    setInspect(false);
    requestAnimationFrame(() => returnTo.current?.focus({ preventScroll: true }));
  }
  function choose(type: Filter) {
    setFilter(type); setQuery(""); setLive(false); setInspect(false);
    setFocus(type === "All" ? 0 : examples.findIndex(entry => entry.type === type));
  }
  return <div className={styles.window} data-interactive={interactive || undefined}
    aria-hidden={!interactive || undefined} inert={!interactive} role={interactive ? "group" : undefined} aria-label={interactive ? "Example Studio workspace" : undefined}>
    <div className={styles.layout} data-condensed={condensed || undefined} data-inspect={inspect || undefined} onKeyDown={event => { if (event.key === "Escape" && inspect) closeDetail(); }}>
      <div className={styles.rail}>
        <div className={styles.logo}>
          <span className="wordmark">canter</span>
          <button type="button" onClick={() => setCondensed(true)} aria-label="Hide example sidebar"><PanelLeft /></button>
        </div>
        <label className={styles.search}><Search /><input placeholder="Search" aria-label="Search examples" value={query}
          onChange={e => { setQuery(e.target.value); setInspect(false); }} />
          {!interactive && <span><Command />K</span>}</label>
        {types.map(type => {
          const Icon = type === "All" ? LayoutGrid : resourceIcons[type];
          return <button type="button" key={type} className={styles.nav} aria-label={type === "All" ? "Overview" : type} onClick={() => choose(type)} aria-pressed={filter === type}>
            <Icon />{type === "All" ? "Overview" : type}<span>{examples.filter(e => type === "All" || type === e.type).length}</span>
          </button>;
        })}
        {!interactive && <>
          <p className={styles.subhead}>Workspace</p>
          <span className={styles.nav}><Activity />Activity</span>
          <span className={styles.nav}><Gauge />Usage</span>
          <span className={styles.nav}><Settings2 />Settings</span>
        </>}
        <div className={styles.identity}><span>J</span><div>Jamie Chen<small>{interactive ? "Example workspace" : "Acme Studio"}</small></div>{!interactive && <ChevronDown />}</div>
      </div>
      <div className={styles.main}>
        <div className={styles.heading}>
          {condensed && <button className={styles.restore} type="button" onClick={() => setCondensed(false)} aria-label="Show example sidebar"><PanelLeft /></button>}
          <span>Studio</span><ChevronRight /><strong>{filter === "All" ? "Overview" : filter}</strong>
          <WorkspaceEdge />
          <button type="button" aria-label="Show running only" title="Show running only" aria-pressed={live}
            onClick={() => { setLive(!live); setInspect(false); }}><SlidersHorizontal /></button>
          {!interactive && <><CircleHelp /><Bell /></>}
        </div>
        <div className={styles.center}>
          <div className={styles.feed}>
            <div className={styles.tabs}>
              {types.map(type => <button key={type} type="button" aria-pressed={type === filter} onClick={() => choose(type)}>{type}</button>)}
            </div>
            <div className={styles.rows}>
              {matches.map(item => {
                const i = examples.indexOf(item);
                return <button key={item.title} type="button" className={styles.entry} data-selected={item === selected || undefined}
                  onClick={event => {
                    returnTo.current = event.currentTarget;
                    setFocus(i); setInspect(true);
                    requestAnimationFrame(() => back.current?.focus({ preventScroll: true }));
                  }}><WorkRow item={item} /></button>;
              })}
              {!matches.length && <button type="button" onClick={() => choose("All")} className={styles.clear}>No matches. Clear filters</button>}
            </div>
          </div>
          {selected && <div className={styles.detail} key={selected.title}>
            <div className={styles.detailHead}><button ref={back} type="button" onClick={closeDetail} aria-label="Back to example list"><ArrowLeft /></button>
              <span>{selected.info}</span>
            </div>
            <h3>{selected.title}</h3>
            <StateLabel state={selected.state} />
            <p><GitBranch />{selected.branch}</p>
            {selected.output.map((step, index) => <div className={styles.step} key={step}>
              {index === selected.output.length - 1 && selected.state === "Running" ? <i /> : <Check />} {step}
            </div>)}
          </div>}
        </div>
      </div>
    </div>
  </div>;
}

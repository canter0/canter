"use client";

import { useState, type KeyboardEvent } from "react";
import type { PublicProductId } from "@/lib/public-products";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./product-inspector.module.css";

const checks = [
  ["Starts with an empty cart", "cart.items.length", "0", 11],
  ["Adds the first item", "cart.items.length", "1", 18],
  ["Groups identical items", "item.quantity", "2", 29],
  ["Keeps sizes separate", "cart.items.length", "2", 37],
  ["Removes a line item", "cart.items.length", "0", 45],
  ["Handles a quantity change", "item.quantity", "3", 56],
  ["Applies the discount once", "cart.total", "$24.00", 68],
  ["Rejects an expired coupon", "cart.discount", "$0.00", 81],
  ["Rounds tax to cents", "cart.tax", "$1.20", 96],
  ["Calculates free shipping", "cart.shipping", "$0.00", 108],
  ["Preserves the cart on refresh", "cart.items.length", "2", 122],
  ["Clears the cart after checkout", "cart.items.length", "0", 137],
] as const;

// The examples are local and deterministic. No repository or runner is touched.
function TestResults() {
  const [selected, select] = useState(6);
  const [fixed, setFixed] = useState(true);
  const [name, expression, expected, line] = checks[selected];
  const failed = !fixed && selected === 6;
  function move(event: KeyboardEvent<HTMLButtonElement>) {
    const positions: Record<string, number> = {
      ArrowRight: (selected + 1) % checks.length, ArrowLeft: (selected + checks.length - 1) % checks.length,
      Home: 0, End: checks.length - 1,
    };
    const next = positions[event.key];
    if (next === undefined) return;
    event.preventDefault();
    event.currentTarget.parentElement?.querySelectorAll("button")[next].focus();
    select(next);
  }
  return <section className={styles.inspector} aria-label="Example sandbox test results">
    <div className={styles.head}><span><WorkspaceIcon name="terminal" />npm test</span><span>Example</span></div>
    <div className={styles.inner}>
      <div className={styles.results}>
        <strong data-failed={!fixed}>{fixed ? "12 passed" : "1 failed"}</strong>
        <div className={styles.switch} role="group" aria-label="Compare the test runs">
          {[false, true].map(value => <button type="button" key={String(value)} aria-pressed={value === fixed}
            onClick={() => { setFixed(value); select(6); }}>{value ? "After fix" : "Before fix"}</button>)}
        </div>
      </div>
      <div className={styles.trace} role="group" aria-label="Inspect a test">
        {checks.map(([label], index) => {
          const problem = index === 6 && !fixed;
          return <button type="button" key={label} onClick={() => select(index)} tabIndex={selected === index ? 0 : -1}
            onKeyDown={move} aria-label={`${label}, ${problem ? "failed" : "passed"}`} aria-pressed={selected === index} data-failed={problem}>
            <WorkspaceIcon name={problem ? "close" : "check"} width={16} height={16} />
          </button>;
        })}
        <i aria-hidden="true" style={{ left: `${(selected + .5) / checks.length * 100}%` }} />
      </div>
      <div className={styles.output} aria-live="polite" aria-atomic="true">
        <code>cart.test.ts · line {line}</code>
        <h3>{name}</h3>
        <div><span>{expression}</span> <b data-failed={failed}>{failed ? "$21.00" : expected}</b></div>
        <div><span>Expected</span> <b>{expected}</b></div>
      </div>
    </div>
  </section>;
}

type Example = { title: string; icon: "pipeline" | "stack" | "apps" | "bookmark" | "terminal"; rows: [string, string, string, string][] };
const examples: Record<Exclude<PublicProductId, "computers">, Example> = {
  ci: { title: "ci.yml", icon: "pipeline", rows: [
    ["Build", "8 min", "npm run build", "Compiled 36 modules"],
    ["Test", "48 min", "npm test", "12 tests passed"],
    ["Package", "3 min", "npm pack", "team-board-1.0.0.tgz"],
  ] },
  "ci-workspace": { title: "GitHub Actions", icon: "pipeline", rows: [
    ["Unit tests", "Passed", "fix/cart · npm test", "12 tests passed"],
    ["Browser tests", "Failed", "fix/cart · checkout.spec.ts:42", "Expected “Order placed”"],
    ["Lint", "Passed", "main · npm run lint", "No warnings"],
  ] },
  vps: { title: "team-board", icon: "stack", rows: [
    ["Web service", "Port 3000", "npm start", "Node.js · 1 instance"],
    ["Database", "Postgres", "DATABASE_URL", "Private to the web service"],
    ["Public endpoint", "HTTPS", "board.example.com", "Routes to web on port 3000"],
  ] },
  apps: { title: "team-board / v12", icon: "apps", rows: [
    ["Web service", "Running", "GET /health", "200 OK · 42 ms"],
    ["Database", "Ready", "Postgres", "Connected to web"],
    ["Public endpoint", "HTTPS", "board.example.com", "Certificate active"],
  ] },
  "super-sandboxes": { title: "Cart tests", icon: "terminal", rows: [
    ["Node 20", "Worker A", "job-203 · npm test", "12 passed · 4.8 s"],
    ["Node 22", "Worker B", "job-204 · npm test", "12 passed · 4.2 s"],
    ["Node 24", "Worker C", "job-205 · npm test", "12 passed · 3.9 s"],
  ] },
  "saved-environments": { title: "project-dev", icon: "bookmark", rows: [
    ["Work", "Running", "dev-box · npm ci", "Installed 184 packages"],
    ["Sleep", "Saved", "project-dev", "Files and dependencies saved"],
    ["Wake", "Running", "dev-box · npm test", "12 tests passed"],
  ] },
};

export function ProductInspector({ product }: { product: PublicProductId }) {
  const [selected, select] = useState(product === "ci" || product === "ci-workspace" ? 1 : 0);
  if (product === "computers") return <TestResults />;
  const { title, icon, rows } = examples[product];
  const [, , detail, result] = rows[selected];
  return <section className={styles.inspector} aria-label={`${title} example`}>
    <div className={styles.head}><span><WorkspaceIcon name={icon} />{title}</span><span>Example</span></div>
    <div className={styles.inner}>
      <div className={styles.jobs}>
        {rows.map(([name, status], index) => <button key={name} type="button" aria-pressed={selected === index} onClick={() => select(index)}>
          <span>{name}</span>
          {product === "ci" && <span className={styles.track}><i style={{ width: `${parseInt(status) / 60 * 100}%` }} /></span>}
          <span data-failed={status === "Failed"}>{status}</span>
          <WorkspaceIcon name="right" width={16} height={16}/>
        </button>)}
      </div>
      <div className={styles.log} aria-live="polite" aria-atomic="true">
        <code>{detail}</code>
        <p key={result}>{result}</p>
      </div>
    </div>
  </section>;
}

"use client";

import { useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { ArrowLeft, ArrowRight, Check, ChevronRight, Maximize2, Mic, Minimize2, ShieldCheck } from "@/components/ui-icons";
import type { Account, Authority, Installation, Product } from "@/lib/canter-api";
import { suggestions } from "@/lib/workspace-suggestions";
import { presenceLabels } from "@/lib/account-profile";
import { quicknavItems, quicknavWorkspaceItems, type QuicknavItem } from "@/lib/quicknav-items";
import { AccountAvatar } from "./account-avatar";
import { ConnectionGraphic } from "./agent-connection-dialog";
import { permissionLevel, permissionName } from "./agent-permissions";
import { PricingPreview, type Example } from "./setup-pricing";
import type { SetupStep } from "./workspace-setup";
import { WorkspaceIcon, type WorkspaceIconName } from "./workspace-icon";
import { WorkspaceEdge } from "./workspace-edge";
import styles from "./setup-workspace-preview.module.css";

type Pane = SetupStep | "home" | "search" | "inbox";
// Focus rectangles in the same coordinate space as the workspace below.
// Keep the full workspace in frame while the central example changes.
const frames: Record<Pane, number[]> = {
  home: [400, 300, 880, 690],
  profile: [400, 300, 880, 690],
  photo: [173, 511, 425, 260],
  products: [320, 255, 732, 632],
  agents: [320, 255, 732, 632],
  connect: [320, 255, 732, 632],
  pricing: [320, 255, 732, 632],
  ready: [400, 300, 880, 690],
  search: [422, 210, 505, 420],
  inbox: [629, 108, 420, 294],
};
const icons = { agents: "settings", connect: "agent", products: "stack", pricing: "usage" } as const;
const titles = { agents: "Permissions", connect: "Agents", products: "Products", pricing: "Usage" };
const searchPages: Record<string, Pane> = { Home: "home", Profile: "photo", Agents: "connect", Settings: "products", Usage: "pricing" };
const panes: Record<string, Pane> = {
  "/app": "home", "/app/agents": "connect", "/app/billing": "pricing",
};

function AccessExample({ value }: { value: Authority }) {
  const Icon = permissionLevel(value)?.icon ?? ShieldCheck;
  const reply = !permissionLevel(value) ? "I’ll follow your custom permissions."
    : !value.draft ? "I can inspect your app and explain what needs to change."
    : value.applyMode === "never" ? "I’ll draft the change for you to apply."
    : value.applyMode === "automatic" ? "I can deploy the change without waiting for approval."
    : "I’ll show you the change and wait for approval before I deploy.";
  return <div className={styles.example}>
    <div>Update my app</div>
    <section key={permissionName(value)}>
      <strong><Icon size={17} />{permissionName(value)}</strong>
      <p>{reply}</p>
    </section>
  </div>;
}

// The two ends live in different coordinate systems. Read their screen positions
// while the preview moves, including during a pull, without re-rendering the form.
function ProductLinks({ nav, viewport }: { nav: (QuicknavItem & { enabled: boolean })[]; viewport: RefObject<HTMLElement | null> }) {
  const overlay = useRef<SVGSVGElement>(null);
  useLayoutEffect(() => {
    const svg = overlay.current!;
    const root = svg.parentElement!;
    const preview = viewport.current!;
    const thread = root.querySelector("[data-setup-thread]")!;
    const desk = preview.querySelector("[data-pane]")!;
    const pairs = Array.from(svg.querySelectorAll("g")).flatMap(group => {
      const href = group.dataset.href;
      const source = root.querySelector<HTMLElement>(`[data-product-choice="${href}"]`);
      const icon = preview.querySelector<HTMLElement>(`[data-product-icon="${href}"]`);
      return source && icon ? [{ group, source, icon, paths: group.querySelectorAll("path"), dot: group.querySelector("circle")! }] : [];
    });
    if (!pairs.length) return;

    let frame = 0;
    function draw() {
      frame = 0;
      if (!svg.clientWidth) return;
      const bounds = preview.getBoundingClientRect();
      const chat = thread.getBoundingClientRect();
      for (const { group, source, icon, paths, dot } of pairs) {
        const a = source.getBoundingClientRect();
        const b = icon.getBoundingClientRect();
        const x = a.right + 5, y = a.top + a.height / 2;
        const end = b.left - 4, cy = b.top + b.height / 2;
        const visible = end > x && y > chat.top && y < chat.bottom &&
          b.left >= bounds.left && b.right <= bounds.right && cy > bounds.top && cy < bounds.bottom;
        group.style.visibility = visible ? "visible" : "hidden";
        if (!visible) continue;
        const mid = (x + end) / 2;
        const curve = `M${x} ${y} C${mid} ${y} ${mid} ${cy} ${end} ${cy}`;
        paths.forEach(path => path.setAttribute("d", curve));
        dot.setAttribute("transform", `translate(${end} ${cy})`);
      }
      // CSS zoom and entrance animations don't trigger a ResizeObserver.
      if (root.getAnimations({ subtree: true }).some(a => a.playState === "running" && a.effect?.getTiming().iterations !== Infinity)) schedule();
    }
    function schedule() {
      if (!frame) frame = requestAnimationFrame(draw);
    }
    const resize = new ResizeObserver(schedule);
    const pull = new MutationObserver(schedule);
    resize.observe(svg);
    resize.observe(thread);
    pull.observe(desk, { attributeFilter: ["style"] });
    for (const { source, icon } of pairs) {
      resize.observe(source);
      pull.observe(source, { attributeFilter: ["style"] });
      pull.observe(icon, { attributeFilter: ["style"] });
    }
    root.addEventListener("scroll", schedule, true);
    schedule();
    return () => {
      cancelAnimationFrame(frame);
      resize.disconnect();
      pull.disconnect();
      root.removeEventListener("scroll", schedule, true);
    };
  }, [nav, viewport]);
  return <svg className={styles.links} ref={overlay} aria-hidden="true">
    {nav.filter(item => item.preview === "product").map(item => <g key={item.href} data-href={item.href} data-enabled={item.enabled}>
      <path pathLength="1" /><path className={styles.tip} pathLength="1" /><circle r="3" />
    </g>)}
  </svg>;
}

export function SetupWorkspacePreview({ step, account, photo, authority, products, connected, example, onPhoto, onConnect, disabled }: {
  step: SetupStep; account: Account; photo?: string; authority: Authority; products: Product[]; connected?: Installation;
  example: Example; onPhoto: () => void; onConnect?: () => void; disabled: boolean;
}) {
  const container = useRef<HTMLDivElement>(null);
  const [view, setView] = useState<{ scene: string; pane: Pane; wide: boolean }>();
  const [examplePrompt, setExamplePrompt] = useState("");
  const [filter, setFilter] = useState("");
  const [position, setPosition] = useState({ x: 0, y: 0 });
  const [extent, setExtent] = useState({ w: 0, h: 0 });
  const drag = useRef<{ x: number; y: number } | null>(null);
  // Keep the shortcut and its line mounted so a second tap can reverse the
  // transition in place. Disabled shortcuts leave the tab order immediately.
  const nav = useMemo(() => {
    const enabled = new Set(quicknavItems(products).map(item => item.href));
    return quicknavItems(products.map(product => ({ ...product, enabled: true })))
      .map(item => ({ ...item, enabled: enabled.has(item.href) }));
  }, [products]);
  // A new selection should bring the rail back even after exploring another pane.
  const scene = step === "products" ? nav.filter(item => item.enabled).map(item => item.href).join("|") : step;
  const pane = view?.scene === scene ? view.pane : step;
  const wide = view?.scene === scene && view.wide;
  const compact = !wide && ["products", "connect", "agents", "pricing"].includes(pane);
  const full = wide || pane === "profile" || pane === "home" || pane === "ready";
  const compactChart = pane === "pricing" && !wide && extent.h < 300;
  const [cx, cy, w, h] = compactChart ? [408, 255, 420, 230] : frames[wide ? "home" : pane];
  const scale = Math.min(extent.w / w, extent.h / h, 1.95);
  const menu = pane === "photo" || (pane === "profile" && (account.profile?.username || photo));
  const active = pane === "agents" || pane === "connect" || pane === "products" || pane === "pricing" ? pane : undefined;
  const reset = () => open(step === "profile" ? "home" : step);
  function open(next: Pane) {
    setView({ scene, pane: next, wide: false });
    setPosition({ x: 0, y: 0 });
    setFilter("");
  }
  useLayoutEffect(() => {
    const root = container.current!;
    const observer = new ResizeObserver(([entry]) => setExtent({ w: entry.contentRect.width, h: entry.contentRect.height }));
    observer.observe(root);
    return () => observer.disconnect();
  }, []);
  if (view && view.scene !== scene) { setView(undefined); setPosition({ x: 0, y: 0 }); }

  const profile = account.profile?.username ? "@" + account.profile.username : account.profile?.nickname || "Your profile";
  function iconButton(name: WorkspaceIconName, label: string, next: Pane, selected = false) {
    return <button type="button" title={label} data-label={label} aria-label={label + " preview"}
      className={styles.shortcut} aria-current={selected ? "page" : undefined} onClick={() => {
        if (name === "newChat") setExamplePrompt("");
        open(next);
      }}>
      <WorkspaceIcon name={name} width={19} height={19} /><span>{label}</span>
    </button>;
  }
  return (<>
    <section className={styles.viewport} ref={container} aria-label="Interactive workspace preview"
      data-products={step === "products" || pane === "products" || undefined}
      onPointerDown={event => {
        if (event.button !== 0 || (event.target as HTMLElement).closest("button, input, a")) return;
        drag.current = { x: event.clientX - position.x, y: event.clientY - position.y };
        event.currentTarget.setPointerCapture(event.pointerId);
        event.currentTarget.dataset.dragging = "";
      }}
      onLostPointerCapture={event => { drag.current = null; delete event.currentTarget.dataset.dragging; }}
      onDoubleClick={event => { if (!(event.target as HTMLElement).closest("button, input, a")) reset(); }}
      onPointerMove={event => {
        if (!drag.current) return;
        const clamp = (value: number, size: number) => Math.min(size * .38, Math.max(-size * .38, value));
        if (!view) setView({ scene, pane, wide });
        setPosition({ x: clamp(event.clientX - drag.current.x, extent.w), y: clamp(event.clientY - drag.current.y, extent.h) });
      }}>
      <div aria-hidden="true" className={styles.field} />
      <div className={styles.desk} data-pane={pane} data-compact={compact || undefined}
        onFocus={event => {
          if (!event.target.matches(":focus-visible")) return;
          const bounds = container.current!.getBoundingClientRect();
          const item = event.target.getBoundingClientRect();
          if (item.left < bounds.left || item.right > bounds.right || item.top < bounds.top || item.bottom > bounds.bottom) {
            setView({ scene, pane, wide: true });
            setPosition({ x: 0, y: 0 });
          }
        }} style={{
        transform: `translate(${position.x}px,${position.y}px) scale(${scale}) translate(${-cx}px,${-cy}px)`,
      }}>
        <div className={styles.toolbar}>
          <span className="wordmark">canter</span>
          <span className={styles.history}><ArrowLeft size={16} /><ArrowRight size={16} /></span>
          <button type="button" className={styles.location} onClick={() => open("home")} aria-label="Return preview to Home">
            <WorkspaceIcon name={active ? icons[active] : "home"} width={15} height={15} />
            {active ? titles[active] : "Home"}
          </button>
          <WorkspaceEdge />
          <div className={styles.tools}>
            {iconButton("search", "Search", "search")}
            {iconButton("inbox", "Notifications", "inbox")}
            {iconButton("gear", "Settings", "products", active === "products")}
          </div>
        </div>
        <div className={styles.rail}>
          {iconButton("home", "Home", "home", !active)}
          {pane !== "products" && iconButton("newChat", "New chat", "home")}
          {nav.slice(1).filter(item => pane === "products" || item.wren).map(item => <button type="button" key={item.href} data-label={item.label} title={item.label}
            className={styles.shortcut} aria-label={item.label + " navigation preview"}
            inert={!item.enabled} aria-hidden={!item.enabled || undefined}
            data-product-icon={pane === "products" && item.preview === "product" ? item.href : undefined}
            onClick={() => {
              open("products");
              if (step === "products" && item.preview === "product") {
                container.current?.parentElement?.querySelector<HTMLElement>(`[data-product-choice="${item.href}"]`)?.focus();
              }
            }}>
            <WorkspaceIcon name={item.wren ? "wrens" : item.icon ?? "agent"} width={20} height={20} /><span>{item.label}</span>
          </button>)}
          <hr />
          {quicknavWorkspaceItems.map(item => panes[item.href] ? <div key={item.href}>{iconButton(item.icon!, item.label, panes[item.href], panes[item.href] === active || (active === "agents" && item.href === "/app/agents"))}</div>
            : <span key={item.href} data-label={item.label}><WorkspaceIcon name={item.icon!} width={19} height={19} /></span>)}
          <div className={styles.account}>
            <button type="button" title="Profile" aria-label="Profile preview" onClick={step === "photo" && menu ? onPhoto : () => open(pane === "photo" ? "home" : "photo")}>
              <AccountAvatar account={account} size={28} preview={photo} /><span>{profile}</span>
            </button>
          </div>
        </div>
        {menu && <button type="button" className={styles.identity} onClick={step === "photo" ? onPhoto : () => open("photo")}
          aria-label={step === "photo" ? "Choose a profile photo" : "Zoom in on profile"} disabled={disabled}>
          <AccountAvatar account={account} size={45} status preview={photo} />
          <span><strong>{profile}</strong>
            <small>{presenceLabels[account.profile?.presence ?? "online"]}</small></span><ChevronRight size={17} />
        </button>}
        <div className={styles.center} key={pane}>
          {pane === "agents" ? <AccessExample value={authority} />
            : pane === "connect" ? <div className={styles.connect}>
              <ConnectionGraphic stage={connected ? "connected" : "start"} harness={connected?.harness} />
              <strong>{connected ? connected.name : "Connect your agent"}</strong>
              <span>{permissionName(authority)}</span>
              {onConnect && <button type="button" onClick={onConnect} disabled={disabled}>
                {connected ? "Connect another" : "Get connection prompt"}<ArrowRight size={15} />
              </button>}
            </div>
            : pane === "products" ? <div className={styles.productList}>
              <strong>Studio</strong>
              {nav.filter(item => item.preview === "product" && !item.wren).map(item =>
                <div key={item.href} data-enabled={item.enabled}>
                  <WorkspaceIcon name={item.icon!} width={19} height={19} />{item.label}
                  {item.enabled && <Check size={16} />}
                </div>)}
            </div>
            : pane === "pricing" ? <PricingPreview example={example} compact={compactChart} />
            : pane === "home" || pane === "profile" || pane === "ready" ? <div className={styles.shortcuts}>
              <strong>What are we working on?</strong>
              {suggestions.map(item => <button key={item.name} type="button" aria-pressed={examplePrompt === item.text}
                onClick={() => setExamplePrompt(current => current === item.text ? "" : item.text)}>
                <WorkspaceIcon name={item.icon} width={17} height={17} />{item.name}<ArrowRight size={15} />
              </button>)}
            </div> : null}
        </div>
        {pane === "search" && <div className={styles.search}>
          <input placeholder="Search workspace" aria-label="Search preview" value={filter} onChange={event => setFilter(event.target.value)} />
          {Object.keys(searchPages).filter(label => label.toLowerCase().includes(filter.toLowerCase())).map(label =>
            <button type="button" key={label} onClick={() => open(searchPages[label])}>{label}</button>)}
        </div>}
        {pane === "inbox" && <button type="button" className={styles.inbox} onClick={reset}><Check size={17} />You’re all caught up.</button>}
        <button type="button" className={styles.composer} inert={!["home","profile","ready"].includes(pane)} aria-label="Preview agent conversation" onClick={() => open(pane === "agents" ? "home" : "agents")}>
          <WorkspaceIcon name="plus" width={18} height={18} />
          <span>{["home", "profile", "ready"].includes(pane) && examplePrompt || "Ask Canter anything…"}</span>
          <Mic size={16} /><WorkspaceIcon name="arrow" width={18} height={18} />
        </button>
      </div>
      <button type="button" className={styles.fit} aria-label={full ? "Zoom in" : "Show full workspace"} onClick={() => {
        if (full) open(wide && !["home", "profile", "ready"].includes(pane) ? pane : "photo");
        else { setView({ scene, pane, wide: true }); setPosition({ x: 0, y: 0 }); }
      }}>{full ? <Minimize2 size={16} /> : <Maximize2 size={16} />}</button>
    </section>
    {step === "products" && pane === "products" && <ProductLinks nav={nav} viewport={container} />}
  </>);
}

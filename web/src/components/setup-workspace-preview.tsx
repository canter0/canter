"use client";

import { useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react";
import { ArrowLeft, ArrowRight, Check, ChevronRight, Maximize2, Mic, Minimize2, ShieldCheck, X } from "lucide-react";
import type { Account, Authority, Installation, Product } from "@/lib/canter-api";
import { presenceLabels } from "@/lib/account-profile";
import { quicknavItems, quicknavWorkspaceItems, type QuicknavItem } from "@/lib/quicknav-items";
import { AccountAvatar } from "./account-avatar";
import { ConnectionGraphic } from "./agent-connection-dialog";
import { permissionLevel, permissionName } from "./agent-permissions";
import { DitherBackground } from "./dither-background";
import { PricingPreview, type Example } from "./setup-pricing";
import type { SetupStep } from "./workspace-setup";
import { WorkspaceIcon, type WorkspaceIconName } from "./workspace-icon";
import styles from "./setup-workspace-preview.module.css";

type Pane = SetupStep | "home" | "search" | "inbox";
// Focus rectangles in the same coordinate space as the workspace below.
// Products and Connect use a compact workspace so both edges stay in view.
const frames: Record<Pane, number[]> = {
  home: [400, 300, 880, 690],
  profile: [400, 300, 880, 690],
  photo: [151, 522, 380, 210],
  products: [240, 202, 606, 568],
  agents: [422, 300, 510, 360],
  connect: [268, 228, 585, 560],
  pricing: [422, 300, 495, 390],
  ready: [400, 300, 880, 690],
  search: [422, 210, 505, 420],
  inbox: [629, 108, 420, 294],
};
const icons = { agents: "settings", connect: "agent", products: "stack", pricing: "usage" } as const;
const titles = { agents: "Permissions", connect: "Agents", products: "Products", pricing: "Usage" };
const searchPages: Record<string, Pane> = { Home: "home", Profile: "photo", Agents: "connect", Products: "products", Usage: "pricing" };
const panes: Record<string, Pane> = {
  "/app": "home", "/app/products": "products", "/app/agents": "connect", "/app/billing": "pricing",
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
  const compact = (pane === "products" || pane === "connect") && !wide;
  const full = wide || pane === "profile" || pane === "home" || pane === "ready";
  const [cx, cy, w, h] = frames[wide ? "home" : pane];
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

  function iconButton(name: WorkspaceIconName, label: string, next: Pane) {
    return <button type="button" title={label} aria-label={label + " preview"} onClick={() => open(next)}>
      <WorkspaceIcon name={name} width={19} height={19} />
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
      <DitherBackground className={styles.field} night />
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
          <button type="button" className={styles.tab} onClick={() => open("home")} aria-label="Return preview to Home">
            <WorkspaceIcon name={active ? icons[active] : "home"} width={15} height={15} />
            {active ? titles[active] : "Home"}<X size={12} />
          </button>
          {iconButton("plus", "New tab", "home")}
          <div className={styles.tools}>
            {iconButton("search", "Search", "search")}
            {iconButton("inbox", "Notifications", "inbox")}
            {iconButton("gear", "Settings", "agents")}
          </div>
        </div>
        <svg className={styles.outline} width="100%" height="100%" aria-hidden>
          <path d="M48 157 Q48 148 56 140 L71 125 Q79 117 79 107 V96 Q79 84 91 84 H334 Q344 84 351 77 L374 54 Q381 47 393 47 H637 Q646 47 653 54 L675 76 Q683 84 693 84 H781 Q793 84 793 96 V580 Q793 593 780 593 H60 Q48 593 48 581 Z" transform="translate(0 -37) scale(1 1.062)" />
          <path d="M48 130 Q48 120 56 112 L71 97 Q79 89 79 79 V64 Q79 52 91 52 H493 Q505 52 505 64 V436 Q505 449 492 449 H60 Q48 449 48 437 Z" />
        </svg>
        <div className={styles.rail}>
          <div className={styles.home}>{iconButton("home", "Home", "home")}{iconButton("plus", "New conversation", "home")}</div>
          {nav.slice(1).map(item => <button type="button" key={item.href} title={item.label} aria-label={item.label + " navigation preview"}
            inert={!item.enabled} aria-hidden={!item.enabled || undefined}
            data-product-icon={pane === "products" && item.preview === "product" ? item.href : undefined}
            onClick={() => {
              open("products");
              if (step === "products" && item.preview === "product") {
                container.current?.parentElement?.querySelector<HTMLElement>(`[data-product-choice="${item.href}"]`)?.focus();
              }
            }}>
            <WorkspaceIcon name={item.icon ?? "agent"} width={20} height={20} />
          </button>)}
          <hr />
          {quicknavWorkspaceItems.map(item => panes[item.href] ? <div key={item.href}>{iconButton(item.icon!, item.label, panes[item.href])}</div>
            : <span key={item.href}><WorkspaceIcon name={item.icon!} width={19} height={19} /></span>)}
          <div className={styles.account}>
            {iconButton("customize", "Customize", "products")}
            <button type="button" title="Profile" aria-label="Profile preview" onClick={step === "photo" && menu ? onPhoto : () => open(pane === "photo" ? "home" : "photo")}>
              <AccountAvatar account={account} size={31} status preview={photo} />
            </button>
          </div>
        </div>
        {menu && <button type="button" className={styles.identity} onClick={step === "photo" ? onPhoto : () => open("photo")}
          aria-label={step === "photo" ? "Choose a profile photo" : "Zoom in on profile"} disabled={disabled}>
          <AccountAvatar account={account} size={45} status preview={photo} />
          <span><strong>{account.profile?.username ? "@" + account.profile.username : account.profile?.nickname || "Your profile"}</strong>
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
            : pane === "pricing" ? <PricingPreview example={example} />
            : <span className="wordmark">canter</span>}
        </div>
        {pane === "search" && <div className={styles.search}>
          <input placeholder="Search workspace" aria-label="Search preview" value={filter} onChange={event => setFilter(event.target.value)} />
          {Object.keys(searchPages).filter(label => label.toLowerCase().includes(filter.toLowerCase())).map(label =>
            <button type="button" key={label} onClick={() => open(searchPages[label])}>{label}</button>)}
        </div>}
        {pane === "inbox" && <button type="button" className={styles.inbox} onClick={reset}><Check size={17} />You’re all caught up.</button>}
        <button type="button" className={styles.composer} inert={pane === "photo" && !wide} aria-label="Preview agent conversation" onClick={() => open(pane === "agents" ? "home" : "agents")}>
          <WorkspaceIcon name="plus" width={18} height={18} />Ask Canter anything…<Mic size={16} /><WorkspaceIcon name="arrow" width={18} height={18} />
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

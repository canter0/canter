"use client";

import { useEffect, useRef, useState, type ButtonHTMLAttributes, type FocusEvent, type ReactNode } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { sessionUpdatedAt } from "./conversation-list";
import { pullControl } from "./control-pull";
import { MotionPresence } from "./motion-presence";
import { WorkspaceIcon } from "./workspace-icon";
import { WorkspaceGlass } from "./workspace-glass";
import { WrenMark } from "./wren-mark";
import { useShellMotion } from "./use-shell-motion";
import { useWorkspace } from "./workspace-context";
import { AccountAvatar } from "./account-avatar";
import { profileName } from "@/lib/account-profile";
import { quicknavFooterItems, quicknavItems, quicknavWorkspaceItems, studioNavItems, type QuicknavItem } from "../lib/quicknav-items";
import styles from "./quicknav.module.css";

const hoverDelay = 150;
const homeExcluded = ["/app/wrens", "/app/settings", "/app/account", ...quicknavWorkspaceItems.map(item => item.href), "/app/sandboxes", "/app/customize", "/app/ci", "/app/studio", "/app/vps"];

export function Quicknav({ className = "", inert, onNavigate, onTabClick, account, onCompose }: { className?: string; inert?: boolean; onNavigate?: () => void; onTabClick?: React.MouseEventHandler; onCompose?: () => void; account?: ReactNode }) {
  const pathname = usePathname();
  const { data, locations } = useWorkspace();
  const rail = useRef<HTMLElement>(null);
  const hasCompose = !!onCompose;
  const showCompose = hasCompose && (pathname === "/app" || pathname.startsWith("/app/conversations/"));
  useShellMotion(rail, "compose", showCompose);
  const studio = locations.mode === "studio";
  const [home, ...products] = studio ? studioNavItems(data?.products)
    : quicknavItems(data?.products).filter(item => item.href === "/app" || item.wren);
  const tools = quicknavWorkspaceItems.filter(item => !studio || item.href !== "/app/agents");
  const accountName = data?.account ? profileName(data.account) : "Account";
  return <nav onPointerDownCapture={pullControl} ref={rail} data-compose={showCompose || undefined} className={`${styles.rail} ${className}`} aria-label="Quicknav" inert={inert} onClick={onTabClick} onAuxClick={onTabClick}>
    {onCompose && <svg className={styles.homeShoulder} viewBox="0 0 54 80" width="54" height="80" aria-hidden="true" focusable="false">
      <path d="M.5 82 V75.5 Q.5 66.5 7.5 59.5 L27.5 39.5 Q34.5 32.5 34.5 23.5 V16.5 Q34.5 .5 50.5 .5 H56 V-2 H-2 V82 Z" vectorEffect="non-scaling-stroke" />
    </svg>}
    <div className={styles.group}>
      <div className={onCompose ? styles.home : undefined} data-glass-host={onCompose ? true : undefined}>
        {onCompose && <WorkspaceGlass surface="selection" />}
        <RailItem item={showCompose ? { ...home, preview: undefined } : home} pathname={pathname} onNavigate={onNavigate} />
        {onCompose && <button type="button" className={styles.create} disabled={!showCompose} aria-hidden={!showCompose} aria-label="New conversation" title="New conversation · A + N" onClick={onCompose}>
          <WorkspaceIcon name="plus" width="18" height="18" />
        </button>}
      </div>
      {products.map(item => <RailItem key={item.href} item={item} pathname={pathname} onNavigate={onNavigate} />)}
    </div>
    <div className={`${styles.group} ${styles.workspace}`}>{tools.map(item => <RailItem key={item.href} item={item} pathname={pathname} onNavigate={onNavigate} />)}</div>
    <div className={`${styles.group} ${styles.footer}`}>{!studio && quicknavFooterItems.map(item => <RailItem key={item.href} item={item} pathname={pathname} onNavigate={onNavigate} />)}
      {account ?? <Link href="/app/account" data-pull draggable={false} className={styles.profile} aria-label={`Profile for ${accountName}`} title="Profile" aria-current={pathname.startsWith("/app/account") ? "location" : undefined} onNavigate={onNavigate}><ProfileAvatar name={accountName} /></Link>}
    </div>
  </nav>;
}

function ProfileAvatar({ name }: { name: string }) {
  const { data } = useWorkspace();
  if (data?.account) return <AccountAvatar account={data.account} status />;
  return <span className={styles.avatar} aria-hidden="true">{name.slice(0, 1).toUpperCase()}</span>;
}

export function ProfileButton({ name, children, ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { name: string }) {
  return <button type="button" className={styles.profile} {...props}>{children}<ProfileAvatar name={name} /></button>;
}

function RailItem({ item, pathname, onNavigate }: { item: QuicknavItem; pathname: string; onNavigate?: () => void }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const timer = useRef(0);
  const current = item.href === "/app" ? !homeExcluded.some(path => pathname.startsWith(path)) : pathname.startsWith(item.href);
  const preview = item.preview && !(current && item.preview === "product");
  const schedule = (next: boolean) => {
    window.clearTimeout(timer.current);
    if (preview) timer.current = window.setTimeout(() => setOpen(next), next ? hoverDelay : 120);
  };
  useEffect(() => () => window.clearTimeout(timer.current), []);
  const navigate = () => { window.clearTimeout(timer.current); setOpen(false); onNavigate?.(); };
  function blur(event: FocusEvent<HTMLDivElement>) {
    if (!(event.relatedTarget instanceof Node && root.current?.contains(event.relatedTarget))) setOpen(false);
  }
  return <div ref={root} className={styles.item} onPointerEnter={event => { if (event.pointerType === "mouse" && window.matchMedia("(hover: hover)").matches) schedule(true); }} onPointerLeave={event => { if (event.pointerType === "mouse") schedule(false); }} onFocus={event => { if (preview && event.target instanceof Element && event.target.matches(":focus-visible") && window.matchMedia("(hover: hover)").matches) setOpen(true); }} onBlur={blur} onKeyDown={event => { if (event.key === "Escape") setOpen(false); }}>
    <Link href={item.href} prefetch={item.href === "/app"} aria-label={item.label} title={item.preview ? undefined : item.label} aria-current={current ? "location" : undefined} className={styles.link} data-pull draggable={false} data-glass-host={current || undefined} onNavigate={navigate}>{current && <WorkspaceGlass />}{item.wren ? <WrenMark /> : <WorkspaceIcon name={item.icon ?? "apps"} width="20" height="20" />}</Link>
    {preview ? <MotionPresence open={open}><div className={styles.card} data-glass-host><WorkspaceGlass surface="frost" /><RailPreview item={item} onNavigate={navigate} /></div></MotionPresence> : null}
  </div>;
}

function RailPreview({ item, onNavigate }: { item: QuicknavItem; onNavigate: () => void }) {
  const { data } = useWorkspace();
  if (item.preview === "recent") {
    const recent = (data?.conversations ?? []).slice(0, 3);
    return <>
      <Link className={styles.cardAction} href="/app?compose=1" onNavigate={onNavigate}><WorkspaceIcon name="plus" width="16" height="16" />New conversation</Link>
      <div className={styles.cardSeparator} />
      <p className={styles.cardLabel}>Recent</p>
      {recent.length ? recent.map(conversation => <Link key={conversation.id} className={styles.cardRow} href={`/app/conversations/${encodeURIComponent(conversation.id)}`} onNavigate={onNavigate}><span>{conversation.title || "Untitled conversation"}</span><small>{sessionUpdatedAt(conversation.updatedAt)}</small></Link>) : <p className={styles.cardEmpty}>No conversations yet</p>}
    </>;
  }
  return <>
    <p className={styles.cardTitle}>{item.label}</p>
    {item.description ? <p className={styles.cardText}>{item.description}</p> : null}
    <Link className={styles.cardAction} href={item.href} onNavigate={onNavigate}>Open {item.label}<WorkspaceIcon name="right" width="14" height="14" /></Link>
  </>;
}

"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import type { MouseEventHandler, ReactNode } from "react";
import { Activity, Blocks, Bot, Gauge, House, LayoutGrid, MessageSquare, PanelLeft, Search, Settings2, SquarePen, X, type UIIcon } from "@/components/ui-icons";
import { useWorkspace } from "./workspace-context";
import { ExperienceSwitch } from "./experience-switch";
import { resourceIcons } from "./work-rows";
import { pullControl } from "./control-pull";
import styles from "./desk-navigation.module.css";

type Props = {
  account: ReactNode;
  compact: boolean;
  mobile: boolean;
  inert: boolean;
  onCompose: () => void;
  onSearch: () => void;
  onToggle: () => void;
  onTabClick: MouseEventHandler;
};

export function DeskNavigation({ account, compact, mobile, inert, onCompose, onSearch, onToggle, onTabClick }: Props) {
  const { data, locations, prefetchConversation } = useWorkspace();
  const pathname = usePathname();
  const studio = locations.mode === "studio";
  const enabled = (id: string) => data?.products?.some(product => product.id === id && product.enabled);
  const recent = data?.conversations?.slice(0, 12);
  function item(href: string, Icon: UIIcon, label: string) {
    const active = pathname === href || (href !== "/app" && pathname.startsWith(href + "/"));
    return <Link className={styles.item} href={href} aria-current={active ? "page" : undefined}
      prefetch={false} title={compact ? label : undefined} aria-label={label} draggable={false}>
      <Icon /><span>{label}</span>
    </Link>;
  }
  return <nav className={styles.rail} onPointerDownCapture={pullControl} data-compact={compact || undefined}
    aria-label={studio ? "Studio" : "Chat"} inert={inert} onClick={onTabClick} onAuxClick={onTabClick}>
    <div className={styles.top}>
      {!compact && <><Link href={studio ? "/app/studio" : "/app"} className={`wordmark ${styles.logo}`} aria-label="Canter home">canter</Link>
        <ExperienceSwitch /></>}
      <button type="button" onClick={onToggle} aria-label={mobile ? "Close navigation" : compact ? "Expand navigation" : "Collapse navigation"}>
        {mobile ? <X /> : <PanelLeft />}
      </button>
    </div>
    <button type="button" className={styles.search} onClick={onSearch} aria-label="Search workspace" title={compact ? "Search workspace" : undefined}>
      <Search /><span>Search</span><kbd>⌘ K</kbd>
    </button>
    <div className={styles.scroll}>
      {studio ? <>
        {item("/app/studio", LayoutGrid, "Overview")}
        {enabled("sandboxes") && item("/app/sandboxes", resourceIcons.Sandboxes, "Sandboxes")}
        {enabled("ci") && item("/app/ci", resourceIcons.CI, "CI")}
        {item("/app/vps", resourceIcons.VPS, "VPS")}
      </> : <>
        {item("/app", House, "Home")}
        <button type="button" onClick={onCompose} className={styles.item} aria-label="New chat" title={compact ? "New chat" : undefined}>
          <SquarePen /><span>New chat</span>
        </button>
        {item("/app/agents", Bot, "Agents")}
        {enabled("wrens") && item("/app/wrens", MessageSquare, "Wrens")}
      </>}
      <h2>Workspace</h2>
      {item("/app/system", Blocks, "Apps")}
      {item("/app/changes", Activity, "Activity")}
      {item("/app/billing", Gauge, "Usage")}
      {!studio && item("/app/customize", Settings2, "Customize")}
      {!studio && !compact && !!recent?.length && <>
        <h2>Recent</h2>
        {recent.map(c => {
          const href = `/app/conversations/${encodeURIComponent(c.id)}`;
          return <Link key={c.id} href={href} title={c.title} className={styles.item} prefetch={false} aria-current={pathname === href ? "page" : undefined}
            onPointerEnter={() => prefetchConversation(c.id)} onFocus={() => prefetchConversation(c.id)}>
            <span>{c.title || "New conversation"}</span>
          </Link>;
        })}
      </>}
    </div>
    <div className={styles.bottom}>{account}</div>
  </nav>;
}

"use client";

import Link from "next/link";
import { useRef, useState } from "react";
import { WorkspaceIcon, type WorkspaceIconName } from "./workspace-icon";
import { WorkspaceGlass } from "./workspace-glass";
import { MotionNav } from "./motion-nav";
import styles from "./settings.module.css";

type SettingsItem = {
  label: string;
  href: string;
  icon: WorkspaceIconName;
  keywords?: string;
  chevron?: boolean;
};

const groups: { title: string; items: SettingsItem[] }[] = [
  { title: "Personal", items: [{ label: "Profile", href: "/app/account", icon: "profile" }, { label: "Security", href: "/app/account/security", icon: "lock" }, { label: "API", href: "/app/account/api", icon: "terminal" }, { label: "Connections", href: "/app/account/connections", icon: "apps" }] },
  { title: "Organization", items: [
    { label: "General", href: "/app/settings", icon: "settings" },
    { label: "People", href: "/app/settings/people", icon: "profile" },
    { label: "Products", href: "/app/settings/products", icon: "apps" },
    { label: "Memory", href: "/app/settings/memory", icon: "agent" },
    { label: "Audit log", href: "/app/settings/audit", icon: "activity" },
    { label: "Billing", href: "/app/billing", icon: "plans", chevron: true, keywords: "usage invoices plans payment" },
  ] },
  { title: "Resources & access", items: [{ label: "Secrets", href: "/app/settings/secrets", icon: "lock" }, { label: "Agents", href: "/app/settings/agent", icon: "agent", keywords: "permissions approval defaults access" }] },
];

export function settingsIcon(active: string): WorkspaceIconName {
  return groups.flatMap(group => group.items).find(item => item.label === active)?.icon ?? "gear";
}

export function SettingsNavigation({ active }: { active: string }) {
  const [search, setSearch] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const query = search.trim().toLowerCase();
  const filtered = groups.map(group => ({
    ...group,
    items: group.items.filter(item => `${group.title} ${item.label} ${item.keywords ?? ""}`.toLowerCase().includes(query)),
  }));
  const resultCount = filtered.reduce((count, group) => count + group.items.length, 0);
  return <MotionNav name="settings" className={styles.navigation} label="Settings navigation">
    <Link href="/app" aria-label="Back to organization" className={styles.back}><WorkspaceIcon className={styles.backIcon} name="right" width="16" height="16" /><span>Settings</span></Link>
    <div className={styles.search} data-glass-host><WorkspaceGlass surface="selection" /><WorkspaceIcon name="search" width="15" height="15" /><input ref={input} type="search" aria-label="Search settings" placeholder="Search settings" value={search} onChange={event => setSearch(event.target.value)} onKeyDown={event => { if (event.key === "Escape" && search) { event.preventDefault(); event.stopPropagation(); setSearch(""); } }} />{search ? <button className={styles.clearSearch} type="button" aria-label="Clear settings search" onClick={() => { setSearch(""); input.current?.focus(); }}><WorkspaceIcon name="close" width="14" height="14" /></button> : null}</div>
    <span className="sr-only" role="status">{query ? `${resultCount} matching settings` : ""}</span>
    {filtered.map(group => group.items.length ? <div className={styles.navGroup} key={group.title}>
      <h2>{group.title}</h2>
      {group.items.map(item => <Link key={item.href} href={item.href} aria-current={active === item.label ? "page" : undefined}>
        <WorkspaceIcon name={item.icon} width="16" height="16" />
        <span>{item.label}</span>
        {item.chevron && <WorkspaceIcon className={styles.navChevron} name="chevron" width="14" height="14" />}
      </Link>)}
    </div> : null)}
    {!resultCount ? <div className={styles.searchEmpty}><p>No settings match “{search.trim()}”.</p><button type="button" onClick={() => { setSearch(""); input.current?.focus(); }}>Clear search</button></div> : null}
  </MotionNav>;
}

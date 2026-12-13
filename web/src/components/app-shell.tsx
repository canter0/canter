"use client";
import { WrenShell } from "./wren-shell";
import { SandboxShell } from "./sandbox-shell";
import {selectWorkspace,openSelectedWorkspace,workspaceDisplayName} from "@/lib/workspace-selection";
import { CreateOrganizationDialog } from "./create-organization-dialog";

import { ConnectAgentButton } from "./connect-agent-button";
import { useSurfaceWorkspace } from "./embedded-app-surface";
import { agentIsConnected } from "@/lib/canter-api";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { shortcutPages, shortcutLabel } from "@/lib/a-shortcuts";
import type { SpotlightCommand } from "@/lib/spotlight";
import { useAShortcuts, useShortcutPreference } from "./use-a-shortcuts";
import { SettingsNavigation } from "./settings-navigation";
import type {} from "react/canary";
import { type ReactNode, useState, useEffect, useLayoutEffect, useRef, useCallback, useId, useSyncExternalStore, ViewTransition } from "react";
import { usePopover } from "./use-popover";
import { useMediaQuery } from "./use-media-query";
import { useFocusContainment } from "./use-focus-containment";
import { moveMenuFocus } from "@/lib/interaction";
import { useWorkspace, useSessionTabs } from "./workspace-context";
import { isSessionTabHref } from "@/lib/session-tabs";
import { WorkspaceIcon, type WorkspaceIconName } from "./workspace-icon";
import { ProfileButton, Quicknav } from "./quicknav";
import { AccountAvatar } from "./account-avatar";
import { profileName, presenceLabels } from "@/lib/account-profile";
import profileStyles from "./account-profile.module.css";
import { WorkspaceInbox } from "./workspace-inbox";
import { WorkspaceLoading } from "./workspace-loading";
import { ConversationList } from "./conversation-list";
import { ConversationSearch } from "./conversation-search";
import { SessionTabs } from "./session-tabs";
import { MorphLabel } from "./conversation-motion";
import { ReleaseUpdateNotice } from "./release-update-notice";
import { MotionNav } from "./motion-nav";
import { MotionPresence } from "./motion-presence";
import styles from "./workspace.module.css";

export function Metric({ label, value }: { label: string; value: string }) {
  return <div className="border-l border-[var(--rule)] pl-5"><div className="meta">{label}</div><div className="mt-2 text-[22px]"><MorphLabel text={value} /></div></div>;
}

export function SectionHeader({ left, right }: { left: string; right?: string }) {
  return <div className="flex justify-between border-b border-[var(--rule-strong)] pb-3 text-[10px] tracking-[0.075em]"><span>{left}</span>{right ? <span>{right}</span> : null}</div>;
}

function subscribeToPageFocus(onChange: () => void) {
  window.addEventListener("focus", onChange);
  window.addEventListener("blur", onChange);
  document.addEventListener("visibilitychange", onChange);
  return () => {
    window.removeEventListener("focus", onChange);
    window.removeEventListener("blur", onChange);
    document.removeEventListener("visibilitychange", onChange);
  };
}

function pageIsFocused() {
  return document.visibilityState !== "hidden" && document.hasFocus();
}

function serverPageIsFocused() { return true; }

type NavItem = "Home" | "Task" | "System" | "Changes" | "Agents" | "Account" | "Billing" | "Customize" | "Wrens" | "Products" | "Sandboxes" | "CI";
const navigation: Array<{ label: string; active: NavItem; href: string; icon: WorkspaceIconName; key: string }> = [
  { label: "New session", active: "Home", href: "/app", icon: "plus", key: "n" },
  { label: "Apps", active: "System", href: "/app/system", icon: "apps", key: "s" },
  { label: "Activity", active: "Changes", href: "/app/changes", icon: "activity", key: "d" },
  { label: "Agents", active: "Agents", href: "/app/agents", icon: "agent", key: "g" },
  { label: "Usage", active: "Billing", href: "/app/billing", icon: "usage", key: "b" },
  { label: "Customize", active: "Customize", href: "/app/customize", icon: "customize", key: "c" },
];

type BrowserNavigation = EventTarget & { canGoBack: boolean; canGoForward: boolean };
function browserNavigation() { return (window as Window & { navigation?: BrowserNavigation }).navigation; }
function subscribeToNavigation(changed: () => void) {
  const navigation = browserNavigation();
  let active = true;
  // Next updates history during its insertion effect. Notify React after that
  // commit, rather than synchronously re-rendering from currententrychange.
  const notify = () => queueMicrotask(() => { if (active) changed(); });
  window.addEventListener("popstate", notify);
  navigation?.addEventListener("currententrychange", notify);
  return () => { active = false; window.removeEventListener("popstate", notify); navigation?.removeEventListener("currententrychange", notify); };
}
function browserCanGoBack() { return browserNavigation()?.canGoBack ?? window.history.length > 1; }
function browserCanGoForward() { return browserNavigation()?.canGoForward ?? false; }
function noNavigation() { return false; }

function SidebarDropdown({ label, glyph, upward = false, children }: { label: string; glyph: WorkspaceIconName; upward?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const close = useCallback(() => setOpen(false), []);
  const id = useId();
  usePopover(open, root, close);
  return <div ref={root} className={styles.sidebarDropdown} data-upward={upward || undefined}>
    <button type="button" className={styles.iconButton} aria-label={label} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)} onKeyDown={event => { if (["ArrowDown", "ArrowUp"].includes(event.key)) { event.preventDefault(); setOpen(true); } }}><WorkspaceIcon name={glyph} width="20" height="20" /></button>
    <MotionPresence open={open}><div id={id} role="menu" aria-label={label} className={styles.sidebarDropdownPanel} onKeyDown={moveMenuFocus} onClick={event => { if (event.target instanceof Element && event.target.closest('a, [role^="menuitem"]')) close(); }}>{children}</div></MotionPresence>
  </div>;
}

export function AppShell({ active, context, children, onNewInstruction, agentView, settingsNavigation, pageTitle, pageKey, workspaceCommands = [], onboarding = false, onboardingTransition = false, sidebarContent, pageIcon, pageAction, pageTitleAction }: { active: NavItem; context?: string; children: ReactNode; onNewInstruction?: () => void; agentView?: boolean; settingsNavigation?: ReactNode; pageTitle?: string; pageKey?: string; workspaceCommands?: SpotlightCommand[]; onboarding?: boolean; onboardingTransition?: boolean; sidebarContent?: ReactNode | ((closeNavigation: () => void) => ReactNode); pageIcon?: ReactNode; pageAction?: ReactNode; pageTitleAction?: () => void }) {
  const { data, loading, unavailable, error, retry, collapsed, setCollapsed, setPageTitle, releaseUpdate } = useWorkspace();
  const embedded = useSurfaceWorkspace();
  const pageFocused = useSyncExternalStore(subscribeToPageFocus, pageIsFocused, serverPageIsFocused);
  const router = useRouter();
  const shortcuts = useShortcutPreference();
  const [accountOpen, setAccountOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const closeSearch = useCallback(() => setSearchOpen(false), []);
  const accountMenu = useRef<HTMLDivElement>(null);
  const [switchingWorkspace,setSwitchingWorkspace]=useState("");
  const [workspaceSwitchError,setWorkspaceSwitchError]=useState("");
  async function switchWorkspace(id:string){if(switchingWorkspace||id===data?.workspace.id)return;setSwitchingWorkspace(id);setWorkspaceSwitchError("");try{await selectWorkspace(id);openSelectedWorkspace();}catch(cause){setWorkspaceSwitchError(cause instanceof Error?cause.message:"Couldn’t switch organizations.");setSwitchingWorkspace("");}}
  const sidebar = useRef<HTMLElement>(null);
  const navigationTrigger = useRef<HTMLButtonElement>(null);
  const sidebarId = useId();
  const accountId = useId();
  const canGoBack = useSyncExternalStore(subscribeToNavigation, browserCanGoBack, noNavigation);
  const canGoForward = useSyncExternalStore(subscribeToNavigation, browserCanGoForward, noNavigation);
  const [sessionOrder, setSessionOrder] = useState<"recent" | "oldest">("recent");
  const closeAccount = useCallback(() => setAccountOpen(false), []);
  usePopover(accountOpen, accountMenu, closeAccount);
  const pathname = usePathname();
  const isSettings = pathname.startsWith("/app/settings") || pathname.startsWith("/app/account") || pathname.startsWith("/app/billing");
  const settingsActive = pathname.startsWith("/app/settings/people") ? "People" : pathname.startsWith("/app/settings/products") ? "Products" : pathname.startsWith("/app/settings/memory") ? "Memory" : pathname.startsWith("/app/settings/audit") ? "Audit log" : pathname.startsWith("/app/settings/agent") ? "Agents" : pathname.startsWith("/app/settings/secrets") ? "Secrets" : pathname.startsWith("/app/account/connections") ? "Connections" : pathname.startsWith("/app/account") ? "Profile" : pathname.startsWith("/app/billing") ? "Usage" : "General";
  const sidebarSettings = settingsNavigation ?? (isSettings ? <SettingsNavigation active={settingsActive} /> : null);
  const navActive = pathname.startsWith("/app/conversations/") ? "Task" : pathname.startsWith("/app/customize") ? "Customize" : pathname.startsWith("/app/agents") ? "Agents" : pathname.startsWith("/app/system") ? "System" : pathname.startsWith("/app/changes") ? "Changes" : pathname === "/app" ? "Home" : active;
  const conversationTitle = data?.conversations.find(item => pathname === `/app/conversations/${encodeURIComponent(item.id)}`)?.title;
  const title = pageTitle ?? conversationTitle ?? (isSettings ? settingsActive : { Home: "New conversation", Task: "Task", System: "Apps", Changes: "Activity", Agents: "Agents", Account: "Profile", Billing: "Billing", Customize: "Customize", Wrens: "Wrens", Products: "Products", Sandboxes: "Sandboxes", CI: "CI" }[navActive]);
  useLayoutEffect(() => { if (!embedded) setPageTitle(title); }, [title, pathname, embedded, setPageTitle]);
  const [mobileOpen, setMobileOpen] = useState(false);
  const mobile = useMediaQuery("(max-width: 1023px)");
  const sessionTabs = useSessionTabs();
  const showTabs = !!sessionTabs?.state && !mobile && !onboarding;
  const navigationBackdrop = useRef<HTMLDivElement>(null);
  const closeNavigation = useCallback(() => setMobileOpen(false), []);
  const navigationModal = mobile && mobileOpen;
  const customSidebar = typeof sidebarContent === "function" ? sidebarContent(closeNavigation) : sidebarContent;
  useFocusContainment(navigationModal, sidebar, closeNavigation, navigationTrigger, navigationBackdrop);
  useEffect(() => {
    const media = window.matchMedia("(max-width: 1023px)");
    const resize = () => { closeNavigation(); if (media.matches && sidebar.current?.contains(document.activeElement)) navigationTrigger.current?.focus(); };
    media.addEventListener("change", resize);
    return () => media.removeEventListener("change", resize);
  }, [closeNavigation]);
  useEffect(() => {
    if (embedded) return;
    const keyboard = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k" && !event.altKey && !event.repeat && !event.isComposing && !document.querySelector('dialog[open], [aria-modal="true"]')) {
        event.preventDefault();
        setAccountOpen(false);
        setSearchOpen(true);
      }
    };
    window.addEventListener("keydown", keyboard);
    return () => window.removeEventListener("keydown", keyboard);
  }, [embedded]);
  // Cmd/Ctrl-click or middle-click on an internal sidebar destination opens it
  // in a background workspace tab without moving the current tab. External,
  // download, and targeted anchors are left to the browser.
  function interceptTabClick(event: import("react").MouseEvent) {
    const modified = event.type === "click" ? (event.metaKey || event.ctrlKey) : event.type === "auxclick" && event.button === 1;
    if (!modified || !showTabs || !sessionTabs || !(event.target instanceof Element)) return;
    const anchor = event.target.closest("a[href]");
    if (!anchor || anchor.getAttribute("target") || anchor.hasAttribute("download")) return;
    const href = anchor.getAttribute("href");
    if (!href || !isSessionTabHref(href)) return;
    event.preventDefault();
    sessionTabs.openBackground(href);
  }
  function newConversation() {
    setMobileOpen(false);
    if (onNewInstruction) onNewInstruction();
    else router.push("/app?compose=1");
  }
  const commands: SpotlightCommand[] = [
    { id: "new", title: active === "Wrens" ? "New Wren" : "New conversation", key: "n", icon: "plus", run: newConversation },
    { id: "sidebar", title: `${(mobile ? mobileOpen : !collapsed) ? "Close" : "Open"} left sidebar`, key: "q", icon: "panel", run: () => { if(active === "Wrens"){router.push("/app/wrens");return;} setAccountOpen(false); if (mobile) setMobileOpen(value => !value); else setCollapsed(!collapsed); } },
    ...workspaceCommands,
    ...shortcutPages.map(page => ({ ...page, run: () => { setMobileOpen(false); router.push(page.href); } })),
  ];
  useAShortcuts(!embedded && !onboarding && shortcuts.enabled, key => {
    if (key === " ") { setAccountOpen(false); setSearchOpen(true); return true; }
    const command = commands.find(command => command.key === key);
    if (!command) return false;
    command.run();
    return true;
  });
  const connected = data?.installations.filter(agent => agent.harness !== "canter-hosted" && agentIsConnected(agent)) ?? [];
  const accountName = data?.account ? profileName(data.account) : "Account";

  function startNewConversation(event: { preventDefault: () => void }) {
    setMobileOpen(false);
    if (active === "Home" && onNewInstruction) {
      event.preventDefault();
      onNewInstruction();
    }
  }

  const renderNavLink = (item: typeof navigation[number]) => <Link key={item.active} prefetch={true} href={item.href} title={`${item.label} · ${shortcutLabel(item.key)}`} aria-label={item.active === "Home" ? "New conversation" : item.label} aria-current={navActive === item.active ? "page" : undefined} data-motion-nav-skip={item.active === "Home" || undefined} className={styles.navLink} onNavigate={event => {
            setMobileOpen(false);
            if (item.active === "Home") startNewConversation(event);
          }}><WorkspaceIcon name={item.icon} width="20" height="20" /><span>{item.label}</span></Link>;
  const accountControl = <div className={styles.profileAnchor} ref={accountMenu}>
    <ProfileButton name={accountName} aria-label={`Account menu for ${accountName}`} aria-haspopup="menu" aria-controls={accountOpen ? accountId : undefined} aria-expanded={accountOpen} onKeyDown={event => { if (["ArrowDown", "ArrowUp"].includes(event.key)) { event.preventDefault(); setAccountOpen(true); } }} onClick={() => setAccountOpen(!accountOpen)} />
    <MotionPresence open={accountOpen}><div id={accountId} className={styles.accountMenu} role="menu" aria-label="Account" onKeyDown={moveMenuFocus}>
      {data?.account && <div className={profileStyles.menuIdentity}><AccountAvatar account={data.account} size={48} status /><div><strong>{accountName}</strong><small>{data.account.profile?.username ? `@${data.account.profile.username} · ` : ""}{presenceLabels[data.account.profile?.presence ?? "online"]}</small></div>{data.account.profile?.status && <p>{data.account.profile.status}</p>}</div>}
      {(data?.workspaces??(data?[data.workspace]:[])).map(workspace=><button type="button" role="menuitemradio" tabIndex={-1} aria-checked={workspace.id===data?.workspace.id} key={workspace.id} className={styles.workspaceChoice} disabled={!!switchingWorkspace} onClick={()=>void switchWorkspace(workspace.id)}><span>{workspaceDisplayName(workspace.name)}</span><small>{workspace.id===data?.workspace.id?"Current":switchingWorkspace===workspace.id?"Opening…":workspace.role}</small></button>)}
      <button type="button" role="menuitem" tabIndex={-1} className={styles.workspaceChoice} onClick={()=>{closeAccount();setCreateOpen(true);}}><span>Create organization</span><WorkspaceIcon name="plus" width="14" height="14" /></button>
      {workspaceSwitchError?<p role="alert" className={styles.menuLabel}>{workspaceSwitchError}</p>:null}
      <Link role="menuitem" tabIndex={-1} prefetch={true} href="/app/account" onNavigate={closeAccount}><WorkspaceIcon name="profile" />Profile</Link>
      <Link role="menuitem" tabIndex={-1} prefetch={true} href="/app/settings" onNavigate={closeAccount}><WorkspaceIcon name="settings" />Settings</Link>
      <Link role="menuitem" tabIndex={-1} prefetch={true} href="/app/billing" onNavigate={closeAccount}><WorkspaceIcon name="invoice" />Usage & billing</Link>
    </div></MotionPresence>
  </div>;

  if (embedded) return <>{children}</>;
  if (navActive === "Wrens") return <><WrenShell title={title} icon={pageIcon} tabs={showTabs ? <SessionTabs/> : undefined} actions={<>{pageAction}<ReleaseUpdateNotice update={releaseUpdate}/></>} onDetails={pageTitleAction}>{loading ? <WorkspaceLoading variant="rows"/> : error && unavailable ? <section className={styles.loadFailure} role="alert"><h1>Couldn’t load this view</h1><p>{error}</p><button onClick={retry}>Try again</button></section> : children}</WrenShell>{searchOpen ? <ConversationSearch conversations={data?.conversations ?? []} commands={commands} shortcutsEnabled={shortcuts.enabled} onShortcutsChange={shortcuts.setEnabled} onClose={closeSearch} onNavigate={closeNavigation}/> : null}</>;
  if (navActive === "Sandboxes") return <><SandboxShell tabs={showTabs ? <SessionTabs/> : undefined} actions={<>{pageAction}<ReleaseUpdateNotice update={releaseUpdate}/></>}>{loading ? <WorkspaceLoading variant="rows"/> : error && unavailable ? <section className={styles.loadFailure} role="alert"><h1>Couldn’t load this view</h1><p>{error}</p><button onClick={retry}>Try again</button></section> : children}</SandboxShell>{searchOpen ? <ConversationSearch conversations={data?.conversations ?? []} commands={commands} shortcutsEnabled={shortcuts.enabled} onShortcutsChange={shortcuts.setEnabled} onClose={closeSearch} onNavigate={closeNavigation}/> : null}</>;

  return (
    <div className={`dashboard-theme ${styles.shell}`} data-page-inactive={!pageFocused} data-collapsed={collapsed} data-mobile-open={mobileOpen} data-agent-view={agentView} data-settings={!!sidebarSettings} data-onboarding={onboarding || undefined} data-onboarding-transition={onboardingTransition || undefined}>
      <a className={styles.skipLink} href="#workspace-main" inert={navigationModal}>Skip to content</a>
      <Quicknav className={styles.homeRail} inert={navigationModal || onboarding} onNavigate={closeAccount} account={mobile ? undefined : accountControl} />
      <header className={styles.topBar} data-conversation={agentView || undefined} data-session-tabs={showTabs || undefined} data-update-available={!!releaseUpdate.available || undefined} inert={navigationModal || onboarding}>
        <button ref={navigationTrigger} className={`${styles.iconButton} ${styles.mobileMenu}`} aria-label="Open navigation" aria-expanded={navigationModal} aria-controls={sidebarId} onClick={() => { setAccountOpen(false); setMobileOpen(true); }}><WorkspaceIcon name="panel" /></button>
        {showTabs ? <SessionTabs/> : null}
        {agentView ? <h1 className={styles.topBarTitle} title={title}>{pageTitleAction ? <button type="button" className={styles.titleAction} data-page-title-action aria-label={`${title} settings`} onClick={pageTitleAction}>{pageIcon}<span>{title}</span><WorkspaceIcon name="settings" width="12" height="12" /></button> : <>{pageIcon}{pageIcon ? <span>{title}</span> : title}</>}</h1> : <Link className={`wordmark ${styles.mobileWordmark}`} prefetch={true} href="/app">canter</Link>}
        {pageAction}
        <ReleaseUpdateNotice update={releaseUpdate} />
      </header>
      <div ref={navigationBackdrop} className={styles.sidebarBackdrop} data-open={navigationModal} aria-hidden="true" onClick={closeNavigation} />
      <ViewTransition name={sidebarSettings ? "settings-sidebar" : "dashboard-sidebar"} default="none" enter={active === "Wrens" ? "none" : "sidebar-fade"} exit={active === "Wrens" ? "none" : "sidebar-fade"}>
      <aside ref={sidebar} data-shortcut-navigation inert={onboarding || (mobile && !mobileOpen)} id={sidebarId} className={styles.sidebar} role={navigationModal ? "dialog" : undefined} aria-modal={navigationModal || undefined} tabIndex={-1} aria-label={sidebarSettings ? "Settings sidebar" : "Workspace sidebar"} onAuxClick={interceptTabClick} onClick={event => { interceptTabClick(event); if (!event.defaultPrevented && event.target instanceof Element && event.target.closest("a")) setMobileOpen(false); }}>
        <Quicknav className={styles.mobileQuicknav} onNavigate={() => { closeAccount(); closeNavigation(); }} account={mobile ? accountControl : undefined} />
        <div className={styles.workspaceHeading}>
          <button className={`${styles.iconButton} ${styles.desktopToggle}`} title="Toggle left sidebar · A + Q" aria-label={collapsed ? "Expand sidebar" : "Minimize sidebar"} aria-expanded={!collapsed} onClick={() => setCollapsed(!collapsed)}><WorkspaceIcon name="panel" width="20" height="20" /></button>
          <Link className={`wordmark ${styles.sidebarWordmark}`} href="/app" prefetch={true} aria-label="Canter home">canter</Link>
          <div className={styles.historyControls}><button className={`${styles.iconButton} ${styles.historyBack}`} type="button" title="Back" aria-label="Go back" disabled={showTabs ? !sessionTabs?.canBack : !canGoBack} onClick={() => { if (showTabs) sessionTabs?.back(); else router.back(); }}><WorkspaceIcon name="right" width="20" height="20" /></button><button className={styles.iconButton} type="button" title="Forward" aria-label="Go forward" disabled={showTabs ? !sessionTabs?.canForward : !canGoForward} onClick={() => { if (showTabs) sessionTabs?.forward(); else router.forward(); }}><WorkspaceIcon name="right" width="20" height="20" /></button></div>
          <button className={`${styles.iconButton} ${styles.mobileClose}`} aria-label="Close navigation" onClick={() => setMobileOpen(false)}><WorkspaceIcon name="close" /></button>
        </div>
        {navActive !== "Customize" && navActive !== "CI" && <div className={styles.workspaceIdentity}>
          <div className={`${styles.navigation} ${styles.newSessionSlot}`}>{renderNavLink(navigation[0])}</div>
          <button type="button" className={`${styles.iconButton} ${styles.workspaceSearch}`} aria-label="Search organization" title="Spotlight · ⌘K" aria-haspopup="dialog" aria-expanded={searchOpen} onClick={() => setSearchOpen(true)}><WorkspaceIcon name="search" width="20" height="20" /></button>
          <WorkspaceInbox collapsed={collapsed} onOpen={closeNavigation} navigationTrigger={navigationTrigger} />
        </div>}
        {sidebarSettings ?? <>{customSidebar ?? <><MotionNav name="workspace" className={styles.navigation} label="Main navigation">
          {navigation.slice(1).map(renderNavLink)}
        </MotionNav>
        <div className={styles.recentSection} role="region" aria-label="Conversations" tabIndex={0}>
          <div className={styles.sidebarLabel}>
            <span>Sessions</span>
            <div className={styles.conversationActions}>
              <Link prefetch={true} href="/app" className={`${styles.iconButton} ${styles.newConversation}`} aria-label="New conversation" title="New session · A + N" onNavigate={startNewConversation}><WorkspaceIcon name="plus" width="20" height="20" /></Link>
              <SidebarDropdown label="Session display options" glyph="tuning"><p className={styles.menuLabel}>Sort sessions</p><button type="button" role="menuitemradio" aria-checked={sessionOrder === "recent"} onClick={() => setSessionOrder("recent")}>Newest first{sessionOrder === "recent" ? <WorkspaceIcon name="check" width="14" height="14" /> : null}</button><button type="button" role="menuitemradio" aria-checked={sessionOrder === "oldest"} onClick={() => setSessionOrder("oldest")}>Oldest first{sessionOrder === "oldest" ? <WorkspaceIcon name="check" width="14" height="14" /> : null}</button></SidebarDropdown>
              <SidebarDropdown label="Session actions" glyph="more"><button type="button" role="menuitem" onClick={() => setSearchOpen(true)}><WorkspaceIcon name="search" width="20" height="20" />Search sessions</button><button type="button" role="menuitem" onClick={newConversation}><WorkspaceIcon name="plus" width="20" height="20" />New session</button></SidebarDropdown>
            </div>
          </div>
          <button type="button" className={styles.recentHeading} onClick={() => setSearchOpen(true)} title="Search recent sessions"><WorkspaceIcon name="clock" width="20" height="20" /><span>{sessionOrder === "recent" ? "Recent" : "Oldest first"}</span></button>
          <ConversationList compact={collapsed && !sidebarSettings} order={sessionOrder} />
        </div>
        </>}<div className={styles.sidebarBottom}>
          <SidebarDropdown label="Help" glyph="help" upward><Link role="menuitem" tabIndex={-1} href="/app/agents"><WorkspaceIcon name="agent" />{connected.length ? "Manage connected agents" : "Connect an agent"}</Link><button type="button" role="menuitem" onClick={() => setSearchOpen(true)}><WorkspaceIcon name="search" width="20" height="20" />Commands & shortcuts</button><Link role="menuitem" tabIndex={-1} href="/app/account"><WorkspaceIcon name="profile" />Account & support details</Link></SidebarDropdown>
          <Link href="/app/settings" prefetch={true} className={styles.footerLink} title="Settings" aria-label="Settings"><WorkspaceIcon name="gear" width="20" height="20" /></Link>
          {!connected.length ? <ConnectAgentButton className={styles.footerConnect}><WorkspaceIcon name="agent" width="18" height="18" /></ConnectAgentButton> : null}
        </div></>}
      </aside>
      </ViewTransition>
      <ViewTransition key={agentView ? "conversation" : pageKey ?? `${pathname}:${title}`} name="canter-workspace-page" default="none" share={agentView ? "none" : "canter-page"} enter={agentView ? "none" : "canter-page"} exit={agentView ? "none" : "canter-page"}>
      <main id="workspace-main" tabIndex={-1} className={styles.main} inert={navigationModal}>
        {active === "Task" ? <header className={styles.pageBar}><span>Task</span>{context && context !== "canter / default" ? <span className={styles.breadcrumb}>{context}</span> : null}</header> : null}
        {error && !unavailable ? <div className={styles.syncNotice} role="status"><span>Workspace updates are paused. Showing the last loaded data.</span><button onClick={retry}>Reconnect</button></div> : null}
        {loading ? <WorkspaceLoading variant={active === "Home" || active === "Task" ? "conversation" : active === "System" ? "cards" : "rows"} /> : error && unavailable ? <section className={styles.loadFailure} role="alert"><WorkspaceIcon name="activity" /><h1>Couldn’t load this view</h1><p>{error}</p><button className={styles.primaryButton} onClick={retry}>Try again</button></section> : children}
      </main>
      </ViewTransition>
      {searchOpen ? <ConversationSearch conversations={data?.conversations ?? []} commands={commands} shortcutsEnabled={shortcuts.enabled} onShortcutsChange={shortcuts.setEnabled} onClose={closeSearch} onNavigate={closeNavigation} /> : null}
      {createOpen ? <CreateOrganizationDialog onClose={() => setCreateOpen(false)} /> : null}
    </div>
  );
}

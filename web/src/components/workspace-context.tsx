"use client";

import { createContext, useCallback, useContext, useEffect, useRef, useState, useSyncExternalStore, type ReactNode, type RefObject } from "react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { PrefetchKind } from "next/dist/client/components/router-reducer/router-reducer-types";
import { AgentConnectionDialog, useAgentConnection } from "./agent-connection-dialog";
import { useWorkspaceOverview } from "@/lib/workspace-overview";
import { experienceHomes, visitExperience, type Locations } from "@/lib/experience";
import { productTitle } from "@/lib/quicknav-items";
import { billingTitles, billingView } from "@/lib/billing";
import type { WorkspaceBootstrap } from "@/lib/workspace-data";
import { createConversationCache, type ConversationCache } from "@/lib/conversation-cache";
import { conversationDetail } from "@/lib/operator-api";
import { useReleaseUpdate } from "./use-release-update";
import { visibleSessionTabs, appendSessionTab, canTravelSessionTab, closeSessionTab, createSessionTabs, currentSessionEntry, draftTitle, openSessionTab, readSessionTabs, sanitizeSessionHref, selectSessionTab, travelSessionTab, travelSessionTabTo, visitSessionRoute, writeSessionTabs, type SessionTabsState } from "@/lib/session-tabs";
import { SessionTabsContext, type SessionTabsController } from "./session-tabs-context";
export { useSessionTabs } from "./session-tabs-context";

type NavigationPosition = { compose?: number; sidebar?: number; sessions?: number; tabScroll?: number; tabCount?: number; activeTab?: number };
const WorkspaceContext = createContext<(ReturnType<typeof useWorkspaceOverview> & { locations: Locations; releaseUpdate: ReturnType<typeof useReleaseUpdate>; conversationCache: ConversationCache; navigationPositionRef: RefObject<NavigationPosition>; prefetchConversation: (id: string) => void; collapsed: boolean; setCollapsed: (value: boolean) => void; setPageTitle: (value: string) => void; connectAgent: () => void }) | null>(null);
const settingsTabTitles: Record<string, string> = {
  "/app/account": "Profile",
  "/app/account/security": "Security",
  "/app/account/api": "API",
  "/app/account/api-keys": "API keys",
  "/app/account/connections": "Connections",
  "/app/settings": "General",
  "/app/settings/people": "People",
  "/app/settings/products": "Products",
  "/app/settings/memory": "Memory",
  "/app/settings/audit": "Audit log",
  "/app/settings/agent": "Permissions",
  "/app/settings/secrets": "Secrets",
};

const sidebarKey = "canter:sidebar-collapsed";
const subscribeSidebar = (onChange: () => void) => {
  window.addEventListener("storage", onChange);
  window.addEventListener("canter-sidebar", onChange);
  return () => { window.removeEventListener("storage", onChange); window.removeEventListener("canter-sidebar", onChange); };
};

export function WorkspaceProvider({ children, initial }: { children: ReactNode; initial: WorkspaceBootstrap }) {
  const overview = useWorkspaceOverview(initial);
  const releaseUpdate = useReleaseUpdate();
  const router = useRouter();
  const [conversationCache] = useState(() => createConversationCache(initial.data.workspace.id, id => conversationDetail(initial.data.workspace.id, id)));
  const navigationPositionRef = useRef<NavigationPosition>({});
  const prefetched = useRef(new Set<string>());
  const prefetchConversation = useCallback((id: string) => {
    if (prefetched.current.has(id)) return;
    prefetched.current.add(id);
    if (prefetched.current.size > 24) prefetched.current.delete(prefetched.current.values().next().value!);
    // Manual prefetch includes the server-rendered messages, not just the shell.
    router.prefetch(`/app/conversations/${encodeURIComponent(id)}`, { kind: PrefetchKind.FULL, onInvalidate: () => { prefetched.current.delete(id); } });
  }, [router]);
  const pathname = usePathname();
  const recentIds = overview.data.conversations.slice(0, 3).map(item => item.id).join(",");
  useEffect(() => {
    const connection = (navigator as Navigator & { connection?: { saveData?: boolean; effectiveType?: string } }).connection;
    if (connection?.saveData || ["slow-2g", "2g"].includes(connection?.effectiveType ?? "")) return;
    const timers = recentIds.split(",").filter(id => id && pathname !== `/app/conversations/${encodeURIComponent(id)}`).map((id, index) => window.setTimeout(() => prefetchConversation(id), 250 + index * 200));
    return () => timers.forEach(timer => window.clearTimeout(timer));
  }, [recentIds, pathname, prefetchConversation]);
  const searchParams = useSearchParams();
  const routeKey = `${pathname}?${searchParams.toString()}`;
  const [viewTitle, setViewTitle] = useState({ route: "", title: "" });
  const setPageTitle = useCallback((title: string) => setViewTitle(current => current.route === routeKey && current.title === title ? current : { route: routeKey, title }), [routeKey]);
  // Update during the route render so Next's announcer never reads the previous
  // screen's title while the destination shell is still mounting.
  const conversationTitle = overview.data?.conversations.find(item => pathname === `/app/conversations/${encodeURIComponent(item.id)}`)?.title;
  const routeTitle = conversationTitle ?? productTitle(pathname) ?? (pathname === "/app" ? (searchParams.has("compose") || searchParams.has("draftTab") ? "New conversation" : "Home")
    : pathname === "/app/customize" ? "Customize"
    : pathname === "/app/account" ? "Profile settings"
    : pathname.startsWith("/app/account/connections") ? "Connections settings"
    : pathname.startsWith("/app/settings/secrets") ? "Secrets settings"
    : pathname.startsWith("/app/settings/people") ? "People settings"
    : pathname.startsWith("/app/settings/memory") ? "Memory settings"
    : pathname.startsWith("/app/settings/audit") ? "Audit log settings"
    : pathname.startsWith("/app/settings/agent") ? "Agent permissions"
    : pathname.startsWith("/app/settings") ? "General settings"
    : pathname.startsWith("/app/billing") ? billingTitles[billingView(searchParams.get("view"), searchParams.get("plan"), searchParams.get("checkout"))]
    : pathname.endsWith("/policies") ? "Standing policies"
    : pathname.startsWith("/app/system/") ? "App details"
    : pathname.startsWith("/app/system") ? "Apps"
    : pathname.startsWith("/app/agents") ? "Agents"
    : pathname.startsWith("/app/changes/") ? "Deployment review"
    : pathname.startsWith("/app/changes") ? "Activity"
    : "Workspace");
  const pageTitle = viewTitle.route === routeKey ? viewTitle.title : routeTitle;
  const [fallbackCollapsed, setFallbackCollapsed] = useState(false);
  const collapsed = useSyncExternalStore(subscribeSidebar, () => { try { return localStorage.getItem(sidebarKey) === "true"; } catch { return fallbackCollapsed; } }, () => false);
  function setCollapsed(value: boolean) {
    setFallbackCollapsed(value);
    try { localStorage.setItem(sidebarKey, String(value)); window.dispatchEvent(new Event("canter-sidebar")); } catch { /* The sidebar remains usable without storage. */ }
  }
  const { connection, openConnection, closeConnection } = useAgentConnection(initial.data.account.id, initial.data.workspace.id);

  // Session tab controller: browser-style per-tab history, persisted per
  // account/workspace in sessionStorage. State starts null so the server render
  // and first client render match; the strip appears after the client restore.
  const tabScope = `${initial.data.account.id}:${initial.data.workspace.id}`;
  const tabsRef = useRef<SessionTabsState | null>(null);
  const [tabsState, setTabsState] = useState<SessionTabsState | null>(null);
  const activeLink = useRef<HTMLAnchorElement>(null);
  const focusAfterClose = useRef<string | null>(null);
  const pendingNavigation = useRef<{ from: string; to: string } | null>(null);
  const pendingTravel = useRef<string | null>(null);
  const tabSequence = useRef(0);
  const newTabId = useCallback(() => `tab-${Date.now().toString(36)}-${(tabSequence.current++).toString(36)}`, []);
  const applyTabs = useCallback((next: SessionTabsState) => {
    tabsRef.current = next;
    setTabsState(next);
    writeSessionTabs(tabScope, next);
  }, [tabScope]);
  const query = searchParams.toString();
  const currentHref = sanitizeSessionHref(`${pathname}${query ? `?${query}` : ""}`) ?? "/app";
  const [previous, remember] = useState<Locations>({ mode: "chat", ...experienceHomes });
  const locations = visitExperience(previous, currentHref);
  if (locations !== previous) remember(locations);
  const currentHrefRef = useRef(currentHref);
  useEffect(() => { currentHrefRef.current = currentHref; }, [currentHref]);
  // The strip can remount with the destination page. Wait for that page's
  // link before restoring keyboard focus after closing an active tab.
  useEffect(() => {
    if (!tabsState || !focusAfterClose.current) return;
    if (tabsState.active !== focusAfterClose.current) {
      focusAfterClose.current = null;
      return;
    }
    if (currentSessionEntry(tabsState)?.href !== currentHref) return;
    focusAfterClose.current = null;
    activeLink.current?.focus({ preventScroll: true });
  }, [currentHref, tabsState]);
  const tabRouteTitle = pathname === "/app" ? "Home" : settingsTabTitles[pathname] ?? pageTitle;
  const titleForHref = useCallback((href: string) => {
    const path = href.split(/[?#]/, 1)[0];
    if (path === "/app") return "Home";
    const conversation = overview.data.conversations.find(item => path === `/app/conversations/${encodeURIComponent(item.id)}`);
    if (path === "/app/billing") {
      const params = new URL(href, window.location.origin).searchParams;
      return billingTitles[billingView(params.get("view"), params.get("plan"), params.get("checkout"))];
    }
    return conversation?.title ?? settingsTabTitles[path] ?? productTitle(path) ?? ({
      "/app/changes": "Activity", "/app/agents": "Agents",
      "/app/system": "Apps", "/app/customize": "Customize",
    } as Record<string, string>)[path] ?? "Workspace";
  }, [overview.data.conversations]);
  useEffect(() => {
    if (tabsRef.current) return;
    applyTabs(readSessionTabs(tabScope) ?? createSessionTabs("initial"));
  }, [applyTabs, tabScope, newTabId]);
  // Genuine browser traversal (the app's own replace/push does not fire
  // popstate) moves inside the active tab's stack rather than pushing.
  useEffect(() => {
    const pop = () => {
      pendingTravel.current = sanitizeSessionHref(`${window.location.pathname}${window.location.search}${window.location.hash}`);
    };
    window.addEventListener("popstate", pop);
    return () => window.removeEventListener("popstate", pop);
  }, []);
  useEffect(() => {
    const state = tabsRef.current;
    if (!state) return;
    if (pendingTravel.current) {
      const target = pendingTravel.current;
      pendingTravel.current = null;
      if (target === currentHref) {
        const next = travelSessionTabTo(state, target);
        if (next !== state) { applyTabs(next); return; }
      }
    }
    // While a tab switch/close/travel navigation is in flight the previous
    // route is stale. Canonical redirects land elsewhere and must still record.
    const pending = pendingNavigation.current;
    if (pending) {
      if (currentHref === pending.from && currentHref !== pending.to) return;
      pendingNavigation.current = null;
    }
    const title = currentHref.startsWith("/app?") ? draftTitle(state, currentHref) : tabRouteTitle;
    const next = visitSessionRoute(state, currentHref, title);
    if (next !== state) applyTabs(next);
  }, [currentHref, tabRouteTitle, applyTabs]);
  const navigateTab = useCallback((href: string) => {
    const pending = pendingNavigation.current;
    if (href === currentHrefRef.current) {
      // An older in-flight transition could still win the race; reassert.
      if (pending && pending.to !== href) {
        pendingNavigation.current = null;
        router.replace(href);
      }
      return;
    }
    pendingNavigation.current = { from: currentHrefRef.current, to: href };
    router.replace(href);
  }, [router]);
  const wrensEnabled = !!overview.data.products?.some(product => product.id === "wrens" && product.enabled);
  const visibleTabs = visibleSessionTabs(tabsState, wrensEnabled);
  const currentTabs = () => visibleSessionTabs(tabsRef.current, wrensEnabled);
  const controllerValue: SessionTabsController = {
    state: visibleTabs,
    activeLink,
    canBack: !!visibleTabs && canTravelSessionTab(visibleTabs, -1),
    canForward: !!visibleTabs && canTravelSessionTab(visibleTabs, 1),
    select(id: string) {
      const state = currentTabs();
      if (!state || state.active === id) return;
      const next = selectSessionTab(state, id);
      applyTabs(next);
      const entry = currentSessionEntry(next);
      if (entry) navigateTab(entry.href);
    },
    close(id: string) {
      const state = currentTabs();
      if (!state) return;
      const next = closeSessionTab(state, id, newTabId());
      if (state.active === id) focusAfterClose.current = next.active;
      applyTabs(next);
      if (state.active === id) {
        const entry = currentSessionEntry(next);
        if (entry) navigateTab(entry.href);
      }
    },
    back() { controllerValue.travel(-1); },
    forward() { controllerValue.travel(1); },
    openTab() {
      const state = currentTabs();
      if (!state) return;
      const id = newTabId();
      const href = `/app?compose=1&draftTab=${encodeURIComponent(id)}`;
      applyTabs(openSessionTab(state, href, draftTitle(state, href), id));
      navigateTab(href);
    },
    openBackground(href: string) {
      const state = currentTabs();
      const clean = sanitizeSessionHref(href);
      if (!state || !clean) return;
      applyTabs(appendSessionTab(state, clean, titleForHref(clean), newTabId()));
    },
    travel(delta: number) {
      const state = currentTabs();
      if (!state) return;
      const next = travelSessionTab(state, delta);
      if (next === state) return;
      applyTabs(next);
      const entry = currentSessionEntry(next);
      if (entry) navigateTab(entry.href);
    },
  };
  return <WorkspaceContext.Provider value={{ ...overview, locations, releaseUpdate, conversationCache, navigationPositionRef, prefetchConversation, collapsed, setCollapsed, setPageTitle, connectAgent: openConnection }}><SessionTabsContext.Provider value={controllerValue}><title>{`${pageTitle} — Canter`}</title>{children}
    {connection && <AgentConnectionDialog accountId={overview.data.account.id} workspace={overview.data.workspace}
      review={connection.review} onClose={closeConnection} onConnected={overview.retry} />}
  </SessionTabsContext.Provider></WorkspaceContext.Provider>;
}

export function useWorkspace() {
  const value = useContext(WorkspaceContext);
  if (!value) throw new Error("WorkspaceProvider is required.");
  return value;
}

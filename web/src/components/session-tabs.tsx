"use client";
import { useHorizontalWheel } from "./use-horizontal-wheel";
import { useShellMotion } from "./use-shell-motion";
import { useLayoutEffect, useRef, type CSSProperties, type ReactNode } from "react";
import { useSessionTabs } from "./session-tabs-context";
import { useWorkspace } from "./workspace-context";
import { WorkspaceIcon, type WorkspaceIconName } from "./workspace-icon";
import { WorkspaceGlass } from "./workspace-glass";
import { WrenMark } from "./wren-mark";
import type { Conversation } from "@/lib/operator-api";
import styles from "./workspace.module.css";

const visibleTabs = 4;
const sectionIcons: Array<[RegExp, WorkspaceIconName]> = [
  [/^\/app\/studio/, "overview"],
  [/^\/app\/vps/, "serverStack"],
  [/^\/app\/system/, "apps"],
  [/^\/app\/changes/, "activity"],
  [/^\/app\/agents/, "agent"],
  [/^\/app\/settings/, "gear"],
  [/^\/app\/account/, "profile"],
  [/^\/app\/billing/, "usage"],
  [/^\/app\/customize/, "customize"],
  [/^\/app\/products/, "stack"],
  [/^\/app\/sandboxes/, "sandbox"],
  [/^\/app\/ci/, "changes"],
  [/^\/app\/tasks/, "message"],
];

function tabGlyph(path: string, running: boolean): ReactNode {
  if (path === "/app") return <WorkspaceIcon name="home" width="14" height="14" />;
  const conversation = /^\/app\/conversations\/[^/]+/.test(path);
  if (conversation) return running ? <span className={styles.sessionTabSpinner} /> : <span className={styles.sessionTabDot} />;
  if (/^\/app\/wrens/.test(path)) return <WrenMark width="14" height="14" />;
  const icon = sectionIcons.find(([pattern]) => pattern.test(path))?.[1];
  return icon ? <WorkspaceIcon name={icon} width="14" height="14" /> : <span className={styles.sessionTabDot} />;
}

// Browser-style workspace tab strip. All state and navigation semantics live in
// the WorkspaceProvider session-tabs controller; this component only renders it.
export function SessionTabs({ collapseSingle = false }: { collapseSingle?: boolean }) {
  const controller = useSessionTabs();
  const { data, navigationPositionRef } = useWorkspace();
  const conversations = data?.conversations;
  const state = controller?.state ?? null;
  const activeLink = controller?.activeLink;
  const strip = useRef<HTMLDivElement>(null);
  const ready = !!state;

  const count = Math.min(visibleTabs, state?.tabs.length ?? 0);
  const selected = state?.tabs.findIndex(tab => tab.id === state.active) ?? 0;
  useHorizontalWheel(strip, ready);
  const resizing = useShellMotion(strip, "tabCount", count);
  useShellMotion(strip, "activeTab", selected);

  useLayoutEffect(() => {
    const scroller = strip.current;
    if (!scroller) return;
    const position = navigationPositionRef.current;
    scroller.scrollLeft = position.tabScroll ?? 0;
    return () => { position.tabScroll = scroller.scrollLeft; };
  }, [navigationPositionRef, ready]);

  useLayoutEffect(() => {
    const item = activeLink?.current?.parentElement;
    if (!item) return;
    const reveal = () => item.scrollIntoView({
      block: "nearest", inline: "nearest",
      behavior: window.matchMedia("(prefers-reduced-motion: reduce)").matches ? "instant" : "smooth",
    });
    // Let a growing strip uncover its new slot before checking for overflow.
    const animation = resizing.current;
    if (animation?.playState === "running") {
      animation.addEventListener("finish", reveal);
      return () => animation.removeEventListener("finish", reveal);
    }
    reveal();
  }, [activeLink, resizing, selected, count, ready]);

  if (!controller || !state) return null;

  function glyphFor(href: string): ReactNode {
    const path = href.split(/[?#]/, 1)[0];
    const match = /^\/app\/conversations\/([^/]+)/.exec(path);
    const summary = match ? conversations?.find((item: Conversation) => match[1] === encodeURIComponent(item.id)) : undefined;
    const running = !!summary && (summary.status === "queued" || summary.status === "running");
    return tabGlyph(path, running);
  }

  const single = collapseSingle && state.tabs.length === 1;
  return <div className={styles.sessionTabs} data-session-tabs data-single={single || undefined}
    role={single ? undefined : "navigation"} aria-label={single ? undefined : "Workspace tabs"}>
    <div className={styles.sessionTabsScroll} ref={strip}
      style={{ "--canter-tab-count": count, "--canter-active-tab": selected } as CSSProperties}>
      {!single && <span className={styles.sessionTabHighlight} data-glass-host={!collapseSingle || undefined} aria-hidden="true">
        {!collapseSingle && <WorkspaceGlass surface="selection" />}
      </span>}
      {state.tabs.map(tab => {
        const entry = tab.entries[tab.index] ?? tab.entries[0];
        const active = tab.id === state.active;
        return <span key={tab.id} className={styles.sessionTabItem} data-active={active || undefined}>
          <a ref={active ? activeLink : undefined} href={entry.href} className={styles.sessionTabLink} title={entry.title} aria-current={active ? "page" : undefined}
            onClick={event => {
              if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              controller!.select(tab.id);
            }}
            onAuxClick={event => {
              if (event.button !== 1) return;
              event.preventDefault();
              controller.close(tab.id);
            }}
          >{!single && <span className={styles.sessionTabMark} aria-hidden="true">{glyphFor(entry.href)}</span>}<span className={styles.sessionTabTitle}>{entry.title}</span></a>
          {!single && <button type="button" className={styles.sessionTabClose} aria-label={`Close ${entry.title} tab`} onClick={() => controller.close(tab.id)}><WorkspaceIcon name="close" width="14" height="14" /></button>}
        </span>;
      })}
    </div>
    <button type="button" className={styles.sessionTabNew} aria-label="New tab" title="New tab" onClick={() => controller!.openTab()}><WorkspaceIcon name="plus" width="16" height="16" /></button>
  </div>;
}

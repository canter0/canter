"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { createContext, useContext, useId, useLayoutEffect, useRef, useState, type RefObject, type MouseEventHandler } from "react";
import { sessionUpdatedAt } from "./conversation-list";
import { useHorizontalWheel } from "./use-horizontal-wheel";
import { useWorkspace } from "./workspace-context";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./session-dots.module.css";

type SessionControls = {
  trigger: RefObject<HTMLButtonElement | null>;
  controls: string;
  expanded: boolean;
  onExpand: () => void;
  onTabClick: MouseEventHandler;
};

export const ComposerSessions = createContext<SessionControls | null>(null);

export function SessionDots() {
  const controls = useContext(ComposerSessions);
  return controls ? <SessionStrip {...controls} /> : null;
}

function markOverflow(list: HTMLElement) {
  const selected = list.querySelector<HTMLElement>("[aria-current]");
  const left = selected ? selected.offsetLeft - list.scrollLeft : -Infinity;
  const right = left + (selected?.offsetWidth ?? 0);
  // Fade only unselected dots at an edge with more history behind it.
  list.toggleAttribute("data-before", list.scrollLeft > 1 && !(left <= 0 && right > 0));
  list.toggleAttribute("data-after", list.scrollLeft + list.clientWidth < list.scrollWidth - 1 &&
    !(right >= list.clientWidth && left < list.clientWidth));
}

function SessionStrip({ trigger, controls, expanded, onExpand, onTabClick }: SessionControls) {
  const { data, prefetchConversation, navigationPositionRef } = useWorkspace();
  const pathname = usePathname();
  const sessions = data?.conversations ?? [];
  const strip = useRef<HTMLDivElement>(null);
  const tooltip = useId();
  const [hover, setHover] = useState<{ id: string; x: number } | null>(null);
  const active = sessions.findIndex(item => pathname === `/app/conversations/${encodeURIComponent(item.id)}`);
  useHorizontalWheel(strip, sessions.length > 0);

  useLayoutEffect(() => {
    const list = strip.current;
    if (!list) return;
    // Restore the viewport after a route change without scrolling the transcript.
    list.scrollLeft = navigationPositionRef.current.sessions ?? 0;
    const selected = list.querySelector<HTMLElement>("[aria-current]");
    if (selected) {
      const left = selected.offsetLeft;
      const right = left + selected.offsetWidth;
      if (left < list.scrollLeft) list.scrollLeft = left;
      else if (right > list.scrollLeft + list.clientWidth) list.scrollLeft = right - list.clientWidth;
    }
    markOverflow(list);
  }, [active, navigationPositionRef, sessions.length]);

  const preview = hover && sessions.find(session => session.id === hover.id);
  function show(id: string, item: HTMLElement) {
    setHover({ id, x: item.offsetLeft + item.offsetWidth / 2 - (item.parentElement?.scrollLeft ?? 0) });
    prefetchConversation(id);
  }
  function expand() {
    setHover(null);
    onExpand();
  }
  return <div className={styles.layer} onClick={onTabClick} onAuxClick={onTabClick}>
    <svg className={styles.shoulder} width="48" height="34" viewBox="0 0 48 34" aria-hidden="true">
      <path d="M0 34 Q9 34 16 27 L35.5 7.5 Q42 .5 48 .5 H49 V35 H-1" />
    </svg>
    <div ref={strip} role="group" aria-label="Recent sessions" className={styles.strip}
      onScroll={event => {
        const list = event.currentTarget;
        markOverflow(list);
        navigationPositionRef.current.sessions = list.scrollLeft;
        const focused = list.querySelector<HTMLElement>(":focus-visible");
        if (!focused) setHover(null);
        else {
          const x = focused.offsetLeft + focused.offsetWidth / 2 - list.scrollLeft;
          setHover(current => current && x > 0 && x < list.clientWidth ? { ...current, x } : null);
        }
      }}
      onKeyDown={event => {
        if (event.key === "Escape") setHover(null);
        if (event.key === "ArrowUp" || event.key === "ArrowDown") { event.preventDefault(); expand(); return; }
        const list = event.currentTarget;
        const item = event.target as HTMLElement;
        const next = event.key === "ArrowRight" ? item.nextElementSibling ?? trigger.current
          : event.key === "ArrowLeft" ? item.previousElementSibling
          : event.key === "Home" ? list.firstElementChild
          : event.key === "End" ? list.lastElementChild : null;
        if (next instanceof HTMLElement) { event.preventDefault(); next.focus(); }
      }}>
      {sessions.map((session, index) => (
        <Link key={session.id} href={`/app/conversations/${encodeURIComponent(session.id)}`} prefetch={false}
          className={styles.dot} aria-label={session.title || "Untitled session"} data-status={session.status}
          aria-current={index === active ? "page" : undefined} tabIndex={index === Math.max(0, active) ? 0 : -1}
          aria-describedby={hover?.id === session.id ? tooltip : undefined}
          onMouseEnter={event => show(session.id, event.currentTarget)} onMouseLeave={() => setHover(null)}
          onFocus={event => show(session.id, event.currentTarget)} onBlur={() => setHover(null)}
          onClick={() => setHover(null)}><span /></Link>
      ))}
    </div>
    <button ref={trigger} type="button" className={styles.expand} aria-controls={controls} aria-haspopup="dialog" aria-expanded={expanded}
      aria-label="Expand sessions" title="Sessions · A + Q" onClick={expand} onKeyDown={event => {
        if (event.key === "ArrowLeft") { event.preventDefault(); strip.current?.querySelector<HTMLElement>("a:last-child")?.focus(); }
      }}>
      <WorkspaceIcon name="clock" width="16" height="16" />
    </button>
    {!expanded && hover && preview && <div id={tooltip} className={styles.preview} role="tooltip" style={{ left: hover.x }}>
      <strong>{preview.title || "Untitled session"}</strong>
      <span>{preview.status === "running" || preview.status === "queued" ? "Working…" : sessionUpdatedAt(preview.updatedAt)}</span>
    </div>}
  </div>;
}

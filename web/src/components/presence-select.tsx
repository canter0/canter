"use client";

import { useCallback, useEffect, useId, useRef, useState } from "react";
import type { AccountProfile } from "@/lib/canter-api";
import { presenceLabels } from "@/lib/account-profile";
import { usePopover } from "./use-popover";
import { MotionPresence } from "./motion-presence";
import { moveMenuFocus } from "@/lib/interaction";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./account-profile.module.css";

type Presence = AccountProfile["presence"];

export function PresenceIcon({ value }: { value: Presence }) {
  return <svg className={styles.presenceIcon} data-presence={value} width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
    {value === "away" ? <path fill="currentColor" d="M13.7 9.7A6 6 0 0 1 6.3 2.3a6 6 0 1 0 7.4 7.4Z" />
      : value === "invisible" ? <circle cx="8" cy="8" r="5" fill="none" stroke="currentColor" strokeWidth="3" />
        : <><circle cx="8" cy="8" r="6" fill="currentColor" />{value === "dnd" ? <path d="M5 8h6" stroke="rgb(var(--ui-bg-elevated))" strokeWidth="2" strokeLinecap="round" /> : null}</>}
  </svg>;
}

export function PresenceSelect({ value, onChange, disabled = false }: { value: Presence; onChange: (value: Presence) => void; disabled?: boolean }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const id = useId();
  const close = useCallback(() => setOpen(false), []);
  usePopover(open, root, close);
  useEffect(() => { if (open) root.current?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus(); }, [open]);
  return <div ref={root} className={styles.presenceControl}>
    <button ref={trigger} type="button" className={styles.presenceTrigger} aria-disabled={disabled || undefined} aria-label={`Availability: ${presenceLabels[value]}`} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => { if (!disabled) setOpen(!open); }} onKeyDown={event => { if (!disabled && ["ArrowDown", "ArrowUp"].includes(event.key)) { event.preventDefault(); setOpen(true); } }}><PresenceIcon value={value} /><span>{presenceLabels[value]}</span><WorkspaceIcon name="down" width="14" height="14" /></button>
    <MotionPresence open={open} anchor={trigger}><div id={id} className={styles.presenceMenu} role="menu" aria-label="Set availability" onKeyDown={moveMenuFocus}>
      {(Object.entries(presenceLabels) as [Presence, string][]).map(([option, label]) => <button key={option} type="button" role="menuitemradio" aria-checked={value === option} tabIndex={-1} onClick={() => { close(); onChange(option); trigger.current?.focus(); }}><PresenceIcon value={option} /><span>{label}</span>{value === option ? <WorkspaceIcon name="check" width="14" height="14" /> : null}</button>)}
    </div></MotionPresence>
  </div>;
}

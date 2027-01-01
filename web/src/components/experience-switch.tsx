"use client";

import Link from "next/link";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { Check, ChevronsUpDown, MessageCircle, PanelsTopLeft } from "@/components/ui-icons";
import { type Experience } from "@/lib/experience";
import { moveMenuFocus } from "@/lib/interaction";
import { useWorkspace } from "./workspace-context";
import { usePopover } from "./use-popover";
import { MotionPresence } from "./motion-presence";
import styles from "./experience-switch.module.css";

const views = {
  chat: { name: "Chat", Icon: MessageCircle },
  studio: { name: "Studio", Icon: PanelsTopLeft },
};

// Both illustrations use the same piece of canvas as the full product preview.
function ViewPreview({ mode }: { mode: Experience }) {
  return <span className={styles.preview} aria-hidden="true">
    <svg viewBox="0 0 132 84" fill="none">
      {mode === "chat" ? <>
        <g className={styles.reply}>
          <path fill="#fff" d="M28 15h46a10 10 0 0 1 10 10v6a10 10 0 0 1-10 10H27c-5 0-8-1-13 1 3-4 4-7 4-12v-5a10 10 0 0 1 10-10Z" />
          <path d="M29 25h42m-42 6h25" stroke="#a1a7b0" strokeWidth="2.6" strokeLinecap="round" />
        </g>
        <g className={styles.bubble}>
          <path fill="#2a3c56" d="M61 47h43a10 10 0 0 1 10 10v2c0 5 1 8 4 12-5-2-8-1-13-1H61a10 10 0 0 1-10-10v-3a10 10 0 0 1 10-10Z" />
          <path d="M63 58.5h38" stroke="#e7eefc" strokeWidth="2.8" strokeLinecap="round" />
        </g>
      </> : <g className={styles.pane}>
        <rect x="14" y="11" width="104" height="62" rx="8" fill="#f0f2f4" />
        <rect x="43" y="16" width="70" height="52" rx="5" fill="white" stroke="#e7e9ec" />
        <g stroke="#a7afb9" strokeWidth="2.4" strokeLinecap="round">
          <path d="M22 23h13m-13 7h10m-10 7h12" />
          <path d="M53 27h33m-33 10h26m-26 10h36m-36 10h29" stroke="#b3bac3" />
        </g>
        {[27, 37, 47, 57].map(y => <circle key={y} cx="103" cy={y} r="2.3" fill={y === 37 ? "#518aca" : "#59a689"} />)}
      </g>}
    </svg>
  </span>;
}

export function ExperienceSwitch() {
  const { locations } = useWorkspace();
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const id = useId();
  const close = useCallback(() => setOpen(false), []);
  const { name, Icon } = views[locations.mode];
  usePopover(open, root, close);
  useEffect(() => {
    if (open) root.current?.querySelector<HTMLElement>('[aria-checked=true]')?.focus({ preventScroll: true });
  }, [open]);
  return <div ref={root} className={styles.switcher}>
    <button ref={trigger} className={styles.trigger} type="button" aria-haspopup="menu" aria-expanded={open}
      aria-controls={open ? id : undefined} aria-label={`Canter ${name}, switch view`}
      onClick={() => setOpen(value => !value)} onKeyDown={event => {
        if (event.key === "ArrowDown" || event.key === "ArrowUp") { event.preventDefault(); setOpen(true); }
      }}>
      <span key={locations.mode}><Icon size={15} />{name}</span>
      <ChevronsUpDown size={13} />
    </button>
    <MotionPresence open={open} anchor={trigger}>
      <div role="menu" id={id} className={styles.menu} aria-label="Switch view" aria-orientation="horizontal" onKeyDown={event => {
        if (["ArrowRight", "ArrowLeft", "ArrowUp", "ArrowDown"].includes(event.key)) {
          event.preventDefault();
          event.currentTarget.querySelector<HTMLElement>('[role=menuitemradio]:not(:focus)')?.focus();
        } else if (event.key === " ") {
          event.preventDefault();
          event.currentTarget.querySelector<HTMLElement>("[role=menuitemradio]:focus")?.click();
        } else moveMenuFocus(event);
      }}>
        {(["chat", "studio"] as const).map(item => (
          <Link key={item} href={locations[item]} tabIndex={-1} role="menuitemradio" data-view={item}
            aria-label={`Canter ${views[item].name}`} aria-checked={locations.mode === item}
            draggable={false} onNavigate={() => { close(); trigger.current?.focus({ preventScroll: true }); }}>
            <ViewPreview mode={item} />
            <span className={styles.label}>{views[item].name}{locations.mode === item && <Check size={15} />}</span>
          </Link>
        ))}
      </div>
    </MotionPresence>
  </div>;
}

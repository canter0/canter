"use client";

import { useLayoutEffect, useId, useRef, useState, type ReactNode } from "react";
import { Info } from "./ui-icons";
import styles from "./price-hint.module.css";

// Focus and hover preview the note. A tap keeps it open until dismissed.
export function PriceHint({ children, label = "About this estimate" }: { children: ReactNode; label?: string }) {
  const id = useId();
  const root = useRef<HTMLSpanElement>(null);
  const note = useRef<HTMLSpanElement>(null);
  const [state, setState] = useState<"preview" | "pinned" | null>(null);
  const open = state !== null;
  useLayoutEffect(() => {
    if (!open) return;
    function place() {
      const el = root.current;
      const tip = note.current;
      if (!el || !tip) return;
      const { left, width, top, bottom } = el.getBoundingClientRect();
      const middle = left + width / 2;
      const half = tip.offsetWidth / 2;
      const center = Math.max(16 + half, Math.min(middle, document.documentElement.clientWidth - half - 16));
      const above = top - (parseFloat(getComputedStyle(el).getPropertyValue("--landing-navbar-height")) || 84) - 12;
      const below = window.innerHeight - bottom - 12;
      const preferBelow = above < tip.scrollHeight && below > above;
      el.style.setProperty("--nudge", `${center - middle}px`);
      el.dataset.below = String(preferBelow);
      tip.style.maxHeight = `${Math.max(80, preferBelow ? below : above)}px`;
    }
    place();
    function dismiss(event: PointerEvent) {
      if (event.target instanceof Node && !root.current?.contains(event.target)) setState(null);
    }
    function escape(event: KeyboardEvent) {
      if (event.key === "Escape") setState(null);
    }
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, { passive: true });
    document.addEventListener("pointerdown", dismiss, true);
    document.addEventListener("keydown", escape);
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place);
      document.removeEventListener("pointerdown", dismiss, true);
      document.removeEventListener("keydown", escape);
    };
  }, [open]);

  return (
    <span ref={root} className={styles.hint}
      onPointerEnter={event => { if (event.pointerType === "mouse" && !open) setState("preview"); }}
      onPointerLeave={() => { if (state === "preview" && !root.current?.matches(":has(:focus-visible)")) setState(null); }}>
      <button type="button" aria-label={label} aria-expanded={open} aria-describedby={id}
        onFocus={event => { if (event.currentTarget.matches(":focus-visible") && !open) setState("preview"); }}
        onBlur={() => setState(null)} onClick={() => state === "pinned" ? setState(null) : setState("pinned")}>
        <Info size={17} />
      </button>
      <span ref={note} id={id} className={styles.note} role="tooltip" hidden={!open}>{children}</span>
    </span>
  );
}

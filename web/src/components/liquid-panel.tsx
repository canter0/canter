"use client";

import { useEffect, useRef, useState, type ComponentPropsWithRef } from "react";
import { GlassPopupAnchor, GlassPopupSurface, useGlassPopup, type GlassPopupOpening } from "@/vendor/liquid-glass/glass-popup";
import { useMediaQuery } from "./use-media-query";
import styles from "./liquid-panel.module.css";

export function useLiquidPanel(opening: GlassPopupOpening, from: "top" | "bottom" = "top", tempo: "default" | "quick" = "quick") {
  const popup = useGlassPopup({ opening, from, tempo });
  const simple = useMediaQuery("(prefers-reduced-motion: reduce), (forced-colors: active), (prefers-reduced-transparency: reduce)");
  return simple ? null : popup;
}

type Panel = ReturnType<typeof useLiquidPanel>;

export function LiquidAnchor({ popup }: { popup: Panel }) {
  return popup && <GlassPopupAnchor popup={popup} />;
}

// Menu semantics and focus stay with the caller. The renderer finishes the hold
// animation when its last frame has merged back into the trigger.
export function LiquidPanel({ open, popup, side, children, className, ...props }: ComponentPropsWithRef<"div"> & {
  open: boolean;
  popup: Panel;
  side: "top" | "bottom" | "right";
}) {
  const [present, setPresent] = useState(open);
  const list = useRef<HTMLDivElement>(null);
  if (open && !present) setPresent(true);
  useEffect(() => {
    if (open || !present) return;
    const panel = list.current?.parentElement;
    const hold = panel?.querySelector("[data-glass-hold]")?.getAnimations()[0];
    let cancelled = false;
    function finish() { if (!cancelled) setPresent(false); }
    // A lost WebGL context or backgrounded tab must not strand the old panel.
    const timer = window.setTimeout(finish, hold ? 900 : 160);
    if (hold) hold.finished.then(finish, finish);
    return () => { cancelled = true; window.clearTimeout(timer); };
  }, [open, present]);
  if (!open && (!present || !popup)) return null;
  return (
    <div {...props} className={`${className} ${styles.surface}`} inert={!open} aria-hidden={!open || undefined}
      data-glass-popup="" data-glass-skip="" data-side={side} data-open={open ? "" : undefined}
      data-ending-style={!open ? "" : undefined} data-glass-off={!popup ? "" : undefined}>
      {popup && <GlassPopupSurface popup={popup} />}
      <div ref={list} className={styles.body} data-glass-list="">{children}</div>
    </div>
  );
}

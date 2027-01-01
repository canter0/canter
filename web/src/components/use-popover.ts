"use client";

import { useEffect, type RefObject } from "react";

/** Native tab order is retained; Escape returns focus, outside click does not steal it. */
export function usePopover(open: boolean, root: RefObject<HTMLElement | null>, close: () => void, tab: "dismiss" | "navigate" = "dismiss") {
  useEffect(() => {
    if (!open) return;
    const element = root.current;
    const trigger = element?.querySelector<HTMLButtonElement>("button[aria-expanded]");
    element?.querySelector<HTMLElement>('[role^="menuitem"]')?.focus();
    const outside = (event: PointerEvent) => {
      if (event.target instanceof Node && !element?.contains(event.target)) close();
    };
    const keyboard = (event: KeyboardEvent) => {
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); close(); trigger?.focus(); }
      if (event.key === "Tab" && tab === "dismiss") { close(); trigger?.focus(); }
    };
    // A searchable picker needs Tab to reach the results before it leaves the popover.
    const leave = (event: FocusEvent) => {
      if (event.relatedTarget instanceof Node && !element?.contains(event.relatedTarget)) close();
    };
    if (tab === "navigate") element?.addEventListener("focusout", leave);
    document.addEventListener("pointerdown", outside, true);
    element?.addEventListener("keydown", keyboard);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      element?.removeEventListener("keydown", keyboard);
      element?.removeEventListener("focusout", leave);
    };
  }, [open, root, close, tab]);
}

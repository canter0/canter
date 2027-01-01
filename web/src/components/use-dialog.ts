"use client";

import { useCallback, useEffect, useRef, type RefObject } from "react";
import { motion, playMotion } from "@/lib/motion";

/** Preserve the trigger even when React removes the dialog before effect cleanup. */
export function useDialog(ref: RefObject<HTMLDialogElement | null>, initialFocus?: string, fallbackFocus?: RefObject<HTMLElement | null>) {
  const closing = useRef<Animation | null>(null);
  useEffect(() => {
    const element = ref.current;
    const fallback = fallbackFocus?.current;
    const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    element?.showModal();
    if (initialFocus) element?.querySelector<HTMLElement>(initialFocus)?.focus();
    return () => {
      closing.current?.cancel();
      element?.close();
      requestAnimationFrame(() => {
        // Opening a dialog can also close its source drawer and leave its trigger inert.
        if (document.activeElement !== document.body && document.activeElement !== trigger) return;
        const visible = trigger?.isConnected && trigger !== document.body && !trigger.closest("[inert]");
        (visible ? trigger : fallback)?.focus({ preventScroll: true });
      });
    };
  }, [ref, initialFocus, fallbackFocus]);
  return useCallback((onClose: () => void) => {
    const element = ref.current;
    if (!element || !element.open) { onClose(); return; }
    if (closing.current) return;
    // Snapshot the current frame before the closing style replaces the entry animation.
    const { opacity, filter, transform } = getComputedStyle(element);
    element.dataset.motionClosing = "true";
    element.inert = true;
    element.setAttribute("aria-hidden", "true");
    const animation = playMotion(element, [
      { opacity, filter, transform },
      { opacity: 0, filter: "blur(3px)", transform: "var(--dialog-exit-transform, translateY(4px) scale(.985))" },
    ], { duration: motion.exit, fill: "forwards" });
    closing.current = animation;
    if (!animation) { onClose(); return; }
    animation.finished.then(onClose, () => {
      // A preference change completes dismissal; unmount cleanup does not.
      if (element.isConnected && window.matchMedia("(prefers-reduced-motion: reduce)").matches) onClose();
    });
  }, [ref]);
}

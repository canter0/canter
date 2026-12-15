"use client";

import { useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { motion, playMotion } from "@/lib/motion";

/** Keep a dismissed popup for its exit, immediately removing it from interaction. */
export function MotionPresence({ open, children, anchor }: { open: boolean; children: ReactNode; anchor?: RefObject<HTMLElement | null> }) {
  const [present, setPresent] = useState(open);
  const root = useRef<HTMLDivElement>(null);
  const animation = useRef<Animation | null>(null);
  const generation = useRef(0);
  if (open && !present) setPresent(true);

  useLayoutEffect(() => {
    const element = root.current?.firstElementChild;
    if (!(element instanceof HTMLElement)) {
      animation.current?.cancel();
      animation.current = null;
      return;
    }
    const token = ++generation.current;
    const previous = animation.current;
    const current = getComputedStyle(element);
    const interrupted = previous && { opacity: current.opacity, filter: current.filter, transform: current.transform };
    previous?.cancel();
    const origin = anchor?.current?.getBoundingClientRect();
    let transform = "translateY(4px) scale(.985)";
    if (origin?.width && origin.height) {
      // Measure at rest so reversing a partly open panel doesn't move its source.
      const box = element.getBoundingClientRect();
      if (box.width && box.height) {
        const x = origin.left + origin.width / 2 - box.left - box.width / 2;
        const y = origin.top + origin.height / 2 - box.top - box.height / 2;
        transform = `translate(${x}px,${y}px) scale(${origin.width / box.width},${origin.height / box.height})`;
      }
    }
    const closed = { opacity: 0, filter: origin ? "blur(8px)" : "blur(3px)", transform };
    const expanded = { opacity: 1, filter: "none", transform: "none" };
    const next = playMotion(element, [interrupted ?? (open ? closed : expanded), open ? expanded : closed], {
      duration: open ? (origin ? motion.reveal : motion.panel) : motion.exit,
      fill: "both",
    });
    animation.current = next;
    const finish = () => {
      if (token !== generation.current) return;
      // Hold the transparent exit frame until React commits removal. Releasing
      // it here restores the popup's opaque CSS for a frame before unmount.
      if (!open) setPresent(false);
      else { next?.cancel(); animation.current = null; }
    };
    if (next) next.finished.then(finish, finish);
    else finish();
  }, [open, present, anchor]);

  useLayoutEffect(() => () => { generation.current++; animation.current?.cancel(); animation.current = null; }, []);
  if (!present && !open) return null;
  return <div ref={root} className="motion-presence" inert={!open} aria-hidden={!open || undefined}>{children}</div>;
}

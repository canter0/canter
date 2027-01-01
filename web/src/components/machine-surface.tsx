"use client";

import { useRef, type PointerEvent, type ReactNode } from "react";
import styles from "./machine-art.module.css";

// Track the paper, never the moving artwork. The card stays a normal link.
export function MachineSurface({ className, children, disabled = false }: {
  className: string; children: ReactNode; disabled?: boolean;
}) {
  const frame = useRef<number | undefined>(undefined);

  function follow({ currentTarget: paper, pointerType, clientX, clientY }: PointerEvent<HTMLDivElement>) {
    if (disabled || pointerType === "touch" || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    if (frame.current !== undefined) cancelAnimationFrame(frame.current);
    frame.current = requestAnimationFrame(() => {
      frame.current = undefined;
      const bounds = paper.getBoundingClientRect();
      if (!bounds.width || !bounds.height) return;
      paper.style.setProperty("--pointer-x", String((clientX - bounds.left) / bounds.width - .5));
      paper.style.setProperty("--pointer-y", String((clientY - bounds.top) / bounds.height - .5));
    });
  }

  function reset({ currentTarget: paper }: PointerEvent<HTMLDivElement>) {
    if (frame.current !== undefined) cancelAnimationFrame(frame.current);
    frame.current = undefined;
    paper.style.removeProperty("--pointer-x");
    paper.style.removeProperty("--pointer-y");
  }

  return (
    <div className={`${className} ${styles.surface}`} data-sleeping={disabled || undefined}
      onPointerMove={follow} onPointerLeave={reset} onPointerCancel={reset}>
      {children}
    </div>
  );
}

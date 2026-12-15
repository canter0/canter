"use client";

import { useEffect, type RefObject } from "react";

export function useHorizontalWheel(strip: RefObject<HTMLElement | null>, ready: boolean) {
  useEffect(() => {
    const el = strip.current;
    if (!el) return;
    function wheel(event: WheelEvent) {
      // Native horizontal gestures, pinch zoom and shift-wheel already work.
      if (!el || event.ctrlKey || event.shiftKey || event.deltaX || !event.deltaY) return;
      const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? 16
        : event.deltaMode === WheelEvent.DOM_DELTA_PAGE ? el.clientWidth : 1;
      const max = el.scrollWidth - el.clientWidth;
      if (max <= 0 || (event.deltaY < 0 ? el.scrollLeft <= 0 : el.scrollLeft >= max)) return;
      event.preventDefault();
      el.scrollLeft += event.deltaY * unit;
    }
    el.addEventListener("wheel", wheel, { passive: false });
    return () => el.removeEventListener("wheel", wheel);
  }, [strip, ready]);
}

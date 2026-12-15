"use client";

import { useLayoutEffect, useRef, type RefObject } from "react";
import { motion, playMotion } from "@/lib/motion";
import { useWorkspace } from "./workspace-context";

const progressProperty = {
  sidebar: "--canter-sidebar-open",
  compose: "--canter-compose-open",
  tabCount: "--canter-tab-count",
  activeTab: "--canter-active-tab",
};

// Page shells remount. Resume even an interrupted move at the last visible
// position, while CSS supplies the final layout on first paint and reduced motion.
export function useShellMotion(ref: RefObject<HTMLElement | null>, part: keyof typeof progressProperty, target: boolean | number) {
  const { navigationPositionRef } = useWorkspace();
  const movement = useRef<Animation | null>(null);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element?.offsetWidth || !window.matchMedia("(min-width: 1024px)").matches) return;
    const position = navigationPositionRef.current;
    const to = Number(target);
    const from = position[part] ?? to;
    const property = progressProperty[part];
    const animation = from !== to ? playMotion(element, [
      { [property]: String(from) },
      { [property]: String(to) },
    ], { duration: motion.layout }) : null;
    movement.current = animation;
    return () => {
      const progress = animation?.effect?.getComputedTiming().progress ?? 1;
      position[part] = from + (to - from) * progress;
      animation?.cancel();
      movement.current = null;
    };
  }, [ref, navigationPositionRef, part, target]);
  return movement;
}

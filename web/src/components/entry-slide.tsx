"use client";

import { useEffect, useRef } from "react";
import { flushSync } from "react-dom";
import { GlassSlideToConfirm } from "@/vendor/liquid-glass/glass-slide-to-confirm";
import { pullPage, sweepFrom, sweepPage } from "@/vendor/liquid-glass/glass-sweep";

export default function EntrySlide({ onOpen, disabled }: { onOpen: (swept: boolean) => void; disabled: boolean }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const slider = host.current?.querySelector('[role="slider"]');
    if (slider) return pullPage(slider, "center");
  }, []);

  function open() {
    const slider = host.current?.querySelector('[role="slider"]');
    if (!slider || !sweepPage({
      ...sweepFrom(slider, "center"),
      work: Promise.resolve(),
      change: () => flushSync(() => onOpen(true)),
      colors: ["#391379", "#7351ff", "#6fdcff", "#fff5e1"],
      tune: { gather: 260, snap: 240, beat: 60 },
    })) onOpen(false);
  }

  return (
    <div className="dark" ref={host}>
      <GlassSlideToConfirm size="lg" hint mirror disabled={disabled} resetAfter={0}
        pendingLabel="Opening" successLabel="Ready" fillClassName="bg-[#b5ceff] text-black" onConfirm={open}>
        Slide to open Canter
      </GlassSlideToConfirm>
    </div>
  );
}

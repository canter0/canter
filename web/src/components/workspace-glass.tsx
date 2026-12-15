"use client";

import dynamic from "next/dynamic";
import type { GlassOptics } from "@/vendor/liquid-glass/glass-layer";
import { useMediaQuery } from "./use-media-query";

// Keep the renderer off the public site and out of the critical dashboard bundle.
// The host's CSS is also the permanent treatment without WebGL2.
const GlassLayer = dynamic(() => import("@/vendor/liquid-glass/glass-layer"), { ssr: false });

const chrome: GlassOptics = {
  saturation: 0,
  dispersion: 0,
  light: 0.55,
  shadow: 0.25,
  cursorLight: true,
};

const frost: GlassOptics = {
  ...chrome,
  tintColor: "#191919",
  borderColor: "#ffffff",
  borderAlpha: 0.16,
  borderWidth: 1,
  refraction: 0.32,
  bendMode: "radial",
  cursorLight: false,
};

// Place first inside a data-glass-host. Opaque controls don't need DOM snapshots.
export function WorkspaceGlass({ surface = "control" }: { surface?: "control" | "selection" | "frost" }) {
  const accessibleFallback = useMediaQuery("(forced-colors: active), (prefers-reduced-transparency: reduce)");
  if (accessibleFallback) return null;
  if (surface === "frost") return <GlassLayer tint={0.86} blur={12} optics={frost} swell={false} />;
  return <GlassLayer material="tinted" optics={chrome} swell={surface === "control"} pull={false} />;
}

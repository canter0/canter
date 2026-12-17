import type { PointerEvent as ReactPointerEvent } from "react";
import { PULL, rubberBand, stepSpring } from "@/vendor/liquid-glass/engine";

const active = new WeakMap<HTMLElement, () => void>();

// Plain controls share the glass springs without adding a canvas to each row.
// Keep native scrolling, focus, and keyboard activation. A drag is not a click.
export function pullControl(event: ReactPointerEvent<HTMLElement>) {
  if (!event.isPrimary || event.button !== 0 || !event.nativeEvent.isTrusted || !(event.target instanceof Element)) return;
  const target = event.target.closest<HTMLElement>("button, [data-pull], summary, a[role=menuitem]");
  if (!target || target.matches(":disabled, [aria-disabled=true]") || target.closest("[inert], [role=slider], fieldset:disabled")) return;
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;

  const button = target;
  active.get(button)?.();
  const { clientX, clientY, pointerId } = event;
  const events = new AbortController();
  const options = { signal: events.signal, capture: true };
  const x = { x: 0, v: 0 }, y = { x: 0, v: 0 };
  const width = Math.max(button.offsetWidth, 1), height = Math.max(button.offsetHeight, 1);
  const size = Math.min(PULL.smallUntil, Math.max(width, height));
  const reach = PULL.smallReach + size * PULL.smallReachPerPx;
  const follow = { omega: 2 * Math.PI / (PULL.follow + size * PULL.followPerPx), zeta: 1 };
  const release = { omega: 2 * Math.PI / PULL.release, zeta: 1 - PULL.releaseBounce };
  const original = { translate: button.style.translate, scale: button.style.scale };
  let dx = 0, dy = 0, frame = 0, last = performance.now();
  let moved = false, applied = false;

  function reset() {
    events.abort();
    cancelAnimationFrame(frame);
    if (applied) Object.assign(button.style, original);
    active.delete(button);
  }
  function schedule() {
    if (frame) return;
    last = performance.now();
    frame = requestAnimationFrame(draw);
  }
  function draw(now: number) {
    const dt = Math.max(0, Math.min(.05, (now - last) / 1000));
    last = now;
    const released = events.signal.aborted;
    const tune = released ? release : follow;
    const movingX = stepSpring(x, released ? 0 : rubberBand(dx, reach), tune, dt);
    const movingY = stepSpring(y, released ? 0 : rubberBand(dy, reach), tune, dt);
    // Stop writing inline transforms once the rebound is below a visible pixel.
    if (!button.isConnected || (released && Math.hypot(x.x, y.x) < .03 && Math.hypot(x.v, y.v) < .35)) return reset();
    const sx = 1 + Math.min(.16, PULL.stretch * Math.abs(x.x) / width);
    const sy = 1 + Math.min(.16, PULL.stretch * Math.abs(y.x) / height);
    applied = true;
    button.style.translate = `${x.x}px ${y.x}px`;
    button.style.scale = `${sx / Math.sqrt(sy)} ${sy / Math.sqrt(sx)}`;
    frame = movingX || movingY ? requestAnimationFrame(draw) : 0;
  }
  active.set(button, reset);
  window.addEventListener("pointermove", e => {
    if (e.pointerId !== pointerId) return;
    dx = e.clientX - clientX;
    dy = e.clientY - clientY;
    moved ||= Math.hypot(dx, dy) > 10;
    // GlassLayer and GlassPopup already translate the entire host when live.
    if (!button.hasAttribute("data-glass-ready")) schedule();
  }, options);
  const end = (e: PointerEvent) => {
    if (e.pointerId !== pointerId) return;
    events.abort();
    if (applied) schedule();
    else reset();
    if (e.type === "pointerup" && moved) {
      const cancel = (click: MouseEvent) => {
        if (!click.detail) return;
        click.preventDefault();
        click.stopPropagation();
      };
      button.addEventListener("click", cancel, { capture: true, once: true });
      window.setTimeout(() => button.removeEventListener("click", cancel, true), 0);
    }
  };
  window.addEventListener("pointerup", end, options);
  window.addEventListener("pointercancel", end, options);
  window.addEventListener("blur", reset, { signal: events.signal });
}

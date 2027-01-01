"use client";

import { ArrowRight, Menu } from "./ui-icons";
import Link from "next/link";
import { useCallback, useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import { productFamilies, publicProducts } from "@/lib/public-products";
import { MotionPresence } from "./motion-presence";
import { MachineIcon } from "./machine-art";
import { useMediaQuery } from "./use-media-query";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./site-product-menu.module.css";

export function SiteProductMenu({ bookingURL }: { bookingURL: string }) {
  const [open, setOpen] = useState<"hover" | "manual" | null>(null);
  const id = useId();
  const mobile = useMediaQuery("(max-width: 680px)");
  const root = useRef<HTMLElement>(null);
  const desktopTrigger = useRef<HTMLButtonElement>(null);
  const mobileTrigger = useRef<HTMLButtonElement>(null);
  const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const cancelClose = useCallback(() => {
    if (closeTimer.current !== null) clearTimeout(closeTimer.current);
    closeTimer.current = null;
  }, []);
  const close = useCallback(() => {
    cancelClose();
    setOpen(null);
  }, [cancelClose]);

  useEffect(() => {
    if (!open) return;
    function outside(event: PointerEvent) {
      if (event.target instanceof Node && !root.current?.contains(event.target)) close();
    }
    function escape(event: globalThis.KeyboardEvent) {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (root.current?.contains(document.activeElement)) {
        event.preventDefault();
        (mobile ? mobileTrigger : desktopTrigger).current?.focus();
      }
      close();
    }
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", escape);
    return () => {
      cancelClose();
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("keydown", escape);
    };
  }, [open, mobile, close, cancelClose]);

  function openMenu(mode: "hover" | "manual") {
    cancelClose();
    setOpen(mode);
  }

  function toggle() {
    if (open === "manual") close();
    else openMenu("manual");
  }

  function moveLink(event: KeyboardEvent<HTMLDivElement>) {
    if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    const links = Array.from(event.currentTarget.querySelectorAll("a")).filter(link => link.offsetHeight);
    const index = links.findIndex(link => link === event.target);
    if (index < 0) return;
    event.preventDefault();
    const next = event.key === "Home" ? 0 : event.key === "End" ? links.length - 1
      : (index + (event.key === "ArrowDown" ? 1 : -1) + links.length) % links.length;
    links[next]?.focus();
  }

  return (
    <nav
      ref={root}
      className={styles.navigation}
      aria-label="Main navigation"
      onPointerEnter={cancelClose}
      onPointerLeave={event => {
        if (event.pointerType === "mouse" && open === "hover" && !root.current?.contains(document.activeElement)) {
          cancelClose();
          closeTimer.current = setTimeout(close, 160);
        }
      }}
      onFocusCapture={cancelClose}
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget)) close();
      }}
    >
      <button ref={desktopTrigger} type="button" className={styles.trigger} aria-expanded={Boolean(open)} aria-controls={open ? id : undefined} onClick={toggle}
        onPointerEnter={event => { if (event.pointerType === "mouse" && !open) openMenu("hover"); }}>
        Product <WorkspaceIcon className={styles.caret} name="down" width={14} height={14} />
      </button>
      <button ref={mobileTrigger} type="button" className={styles.mobileTrigger} aria-label="Site navigation" aria-expanded={Boolean(open)} aria-controls={open ? id : undefined} onClick={toggle}>
        {open ? <WorkspaceIcon name="close" width={20} height={20} /> : <Menu size={20} />}
      </button>
      <MotionPresence open={Boolean(open)}>
        <div id={id} className={styles.panel} onKeyDown={moveLink}>
          {productFamilies.map(({ kind, id, name }) => (
            <Link className={styles.choice} key={id} href={publicProducts[id].path} onNavigate={close}>
              <MachineIcon kind={kind} />{name}<ArrowRight size={16} />
            </Link>
          ))}
          <div className={styles.mobileLinks}>
            <Link href="/pricing" onNavigate={close}>Pricing</Link>
            <Link href="/docs" onNavigate={close}>Docs</Link>
            <Link href="/sign-in" onNavigate={close}>Sign in</Link>
            <a href={bookingURL} className={styles.mobileBooking} onClick={close}>Book a call</a>
          </div>
        </div>
      </MotionPresence>
      <Link className={styles.navLink} href="/docs" onNavigate={close} onPointerEnter={event => { if (event.pointerType === "mouse" && open === "hover" && !root.current?.contains(document.activeElement)) close(); }}>Docs</Link>
      <Link className={styles.navLink} href="/pricing" onNavigate={close} onPointerEnter={event => { if (event.pointerType === "mouse" && open === "hover" && !root.current?.contains(document.activeElement)) close(); }}>Pricing</Link>
    </nav>
  );
}

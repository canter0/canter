"use client";

import Link from "next/link";
import { useEffect, useRef, ViewTransition } from "react";
import { SiteProductMenu } from "./site-product-menu";
import styles from "./site-header.module.css";

const bookingURL = "https://cal.com/y9090";

export function SiteHeader({ sticky = false, getStartedHref }: { sticky?: boolean; getStartedHref?: string }) {
  const header = useRef<HTMLElement>(null);
  const getStartedLabel = "Get started";

  useEffect(() => {
    if (!sticky || !header.current) return;
    const element = header.current;
    function update() {
      element.toggleAttribute("data-floating", window.scrollY > 8);
    }
    update();
    window.addEventListener("scroll", update, { passive: true });
    return () => window.removeEventListener("scroll", update);
  }, [sticky]);

  return (
    <ViewTransition name="canter-site-header" default="none" share="canter-anchor"><header ref={header} className={sticky ? `${styles.header} ${styles.sticky}` : styles.header}>
      <Link href="/" className={`wordmark ${styles.wordmark}`} aria-label="Canter home">canter</Link>
      <SiteProductMenu bookingURL={bookingURL} />
      <div className={styles.actions}>
        <Link href="/sign-in" className={styles.signIn}>Sign in</Link>
        {getStartedHref
          ? <a href={getStartedHref} className={styles.getStarted}>{getStartedLabel}</a>
          : <Link href="/create-account" className={styles.getStarted}>{getStartedLabel}</Link>}
      </div>
    </header></ViewTransition>
  );
}

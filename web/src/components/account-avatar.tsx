"use client";

/* eslint-disable @next/next/no-img-element -- Photos are already resized and require the browser's authenticated request. */

import type { Account } from "@/lib/canter-api";
import { profileAvatarURL, profileName } from "@/lib/account-profile";
import styles from "./account-profile.module.css";

export function AccountAvatar({ account, size = 28, preview, status = false }: { account: Account; size?: number; preview?: string; status?: boolean }) {
  const src = preview ?? profileAvatarURL(account.profile);
  return <span className={styles.avatarWrap} style={{ width: size, height: size }} aria-hidden="true">
    <span className={styles.avatar} style={{ fontSize: size * .38 }}>
      {src ? <img draggable={false} src={src} alt="" width={size} height={size} /> : profileName(account).slice(0, 1).toUpperCase()}
    </span>
    {status ? <span className={styles.presenceDot} data-presence={account.profile?.presence ?? "online"} /> : null}
  </span>;
}

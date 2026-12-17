"use client";

import Link from "next/link";
import { useState } from "react";
import { SettingsShell, SettingRow } from "@/components/settings-shell";
import { CopyValue } from "@/components/copy-value";
import { AccountDeletion } from "@/components/account-deletion";
import { WorkspaceGlass } from "@/components/workspace-glass";
import { WorkspaceIcon } from "@/components/workspace-icon";
import { AccountAvatar } from "@/components/account-avatar";
import { pullControl } from "@/components/control-pull";
import { ProfileEditDialog } from "@/components/profile-edit-dialog";
import { profileName, presenceLabels } from "@/lib/account-profile";
import profileStyles from "@/components/account-profile.module.css";
import { useWorkspace } from "@/components/workspace-context";
import { clearLocalSessionData, requestSignOut, signOutRecoveryDestination, signOutUnconfirmedHref } from "@/lib/sign-out";
import styles from "@/components/settings.module.css";

export default function AccountPage() {
  const { data, error: loadError } = useWorkspace();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState(false);
  async function signOut() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const outcome = await requestSignOut();
      await clearLocalSessionData();
      window.location.replace(outcome.revocationConfirmed ? "/sign-in" : signOutUnconfirmedHref(signOutRecoveryDestination));
    }
    catch { setError("Canter could not confirm this session was revoked. Your drafts are untouched — try again."); setBusy(false); }
  }
  const account = data?.account;
  const profile = account?.profile;
  return <SettingsShell active="Profile" title="Profile">
    {error || loadError ? <p className={`${styles.notice} ${styles.error}`} role="alert">{error || String(loadError)}</p> : null}
    {account && <section className={profileStyles.identity} aria-label="Your profile" onPointerDownCapture={pullControl}>
      <button type="button" className={profileStyles.photoButton} aria-label="Edit profile photo" aria-haspopup="dialog" onClick={() => setEditing(true)}>
        <AccountAvatar account={account} size={68} status />
      </button>
      <div className={profileStyles.identityText}>
        <h2>{profileName(account)}</h2>
        <p>{profile?.username && <span>@{profile.username}</span>}{presenceLabels[profile?.presence ?? "online"]}</p>
      </div>
      <button type="button" className={profileStyles.editButton} aria-haspopup="dialog" data-glass-host onClick={() => setEditing(true)}>
        <WorkspaceGlass /><WorkspaceIcon name="edit" width="16" height="16" />Edit profile
      </button>
      {(profile?.status || profile?.bio) && <div className={profileStyles.details}>
        {profile.status && <p><WorkspaceIcon name="message" width="16" height="16" /><span>{profile.status}</span></p>}
        {profile.bio && <p className={profileStyles.bio}>{profile.bio}</p>}
      </div>}
    </section>}
    <section className={styles.section}>
      <h2>Account</h2>
      <div className={styles.card}>
        <SettingRow title="Email">{account?.email ?? "Loading…"}</SettingRow>
        <SettingRow title="Account ID"><CopyValue value={account?.id} label="Account ID" /></SettingRow>
        <Link className={styles.shortcut} href="/app/account/security">
          <WorkspaceIcon name="lock" width="18" height="18" />Sign-in and recovery
          <WorkspaceIcon name="chevron" width="16" height="16" />
        </Link>
      </div>
    </section>
    <section className={styles.section}>
      <h2>Session and data</h2>
      <div className={styles.card}>
        <SettingRow title="This browser"><button className={styles.button} disabled={busy} onClick={() => void signOut()}>{busy ? "Signing out…" : "Sign out"}</button></SettingRow>
        <SettingRow title="Delete account" description="Permanently remove your account and private data."><AccountDeletion disabled={busy || !account?.id} /></SettingRow>
      </div>
    </section>
    {editing && account && <ProfileEditDialog account={account} onClose={() => setEditing(false)} />}
  </SettingsShell>;
}

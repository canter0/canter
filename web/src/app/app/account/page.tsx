"use client";

import Link from "next/link";
import { useState } from "react";
import { SettingsShell, SettingRow } from "@/components/settings-shell";
import { CopyValue } from "@/components/copy-value";
import { AccountDeletion } from "@/components/account-deletion";
import { AccountAvatar } from "@/components/account-avatar";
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
  return <SettingsShell active="Profile" title="Profile" description="Your personal account and sign-in session.">
    {error || loadError ? <p className={`${styles.notice} ${styles.error}`} role="alert">{error || String(loadError)}</p> : null}
    <section className={styles.section}><h2>Personal information</h2><div className={styles.card}>
      <SettingRow title="Profile" description={data?.account.profile?.username ? `@${data.account.profile.username}` : "Your account in Canter"}>{data?.account && <div className={profileStyles.summaryIdentity}><AccountAvatar account={data.account} status /><span>{profileName(data.account)}</span><button type="button" className={styles.button} aria-haspopup="dialog" onClick={() => setEditing(true)}>Edit profile</button></div>}</SettingRow>
      <SettingRow title="Status" description={data?.account.profile?.status || "No custom status"}>{presenceLabels[data?.account.profile?.presence ?? "online"]}</SettingRow>
      <SettingRow title="Email" description="The email you use to sign in">{data?.account.email ?? "Loading…"}</SettingRow>
      <SettingRow title="Account ID" description="Use this when contacting support"><CopyValue value={data?.account.id} label="Account ID" /></SettingRow>
    </div></section>
    <section className={styles.section}><h2>Account security</h2><div className={styles.card}><SettingRow title="Sign-in and recovery" description="Passkeys, authenticator apps, recovery codes, and sessions."><Link className={styles.button} href="/app/account/security">Manage security</Link></SettingRow></div></section>
    <section className={styles.section}><h2>Session</h2><div className={styles.card}>
      <SettingRow title="Sign out" description="End this browser’s Canter session."><button className={styles.button} disabled={busy} onClick={() => void signOut()}>{busy ? "Signing out…" : "Sign out"}</button></SettingRow>
      <SettingRow title="Delete account" description="Permanently remove your account and private data."><AccountDeletion disabled={busy || !data?.account.id} /></SettingRow>
    </div></section>
    {editing && data?.account && <ProfileEditDialog account={data.account} onClose={() => setEditing(false)} />}
  </SettingsShell>;
}

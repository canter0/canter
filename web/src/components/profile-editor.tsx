"use client";

import { useId, useRef, useState, type FormEvent } from "react";
import { canterFetch, type Account, type AccountProfile } from "@/lib/canter-api";
import { emptyProfile, prepareProfilePhoto } from "@/lib/account-profile";
import { useWorkspace } from "./workspace-context";
import { AccountAvatar } from "./account-avatar";
import { PresenceSelect } from "./presence-select";
import shared from "./settings.module.css";
import styles from "./account-profile.module.css";

const fields = ["nickname", "username", "bio", "status", "presence"] as const;

export function ProfileEditor({ account, onSavingChange, onClose }: { account: Account; onSavingChange: (saving: boolean) => void; onClose: () => void }) {
  const usernameHint = useId();
  const { updateProfile } = useWorkspace();
  const [draft, setDraft] = useState(() => ({ ...emptyProfile, ...account.profile }));
  const [baseline, setBaseline] = useState(draft);
  const [avatarData, setAvatarData] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [preparing, setPreparing] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const photo = useRef<HTMLInputElement>(null);
  const photoGeneration = useRef(0);
  const dirty = avatarData !== undefined || fields.some(key => draft[key] !== baseline[key]);
  function edit(key: keyof AccountProfile, value: string) {
    // The API counts Unicode code points. Native maxLength counts UTF-16 units.
    const limit = key === "nickname" ? 64 : key === "bio" ? 280 : key === "status" ? 80 : 0;
    const next = limit ? Array.from(value).slice(0, limit).join("") : value;
    setDraft(current => ({ ...current, [key]: next }));
    setSaved(false);
  }
  async function selectPhoto(file?: File) {
    if (!file) return;
    const generation = ++photoGeneration.current;
    setPreparing(true); setError(""); setSaved(false);
    try {
      const data = await prepareProfilePhoto(file);
      if (generation === photoGeneration.current) setAvatarData(data);
    } catch (cause) { if (generation === photoGeneration.current) setError(cause instanceof Error ? cause.message : "That photo could not be read."); }
    finally { if (generation === photoGeneration.current) setPreparing(false); if (photo.current) photo.current.value = ""; }
  }
  async function save(event: FormEvent) {
    event.preventDefault();
    if (busy || preparing || !dirty) return;
    setBusy(true); onSavingChange(true); setError(""); setSaved(false);
    try {
      const changes: Partial<AccountProfile> & { avatarData?: string } = {};
      for (const key of fields) {
        if (draft[key] !== baseline[key]) Object.assign(changes, { [key]: draft[key] });
      }
      if (avatarData !== undefined) changes.avatarData = avatarData;
      const profile = await canterFetch<AccountProfile>("/me/profile", { method: "PATCH", body: JSON.stringify(changes) });
      updateProfile(profile); setDraft(profile); setBaseline(profile); setAvatarData(undefined); setSaved(true);
    } catch (cause) { setError(cause instanceof Error ? cause.message : "Your profile could not be saved."); }
    finally { setBusy(false); onSavingChange(false); }
  }
  return <form className={styles.editor} onSubmit={save} aria-label="Edit profile" aria-busy={busy || preparing}>
    <div className={styles.photoRow}>
      <button type="button" className={styles.photoButton} aria-label="Choose a profile photo" disabled={busy || preparing} onClick={() => photo.current?.click()}>
        <AccountAvatar account={{ ...account, profile: draft }} status size={64} preview={avatarData === "" ? "" : avatarData ? `data:image/png;base64,${avatarData}` : undefined} />
      </button>
      <div>
        <div className={styles.photoActions}>
          <button type="button" className={shared.button} disabled={busy || preparing} onClick={() => photo.current?.click()}>{preparing ? "Preparing…" : "Change photo"}</button>
          {avatarData || (avatarData !== "" && draft.avatarVersion) ? <button type="button" className={styles.textButton} disabled={busy || preparing} onClick={() => { photoGeneration.current++; setAvatarData(""); setSaved(false); }}>Remove</button> : null}
        </div>
        <p className={styles.hint}>PNG, JPEG or WebP · Square crop</p>
      </div>
      <input ref={photo} hidden type="file" accept="image/png,image/jpeg,image/webp" aria-label="Profile photo" onChange={event => void selectPhoto(event.target.files?.[0])} />
    </div>
    <div className={styles.fieldGrid}>
      <label className={styles.field}>Nickname
        <input autoComplete="nickname" value={draft.nickname} disabled={busy} placeholder="Display name" onChange={event => edit("nickname", event.target.value)} />
      </label>
      <div className={styles.field}>
        <label className={styles.field}>Username
          <span className={styles.usernameInput}><span aria-hidden="true">@</span><input autoCapitalize="none" autoCorrect="off" spellCheck={false} autoComplete="off" value={draft.username} maxLength={32} disabled={busy} placeholder="username" aria-describedby={usernameHint} onChange={event => edit("username", event.target.value)} /></span>
        </label>
        <span className={styles.hint} id={usernameHint}>3–32 letters, numbers or underscores. Start with a letter or number.</span>
      </div>
    </div>
    <label className={styles.field}>
      <span className={styles.bioLabel}>Bio<span aria-hidden="true">{Array.from(draft.bio).length}/280</span></span>
      <textarea value={draft.bio} rows={3} disabled={busy} placeholder="A little about you" onChange={event => edit("bio", event.target.value)} />
    </label>
    <div className={styles.fieldGrid} id="profile-status">
      <label className={styles.field}>Status
        <input value={draft.status} disabled={busy} placeholder="What are you up to?" onChange={event => edit("status", event.target.value)} />
      </label>
      <div className={styles.field}><span>Availability</span><PresenceSelect value={draft.presence} disabled={busy} onChange={value => edit("presence", value)} /></div>
    </div>
    {error && <p className={`${shared.notice} ${shared.error}`} role="alert">{error}</p>}
    <div className={styles.saveRow}>
      <span role="status" className={styles.hint}>{saved ? "Profile saved." : ""}</span>
      <button type="button" className={styles.textButton} disabled={busy} onClick={onClose}>{saved ? "Done" : "Cancel"}</button>
      <button className={shared.primary} disabled={busy || preparing || !dirty} type="submit">{busy ? "Saving…" : "Save changes"}</button>
    </div>
  </form>;
}

"use client";

import { useRef, useState } from "react";
import type { Account } from "@/lib/canter-api";
import { useDialog } from "./use-dialog";
import { pullControl } from "./control-pull";
import { WorkspaceGlass } from "./workspace-glass";
import { WorkspaceIcon } from "./workspace-icon";
import { ProfileEditor } from "./profile-editor";
import styles from "./account-profile.module.css";

export function ProfileEditDialog({ account, onClose }: { account: Account; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [saving, setSaving] = useState(false);
  const dismiss = useDialog(ref, 'input[autocomplete="nickname"]');
  function close() {
    if (saving) return;
    dismiss(onClose);
  }
  return <dialog ref={ref} onPointerDownCapture={pullControl} className={styles.editDialog} data-glass-host aria-labelledby="edit-profile-heading" onCancel={event => { event.preventDefault(); close(); }}>
    <WorkspaceGlass surface="frost" />
    <header className={styles.dialogHeader}><h2 id="edit-profile-heading">Edit profile</h2><button type="button" aria-label="Close profile editor" disabled={saving} onClick={close}><WorkspaceIcon name="close" width="18" height="18" /></button></header>
    <ProfileEditor onClose={close} account={account} onSavingChange={setSaving} />
  </dialog>;
}

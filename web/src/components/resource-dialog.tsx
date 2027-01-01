"use client";

import { useId, useRef, type FormEventHandler, type ReactNode } from "react";
import { useDialog } from "./use-dialog";
import { ArrowRight, X, type UIIcon } from "./ui-icons";
import sheet from "./machine-sheet.module.css";
import styles from "./resource-dialog.module.css";

export function ResourceDialog({ icon: Icon, title, preview, progress, children, onClose, pending, onSubmit, action, error, disabled = false }: {
  icon: UIIcon;
  title: string;
  preview?: ReactNode;
  progress?: ReactNode;
  children: ReactNode;
  onClose: () => void;
  pending?: boolean;
  onSubmit?: FormEventHandler<HTMLFormElement>;
  action?: string;
  error?: string;
  disabled?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const dismiss = useDialog(ref, 'input[name="name"]');
  function close() {
    if (!pending) dismiss(onClose);
  }
  return <dialog className={styles.dialog} data-machine={!!preview || undefined} data-setup={!!progress || undefined} ref={ref} aria-labelledby={titleId} aria-busy={pending || undefined}
    onCancel={event => { event.preventDefault(); close(); }}>
    <form className={preview ? sheet.sheet : undefined} onSubmit={event => {
      event.preventDefault();
      if (onSubmit && !disabled && !pending) onSubmit(event);
    }}>
      {preview}
      <div className={styles.body}>
        <header>
          {!preview && <Icon size={20} />}
          <h2 id={titleId}>{title}</h2>
          <button aria-label="Close" type="button" onClick={close} disabled={pending}><X size={17} /></button>
        </header>
        {progress}
        <div className={styles.fields}>
          {children}
          {error && <p role="alert" className={styles.error}>{error}</p>}
        </div>
        {onSubmit && <footer>
          <button type="button" className={styles.cancel} disabled={pending} onClick={close}>Cancel</button>
          <button className={styles.primary} type="submit" disabled={disabled || pending}>{action}{progress && !pending && <ArrowRight size={16} />}</button>
        </footer>}
      </div>
    </form>
  </dialog>;
}

"use client";
import { useRef, useState } from "react";
import type { OperatorAttachment } from "@/lib/operator-api";
import { attachmentSize, attachmentURL } from "@/lib/operator-attachments";
import { OperatorPDFPreview } from "./operator-pdf-preview";
import { useDialog } from "./use-dialog";
import { WorkspaceIcon } from "./workspace-icon";
import styles from "./operator-workspace.module.css";

export function OperatorAttachments({ items, onRemove, disabled }: { items: OperatorAttachment[]; onRemove?: (id: string) => void; disabled?: boolean }) {
  const [previewId, setPreviewId] = useState<string | null>(null);
  const preview = items.find(item => item.id === previewId);
  return <>
    <div className={styles.attachments} data-draft={!!onRemove || undefined} role="group" aria-label="Attachments">{items.map(item => <div key={item.id} className={styles.attachment} data-image={item.mediaType.startsWith("image/")}>
      <button type="button" className={styles.attachmentPreview} aria-label={`Preview ${item.name}`} title={`${item.name} · ${attachmentSize(item.size)}`} onClick={() => setPreviewId(item.id)}>
        {/* Local validated data URLs do not need the remote image optimizer. */}
        {/* eslint-disable-next-line @next/next/no-img-element */}
        {item.mediaType.startsWith("image/") ? <img src={attachmentURL(item)} draggable={false} alt="" /> : <span className={styles.attachmentIcon}><WorkspaceIcon name="file" /></span>}
        <span><strong>{item.name}</strong><small>{attachmentSize(item.size)}</small></span>
      </button>
      {onRemove ? <button type="button" className={styles.removeAttachment} aria-label={`Remove ${item.name}`} disabled={disabled} onClick={() => onRemove(item.id)}><WorkspaceIcon name="close" width="12" height="12" /></button> : null}
    </div>)}</div>
    {preview && <AttachmentPreview preview={preview} onClose={() => setPreviewId(null)} />}
  </>;
}

function AttachmentPreview({ preview, onClose }: { preview: OperatorAttachment; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const dismiss = useDialog(dialog, "header button");
  const close = () => dismiss(onClose);
  return (
    <dialog
      ref={dialog}
      aria-label={`Preview ${preview.name}`}
      className={styles.attachmentDialog}
      onCancel={event => { event.preventDefault(); close(); }}
      onClick={event => { if (event.target === event.currentTarget) close(); }}
    >
      <header>
        <span>{preview.name}</span>
        <button type="button" aria-label="Close preview" onClick={close}><WorkspaceIcon name="close" /></button>
      </header>
      {preview.mediaType.startsWith("image/") ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={attachmentURL(preview)} alt={preview.name} />
      ) : preview.mediaType === "application/pdf" ? (
        <OperatorPDFPreview key={preview.id} attachment={preview} />
      ) : preview.mediaType === "text/plain" ? (
        <pre>{new TextDecoder().decode(Uint8Array.from(atob(preview.dataBase64), c => c.charCodeAt(0)))}</pre>
      ) : (
        <div className={styles.note}>
          <p>An Office document. Readable text and cells are extracted for the conversation. Download the original to open its full formatting.</p>
          <a href={attachmentURL(preview)} download={preview.name}>Download {preview.name}</a>
        </div>
      )}
    </dialog>
  );
}

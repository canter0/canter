import type { ReactNode } from "react";
import type { UIIcon } from "@/components/ui-icons";
import styles from "./workspace-start.module.css";

type StartProps = {
  icon: UIIcon;
  artwork?: ReactNode;
  title: string;
  description: string;
  children: ReactNode;
  note?: string;
};

export function WorkspaceStart({ icon: Icon, artwork, title, description, children, note }: StartProps) {
  return <div className={styles.start} data-motion="reveal">
    {artwork ?? <span className={styles.art} aria-hidden="true"><Icon size={31} strokeWidth={1.65} /></span>}
    <h2>{title}</h2>
    <p>{description}</p>
    <div className={styles.actions}>{children}</div>
    {note && <small role="status">{note}</small>}
  </div>;
}

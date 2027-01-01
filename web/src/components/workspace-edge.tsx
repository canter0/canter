import styles from "./workspace-edge.module.css";

// The middle stretches with the toolbar. Both ends meet the sheet with
// horizontal tangents, including when the available space gets very narrow.
export function WorkspaceEdge() {
  const curve = (
    <svg viewBox="0 0 64 36" preserveAspectRatio="none" focusable="false">
      <path d="M0 35.5 C28 35.5 31 .5 64 .5 V36 H0Z" fill="var(--sheet-fill, white)" />
      <path d="M0 35.5 C28 35.5 31 .5 64 .5" fill="none" stroke="currentColor" vectorEffect="non-scaling-stroke" />
    </svg>
  );
  return <span className={styles.edge} aria-hidden="true">
    <span className={styles.contour}>{curve}<span />{curve}</span>
  </span>;
}

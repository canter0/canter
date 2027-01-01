import { MachineArt } from "./machine-art";
import styles from "./machine-sheet.module.css";

// The controller confirms the pairing. Keep both endpoints in place while
// the pairing command gives way to the resource quote.
export function VPSConnection({ paired, level }: { paired: boolean; level: number }) {
  return (
    <svg className={styles.connection} aria-hidden="true" viewBox="0 0 500 190" data-paired={paired}>
      <g transform="translate(192 6) scale(-1 1)">
        <svg width="184" height="176"><MachineArt kind="laptop" /></svg>
      </g>
      <svg x="301" y="19" width="195" height="164">
        <MachineArt kind="vps" level={level} />
      </svg>
      <g transform="translate(246 99)">
        <path d="M-56 0H56" stroke="#bac3ce" strokeWidth="3" strokeDasharray=".2 8" strokeLinecap="round" />
        <path className={styles.signal} d="M-56 0H56" stroke="currentColor" strokeWidth="3" strokeDasharray=".2 8" strokeLinecap="round" />
        <g className={styles.confirmed}>
          <circle r="19" fill="white" stroke="#e1e6ec" />
          <circle r="15" fill="#198461" />
          <path d="m-6 0 4 4 8-9" fill="none" stroke="white" strokeWidth="2.8" strokeLinecap="round" strokeLinejoin="round" />
        </g>
      </g>
    </svg>
  );
}

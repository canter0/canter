import { Check } from "./ui-icons";
import { MachineArt } from "./machine-art";
import { VPSConnection } from "./vps-connection";
import styles from "./machine-sheet.module.css";

export type Configuration = { vcpus: number; memoryMiB: number; diskGiB: number };

type MachinePreviewProps = {
  kind: "vps" | "sandboxes";
  machine?: Configuration;
  title: string;
  detail?: string;
  ready?: boolean;
  paired?: boolean;
};

function memory(mib: number) {
  return mib < 1024 ? mib + " MiB" : mib / 1024 + " GiB";
}

export function MachinePreview({ kind, title, detail, machine, ready, paired }: MachinePreviewProps) {
  // A single selection supplies both the mobile machine and the desktop pair.
  // Each preset doubles in memory, from 512 MiB through 16 GiB.
  const level = machine?.memoryMiB
    ? Math.min(6, 1 + Math.round(Math.log2(Math.max(512, machine.memoryMiB) / 512)))
    : 0;
  const rows = machine && [
    ["CPU", machine.vcpus ? machine.vcpus + " vCPU" : "—"],
    ["Memory", machine.memoryMiB ? memory(machine.memoryMiB) : "—"],
    ["Disk", machine.diskGiB ? machine.diskGiB + " GiB" : "—"],
  ];
  return <div className={styles.preview} data-kind={kind}>
    <div className={styles.scene} data-connection={paired !== undefined || undefined}>
      {paired !== undefined && <VPSConnection paired={paired} level={level} />}
      <div className={styles.figure}>
        <MachineArt kind={kind} level={level} active={ready} />
      </div>
    </div>
    <div className={styles.identity}>
      <strong>{title}</strong>
      {detail && <span>{detail}</span>}
    </div>
    {rows && <dl className={styles.specs}>
      {rows.map(([label,value]) => <div key={label}><dt>{label}</dt><dd key={value}>{value}</dd></div>)}
    </dl>}
  </div>;
}

export function ServerProgress({ step }: { step: 0 | 1 | 2 }) {
  return <ol className={styles.progress} aria-label="VPS setup">
    {["Configure", "Pair", "Review"].map((label,i) =>
      <li key={label} aria-current={step === i ? "step" : undefined} data-done={i < step || undefined}>
        <span aria-hidden="true">{i < step ? <Check size={12} /> : i + 1}</span>{label}
      </li>)}
  </ol>;
}

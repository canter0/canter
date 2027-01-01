import { Box, CircleCheck, CircleDashed, CirclePause, CircleX, GitBranch, LoaderCircle, Server, Timer } from "@/components/ui-icons";
import styles from "./work-rows.module.css";

export type ResourceType = "Sandboxes" | "CI" | "VPS";
export type WorkEntry = { title: string; type: ResourceType; detail: string; state: string; time: string };

export const resourceIcons = { Sandboxes: Box, CI: GitBranch, VPS: Server };
export const types = ["All", "Sandboxes", "CI", "VPS"] as const;

export function StateLabel({ state }: { state: string }) {
  const style = /^(passed|ready|succeeded|success|active)$/i.test(state) ? "good"
    : /fail|timed out|error/i.test(state) ? "bad" : /running|starting|preparing/i.test(state) ? "live"
    : /sleep|stopped|paused/i.test(state) ? "asleep" : /review|waiting|queued/i.test(state) ? "waiting" : "quiet";
  const Icon = { good: CircleCheck, live: LoaderCircle, bad: CircleX, quiet: CircleDashed, asleep: CirclePause, waiting: Timer }[style];
  if (state === "Pair computer" || state === "Review") return <span className={styles.next}>{state}</span>;
  return <span className={styles.status} data-tone={style}><Icon /><span>{state}</span></span>;
}

export function ResourceIcon({ type }: { type: ResourceType }) {
  const Icon = resourceIcons[type];
  return <span className={styles.icon} data-product={type} aria-hidden="true"><Icon /></span>;
}

export function WorkRow({ item }: { item: WorkEntry }) {
  return <span className={styles.row}>
    <ResourceIcon type={item.type} />
    <span className={styles.copy}><strong>{item.title}</strong><span>{item.detail}</span></span>
    <StateLabel state={item.state} />
    <span className={styles.time}>{item.time}</span>
  </span>;
}

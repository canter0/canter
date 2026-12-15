import Link from "next/link";
import { ArrowUpRight, Bookmark, Boxes, HardDrive, Layers, Monitor, Terminal } from "lucide-react";
import { WorkspaceGlass } from "./workspace-glass";
import shared from "./workspace.module.css";
import styles from "./sandbox-shell.module.css";

const examples = {
  computer: {
    icons: [Terminal, Monitor, HardDrive],
    title: "Run your first sandbox",
    description: "Give Canter a task to run on an isolated Linux computer. Review the machine and cost before it starts.",
    prompt: "Help me run my project’s tests in a Linux sandbox. Ask which repository to use and show me the size and estimated cost before starting.",
    docs: "/docs/sandboxes/computers",
  },
  batch: {
    icons: [Boxes, Layers, Boxes],
    title: "Run tasks in parallel",
    description: "Try a test suite across multiple runtimes. Each worker gets its own sandbox, logs, and result.",
    prompt: "Plan a Super Sandbox batch to run my tests on two different runtime versions. Ask me for the project and versions, then show the cost and wait for approval.",
    docs: "/docs/sandboxes/super-sandboxes",
  },
  save: {
    icons: [HardDrive, Bookmark, Layers],
    title: "Keep a working setup",
    description: "Sleep a computer to save its files and packages. Turn a save into a template to start another computer with the same setup.",
    prompt: "Help me save a sandbox environment for reuse. Show the available computers and storage costs before making any changes.",
    docs: "/docs/sandboxes/saved-environments",
  },
};

export function sandboxDraft(kind: keyof typeof examples) {
  return `/app?compose=1&prompt=${encodeURIComponent(examples[kind].prompt)}`;
}

export function SandboxStart({ kind, available, writable = true }: { kind: keyof typeof examples; available: boolean; writable?: boolean }) {
  const { title, description, docs, icons } = examples[kind];
  return <div className={styles.start} data-motion="reveal">
    <div className={styles.art} aria-hidden="true">{icons.map((Icon, index) =>
      <span key={index} data-glass-host><WorkspaceGlass surface="selection" /><Icon strokeWidth={1.45} /></span>)}</div>
    <h2>{title}</h2>
    <p>{description}</p>
    <div className={styles.actions}>
      {writable && <Link className={shared.primaryButton} href={sandboxDraft(kind)}>{available ? "Ask Canter" : "Plan with Canter"} <ArrowUpRight size={15}/></Link>}
      <Link href={docs}>Read the guide</Link>
    </div>
    {!available && <small role="status">{kind === "batch" ? "New batches are unavailable on this server." : kind === "save" ? "Saved environments are unavailable on this server." : "New computers are unavailable on this server."}</small>}
  </div>;
}

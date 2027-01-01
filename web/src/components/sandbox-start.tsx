import type { ReactNode } from "react";
import Link from "next/link";
import { ArrowUpRight, Bookmark, Layers, Monitor } from "@/components/ui-icons";
import { MachineScene } from "./machine-art";
import { WorkspaceStart } from "./workspace-start";
import shared from "./workspace.module.css";

const examples = {
  computer: {
    icon: Monitor,
    title: "Run your first sandbox",
    description: "Choose a Linux machine, then add a repository or start with a blank workspace.",
    prompt: "Help me run my project’s tests in a Linux sandbox. Ask which repository to use and show me the size and estimated cost before starting.",
    docs: "/docs/sandboxes/computers",
  },
  batch: {
    icon: Layers,
    title: "Run tasks in parallel",
    description: "Try a test suite across multiple runtimes. Each worker gets its own sandbox, logs, and result.",
    prompt: "Plan a Super Sandbox batch to run my tests on two different runtime versions. Ask me for the project and versions, then show the cost and wait for approval.",
    docs: "/docs/sandboxes/super-sandboxes",
  },
  save: {
    icon: Bookmark,
    title: "Keep a working setup",
    description: "Put a computer to sleep to save its files and packages. Reuse that setup as a template.",
    prompt: "Help me save a sandbox environment for reuse. Show the available computers and storage costs before making any changes.",
    docs: "/docs/sandboxes/saved-environments",
  },
};

export function sandboxDraft(kind: keyof typeof examples) {
  return `/app?compose=1&prompt=${encodeURIComponent(examples[kind].prompt)}`;
}

export function SandboxStart({ kind, available, writable = true, action }: { kind: keyof typeof examples; available: boolean; writable?: boolean; action?: ReactNode }) {
  const { title, description, docs, icon } = examples[kind];
  const note = kind === "batch" ? "New batches are unavailable on this server."
    : kind === "save" ? "Saved environments are unavailable on this server." : "New computers are unavailable on this server.";
  return <WorkspaceStart artwork={<MachineScene kind="sandboxes" variant={kind} />} title={title} description={description} icon={icon} note={available ? undefined : note}>
    {writable && (action ?? <Link className={shared.primaryButton} href={sandboxDraft(kind)}>{available ? "Ask Canter" : "Plan with Canter"} <ArrowUpRight size={15}/></Link>)}
    <Link href={docs}>Read the guide</Link>
  </WorkspaceStart>;
}

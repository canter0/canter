"use client";

import { useState } from "react";
import Link from "next/link";
import { ArrowUpRight, BookOpen, CodeXml, KeyRound, Terminal } from "@/components/ui-icons";
import { AppShell } from "@/components/app-shell";
import { CopyValue } from "@/components/copy-value";
import { MotionNav } from "@/components/motion-nav";
import { useWorkspace } from "@/components/workspace-context";
import shared from "@/components/workspace.module.css";
import styles from "@/components/sandbox-shell.module.css";

export default function SandboxDevelopersPage() {
  const { data } = useWorkspace();
  const [sdk, setSdk] = useState(false);
  const workspace = data?.workspace.id;
  const snippet = sdk ? "sandboxes, err := client.ListSandboxes(ctx, token, workspace)" :
    `canter sandbox list --workspace ${workspace}`;
  return <AppShell active="Sandboxes" pageTitle="CLI and SDK">
    <section className={`${shared.contentPage} ${styles.developers}`}>
      <h1>CLI and SDK</h1>
      <p>List the computers in this organization from a terminal or your Go app.</p>
      <div className={styles.sample}>
        <MotionNav name="sandbox-client" role="group" label="Example language" className={styles.language}>
          <button aria-pressed={!sdk} onClick={() => setSdk(false)}><Terminal size={16} />CLI</button>
          <button aria-pressed={sdk} onClick={() => setSdk(true)}><CodeXml size={16} />Go SDK</button>
        </MotionNav>
        {workspace && <CopyValue key={snippet} label="example" value={snippet} />}
      </div>
      <p>{sdk ? "Use a signed-in Canter client and pass your organization ID as workspace." : "Sign in with the Canter CLI before running the command."}</p>
      {sdk && <CopyValue value={workspace} label="organization ID" />}
      <div className={styles.resources}>
        <Link href={sdk ? "/docs/sdk" : "/docs/cli"}><BookOpen size={17} />{sdk ? "Set up the Go SDK" : "Set up the CLI"}<ArrowUpRight size={15} /></Link>
        <Link href="/app/account/api-keys"><KeyRound size={17} />Manage API keys<ArrowUpRight size={15} /></Link>
      </div>
    </section>
  </AppShell>;
}

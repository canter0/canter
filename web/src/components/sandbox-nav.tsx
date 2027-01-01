"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Bookmark, Boxes, CodeXml, KeyRound, Monitor, GitBranch, LockKeyhole } from "@/components/ui-icons";
import { MotionNav } from "./motion-nav";
import { SandboxOrganization } from "./sandbox-shell";
import shared from "./workspace.module.css";
import styles from "./sandbox-shell.module.css";

const sections = [
  { href: "/app/sandboxes", label: "Computers", Icon: Monitor },
  { href: "/app/sandboxes/super", label: "Super Sandboxes", Icon: Boxes },
  { href: "/app/sandboxes/library", label: "Saved environments", Icon: Bookmark },
  { href: "/app/sandboxes/developers", label: "CLI and SDK", Icon: CodeXml },
];

const access = [
  { href: "/app/account/connections#repositories", label: "GitHub access", Icon: GitBranch },
  { href: "/app/settings/secrets", label: "Secrets", Icon: LockKeyhole },
  { href: "/app/account/api-keys", label: "API keys", Icon: KeyRound },
];

export function SandboxNav({ onNavigate }: { onNavigate: () => void }) {
  const pathname = usePathname();
  const current = sections.slice(1).find(({ href }) => pathname === href || pathname.startsWith(`${href}/`)) ?? sections[0];
  return <MotionNav name="sandboxes" label="Sandboxes" className={`${shared.navigation} ${styles.navigation}`}>
    <h2>Sandboxes</h2>
    {sections.map(({ href, label, Icon }) => <Link key={href} href={href} className={shared.navLink}
      onNavigate={onNavigate} aria-label={label} title={label} aria-current={current.href === href ? "page" : undefined}>
      <Icon aria-hidden="true" /><span>{label}</span>
    </Link>)}
    <h2>Access</h2>
    {access.map(({ href, label, Icon }) => <Link key={href} href={href} onNavigate={onNavigate} className={shared.navLink} aria-label={label} title={label}>
      <Icon aria-hidden="true" /><span>{label}</span>
    </Link>)}
    <SandboxOrganization />
  </MotionNav>;
}

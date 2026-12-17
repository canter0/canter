"use client";

import { useId } from "react";
import { Check, Eye, FilePenLine, ShieldCheck, Zap } from "lucide-react";
import type { Authority } from "@/lib/canter-api";
import styles from "./agent-permissions.module.css";

export const readAuthority: Authority = { inspect: true, draft: false, applyMode: "never" };
export const writeAuthority: Authority = { inspect: true, draft: true, applyMode: "automatic" };

// Each choice represents one complete grant. There is no implicit upgrade from
// drafting to applying changes when the user switches out of read-only mode.
const levels = [
  { label: "Read only", description: "View apps and configuration.", icon: Eye, grant: readAuthority },
  { label: "Draft changes", description: "Prepare changes for someone else to apply.", icon: FilePenLine,
    grant: { inspect: true, draft: true, applyMode: "never" } },
  { label: "Ask for approval", description: "Apply changes and deploy after approval.", icon: ShieldCheck,
    grant: { inspect: true, draft: true, applyMode: "human-approval-required" } },
  { label: "Apply automatically", description: "Apply changes and deploy without asking.", icon: Zap, grant: writeAuthority },
];

export function sameAuthority(a: Authority, b: Authority) {
  return a.inspect === b.inspect && a.draft === b.draft && a.applyMode === b.applyMode;
}

export function permissionLevel(authority: Authority) {
  return levels.find(level => sameAuthority(level.grant, authority));
}

export function permissionName(authority: Authority) {
  return permissionLevel(authority)?.label ?? "Custom permissions";
}

export function AgentPermissions({ value, onChange, disabled = false }: { value: Authority; onChange: (value: Authority) => void; disabled?: boolean }) {
  const id = useId();
  return (
    <fieldset className={styles.fieldset} disabled={disabled}>
      <legend className="sr-only">Permissions</legend>
      {levels.map(({ label, description, icon: Icon, grant }, index) => {
        const selected = sameAuthority(value, grant);
        const optionId = `${id}-${index}`;
        return (
          <label className={styles.choice} data-pull key={label} data-selected={selected || undefined}>
            <input type="radio" name={id} checked={selected} onChange={() => onChange(grant)}
              aria-labelledby={optionId} aria-describedby={`${optionId}-detail`} />
            <Icon size={19} strokeWidth={1.65} aria-hidden />
            <span>
              <strong id={optionId}>{label}</strong>
              <small id={`${optionId}-detail`}>{description}</small>
            </span>
            {selected && <Check className={styles.check} size={17} strokeWidth={2} aria-hidden />}
          </label>
        );
      })}
    </fieldset>
  );
}

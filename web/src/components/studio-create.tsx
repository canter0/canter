"use client";

import Link from "next/link";
import { useCallback, useId, useImperativeHandle, useRef, useState, type Ref } from "react";
import type { SandboxListResponse } from "@/lib/sandboxes";
import type { Servers } from "@/lib/studio";
import { focusMenuItemUnderPointer, moveMenuFocus } from "@/lib/interaction";
import { usePopover } from "./use-popover";
import { useWorkspace } from "./workspace-context";
import { MotionPresence } from "./motion-presence";
import { Box, ChevronDown, Plus, Server } from "./ui-icons";
import { MachineIcon } from "./machine-art";
import { ResourceDialog } from "./resource-dialog";
import { SandboxCreateDialog } from "./sandbox-create-dialog";
import { VPSCreateDialog } from "./vps-create-dialog";
import { pullControl } from "./control-pull";
import styles from "./studio-create.module.css";

type Resource = "sandbox" | "vps";
export type OpenStudioResource = (kind: Resource) => void;
type Catalog<T> = { data?: T; error: string; refresh: () => void };

type Props =
  | { kind: "sandbox"; boxes: Catalog<SandboxListResponse> }
  | { kind: "vps"; servers: Catalog<Servers> }
  | { kind: "overview"; boxes: Catalog<SandboxListResponse>; servers: Catalog<Servers>; openResource: Ref<OpenStudioResource> };

export function StudioCreate(props: Props) {
  const { data: { workspace, account } } = useWorkspace();
  if (workspace.role !== "owner" && workspace.role !== "operator") return null;
  return <CreateControl key={[workspace.id, account.id, workspace.role].join(":")} {...props} />;
}

function CreateControl(props: Props) {
  const { data: { workspace } } = useWorkspace();
  const [open, setOpen] = useState(false);
  const [resource, setResource] = useState<Resource | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const menuId = useId();
  const close = useCallback(() => setOpen(false), []);
  usePopover(open, root, close);
  useImperativeHandle(props.kind === "overview" ? props.openResource : null, () => choose);

  function choose(kind: Resource) {
    close();
    trigger.current?.focus({ preventScroll: true });
    setResource(kind);
  }
  const onClose = () => setResource(null);
  const overview = props.kind === "overview";
  const boxes = props.kind !== "vps" ? props.boxes : null;
  const servers = props.kind !== "sandbox" ? props.servers : null;
  const query = resource === "sandbox" ? boxes : servers;
  return <>
    <div ref={root} className={styles.create} onPointerDownCapture={pullControl}>
      <button ref={trigger} type="button" data-pull className={styles.new}
        aria-haspopup={overview ? "menu" : "dialog"} aria-expanded={overview ? open : undefined}
        aria-controls={open ? menuId : undefined}
        onClick={() => props.kind === "overview" ? setOpen(!open) : choose(props.kind)}
        onKeyDown={event => {
          if (overview && ["ArrowUp", "ArrowDown"].includes(event.key)) {
            event.preventDefault();
            setOpen(true);
          }
        }}>
        <Plus size={16} />{overview ? "New" : props.kind === "sandbox" ? "New sandbox" : "New VPS"}
        {overview && <ChevronDown size={14} />}
      </button>
      <MotionPresence open={open} anchor={trigger}>
        <div className={styles.menu} role="menu" id={menuId} aria-label="Create a resource"
          onKeyDown={moveMenuFocus} onPointerMove={focusMenuItemUnderPointer}>
          <button type="button" tabIndex={-1} role="menuitem" onClick={() => choose("sandbox")}><span><MachineIcon kind="sandboxes" /></span>Sandbox</button>
          <button type="button" tabIndex={-1} role="menuitem" onClick={() => choose("vps")}><span><MachineIcon kind="vps" /></span>VPS</button>
          {workspace.role === "owner" && <Link href="/app/ci?view=settings" tabIndex={-1} role="menuitem"
            onNavigate={close} onKeyDown={event => {
              if (event.key === " ") { event.preventDefault(); event.currentTarget.click(); }
            }}><span><MachineIcon kind="ci" /></span>Set up CI</Link>}
        </div>
      </MotionPresence>
    </div>
    {resource && query && !query.data ?
      <ResourceDialog title={resource === "sandbox" ? "New sandbox" : "New VPS"} icon={resource === "sandbox" ? Box : Server} onClose={onClose}>
        <p role="status">{query.error ? <>Couldn’t check availability. <button type="button" onClick={query.refresh}>Retry</button></> : "Checking availability…"}</p>
      </ResourceDialog>
      : resource === "sandbox" && boxes?.data ? <SandboxCreateDialog workspaceId={workspace.id} catalog={boxes.data} onClose={onClose} />
      : resource === "vps" && servers?.data ? <VPSCreateDialog workspaceId={workspace.id} pairing={!!servers.data.cliPairingEnabled} regions={servers.data.regions} onClose={onClose} />
      : null}
  </>;
}

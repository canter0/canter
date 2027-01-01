import type { Product } from "./canter-api";
import type { WorkspaceIconName } from "../components/workspace-icon";

export type QuicknavItem = { href: string; label: string; icon?: WorkspaceIconName; wren?: boolean; description?: string; preview?: "recent" | "product" };

const productNav: Record<string, { href: string; icon: WorkspaceIconName }> = {
  wrens: { href: "/app/wrens", icon: "agent" },
  sandboxes: { href: "/app/sandboxes", icon: "sandbox" },
  ci: { href: "/app/ci", icon: "changes" },
};

// The tab may be opened in the background before the destination shell mounts.
export function productTitle(path: string) {
  if (path === "/app/studio") return "Overview";
  if (path === "/app/vps" || path.startsWith("/app/vps/")) return "VPS";
  if (path === "/app/ci") return "CI";
  if (path === "/app/sandboxes") return "Sandboxes";
  if (path === "/app/sandboxes/developers") return "CLI and SDK";
  if (path === "/app/sandboxes/library") return "Saved environments";
  if (path === "/app/sandboxes/super") return "Super Sandboxes";
  if (path.startsWith("/app/sandboxes/super/")) return "Super Sandbox";
  if (path.startsWith("/app/sandboxes/")) return "Sandbox";
}

// Enabled destinations follow catalog order. The catalog itself lives in Settings.
export function quicknavItems(products: Product[] | undefined): QuicknavItem[] {
  const items: QuicknavItem[] = [{ href: "/app", label: "Home", icon: "home", preview: "recent" }];
  for (const product of products ?? []) {
    const nav = productNav[product.id];
    if (!product.enabled || !nav) continue;
    items.push({ href: nav.href, label: product.name, description: product.description, preview: "product", ...(product.id === "wrens" ? { wren: true } : { icon: nav.icon }) });
  }
  return items;
}

export function studioNavItems(products: Product[] | undefined): QuicknavItem[] {
  return [
    { href: "/app/studio", label: "Overview", icon: "overview" },
    ...quicknavItems(products).filter(item => item.preview === "product" && !item.wren),
    { href: "/app/vps", label: "VPS", icon: "serverStack" },
  ];
}

export const quicknavWorkspaceItems: QuicknavItem[] = [
  { href: "/app/system", label: "Apps", icon: "apps" },
  { href: "/app/changes", label: "Activity", icon: "activity" },
  { href: "/app/agents", label: "Agents", icon: "agent" },
  { href: "/app/billing", label: "Usage", icon: "usage" },
];

export const quicknavFooterItems: QuicknavItem[] = [
  { href: "/app/customize", label: "Customize", icon: "customize" },
];

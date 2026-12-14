import { BillingSettings } from "@/components/billing-settings";
import { billingView } from "@/lib/billing";
import { requireAuthenticated } from "@/lib/server-auth";
import { workspaceDisplayName } from "@/lib/workspace-selection";
import { redirect } from "next/navigation";

export default async function BillingPage({ searchParams }: { searchParams: Promise<{ plan?: string; checkout?: string; view?: string; workspace?: string }> }) {
  const params = await searchParams;
  const returned = params.checkout === "complete" || params.checkout === "canceled";
  let returnWorkspace: { id: string; name: string } | undefined;
  // Keep the owner-checked organization when navigating away from a checkout return.
  if (params.workspace) {
    const { workspaces } = await requireAuthenticated();
    const workspace = workspaces.find(item => item.id === params.workspace && item.role === "owner");
    if (!workspace) redirect("/app/billing?checkout=unavailable");
    returnWorkspace = { id: workspace.id, name: workspaceDisplayName(workspace.name) };
  }
  return <BillingSettings
    key={returnWorkspace?.id}
    initialPlan={params.plan === "payg" || params.plan === "pro" ? params.plan : undefined}
    checkoutReturned={returned}
    checkoutUnavailable={params.checkout === "unavailable"}
    returnWorkspace={returnWorkspace}
    section={billingView(params.view, params.plan, params.checkout)}
  />;
}

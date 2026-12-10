import type { Metadata } from "next";
import { CLIActivate } from "@/components/cli-activate";
import { sanitizeCLIFlowParams } from "@/lib/cli-activate-flow";

export const metadata: Metadata = { title: "Authorize the Canter CLI" };

export default async function CLIActivatePage({ searchParams }: { searchParams: Promise<{ flow?: string | string[]; checkout?: string | string[]; request?: string | string[] }> }) {
  const { flow = "", checkout = "", request = "" } = await searchParams;
  const safe = sanitizeCLIFlowParams(flow, checkout, request);
  return <CLIActivate flow={safe.flow} checkout={safe.checkout} request={safe.request} />;
}

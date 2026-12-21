import { ciEstimateFromParams } from "@/lib/infrastructure-pricing";
import { infraEstimate, isInfraWorkload } from "@/lib/pricing-estimate";
import { startPublicAgentDraft } from "@/lib/public-agent-start";

export async function GET(request: Request) {
  const params = new URL(request.url).searchParams;
  const workload = params.get("workload") ?? "";
  if (!isInfraWorkload(workload)) return new Response(null, { status: 400 });
  const perJob = params.has("jobMinutes") || params.has("jobs");
  if (params.getAll("workload").length !== 1 || params.getAll("size").length > 1 ||
      params.getAll("amount").length > 1 || (workload !== "ci" && perJob) ||
      (params.has("amount") && !/^[0-9]+$/.test(params.get("amount")!))) {
    return new Response(null, { status: 400 });
  }
  const size = params.get("size") ?? "";
  const estimate = perJob
    ? ciEstimateFromParams(params)
    : infraEstimate(workload, size, Number(params.get("amount")));
  if (!estimate) return new Response(null, { status: 400 });

  return startPublicAgentDraft(`Help me estimate the cost of ${estimate.description}. Explain what is included and any additional charges before I decide whether to proceed.`);
}

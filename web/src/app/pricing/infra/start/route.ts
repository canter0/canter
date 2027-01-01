import { ciEstimateFromParams } from "@/lib/infrastructure-pricing";
import { infraEstimate, infraEstimateLabel, isInfraWorkload } from "@/lib/pricing-estimate";
import { startPublicAgentDraft } from "@/lib/public-agent-start";

export async function GET(request: Request) {
  const params = new URL(request.url).searchParams;
  const workload = params.get("workload") ?? "";
  if (!isInfraWorkload(workload)) return new Response(null, { status: 400 });
  const perJob = params.has("jobMinutes") || params.has("jobs");
  if (params.getAll("workload").length !== 1 || params.getAll("size").length > 1 ||
      params.getAll("amount").length > 1 || params.getAll("instances").length > 1 ||
      (params.has("instances") && (workload !== "vps" || !/^[0-9]+$/.test(params.get("instances")!))) || (workload !== "ci" && perJob) ||
      (params.has("amount") && !/^[0-9]+$/.test(params.get("amount")!))) {
    return new Response(null, { status: 400 });
  }
  const size = params.get("size") ?? "";
  const estimate = perJob
    ? ciEstimateFromParams(params)
    : infraEstimate(workload, size, Number(params.get("amount")), Number(params.get("instances") ?? 1));
  if (!estimate) return new Response(null, { status: 400 });

  return startPublicAgentDraft(`I estimated ${infraEstimateLabel(estimate.total)} for ${estimate.description}. What does that cover, and what else would I pay for?`);
}

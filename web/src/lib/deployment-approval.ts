export function isStaleDeploymentFailure(failure?: string): boolean {
  return failure === "deployment_approval_stale"
    || failure === "conflict: deployment_approval_stale"
    || !!failure?.startsWith("conflict: deployment_approval_stale: ")
    || failure === "conflict: deployment is not authorized for its exact digest"
    || failure === "conflict: deployment plan no longer matches its immutable digest"
    || failure === "conflict: workspace changed after the initial deployment was drafted"
    || failure === "conflict: deployment document digest differs from durable digest";
}

export function deploymentSource(intent?: string): { repository: string; commit: string } | undefined {
  const match = /^Serve ([A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+) at commit ([a-f0-9]{40})$/.exec(intent ?? "");
  if (!match || match[1].split("/").some(segment => segment === "." || segment === "..")) return undefined;
  return { repository: match[1], commit: match[2] };
}

export function deploymentCompareHref(before?: string, after?: string): string | undefined {
  const previous = deploymentSource(before);
  const next = deploymentSource(after);
  if (!previous || !next || previous.repository.toLowerCase() !== next.repository.toLowerCase() || previous.commit === next.commit) return undefined;
  return `https://github.com/${previous.repository}/compare/${previous.commit}...${next.commit}`;
}

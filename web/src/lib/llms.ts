import {
  entrySandboxSize, monthHours, runnerSizes, sandboxComparison, sandboxHourly, sandboxSizes,
} from "./infrastructure-pricing";

const usd = (amount: number, digits = 2) =>
  new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: digits, maximumFractionDigits: digits }).format(amount);

const range = ({ low, high }: { low: number; high: number }, digits = 2) =>
  low === high ? usd(low, digits) : `${usd(low, digits)}–${usd(high, digits)}`;

export function llmsSummary(origin: string): string {
  const api = `${origin}/api/canter`;
  const size = sandboxSizes[0];
  const units = Math.max(size.cpu, size.ram);
  const entryUnits = Math.max(entrySandboxSize.cpu, entrySandboxSize.ram);
  const unitMonth = {
    low: sandboxHourly(entrySandboxSize).low * monthHours / entryUnits,
    high: sandboxHourly(entrySandboxSize).high * monthHours / entryUnits,
  };
  const comparison = sandboxComparison(size, 500, 1, 100, 10);
  const named = (name: string) => comparison.rows.find(row => row.name === name);
  const canter = named("Canter")!;
  const daytona = named("Daytona")!;
  const e2b = named("E2B")!;

  return `# Canter

Canter is infrastructure you can talk to: Linux sandboxes, VPS app hosting, and managed GitHub Actions CI runners operated by your coding agent with human approval. Agents inspect and draft immutable Changes; Canter applies a change only after human approval or under a human-authored Standing Policy.

## Products

- Sandboxes: cloud computers for files, commands, and tests (${entrySandboxSize.id}, ${sandboxSizes.map(shape => shape.id).join(", ")}), batch Super Sandboxes, and reusable Saved Environments. Compute bills only while a sandbox is awake; it can sleep and wake from a save.
- VPS app hosting: Systems describing a web service, Postgres, and a public HTTPS endpoint, updated through reviewable immutable Changes.
- GitHub Actions CI runners: keep existing workflows and point chosen jobs at a Canter runner label.

## Verified pricing (USD, rates checked December 6, 2026)

- Sandbox compute: ${range(unitMonth)} per unit per ${monthHours} awake hours.
- 2 vCPU / 4 GiB (${units} units) at 500 awake hours: Canter ${range(canter)} vs Daytona ${range(daytona)} and E2B ${range(e2b)} at published list rates.
- CI runners: the first hour of each job is included. Reference paid rates are ${runnerSizes[0].cpu} vCPU / ${runnerSizes[0].ram} GiB at ${usd(runnerSizes[0].perMinute, 3)}/minute and ${runnerSizes[1].cpu} vCPU / ${runnerSizes[1].ram} GiB at ${usd(runnerSizes[1].perMinute, 3)}/minute. Longer jobs require paid execution in CI settings; access is limited.
- Plan fees, credits, storage, transfer, model charges, and taxes are separate.

## Links

- Docs: ${origin}/docs
- Infrastructure pricing: ${origin}/pricing/infra
- Sandbox cost: ${origin}/sandboxes/cost
- Compare E2B: ${origin}/compare/e2b
- Compare Daytona: ${origin}/compare/daytona
- Compare GitHub Actions runners: ${origin}/compare/github-actions-runners
- Machine contract: ${origin}/.well-known/canter
- Streamable HTTP MCP: ${api}/mcp
- CLI: https://github.com/canter0/canter-cli
- Go SDK: https://github.com/canter0/canter-sdk-go
- Full agent connection, authority, and deployment protocol: ${origin}/llms-full.txt
`;
}

export function agentProtocol(origin: string): string {
  const api = `${origin}/api/canter`;
  return `## Discover

- Machine contract: ${origin}/.well-known/canter
- Streamable HTTP MCP: ${api}/mcp
- Human sign in: ${origin}/sign-in
- Public CLI: https://github.com/canter0/canter-cli (installer: https://canter.dev/install)
- Public Go SDK: https://github.com/canter0/canter-sdk-go (installer: https://canter.dev/install/sdk; run inside a Go module)

## Connect a new installation

1. POST JSON to ${api}/v1/device/authorizations with:
   {"name":"<installation name>","harness":"<agent harness>","authority":{"inspect":true,"draft":true,"applyMode":"human-approval-required"}}
   name is required and at most 120 characters; harness is required and at most 60. Neither accepts control characters.
2. The returned deviceCode is a sensitive, single-use credential. Never place it in a URL, log, chat, or human-facing approval message. Give only userCode and verificationUri to the human. Do not exchange until they authorize it.
3. POST {"deviceCode":"<deviceCode>","clientInstance":"<conversation or process id>"} to ${api}/v1/device/token. clientInstance is required, 1-200 characters, has no control characters, and need only distinguish this conversation/process rather than be globally unique.
   HTTP 428 means pending (wait at least intervalSeconds); 403 means denied; 410 means expired; 409 means the single-use credential was already exchanged. A pending request expires after ten minutes. To abandon it, stop polling and let it expire; the signed-in human may deny it.
4. Use the short-lived accessToken as Authorization: Bearer <token>.
5. Call ${api}/v1/agent/bootstrap immediately. It returns the workspace, Systems, complete durable Change index with execution IDs and phases, pending proposals, installation authority, and session identity.
6. Treat the refreshToken as a credential. Persist it only when the user explicitly selects a secure local destination. For a future conversation, POST JSON {"refreshToken":"<current refresh token>","clientInstance":"<new conversation or process id>"} to ${api}/v1/agent/token/refresh. Do not add an Authorization header: the refreshToken field is the credential. A successful response rotates the refresh token and returns a new short-lived accessToken; replace the old refresh token atomically, then call bootstrap with the new access token.

## Authority boundary

Agents may inspect and draft immutable proposals. Agents cannot create or widen standing policies and cannot reinterpret a conversational "yes" as permission.

For every drafted Change, first call canter_apply_change_under_policy with workspaceId, system, changeId, and the exact digest returned by Canter. Canter evaluates the server-generated operations and impact against active human-authored envelopes bound to exact agent installation IDs, System/workspace revisions, services, availability, data impact, reversibility, per-service replica ranges, temporary-scale duration, additional monthly cost, operation count, and expiry. A match produces a durable policy decision, policy-bound authorization, and execution ID. A miss returns human-approval-required and performs no authorization or apply. Use canter_inspect_change or canter_inspect_change_execution to follow that stable execution from any later conversation.

## Application replica Changes

Use canter_draft_change with the typed spec.scale variant to adjust a process-isolated public HTTP service. Supply the exact service name, target replicas, and optionally forSeconds between 60 and 86400. Canter derives the current count, binds from/to replicas and the exact restore time into the Change digest, validates the target against the single existing host's memory, and never exposes or silently provisions provider machines. The node starts distinct processes, admits only healthy replicas to round-robin traffic, and compensates to the prior count on failure. For temporary scaling, the desired-state lease restores the prior count after expiry even if the agent is offline. Inspect the System applicationCapacity field for declared baseline, desired, ready, and maximum replicas. Multi-host placement and automatic host provisioning are not part of this primitive.

Standing policies that allow replica Changes must include an exact scaleLimits range for the service and must separately bind permanent scaling or a maximum temporary duration. An operation-kind-only policy is insufficient.

If policy evaluation requires human approval, the authenticated agent may call canter_request_change_approval with the same workspaceId, system, changeId, and exact digest. The tool returns a sensitive, ten-minute, single-use reviewUrl bound to that immutable digest. Show that URL only to the human. It grants no authority by itself: the human must already be signed in (or sign in), review the focused assessment, and click the exact approve-and-apply action. A consumed, expired, superseded, or replayed URL cannot authorize anything. The proposing agent never receives the human session.

The ordinary dashboard remains available for detailed review. Browser WebMCP tools are read/review only and cannot borrow the human cookie to bypass this boundary.

## Update an existing System

Use canter_upload_artifact to stage the application bundle. Pass its returned artifactSha256 as spec.release.artifactSha256 to canter_draft_change. The command must point to an executable in the bundle and the public port must match the existing System. Review and authorize the exact Change using the ordinary approval or policy workflow.

## First deployment

Use only the advertised provider-neutral host classes: c1, c2, or c3. c1 is the default and smallest class. Do not invent provider or tenancy labels such as shared. The initial-deployment MCP surface available to an agent consists of canter_upload_artifact, canter_draft_initial_deployment, canter_list_initial_deployments, canter_inspect_initial_deployment, and canter_inspect_initial_deployment_execution. Agents cannot authorize or apply first deployments.

After an agent uploads and drafts, direct the signed-in human to the exact review in Canter. The review action first records authorization of the immutable digest and then starts the unchanged proposal as a separate server-owned execution. The default interface presents both ledger transitions as “Approve + start deployment”; if authorization succeeds but enqueueing is interrupted, it presents “Start approved deployment.” A retry always reuses the same authorized digest.

An unsupported contract is rejected before registration or provisioning with a stable error code, retryable=false, and supportedHostClasses. Correct the proposal instead of retrying it. For a legacy proposal that already failed on an unsupported class, preserve that immutable failure as history and draft a corrected proposal using the same System name and staged artifact; Canter permits this only when the prior operation ledger proves no runtime mutation occurred. Provider-sensitive failures remain redacted and require the focused recovery path shown by Canter.

Canter never gives tenant agents or hosts raw compute-provider credentials, m1 credentials, or generic storage access.
`;
}

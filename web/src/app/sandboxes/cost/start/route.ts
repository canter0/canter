import { startPublicAgentDraft } from "@/lib/public-agent-start";

export function GET() {
  return startPublicAgentDraft("Help me run one existing test from a repository I own in a Canter sandbox (2 vCPUs · 4 GiB). Ask for the repo, Git revision, and test command. Show the proposed size, estimated compute cost, and setup before I approve. After the run, give me the exit code, elapsed time, and the way to stop the sandbox.");
}

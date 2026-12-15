import { WorkspaceIcon } from "./workspace-icon";

// Only use marks bundled with Canter. Harness names come from the agent itself.
const marks = new Map([
  ["codex", "/agent-logos/codex.svg"],
  ["claude-code", "/agent-logos/claudecode.svg"],
  ["claude code", "/agent-logos/claudecode.svg"],
  ["claudecode", "/agent-logos/claudecode.svg"],
  ["cursor", "/agent-logos/cursor.svg"],
  ["opencode", "/agent-logos/opencode.svg"],
  ["antigravity", "/agent-logos/antigravity.svg"],
  ["devin", "/agent-logos/devin.svg"],
  ["pi", "/agent-logos/pi.svg"],
]);

export function AgentMark({ canter, harness, size }: { canter?: boolean; harness?: string; size: number }) {
  const src = canter ? "/canter-mark.svg" : marks.get(harness?.toLowerCase() ?? "");
  return src
    ? <span aria-hidden style={{ display: "block", width: size, height: size, background: "currentColor", mask: `url(${src}) center / contain no-repeat` }} />
    : <WorkspaceIcon name="agent" width={size} height={size} aria-hidden />;
}

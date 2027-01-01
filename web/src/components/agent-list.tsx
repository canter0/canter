import Image from "next/image";
import styles from "./agent-list.module.css";

// Brand marks from Lobe Icons; the MIT license is bundled with the assets.
const agents = [
  { name: "Claude Code", logo: "claudecode" },
  { name: "Codex", logo: "codex" },
  { name: "Cursor", logo: "cursor" },
  { name: "OpenCode", logo: "opencode" },
  { name: "Antigravity", logo: "antigravity" },
  { name: "Devin", logo: "devin" },
  { name: "Pi", logo: "pi" },
];

export function AgentList() {
  return (
    <ul className={styles.group} aria-label="Compatible coding agents">
      {agents.map(agent => (
        <li key={agent.logo}>
          <Image src={`/agent-logos/${agent.logo}.svg`} width={22} height={22} alt="" loading="eager" unoptimized />
          <span>{agent.name}</span>
        </li>
      ))}
    </ul>
  );
}

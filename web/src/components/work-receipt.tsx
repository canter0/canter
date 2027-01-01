import Image from "next/image";
import { useId } from "react";
import styles from "./work-receipt.module.css";

const tickets = {
  computers: ["fix/cart", "npm test", "Sandbox", "12 passed"],
  "super-sandboxes": ["Cart tests", "Node 20, 22, 24", "Parallel tests", "3 workers"],
  "saved-environments": ["dev-box", "project-dev", "Environment", "Saved"],
  ci: ["CI / test", "48 min", "Runner time", "Included"],
  "ci-workspace": ["CI / build", "main", "GitHub Actions", "Passed"],
  vps: ["team-board", "Release v12", "HTTPS", "Live"],
  apps: ["team-board", "web + Postgres", "Release v12", "Healthy"],
};

// The drawing is fixed. Only the paper moves, behind the edge of the slot.
// Keep the type in SVG so the labels stay crisp at every device pixel ratio.
const edge = "M0 253V22Q0 4 8 -3L14 4L22 -3L30 4L38 -3L46 4L54 -3L62 4L70 -3L78 4L86 -3L94 4L102 -3L110 4L118 -3L126 4L134 -3L142 4L150 -3L158 4L166 -3L174 4L182 -3L190 4L198 -3L206 4L214 -3L222 4L230 -3L238 4Q244 0 244 22V253Z";

export function WorkReceipt({ product }: { product: keyof typeof tickets }) {
  const uid = useId();
  const [title, run, kind, result] = tickets[product];
  return <div className={styles.printer} role="img" aria-label={`Example · ${title}, ${run}, ${kind}, ${result}`}>
    <Image src="/landing/printer.svg" alt="" width={720} height={605} unoptimized draggable={false} priority />
    <svg viewBox="0 0 720 605" aria-hidden="true" fill="none">
      <defs>
        <clipPath id={uid + "slot"}><rect x="-2" y="-12" width="251" height="265" /></clipPath>
        <linearGradient id={uid + "paper"}>
          <stop stopColor="#fffef3" /><stop offset="1" stopColor="#e1e4d8" />
        </linearGradient>
      </defs>
      <g transform="matrix(.8660254 .5 0 1 273.56 28)" clipPath={`url(#${uid}slot)`}>
        <g key={product} className={styles.ticket}>
          <path d={edge} transform="translate(2 -3)" fill="#adb4ab" stroke="#eff0e7" strokeWidth="1.2" />
          <path d={edge} fill={`url(#${uid}paper)`} />
          <image href="/canter-mark.svg" x="19" y="19" width="32" height="27" />
          <text x="65" y="41" fontSize="15" fill="#142519">CANTER</text>
          <text x="164" y="40" fontSize="12" fill="#596659"># 012</text>
          <path d="M21 62H223M21 177H223" stroke="#536152" strokeWidth="1.3" strokeDasharray="4 4" />
          <text x="20" y="97" fontSize="23" fill="#18261d">{title}</text>
          <text x="20" y="124" fontSize="17" fill="#32453c">{run}</text>
          <text x="20" y="150" fontSize="14" fill="#536453">{kind}</text>
          <rect x="19" y="193" width="205" height="34" rx="2" fill="#c0edaa" />
          <path d="M32 209l5 5 10-11" stroke="#153f25" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
          <text x="59" y="216" fontSize="18" fill="#173722">{result}</text>
          <rect y="244" width="244" height="9" fill="#b6c3b3" />
        </g>
      </g>
    </svg>
  </div>;
}

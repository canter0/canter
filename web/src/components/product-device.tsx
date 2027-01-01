import Image from "next/image";
import { useId } from "react";
import type { PublicProductId } from "@/lib/public-products";
import { WorkReceipt } from "./work-receipt";
import styles from "./product-device.module.css";

const units = {
  vps: { title: "A three-layer virtual server", labels: ["STORAGE", "COMPUTE", "NETWORK"], gap: 69 },
  apps: { title: "A web service connected to its database and endpoint", labels: ["POSTGRES", "WEB", "HTTPS"], gap: 97 },
  "saved-environments": { title: "Three saved environments", labels: ["SAVE 01", "SAVE 02", "PROJECT-DEV"], gap: 78 },
  "super-sandboxes": { title: "Three parallel sandbox workers", labels: ["NODE 20", "NODE 22", "NODE 24"], gap: 76 },
  "ci-workspace": { title: "The individual jobs in a CI run", labels: ["LINT", "BUILD", "TEST"], gap: 78 },
};

// Each drawing uses the same 30° projection and port locations. Define the
// hardware once per figure, then arrange the instances in execution order.
export function ProductDevice({ product }: { product: PublicProductId }) {
  const id = useId();
  if (product === "computers") return <Image className={styles.device} src="/landing/computer.svg" width={724} height={555}
    alt="An exploded view of a Canter computer" unoptimized priority />;
  if (product === "ci") return <WorkReceipt product="ci" />;
  const { title, labels, gap } = units[product];
  const parallel = product === "super-sandboxes";
  const saved = product === "saved-environments";
  const jobs = product === "ci-workspace";
  const paint = (name: string) => `url(#${id}${name})`;
  return <svg role="img" aria-label={title} className={styles.device} viewBox="0 0 720 564" fill="none" strokeLinecap="round" strokeLinejoin="round">
    <defs>
      <linearGradient id={id + "case"} x2="1" y2=".38">
        <stop stopColor="#40544c"/><stop offset=".48" stopColor="#22302a"/><stop offset="1" stopColor="#15201c"/>
      </linearGradient>
      <linearGradient id={id + "face"} x2="1" y2="0">
        <stop stopColor="#1b2923"/><stop offset="1" stopColor="#101915"/>
      </linearGradient>
      <pattern id={id + "vents"} width="6" height="22" patternUnits="userSpaceOnUse">
        <rect width="3" height="22" rx="1.5" fill="#080f0b" stroke="#6b8076" strokeWidth=".55"/>
      </pattern>
      <pattern id={id + "fins"} width="46" height="9" patternUnits="userSpaceOnUse">
        <rect y="1" width="44" height="4" rx="2" fill="#101712" stroke="#748779" strokeWidth=".85"/>
      </pattern>
      <mask id={id + "horse"} style={{ maskType: "alpha" }}><image x="99" y="44" width="112" height="93" href="/canter-mark.svg"/></mask>
      <g id={id + "unit"} stroke="#91a397" strokeWidth="1.1">
        <g transform="matrix(.866 .5 0 1 -159.34 92)">
          <path d="M0 -5 10 0H306L316 -5V37L306 42H10L0 37Z" fill={paint("face")}/>
          <path d="M10 0V42M306 0V42" />
          <rect x="25" y="11" width="34" height="20" rx="4" fill="#0c130f"/>
          <rect x="31" y="18" width="22" height="6" rx="1" fill="#6b8372"/>
          <rect x="169" y="10" width="76" height="22" fill={paint("vents")} stroke="none" />
          <rect x="263" y="18.5" width="25" height="5" rx="2" fill="#c2f5b0" stroke="none" />
          <circle cx="295" cy="21" r="2.5" fill="#a6bcac" stroke="none" />
        </g>
        <g transform="matrix(-.866 .5 0 1 273.66 158)">
          <path d="M0 -6V36L10 42H174L184 37V-5Z" fill="#16221c"/>
          <rect x="20" y="11" width="144" height="21" fill={paint("vents")} stroke="none" />
        </g>
        <g transform="matrix(.866 .5 -.866 .5 0 0)">
          <path d="M10 0H306L316 10V174L306 184H10L0 174V10Z" fill={paint("case")} stroke="#c3cfc5"/>
          <path d="M34 14H237L256 33H303V152H257L239 170H34L14 151V33Z" stroke="#7b9083" />
          <rect x="27" y="46" width="6" height="92" rx="3" fill="#0d1410" />
          <rect x="28" y="48" width="4" height="66" rx="2" fill="#c2f5b0" stroke="none"/>
          <rect x="244" y="42" width="46" height="108" fill={paint("fins")} stroke="none"/>
          {[[16,16],[300,16],[16,168],[300,168]].map(([x,y]) => <g key={x + "-" + y}>
            <circle cx={x} cy={y} r="4.5" fill="#101915"/><path d={`M${x-2} ${y+2}l4 -4`}/>
          </g>)}
          {saved ? <g stroke="none">
            <rect x="60" y="28" width="154" height="125" rx="6" fill="#e5e9d9"/>
            <path d="M60 62H214M60 89H214M60 116H214" stroke="#899382" strokeDasharray="4 3"/>
            <text x="73" y="51" fill="#15211b" fontSize="16">project-dev</text>
            <text x="73" y="81" fill="#34483a" fontSize="12">node_modules</text>
            <text x="73" y="108" fill="#34483a" fontSize="12">.git / src</text>
            <path d="M73 133l6 6 10-11" stroke="#234226" strokeWidth="3"/>
          </g> : jobs ? <g stroke="#c2f5b0" strokeWidth="5">
            <path d="M57 93H227" strokeWidth="2"/>
            {[80,144,208].map(x => <g key={x} transform={`translate(${x} 93)`}>
              <circle r="23" fill="#142c1a"/><path d="M-10 0l7 7L10 -7"/>
            </g>)}
          </g> : <rect x="99" y="44" width="112" height="93" mask={paint("horse")} fill="#d4ffbf" stroke="none"/>}
        </g>
      </g>
    </defs>
    <g stroke="#45554c" strokeWidth="1.1">
      {[0, 6, 12].map(n => <path key={n} transform={`translate(0 ${n})`} d="M20 255l94 54h72l160 92h180l114 66h66"/>)}
    </g>
    {labels.map((label, i) => {
      const shift = (2 - i) * gap;
      const position = parallel ? ["translate(324 48)", "translate(128 194)", "translate(409 287)"][i] + " scale(.69)" :
        `translate(${saved ? 345 - 32 * i : 304} ${(272 - gap) + shift - 137})`;
      return <g key={label} transform={position}>
        <g className={styles.unit} style={{ animationDelay: i * 85 + "ms" }}>
          <use href={"#" + id + "unit"}/>
          <text x="72" y="25" fontSize="13" fill="#d0dfd3" transform="matrix(.866 .5 0 1 -159.34 92)">{label}</text>
        </g>
      </g>;
    })}
  </svg>;
}

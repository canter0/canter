import { getImageProps } from "next/image";
import { memo, useId } from "react";
import { Bookmark, Box, GitBranch, Server } from "./ui-icons";
import { createIso, fit } from "./isometric";
import styles from "./machine-art.module.css";

type Kind = "vps" | "sandboxes" | "ci";
type Drawing = Kind | "laptop";
type Machine = { kind: Drawing; level?: number; active?: boolean };

function box(x: number, y: number, z: number, w: number, d: number, h: number, r = 0) {
  return { x, y, z, w, d, h, r };
}

function frame(...boxes: ReturnType<typeof box>[]) {
  const size = fit(boxes, { width: 260, pad: 5 });
  return { ...createIso(size), viewBox: `0 0 ${size.width} ${size.height}` };
}

const projection = {
  vps: frame(box(0, 0, 0, 134, 91, 51)),
  sandboxes: frame(box(0, 0, 0, 92, 66, 85), box(0, 77, 0, 88, 30, 5), box(94, 79, 0, 12, 19, 5)),
  ci: frame(box(0, 0, 0, 128, 92, 4), box(10, 5, 4, 69, 15, 20)),
  laptop: frame(box(0, 0, 0, 104, 74, 5), box(0, 0, 5, 104, 4, 67)),
};

function repeat(n: number, line: (i: number) => string) {
  return Array.from({ length: n }, (_, i) => line(i)).join("");
}

function Part({ camera, bounds }: { camera: ReturnType<typeof frame>; bounds: ReturnType<typeof box> }) {
  const faces = camera.slab(bounds);
  return <>
    <path fill="var(--left)" stroke="none" d={faces.left} />
    <path fill="var(--right)" stroke="none" d={faces.right} />
    <path d={faces.edges} />
    <path fill="var(--top)" d={faces.top} />
  </>;
}

// The illuminated bank follows the memory selection. The separate round
// power light only comes on when Studio reports a running machine.
function Rack({ level }: { level: number }) {
  const camera = projection.vps;
  return <>{[0, 27].map(z =>
    <g key={z} className={z ? styles.upper : styles.lower}>
      <Part camera={camera} bounds={box(3, 3, z, 128, 85, 4, 2)} />
      <Part camera={camera} bounds={box(0, 0, z + 4, 134, 91, 20, 3)} />
      {!z && <g transform={camera.onPlane("top", [0, 0, 24])}>
        <path className={styles.vents} d="M7 50V84H127V51M13 80h69m8 0h21" />
      </g>}
      <g transform={camera.onPlane("right", [134, 91, z + 24])}>
        <path className={styles.etch} d="M4 4H88M4 16H88" />
        <path d={repeat(10, i => `M${10 + 3.5*i} 7v6`)} />
        <rect x="50" y="8" width="20" height="4" rx="1" />
        <circle cx="80" cy="10" r="1.3" />
      </g>
      <g transform={camera.onPlane("left", [0, 91, z + 24])}>
        {Array.from({ length: 6 }, (_, i) => <g key={i} transform={`translate(${5 + i*17} 3.5)`}>
          <rect width="14.5" height="13" rx="1.5" className={i < level && z ? styles.insert : styles.tray} />
          <path d="M3 9.5h8.5" />
          <path d="M3 4.5h3" className={i < level && z ? styles.live : styles.etch} />
        </g>)}
        <path className={styles.scan} pathLength="1" d={repeat(6, i => `M${8 + i*17} 8h3`)} />
        <path d="M109 3V17" className={styles.etch} />
        <circle cx="121" cy="10" r="4" className={styles.light} />
      </g>
      {!!z && <g transform={camera.onPlane("top", [0, 0, z + 24])}>
        <rect x="6" y="6" width="122" height="66" rx="3" className={styles.etch} />
        <path d="M2 79H132M15 85h14m76 0h14" />
        {[31, 79].map(cx => <g key={cx} transform={`translate(${cx} 38)`}>
          <circle r="18" />
          <circle r="13" className={styles.etch} />
          <g className={styles.rotor}>
            {[0,90,180,270].map(angle =>
              <path key={angle} transform={`rotate(${angle})`} d="M-4-6Q-11-13-4-15Q3-16 3-6Z" />)}
          </g>
          <circle r="7" />
          <path className={styles.etch} d="M-13-13-5-5M5 5l8 8M-13 13-5 5M5-5l8-8" />
        </g>)}
        <path d={repeat(6, i => `M106 ${23 + 6*i}h14`)} />
      </g>}
    </g>
  )}</>;
}

function Keyboard({ x, y, z, laptop = false }: { x: number; y: number; z: number; laptop?: boolean }) {
  const camera = laptop ? projection.laptop : projection.sandboxes;
  return <g transform={camera.onPlane("top", [x, y, z])}>
    <rect width="80" height="21" rx="2" />
    <path className={styles.etch} d={'M0 5H80M0 10H80M0 15H80' +
      repeat(11, i => `M${7 + 6.6*i} 0v15`) + 'M12 15v6M22 15v6M57 15v6M69 15v6'} />
    <path className={styles.live} d="M73 12.5h4" />
    {!laptop && <g className={styles.keys}>
      <rect x="20.2" y="5" width="6.6" height="5" />
      <rect x="46.6" y="0" width="6.6" height="5" />
      <rect x="33.4" y="10" width="6.6" height="5" />
      <rect x="69" y="15" width="11" height="6" rx="1" />
    </g>}
  </g>;
}

// The same Water Lilies detail appears in the workspace switcher.
const { props: wallpaper } = getImageProps({
  src: "/landing/monet-water-lilies.webp", alt: "", width: 105, height: 64,
});

function Display() {
  const clip = useId();
  return <>
    <clipPath id={clip}><rect width="69" height="45" rx="4" /></clipPath>
    <rect width="69" height="45" rx="4" fill="#71919b" />
    <image href={wallpaper.src} width="69" height="45" clipPath={`url(#${clip})`} preserveAspectRatio="xMidYMid slice" />
    <g className={styles.command}>
      <rect x="11" y="8" width="47" height="29" rx="3" fill="#1e2735" fillOpacity=".91" stroke="none" />
      <path d="m20 16 6 5-6 5m10 0h8" stroke="white" className={styles.prompt} />
      <path className={styles.output} pathLength="1" d="M29 17h8m4 0h7M20 24h12m4 0h5M20 30h17" />
      <path className={styles.check} pathLength="1" d="m43 28 3 3 6-7" />
    </g>
  </>;
}

function Workstation({ level }: { level: number }) {
  const camera = projection.sandboxes;
  return <>
    <Part camera={camera} bounds={box(6, 4, 0, 80, 55, 6, 3)} />
    <Part camera={camera} bounds={box(0, 0, 6, 92, 62, 79, 5)} />
    <g transform={camera.onPlane("top", [0, 0, 85])}>
      <path d={repeat(8, i => `M${9 + i*3.5} 10v17`)} />
      <rect x="45" y="11" width="33" height="9" rx="3" className={styles.etch} />
    </g>
    <g transform={camera.onPlane("right", [92, 62, 85])}>
      <path d={repeat(8, i => `M${26 + i*3.6} 9v14`)} />
      <path className={styles.etch} d="M8 0V79M8 71H58" />
      <path d="M36 63H51" />
    </g>
    <Part camera={camera} bounds={box(1, 62, 7, 90, 4, 77, 2)} />
    <g transform={camera.onPlane("left", [1, 66, 84])}>
      <rect x="7" y="6" width="76" height="51" rx="6" fill="var(--right)" />
      <g transform="translate(10.5 9)">
        <Display />
        <rect width="69" height="45" rx="4" fill="#232932" stroke="none" opacity={level ? 0 : 1} className={styles.screen} />
      </g>
      <path d="M48 66H80" />
      <circle cx="36" cy="66" r="2" className={styles.light} />
      <path d={repeat(Math.min(6,level), i => `M${10+i*3.4} 65v3`)} className={styles.live} />
    </g>
    <g className={styles.keyboard}>
      <Part camera={camera} bounds={box(0, 77, 0, 88, 30, 5, 2)} />
      <Keyboard x={4} y={81} z={5} />
    </g>
    <g className={styles.mouse}>
      <Part camera={camera} bounds={box(94, 79, 0, 12, 19, 5, 4)} />
      <path transform={camera.onPlane("top", [94, 79, 5])} d="M1 7h10M6 1v6" />
    </g>
  </>;
}

function Pipeline({ level }: { level: number }) {
  const camera = projection.ci;
  return <>
    <Part camera={camera} bounds={box(0, 0, 0, 128, 92, 4, 3)} />
    <g transform={camera.onPlane("top", [0, 0, 4])}>
      <path className={styles.etch} d={repeat(4, i =>
        `M${41+4*i} 21v${14-i*2}l${14-i*2} ${14-i*2}h15M${81+3*i} 32v12m-32 ${22+i*3}h29`)} />
      <path d="M42 58H64L79 43V27H109M64 58H91" className={styles.route} />
      <path d="M50 58H64L79 43V27H109" pathLength="1" className={styles.trace} />
      <path d="M50 58H64L71 65H95" pathLength="1" className={styles.trace} />
      <path d={repeat(16, i => `M${41 + i*3.8} 86v6`)} />
      {[[5,5],[123,5],[5,87],[123,87]].map(([cx,cy]) =>
        <circle key={cx+'-'+cy} cx={cx} cy={cy} r="1.5" />)}
    </g>
    {[0, 10].map(y => <g key={y}>
      <Part camera={camera} bounds={box(10, 5+y, 4, 69, 5, 20, 1)} />
      <g transform={camera.onPlane("left", [10, 10+y, 24])}>
        {Array.from({ length: 5 },(_,i) => <rect key={i} className={level > 3 && i < 4 ? styles.insert : undefined} x={5+i*12.2} y="4" width="10" height="11" rx=".8" />)}
      </g>
    </g>)}
    {[[95, 9], [16, 39], [83, 53]].map(([x, y], i) => {
      const side = i === 1 ? 38 : 24;
      return <g key={x}>
        <Part camera={camera} bounds={box(x-2, y-2, 4, side+4, side+4, 3, 1)} />
        <g transform={camera.onPlane("top", [x, y, 7])} className={styles.socket}>
          <rect x="2" y="2" width={side-4} height={side-4} rx="2" />
          <path d={repeat(i === 1 ? 7 : 4, j => `M${5 + j*4.5} ${side - 8}v5`)} />
        </g>
        <g className={i === 1 ? styles.chip : styles.runner}>
          <Part camera={camera} bounds={box(x, y, 7, side, side, 7, 2)} />
          <g transform={camera.onPlane("top", [x, y, 14])}>
            <rect x="4" y="4" width={side-8} height={side-8} rx="1" className={styles.etch} />
            {i === 1 ? <g className={styles.live}>
              <path d="M12 13V25M12 23Q27 23 27 13" />
              <circle cx="12" cy="10" r="3" />
              <circle cx="27" cy="10" r="3" />
              <circle cx="12" cy="28" r="3" />
            </g> : <path className={styles.check} pathLength="1" d="m7 12 4 4 6-8" />}
          </g>
        </g>
      </g>;
    })}
    <Part camera={camera} bounds={box(113, 40, 4, 12, 34, 11, 1)} />
    <path transform={camera.onPlane("top", [113, 40, 15])} d={repeat(6,i=>`M3 ${4+i*5}h6`)} />
  </>;
}

function Laptop() {
  const camera = projection.laptop;
  return <>
    <Part camera={camera} bounds={box(0, 0, 0, 104, 74, 5, 3)} />
    <Keyboard x={12} y={13} z={5} laptop />
    <rect transform={camera.onPlane("top", [34, 43, 5])} width="36" height="22" rx="2" />
    <Part camera={camera} bounds={box(0, 0, 5, 104, 4, 67, 2)} />
    <g transform={camera.onPlane("left", [0, 4, 72])}>
      {/* The lid faces the server. Its contents must still read left to right. */}
      <g transform="translate(98 5) scale(-1.33 1.25)"><Display /></g>
    </g>
  </>;
}

export const MachineArt = memo(function MachineArt({ kind, level = 3, active }: Machine) {
  return <svg aria-hidden="true" className={styles.art} data-device={kind}
    data-active={active || undefined} viewBox={projection[kind].viewBox} fill="none">
    {kind === "vps" && <Rack level={level} />}
    {kind === "sandboxes" && <Workstation level={level} />}
    {kind === "ci" && <Pipeline level={level} />}
    {kind === "laptop" && <Laptop />}
  </svg>;
});

// At menu scale use the exact silhouette from navigation.
export function MachineIcon({ kind }: { kind: Kind }) {
  const Icon = { vps: Server, sandboxes: Box, ci: GitBranch }[kind];
  return <span className={styles.icon} data-device={kind}><Icon size={18} /></span>;
}

export function MachineScene({ kind, variant }: { kind: Kind; variant?: "computer" | "batch" | "save" }) {
  return <div className={styles.scene} aria-hidden="true" data-kind={kind} data-variant={variant}>
    {variant === "batch" && <>
      <span className={styles.worker}><MachineArt kind={kind} /></span>
      <span className={styles.worker}><MachineArt kind={kind} /></span>
    </>}
    <MachineArt kind={kind} />
    {variant === "save" && <span className={styles.bookmark}><Bookmark size={21} /></span>}
  </div>;
}

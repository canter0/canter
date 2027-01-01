/* Projection adapted from Smintfy's isometric technical drawing kernel.
 * https://github.com/Smintfy/skills/tree/main/skills/isometric-technical-drawing
 *
 * MIT License
 *
 * Copyright (c) 2026 Smintfy
 *
 * Permission is hereby granted, free of charge, to any person obtaining a copy
 * of this software and associated documentation files (the "Software"), to deal
 * in the Software without restriction, including without limitation the rights
 * to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
 * copies of the Software, and to permit persons to whom the Software is
 * furnished to do so, subject to the following conditions:
 *
 * The above copyright notice and this permission notice shall be included in all
 * copies or substantial portions of the Software.
 *
 * THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
 * IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
 * FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
 * AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
 * LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
 * OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
 * SOFTWARE.
 */

type Point = readonly [number, number];
type World = readonly [number, number, number];
type Box = { x: number; y: number; z: number; w: number; d: number; h: number; r?: number };

const COS30 = Math.cos(Math.PI / 6);

/** The 8 corners of a box. */
const cornersOf = ({ x, y, z, w, d, h }: Box) =>
  [0, w].flatMap((dx) => [0, d].flatMap((dy) => [0, h].map((dz) => [x + dx, y + dy, z + dz])));

/**
 * The outline of a rounded rectangle on the ground plane. It starts at the point furthest left on
 * screen and runs through the front corner, so `points[0..split]` is the half that faces the viewer
 * and `points[mid]` is the front corner itself.
 */
function rrect(x: number, y: number, w: number, d: number, r = 0, n = 3) {
  const arcs = [
    [x + r, y + d - r, 135, 90],
    [x + w - r, y + d - r, 90, 0],
    [x + w - r, y + r, 0, -45],
    [x + w - r, y + r, -45, -90],
    [x + r, y + r, -90, -180],
    [x + r, y + d - r, -180, -225],
  ];
  const points: Point[] = [];
  let mid = 0;
  let split = 0;
  arcs.forEach(([cx, cy, from, to], arc) => {
    let steps = r ? Math.max(2, Math.round((n * Math.abs(to - from)) / 90)) : 1;
    // The front corner needs a point of its own, where the left and right faces meet.
    if (arc === 1 && steps % 2) steps += 1;
    // The third and fourth arcs share a centre, so the fourth skips the point they share.
    for (let step = arc === 3 ? 1 : 0; step <= steps; step++) {
      const angle = ((from + ((to - from) * step) / steps) * Math.PI) / 180;
      points.push([cx + r * Math.cos(angle), cy + r * Math.sin(angle)]);
      if (arc === 1 && step === steps / 2) mid = points.length - 1;
    }
    if (arc === 2) split = points.length - 1;
  });
  return { points, mid, split };
}

/**
 * The scale and origin that fit `boxes` into a drawing `width` px wide with `pad` px around it, so
 * strokes stay at their true width with no scaled group. Pass every box at every place it can
 * reach, so moving parts stay inside the frame.
 */
export function fit(boxes: Box[], { width, pad = 0 }: { width: number; pad?: number }) {
  const unit = createIso();
  const points = boxes.flatMap((box) => cornersOf(box).map(([x, y, z]) => unit.iso(x, y, z)));
  const xs = points.map(([px]) => px);
  const ys = points.map(([, py]) => py);
  const [minX, maxX, minY, maxY] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
  const scale = (width - 2 * pad) / (maxX - minX);
  return {
    scale,
    origin: [pad - minX * scale, pad - minY * scale],
    width,
    height: Math.ceil((maxY - minY) * scale + 2 * pad),
  };
}

export function createIso({ scale = 1, origin = [0, 0], precision = 2 } = {}) {
  const [ox, oy] = origin;
  const factor = 10 ** precision;
  const round = (value: number) => Math.round(value * factor) / factor;

  const iso = (x: number, y: number, z = 0): Point => [ox + (x - y) * COS30 * scale, oy + ((x + y) / 2 - z) * scale];

  const pathOf = (points: Point[], close = true) =>
    'M' + points.map(([px, py]) => `${round(px)} ${round(py)}`).join('L') + (close ? 'Z' : '');

  /** A line between two screen points. */
  const seg = (a: Point, b: Point) => `M${round(a[0])} ${round(a[1])}L${round(b[0])} ${round(b[1])}`;

  /**
   * A solid box, rounded or not. `frontEdge: false` leaves out the upright line at the front
   * corner, for shapes with no corner there.
   */
  function slab({ x, y, z, w, d, h, r = 0 }: Box, { frontEdge = true } = {}) {
    const { points, mid, split } = rrect(x, y, w, d, r);
    const front = points.slice(0, split + 1);
    const low = front.map(([px, py]) => iso(px, py, z));
    const high = front.map(([px, py]) => iso(px, py, z + h));
    const uprights = frontEdge ? [0, mid, split] : [0, split];
    return {
      left: pathOf([...low.slice(0, mid + 1), ...high.slice(0, mid + 1).reverse()]),
      right: pathOf([...low.slice(mid), ...high.slice(mid).reverse()]),
      edges: pathOf(low, false) + uprights.map((i) => seg(low[i], high[i])).join(''),
      top: pathOf(points.map(([px, py]) => iso(px, py, z + h))),
    };
  }

  function onPlane(plane: "top" | "left" | "right", [x, y, z]: World) {
    const o = iso(x, y, z);
    const [along, down] = {
      top: [iso(x + 1, y, z), iso(x, y + 1, z)],
      left: [iso(x + 1, y, z), iso(x, y, z - 1)],
      right: [iso(x, y - 1, z), iso(x, y, z - 1)],
    }[plane];
    const linear = [along[0] - o[0], along[1] - o[1], down[0] - o[0], down[1] - o[1]].map(
      (value) => Math.round(value * 1e4) / 1e4,
    );
    return `matrix(${linear.join(' ')} ${round(o[0])} ${round(o[1])})`;
  }

  return { iso, slab, onPlane };
}

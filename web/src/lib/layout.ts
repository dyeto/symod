// Places a directed graph in rows, top to bottom (the classic layered method):
// loops are opened, nodes get a row, rows are ordered to cross few edges, then
// nodes are moved above and below their neighbours. Pure functions, no UI.

export interface Size {
  id: string;
  w: number;
  h: number;
}

export interface Point {
  x: number;
  y: number;
}

export interface PlacedEdge {
  from: string;
  to: string;
  /** SVG path, drawn from "from" to "to". */
  path: string;
  label: Point;
}

export interface Layout {
  width: number;
  height: number;
  /** Top left corner of each node. */
  nodes: Map<string, Point>;
  /** In the order of the edges given. */
  edges: PlacedEdge[];
}

const ROW_GAP = 52;
const ROW_GAP_MAX = 110;
const COL_GAP = 28;
/** Up to this many nodes stay on one line. More are split over several. */
const LINE_MAX = 4;
const PORT_GAP = 34;
const LOOP_W = 44;
const MARGIN = 16;

interface Cell {
  w: number;
  h: number;
  x: number; // center
  row: number;
  up: Cell[];
  down: Cell[];
  /** Only there to let an edge through. */
  pass?: boolean;
  /** Place wanted in a line of a split row, from 0 (left) to 1. */
  slot?: number;
}

/**
 * count: how many times a link was taken, the busiest nodes are placed first.
 * last: a node to put alone at the bottom. Nothing may come after it.
 */
export function layoutGraph(sizes: Size[], links: { from: string; to: string; count?: number }[], last?: string): Layout {
  const cells = new Map<string, Cell>(sizes.map((s) => [s.id, { w: s.w, h: s.h, x: 0, row: 0, up: [], down: [] }]));
  const order = sizes.map((s) => s.id);

  // 1. Edges that go back to a node being explored close a loop: turn them around.
  const out = new Map<string, number[]>(order.map((id) => [id, []]));
  links.forEach((l, i) => out.get(l.from)!.push(i));
  const back = new Set<number>();
  const state = new Map<string, "open" | "done">();
  const topo: string[] = [];
  for (const root of order) {
    if (state.has(root)) continue;
    state.set(root, "open");
    const stack = [{ id: root, next: 0 }];
    while (stack.length) {
      const top = stack[stack.length - 1];
      const i = out.get(top.id)![top.next++];
      if (i === undefined) {
        state.set(top.id, "done");
        topo.push(top.id);
        stack.pop();
        continue;
      }
      const to = links[i].to;
      if (to === top.id) continue;
      if (state.get(to) === "open") back.add(i);
      else if (!state.has(to)) {
        state.set(to, "open");
        stack.push({ id: to, next: 0 });
      }
    }
  }
  topo.reverse();

  // 2. Rows: one below the lowest predecessor.
  const ends = links.map((l, i) => (back.has(i) ? { top: l.to, bottom: l.from } : { top: l.from, bottom: l.to }));
  const below = new Map<string, string[]>(order.map((id) => [id, []]));
  ends.forEach((e) => e.top !== e.bottom && below.get(e.top)!.push(e.bottom));
  for (const id of topo) for (const b of below.get(id)!) cells.get(b)!.row = Math.max(cells.get(b)!.row, cells.get(id)!.row + 1);
  const lastCell = last === undefined ? undefined : cells.get(last);
  if (lastCell) lastCell.row = Math.max(...[...cells.values()].filter((c) => c !== lastCell).map((c) => c.row)) + 1;

  const busy = new Map<Cell, number>();
  for (const l of links) for (const c of [cells.get(l.from)!, cells.get(l.to)!]) busy.set(c, (busy.get(c) ?? 0) + (l.count ?? 1));
  const splitRows = splitLongRows([...cells.values()], busy);

  const rows: Cell[][] = [];
  const put = (c: Cell) => (rows[c.row] ??= []).push(c);
  topo.forEach((id) => put(cells.get(id)!));

  // An edge over several rows passes through an empty cell in each, so it never runs under a node.
  const chains = ends.map((e) => {
    const top = cells.get(e.top)!;
    const bottom = cells.get(e.bottom)!;
    if (top === bottom) return [top];
    const chain = [top];
    for (let row = top.row + 1; row < bottom.row; row++) {
      const c: Cell = { w: 0, h: 0, x: 0, row, up: [], down: [], pass: true, slot: bottom.slot ?? top.slot };
      put(c);
      chain.push(c);
    }
    chain.push(bottom);
    for (let i = 1; i < chain.length; i++) {
      chain[i - 1].down.push(chain[i]);
      chain[i].up.push(chain[i - 1]);
    }
    return chain;
  });

  // In a split row, edges to the other lines pass between the nodes, on the way to their end.
  for (const r of splitRows) rows[r].sort((a, b) => (a.slot ?? 0.5) - (b.slot ?? 0.5));

  // 3. Order in each row. Two starts: edges passing in the middle of the other rows, which
  // looks balanced, or the order found. The balanced one wins unless it crosses more edges.
  const asFound = rows.map((r) => [...r]);
  rows.forEach((row, r) => {
    const named = row.filter((c) => !c.pass);
    if (splitRows.includes(r) || named.length < 2 || named.length === row.length) return;
    const at = new Map(named.map((c, i) => [c, (i + 0.5) / named.length]));
    row.sort((a, b) => (at.get(a) ?? 0.5) - (at.get(b) ?? 0.5));
  });
  const balanced = uncross(rows);
  const found = uncross(asFound);
  const best = crossings(found) < crossings(balanced) ? found : balanced;

  // 4. Columns: each node as close as possible to its neighbours, without overlap.
  for (const row of best) {
    let x = 0;
    row.forEach((c, i) => {
      if (i > 0) x += gapBetween(row[i - 1], c);
      c.x = x + c.w / 2;
      x += c.w;
    });
    for (const c of row) c.x -= x / 2;
  }
  for (let pass = 0; pass < 16; pass++) {
    const down = pass % 2 === 0;
    for (let k = 0; k < best.length; k++) {
      const row = best[down ? k : best.length - 1 - k];
      // The last passes look both ways, to center nodes between their neighbours.
      spread(row, (c) => mean((pass >= 12 ? [...c.up, ...c.down] : down ? c.up : c.down).map((n) => n.x)) ?? c.x);
    }
  }

  const tops: number[] = [];
  const heights = best.map((row) => Math.max(...row.map((c) => c.h)));
  // Edges that go far sideways get more height, or they would be almost flat.
  const gaps = best.map((row) => {
    const far = Math.max(0, ...row.flatMap((c) => c.down.map((d) => Math.abs(d.x - c.x))));
    return Math.min(ROW_GAP_MAX, Math.max(ROW_GAP, far * 0.22));
  });
  heights.forEach((_, r) => (tops[r] = r === 0 ? MARGIN : tops[r - 1] + heights[r - 1] + gaps[r - 1]));
  const loops = new Set(links.filter((l) => l.from === l.to).map((l) => cells.get(l.from)!));
  const all = best.flat();
  const shift = MARGIN - Math.min(...all.map((c) => c.x - c.w / 2));
  for (const c of all) c.x += shift;

  // 5. Edges leave and enter a node at spread points, sorted like their other ends.
  const portsOf = (c: Cell, side: "up" | "down") => {
    const i = side === "up" ? -1 : 0;
    const mine = chains
      .map((chain, e) => ({ e, chain }))
      .filter(({ chain }) => chain.length > 1 && chain.at(i) === c)
      .map(({ e, chain }) => ({ e, x: (side === "up" ? chain.at(-2)! : chain[1]).x }))
      .sort((a, b) => a.x - b.x || Number(back.has(a.e)) - Number(back.has(b.e)) || a.e - b.e);
    const gap = Math.min(PORT_GAP, (c.w - 24) / Math.max(1, mine.length - 1));
    return new Map(mine.map((m, k) => [m.e, c.x + (k - (mine.length - 1) / 2) * gap]));
  };
  const named = [...cells.values()];
  const upPorts = new Map(named.map((c) => [c, portsOf(c, "up")]));
  const downPorts = new Map(named.map((c) => [c, portsOf(c, "down")]));

  const edges = links.map((l, i): PlacedEdge => {
    const chain = chains[i];
    if (chain.length === 1) {
      const c = chain[0];
      const x = c.x + c.w / 2;
      const y = tops[c.row] + c.h / 2;
      return { ...l, path: `M${x},${y + 12} C${x + LOOP_W},${y + 22} ${x + LOOP_W},${y - 22} ${x},${y - 12}`, label: { x: x + LOOP_W * 0.75, y } };
    }
    const pts: Point[] = [];
    chain.forEach((c, k) => {
      const y = tops[c.row];
      if (k === 0) pts.push({ x: downPorts.get(c)!.get(i)!, y: y + c.h });
      else if (k === chain.length - 1) pts.push({ x: upPorts.get(c)!.get(i)!, y });
      else pts.push({ x: c.x, y }, { x: c.x, y: y + heights[c.row] });
    });
    // Nodes shorter than their row: the edge first goes straight down to the end of the row.
    const a = pts[0];
    const rowEnd = tops[chain[0].row] + heights[chain[0].row];
    if (rowEnd > a.y) pts.splice(1, 0, { x: a.x, y: rowEnd });
    const curves = pts.slice(1).map((q, k) => curve(pts[k], q, k === 0, k === pts.length - 2));
    // The label goes near the end with the fewest edges, where they are the most apart.
    const nearTop = downPorts.get(chain[0])!.size < upPorts.get(chain.at(-1)!)!.size;
    const label = nearTop ? pointAt(curves[rowEnd > a.y ? 1 : 0], 0.25) : pointAt(curves.at(-1)!, 0.75);
    const drawn = back.has(i) ? curves.map((c) => [...c].reverse()).reverse() : curves;
    const path = `M${drawn[0][0].x},${drawn[0][0].y}` + drawn.map(([, p, q, to]) => ` C${p.x},${p.y} ${q.x},${q.y} ${to.x},${to.y}`).join("");
    return { ...l, path, label };
  });

  return {
    width: Math.max(...all.map((c) => c.x + c.w / 2 + (loops.has(c) ? LOOP_W : 0))) + MARGIN,
    height: tops[tops.length - 1] + heights[heights.length - 1] + MARGIN,
    nodes: new Map(order.map((id) => [id, { x: cells.get(id)!.x - cells.get(id)!.w / 2, y: tops[cells.get(id)!.row] }])),
    edges,
  };
}

/**
 * Gives several lines to the rows with too many nodes, the busiest nodes on the
 * first line. Returns the rows that are such lines.
 */
function splitLongRows(cells: Cell[], busy: Map<Cell, number>): number[] {
  const rows: Cell[][] = [];
  for (const c of cells) (rows[c.row] ??= []).push(c);
  const split: number[] = [];
  let next = 0;
  for (const row of rows) {
    if (row.length <= LINE_MAX) {
      for (const c of row) c.row = next;
      next++;
      continue;
    }
    const lines = Math.ceil(row.length / Math.max(3, Math.ceil(Math.sqrt(row.length))));
    const sorted = [...row].sort((a, b) => (busy.get(b) ?? 0) - (busy.get(a) ?? 0));
    for (let line = 0, from = 0; line < lines; line++) {
      const n = Math.ceil((sorted.length - from) / (lines - line));
      // Every other line is moved by half a place, so that nodes are not right below each other.
      const shift = line % 2 === 0 ? 0.25 : 0.75;
      sorted.slice(from, from + n).forEach((c, i) => {
        c.row = next;
        c.slot = (i + shift) / n;
      });
      from += n;
      split.push(next++);
    }
  }
  return split;
}

/** Edges may run close to each other, not to the nodes. */
const gapBetween = (a: Cell, b: Cell) => (a.pass && b.pass ? 14 : a.pass || b.pass ? 20 : COL_GAP);

type Curve = [Point, Point, Point, Point];

/**
 * A curve from p down to q. At a node (pEnd, qEnd) it leans towards the other
 * end, and the arrow with it. Elsewhere it is vertical, to join the next one smoothly.
 */
function curve(p: Point, q: Point, pEnd: boolean, qEnd: boolean): Curve {
  const dx = q.x - p.x;
  const dy = q.y - p.y;
  const half = dy / 2;
  // More height to turn where the edge becomes vertical.
  const [py, qy] = [pEnd ? half : dy * 0.75, qEnd ? half : dy * 0.75];
  const lean = Math.sign(dx) * Math.min(Math.abs(dx) * 0.3, half * 1.3);
  return [p, { x: p.x + (pEnd ? lean : 0), y: p.y + py }, { x: q.x - (qEnd ? lean : 0), y: q.y - qy }, q];
}

function pointAt([a, b, c, d]: Curve, t: number): Point {
  const u = 1 - t;
  const at = (k: "x" | "y") => u * u * u * a[k] + 3 * u * u * t * b[k] + 3 * u * t * t * c[k] + t * t * t * d[k];
  return { x: at("x"), y: at("y") };
}

const mean = (xs: number[]) => (xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : undefined);

/** Orders each row near the average place of the neighbours. Keeps the best try. */
function uncross(start: Cell[][]): Cell[][] {
  const rows = start.map((r) => [...r]);
  let best = start;
  let bestCross = crossings(rows);
  for (let pass = 0; pass < 12 && bestCross > 0; pass++) {
    const down = pass % 2 === 0;
    for (let k = 1; k < rows.length; k++) {
      const r = down ? k : rows.length - 1 - k;
      const at = new Map(rows[down ? r - 1 : r + 1].map((c, i) => [c, i]));
      const want = new Map(rows[r].map((c, i) => [c, mean((down ? c.up : c.down).map((n) => at.get(n)!)) ?? i]));
      rows[r].sort((a, b) => want.get(a)! - want.get(b)!);
    }
    const n = crossings(rows);
    if (n < bestCross) {
      bestCross = n;
      best = rows.map((r) => [...r]);
    }
  }
  return best;
}

function crossings(rows: Cell[][]): number {
  let n = 0;
  for (let r = 1; r < rows.length; r++) {
    const at = new Map(rows[r - 1].map((c, i) => [c, i]));
    const seen: number[] = [];
    for (const c of rows[r]) {
      const ups = c.up.map((u) => at.get(u)!);
      for (const u of ups) for (const s of seen) if (s > u) n++;
      seen.push(...ups);
    }
  }
  return n;
}

/** Moves the cells of a row to their wanted places, keeping the order and the gaps: cells that collide share the shift. */
function spread(row: Cell[], want: (c: Cell) => number) {
  const groups: { sum: number; n: number; cells: Cell[] }[] = [];
  let offset = 0;
  const offsets = row.map((c, i) => (i === 0 ? 0 : (offset += (row[i - 1].w + c.w) / 2 + gapBetween(row[i - 1], c))));
  row.forEach((c, i) => {
    let g = { sum: want(c) - offsets[i], n: 1, cells: [c] };
    for (let prev = groups.at(-1); prev && prev.sum / prev.n > g.sum / g.n; prev = groups.at(-1)) {
      groups.pop();
      g = { sum: prev.sum + g.sum, n: prev.n + g.n, cells: [...prev.cells, ...g.cells] };
    }
    groups.push(g);
  });
  let i = 0;
  for (const g of groups) for (const c of g.cells) c.x = g.sum / g.n + offsets[i++];
}

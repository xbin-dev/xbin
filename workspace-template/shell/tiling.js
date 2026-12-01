// shell/tiling.js — the Tiled mode's layout (D193): a screen as one tile
// filling it, each next tile splitting a tile's space in two, bspwm-like.
// Pure functions over a binary tree, so hack/tiling.test.mjs runs them
// under node (`make js-test`), like doc-layout.js and grid-layout.js.
//
// The tree is the screen's `arrange.tiling` (modes.js):
//   a leaf  {leaf: path}                         one tile
//   a node  {split, ratio, a, b}                 two parts of a space:
//           split 'row' — a left of b (side by side); 'col' — a above b;
//           ratio — a's share, 0.1–0.9
// A node is named by its path from the root: '' the root, 'a' its first
// part, 'ab' that part's second… — what a divider carries.
//
// It comes from the network (another shell, an older one, the iOS app
// editing the tiles beside it), so every reader goes through clean():
// garbage, cycles of the same leaf, unknown shapes and trees past the
// depth/size bounds come out as a valid tree or none. normalise() then fits
// it to the tiles actually on the screen — a tile closed elsewhere drops
// out, a tile opened elsewhere is put in — so what is drawn is always every
// placed tile exactly once. The canvas geometry (x, y, w, h) is never read
// for placement here except for the order new tiles go in, and never
// written: switching the screen back to Canvas shows it as it was.

export const MIN_RATIO = 0.1;
export const MAX_RATIO = 0.9;
export const MAX_DEPTH = 64; // a tree of MAX_LEAVES tiles each splitting the last is this deep
export const MAX_LEAVES = 64;
const DEF_RECT = { x: 0, y: 0, w: 1600, h: 900 };

const ratioOf = (r) => (Number.isFinite(Number(r)) && r !== null && r !== '' ? Math.min(MAX_RATIO, Math.max(MIN_RATIO, Number(r))) : 0.5);
const isLeaf = (t) => !!t && typeof t.leaf === 'string';

// clean(tree) → a valid tree, or null: leaves are non-empty strings, each
// path once (the first wins), nodes have both parts (a node left with one
// is that part), ratios are clamped, splits are 'row' or 'col'.
export function clean(t) {
  const seen = new Set();
  const walk = (n, depth) => {
    if (!n || typeof n !== 'object' || Array.isArray(n) || depth > MAX_DEPTH) return null;
    if ('leaf' in n) {
      if (typeof n.leaf !== 'string' || !n.leaf || seen.has(n.leaf) || seen.size >= MAX_LEAVES) return null;
      seen.add(n.leaf);
      return { leaf: n.leaf };
    }
    const a = walk(n.a, depth + 1), b = walk(n.b, depth + 1);
    if (!a || !b) return a ?? b;
    return { split: n.split === 'col' ? 'col' : 'row', ratio: ratioOf(n.ratio), a, b };
  };
  return walk(t, 0);
}

// leaves(tree) → the tiles' paths in tree order (a before b).
export function leaves(t) {
  const out = [];
  const walk = (n) => { if (!n) return; if (isLeaf(n)) out.push(n.leaf); else { walk(n.a); walk(n.b); } };
  walk(t);
  return out;
}

// nodeAt(tree, nodePath) → the node or leaf at that path, or null.
export function nodeAt(t, np = '') {
  let n = t;
  for (const c of np) { if (!n || isLeaf(n)) return null; n = c === 'a' ? n.a : c === 'b' ? n.b : null; }
  return n ?? null;
}

// pathOf(tree, path) → the node path of the tile's leaf, or null.
export function pathOf(t, path) {
  const walk = (n, np) => {
    if (!n) return null;
    if (isLeaf(n)) return n.leaf === path ? np : null;
    return walk(n.a, np + 'a') ?? walk(n.b, np + 'b');
  };
  return walk(t, '');
}

// replaceAt(tree, nodePath, fn) → the tree with fn(node) at that path.
function replaceAt(t, np, fn) {
  if (!np) return fn(t);
  if (!t || isLeaf(t)) return t;
  const k = np[0];
  return { ...t, [k]: replaceAt(t[k], np.slice(1), fn) };
}

// split(rect, node) → [rect of a, rect of b].
function split(r, n) {
  if (n.split === 'col') {
    const h = r.h * n.ratio;
    return [{ x: r.x, y: r.y, w: r.w, h }, { x: r.x, y: r.y + h, w: r.w, h: r.h - h }];
  }
  const w = r.w * n.ratio;
  return [{ x: r.x, y: r.y, w, h: r.h }, { x: r.x + w, y: r.y, w: r.w - w, h: r.h }];
}

// layout(tree, rect) → {rects: Map(path → {x, y, w, h}), dividers: [{node,
// split, x, y, w, h, box}]}: each tile's share of `rect`, and each node's
// divider — a line (w 0 for a 'row' node, h 0 for a 'col' one) at the
// boundary between its parts, with the node's own rect as `box` (what a
// dragged divider measures its ratio in).
export function layout(t, rect = DEF_RECT) {
  const rects = new Map(), dividers = [];
  const walk = (n, r, np) => {
    if (!n) return;
    if (isLeaf(n)) { rects.set(n.leaf, r); return; }
    const [ra, rb] = split(r, n);
    dividers.push(n.split === 'col'
      ? { node: np, split: 'col', x: r.x, y: rb.y, w: r.w, h: 0, box: r }
      : { node: np, split: 'row', x: rb.x, y: r.y, w: 0, h: r.h, box: r });
    walk(n.a, ra, np + 'a');
    walk(n.b, rb, np + 'b');
  };
  walk(t, rect, '');
  return { rects, dividers };
}

// insert(tree, path, focus, rect) → the tree with the tile `path` in it: the
// focused tile's space (else the last tile's) split in two along its longer
// side, half each, the new tile second (right of it, or below). An empty
// tree is the tile alone; a tile already in it stays where it is.
export function insert(t, path, focus, rect = DEF_RECT) {
  if (typeof path !== 'string' || !path) return t;
  if (!t) return { leaf: path };
  if (pathOf(t, path) != null) return t;
  if (leaves(t).length >= MAX_LEAVES) return t;
  const all = leaves(t), target = focus && all.includes(focus) ? focus : all[all.length - 1];
  const np = pathOf(t, target);
  if (np.length >= MAX_DEPTH) return t;
  const r = layout(t, rect).rects.get(target) ?? rect;
  return replaceAt(t, np, (leaf) => ({ split: r.w >= r.h ? 'row' : 'col', ratio: 0.5, a: leaf, b: { leaf: path } }));
}

// remove(tree, path) → the tree without the tile: its sibling takes the
// space they shared (null when it was the only tile).
export function remove(t, path) {
  const walk = (n) => {
    if (!n) return null;
    if (isLeaf(n)) return n.leaf === path ? null : n;
    const a = walk(n.a), b = walk(n.b);
    if (!a || !b) return a ?? b;
    return a === n.a && b === n.b ? n : { ...n, a, b };
  };
  return walk(t);
}

// ---- a tile dropped on another, or on an edge of the screen (D205) ----
// A side as the split it makes and whether the tile is its first part.
const SIDES = { left: ['row', true], right: ['row', false], top: ['col', true], bottom: ['col', false] };
export const SWAP_ZONE = 0.45; // the centre box's share of a tile's width and height
const depth = (t) => (!t || isLeaf(t) ? 0 : 1 + Math.max(depth(t.a), depth(t.b)));
const halves = (side, me, other) => ({ split: SIDES[side][0], ratio: 0.5, a: SIDES[side][1] ? me : other, b: SIDES[side][1] ? other : me });

// zoneOf(rect, x, y, k) → where a point over a tile drops it: 'swap' in the
// centre box (k of the tile's width and height), else 'left', 'right',
// 'top' or 'bottom' — the tile's diagonals cut the rest into four
// trapezoids, one along each edge.
export function zoneOf(r, x, y, k = SWAP_ZONE) {
  const u = (x - r.x) / r.w, v = (y - r.y) / r.h;
  if (Math.abs(u - 0.5) <= k / 2 && Math.abs(v - 0.5) <= k / 2) return 'swap';
  if (u < v && u < 1 - v) return 'left';
  if (u > v && u > 1 - v) return 'right';
  return v < 0.5 ? 'top' : 'bottom';
}

// place(tree, path, target, side) → the tile moved into one half of the
// target's space, on `side`, half each. It is taken out first, so the
// space it leaves goes to what shared it (remove()), the target's included
// — a tile dropped on the one beside it takes half of the space the two
// shared. Nothing changes for a tile onto itself, a tile or target not in
// the tree, or a split past MAX_DEPTH.
export function place(t, path, target, side) {
  if (!SIDES[side] || !path || path === target || pathOf(t, path) == null) return t;
  const rest = remove(t, path), np = pathOf(rest, target);
  if (np == null || np.length >= MAX_DEPTH) return t;
  return replaceAt(rest, np, (leaf) => halves(side, { leaf: path }, leaf));
}

// placeRoot(tree, path, side) → the tile moved into one half of the whole
// screen, the other tiles in the other half as they were without it.
export function placeRoot(t, path, side) {
  if (!SIDES[side] || !path || pathOf(t, path) == null) return t;
  const rest = remove(t, path);
  if (!rest || depth(rest) >= MAX_DEPTH) return t;
  return halves(side, { leaf: path }, rest);
}

// drop(tree, path, d) → the tree after the tile is dropped at d =
// {screen: true, zone: side} — half of the screen — or {target, zone} —
// 'swap' with the target, or half of the target's space; null d: as it is.
export function drop(t, path, d) {
  if (!d) return t;
  if (d.screen) return placeRoot(t, path, d.zone);
  return d.zone === 'swap' ? swap(t, path, d.target) : place(t, path, d.target, d.zone);
}

// setRatio(tree, nodePath, r) → the node's ratio set, clamped to 0.1–0.9.
export function setRatio(t, np, r) {
  const n = nodeAt(t, np);
  if (!n || isLeaf(n)) return t;
  return replaceAt(t, np, (x) => ({ ...x, ratio: ratioOf(r) }));
}

// swap(tree, p, q) → the two tiles trade places.
export function swap(t, p, q) {
  if (!p || !q || p === q || pathOf(t, p) == null || pathOf(t, q) == null) return t;
  const walk = (n) => (isLeaf(n) ? (n.leaf === p ? { leaf: q } : n.leaf === q ? { leaf: p } : n) : { ...n, a: walk(n.a), b: walk(n.b) });
  return walk(t);
}

// parentOf(tree, path) → the node path of the tile's parent, or null (the
// tile alone, or not in the tree).
export function parentOf(t, path) {
  const np = pathOf(t, path);
  return np ? np.slice(0, -1) : null;
}

// rotate(tree, path) → the tile's parent split the other way (side by side
// ⇄ one above the other).
export function rotate(t, path) {
  const pp = parentOf(t, path);
  if (pp == null) return t;
  return replaceAt(t, pp, (n) => ({ ...n, split: n.split === 'col' ? 'row' : 'col' }));
}

// swapSibling(tree, path) → the tile and what shares its parent's space (a
// tile, or a group of them) trade sides; the ratio follows, so each keeps
// its size.
export function swapSibling(t, path) {
  const pp = parentOf(t, path);
  if (pp == null) return t;
  return replaceAt(t, pp, (n) => ({ ...n, ratio: ratioOf(1 - n.ratio), a: n.b, b: n.a }));
}

// normalise(tree, paths, rect) → the tree fitted to the tiles on the
// screen, in `paths` order for the ones it lacks: cleaned, every leaf not
// in `paths` removed, every path not in it inserted after the last tile.
// null when there are no paths.
export function normalise(t, paths, rect = DEF_RECT) {
  const want = [...new Set((paths ?? []).filter((p) => typeof p === 'string' && p))].slice(0, MAX_LEAVES);
  const keep = new Set(want);
  let n = clean(t);
  for (const p of leaves(n)) if (!keep.has(p)) n = remove(n, p);
  const have = new Set(leaves(n));
  for (const p of want) if (!have.has(p)) n = insert(n, p, null, rect);
  return n;
}

// fromPaths(paths, rect) → the first tree for a screen switched to Tiled:
// the tiles in order, each splitting the last one's space.
export const fromPaths = (paths, rect = DEF_RECT) => normalise(null, paths, rect);

// phoneTile(order, front, last) → the one tile a phone shows: the active
// window's tile when it is one of this screen's (front 'tile:<path>',
// zorder.js); else the tile shown last, while it is still on the screen —
// a window that isn't a tile (a tile's terminal window, 'pop:…'; a spawned
// one) coming to the front never switches the tile under it, which would
// hide that very window; else the first.
export function phoneTile(order, front, last) {
  const f = typeof front === 'string' && front.startsWith('tile:') ? front.slice(5) : '';
  if (order.includes(f)) return f;
  return order.includes(last) ? last : order[0];
}

// same(a, b): two trees alike (no write when an edit changes nothing).
export const same = (a, b) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);

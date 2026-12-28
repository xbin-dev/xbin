// shell/tile-pins.js — tiles pinned in the top bar (D437): the rules. Pure:
// hack/tile-pins.test.mjs runs it under node (`make js-test`); shell-pins.js
// draws and drags.
//
// The pins are the person's, in the layout's `side.pins`, a key inside `side`,
// which every shell keeps whole:
//
//   {path, x?, y?, w?, h?}     in the bar's order
//
// path: the tile's. x, y and w, h: where its window was last put and how large
// (the shell's px), absent until the person moved or resized it. An entry of a
// tile that isn't there now (gone, switched off, not theirs to see) is kept,
// and drawn nowhere.

export const DEF_W = 480, DEF_H = 560; // a window's first size
export const MIN_W = 240, MIN_H = 160;
export const EDGE = 8; // px a window keeps from the edges of its area
const STEP = 28; // a window opened where another stands and no room beside it

const num = (v) => typeof v === 'number' && Number.isFinite(v);
/** readPins(side) → the pins, well formed: a path each, once; a place and a size whole or not at all. */
export function readPins(side) {
  const seen = new Set(), out = [];
  for (const p of Array.isArray(side?.pins) ? side.pins : []) {
    if (typeof p?.path !== 'string' || !p.path || seen.has(p.path)) continue;
    seen.add(p.path);
    const { x, y, w, h, ...rest } = p;
    out.push({ ...rest, ...(num(x) && num(y) ? { x, y } : {}), ...(num(w) && num(h) && w > 0 && h > 0 ? { w, h } : {}) });
  }
  return out;
}

/** place(pins, path, before) → pins with path before the pin `before` (null: at the end), added or moved; the same array when that changes nothing. */
export function place(pins, path, before = null) {
  if (before === path) return pins;
  const own = pins.find((p) => p.path === path) ?? { path }, rest = pins.filter((p) => p !== own);
  const i = before == null ? -1 : rest.findIndex((p) => p.path === before);
  const next = i < 0 ? [...rest, own] : [...rest.slice(0, i), own, ...rest.slice(i)];
  return next.length === pins.length && next.every((p, k) => p === pins[k]) ? pins : next;
}
/** remove(pins, path) */
export const remove = (pins, path) => pins.filter((p) => p.path !== path);
/** setBox(pins, path, {x, y, w, h}): where its window is now. */
export const setBox = (pins, path, { x, y, w, h }) => pins.map((p) => (p.path === path ? { ...p, x, y, w, h } : p));

// ---- dragging: which place the pointer is on ----
/** slotAt(n, x, step) → which of n places, step px each from 0 on, x is on: the nearest, past either end too. */
export const slotAt = (n, x, step) => Math.max(0, Math.min(n - 1, Math.floor(x / step)));
/**
 * shifts(n, from, at) → [how many places each of the n pins drawn moves] to
 * show pin `from` let go at place `at`; from -1: it comes from outside, and
 * place `at` is held open for it.
 */
export const shifts = (n, from, at) => Array.from({ length: n }, (_, i) => (from < 0 ? (i >= at ? 1 : 0)
  : i === from ? at - from : i > from && i <= at ? -1 : i < from && i >= at ? 1 : 0));
/** beforeAt(paths, path, at) → the pin that path let go at place `at` of those drawn goes before, null: the end. */
export const beforeAt = (paths, path, at) => paths.filter((p) => p !== path)[at] ?? null;

// ---- a pin's window in its area ({x, y, w, h}: the page under the top bar) ----
const clamp = (v, lo, hi) => Math.round(Math.max(lo, Math.min(v, hi)));
/** fit(box, area) → box inside the area, smaller where it has to be. */
export function fit(box, a) {
  const w = clamp(box.w, Math.min(MIN_W, a.w - 2 * EDGE), a.w - 2 * EDGE), h = clamp(box.h, Math.min(MIN_H, a.h - 2 * EDGE), a.h - 2 * EDGE);
  return { x: clamp(box.x, a.x + EDGE, a.x + a.w - EDGE - w), y: clamp(box.y, a.y + EDGE, a.y + a.h - EDGE - h), w, h };
}
// how much of b is under o, 0–1
const under = (o, b) => Math.max(0, Math.min(o.x + o.w, b.x + b.w) - Math.max(o.x, b.x)) * Math.max(0, Math.min(o.y + o.h, b.y + b.h) - Math.max(o.y, b.y)) / (b.w * b.h);
/** covered(box, over): more than half of it is under one of the windows over it. */
export const covered = (box, over) => over.some((o) => under(o, box) > 0.5);
/**
 * firstBox(left, area, others, size) → where a window never moved opens:
 * under its pin (left: the pin's left edge), beside those of `others` (the
 * pins' windows open now, the front one last) that would be under it, or, with
 * no room there, a step off the front one.
 */
export function firstBox(left, a, others = [], { w = DEF_W, h = DEF_H } = {}) {
  let b = fit({ x: left, y: a.y, w, h }, a);
  const first = b;
  for (let i = 0; i <= others.length; i++) {
    const on = others.filter((o) => covered(o, [b]) || covered(b, [o]));
    if (!on.length) return b;
    const x = Math.min(...on.map((o) => o.x)) - b.w - EDGE;
    if (x < a.x + EDGE) break;
    b = { ...b, x };
  }
  const top = others.at(-1);
  return fit({ ...first, x: top.x - STEP, y: top.y + STEP }, a);
}

/**
 * xb/kit-format.js — what the control kit's primitives compute from their
 * props, the same in every renderer (D350): a `time`'s relative words, an
 * `avatar`'s initials, a `meter`'s fill, a `stepper`'s next value, a
 * `slider`'s snapped one. The reference renderer (xb/render-kit.js) draws
 * with these; XbinRendererModel's Kit.swift computes the same, and both
 * answer native/spec/kit-vectors.json (hack/xb-kit.test.mjs, KitTests).
 * Pure; its one import is the mobile screens' grid (xb/card-grid.js, pure
 * too), so a card's box has one definition.
 */
import { GRID, colsFor, spanWidth, rowsHeight, validSpan, validRows } from './card-grid.js';

/** atMs(at) → ms since the epoch from a number or an ISO 8601 string; null when neither. */
export function atMs(at) {
  if (typeof at === 'number') return Number.isFinite(at) ? at : null;
  if (typeof at !== 'string' || !at.trim()) return null;
  const t = Date.parse(at);
  return Number.isFinite(t) ? t : null;
}

/**
 * relativeWords(at, now) → the words of a `time format="relative"` at `now`
 * (ms): "now" within 45 s, then whole minutes ("4 min ago", "in 4 min")
 * below 45 min, hours below 22 h ("3 h ago"), days up to 6 ("2 d ago") —
 * each rounded to the nearest — and null from there on: the renderer shows
 * the date instead. The app redraws it as time passes; the tile renders it
 * once.
 */
export function relativeWords(at, now) {
  const t = atMs(at);
  if (t === null || !Number.isFinite(now)) return null;
  const d = now - t;
  const s = Math.abs(d) / 1000;
  const say = (n, unit) => (d < 0 ? `in ${n} ${unit}` : `${n} ${unit} ago`);
  if (s < 45) return 'now';
  if (s < 45 * 60) return say(Math.max(1, Math.round(s / 60)), 'min');
  if (s < 22 * 3600) return say(Math.max(1, Math.round(s / 3600)), 'h');
  const days = Math.max(1, Math.round(s / 86400));
  if (days <= 6) return say(days, 'd');
  return null;
}

/** relativeRefresh(at, now) → ms until the words may change (the renderer's next redraw). */
export function relativeRefresh(at, now) {
  const t = atMs(at);
  if (t === null) return 0;
  const s = Math.abs(now - t) / 1000;
  return s < 45 * 60 ? 15000 : s < 22 * 3600 ? 60000 : 600000;
}

const firstGrapheme = (w) => {
  if (typeof Intl !== 'undefined' && typeof Intl.Segmenter === 'function') {
    for (const g of new Intl.Segmenter(undefined, { granularity: 'grapheme' }).segment(w)) return g.segment;
    return '';
  }
  return [...w][0] ?? '';
};

/** initials(name) → an avatar's letters: the first of the first and the last word, upper-cased (one word: its first); '' for none. */
export function initials(name) {
  const words = String(name ?? '').trim().split(/\s+/).filter(Boolean);
  if (!words.length) return '';
  const first = firstGrapheme(words[0]);
  const last = words.length > 1 ? firstGrapheme(words[words.length - 1]) : '';
  return (first + last).toUpperCase();
}

/** fraction(value, max) → a meter's fill, 0…1 (max defaults to 1; a max ≤ 0 or no value: 0). */
export function fraction(value, max) {
  const m = typeof max === 'number' && Number.isFinite(max) ? max : 1;
  if (!(m > 0) || typeof value !== 'number' || !Number.isFinite(value)) return 0;
  return Math.min(1, Math.max(0, value / m));
}

/** percent(f) → "62%" — a meter's default figure. */
export const percent = (f) => `${Math.round(f * 100)}%`;

// tidy(x): a sum of steps without its binary noise (0.1 + 0.2 → 0.3)
const tidy = (x) => Number(x.toFixed(10));

const num = (v, d) => (typeof v === 'number' && Number.isFinite(v) ? v : d);

/** stepTo(value, dir, {min, max, step}) → a stepper's value after − (dir −1) or + (+1): one step, inside min…max. */
export function stepTo(value, dir, { min, max, step } = {}) {
  const st = num(step, 1) > 0 ? num(step, 1) : 1;
  let v = tidy(num(value, num(min, 0)) + (dir < 0 ? -st : st));
  if (typeof min === 'number' && Number.isFinite(min)) v = Math.max(min, v);
  if (typeof max === 'number' && Number.isFinite(max)) v = Math.min(max, v);
  return v;
}

/** canStep(value, dir, {min, max}) → whether − (or +) can move the value. */
export function canStep(value, dir, { min, max } = {}) {
  const v = num(value, num(min, 0));
  if (dir < 0) return !(typeof min === 'number' && Number.isFinite(min)) || v > min;
  return !(typeof max === 'number' && Number.isFinite(max)) || v < max;
}

/** snap(value, {min, max, step}) → a slider's value: inside min…max (default 0…1), on a step from min when there is one. */
export function snap(value, { min, max, step } = {}) {
  const lo = num(min, 0), hi = Math.max(num(max, 1), lo);
  let v = Math.min(hi, Math.max(lo, num(value, lo)));
  const st = num(step, 0);
  if (st > 0) v = Math.min(hi, tidy(lo + Math.round((v - lo) / st) * st));
  return v;
}

/** figure(value, unit) → a value with its unit as the kit draws it: "21 °C" ("%" sticks: "40%"). */
export function figure(value, unit) {
  const v = typeof value === 'number' ? String(tidy(value)) : String(value ?? '');
  const u = String(unit ?? '');
  if (!u) return v;
  return u === '%' ? `${v}%` : `${v} ${u}`;
}

// The box a card's content gets on a mobile screen (docs/native.md §The grid
// and the card). The grid itself — columns cut from a screen `width`
// points wide, gaps, margins, rows, the title bar, the inset — is defined
// once, in /vendor/xb/card-grid.js (D348), which the mobile screen editor
// and the preview's &card= draw with too; this is that grid's answer in
// the shape xbin.native.card says (tree.md §15): {span, rows, cols, width,
// height}, the content box inside the inset and under the title bar. An
// "auto" card is the whole width and at most the tallest card (its box is
// its bound; the content decides inside it). null for a spec that is no
// card.
export const CARD_GRID = GRID;
export function cardBox(spec, width = 390) {
  const m = typeof spec === 'string' ? /^(\d{1,2})x(\d|auto)$/.exec(spec) : null;
  const span = m ? Number(m[1]) : spec?.span;
  const rows = m ? (m[2] === 'auto' ? 'auto' : Number(m[2])) : spec?.rows;
  if (typeof span !== 'number' || validSpan(span) === null) return null;
  if (!(rows === 'auto' || typeof rows === 'number') || validRows(rows) === null) return null;
  const cols = colsFor(width);
  const s = rows === 'auto' ? cols : Math.min(span, cols);
  const r = rows === 'auto' ? GRID.maxRows : rows;
  return { span: s, rows, cols, width: spanWidth(s, width) - 2 * GRID.inset, height: rowsHeight(r) - GRID.title - 2 * GRID.inset };
}

// grownRows(rows, scale) → the rows a card of `rows` takes when body text
// is `scale` times its default size (Dynamic Type; 23/17 at xxxLarge): its
// height grown with the text, rounded UP to whole rows, never fewer — a
// card grows by rows instead of clipping its content (D350).
export function grownRows(rows, scale = 1) {
  const r = Math.max(1, Math.round(rows) || 1);
  if (!(scale > 1)) return r;
  const G = CARD_GRID;
  const h = r * G.row + (r - 1) * G.gap;
  return Math.max(r, Math.ceil((h * scale + G.gap) / (G.row + G.gap) - 1e-9));
}

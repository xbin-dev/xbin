/**
 * emoji-model.js — the emoji picker's list, search, recent ones and grid
 * arithmetic, for /vendor/bx-emoji.js, which loads it with the list
 * (/vendor/emoji-data.js) on its first open. No DOM: hack/emoji-model.test.mjs
 * runs it under node.
 *
 *   parseGroups(GROUPS)        → [{key, label, rep, items: [{e, n, k}]}]   e the emoji, n its name, k its keywords
 *   search(groups, q)          → items, best first: an exact name, a name that begins so, one with those words,
 *                                a keyword, a part of any. An emoji in q finds itself, whatever its skin tone;
 *                                one the list doesn't have (newer than it, or in a skin tone) is offered as it is
 *   recents() / remember(e)    this browser's recent ones, newest first
 *   gridOf(sections, m)        → where every section and row stands, for m = {cols, row, head}
 *   step(grid, at, key, page)  → the cell the key goes to
 */
import { validIcon } from './mobile-screens.js';

/** parseGroups(GROUPS) → the data module's text as lists. */
export const parseGroups = (groups) => groups.map(([key, label, rep, text]) => ({
  key, label, rep,
  items: text.split(/[|\n]/).map((x) => {
    const sp = x.indexOf(' '), sc = x.indexOf(';');
    return { e: x.slice(0, sp), n: x.slice(sp + 1, sc < 0 ? undefined : sc), k: sc < 0 ? '' : x.slice(sc + 1) };
  }),
}));

// ---- search ----

const fold = (s) => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[’']/g, '');
const split = (s) => s.split(/[^\p{L}\p{N}#*+]+/u).filter(Boolean);
// what two spellings of one emoji share: no presentation selector, no skin tone
const bare = (e) => e.replace(/[\uFE0E\uFE0F\u{1F3FB}-\u{1F3FF}]/gu, ''); // theme-ok: code points (skin tones), never an emoji in the UI
const isEmoji = (g) => validIcon(g) !== '';
const graphemes = (s) => (typeof Intl.Segmenter === 'function' ? [...new Intl.Segmenter().segment(s)].map((x) => x.segment) : [s.trim()]);

// the words an item is found by, made at the first search
const index = new WeakMap();
function wordsOf(it) {
  let w = index.get(it);
  if (!w) {
    const n = fold(it.n), at = n.indexOf(': '); // "flag: Poland" is Poland too
    const ks = it.k ? fold(it.k).split(',') : [];
    index.set(it, (w = { names: at < 0 ? [n] : [n, n.slice(at + 2)], nw: split(n), ks, kw: ks.flatMap(split), all: `${n} ${ks.join(' ')}` }));
  }
  return w;
}

// how well an item answers: 0 its name; 1, 2 its name begins with it (a whole word, a part of one); 3 its name has the
// words; 4 a keyword; 5, 6 words of its name, of either, begin so; 7 a part of a word; -1 not at all
function rank(it, q, tokens) {
  const { names, nw, ks, kw, all } = wordsOf(it);
  if (names.includes(q)) return 0;
  const head = names.filter((n) => n.startsWith(q));
  if (head.length) return head.some((n) => !/[\p{L}\p{N}]/u.test(n[q.length])) ? 1 : 2;
  if (tokens.every((t) => nw.includes(t))) return 3;
  if (ks.includes(q)) return 4;
  if (tokens.every((t) => nw.some((w) => w.startsWith(t)))) return 5;
  if (tokens.every((t) => nw.some((w) => w.startsWith(t)) || kw.some((w) => w.startsWith(t)))) return 6;
  if (tokens.every((t) => t.length > 2 && all.includes(t))) return 7;
  return -1;
}

export function search(groups, query) {
  const items = groups.flatMap((g) => g.items);
  const pasted = graphemes(query).filter(isEmoji);
  if (pasted.length) {
    const out = [];
    for (const p of pasted) {
      const base = items.find((it) => bare(it.e) === bare(p));
      if (base && base.e.replaceAll('\uFE0F', '') !== p.replaceAll('\uFE0F', '')) out.push({ e: p, n: base.n, k: '' }); // in a skin tone
      out.push(base ?? { e: p, n: 'pasted emoji', k: '' });
    }
    return out.filter((it, i) => out.findIndex((x) => x.e === it.e) === i);
  }
  const q = fold(query).trim().replace(/\s+/g, ' '), tokens = split(q);
  if (!tokens.length) return [];
  return items.map((it, i) => [rank(it, q, tokens), i, it]).filter((x) => x[0] >= 0).sort((a, b) => a[0] - b[0] || a[1] - b[1]).map((x) => x[2]);
}

// emoji → name, by their bare spellings: made once for a list
const names = new WeakMap();
/** nameOf(groups, e) → the name of an emoji ('' for one the list doesn't have). */
export function nameOf(groups, e) {
  let m = names.get(groups);
  if (!m) names.set(groups, (m = new Map(groups.flatMap((g) => g.items.map((it) => [bare(it.e), it.n])))));
  return m.get(bare(e)) ?? '';
}

// ---- the recent ones: this browser's ----

export const RECENT_KEY = 'xbin-emoji-recent';
export const RECENT_MAX = 24; // two rows of the widest grid
export function recents(store = globalThis.localStorage) {
  try { const l = JSON.parse(store.getItem(RECENT_KEY) ?? '[]'); return Array.isArray(l) ? l.filter((e, i) => validIcon(e) && l.indexOf(e) === i).slice(0, RECENT_MAX) : []; } catch { return []; }
}
export function remember(e, store = globalThis.localStorage) {
  if (!validIcon(e)) return;
  try { store.setItem(RECENT_KEY, JSON.stringify([e, ...recents(store).filter((x) => x !== e)].slice(0, RECENT_MAX))); } catch { /* storage off: none kept */ }
}

// ---- the grid: sections of rows, each at a place known before it is drawn ----

/** gridOf([{key, label, items}], {cols, row, head}) → {cols, n, height, sections: [{…, at, top, height, rows}]}: at the first cell's number, top and height in px (its heading, head px, on top of its rows). */
export function gridOf(sections, { cols, row, head }) {
  let at = 0, top = 0;
  const out = sections.filter((s) => s.items.length).map((s) => {
    const rows = Math.ceil(s.items.length / cols), hd = s.label ? head : 0;
    const o = { ...s, at, top, head: hd, rows, height: hd + rows * row };
    at += s.items.length; top += o.height;
    return o;
  });
  return { cols, row, n: at, height: top, sections: out };
}
export const sectionOf = (grid, i) => grid.sections.find((s) => i >= s.at && i < s.at + s.items.length) ?? null;
export const itemAt = (grid, i) => { const s = sectionOf(grid, i); return s ? s.items[i - s.at] : null; };
/** boxOf(grid, i) → the cell's row, {top, bottom, head}: px in the scrolled height; head what its section's heading covers. */
export function boxOf(grid, i) {
  const s = sectionOf(grid, i);
  if (!s) return { top: 0, bottom: 0, head: 0 };
  const top = s.top + s.head + Math.floor((i - s.at) / grid.cols) * grid.row;
  return { top, bottom: top + grid.row, head: s.head };
}

/** step(grid, at, key, page) → the cell an arrow (or Page Up/Down, page rows of them; Home, End) goes to from at; up and down keep the column over a heading, and end on a short row's last. */
export function step(grid, at, key, page = 6) {
  const { cols, n } = grid, clamp = (i) => Math.max(0, Math.min(n - 1, i));
  if (!n) return -1;
  if (at < 0) return 0;
  if (key === 'ArrowLeft') return clamp(at - 1);
  if (key === 'ArrowRight') return clamp(at + 1);
  if (key === 'Home') return 0;
  if (key === 'End') return n - 1;
  const rows = grid.sections.flatMap((s) => Array.from({ length: s.rows }, (_, r) => [s.at + r * cols, Math.min(cols, s.items.length - r * cols)]));
  const from = rows.findIndex(([a, len]) => at >= a && at < a + len), col = at - rows[from][0];
  const by = { ArrowUp: -1, ArrowDown: 1, PageUp: -page, PageDown: page }[key] ?? 0;
  const to = Math.max(0, Math.min(rows.length - 1, from + by));
  return to === from ? at : rows[to][0] + Math.min(col, rows[to][1] - 1);
}

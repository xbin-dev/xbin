// model/sheet.js — a sheet of a workbook as a grid (sheet-view.js; the
// answers are GET /runs/{id}/sheet's, D442): where each row and column
// begins, how a cell's own colours read on this page in either theme, how
// far a text runs over the empty cells beside it, and what a copied range is.
// Pure: no DOM, no calls.

/** letters(27): "AA". */
export function letters(c) {
  let s = '';
  for (let n = c; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(65 + ((n - 1) % 26)) + s;
  return s;
}

/**
 * axis(n, def, spans, k, least): n rows (or columns) of def, but for the
 * spans [first, last, size]; k: Excel's pixels to ours, least: the smallest a
 * shown one gets. 0 stays 0: hidden.
 *   start(i)  where i begins     size(i)   its size
 *   at(px)    the one at px      total     all of them
 */
export function axis(n, def, spans = [], k = 1, least = 0) {
  const px = (v) => (v > 0 ? Math.max(least, Math.round(v * k)) : 0);
  const base = px(def), runs = []; // [the first of it, where it begins, the size of each]
  let next = 1, y = 0;
  const add = (to, s) => { if (to < next) return; runs.push([next, y, s]); y += (to - next + 1) * s; next = to + 1; };
  for (const [a, b, v] of spans) { if (a > n) break; add(a - 1, base); add(Math.min(b, n), px(v)); }
  add(n, base);
  const find = (j, v) => { let lo = 0, hi = runs.length - 1; while (lo < hi) { const m = (lo + hi + 1) >> 1; if (runs[m][j] <= v) lo = m; else hi = m - 1; } return runs[lo] || [1, 0, base]; };
  return {
    n, total: y,
    start: (i) => { const [a, at, s] = find(0, i); return at + (i - a) * s; },
    size: (i) => find(0, i)[2],
    at: (p) => { const [a, at, s] = find(1, Math.max(0, p)); return Math.min(Math.max(n, 1), s ? a + Math.floor((Math.max(0, p) - at) / s) : a); },
  };
}

/** step(ax, i, by): the next shown one from i, by steps on (or back); i when there is none. */
export function step(ax, i, by) {
  const d = Math.sign(by);
  let at = i;
  for (let left = Math.abs(by), j = i + d; left > 0 && j >= 1 && j <= ax.n; j += d) if (ax.size(j)) { at = j; left--; }
  return at;
}

// --- colours --------------------------------------------------------------------------------

const parts = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
const css = (c) => `rgb(${c.map(Math.round).join(' ')})`; // theme-ok: a colour of the workbook's own
const light = (c) => { const [r, g, b] = c.map((v) => { const x = v / 255; return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
const contrast = (a, b) => { const x = light(a), y = light(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
const WHITE = [255, 255, 255], BLACK = [0, 0, 0], NIGHT = [21, 22, 28]; // (about the panel of the dark theme)

/** onNight(ink): the ink, lighter until it reads on a dark page. */
function onNight(ink) {
  let c = ink;
  for (let i = 0; i < 12 && contrast(c, NIGHT) < 4.5; i++) c = c.map((v) => v + (255 - v) * 0.2);
  return c;
}

/**
 * colours(look, own): {ink, fill, paper} in CSS for a cell of that look; own:
 * the ink its number format has for this value. '' : the page's own. A cell
 * without a fill has the page's paper, so its ink is one for each theme; on a
 * fill of its own it is the file's, unless it can't be read there. A white
 * fill is paper: a sheet painted white is one without lines.
 */
export function colours(look = {}, own = '') {
  const ink = own || look.c || '';
  if (!look.bg || contrast(parts(look.bg), WHITE) < 1.03) {
    return { fill: '', paper: !!look.bg, ink: ink ? (contrast(parts(ink), WHITE) < 1.6 ? '' : `light-dark(${css(parts(ink))}, ${css(onNight(parts(ink)))})`) : '' };
  }
  const bg = parts(look.bg), best = contrast(BLACK, bg) >= contrast(WHITE, bg) ? BLACK : WHITE;
  return { fill: css(bg), paper: false, ink: css(ink && contrast(parts(ink), bg) >= 2 ? parts(ink) : best) };
}

// --- texts ------------------------------------------------------------------------------------

/** plain(cell, look): a text that may run over what is empty to its right. */
const runs = (cell, look) => !!cell && !!cell.t && !cell.k && !look.w && (!look.h || look.h === 'left');

/**
 * room(row, c, look, cols, last, need): how wide a text in column c may be:
 * its column's width, and that of the empty ones after it while it needs them.
 */
export function room(row, c, look, cols, last, need) {
  let w = cols.size(c);
  if (!runs(row[c - 1], look)) return w;
  for (let k = c + 1; k <= last && w < need; k++) {
    const x = row[k - 1];
    if (x && (x.t || x.s)) break;
    w += cols.size(k);
  }
  return w;
}

/** span(sel): the corners of a selection {r, c, r2, c2} in order. */
export const span = (s) => ({ r1: Math.min(s.r, s.r2), r2: Math.max(s.r, s.r2), c1: Math.min(s.c, s.c2), c2: Math.max(s.c, s.c2) });

/** copied(sel, cell): the range as text a spreadsheet takes: tabs, lines, quotes where a cell has either in it. */
export function copied(sel, cell) {
  const { r1, r2, c1, c2 } = span(sel), out = [];
  if (r1 === r2 && c1 === c2) return (cell(r1, c1) || {}).t || '';
  const say = (t) => (/[\t\n"]/.test(t) ? `"${t.replace(/"/g, '""')}"` : t);
  for (let r = r1; r <= r2; r++) {
    const row = [];
    for (let c = c1; c <= c2; c++) row.push(say((cell(r, c) || {}).t || ''));
    out.push(row.join('\t'));
  }
  return out.join('\n');
}

/** place(sel): "B4", "B4:C9". */
export function place(sel) {
  const { r1, r2, c1, c2 } = span(sel), a = `${letters(c1)}${r1}`;
  return r1 === r2 && c1 === c2 ? a : `${a}:${letters(c2)}${r2}`;
}

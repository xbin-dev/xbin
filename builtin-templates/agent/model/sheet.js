// model/sheet.js — a sheet of a workbook as a grid (sheet-view.js; the
// answers are GET /runs/{id}/sheet's, D442): where each row and column
// begins and where a key goes from one, which merged cells reach where, how a
// cell's own colours read on this page in either theme, how far a text runs
// over the empty cells beside it and what is a figure, which is never cut, what
// there is of the sheet that isn't seen, and what a copied range is. Pure: no
// DOM, no calls.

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
 *   start(i)  where i begins     size(i)      its size
 *   at(px)    the one at px      total        all of them
 *   hidden    how many are       shown(a, z)  how many of a to z aren't
 */
export function axis(n, def, spans = [], k = 1, least = 0) {
  const px = (v) => (v > 0 ? Math.max(least, Math.round(v * k)) : 0);
  const base = px(def), runs = []; // [the first of it, where it begins, the size of each]
  let next = 1, y = 0, hidden = 0;
  const add = (to, s) => { if (to < next) return; runs.push([next, y, s]); y += (to - next + 1) * s; if (!s) hidden += to - next + 1; next = to + 1; };
  for (const [a, b, v] of spans) { if (a > n) break; add(a - 1, base); add(Math.min(b, n), px(v)); }
  add(n, base);
  const find = (j, v) => { let lo = 0, hi = runs.length - 1; while (lo < hi) { const m = (lo + hi + 1) >> 1; if (runs[m][j] <= v) lo = m; else hi = m - 1; } return Math.max(0, lo); };
  const run = (i) => runs[find(0, i)] || [1, 0, base];
  return {
    n, total: y, hidden,
    shown: (a, z) => { let k = 0; for (let j = find(0, a); runs[j] && runs[j][0] <= z; j++) if (runs[j][2]) k += Math.min(z, runs[j + 1] ? runs[j + 1][0] - 1 : n) - Math.max(a, runs[j][0]) + 1; return k; },
    start: (i) => { const [a, at, s] = run(i); return at + (i - a) * s; },
    size: (i) => run(i)[2],
    at: (px) => {
      const p = Math.max(0, px);
      let j = find(1, p);
      while (j > 0 && !runs[j][2]) j--; // (past the last one shown: that one, not a hidden one after it)
      const [a, at, s] = runs[j] || [1, 0, base];
      return s ? Math.min(j + 1 < runs.length ? runs[j + 1][0] - 1 : Math.max(n, 1), a + Math.floor((p - at) / s)) : 1;
    },
  };
}

/**
 * step(ax, i, by): the next shown one from i, by steps on (or back), i itself
 * where there is none; from before the first or past the last, 0 then: none is shown.
 */
export function step(ax, i, by) {
  const d = Math.sign(by);
  let at = i >= 1 && i <= ax.n ? i : 0;
  for (let left = Math.abs(by), j = i + d; left > 0 && j >= 1 && j <= ax.n; j += d) if (ax.size(j)) { at = j; left--; }
  return at;
}

/**
 * leap(ax, i, px, d): where a page of px goes from i, on (1) or back (-1): the
 * last one still whole in it, at least the next. So none is passed over that
 * wasn't in sight, however tall the rows are.
 */
export function leap(ax, i, px, d) {
  const next = step(ax, i, d), end = (r) => ax.start(r) + ax.size(r);
  if (d > 0) {
    const edge = ax.start(i) + px, to = ax.at(edge);
    return Math.max(next, end(to) > edge ? step(ax, to, -1) : to);
  }
  const edge = end(i) - px, to = ax.at(edge);
  return Math.min(next, ax.start(to) < edge ? step(ax, to, 1) : to);
}

// --- merged cells ([column, row, column, row]) -----------------------------------------------

/** reach(merges, a, z): the merged cells over each of the rows a to z: Map(row → [merge]). */
export function reach(merges, a, z) {
  const by = new Map();
  for (const m of merges) for (let r = Math.max(a, m[1]); r <= Math.min(z, m[3]); r++) { const l = by.get(r); if (l) l.push(m); else by.set(r, [m]); }
  return by;
}

/** over(merges, r, c): the merged cell that cell is part of. */
export const over = (merges, r, c) => merges.find((m) => r >= m[1] && r <= m[3] && c >= m[0] && c <= m[2]);

// --- colours --------------------------------------------------------------------------------

const parts = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
const css = (c) => `rgb(${c.map(Math.round).join(' ')})`; // theme-ok: a colour of the workbook's own
const light = (c) => { const [r, g, b] = c.map((v) => { const x = v / 255; return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
const contrast = (a, b) => { const x = light(a), y = light(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
const WHITE = [255, 255, 255], BLACK = [0, 0, 0], NIGHT = [31, 32, 40]; // (the panel of the dark theme: web/theme.css)

/** onIt(bg): the one of black and white that reads better on it. */
const onIt = (bg) => (contrast(BLACK, bg) >= contrast(WHITE, bg) ? BLACK : WHITE);

/**
 * readable(ink, bg, least): the ink, toward that one until it reads on bg. Not that one at once: its hue may be all
 * that says that a number is less than nothing.
 */
function readable(ink, bg, least) {
  const to = onIt(bg);
  let c = ink;
  for (let i = 0; i < 12 && contrast(c, bg) < least; i++) c = c.map((v, j) => v + (to[j] - v) * 0.2);
  return c;
}

/**
 * between(bg): the grey a line has at the edge of that fill on the dark page, to be seen from both: a total has one over
 * it and two under it, and black there would be the page, white the pale fill. White on a fill that isn't pale.
 */
function between(bg) {
  const a = light(bg) + 0.05, b = light(NIGHT) + 0.05, y = Math.sqrt(a * b);
  if (1.05 / a > a / y) return WHITE;
  const v = 255 * (1.055 * (y - 0.05) ** (1 / 2.4) - 0.055);
  return [v, v, v];
}

/**
 * colours(look, own): {ink, fill, paper, line, past} in CSS for a cell of that
 * look; own: the ink its number format has for this value. '' : the page's own.
 * A cell without a fill has the page's paper, so its ink is one for each theme;
 * on a fill of its own it is the file's, as far as it can be read there, and
 * its lines are black as in the file, but in the dark theme what is seen there
 * (between; the page's own ink isn't, on a pale one). past: the ink
 * of what of its text runs on past the fill, over paper. A white fill is paper:
 * a sheet painted white is one without lines.
 */
export function colours(look = {}, own = '') {
  const ink = own || look.c || '', past = ink ? (contrast(parts(ink), WHITE) < 1.6 ? '' : `light-dark(${css(parts(ink))}, ${css(readable(parts(ink), NIGHT, 4.5))})`) : '';
  if (!look.bg || contrast(parts(look.bg), WHITE) < 1.03) return { fill: '', line: '', paper: !!look.bg, ink: past, past };
  const bg = parts(look.bg);
  const line = `light-dark(${css(BLACK)}, ${css(between(bg))})`; // theme-ok: on a fill of the workbook's own
  return { fill: css(bg), line, paper: false, ink: css(ink ? readable(parts(ink), bg, 3) : onIt(bg)), past };
}

// --- texts ------------------------------------------------------------------------------------

/** runs(cell, look): a text that may run over what is empty to its right. */
export const runs = (cell, look) => !!cell && !!cell.t && !cell.k && !look.w && (!look.h || look.h === 'left');

/**
 * figure(cell): what it shows is read as a number: one is never cut, which
 * would make it a smaller one, but shown as #### where it has no room (a text
 * of digits, an account's number, as well).
 */
export const figure = (cell) => cell.k === 'n' || (!cell.k && !cell.q && /^[-+(]?\s*[^\p{L}\d\s]?\s*\d[\d\s.,'’]*[^\p{L}\d]{0,3}$/u.test(cell.t));

/**
 * room(row, c, look, cols, last, need, free): how wide a text in column c may
 * be: its column's width, and that of the empty ones after it while it needs
 * them; after the last one the paper beside the sheet, so much of it.
 */
export function room(row, c, look, cols, last, need, free = 0) {
  let w = cols.size(c);
  if (!runs(row[c - 1], look)) return w;
  for (let k = c + 1; k <= last && w < need; k++) {
    const x = row[k - 1];
    if (x && (x.t || x.s)) return w;
    w += cols.size(k);
  }
  return w < need ? Math.min(need, w + free) : w;
}

// --- what isn't seen -----------------------------------------------------------------------------

/** cut(layout): of which there is more in the file than was read: {rows, cols}; texts: those its cells share break off, and some aren't there. */
export const cut = (l) => { const of = l.cut === true ? 'rows' : l.cut || ''; return { rows: /rows/.test(of), cols: /cols/.test(of), texts: /texts/.test(of) }; };

/**
 * unseen(layout, rows, cols): what there is of a sheet that isn't seen, for
 * the line under it: [{of, icon, say, tip}]. A sheet that is cut says how much
 * of it there is; rows a filter leaves out aren't those somebody hid. (rows,
 * cols: its axes.)
 */
export function unseen(l, rows, cols) {
  const many = (n, one) => `${n.toLocaleString('en')} ${one}${n === 1 ? '' : 's'}`, both = (r, c) => [r, c].filter(Boolean).join(', ');
  const first = (n, one) => (n === 1 ? one : many(n, one)), part = cut(l), out = [];
  if (part.rows || part.cols) out.push({ of: 'cut', icon: '', say: `First ${both(part.rows && first(l.rows, 'row'), part.cols && first(l.cols, 'column'))}`, tip: 'The file has more' });
  if (part.texts) out.push({ of: 'texts', icon: '', say: 'Texts missing', tip: 'The file is damaged: some cells have lost their text' });
  const r = rows.hidden && many(rows.hidden, 'row'), c = cols.hidden && many(cols.hidden, 'column');
  if (r && l.filter) out.push({ of: 'filter', icon: 'filter', say: `${(rows.n - rows.hidden).toLocaleString('en')} of ${many(rows.n, 'row')}`, tip: `A filter leaves out ${r}` }); // (one number alone would be read as that of those it finds)
  if (c || (r && !l.filter)) out.push({ of: 'hidden', icon: 'eye-slash', say: both(!l.filter && r, c), tip: 'Hidden in the workbook' });
  for (const [n, of, icon] of [[l.charts, 'chart', 'chart'], [l.pictures, 'picture', 'photo'], [l.shapes, 'shape', 'maximize'], [l.comments, 'comment', 'chat']]) if (n) out.push({ of, icon, say: String(n), tip: `${many(n, of)} not shown` });
  return out;
}

/** span(sel): the corners of a selection {r, c, r2, c2} in order, and how many cells it has. */
export const span = (s) => {
  const r1 = Math.min(s.r, s.r2), r2 = Math.max(s.r, s.r2), c1 = Math.min(s.c, s.c2), c2 = Math.max(s.c, s.c2);
  return { r1, r2, c1, c2, n: (r2 - r1 + 1) * (c2 - c1 + 1) };
};

/** copied(sel, cell, has): the range as text a spreadsheet takes: tabs, lines, quotes where a cell has either in it; without the rows has(r) leaves out. */
export function copied(sel, cell, has = () => true) {
  const { r1, r2, c1, c2, n } = span(sel), out = [];
  if (n === 1) return (cell(r1, c1) || {}).t || '';
  const say = (t) => (/[\t\n\r"]/.test(t) ? `"${t.replace(/"/g, '""')}"` : t);
  for (let r = r1; r <= r2; r++) {
    if (!has(r)) continue;
    const row = [];
    for (let c = c1; c <= c2; c++) row.push(say((cell(r, c) || {}).t || ''));
    out.push(row.join('\t'));
  }
  return out.join('\n');
}

/** place(sel): "B4", "B4:C9". */
export function place(sel) {
  const { r1, r2, c1, c2, n } = span(sel), a = `${letters(c1)}${r1}`;
  return n === 1 ? a : `${a}:${letters(c2)}${r2}`;
}

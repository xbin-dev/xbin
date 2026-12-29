// sheet-draw.js — the rows of a sheet as they are drawn (sheet-view.js, D442):
// the letters and the numbers, the cells in sight, the frozen rows and columns,
// a row of headings that stays once it is reached, merged cells, texts that run
// on over what is empty beside them, and numbers; and, where the file has more
// than was read, a row or a column after the last one that says so.
//
//   sight(b, g)       what of book b is in sight in the grid g, and where: the
//                     drawing, the keys and the pointer all go by b.view
//   gridTpl(v, b, g)  what stands in the grid
//   wide(v, text, …)  how wide a text is
//
// A cell in frozen columns or rows stays while the rest is scrolled under it,
// so what reaches out of them (a merged cell, a long text) is drawn twice then:
// in the frozen part, cut at its edge, and at its true place in the rest.
//
// A text runs on over the paper beside the sheet, too: how much of that there is
// goes by the texts that were read, and only grows (b.paper).
//
// No number is shown that could be read as another one: where a cell has no room
// for it it is ####, and what of a text is out of sight, or under the frozen
// columns, fades toward there.
import { html, nothing } from '/vendor/lit-all.min.js';
import { colours, figure, letters, reach, room, runs, span, step } from './model/sheet.js';

export const HEAD = 22;   // the letters' row
export const MORE = 22;   // the row, or the column, that says that the file has more of them
const OVER = 4;           // rows drawn past either edge of what is in sight
const TALLEST = 8e6;      // of one element: past some 16 million pixels a browser sets rows unevenly, past 33 it has none
const FAR = 8000;         // how far to the left a text can begin and still reach in (a page has 600 bytes of one)
const PAPER = 2400;       // the most there is beside the sheet: a longer text is cut there (the line over the grid has all of it)
const FIGURE = 7, TEXT = 11; // what a cell needs beside its number, its text: the line, the room at its sides
const LEFT = 5, RIGHT = 6; // that room, at either side (sheet-css.js .shc)
const FADE = 26;          // about three figures: over how much of it a text that goes on out of sight fades

/** pageOf(b, r): the first row of the page row r is on. */
export const pageOf = (b, r) => Math.floor((r - 1) / b.layout.page) * b.layout.page + 1;

// --- how wide a text is ----------------------------------------------------------------------

// By its letters, each measured once for a face. (All figures are as wide as a
// 0 here, which a canvas can't be told: the page says how wide that is, v.digit.)
const faces = new Map(); // a weight and slant, or 'mono' → {font, of: Map(letter → its width)}
let pen = null;
/** forget(): the fonts are others now. */
export const forget = () => faces.clear();

function faceOf(v, name) {
  let f = faces.get(name);
  if (f) return f;
  pen ||= document.createElement('canvas').getContext('2d');
  const nought = (font) => { pen.font = font; return pen.measureText('0').width || 1; };
  const font = name === 'mono' ? `450 ${v.fonts.mono}` : `${name} ${v.fonts.base}`, own = nought(font);
  const digit = name === 'mono' ? own : v.digit * (own / nought(`450 ${v.fonts.base}`));
  faces.set(name, (f = { font, of: new Map([...'0123456789'].map((d) => [d, digit])) }));
  return f;
}

/** wide(v, text, face, most): in pixels, at the size of the grid's own text; no further than most. */
export function wide(v, text, face = '450', most = Infinity) {
  const f = faceOf(v, face);
  let sum = 0;
  for (const ch of text) {
    let one = f.of.get(ch);
    if (one === undefined) { pen.font = f.font; f.of.set(ch, (one = pen.measureText(ch).width)); }
    if ((sum += one) > most) break;
  }
  return sum;
}

// --- where things are ------------------------------------------------------------------------

/**
 * sight(b, g) → b.view: W, H the grid's box; x, y where it is scrolled to (k: a
 * pixel of its bar); fc, fr the last frozen column and row, fixed, froze how much
 * they take; head a row that stays once it is reached (then froze is its height),
 * from where it begins; c0 to c1, r0 to r1 what is in sight of the rest.
 */
export function sight(b, g) {
  const l = b.layout, { rows, cols } = b, W = g ? g.clientWidth : 400, H = g ? g.clientHeight : 400;
  // what is frozen stays in sight only where it leaves room for the rest
  let [fc, fr] = l.freeze || [0, 0];
  fc = Math.min(fc, l.cols); fr = Math.min(fr, l.rows);
  let fixed = fc ? cols.start(fc) + cols.size(fc) : 0, froze = fr ? rows.start(fr) + rows.size(fr) : 0;
  if (b.num + fixed > W * 0.55) fc = fixed = 0;
  if (HEAD + froze > H * 0.5) fr = froze = 0;
  const head = !fr && l.head <= l.rows && rows.size(l.head) && HEAD + rows.size(l.head) <= H * 0.5 ? l.head : 0, from = head ? rows.start(head) : 0;
  // a sheet taller than an element can be: a pixel of the bar stands for k of its own
  const all = HEAD + rows.total + (b.more.rows ? MORE : 0), k = all > TALLEST ? (all - H) / (TALLEST - H) : 1;
  const x = b.back || !g ? b.x : g.scrollLeft, y = b.back || !g ? Math.max(0, Math.min(b.y, all - H)) : g.scrollTop * k;
  if (head && y > from) froze = rows.size(head);
  return (b.view = { W, H, x, y, k, fc, fr, fixed, froze, head, from, all: Math.min(all, TALLEST),
    c0: Math.max(fc + 1, cols.at(x + fixed)), c1: cols.at(x + W - b.num),
    r0: Math.max(fr + 1, rows.at(y + froze) - OVER), r1: Math.min(l.rows, rows.at(y + H - HEAD) + OVER) });
}

// --- how a cell looks --------------------------------------------------------------------------

// (where each of a cell's own lines is, for one of so many px)
const LINE = { t: (px) => `0 ${px}px`, r: (px) => `-${px}px 0`, b: (px) => `0 -${px}px`, l: (px) => `${px}px 0` };

// look: of a style and the ink its number format gives the value; kept: a page of cells has a handful
function look(b, id, own) {
  const key = `${id || ''} ${own || ''}`;
  let x = b.looks.get(key);
  if (x) return x;
  const s = b.styles[id] || {}, c = colours(s, own);
  let st = '', cls = '';
  if (c.fill) { st += `background:${c.fill};`; cls += ' shfl'; } else if (c.paper) cls += ' shpp';
  if (s.b) st += 'font-weight:700;';
  if (s.i) st += 'font-style:italic;';
  if (s.u || s.x) st += `text-decoration:${s.u ? 'underline' : ''} ${s.x ? 'line-through' : ''};`;
  const size = s.z ? +Math.min(2.6, Math.max(0.7, s.z / 11)).toFixed(2) : 1;
  if (s.z) st += `font-size:${size}em;line-height:1.2;`;
  if (s.n) st += s.h === 'right' ? `padding-right:${6 + s.n * 9}px;` : `padding-left:${5 + s.n * 9}px;`;
  if (s.e) st += `box-shadow:${[...s.e].map((e) => `inset ${LINE[e.toLowerCase()](e < 'a' ? 2 : 1)} 0 ${c.line || 'var(--bx-text)'}`).join()},inset -1px -1px 0 var(--shl);`;
  if (s.t) cls += ' shth';
  if (s.v) cls += s.v === 'top' ? ' shvt' : ' shvm';
  const ink = c.ink ? `color:${c.ink};` : '';
  // (a result that may be out of date is muted; only paler on a fill, and in an ink that its number format gives it: a red
  // one may be how it says that it is less than nothing)
  const pale = !!(c.fill || own);
  x = { s, cls, size, st: st + ink, old: pale ? st + ink : st, muted: pale ? ' shold shpale' : ' shold', past: c.fill && [c.ink, c.past || 'var(--bx-text)'], side: (s.n || 0) * 9, face: `${s.i ? 'italic ' : ''}${s.b ? 700 : s.t ? 600 : 450}`,
    across: s.h ? (s.h === 'right' ? ' shnum' : s.h === 'center' ? ' shmid' : '') : null };
  b.looks.set(key, x);
  return x;
}

// long: how much room a text needs, at the size it has, but for that at its sides
const long = (v, x, k) => wide(v, x.t, x.q ? 'mono' : k.face, FAR / k.size) * k.size + k.side;

// paper: how much there is beside the sheet: what the texts that go on past the last column need, of the rows that are
// here (a page of them is looked at once: b.seen). None where the file has more columns: what is there isn't known
function paper(v, b) {
  if (b.more.cols) return 0;
  for (const [from, page] of b.pages) {
    if (!page || b.seen.has(page)) continue;
    b.seen.add(page);
    const merged = reach(b.merges, from, from + page.length - 1);
    for (let i = 0; i < page.length; i++) {
      const row = page[i] || [], r = from + i;
      let c = row.length;
      while (c && !(row[c - 1] && (row[c - 1].t || row[c - 1].s))) c--;
      const x = row[c - 1], k = x && x.t && look(b, x.s, x.c);
      if (!k || !runs(x, k.s) || !b.rows.size(r) || !b.cols.size(c) || (merged.get(r) || []).some((q) => c >= q[0] && c <= q[2])) continue;
      b.paper = Math.min(PAPER, Math.max(b.paper, b.cols.start(c) + long(v, x, k) + TEXT - b.cols.total));
    }
  }
  return b.paper;
}

// --- the grid ----------------------------------------------------------------------------------

export function gridTpl(v, b, g) {
  const l = b.layout, { rows, cols } = b, s = sight(b, g), { fc, fr, fixed, froze, c0, c1, r0, r1 } = s, beside = paper(v, b);
  const right = s.x > 0, down = s.y > 0; // is it scrolled?
  const up = HEAD + s.y / s.k - s.y;     // where the first row stands
  const sel = span(b.sel), one = sel.n === 1;
  const merged = new Map([...reach(b.merges, 1, fr), ...reach(b.merges, r0, r1)]);
  const shown = (ax, i) => (ax.size(i) ? i : step(ax, i, 1));
  const those = (ax, a, z) => { const out = []; for (let i = a; i <= z; i++) if (ax.size(i)) out.push(i); return out; };

  // slots: what is in sight, each at a place in the page that goes by its number: scrolled, what comes takes the
  // elements of what went, and none of the others is touched. n: how many places (never fewer than there were); first: the
  // first of them all, so that they stand in their order while nothing is scrolled
  const slots = (list, n, first, fn) => { const out = Array(n).fill(nothing); for (const i of list) out[(i - first) % n] = fn(i); return out; };
  const across = b.across = Math.max(b.across || 1, c1 - c0 + 1), all = those(rows, r0, r1).filter((r) => r !== s.head), many = r1 - r0 + 1;
  const downward = many < 400 ? (b.downward = Math.max(b.downward || 1, many)) : 0; // (0: most of them are hidden; those shown, in their order)

  // hashes: what a number that has no room is shown as, as a spreadsheet does: cut, it would read as a smaller one
  const hashes = (w, k) => '#'.repeat(Math.max(1, Math.floor((w - TEXT - k.side) / (wide(v, '#', k.face) * k.size))));

  let run = 0; // to where the text of a cell before runs on: there are no lines under it, as in a spreadsheet

  // cellTpl: cell r, c, holding x (null: nothing).
  //   at.x, at.w          its left edge and its width
  //   at.row              the cells of its row: its text may run on over them
  //   at.edge             …but no further: the edge of what is frozen
  //   at.over, y, h, cut  it is merged, over the rows under it too
  //   at.twin             it is drawn in the frozen part already
  //   at.free             nothing of what is frozen cuts it off: it goes on as far as the grid does
  function cellTpl(x, r, c, at) {
    const k = look(b, x && x.s, x && x.c), { w } = at, inside = r >= sel.r1 && r <= sel.r2 && c >= sel.c1 && c <= sel.c2, on = r === b.sel.r && c === b.sel.c;
    const across = k.across ?? (x && x.k === 'n' ? ' shnum' : x && x.k === 'c' ? ' shmid' : '');
    let text = x ? x.t : '', far = w, most = 0, cls = `shc${k.cls}${across}`, tip = nothing, own = ''; // (far: where its text ends; most: how much room that is; own: its style)
    if (text) {
      let num = x.k === 'n' || (k.s.w && figure(x)); // (one doesn't wrap: half of it would be on another line)
      const wraps = k.s.w && !num;
      if (!wraps && text.includes('\n')) text = text.replace(/\s*\n\s*/g, ' '); // (a cell that doesn't wrap has one line)
      const all = wraps ? 0 : long(v, x, k);
      if (all + (num ? FIGURE : TEXT) > w) {
        if (at.row && runs(x, k.s)) far = room(at.row, c, k.s, cols, l.cols, all + TEXT, beside);
        const cut = at.edge && far > at.edge;
        if (cut) far = at.edge;
        num ||= far < all + TEXT && figure(x);
        if (num) { far = w; if (all + FIGURE > w) { tip = text; text = hashes(w, k); } } else if (cut) { cls += ' shcut'; most = far - 6; }
      }
      cls += num ? ' shfig' : wraps ? ' shwr' : far > w ? ' shov' : '';
      run = far > w ? at.x + far : 0;
      if (far > w) most ||= far - TEXT + 1;
      if (most) own = `max-width:${most}px;`;
      // (past its cell's fill it is on paper, where its ink there may not be seen: white, or black in the dark theme)
      if (far > w && k.past) own += `color:transparent;background:linear-gradient(to right,${k.past[0]} ${w - LEFT - k.side}px,${k.past[1]} 0);-webkit-background-clip:text;background-clip:text;`;
      if (at.free && tip === nothing) own += fading(at, c <= fc, across, k.side, wraps ? Math.min(w - TEXT, wide(v, text, k.face, w / k.size) * k.size) : Math.min(all - k.side, num ? all : most || w - TEXT - k.side));
      if (x.q) cls += ' shno'; else if (x.e === 'o') cls += k.muted;
    }
    if (at.x + w < run) cls += ' shund';
    if (at.wait) cls += ' shwait';
    if (inside && !one) cls += ' shin';
    if (on) cls += ' shat';
    return html`<div class=${cls} role=${at.twin || b.ghost ? 'presentation' : 'gridcell'} aria-hidden=${at.twin ? 'true' : nothing} id=${on && !at.twin ? `${v.id}-${r}-${c}` : nothing}
      aria-colindex=${c} aria-colspan=${at.over ? at.over[2] - at.over[0] + 1 : nothing} aria-rowspan=${at.over ? at.over[3] - at.over[1] + 1 : nothing}
      aria-selected=${inside ? 'true' : 'false'} aria-label=${tip} data-tip=${tip} data-r=${b.ghost ? nothing : r} data-c=${b.ghost ? nothing : c}
      style=${`left:${at.x}px;width:${w}px;${at.over ? `top:${at.y}px;height:${at.h}px;${at.cut}` : ''}${x && x.e === 'o' ? k.old : k.st}`}>${text ? html`<span dir="auto" style=${own || nothing}>${text}</span>` : nothing}</div>`;
  }

  // fading: a text (so long, in a cell at.x, at.w) that goes on out of sight fades there: cut clean, what is left of a
  // number would read as another one. begun: the frozen part shows how it begins
  function fading({ x, w }, begun, across, side, long) {
    const begins = across === ' shnum' ? w - RIGHT - side - long : across ? (w + LEFT - RIGHT - long) / 2 : LEFT + side;
    const from = begun ? 0 : s.x + b.num + fixed - x - begins, to = s.x + s.W - x - begins; // what of it is in sight
    if ((from <= 1 && to >= long - 1) || from >= long || to <= 0) return '';
    const on = 'var(--bx-text)'; // (any colour that is one: its own may be none, above)
    return `mask-image:linear-gradient(to right,${from > 1 ? `transparent ${from}px,${on} ${from + FADE}px` : `${on} 0`},${to < long - 1 ? `${on} ${to - FADE}px,transparent ${to}px` : `${on} 100%`})`;
  }

  // lead: the column, left of the first in sight, whose text runs on into it
  function lead(cells, r, first) {
    const edge = cols.start(first), m = merged.get(r);
    for (let c = first - 1; c > 0 && edge - cols.start(c) < FAR; c--) {
      const x = cells[c - 1];
      if (!x || !(x.t || x.s)) continue;
      const k = look(b, x.s, x.c);
      if (!cols.size(c) || !runs(x, k.s) || figure(x) || (m && m.some((q) => c >= q[0] && c <= q[2]))) return 0; // (the end of a number would be another number)
      return cols.start(c) + room(cells, c, k.s, cols, l.cols, long(v, x, k) + TEXT, beside) > edge ? c : 0;
    }
    return 0;
  }

  // mergedTpl: merged cell q, which begins at row, column of a part: all of it, at its place, cut at the edge of what is frozen
  //   still, top  the part is in the frozen columns, in the frozen rows
  function mergedTpl(q, row, still, top, waits) {
    const [c, r] = q, page = b.pages.get(pageOf(b, r)), c2 = Math.min(q[2], l.cols), r2 = Math.min(q[3], l.rows), x = cols.start(c), y = rows.start(r);
    let cell = page ? (page[r - pageOf(b, r)] || [])[c - 1] : null, w = cols.start(c2) + cols.size(c2) - x;
    let under = right && c <= fc ? Math.max(0, x + w - fixed) : 0; // how much of it is right of the frozen columns
    const h = rows.start(r2) + rows.size(r2) - y, below = top && down ? Math.max(0, y + h - froze) : 0;
    // (a number is whole in the frozen part, or #### there: not one half here and one there)
    if (under && cell && figure(cell)) { if (still) { w -= under; under = 0; } else cell = { ...cell, t: '' }; }
    return cellTpl(cell, r, c, { x: b.num + x, w, y: y - rows.start(row), h, over: q, wait: !page && waits, twin: (!still && c <= fc) || (!top && r <= fr), free: !still || !right,
      cut: (still && under) || below ? `clip-path:inset(0 ${still ? under : 0}px ${below}px 0);` : '' });
  }

  // rowTpl: row r of the part of rows first to last (the frozen ones, or the rest; the row of headings is one by itself)
  function rowTpl(r, first, last) {
    const page = b.pages.get(pageOf(b, r)), cells = page ? page[r - pageOf(b, r)] || [] : null, m = merged.get(r), top = r <= fr, head = r === s.head;
    let deep = false; // does a cell of the frozen columns reach into the rows under this one?
    const part = (a, z, still) => {
      if (still || right) run = 0;
      const n = still ? z : across, base = still ? 1 : fc + 1, out = Array(n + 1).fill(nothing), from = !still && right && cells ? lead(cells, r, a) : 0;
      if (from) out[n] = cellTpl(cells[from - 1], r, from, { x: b.num + cols.start(from), w: cols.size(from), row: cells, twin: from <= fc, free: true });
      for (let c = a; c <= z; c++) {
        if (!cols.size(c)) continue;
        const q = m && m.find((x) => c >= x[0] && c <= x[2]);
        if (!q) out[(c - base) % n] = cellTpl(cells && cells[c - 1], r, c, { x: b.num + cols.start(c), w: cols.size(c), row: cells, edge: still && right ? fixed - cols.start(c) : 0, free: !still || !right });
        // a merged one is drawn once in each part it reaches into, by the first of its rows and columns shown there; while
        // nothing is scrolled the part it begins in has it alone
        else if (c === shown(cols, Math.max(q[0], a)) && r === shown(rows, Math.max(q[1], first)) && (still || right || q[0] > fc) && (top || down || q[1] > fr)) {
          if (still && q[3] > r) deep = true;
          out[(c - base) % n] = mergedTpl(q, r, still, top, !!cells);
        }
      }
      return out;
    };
    const still = part(1, fc, true);
    return html`<div class="shrow ${cells ? '' : 'shwait'} ${head && froze ? 'shfz' : ''}" role="row" aria-rowindex=${r} style=${`top:${head ? HEAD : (top ? HEAD : up) + rows.start(r)}px;height:${rows.size(r)}px`}>
      <div class="shfix ${fc ? 'shfz' : ''}" role="presentation" style=${`width:${b.num + fixed}px${deep ? `;z-index:${3 + last - r}` : ''}`}><div class="shn ${r >= sel.r1 && r <= sel.r2 ? 'shon' : ''}" role="rowheader" data-n=${r} style=${`width:${b.num}px`}>${r}</div>${still}</div>${part(c0, c1, false)}</div>`;
  }

  const letter = (c) => html`<div class="shl ${c >= sel.c1 && c <= sel.c2 ? 'shon' : ''}" role="columnheader" data-l=${c} style=${`left:${b.num + cols.start(c)}px;width:${cols.size(c)}px;height:${HEAD}px`}>${letters(c)}</div>`;
  // after the last row or column that was read, where the file has more of them: one with dots for its number or letter
  const dots = html`<bx-icon name="ellipsis"></bx-icon>`, after = `left:${b.num + cols.total}px;width:${MORE}px`, tipC = 'The file has more columns';
  const band = b.more.cols ? html`<div class="shrest" role="presentation" data-tip=${tipC} style=${`${after};top:${HEAD}px;bottom:0`}></div>` : nothing;
  // (what the row of headings stands in reaches from its place to the end: not farther than need be where that is too long for an element)
  const top = s.k > 1 ? Math.max(up + s.from, s.y / s.k - 1e5) : up + s.from;
  return html`<div class="shall" role="presentation" style=${`width:${b.num + cols.total + (b.more.cols ? MORE : beside)}px;height:${s.all}px`}>
    <div class="shtop ${fr ? 'shfz' : ''}" role="presentation" style=${`height:${HEAD + (fr ? froze : 0)}px`}>
      <div class="shrow" role="row" style=${`top:0;height:${HEAD}px`}><div class="shfix ${fc ? 'shfz' : ''}" role="presentation" style=${`width:${b.num + fixed}px`}><div class="shn" style=${`width:${b.num}px`}></div>${those(cols, 1, fc).map(letter)}</div>${slots(those(cols, c0, c1), across, fc + 1, letter)}${b.more.cols ? html`<div class="shl shrest" role="presentation" data-tip=${tipC} style=${`${after};height:${HEAD}px`}>${dots}</div>` : nothing}</div>
      ${those(rows, 1, fr).map((r) => rowTpl(r, 1, fr))}${band}
    </div>
    ${s.head ? html`<div class="shhead" role="presentation" style=${`top:${top}px`}>${rowTpl(s.head, s.head, s.head)}</div>` : nothing}
    ${downward ? slots(all, downward, fr + 1, (r) => rowTpl(r, r0, r1)) : all.map((r) => rowTpl(r, r0, r1))}
    ${b.more.rows && s.y + s.H > HEAD + rows.total - OVER * MORE ? html`<div class="shrow shrest" role="presentation" data-tip="The file has more rows" style=${`top:${up + rows.total}px;height:${MORE}px`}><div class="shfix" role="presentation" style=${`width:${b.num}px`}><div class="shn" style=${`width:${b.num}px`}>${dots}</div></div></div>` : nothing}${band}</div>`;
}

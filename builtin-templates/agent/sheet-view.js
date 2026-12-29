// sheet-view.js — a workbook as its sheets, to look at (D442): a grid with
// the letters and numbers a spreadsheet has, the value of the cell you are on
// over it, the sheets as tabs under it. Used by file-view.js, in the panel
// This conversation and in the pane beside the chat.
//
// A sheet may have hundreds of thousands of rows: only those in sight are
// drawn, and only those near are asked for, a page of rows at a time
// (GET /runs/{id}/sheet, _backend/sheet_http.go). Where everything stands is
// known from the first answer (model/sheet.js axis), so nothing moves when
// the rest arrives.
//
// ↑ ↓ ← →, Page Up and Down, Home and End go from cell to cell, Shift (or a
// drag) makes a range, Ctrl/⌘+C copies it as a spreadsheet takes it.
//
//   makeSheet(ask) → {el, load(), close()}
//     ask({sheet?, from?, cell?}) → the route's answer; load: (again) from the
//     start, keeping the sheet and the place
import { html, nothing, render, repeat } from '/vendor/lit-all.min.js';
import { said } from './model/file-views.js';
import { axis, colours, copied, letters, place, room, span, step } from './model/sheet.js';

export const SHEET_CSS = `
.shv { flex: 1; min-height: 0; min-width: 0; display: flex; flex-direction: column; background: var(--bx-panel); color: var(--bx-text); }
.shbar { flex: none; position: relative; z-index: 5; display: flex; align-items: flex-start; gap: 12px; height: 28px; box-sizing: border-box; padding: 5px 12px 0; border-top: 1px solid var(--bx-border); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.shbar b { flex: none; min-width: 2.4em; font-weight: 600; color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.shval { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; user-select: text; }
.shbar.open .shval { position: absolute; top: 0; left: 0; right: 0; max-height: 40vh; overflow: auto; padding: 5px 40px 8px 12px; background: var(--bx-panel); border-bottom: 1px solid var(--bx-border-strong); box-shadow: var(--bx-shadow-pop); white-space: pre-wrap; overflow-wrap: anywhere; }
.bx .shbar .shmore { flex: none; position: relative; z-index: 1; width: 24px; height: 22px; min-height: 0; margin: -2px -6px 0 0; padding: 0; border: 0; background: none; color: var(--bx-muted); cursor: pointer; }
.bx .shbar .shmore:hover { color: var(--bx-text); background: var(--bx-hover); }
.shval.fx { font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
.shbar .shex { flex: none; color: var(--bx-muted); font-variant-numeric: tabular-nums; }
.shgrid { flex: 1; min-height: 0; overflow: auto; position: relative; outline: none; border-top: 1px solid var(--bx-border); font: var(--bx-font-meta); letter-spacing: 0; font-variant-numeric: tabular-nums; cursor: cell; user-select: none; overscroll-behavior: contain; --shl: var(--bx-border); }
.shall { position: relative; }
.shtop { position: sticky; top: 0; z-index: 4; background: var(--bx-panel); }
.shtop.fz { box-shadow: 0 1px 0 var(--bx-border-strong); }
.shrow { position: absolute; left: 0; right: 0; }
.shfix { position: sticky; left: 0; z-index: 2; height: 100%; background: var(--bx-panel); }
.shfix.up { z-index: 3; } /* (a merged cell of it reaches into the rows under it) */
.shfix.fz { box-shadow: 1px 0 0 var(--bx-border-strong); }
.shl, .shn { position: absolute; top: 0; box-sizing: border-box; height: 100%; display: flex; align-items: center; justify-content: center; background: var(--bx-panel-2); color: var(--bx-muted); border-right: 1px solid var(--bx-border); border-bottom: 1px solid var(--bx-border); overflow: hidden; }
.shn { left: 0; justify-content: flex-end; padding-right: 6px; }
.shl.on, .shn.on { background: var(--bx-selection); color: var(--bx-selection-text); }
.shc { position: absolute; top: 0; box-sizing: border-box; height: 100%; padding: 1px 5px; display: flex; align-items: flex-end; overflow: hidden; border: 0 solid transparent; border-right: 1px solid var(--shl); border-bottom: 1px solid var(--shl); }
.shgrid.plain { --shl: transparent; }
.shc > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: pre; }
.shc.w > span { white-space: pre-wrap; overflow-wrap: anywhere; text-overflow: clip; max-height: 100%; }
.shc.n { justify-content: flex-end; } .shc.c { justify-content: center; text-align: center; }
.shc.vt { align-items: flex-start; } .shc.vm { align-items: center; }
.shc.run { overflow: visible; z-index: 1; } .shc.run > span { flex: none; }
.shc.run:not(.fl):not(.th) > span { background: var(--bx-panel); }
.shc.th { background: var(--bx-panel-2); font-weight: 600; }
.shc.pp { background: var(--bx-panel); }
.shc.pp, .shc.fl { border-right-color: transparent; border-bottom-color: transparent; }
.shc.no { color: var(--bx-muted); font-family: var(--bx-mono); font-size: var(--bx-mono-size); letter-spacing: var(--bx-tracking-code); }
.shc.in::before { content: ''; position: absolute; inset: 0 -1px -1px 0; background: color-mix(in srgb, var(--bx-accent) 14%, transparent); pointer-events: none; }
.shc.at { z-index: 1; } .shc.at::after { content: ''; position: absolute; inset: 0; border: 2px solid var(--bx-border-strong); pointer-events: none; }
.shgrid:focus-visible .shc.at::after, .shgrid:focus .shc.at::after { border-color: var(--bx-accent); }
.shrow.wait .shc::before { content: ''; align-self: center; height: 8px; width: 60%; background: var(--bx-hover); }
.shfoot { flex: none; display: flex; align-items: stretch; min-height: 28px; border-top: 1px solid var(--bx-border); }
.shtabs { flex: 1; min-width: 0; display: flex; overflow-x: auto; scrollbar-width: none; } .shtabs::-webkit-scrollbar { display: none; }
.bx .shtab { flex: none; display: inline-flex; align-items: center; gap: 6px; max-width: 220px; min-height: 28px; padding: 0 12px; border: 0; border-right: 1px solid var(--bx-border); border-bottom: 2px solid transparent; border-radius: 0; background: none; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); cursor: pointer; }
.shtab > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bx .shtab:hover { background: var(--bx-hover); color: var(--bx-text); }
.bx .shtab[aria-selected=true] { color: var(--bx-text); font-weight: 600; border-bottom-color: var(--bx-accent); }
.shleft { flex: none; display: flex; align-items: center; gap: 12px; padding: 0 12px; color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); font-variant-numeric: tabular-nums; }
.shleft > span { display: inline-flex; align-items: center; gap: 4px; }
.shsay { flex: 1; display: flex; align-items: center; justify-content: center; padding: 24px; color: var(--bx-muted); text-align: center; border-top: 1px solid var(--bx-border); }
`;

const HEAD = 22;      // the letters' row
const OVER = 4;       // rows drawn past either edge of what is in sight
const NEAR = 60;      // rows from the next page when it is asked for
const PAGES = 48;     // pages of rows kept of one sheet
const AT_ONCE = 3;    // pages asked for at once
const ROW_K = 1.1;    // Excel's pixels to ours, down: its rows are for a font of 11 points
const plural = (n, one) => `${n} ${one}${n === 1 ? '' : 's'}`;

let digit = 0; // how wide a digit is here: a column's width is told in those of Excel's font, 7 pixels each
function digitWidth(el) {
  if (digit) return digit;
  const x = document.createElement('canvas').getContext('2d'), s = getComputedStyle(el);
  if (!s.fontSize || !el.isConnected) return 7.5;
  x.font = `${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
  return (digit = Math.min(12, Math.max(6, x.measureText('0000000000').width / 10)));
}

export function makeSheet(ask) {
  const el = document.createElement('div');
  el.className = 'shv';
  let sheets = null, at = 0;      // the workbook's sheets, the one shown
  let books = new Map();          // sheet → {layout, rows, cols, num, pages: Map(first row → cells | null: asked for), styles, sel, x, y}
  let err = '', gen = 0, asking = 0, frame = 0, dead = false, whole = null, wide = false;
  const cur = () => books.get(at);

  async function load() {
    const g = ++gen, was = cur(), name = sheets && sheets[at] && sheets[at].name;
    try {
      let p = await ask(name ? { sheet: at } : {});
      if (g !== gen) return;
      if (name && (!p.sheets[at] || p.sheets[at].name !== name)) { // (the sheets are others now)
        const i = p.sheets.findIndex((s) => s.name === name);
        p = await ask(i >= 0 ? { sheet: i } : {});
        if (g !== gen) return;
      }
      sheets = p.sheets; at = p.sheet; err = '';
      books = new Map();
      take(p, was && name === sheets[at].name ? was : null);
    } catch (e) { if (g !== gen) return; err = said(e); sheets = sheets || []; }
    draw();
  }

  // take: a sheet's first answer; was: the same sheet before the file changed (its place is kept)
  function take(p, was) {
    const l = p.layout, k = Math.max(1, digitWidth(el) / 7);
    const b = { layout: l, rows: axis(l.rows, l.height, l.heights, ROW_K, 20), cols: axis(l.cols, l.width, l.widths, k), num: Math.ceil(String(l.rows || 1).length * digitWidth(el)) + 14,
      pages: new Map([[1, p.cells]]), styles: p.styles || {}, css: new Map(), x: was ? was.x : 0, y: was ? was.y : 0 };
    const s = was && was.sel;
    b.sel = s && s.r <= l.rows && s.c <= l.cols ? s : { r: step(b.rows, 0, 1) || 1, c: step(b.cols, 0, 1) || 1 };
    b.sel.r2 = b.sel.r2 && b.sel.r2 <= l.rows ? b.sel.r2 : b.sel.r; b.sel.c2 = b.sel.c2 && b.sel.c2 <= l.cols ? b.sel.c2 : b.sel.c;
    b.under = new Map(); // merged cells by the rows they reach into
    for (const m of l.merges || []) for (let r = m[1]; r <= Math.min(m[3], l.rows, m[1] + 2000); r++) (b.under.get(r) || b.under.set(r, []).get(r)).push(m);
    books.set(p.sheet, b);
    b.back = true; // the place it is to be scrolled to
  }

  async function go(i) {
    at = i; whole = null; err = '';
    if (books.has(i)) { cur().back = true; draw(); return; }
    draw();
    const g = gen;
    try { const p = await ask({ sheet: i }); if (g === gen) take(p, null); } catch (e) { if (g === gen && at === i) err = said(e); }
    if (g === gen) draw();
  }

  const cellAt = (r, c) => { const b = cur(), n = b.layout.page, from = Math.floor((r - 1) / n) * n + 1, p = b.pages.get(from); return p && p[r - from] ? p[r - from][c - 1] || null : null; };
  const grid = () => el.querySelector('.shgrid');

  // want: the pages rows a to z are on, and the next once it is near
  function want(b, a, z) {
    const n = b.layout.page, i = at, g = gen;
    const first = Math.floor((a - 1) / n) * n + 1;
    for (let from = first; from <= Math.min(b.layout.rows, z + NEAR); from += n) {
      if (b.pages.has(from) || asking >= AT_ONCE) continue;
      asking++;
      b.pages.set(from, null);
      ask({ sheet: i, from }).then((p) => { if (g === gen) { b.pages.set(from, p.cells); Object.assign(b.styles, p.styles); } }, () => { setTimeout(() => { b.pages.delete(from); redraw(); }, 1500); })
        .finally(() => { asking--; if (g === gen) redraw(); });
    }
    if (b.pages.size > PAGES) {
      const far = [...b.pages].filter(([, p]) => p).sort(([x], [y]) => Math.abs(y - a) - Math.abs(x - a));
      for (const [from] of far.slice(0, b.pages.size - PAGES)) b.pages.delete(from);
    }
  }

  // (where it is scrolled to is kept here: a grid taken out of the page and put back is at its start again)
  const scrolled = (e) => { const b = cur(); if (b && !b.back && e.currentTarget.clientHeight) { b.x = e.currentTarget.scrollLeft; b.y = e.currentTarget.scrollTop; } redraw(); };
  const redraw = () => { if (!frame && !dead) frame = requestAnimationFrame(() => { frame = 0; draw(); }); };

  // --- drawing ------------------------------------------------------------------------------------

  function look(b, id, own) {
    const key = `${id || ''} ${own || ''}`;
    let x = b.css.get(key);
    if (x) return x;
    const s = b.styles[id] || {}, c = colours(s, own);
    let st = '', cls = '';
    if (c.fill) { st += `background:${c.fill};`; cls += ' fl'; } else if (c.paper) cls += ' pp';
    if (c.ink) st += `color:${c.ink};`;
    if (s.b) st += 'font-weight:700;';
    if (s.i) st += 'font-style:italic;';
    if (s.u || s.x) st += `text-decoration:${s.u ? 'underline' : ''} ${s.x ? 'line-through' : ''};`;
    if (s.z) st += `font-size:${Math.min(2.6, Math.max(0.7, s.z / 11)).toFixed(2)}em;line-height:1.2;`;
    if (s.n) st += `padding-${s.h === 'right' ? 'right' : 'left'}:${5 + s.n * 9}px;`;
    for (const e of s.e || '') st += `border-${{ t: 'top', r: 'right', b: 'bottom', l: 'left' }[e.toLowerCase()]}:${e < 'a' ? 2 : 1}px solid var(--bx-text);`;
    if (s.w) cls += ' w';
    if (s.t) cls += ' th';
    if (s.v) cls += s.v === 'top' ? ' vt' : ' vm';
    b.css.set(key, (x = { st, cls, s, h: s.h === 'right' ? ' n' : s.h === 'center' ? ' c' : '', own: !!s.h }));
    return x;
  }

  function cellTpl(b, row, r, c, cells, o) {
    const x = cells && cells[c - 1], l = look(b, x && x.s, x && x.c);
    const w = o.w || b.cols.size(c), text = x ? x.t : '';
    const need = text ? text.length * digitWidth(el) * (l.s.z ? l.s.z / 11 : 1) + 12 : 0;
    const wide = o.w ? w : text && o.run && need > w ? room(cells, c, l.s, b.cols, b.layout.cols, need) : w;
    const sel = o.sel, inSel = r >= sel.r1 && r <= sel.r2 && c >= sel.c1 && c <= sel.c2, active = r === b.sel.r && c === b.sel.c;
    const cls = `shc${l.cls}${l.own ? l.h : x && x.k === 'n' ? ' n' : x && x.k === 'c' ? ' c' : ''}${wide > w ? ' run' : ''}${x && x.q ? ' no' : ''}${inSel && !o.one ? ' in' : ''}${active ? ' at' : ''}`;
    return html`<div class=${cls} role="gridcell" aria-colindex=${c} aria-selected=${inSel ? 'true' : 'false'} data-r=${r} data-c=${c}
      style=${`left:${o.x}px;width:${w}px;${o.h ? `top:${o.y}px;height:${o.h}px;` : ''}${l.st}`}>${text ? html`<span dir="auto" style=${wide > w ? `max-width:${wide - 10}px` : nothing}>${text}</span>` : nothing}</div>`;
  }

  // rowTpl: row r; c0 to c1: the columns in sight; fc: the frozen ones; first, frow: of the rows drawn in this part
  function rowTpl(b, r, top, o) {
    const n = b.layout.page, from = Math.floor((r - 1) / n) * n + 1, p = b.pages.get(from), cells = p ? p[r - from] || [] : null;
    const under = b.under.get(r);
    let up = false;
    const part = (a, z, first) => {
      const out = [];
      for (let c = a; c <= z; c++) {
        if (!b.cols.size(c)) continue;
        const m = under && under.find((q) => c >= q[0] && c <= q[2]);
        if (!m) { out.push(cellTpl(b, r, r, c, cells, { ...o, x: b.num + b.cols.start(c), run: !o.moved || first !== 1 })); continue; }
        // a merged cell is drawn once: by the first of its rows and columns drawn here. One that begins in the
        // frozen columns is theirs, but once the rest is scrolled: then it is both's, cut where the frozen ones end
        if (c !== Math.max(m[0], a) || r !== Math.max(m[1], o.first) || (first !== 1 && m[0] <= o.fc && !o.moved)) continue;
        if (first === 1 && m[3] > r) up = true;
        const own = b.pages.get(Math.floor((m[1] - 1) / n) * n + 1), src = own ? own[(m[1] - 1) % n] || [] : null, z3 = Math.min(m[3], b.layout.rows);
        out.push(cellTpl(b, r, m[1], m[0], src, { ...o, x: b.num + b.cols.start(m[0]), y: b.rows.start(m[1]) - b.rows.start(r), w: (first === 1 && o.moved ? Math.min(o.fixed, b.cols.start(m[2]) + b.cols.size(m[2])) : b.cols.start(m[2]) + b.cols.size(m[2])) - b.cols.start(m[0]), h: b.rows.start(z3) + b.rows.size(z3) - b.rows.start(m[1]) }));
      }
      return out;
    };
    const froze = part(1, o.fc, 1);
    return html`<div class="shrow ${cells ? '' : 'wait'}" role="row" aria-rowindex=${r} style=${`top:${top}px;height:${b.rows.size(r)}px`}>
      <div class="shfix ${o.fc ? 'fz' : ''} ${up ? 'up' : ''}" style=${`width:${b.num + o.fixed}px`}><div class="shn ${r >= o.sel.r1 && r <= o.sel.r2 ? 'on' : ''}" role="rowheader" data-n=${r} style=${`width:${b.num}px`}>${r}</div>${froze}</div>${part(Math.max(o.c0, o.fc + 1), o.c1, 2)}</div>`;
  }

  function gridTpl(b, g) {
    const l = b.layout, W = g ? g.clientWidth : 400, H = g ? g.clientHeight : 400, y = b.back ? b.y : g ? g.scrollTop : 0, x = b.back ? b.x : g ? g.scrollLeft : 0;
    // what is frozen stays in sight only where it leaves room for the rest
    let [fc, fr] = l.freeze || [0, 0];
    const wide = fc ? b.cols.start(Math.min(fc, l.cols)) + b.cols.size(Math.min(fc, l.cols)) : 0, tall = fr ? b.rows.start(Math.min(fr, l.rows)) + b.rows.size(Math.min(fr, l.rows)) : 0;
    if (b.num + wide > W * 0.55) fc = 0;
    if (HEAD + tall > H * 0.5) fr = 0;
    fc = Math.min(fc, l.cols); fr = Math.min(fr, l.rows);
    const fixed = fc ? wide : 0, froze = fr ? tall : 0;
    const c0 = b.cols.at(x + fixed), c1 = b.cols.at(x + W - b.num), r0 = Math.max(fr + 1, b.rows.at(y + froze) - OVER), r1 = Math.min(l.rows, b.rows.at(y + H - HEAD) + OVER);
    b.view = { c0, c1, r0, r1, fixed, froze, H, W };
    const sel = span(b.sel), o = { sel, one: sel.r1 === sel.r2 && sel.c1 === sel.c2, c0, c1, fc, fixed, moved: x > 0 };
    const rowsOf = (a, z, up) => { const out = []; for (let r = a; r <= z; r++) if (b.rows.size(r)) out.push([r, up + b.rows.start(r)]); return out; };
    if (l.rows) { want(b, Math.max(1, b.rows.at(y + froze)), Math.max(1, b.rows.at(y + H))); }
    const colsOf = (a, z) => { const out = []; for (let c = a; c <= z; c++) if (b.cols.size(c)) out.push(c); return out; };
    const letter = (c) => html`<div class="shl ${c >= sel.c1 && c <= sel.c2 ? 'on' : ''}" role="columnheader" data-l=${c} style=${`left:${b.num + b.cols.start(c)}px;width:${b.cols.size(c)}px;height:${HEAD}px`}>${letters(c)}</div>`;
    return html`<div class="shall" style=${`width:${b.num + b.cols.total}px;height:${HEAD + b.rows.total}px`}>
      <div class="shtop ${fr ? 'fz' : ''}" style=${`height:${HEAD + froze}px`}>
        <div class="shrow" role="row" style=${`top:0;height:${HEAD}px`}><div class="shfix ${fc ? 'fz' : ''}" style=${`width:${b.num + fixed}px`}><div class="shn" style=${`width:${b.num}px`}></div>${colsOf(1, fc).map(letter)}</div>${repeat(colsOf(Math.max(c0, fc + 1), c1), (c) => c, letter)}</div>
        ${rowsOf(1, fr, HEAD).map(([r, top]) => rowTpl(b, r, top, { ...o, first: 1 }))}
      </div>
      ${repeat(rowsOf(r0, r1, HEAD), ([r]) => r, ([r, top]) => rowTpl(b, r, top, { ...o, first: r0 }))}</div>`;
  }

  // the value of the cell you are on: the text itself, or its formula and what it comes to
  function barTpl(b) {
    const s = b.sel, x = cellAt(s.r, s.c), t = whole && whole.at === `${at} ${s.r} ${s.c}` ? whole.t : x ? x.t : '';
    const long = x && (x.f || x.v || t).length > 40; // (longer than a line of the narrowest there is)
    if (!long) wide = false;
    return html`<div class="shbar ${wide ? 'open' : ''}"><b>${place(s)}</b>${x && x.f ? html`<span class="shval fx">=${x.f}</span>${x.q ? nothing : html`<span class="shex">${x.v || t}</span>`}` : html`<span class="shval" dir="auto">${x && x.v ? x.v : t}</span>`}${long ? html`<button class="shmore" aria-expanded=${wide ? 'true' : 'false'} aria-label=${wide ? 'Less' : 'All of it'} data-tip=${wide ? 'Less' : 'All of it'} @click=${() => { wide = !wide; draw(); }}><bx-icon name=${wide ? 'chevron-up' : 'chevron-down'}></bx-icon></button>` : nothing}</div>`;
  }

  function footTpl(l) {
    const left = l ? [['chart', l.charts, 'chart'], ['photo', l.pictures, 'picture'], ['maximize', l.shapes, 'shape']].filter(([, n]) => n) : [];
    if (!sheets || (sheets.length < 2 && !left.length && !(l && l.cut))) return nothing;
    return html`<div class="shfoot">${sheets.length > 1 ? html`<div class="shtabs" role="tablist" aria-label="Sheets" @keydown=${tabKeys}>${sheets.map((s, i) => html`<button class="shtab" role="tab" data-sheet=${i} aria-selected=${i === at ? 'true' : 'false'} tabindex=${i === at ? '0' : '-1'} data-tip=${s.hidden ? 'Hidden in the workbook' : nothing} @click=${() => { if (i !== at) go(i); }}>${s.hidden ? html`<bx-icon name="eye-slash"></bx-icon>` : s.chart ? html`<bx-icon name="chart"></bx-icon>` : nothing}<span>${s.name}</span></button>`)}</div>` : html`<div class="shtabs"></div>`}
      ${left.length || (l && l.cut) ? html`<div class="shleft">${left.map(([icon, n, word]) => html`<span data-left=${word} data-tip=${`${plural(n, word)} not shown`}><bx-icon name=${icon}></bx-icon>${n}</span>`)}${l && l.cut ? html`<span data-left="cut" data-tip="The file has more"><bx-icon name="ellipsis"></bx-icon>${l.rows.toLocaleString('en')} rows</span>` : nothing}</div>` : nothing}</div>`;
  }

  function draw() {
    if (dead) return;
    const b = cur(), say = err || (sheets && sheets[at] && sheets[at].chart ? 'A chart, which isn’t drawn here' : b && !b.layout.rows ? 'Empty' : '');
    const g = grid();
    el.setAttribute('aria-busy', b || err ? 'false' : 'true');
    const body = say ? html`<div class="shsay ${err ? 'err' : ''}">${say}</div>` : html`${b ? barTpl(b) : html`<div class="shbar"><b></b></div>`}
      <div class="shgrid ${b && b.layout.noLines ? 'plain' : ''}" role="grid" tabindex="0" aria-label=${(sheets && sheets[at] && sheets[at].name) || 'Sheet'} aria-rowcount=${b ? b.layout.rows : nothing} aria-colcount=${b ? b.layout.cols : nothing}
        @scroll=${scrolled} @keydown=${keys} @mousedown=${hold} @pointerdown=${down} @pointermove=${move} @pointerup=${up} @pointercancel=${up}>${b ? gridTpl(b, g) : nothing}</div>`;
    render(html`${body}${footTpl(b && b.layout)}`, el);
    const now = grid();
    if (b && now && b.back) {
      b.back = false;
      now.scrollTop = b.y; now.scrollLeft = b.x;
      redraw();
    } else if (b && now && !g) redraw(); // (drawn before there was a box to measure)
  }

  // --- where you are ----------------------------------------------------------------------------

  function select(r, c, more) {
    const b = cur();
    if (!b || !b.layout.rows) return;
    const m = !more && (b.under.get(r) || []).find((q) => c >= q[0] && c <= q[2]);
    if (m) { r = m[1]; c = m[0]; }
    b.sel = more ? { ...b.sel, r2: r, c2: c } : { r, c, r2: r, c2: c };
    whole = null;
    const x = cellAt(r, c);
    if (!more && x && x.m) {
      const at2 = `${at} ${r} ${c}`;
      ask({ sheet: at, cell: `${letters(c)}${r}` }).then((p) => { if (cur() === b && b.sel.r === r && b.sel.c === c) { whole = { at: at2, t: p.t }; redraw(); } }, () => {});
    }
  }

  // reveal: scrolled just as far as it takes to see it
  function reveal(r, c) {
    const b = cur(), g = grid(), v = b.view;
    const top = b.rows.start(r), left = b.cols.start(c);
    if (r > 0 && top < g.scrollTop + v.froze) g.scrollTop = Math.max(0, top - v.froze);
    else if (top + b.rows.size(r) > g.scrollTop + v.H - HEAD) g.scrollTop = top + b.rows.size(r) - v.H + HEAD;
    if (left < g.scrollLeft + v.fixed) g.scrollLeft = Math.max(0, left - v.fixed);
    else if (left + b.cols.size(c) > g.scrollLeft + v.W - b.num) g.scrollLeft = Math.min(left - v.fixed, left + b.cols.size(c) - v.W + b.num);
  }

  function keys(e) {
    const b = cur();
    if (!b || !b.layout.rows || e.altKey) return;
    const s = b.sel, ctrl = e.ctrlKey || e.metaKey, r = e.shiftKey ? s.r2 : s.r, c = e.shiftKey ? s.c2 : s.c;
    const m = !e.shiftKey && (b.under.get(r) || []).find((q) => c >= q[0] && c <= q[2]); // (past a merged cell, not into it)
    const page = Math.max(1, Math.floor((b.view.H - HEAD - b.view.froze) / Math.max(1, b.rows.size(r))) - 1);
    const to = {
      ArrowDown: () => [ctrl ? step(b.rows, b.layout.rows + 1, -1) : step(b.rows, m ? m[3] : r, 1), c], ArrowUp: () => [ctrl ? step(b.rows, 0, 1) : step(b.rows, r, -1), c],
      ArrowRight: () => [r, ctrl ? step(b.cols, b.layout.cols + 1, -1) : step(b.cols, m ? m[2] : c, 1)], ArrowLeft: () => [r, ctrl ? step(b.cols, 0, 1) : step(b.cols, c, -1)],
      PageDown: () => [step(b.rows, r, page), c], PageUp: () => [step(b.rows, r, -page), c],
      Home: () => [ctrl ? step(b.rows, 0, 1) : r, step(b.cols, 0, 1)], End: () => [ctrl ? step(b.rows, b.layout.rows + 1, -1) : r, step(b.cols, b.layout.cols + 1, -1)],
    }[e.key];
    if (to) { e.preventDefault(); const [a, z] = to(); select(a, z, e.shiftKey); reveal(a, z); draw(); } else if (ctrl && e.key.toLowerCase() === 'a') {
      e.preventDefault(); b.sel = { ...b.sel, r: 1, c: 1, r2: b.layout.rows, c2: b.layout.cols }; draw();
    }
  }

  let drag = 0, tap = null;
  const hit = (e) => { const t = document.elementFromPoint(e.clientX, e.clientY), x = t && t.closest && t.closest('.shc, .shl, .shn'); return x && el.contains(x) ? x.dataset : null; };
  function pick(d, more) {
    const b = cur(), { rows, cols } = b.layout;
    if (d.c) select(+d.r, +d.c, more);
    else if (d.l) b.sel = { r: 1, r2: rows, c: more ? b.sel.c : +d.l, c2: +d.l };
    else if (d.n) b.sel = { c: 1, c2: cols, r: more ? b.sel.r : +d.n, r2: +d.n };
    draw();
  }
  const hold = (e) => { if (e.target !== e.currentTarget) { e.preventDefault(); e.currentTarget.focus({ preventScroll: true }); } };
  function down(e) {
    if (e.button || !cur()) return;
    const d = hit(e);
    if (!d) return;
    if (e.pointerType !== 'mouse') { tap = { x: e.clientX, y: e.clientY }; return; } // (a finger may be about to scroll)
    drag = 1;
    pick(d, e.shiftKey);
  }
  function move(e) { if (drag && e.buttons & 1) { const d = hit(e); if (d && (d.c || d.l || d.n)) pick(d, true); } else drag = 0; }
  function up(e) { drag = 0; if (tap && e.type === 'pointerup' && Math.hypot(e.clientX - tap.x, e.clientY - tap.y) < 8) { const d = hit(e); if (d) pick(d, false); } tap = null; }
  function tabKeys(e) {
    const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!d) return;
    e.preventDefault();
    const i = (at + d + sheets.length) % sheets.length;
    go(i);
    el.querySelector(`[data-sheet="${i}"]`)?.focus();
  }
  el.addEventListener('copy', (e) => {
    const b = cur();
    if (!b || String(getSelection()) || !b.layout.rows) return;
    const s = span(b.sel);
    if ((s.r2 - s.r1 + 1) * (s.c2 - s.c1 + 1) > 2e6) return;
    e.clipboardData.setData('text/plain', whole && whole.at === `${at} ${b.sel.r} ${b.sel.c}` && s.r1 === s.r2 && s.c1 === s.c2 ? whole.t : copied(b.sel, cellAt));
    e.preventDefault();
  });

  let shown = true;
  const box = new ResizeObserver(() => { const is = el.clientHeight > 0; if (is && !shown && cur()) cur().back = true; shown = is; redraw(); });
  box.observe(el);
  draw();
  return { el, load, close() { dead = true; gen++; box.disconnect(); cancelAnimationFrame(frame); }, get sheet() { return at; } };
}

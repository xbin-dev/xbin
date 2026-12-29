// sheet-view.js — a workbook as its sheets, to look at (D442): a grid with
// the letters and numbers a spreadsheet has, the value of the cell you are on
// over it, the sheets as tabs under it. Used by file-view.js, in the panel
// This conversation and in the pane beside the chat. Here is what it has and
// what it asks for; the rows are drawn by sheet-draw.js, keys and pointer are
// sheet-keys.js', Ctrl/⌘+C sheet-copy.js', the looks sheet-css.js'.
//
// A sheet may have hundreds of thousands of rows: only those in sight are
// drawn, and only those near are asked for, a page of rows at a time
// (GET /runs/{id}/sheet, _backend/sheet_http.go). Where everything stands is
// known from the first answer (model/sheet.js axis), so nothing moves when
// the rest arrives.
//
// What is shown is one version of the file, whole: every question names it, a
// newer one takes its place once the rows in sight are here, and where that
// or a page of rows doesn't come, the line over the grid says so.
//
// What nobody waits for any more is given up (model/asks.js): rows that went by
// before they came, a sheet that was left, all of it when the view is closed.
//
//   makeSheet(ask, host) → {el, load(), moved(), focus(), close()}
//     ask({v?, sheet?, from?, cell?}, signal) → the route's answer; without v of
//     the version the file is at for who shows it; the rest as file-view.js has it
import { html, nothing, render } from '/vendor/lit-all.min.js';
import { openMenu } from './menu.js';
import { hideTip } from './tooltips.js';
import { dropped, makeAsks } from './model/asks.js';
import { lasts, said } from './model/file-views.js';
import { axis, cut, letters, place, step, unseen } from './model/sheet.js';
import { forget, gridTpl, pageOf, wide } from './sheet-draw.js';
import { makeCopy } from './sheet-copy.js';
import { makeKeys } from './sheet-keys.js';
import { ended, failure, keeping, saysTpl, staleWords, wayTpl } from './file-says.js';

const NEAR = 60;      // rows from the next page when it is asked for
const PAGES = 48;     // pages of rows kept of one sheet
const AT_ONCE = 3;    // pages asked for at once
const LATE = 6;       // how often a page is asked for again whose formulas weren't all calculated, a second apart
const ROW_K = 1.1;    // Excel's pixels to ours, down: its rows are for a font of 11 points (across: a digit there is 7 wide)
const HOW = { c: 'Calculated here', o: 'As the file was saved: it may be out of date' };
let made = 0;

export function makeSheet(ask, host = {}) {
  const el = document.createElement('div');
  el.className = 'shv';
  let books = new Map();          // sheet → what is here of it (bookOf), all of one version of the file
  let version = 0, ghost = null;  // ghost: what is drawn while there is none yet: letters, numbers and grey rows
  let err = null, stale = null;   // why there is no sheet; why a newer version isn't here (failure)
  let whole = null, open = false; // the text of the cell you are on that a page has only the beginning of; the line shows all of it
  let gen = 0, asking = 0, frame = 0, dead = false;
  const newer = makeAsks(), asks = makeAsks(); // the file as it is now; another sheet of the version there is. (What is asked of a sheet that is here is its own: b.asks)
  let tabsCut = false, tabsNew = true, beside = ''; // more tabs than fit; which of them are in sight is to be looked at again; what is said beside them
  let jumped = 0, calm = 0;       // when the grid last went on by several of its heights; until when nothing is asked for
  const v = {
    el, id: `sh${++made}`, sheets: null, at: 0, // the workbook's sheets, the one shown
    digit: 8, fonts: { base: '14px sans-serif', mono: '13px monospace' }, // how wide a digit is here
    cur: () => books.get(v.at), grid: () => el.querySelector('.shgrid'), draw, redraw, pick,
    holds: (b) => books.get(b.at) === b,
    wholeAt: (b, r, c) => (whole && whole.b === b && whole.r === r && whole.c === c ? whole.t : undefined),
    scrollTo(x, y) { const g = v.grid(); g.scrollLeft = Math.max(0, x); g.scrollTop = Math.max(0, y) / v.cur().view.k; },
  };
  const keys = makeKeys(v), copying = makeCopy(v), { cur, grid } = v;

  // --- what there is of a sheet ------------------------------------------------------------------

  function axes(b) {
    const l = b.layout, k = Math.max(1, v.digit / 7);
    b.digit = v.digit;
    b.more = cut(l);
    b.paper = 0; b.seen = new WeakSet(); // (sheet-draw.js paper)
    b.rows = axis(l.rows, l.height, l.heights, ROW_K, 20);
    b.cols = axis(l.cols, l.width, l.widths, k);
    b.num = Math.ceil(String(l.rows || 1).length * v.digit) + 14;
    return b;
  }
  const blank = (layout, more) => axes({ layout, merges: layout.merges || [], pages: new Map(), styles: {}, looks: new Map(), late: new Set(), asks: makeAsks(), x: 0, y: 0, ...more });
  // letGo: nothing of what is here is shown any more
  const letGo = () => { for (const b of books.values()) { ended(b.miss); b.asks.end(); } books = new Map(); };

  // bookOf: a sheet by its first answer; was: the same one before the file changed, whose place is kept
  function bookOf(p, was) {
    const l = p.layout, s = was && was.sel, b = blank(l, { at: p.sheet, version: p.version, back: true, x: was ? was.x : 0, y: was ? was.y : 0 }); // (back: it is to be scrolled there)
    b.ask = (q, about) => ask({ v: b.version, sheet: b.at, ...q }, b.asks.one(about));
    b.sel = s && s.r <= l.rows && s.c <= l.cols ? { ...s, r2: Math.min(s.r2, l.rows), c2: Math.min(s.c2, l.cols) } : null;
    if (!b.sel) { const r = step(b.rows, 0, 1) || 1, c = step(b.cols, 0, 1) || 1; b.sel = { r, c, r2: r, c2: c }; }
    books.set(b.at, b);
    put(b, 1, p);
    return b;
  }

  // put: a page of its rows. One whose formulas weren't all calculated in time is asked for again
  function put(b, from, p, n = 0) {
    if (n && p.layout) { b.layout = p.layout; axes(b); } // (its columns make room for the results)
    b.pages.set(from, p.cells);
    Object.assign(b.styles, p.styles);
    b.late.delete(from);
    if (!p.late || n >= LATE) return;
    b.late.add(from);
    setTimeout(() => {
      if (!b.pages.get(from) || !v.holds(b)) { b.late.delete(from); redraw(); return; }
      b.ask({ from }, `late ${from}`).then((q) => { if (v.holds(b)) put(b, from, q, n + 1); }, () => b.late.delete(from)).finally(redraw);
    }, 1000);
  }
  const cellAt = (b, r, c) => { const p = b.pages.get(pageOf(b, r)); return p ? (p[r - pageOf(b, r)] || [])[c - 1] || null : null; };

  // needs: the pages that what is drawn is made of: its rows, the frozen ones, where a merged cell begins that reaches
  // in from above, and the cell you are on, whose value the line over the grid says
  function needs(b) {
    const { rows, layout: l, view: s } = b, out = new Set(), a = s.r0, z = s.r1;
    const tall = (i, j) => rows.start(j) + rows.size(j) > rows.start(i); // (are any of them shown?)
    for (let from = pageOf(b, a); from <= z; from += l.page) if (tall(Math.max(from, a), Math.min(from + l.page - 1, z))) out.add(from);
    for (let r = 1; r <= s.fr; r += l.page) out.add(pageOf(b, r));
    for (const r of [s.fr, s.head]) if (r) out.add(pageOf(b, r));
    for (const m of b.merges) if (m[1] < a && m[3] >= a) out.add(pageOf(b, m[1]));
    out.add(pageOf(b, b.sel.r));
    return out;
  }

  // want: those that aren't here are asked for, and the next one once it is near; those that are on their way and went by
  // are given up, the farthest let go of
  function want(b) {
    if (performance.now() < calm) return;
    const need = needs(b), s = b.view, next = pageOf(b, Math.min(b.layout.rows, s.r1 + NEAR));
    leave(b, (from) => from === next || need.has(from));
    if (!b.miss || b.miss.now) {
      for (const from of [...need, next]) {
        if (b.pages.has(from) || asking >= AT_ONCE) continue;
        asking++;
        b.pages.set(from, null);
        b.ask({ from }, from).then((p) => { if (v.holds(b)) { b.miss = ended(b.miss); put(b, from, p); } }, (e) => {
          b.pages.delete(from);
          if (!dropped(e) && v.holds(b) && (!b.miss || b.miss.now)) b.miss = failure(e, () => { ended(b.miss); b.miss.now = true; redraw(); }, (b.miss ? b.miss.n : 0) + 1);
        }).finally(() => { asking--; redraw(); });
      }
    }
    if (b.pages.size > PAGES) {
      const a = b.rows.at(s.y), far = [...b.pages].filter(([from, p]) => p && !need.has(from)).sort(([x], [y]) => Math.abs(y - a) - Math.abs(x - a));
      for (const [from] of far.slice(0, b.pages.size - PAGES)) b.pages.delete(from);
    }
  }

  // leave: its rows that are on their way aren't waited for, but for some
  const leave = (b, but = () => false) => { for (const [from, p] of b.pages) if (!p && !but(from)) b.asks.drop(from); };

  // --- the file ------------------------------------------------------------------------------------

  // first: the first answer about the file as it is now: the sheet of that name, wherever it is; else the one it opens at
  async function first(at, name) {
    const one = (q) => ask(q, newer.one('first'));
    if (name == null) return one({});
    const p = await one({ sheet: at }).catch((e) => { if (e.status === 404) return null; throw e; }); // (it has fewer sheets now)
    const i = p ? p.sheets.findIndex((s) => s.name === name) : -1;
    return p && p.sheets[p.sheet].name === name ? p : one(i >= 0 ? { sheet: i } : {});
  }

  async function load(n = 1) {
    const g = ++gen, was = cur(), at = v.at, name = v.sheets?.[at]?.name;
    ended(err); ended(stale); // (what they say stays until there is an answer)
    newer.end();              // (the one before isn't waited for)
    draw();
    const rows = was && was.view ? [...needs(was)].filter((from) => from > 1) : []; // (those in sight come with it: nothing turns grey)
    let p, more;
    try {
      more = Promise.all(rows.map((from) => ask({ sheet: at, from }, newer.one(from)).then((q) => [from, q], () => null)));
      p = await first(at, name);
      more = await more;
    } catch (e) {
      if (g !== gen) return null;
      const why = failure(e, () => load(n + 1), n);
      if (lasts(e)) { gen++; newer.end(); asks.end(); letGo(); v.sheets = null; v.at = 0; } // (what was here isn't the file any more, nor is what is still on its way)
      if (v.sheets) stale = why; else { stale = null; err = why; }
      draw();
      return e;
    }
    if (g !== gen) return null;
    if (v.at !== at) return load(); // (another sheet was chosen meanwhile)
    const same = was && p.sheets[p.sheet].name === name;
    v.sheets = p.sheets; v.at = p.sheet; version = p.version;
    asks.end(); letGo(); err = stale = null; tabsNew = true;
    const b = bookOf(p, same ? was : null);
    if (same && p.sheet === at) for (const q of more) if (q && q[1].version === version && q[1].cells.length) put(b, q[0], q[1]);
    draw();
    return null;
  }

  // sheetOf: another sheet of the version that is shown, whether a newer one is on its way or doesn't come
  async function sheetOf(i, n = 1) {
    const of = version;
    try {
      const p = await ask({ ...(version ? { v: version } : {}), sheet: i }, asks.one('sheet'));
      if (dead || of !== version) return;
      bookOf(p, null);
      if (v.at === i) err = ended(err);
    } catch (e) {
      if (dead || of !== version || v.at !== i || dropped(e)) return;
      ended(err); err = failure(e, () => sheetOf(i, n + 1), n);
    }
    draw();
  }
  function go(i) {
    if (i === v.at && !err) return;
    asks.drop('sheet');
    if (cur()) leave(cur());
    err = ended(err); v.at = i; open = false; tabsNew = true;
    copying.moved();
    if (cur()) cur().back = true; else sheetOf(i);
    draw();
  }

  // --- where you are ---------------------------------------------------------------------------------

  function pick(sel) { cur().sel = sel; copying.moved(); }

  // askWhole: the text of the cell you are on, where a page has only its beginning
  function askWhole(b) {
    const { r, c } = b.sel, x = cellAt(b, r, c);
    if (!x || !x.m || (whole && whole.b === b && whole.r === r && whole.c === c)) return;
    const mine = whole = { b, r, c };
    b.ask({ cell: `${letters(c)}${r}` }, 'cell').then((p) => { mine.t = p.t; redraw(); }, () => { if (whole === mine) whole = null; }); // (asked again when one does something)
  }

  // (where it is scrolled to is kept here: a grid taken out of the page and put back is at its start again)
  function scrolled(e) {
    const b = cur(), g = e.currentTarget, y = b && b.view ? g.scrollTop * b.view.k : 0, now = performance.now();
    if (b && b.view && !b.back && g.clientHeight) {
      // (the bar is being dragged: what only flies past isn't asked for)
      if (Math.abs(y - b.y) > 4 * g.clientHeight) { if (now - jumped < 60) { calm = now + 80; setTimeout(redraw, 90); } jumped = now; }
      b.x = g.scrollLeft; b.y = y;
    }
    redraw();
  }
  function redraw() { if (!frame && !dead) frame = requestAnimationFrame(() => { frame = 0; draw(); }); }

  // --- drawing ----------------------------------------------------------------------------------------

  // the line over the grid: the value of the cell you are on, or its formula and what it comes to; and what goes on
  function barTpl(b) {
    if (b.ghost) return html`<div class="shbar"><b></b></div>`;
    const { r, c } = b.sel, x = cellAt(b, r, c), t = v.wholeAt(b, r, c) ?? (x ? x.t : ''), num = x && x.k === 'n' ? ' shfig' : '', wait = !x && !b.pages.get(pageOf(b, r));
    const long = !!x && (x.f || x.v || t).length > 40; // (longer than a line of the narrowest there is)
    if (!long) open = false;
    const how = x && x.f && HOW[x.e] || nothing;
    return html`<div class="shbar ${open ? 'shopen' : ''}"><b>${place(b.sel)}</b>${x && x.f ? html`<span class="shval shfx">=${x.f}</span>${x.q ? nothing : html`<span class="shex${num}" data-tip=${how} aria-description=${how} data-how=${x.e || nothing}>${x.v || t}</span>`}`
      : html`<span class="shval${num}${wait ? ' shwait' : ''}" dir="auto">${(x && x.v) || t}</span>`}${noteTpl(b)}${long ? html`<button class="shmore" aria-expanded=${open ? 'true' : 'false'} aria-label=${open ? 'Less' : 'All of it'} data-tip=${open ? 'Less' : 'All of it'} @click=${() => { open = !open; hideTip(); draw(); }}><bx-icon name=${open ? 'chevron-up' : 'chevron-down'}></bx-icon></button>` : nothing}</div>`;
  }

  // what goes on: a copy; what didn't come (a page of rows: once it didn't a few times, or can't); a calculation
  function noteTpl(b) {
    const miss = b.miss && (b.miss.n > 2 || lasts(b.miss.e)) ? b.miss : null, bad = stale || miss;
    const why = !bad ? '' : bad === stale ? staleWords(bad.e) : said(bad.e);
    const say = copying.note || why || (b.late.size ? 'Calculating' : '');
    return html`<span class="shnote ${why && !copying.note ? 'shbad' : ''}" role="status" data-tip=${why || nothing}>${say}</span>${bad && !copying.note ? wayTpl(bad.e, { again: () => { ended(bad); bad.again(); }, current: host.current }, 'shact') : nothing}`;
  }

  function footTpl(b) {
    const { sheets, at } = v, left = b ? unseen(b.layout, b.rows, b.cols) : [], say = left.map((x) => x.of + x.say).join();
    if (say !== beside) { beside = say; tabsNew = true; } // (the tabs have another width)
    if (!sheets || (sheets.length < 2 && !left.length)) return nothing;
    const icon = (s) => (s.hidden ? 'eye-slash' : s.chart ? 'chart' : ''), most = Math.min(220, el.clientWidth * 0.45) - 40; // (how long a name isn't cut: sheet-css.js .shtab)
    const list = (e) => {
      const menu = openMenu(e.currentTarget, sheets.map((s, i) => ({ label: s.name, icon: i === at ? 'check' : icon(s), action: `sheet-${i}`, tip: s.hidden ? 'Hidden in the workbook' : '', run: () => { go(i); focus(); } })), { label: 'Sheets' });
      const on = menu?.querySelector(`[data-action="sheet-${at}"]`);
      on?.scrollIntoView({ block: 'center' }); on?.focus({ preventScroll: true });
      hideTip(); // (a finger's stays until the next tap, over the menu)
    };
    // (the wheel goes along them: a mouse has no other way there)
    const wheel = (e) => { const d = Math.abs(e.deltaY) > Math.abs(e.deltaX) ? e.deltaY : 0; if (d) { e.preventDefault(); e.currentTarget.scrollLeft += e.deltaMode ? d * 40 : d; } };
    return html`<div class="shfoot">${sheets.length > 1 && tabsCut ? html`<button class="shlist" aria-label="All sheets" aria-haspopup="menu" data-tip="All sheets" @click=${list}><bx-icon name="list"></bx-icon></button>` : nothing}
      ${sheets.length > 1 ? html`<div class="shtabs" role="tablist" aria-label="Sheets" @keydown=${tabKeys} @wheel=${wheel}>${sheets.map((s, i) => html`<button class="shtab" role="tab" data-sheet=${i} aria-selected=${i === at ? 'true' : 'false'} tabindex=${i === at ? '0' : '-1'} data-tip-title=${s.hidden ? s.name : nothing}
        data-tip=${s.hidden ? 'Hidden in the workbook' : wide(v, s.name) > most ? s.name : nothing} @click=${() => go(i)}>${icon(s) ? html`<bx-icon name=${icon(s)}></bx-icon>` : nothing}<span>${s.name}</span></button>`)}</div>` : html`<div class="shtabs"></div>`}
      ${left.length ? html`<div class="shleft">${left.map((x) => html`<span data-left=${x.of} data-tip=${x.tip} aria-description=${x.tip}>${x.icon ? html`<bx-icon name=${x.icon}></bx-icon>` : nothing}${x.say}</span>`)}</div>` : nothing}</div>`;
  }
  function tabKeys(e) {
    const n = v.sheets.length, i = { ArrowRight: (v.at + 1) % n, ArrowLeft: (v.at - 1 + n) % n, Home: 0, End: n - 1 }[e.key];
    if (i === undefined) return;
    e.preventDefault();
    go(i);
    el.querySelector(`[data-sheet="${i}"]`)?.focus({ preventScroll: true });
  }
  // tabs: the marked one is brought into sight when it is another one or they have another width, and has room to be read
  // whatever is said beside them. And do they all fit? (By what they and that would take, not by what they have: with the
  // list's button they have less, and it would come and go)
  function tabs() {
    const t = el.querySelector('.shtabs'), on = t && t.querySelector('[aria-selected=true]');
    if (!on || !t.parentElement.clientWidth) return; // (they may have none yet: what is said takes all of it, until they say how much they need)
    tabsNew = false;
    t.style.minWidth = `${on.offsetWidth}px`;
    const x = on.offsetLeft - t.offsetLeft, was = tabsCut, last = t.lastElementChild;
    if (x < t.scrollLeft) t.scrollLeft = x; else if (x + on.offsetWidth > t.scrollLeft + t.clientWidth) t.scrollLeft = x + on.offsetWidth - t.clientWidth;
    const all = last.offsetLeft + last.offsetWidth - t.firstElementChild.offsetLeft, said = [...el.querySelectorAll('.shleft > span')].reduce((n, e) => n + Math.max(e.offsetWidth, e.scrollWidth) + 12, 12); // (12: sheet-css.js .shleft)
    tabsCut = all + said > t.parentElement.clientWidth;
    if (tabsCut !== was) { tabsNew = true; redraw(); }
  }

  function draw() { keeping(el, paint, () => { if (!focus()) host.keys?.(); }); }
  function paint() {
    const g = grid();
    if (dead || (g && !g.clientWidth)) return; // (it is out of the page: drawn when it is back)
    cancelAnimationFrame(frame); frame = 0;
    const sheet = v.sheets && v.sheets[v.at], real = cur(), once = () => { const { again } = err; err = ended(err); again(); draw(); };
    const say = err ? saysTpl(err.e, { again: once, current: host.current }) : sheet && sheet.chart ? html`<div class="shsay">A chart, which isn’t drawn here</div>` : real && !real.layout.rows ? html`<div class="shsay">Empty</div>` : null;
    const b = real || (ghost ||= blank({ rows: 99, cols: 26, page: 99, width: 72, height: 20 }, { ghost: true, sel: { r: 0, c: 0, r2: 0, c2: 0 } }));
    if (b.digit !== v.digit) axes(b);
    if (!b.ghost && !say) askWhole(b);
    el.setAttribute('aria-busy', real || err ? 'false' : 'true');
    render(html`<i class="shdig" aria-hidden="true">0000000000</i>${say || html`${barTpl(b)}
      <div class="shgrid ${b.layout.noLines ? 'shplain' : ''} ${b.ghost ? 'shghost' : ''}" role="grid" tabindex="0" aria-readonly="true" aria-multiselectable="true" aria-label=${(sheet && sheet.name) || 'Sheet'} aria-rowcount=${b.ghost ? nothing : b.more.rows ? -1 : b.layout.rows} aria-colcount=${b.ghost ? nothing : b.more.cols ? -1 : b.layout.cols}
        @scroll=${scrolled} @focus=${() => getSelection()?.removeAllRanges()} @keydown=${keys.key} @mousedown=${keys.hold} @pointerdown=${keys.down} @pointermove=${keys.move} @pointerup=${keys.up} @pointercancel=${keys.up}>${gridTpl(v, b, g)}</div>`}${footTpl(real)}`, el);
    if (tabsNew) tabs();
    const now = grid();
    if (now && !g && now.clientWidth) { paint(); return; } // (there was no box to measure before)
    if (!now || b.ghost) return;
    if (b.back) { b.back = false; now.scrollTop = b.y / b.view.k; now.scrollLeft = b.x; redraw(); }
    const on = `${v.id}-${b.sel.r}-${b.sel.c}`; // (a screen reader says the cell you are on; none when it is out of sight)
    if (now.querySelector(`#${on}`)) now.setAttribute('aria-activedescendant', on); else now.removeAttribute('aria-activedescendant');
    want(b);
  }

  function focus() { const x = grid() || el.querySelector('[data-way], .shtab[aria-selected=true]'); x?.focus({ preventScroll: true }); return !!x; }

  el.addEventListener('copy', copying.copy);
  el.addEventListener('keydown', (e) => { if (e.key !== 'Escape' || !open) return; e.preventDefault(); e.stopPropagation(); open = false; draw(); }); // (first that, then what the view stands in)

  // Its box, and how wide a digit is: another width, a font that came later, a place where it has none (closed for now)
  let shown = true;
  const fit = new ResizeObserver(() => {
    const is = el.clientHeight > 0, w = el.querySelector('.shdig').getBoundingClientRect().width / 10;
    if (is && !shown && cur()) cur().back = true;
    shown = is;
    if (w && w !== v.digit) {
      const s = getComputedStyle(el.querySelector('.shdig')), css = (name) => s.getPropertyValue(name).trim();
      v.digit = w; v.fonts = { base: `${s.fontSize} ${s.fontFamily}`, mono: `${css('--bx-mono-size') || s.fontSize} ${css('--bx-mono') || 'monospace'}` };
      forget();
    }
    tabsNew = true;
    if (is) draw();
  });
  draw();
  fit.observe(el); fit.observe(el.querySelector('.shdig'));
  return {
    el, focus, load: () => load(),
    moved() { if (cur()) cur().back = true; tabsNew = true; draw(); },
    close() { dead = true; gen++; ended(err); ended(stale); newer.end(); asks.end(); letGo(); keys.stop(); fit.disconnect(); cancelAnimationFrame(frame); },
  };
}

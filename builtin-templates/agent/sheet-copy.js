// sheet-copy.js — Ctrl/⌘+C in a sheet (sheet-view.js, D442): a range as text a
// spreadsheet takes, all of it or none. Only the rows near are ever here, a
// long text only by its beginning, and a formula that isn't calculated yet by
// itself, so what is missing is asked for first; a range with blanks where
// that was, or with formulas that count other cells where they are pasted,
// would be a wrong table that looks right. As in a spreadsheet, rows a filter
// leaves out stay out, and what somebody hid goes along (and is said).
//
//   makeCopy(v) → {copy(e), moved(), note}   note: what the line over the grid
//     says of it; moved: something else is selected (a copy that runs goes on)
//
// A copy event can't wait for an answer. What is here goes on the clipboard in
// it; else a promise of the text does, where the page has a clipboard; in a
// tile's frame, which has none, the page around it writes it (xbin.copy), and
// where that can't either the next Ctrl+C has it all.
import { copied, letters, place, span } from './model/sheet.js';
import { lasts, said } from './model/file-views.js';
import { pageOf } from './sheet-draw.js';

const MOST = 200000;       // cells of a range
const CUT_MOST = 1000;     // of its texts that are here only by their beginning: each is a question of its own
const AT_ONCE = 6;         // questions at a time
const LATE = 6;            // how often rows whose formulas aren't all calculated yet are asked for again, a second apart
const BY_PAGE = 256 << 10; // xbin.copy takes no more, and doesn't say that it left the rest out
const SAID = 4000;         // ms: how long the line says that it is done
const MUCH = 'Too much to copy';

const KEYS = /mac|iphone|ipad/i.test(globalThis.navigator?.platform || '') ? '⌘C' : 'Ctrl+C';
const LATER = `Press ${KEYS} again`;

export function makeCopy(v) {
  let turn = 0, runs = false, kept = null, timer = 0; // kept: {b, key, text}: a text that was gathered and couldn't be written
  const me = { note: '', copy, moved: () => { if (!runs) { kept = null; if (me.note) say(''); } } };

  function say(note, ms = 0) {
    clearTimeout(timer);
    me.note = note;
    if (ms) timer = setTimeout(() => say(''), ms);
    v.redraw();
  }

  // each: fn of every one of the list, some at a time; the first that fails ends it
  async function each(list, fn) {
    let next = 0;
    const some = async () => { while (next < list.length) await fn(list[next++]); };
    await Promise.all(Array.from({ length: AT_ONCE }, () => some().catch((e) => { next = list.length; throw e; })));
  }
  // ask: a question, some times where it may be answered the next time; still: nobody copies that any more
  async function ask(b, q, still) {
    for (let n = 0; ; n++) {
      if (!still()) throw new Error('');
      try { return await b.ask(q, `copy ${q.cell || q.from}`); } catch (e) { if (n > 2 || lasts(e)) throw e; await new Promise((ok) => setTimeout(ok, 500 << n)); }
    }
  }

  // here: the rows of a page, as they are to be copied
  const here = (b, from) => (b.late.has(from) ? null : b.pages.get(from));
  // has: is row r copied? many: how many cells of a range are
  const has = (b) => (b.layout.filter ? (r) => b.rows.size(r) > 0 : () => true);
  const many = (b, s) => (b.layout.filter ? b.rows.shown(s.r1, s.r2) : s.r2 - s.r1 + 1) * (s.c2 - s.c1 + 1);

  // cut: the cells of a range whose text is here only by its beginning; null: some of its rows aren't here
  function cut(b, s, page) {
    const out = [], is = has(b);
    for (let r = s.r1; r <= s.r2; r++) {
      if (!is(r)) continue;
      const p = page(pageOf(b, r));
      if (!p) return null;
      const row = p[r - pageOf(b, r)];
      for (let c = s.c1; row && c <= Math.min(s.c2, row.length); c++) if (row[c - 1] && row[c - 1].m && !v.wholeAt(b, r, c)) out.push([r, c]);
    }
    return out;
  }
  const textOf = (b, s, page, whole = new Map()) => copied({ r: s.r1, c: s.c1, r2: s.r2, c2: s.c2 }, (r, c) => {
    const t = whole.get(`${r} ${c}`) ?? v.wholeAt(b, r, c);
    return t != null ? { t } : ((page(pageOf(b, r)) || [])[r - pageOf(b, r)] || [])[c - 1];
  }, has(b));

  // gather: the text of a range, once all of it is here
  async function gather(b, s, still) {
    const n = b.layout.page, pages = new Map(), todo = [], whole = new Map(), page = (from) => pages.get(from);
    for (let from = pageOf(b, s.r1); from <= s.r2; from += n) {
      if (b.layout.filter && !b.rows.shown(Math.max(from, s.r1), Math.min(from + n - 1, s.r2))) continue;
      const p = here(b, from);
      if (p) pages.set(from, p); else todo.push(from);
    }
    let done = 0;
    const tell = (all) => { if (still() && runs) say(`Copying ${Math.floor((100 * done++) / all)}%`); }; // (one may still arrive after another failed)
    tell(1);
    await each(todo, async (from) => {
      let p = await ask(b, { from }, still);
      for (let k = 0; p.late && k < LATE; k++) { await new Promise((ok) => setTimeout(ok, 1000)); p = await ask(b, { from }, still); }
      pages.set(from, p.cells);
      tell(todo.length);
    });
    const long = cut(b, s, page) || [];
    if (long.length > CUT_MOST) throw new Error(MUCH);
    await each(long, async ([r, c]) => { whole.set(`${r} ${c}`, (await ask(b, { cell: `${letters(c)}${r}` }, still)).t); });
    if (!still()) throw new Error('');
    return textOf(b, s, page, whole);
  }

  // put: a text that isn't here yet on the clipboard; did it take?
  async function put(text) {
    const board = navigator.clipboard;
    if (board?.write && typeof ClipboardItem === 'function') {
      const blob = text.then((t) => new Blob([t], { type: 'text/plain' }));
      blob.catch(() => {}); // (said below)
      try { await board.write([new ClipboardItem({ 'text/plain': blob })]); return true; } catch { /* not here, or it takes no promise */ }
    }
    const t = await text;
    if (board?.writeText && await board.writeText(t).then(() => true, () => false)) return true;
    return t.length <= BY_PAGE && typeof globalThis.xbin?.copy === 'function' && !!await globalThis.xbin.copy({ text: t }).catch(() => false);
  }

  // wordsOf: what is said of a range that is copied; what is hidden and goes along as well: a sum of what is pasted isn't one
  // of what was seen then
  function wordsOf(b, s) {
    const n = many(b, s), hidden = n - b.rows.shown(s.r1, s.r2) * b.cols.shown(s.c1, s.c2);
    return n === 1 ? 'Copied' : `Copied ${n.toLocaleString('en')} cells${hidden ? `, ${hidden.toLocaleString('en')} of them hidden` : ''}`;
  }

  function copy(e) {
    const b = v.cur(), own = getSelection();
    if (!b || b.ghost || !b.layout.rows) return;
    if (own && !own.isCollapsed && v.el.querySelector('.shbar')?.contains(own.anchorNode)) return; // some words of the line over the grid: the browser's own copy
    e.preventDefault(); // (or it would copy what it takes for selected; when nothing is written, the clipboard keeps what it has)
    const s = span(b.sel), key = `${v.at} ${place(b.sel)}`, page = (from) => here(b, from);
    const again = kept && kept.b === b && kept.key === key ? kept.text : null;
    if (again == null && many(b, s) > MOST) { say(MUCH, SAID); return; }
    const missing = again == null ? cut(b, s, page) : [];
    const mine = ++turn, still = () => mine === turn && v.holds(b);
    if (missing && !missing.length) {
      e.clipboardData.setData('text/plain', again ?? textOf(b, s, page));
      runs = false;
      say(wordsOf(b, s), SAID);
      return;
    }
    kept = null; runs = true;
    const text = gather(b, s, still);
    put(text).then(async (ok) => {
      if (mine !== turn) return;
      runs = false;
      if (!ok && `${v.at} ${place(b.sel)}` === key) { kept = { b, key, text: await text }; say(LATER); } else say(ok ? wordsOf(b, s) : 'Not copied', SAID);
    }).catch((x) => {
      if (mine !== turn) return;
      runs = false;
      say(!v.holds(b) ? 'Not copied: the file has changed' : x.message === MUCH ? MUCH : `Not copied: ${said(x)}`, SAID);
    });
  }

  return me;
}

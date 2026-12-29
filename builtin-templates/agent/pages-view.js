// pages-view.js — a PDF, or a scan of several pages (TIFF), as its pages, one
// under another (file-view.js): each a picture the backend draws
// (GET /runs/{id}/page), as wide as it is shown here. How large every page is
// comes first (/pages), so they all have their place at once; a page is asked
// for when it comes near, those far away are let go of, and one that went by
// before it was drawn is given up (model/asks.js). When the file changes, a
// page's old picture stays until the new one is here; one that didn't come is
// asked for again.
//
//   makePages({pages(signal), page(n, w, v, signal), scan?(signal)}, host) → {el, load(), moved(), focus(), close()}
//     v: the version of the file the pages are of; scan: it is one: the file
//     itself, where the backend can't read a TIFF of that kind and this browser
//     may (Safari does); the rest as file-view.js has it
import { html, nothing, render } from '/vendor/lit-all.min.js';
import { dropped, makeAsks } from './model/asks.js';
import { gone, lasts, pause, said } from './model/file-views.js';
import { keeping, saysTpl, staleTpl } from './file-says.js';

export const PAGES_CSS = `
.pgv { flex: 1; min-height: 0; position: relative; container-type: inline-size; display: flex; flex-direction: column; border-top: 1px solid var(--bx-border); background: var(--bx-bg); }
.pgs { flex: 1; min-height: 0; overflow: auto; padding: 12px; box-sizing: border-box; overscroll-behavior: contain; }
.bx .pgs:focus-visible { outline-offset: calc(-1 * var(--bx-focus-width)); box-shadow: none; }
.pg { position: relative; margin: 0 auto 12px; background: var(--bx-panel-2); border: 1px solid var(--bx-border); box-sizing: border-box; overflow: hidden; max-width: 100%; }
.pg img { display: block; width: 100%; height: 100%; }
.pgs > .pgone { display: block; max-width: 100%; margin: 0 auto; }
.pg .pgw { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; color: var(--bx-muted); }
.pgn { position: absolute; right: 16px; bottom: 12px; display: flex; align-items: center; gap: 12px; padding: 2px 8px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); background: var(--bx-panel); color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); font-variant-numeric: tabular-nums; }
.pgn.pgsays { right: auto; left: 16px; max-width: calc(100% - 32px); box-sizing: border-box; color: var(--bx-warn); } .pgsays .btn { flex: none; white-space: nowrap; }
.pgsays:has(+ .pgn) { bottom: 46px; } @container (min-width: 600px) { .pgsays:has(+ .pgn) { bottom: 12px; max-width: calc(100% - 140px); } } /* (over the count, beside it where there is room) */
`;

const WIDEST = 1100; // a page is shown no wider; a scan's that is smaller than a sheet of paper in proportion: it has only so many pixels
const PAPER = 595;   // points: how wide A4 is
const AT_ONCE = 2;   // pages asked for at once: the backend draws one at a time
const KEEP = 24;     // pictures kept
const WIDTHS = [256, 512, 1024, 1536, 2048];
const MOST = 10000;  // pages laid out: a file that isn't right may say that it has millions

// sizesOf: of every page: the answer has those of the first ones, and the last of them stands for the others
const sizesOf = ({ pages, sizes }) => { const has = sizes || [], rest = has.length ? Math.max(0, Math.min(MOST, pages || 0) - has.length) : 0; return rest ? has.concat(Array(rest).fill(has.at(-1))) : has; };

export function makePages(ask, host = {}) {
  const el = document.createElement('div');
  el.className = 'pgv';
  let sizes = null, total = 0, version = 0, err = null, stale = null, at = 1, gen = 0, busy = 0, timer = 0, dead = false;
  let place = null;       // once it was scrolled: the page at the top, and how far into it. Kept when the pages have another width
  let whole = '';         // the URL of a scan that is shown by itself
  const got = new Map();  // page → {url, w, of: its picture, how wide, of which version; asked; bad, n: why it didn't come, how often; hold: not to be asked for (now)}
  const near = new Set(), asks = makeAsks(); // (what it asks: the sizes, and each page by its number)
  let seen = null;

  const box = () => el.querySelector('.pgs');
  const widthOf = () => Math.max(120, Math.min(WIDEST, (box()?.clientWidth || 424) - 24));
  const wanted = () => WIDTHS.find((w) => w >= widthOf() * Math.min(2, globalThis.devicePixelRatio || 1) * 0.9) || WIDTHS.at(-1);
  const drop = (n) => { asks.drop(n); const x = got.get(n); if (x && x.url) URL.revokeObjectURL(x.url); got.delete(n); };

  const free = () => { if (whole) URL.revokeObjectURL(whole); whole = ''; };
  async function load(n = 1) {
    const g = ++gen;
    clearTimeout(timer);
    try {
      const p = await ask.pages(asks.one('sizes')).catch(async (e) => { if (!ask.scan || e.status !== 415) throw e; return { file: await ask.scan(asks.one('sizes')) }; });
      if (g !== gen) return;
      free();
      if (p.file) whole = URL.createObjectURL(p.file.slice(0, p.file.size, 'image/tiff'));
      sizes = sizesOf(p); total = Math.max(sizes.length, p.pages || 0); version = p.version || 0; err = stale = null;
      for (const [i, x] of [...got]) if (i > sizes.length || !x.url) drop(i); else { asks.drop(i); x.hold = false; x.bad = null; x.n = 0; }
      for (const i of near) if (i > sizes.length) near.delete(i);
      at = Math.min(at, sizes.length || 1);
    } catch (e) {
      if (g !== gen) return;
      if (sizes && !lasts(e)) stale = e; else { sizes = null; err = e; for (const i of [...got.keys()]) drop(i); }
      if (!lasts(e)) timer = setTimeout(() => load(n + 1), pause(n));
      draw();
      return e;
    }
    draw();
    more();
    return null;
  }

  // more: the pages in sight and beside, nearest first: those without a picture, and those whose is too small or of the version before
  function more() {
    if (dead || !sizes) return;
    const w = wanted(), of = version;
    const todo = [...near].filter((n) => { const x = got.get(n); return !x || (!x.asked && !x.hold && (!x.url || x.w < w || x.of !== of)); }).sort((a, b) => Math.abs(a - at) - Math.abs(b - at));
    for (const n of todo) {
      if (busy >= AT_ONCE) return;
      const x = got.get(n) || {};
      busy++;
      x.asked = true;
      got.set(n, x);
      ask.page(n, w, of, asks.one(n)).then((b) => {
        if (dead || got.get(n) !== x || of !== version) return; // (let go of, or another version is here)
        drop(n);
        got.set(n, { url: URL.createObjectURL(b), w, of });
      }, (e) => {
        if (dropped(e)) return; // (asked for again when it is near once more)
        x.bad = e; x.n = (x.n || 0) + 1; x.hold = true;
        if (lasts(e) && x.url && x.of !== of) { URL.revokeObjectURL(x.url); x.url = ''; }
        if (!lasts(e)) setTimeout(() => { x.hold = false; more(); }, pause(x.n));
      }).finally(() => { busy--; x.asked = false; if (!dead) { far(); draw(); more(); } });
    }
  }
  function far() {
    const kept = [...got.keys()].filter((n) => got.get(n).url && !near.has(n)).sort((a, b) => Math.abs(b - at) - Math.abs(a - at));
    for (const n of kept.slice(0, Math.max(0, got.size - KEEP))) drop(n);
  }

  function scrolled() {
    const b = box(), mid = b.scrollTop + b.clientHeight / 3;
    if (!b.clientHeight || !sizes) return;
    let n = 1, top = null;
    for (const p of b.children) { if (p.offsetTop > mid) break; n = +p.dataset.page; if (p.offsetTop <= b.scrollTop || !top) top = p; }
    if (b.scrollTop + b.clientHeight >= b.scrollHeight - 2) n = sizes.length; // (at the end it is the last one, however small they are)
    if (top) place = [+top.dataset.page, (b.scrollTop - top.offsetTop) / (top.offsetHeight || 1)];
    if (n !== at) { at = n; draw(); }
  }
  // stay: where one was, after the pages got another width
  function stay() { const b = box(), p = b && place && b.querySelector(`[data-page="${place[0]}"]`); if (p && b.clientHeight) b.scrollTop = p.offsetTop + place[1] * p.offsetHeight; }

  function draw() { keeping(el, paint, () => { if (!focus()) host.keys?.(); }); }
  function paint() {
    if (dead) return;
    el.setAttribute('aria-busy', sizes || err ? 'false' : 'true');
    const way = { again: () => { load(); }, current: host.current };
    if (err) { render(saysTpl(err, way), el); return; }
    if (whole) { render(html`<div class="pgs" tabindex="0"><img class="pgone" alt="Page 1" src=${whole} @error=${() => { free(); err = Object.assign(new Error('this kind of TIFF can’t be shown'), { status: 415 }); draw(); }}></div>`, el); return; }
    // what is said beside the pages: this version isn't kept, or what is seen isn't the newest one and that doesn't come
    const w = widthOf(), failed = stale ? null : [...got.values()].find((x) => x.bad && (gone(x.bad) || (x.url && x.of !== version && x.n > 2))), bad = stale || (failed && failed.bad);
    if (failed) way.again = () => { failed.hold = false; more(); };
    render(html`<div class="pgs" tabindex="0" role="document" aria-label="Pages" @scroll=${scrolled}>${(sizes || [[612, 792]]).map(([pw, ph], i) => {
      const x = sizes && got.get(i + 1), wide = ask.scan && sizes ? Math.min(w, Math.round((pw || PAPER) * WIDEST / PAPER)) : w;
      return html`<div class="pg" data-page=${i + 1} style=${`width:${wide}px;aspect-ratio:${pw || 612} / ${ph || 792}`}>${x && x.url ? html`<img alt=${`Page ${i + 1}`} src=${x.url}>` : x && x.bad ? html`<div class="pgw">${said(x.bad)}</div>` : nothing}</div>`;
    })}</div>${bad ? staleTpl(bad, way) : nothing}${sizes && sizes.length > 1 ? html`<div class="pgn" data-n aria-live="off">${at} / ${total}</div>` : nothing}`, el);
    watch();
  }

  function watch() {
    const root = box();
    if (!root || !sizes) return;
    if (!seen || seen.root !== root) {
      seen?.o.disconnect();
      const o = new IntersectionObserver((list) => {
        for (const e of list) {
          const n = +e.target.dataset.page;
          if (e.isIntersecting) near.add(n);
          else { near.delete(n); asks.drop(n); const x = got.get(n); if (x && !x.url && x.bad && !lasts(x.bad)) drop(n); } // (it gets another chance when it is back)
        }
        more();
      }, { root, rootMargin: '60% 0px' });
      seen = { root, o, on: new WeakSet() };
    }
    for (const p of root.children) if (!seen.on.has(p)) { seen.on.add(p); seen.o.observe(p); }
  }

  function focus() { const x = box() || el.querySelector('[data-way]'); x?.focus({ preventScroll: true }); return !!x; }

  const refit = () => { draw(); stay(); more(); };
  const fit = new ResizeObserver(refit);
  fit.observe(el);
  draw();
  return {
    el, focus, load: () => load(), moved: refit,
    close() { dead = true; gen++; clearTimeout(timer); asks.end(); free(); fit.disconnect(); seen?.o.disconnect(); for (const n of [...got.keys()]) drop(n); },
  };
}

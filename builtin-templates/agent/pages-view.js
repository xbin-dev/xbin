// pages-view.js — a PDF as its pages, one under another (file-view.js): each
// a picture the backend draws (GET /runs/{id}/page), as wide as it is shown
// here. How large every page is comes first (/pages), so they all have their
// place at once; a page is asked for when it comes near, those far away are
// let go of.
//
//   makePages({pages(), page(n, w)}) → {el, load(), close()}
import { html, nothing, render } from '/vendor/lit-all.min.js';
import { said } from './model/file-views.js';

export const PAGES_CSS = `
.pgv { flex: 1; min-height: 0; position: relative; display: flex; flex-direction: column; border-top: 1px solid var(--bx-border); background: var(--bx-bg); }
.pgs { flex: 1; min-height: 0; overflow: auto; outline: none; padding: 12px; box-sizing: border-box; overscroll-behavior: contain; }
.pg { position: relative; margin: 0 auto 12px; background: var(--bx-panel-2); border: 1px solid var(--bx-border); box-sizing: border-box; overflow: hidden; max-width: 100%; }
.pg img { display: block; width: 100%; height: 100%; }
.pg .pgw { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; color: var(--bx-muted); }
.pgn { position: absolute; right: 16px; bottom: 12px; padding: 2px 8px; border: 1px solid var(--bx-border); border-radius: var(--bx-radius); background: var(--bx-panel); color: var(--bx-muted); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); font-variant-numeric: tabular-nums; pointer-events: none; }
`;

const WIDEST = 1100; // a page is shown no wider
const AT_ONCE = 2;   // pages asked for at once: the backend draws one at a time
const KEEP = 24;     // pictures kept
const WIDTHS = [256, 512, 1024, 1536, 2048];

export function makePages(ask) {
  const el = document.createElement('div');
  el.className = 'pgv';
  let sizes = null, err = '', at = 1, gen = 0, busy = 0, dead = false;
  const got = new Map();  // page → {url, w} | {bad: why}
  const near = new Set();
  let seen = null;

  const widthOf = () => Math.max(120, Math.min(WIDEST, (el.querySelector('.pgs')?.clientWidth || 424) - 24));
  const wanted = () => WIDTHS.find((w) => w >= widthOf() * Math.min(2, globalThis.devicePixelRatio || 1) * 0.9) || WIDTHS.at(-1);

  async function load() {
    const g = ++gen;
    try {
      const p = await ask.pages();
      if (g !== gen) return;
      for (const x of got.values()) if (x.url) URL.revokeObjectURL(x.url);
      got.clear();
      sizes = p.sizes || []; err = '';
    } catch (e) { if (g !== gen) return; err = said(e); }
    draw();
  }

  // more: the pages in sight and beside, nearest first
  function more() {
    if (dead || !sizes) return;
    const w = wanted();
    const todo = [...near].filter((n) => { const x = got.get(n); return !x || (x.url && x.w < w); }).sort((a, b) => Math.abs(a - at) - Math.abs(b - at));
    for (const n of todo) {
      if (busy >= AT_ONCE) return;
      const g = gen, had = got.get(n);
      busy++;
      if (!had) got.set(n, { wait: true });
      ask.page(n, w).then((b) => { if (g !== gen || dead) return; if (had && had.url) URL.revokeObjectURL(had.url); got.set(n, { url: URL.createObjectURL(b), w }); }, (e) => { if (g === gen) got.set(n, had && had.url ? { ...had, w } : { bad: said(e) }); })
        .finally(() => { busy--; if (g === gen && !dead) { far(); draw(); more(); } });
    }
  }
  function far() {
    const kept = [...got.keys()].filter((n) => got.get(n).url && !near.has(n)).sort((a, b) => Math.abs(b - at) - Math.abs(a - at));
    for (const n of kept.slice(0, Math.max(0, got.size - KEEP))) { URL.revokeObjectURL(got.get(n).url); got.delete(n); }
  }

  const scrolled = () => {
    const box = el.querySelector('.pgs'), mid = box.scrollTop + box.clientHeight / 3;
    let n = 1;
    for (const p of box.children) { if (p.offsetTop > mid) break; n = +p.dataset.page || n; }
    if (n !== at) { at = n; draw(); }
  };

  function draw() {
    if (dead) return;
    el.setAttribute('aria-busy', sizes || err ? 'false' : 'true');
    if (err) { render(html`<div class="shsay err">${err}</div>`, el); return; }
    const w = widthOf();
    render(html`<div class="pgs" tabindex="0" role="document" aria-label="Pages" @scroll=${scrolled}>${(sizes || [[612, 792]]).map(([pw, ph], i) => {
      const x = sizes && got.get(i + 1);
      return html`<div class="pg" data-page=${i + 1} style=${`width:${w}px;aspect-ratio:${pw || 612} / ${ph || 792}`}>${x && x.url ? html`<img alt=${`Page ${i + 1}`} src=${x.url}>` : x && x.bad ? html`<div class="pgw">${x.bad}</div>` : nothing}</div>`;
    })}</div>${sizes && sizes.length > 1 ? html`<div class="pgn" aria-live="off">${at} / ${sizes.length}</div>` : nothing}`, el);
    watch();
  }

  function watch() {
    const box = el.querySelector('.pgs');
    if (!box || !sizes) return;
    if (!seen || seen.root !== box) {
      seen?.o.disconnect();
      const o = new IntersectionObserver((list) => { for (const e of list) { const n = +e.target.dataset.page; if (e.isIntersecting) near.add(n); else near.delete(n); } more(); }, { root: box, rootMargin: '60% 0px' });
      seen = { root: box, o, on: new WeakSet() };
    }
    for (const p of box.children) if (!seen.on.has(p)) { seen.on.add(p); seen.o.observe(p); }
  }

  const fit = new ResizeObserver(() => { draw(); more(); });
  fit.observe(el);
  draw();
  return { el, load, close() { dead = true; gen++; fit.disconnect(); seen?.o.disconnect(); for (const x of got.values()) if (x.url) URL.revokeObjectURL(x.url); } };
}

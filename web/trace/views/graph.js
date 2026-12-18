/**
 * trace/views/graph.js — the Graph view (D355; kit revision 2): the
 * trajectory over time on our own canvas.
 *
 * Lanes, top to bottom: the overview's phases (when one was written), the
 * findings, the context of the root run (a column per call, stacked by
 * group, the cached prefix hatched, compactions as folds, the window and
 * the budget dashed), each sub-run (joined by its spawn and its delivery),
 * the sub-agent and coding-agent sessions it started, the turns (the
 * person's messages), the tool calls (loops as one bracket), the events
 * (approvals as long as they waited, holds, retries, errors, switches,
 * caps), a dimension strip (out tokens, latency, cost, cached share,
 * held, new input), the axis (calls, or time with idle gaps drawn short)
 * and the minimap. The prompt cache over every column (graph-main.js): the
 * cached part muted under a line, new input at full colour, a miss's and a
 * break's spans striped, a mark above each (model/cache.js reads the
 * verdicts in the background). Wheel or +/− zooms, drag or the minimap
 * pans, a click selects, a double-click inspects, a right-click is the
 * ref's menu. The token axis has its own scale (kit revision 4): Taller,
 * Shorter and Fit height, Shift+wheel around the pointer (a plain wheel
 * over the axis's gutter too), Shift+↑ Shift+↓ and h, a drag on the gutter
 * (a double-click there fits); taller than the view, a drag pans it.
 */
import { html, render, nothing } from '/vendor/lit-all.min.js';
import { styleTag, GROUP_TOKENS } from './css.js';
import { buildModel, layoutLanes, laneAt } from './graph-model.js';
import { drawFrame, miniProfile, dimMax, DIM_NAMES, dimLabel } from './graph-draw.js';
import { axisTop } from './graph-main.js';
import { GROUPS } from '../model/index.js';
import { ledgerOf } from '../model/cache.js';
import { tok, dur, usd, pct, stepWords, refParts, kindWords, GROUP_WORDS, clock, CACHE_WORDS, cacheCause } from '../words.js';

const GUTTER = 92;
const CSS = `
.wrap { flex: 1; min-height: 0; position: relative; }
canvas { position: absolute; inset: 0; width: 100%; height: 100%; cursor: crosshair; touch-action: none; }
canvas:focus-visible { outline: var(--bx-focus-outline); outline-offset: -3px; }
canvas.grab { cursor: grabbing; }
.tip { position: absolute; z-index: 3; pointer-events: none; max-width: 420px; padding: 6px 9px; background: var(--bx-panel); border: 1px solid var(--bx-border-strong);
  border-radius: var(--bx-radius); box-shadow: var(--bx-shadow-pop); font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.tip b { font: var(--bx-font-ui); letter-spacing: var(--bx-tracking-ui); display: block; margin-bottom: 2px; }
.tip .r { display: flex; gap: 10px; justify-content: space-between; color: var(--bx-muted); }
.tip .r span:last-child { color: var(--bx-text); font-variant-numeric: tabular-nums; }
.tip .gs { display: grid; grid-template-columns: 10px 1fr auto; gap: 2px 6px; align-items: center; margin-top: 4px; }
.legend { flex: none; display: flex; flex-wrap: wrap; gap: 4px 14px; padding: 4px 10px; border-top: 1px solid var(--bx-border); color: var(--bx-muted);
  font: var(--bx-font-meta); letter-spacing: var(--bx-tracking-meta); }
.legend span { display: inline-flex; align-items: center; gap: 5px; }
.legend .hatch { width: 14px; height: 10px; border: 1px solid var(--bx-border-strong);
  background: repeating-linear-gradient(135deg, var(--bx-muted) 0 2px, transparent 2px 5px); }
.legend .cs { position: relative; overflow: hidden; width: 12px; height: 14px; background: var(--bx-term-blue); }
.legend .cs::after { content: ''; position: absolute; left: 0; right: 0; bottom: 0; height: 9px; border-top: 2px solid var(--bx-text); background: var(--bx-bg); opacity: .6; }
.legend .ms { background: repeating-linear-gradient(45deg, var(--bx-warn) 0 3px, var(--bx-bg) 3px 6px); }
.legend .lo { background: repeating-linear-gradient(-45deg, var(--bx-danger) 0 3px, var(--bx-bg) 3px 6px); }
.legend svg { flex: none; }
.legend .lt { display: none; }
@media (max-width: 700px) { .legend .lt { display: inline-flex; } .legend:not(.open) > span:not(.lt) { display: none; } }
canvas.ns { cursor: ns-resize; }
`;

export function mount(el, api) {
  const root = el.attachShadow({ mode: 'open' });
  root.innerHTML = `${styleTag(CSS)}<div class="v"><div class="bar"></div><div class="wrap"><canvas tabindex="0" role="img" aria-label="The trajectory: the context of every call over time"></canvas><div class="tip" hidden></div></div><div class="legend"></div></div>`;
  const bar = root.querySelector('.bar'), wrap = root.querySelector('.wrap'), canvas = root.querySelector('canvas'), tip = root.querySelector('.tip'), legend = root.querySelector('.legend');
  const ctx = canvas.getContext('2d');
  const S = {
    mode: 'calls', log: false, dim: 'out', view: { u0: 0, k: 1 }, fitted: false,
    M: null, lanes: [], W: 0, H: 0, dpr: 1, C: null, F: null, pattern: null, mini: null, dimMax: 1,
    hover: null, hoverX: null, dirty: true, raf: 0, frames: [], drag: null, recipes: new Map(), want: new Set(), loading: 0,
    vz: { k: 1, v0: 0 }, cache: null, cacheRun: null, pat: null,
  };
  const reduced = globalThis.matchMedia?.('(prefers-reduced-motion: reduce)').matches;

  // ---- theme ----
  function readTheme() {
    const t = (n) => api.color(n);
    const g = {};
    for (const k of GROUPS) g[k] = t(GROUP_TOKENS[k]);
    S.C = {
      g, bg: t('--bx-bg'), code: t('--bx-code-bg'), panel: t('--bx-panel'), panel2: t('--bx-panel-2'), border: t('--bx-border'), borderStrong: t('--bx-border-strong'),
      text: t('--bx-text'), muted: t('--bx-muted'), subtle: t('--bx-subtle'), accent: t('--bx-accent'), focus: t('--bx-focus'), warn: t('--bx-warn'), danger: t('--bx-danger'),
      ok: t('--bx-ok'), info: t('--bx-info'), selection: t('--bx-selection'), agent: t('--bx-part-tab-agent'), agentBg: t('--bx-hover'), toolOk: t('--bx-term-white'),
      dim: t('--bx-term-cyan'), dimPart: t('--bx-term-blue'),
      term: { blue: t('--bx-term-blue'), magenta: t('--bx-term-magenta'), cyan: t('--bx-term-cyan'), green: t('--bx-term-green'), yellow: t('--bx-term-yellow'), red: t('--bx-term-red'), subtle: t('--bx-subtle') },
    };
    const sans = t('--bx-sans') || 'sans-serif', mono = t('--bx-mono') || 'monospace';
    S.F = { meta: `450 13px ${sans}`, ui: `450 14px ${sans}`, mono: `13px ${mono}` };
    const p = canvas.ownerDocument.createElement('canvas');
    p.width = 6; p.height = 6;
    const pc = p.getContext('2d');
    pc.strokeStyle = S.C.bg; pc.lineWidth = 1.6; pc.globalAlpha = 0.6;
    pc.beginPath(); pc.moveTo(-1, 7); pc.lineTo(7, -1); pc.moveTo(5, 7); pc.lineTo(7, 5); pc.moveTo(-1, 1); pc.lineTo(1, -1); pc.stroke();
    S.pattern = ctx.createPattern(p, 'repeat');
    // a miss's span: caution stripes of the warn colour; what a break sent again: the danger colour's, the other way
    const stripes = (fg, dir) => {
      const q = canvas.ownerDocument.createElement('canvas');
      q.width = 8; q.height = 8;
      const c = q.getContext('2d');
      c.fillStyle = S.C.bg; c.fillRect(0, 0, 8, 8);
      c.strokeStyle = fg; c.lineWidth = 3; c.beginPath();
      for (const o of [-8, 0, 8]) { if (dir > 0) { c.moveTo(o, 8); c.lineTo(o + 8, 0); } else { c.moveTo(o, 0); c.lineTo(o + 8, 8); } }
      c.stroke();
      return ctx.createPattern(q, 'repeat');
    };
    S.pat = { cached: S.pattern, miss: stripes(S.C.warn, 1), lost: stripes(S.C.danger, -1) };
    paintLegend();
  }

  // ---- data ----
  function rebuild() {
    if (!api.head) return;
    const keepFit = S.fitted;
    const old = S.M;
    S.M = buildModel(api, { mode: S.mode });
    S.dimMax = dimMax(api.calls, S.dim);
    S.mini = null;
    startCache();
    if (!old || keepFit) fit(); else clampView();
    S.dirty = true;
    schedule();
  }
  /** The cache's verdicts: the ledger's rows at once, the drops' two requests read in the background after the first paint. */
  let cacheTimer = 0, cacheEmit = 0;
  function startCache() {
    const L = ledgerOf(api.dbg);
    S.cache = L;
    if (!L || !L.readCall || S.cacheRun?.n === L.n) return;
    S.cacheRun?.stop();
    S.cacheRun = { n: L.n, stop() {} };
    clearTimeout(cacheTimer);
    cacheTimer = setTimeout(() => {
      const told = () => { S.dirty = true; schedule(); if (!cacheEmit) cacheEmit = setTimeout(() => { cacheEmit = 0; api.dbg?.emit?.('cache'); }, 250); };
      const r = L.readSuspects(told, { yield: () => new Promise((res) => setTimeout(res, 0)) });
      S.cacheRun = { n: L.n, stop: r.stop, done: r.done };
      r.done.then(told);
    }, 300);
  }

  // ---- the token axis's own scale: k the magnification, v0 the view's bottom as a share of the axis ----
  const mainLane = () => S.lanes.find((l) => l.id === 'main');
  const kvMax = () => Math.min(500, Math.max(1, (S.M?.calls.count ? axisTop(S.M) : 1) / 256)); // at most: 256 tokens over the lane
  function vclamp() { const v = S.vz; v.k = Math.min(kvMax(), Math.max(1, v.k)); v.v0 = Math.max(0, Math.min(1 - 1 / v.k, v.v0)); }
  function vzoomAt(f, y) {
    const l = mainLane();
    if (!l) return;
    const base = l.y + l.h - 2, span = base - (l.y + 16), v = S.vz;
    const yy = Math.min(base, Math.max(l.y + 16, y ?? base));
    const at = v.v0 + (base - yy) / (v.k * span);
    v.k *= f; vclamp();
    v.v0 = at - (base - yy) / (v.k * span); vclamp();
    S.dirty = true; schedule(); paintBar();
  }
  function vpanBy(dy) { const l = mainLane(); if (!l) return; S.vz.v0 += dy / (S.vz.k * Math.max(1, l.h - 18)); vclamp(); S.dirty = true; schedule(); }
  function vfit() { S.vz = { k: 1, v0: 0 }; S.dirty = true; schedule(); paintBar(); }
  /** Where Taller and Shorter zoom around: the top of the current call's stack, else the lane's middle. */
  function vpivot() {
    const l = mainLane();
    if (!l) return null;
    const n = api.current();
    if (n && S.G?.Yl && S.M?.calls.count) return Math.min(l.y + l.h - 2, Math.max(l.y + 16, S.G.Yl(S.M.calls.num('in', n))));
    return l.y + l.h / 2;
  }
  const inAxis = (x, y) => { const l = mainLane(); return !!l && x < GUTTER && y >= l.y && y < l.y + l.h; };

  function fit() {
    if (!S.M) return;
    S.view = { u0: 0, k: Math.max(1e-6, plotW() / S.M.x.total) };
    S.fitted = true;
  }
  const plotW = () => Math.max(50, S.W - GUTTER - 8);
  const kMin = () => plotW() / (S.M?.x.total || 1);
  const kMax = () => (S.M?.x.mode === 'time' ? 400 : 160);
  function clampView() {
    const v = S.view;
    v.k = Math.min(kMax(), Math.max(kMin(), v.k));
    const span = plotW() / v.k;
    v.u0 = Math.max(0, Math.min((S.M?.x.total || 0) - span, v.u0));
    S.fitted = Math.abs(v.k - kMin()) < 1e-9 * Math.max(1, v.k);
  }
  function zoomAt(f, x) {
    const v = S.view;
    const u = v.u0 + (x - GUTTER) / v.k;
    v.k *= f;
    clampView();
    v.u0 = u - (x - GUTTER) / v.k;
    clampView();
    S.dirty = true;
    schedule();
  }
  function panBy(dx) { S.view.u0 -= dx / S.view.k; clampView(); S.dirty = true; schedule(); }
  function centerOn(u, k) {
    if (k) S.view.k = k;
    S.view.u0 = u - plotW() / S.view.k / 2;
    clampView();
    S.dirty = true;
    schedule();
  }

  // ---- the frame ----
  function schedule() { if (!S.raf) S.raf = requestAnimationFrame(frame); }
  function frame() {
    S.raf = 0;
    if (!S.M || !S.dirty || !S.W) return;
    S.dirty = false;
    const t0 = performance.now();
    const ov = api.dbg?.overview?.() || null;
    S.lanes = layoutLanes(S.M, S.H, { overview: !!ov, dimLabel: dimLabel(S.dim) });
    if (!S.mini || S.mini.v.length !== Math.floor(plotW())) S.mini = miniProfile(S.M, plotW());
    const [k, id] = refParts(api.selection());
    const cur = api.current();
    const G = {
      ctx, W: S.W, H: S.H, C: S.C, F: S.F, M: S.M, lanes: S.lanes, plot: { x0: GUTTER, w: plotW() }, view: S.view, u1: S.view.u0 + plotW() / S.view.k,
      opts: { log: S.log, dim: S.dim }, pattern: S.pattern, pat: S.pat, cache: S.cache, vz: S.vz, recipes: S.recipes, search: api.dbg?.search?.mask || null, findings: api.findings(),
      overview: ov, sel: api.selection(), cur, selCmp: k === 'cmp' ? id : null, selPart: k === 'part' ? id : null, selRun: k === 'run' ? id : null,
      hoverX: S.hoverX, miniProfile: S.mini, dimMax: S.dimMax, band: bandOf(k, id), kindColor: (kd) => { const def = api.kind(kd); return def ? api.color(def.token) : null; },
    };
    ctx.setTransform(S.dpr, 0, 0, S.dpr, 0, 0);
    drawFrame(G);
    S.G = G;
    const ms = performance.now() - t0;
    S.frames.push(ms);
    if (S.frames.length > 240) S.frames.shift();
    wantRecipes();
  }
  function bandOf(k, id) {
    const M = S.M;
    if (k === 'finding') { const f = api.findings().find((x) => x.id === id); if (f?.calls) return [M.x.u0(f.calls[0]), M.x.u1(f.calls[1])]; }
    if (k === 'run') { const s = M.subs.find((x) => x.id === id); if (s) return [M.x.u0(s.list[0]), M.x.u1(s.list[s.list.length - 1])]; }
    if (k === 'analysis' && S.hoverPhase) return null;
    return null;
  }

  // the parts of each column, once columns are wide enough to show them
  let wantTimer = 0;
  function wantRecipes() {
    const M = S.M;
    if (!M || S.mode !== 'calls' || S.view.k < 14 || !M.calls.count) return;
    const a = M.x.callAt(S.view.u0), b = Math.min(M.calls.count, M.x.callAt(S.view.u0 + plotW() / S.view.k) + 1);
    if (b - a > 120) return;
    clearTimeout(wantTimer);
    wantTimer = setTimeout(async () => {
      const todo = [];
      for (let n = a; n <= b; n++) if (!S.recipes.has(n) && !S.want.has(n)) todo.push(n);
      for (const n of todo) S.want.add(n);
      let i = 0;
      const next = async () => {
        while (i < todo.length) {
          const n = todo[i++];
          try { S.recipes.set(n, await api.whole(n)); S.cache?.read(n); } catch { /* drawn by group */ }
          S.want.delete(n);
          S.dirty = true; schedule();
        }
      };
      await Promise.all([next(), next(), next(), next()]);
      if (S.recipes.size > 400) for (const k of [...S.recipes.keys()].slice(0, S.recipes.size - 400)) S.recipes.delete(k);
    }, 120);
  }

  // ---- size ----
  const ro = new ResizeObserver(() => {
    const r = wrap.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return; // hidden: keep the view as it was
    S.dpr = globalThis.devicePixelRatio || 1;
    S.W = Math.max(1, Math.round(r.width)); S.H = Math.max(1, Math.round(r.height));
    canvas.width = Math.round(S.W * S.dpr); canvas.height = Math.round(S.H * S.dpr);
    if (S.fitted) fit(); else clampView();
    S.mini = null;
    S.dirty = true;
    frame();
  });
  ro.observe(wrap);

  // ---- pointing ----
  function hitAt(x, y) {
    const G = S.G;
    if (!G) return null;
    let best = null;
    for (const h of G.hits) if (x >= h.x0 && x <= h.x1 && y >= h.y0 && y <= h.y1 && (!best || (h.prio || 0) >= (best.prio || 0))) best = h;
    if (best) return best;
    const lane = laneAt(S.lanes, y);
    if (!lane || x < GUTTER || !S.M.calls.count) return null;
    if (lane.id === 'mini' || lane.id === 'axis') return { kind: lane.id };
    const u = S.view.u0 + (x - GUTTER) / S.view.k;
    let n = S.M.x.callAt(u);
    if (lane.id === 'main' || lane.id === 'dim' || lane.id === 'findings' || lane.id === 'phases') {
      if (u > S.M.x.u1(n) && n < S.M.calls.count && u - S.M.x.u1(n) > S.M.x.u0(n + 1) - u) n++;
      return { kind: 'call', ref: `call:${n}`, n, lane: lane.id };
    }
    return null;
  }
  canvas.addEventListener('pointermove', (e) => {
    const r = canvas.getBoundingClientRect();
    const x = e.clientX - r.left, y = e.clientY - r.top;
    if (S.drag) {
      if (S.drag.mini) { miniTo(x); return; }
      if (S.drag.axis) { vzoomAt(Math.exp((S.drag.y - e.clientY) * 0.01), S.drag.at); S.drag.y = e.clientY; return; } // up: taller
      const dx = e.clientX - S.drag.x;
      if (Math.abs(dx) > 3 || Math.abs(e.clientY - S.drag.y0) > 3) S.drag.moved = true;
      S.view.u0 = S.drag.u0 - dx / S.view.k;
      clampView();
      if (S.vz.k > 1) { vpanBy(e.clientY - S.drag.y); S.drag.y = e.clientY; }
      S.dirty = true; schedule();
      return;
    }
    canvas.classList.toggle('ns', inAxis(x, y));
    S.hoverX = x >= GUTTER ? x : null;
    S.hover = hitAt(x, y);
    S.dirty = true; schedule();
    showTip(S.hover, x, y);
  });
  canvas.addEventListener('pointerleave', () => { S.hoverX = null; S.hover = null; tip.hidden = true; S.dirty = true; schedule(); });
  canvas.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    const r = canvas.getBoundingClientRect();
    const x = e.clientX - r.left, y = e.clientY - r.top;
    const lane = laneAt(S.lanes, y);
    canvas.setPointerCapture(e.pointerId);
    if (lane?.id === 'mini') { S.drag = { mini: true }; miniTo(x); return; }
    if (inAxis(x, y)) { S.drag = { axis: true, y: e.clientY, at: y }; return; } // the axis's gutter: drag up taller, down shorter
    S.drag = { x: e.clientX, y: e.clientY, y0: e.clientY, u0: S.view.u0, moved: false, hit: hitAt(x, y) };
    canvas.classList.add('grab');
  });
  const endDrag = () => {
    const d = S.drag;
    S.drag = null;
    canvas.classList.remove('grab');
    if (d && !d.moved && !d.mini && !d.axis && d.hit?.ref) {
      if (d.hit.n && refParts(d.hit.ref)[0] === 'part') { api.dbg.cur = d.hit.n; api.dbg._lastCall = d.hit.n; }
      api.select(d.hit.ref);
    }
  };
  canvas.addEventListener('pointerup', endDrag);
  canvas.addEventListener('pointercancel', () => { S.drag = null; canvas.classList.remove('grab'); });
  canvas.addEventListener('dblclick', (e) => {
    const r = canvas.getBoundingClientRect();
    if (inAxis(e.clientX - r.left, e.clientY - r.top)) { vfit(); return; }
    const h = hitAt(e.clientX - r.left, e.clientY - r.top);
    if (h?.ref) { if (h.n && refParts(h.ref)[0] === 'part') { api.dbg.cur = h.n; api.dbg._lastCall = h.n; } api.select(h.ref); api.show('inspector'); }
    else if (h?.kind === 'mini' || h?.kind === 'axis') { fit(); S.dirty = true; schedule(); }
  });
  canvas.addEventListener('contextmenu', (e) => {
    const r = canvas.getBoundingClientRect();
    const h = hitAt(e.clientX - r.left, e.clientY - r.top);
    if (!h?.ref) return;
    e.preventDefault();
    if (h.n && refParts(h.ref)[0] === 'part') { api.dbg.cur = h.n; api.dbg._lastCall = h.n; }
    const zoom = { label: 'Zoom to this call', run: () => centerOn((S.M.x.u0(h.n) + S.M.x.u1(h.n)) / 2, Math.max(S.view.k, 40)) };
    const inspect = h.kind === 'cache' ? [{ label: h.item.kind === 'break' && h.item.part ? 'Show where the cache broke in the request' : 'Show the request', run: () => { api.select(h.ref); api.show('inspector'); } }, zoom] : [];
    api.menu(h.ref, e, h.kind === 'call' ? [zoom] : inspect);
  });
  canvas.addEventListener('wheel', (e) => {
    e.preventDefault();
    const r = canvas.getBoundingClientRect();
    const x = e.clientX - r.left;
    const dx = e.deltaMode === 1 ? e.deltaX * 16 : e.deltaX, dy = e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY;
    // Shift+wheel: the token axis, around the pointer (a browser may turn a shifted wheel sideways: either delta); a plain wheel over the axis's gutter too
    if (e.shiftKey || inAxis(x, e.clientY - r.top)) { vzoomAt(Math.exp(-(Math.abs(dy) >= Math.abs(dx) ? dy : dx) * 0.0025), e.clientY - r.top); return; }
    if (Math.abs(dx) > Math.abs(dy)) { panBy(-dx); return; }
    zoomAt(Math.exp(-dy * (e.ctrlKey ? 0.01 : 0.0025)), Math.max(GUTTER, x));
  }, { passive: false });
  function miniTo(x) {
    const u = ((x - GUTTER) / plotW()) * S.M.x.total;
    centerOn(u);
  }
  /** The graph's own keys (the canvas's, and the app's while the graph is in view): + − 0 t l, Shift+↑ Shift+↓ h; ↑ ↓ on the canvas pan a tall stack. */
  function key(e) {
    if (e.ctrlKey || e.metaKey || e.altKey || !S.M) return false;
    const up = e.key === 'ArrowUp', down = e.key === 'ArrowDown';
    if (e.shiftKey && (up || down)) { vzoomAt(up ? 1.5 : 1 / 1.5, vpivot()); e.preventDefault(); e.stopPropagation(); return true; }
    if (e.key === 'h') { vfit(); e.preventDefault(); e.stopPropagation(); return true; }
    if ((up || down) && e.currentTarget === canvas && S.vz.k > 1) { vpanBy(up ? 40 : -40); e.preventDefault(); e.stopPropagation(); return true; }
    const mid = GUTTER + plotW() / 2;
    const cx = api.current() ? Math.min(GUTTER + plotW(), Math.max(GUTTER, GUTTER + (S.M.x.u0(api.current()) - S.view.u0) * S.view.k)) : mid;
    if (e.key === '+' || e.key === '=') { zoomAt(1.6, cx); e.preventDefault(); e.stopPropagation(); }
    else if (e.key === '-' || e.key === '_') { zoomAt(1 / 1.6, cx); e.preventDefault(); e.stopPropagation(); }
    else if (e.key === '0') { fit(); S.vz = { k: 1, v0: 0 }; S.dirty = true; schedule(); paintBar(); e.preventDefault(); e.stopPropagation(); }
    else if (e.key === 't') { setMode(S.mode === 'calls' ? 'time' : 'calls'); e.preventDefault(); e.stopPropagation(); }
    else if (e.key === 'l') { S.log = !S.log; S.dirty = true; schedule(); paintBar(); e.preventDefault(); e.stopPropagation(); }
    else return false;
    return true;
  }
  canvas.addEventListener('keydown', key);

  // ---- the tooltip ----
  function showTip(h, x, y) {
    if (!h || !h.kind || h.kind === 'mini' || h.kind === 'axis') { tip.hidden = true; return; }
    const t = tipOf(h);
    if (!t) { tip.hidden = true; return; }
    render(t, tip);
    tip.hidden = false;
    S.tipX = x; S.tipY = y;
    const w = tip.offsetWidth, hh = tip.offsetHeight;
    tip.style.left = `${Math.min(S.W - w - 4, x + 14)}px`;
    tip.style.top = `${Math.max(4, Math.min(S.H - hh - 4, y + 14))}px`;
  }
  const row = (k, v) => html`<div class="r"><span>${k}</span><span>${v}</span></div>`;
  /** A call's cache in words: the provider's counts, and the verdict (read on hover when it is only the index's guess). */
  function cacheRows(n, h) {
    const c = S.M.calls, inn = c.num('in', n), cached = c.num('cached', n);
    const L = S.cache;
    let v = L?.verdict(n);
    if (v && !v.exact && L.readCall && v.prev && v.kind !== 'other') L.read(n).then(() => { if (S.hover === h) showTip(h, S.tipX, S.tipY); });
    const partWords = v?.part ? `${kindWords(v.partKind)}${api.parts.meta(v.part) ? ` (${api.provLabel(api.parts.meta(v.part))})` : ''}` : '';
    return html`${cached >= 0 ? html`${row('cached', `${tok(cached)}, ${pct(inn > 0 ? cached / inn : 0)}: read from the provider's cache`)}${row('new input', `${tok(Math.max(0, inn - cached))}: sent and billed in full`)}`
      : row('cached', 'not known: the provider did not say')}
      ${v?.exact && v.prev && v.kind !== 'other' ? row('could be cached', `${tok(v.could)}: call ${v.prev} sent it unchanged (estimated)`) : nothing}
      ${v?.kind === 'drop' ? row('cache', `read much less than call ${v.prev} sent: reading the two requests…`) : nothing}
      ${v?.kind === 'miss' ? row('cache miss', `${tok(v.missed)} missed; ${cacheCause(v)}`) : nothing}
      ${v?.kind === 'break' && (v.cause === 'part' || v.cause === 'envelope') ? row('cache break', `${cacheCause(v, partWords)}; ${tok(v.lost)} sent again in full`) : nothing}
      ${v?.kind === 'break' && (v.cause === 'compaction' || v.cause === 'model') ? row('cache break', cacheCause(v)) : nothing}`;
  }
  function tipOf(h) {
    const M = S.M, c = M.calls;
    switch (h.kind) {
      case 'cache': {
        const v = h.item;
        const what = v.kind === 'miss' ? 'Cache miss' : v.kind === 'break' ? 'Cache break' : 'Read much less from the cache';
        return html`<b>${what} at call ${v.n}</b>${row('in', tok(c.num('in', v.n)))}${cacheRows(v.n, h)}
          <div style="margin-top:4px">${v.kind === 'break' && v.part ? 'Click: the request, at the part where it broke.' : 'Click: select the call; double-click: its request.'}</div>`;
      }
      case 'call': {
        const n = h.n;
        const inn = c.num('in', n);
        const gs = M.hasGroups ? GROUPS.map((g) => [g, g === 'other' ? -1 : c.group(g, n)]).filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]).slice(0, 5) : [];
        const flags = ['retry', 'held', 'attempts', 'compacted', 'reconstructed', 'switched', 'cut'].filter((f) => c.flag(n, f));
        return html`<b>Call ${n}</b>
          ${row('run', `${c.str('run', n)} ${c.str('purpose', n)}`)}${row('model', c.str('model', n))}
          ${row('in', tok(inn))}${cacheRows(n, h)}${row('out', tok(c.num('out', n)))}
          ${row('took', dur(c.num('ms', n)))}${row('cost', usd(c.num('cost', n) >= 0 ? c.num('cost', n) / 1e6 : null))}
          ${c.str('status', n) !== 'ok' ? row('status', c.str('status', n)) : nothing}${flags.length ? row('flags', flags.join(', ')) : nothing}
          ${gs.length ? html`<div class="gs">${gs.map(([g, v]) => html`<i class="sw" style="background:var(${GROUP_TOKENS[g]})"></i><span>${GROUP_WORDS[g]}</span><span>${tok(v)}</span>`)}</div>` : nothing}`;
      }
      case 'part': {
        const e = h.item, meta = api.parts.meta(e.h);
        const text = api.parts.text(e.h);
        if (meta === undefined) api.parts.ensure([e.h]).then(() => { if (S.hover === h) showTip(h, parseFloat(tip.style.left) - 14, parseFloat(tip.style.top) - 14); });
        return html`<b>${kindWords(e.kind)}</b>${row('call', h.n)}${row('tokens', tok(e.tokens))}${row('bytes', e.len)}${h.cached ? row('cache', 'in the cached prefix') : nothing}
          ${meta ? row('from', api.provLabel(meta)) : nothing}${meta ? row('held by', `${meta.uses} calls, ${meta.first}–${meta.last}`) : nothing}
          ${text ? html`<div style="margin-top:4px;color:var(--bx-text);white-space:pre-wrap;max-height:120px;overflow:hidden">${text.slice(0, 280)}</div>` : nothing}`;
      }
      case 'cmp': {
        const k = h.item;
        return html`<b>Compaction ${k.id}</b>${row('why', k.reason)}${row('budget', k.budget ? `${tok(k.budget)} (${k.budgetFrom || 'budget'})` : 'not known')}
          ${row('prompt', tok(k.promptTokens))}${row('saved by masking', tok(k.savedTokens))}${row('summary', tok(k.summaryTokens))}
          ${row('masked', `${k.masked.length} messages`)}${row('folded', `${k.folded.length} messages`)}${k.summaryCall ? row('summary written by', `call ${k.summaryCall}`) : nothing}
          ${k.tight ? row('tight', 'the budget left less room than it should') : nothing}${row('between calls', `${k.before} and ${k.after || 'none yet'}`)}`;
      }
      case 'tool': { const t = h.item; return html`<b>${t.name}</b>${row('args', t.argsPreview)}${row('status', t.status)}${row('took', dur(t.ms))}${row('asked by', `call ${t.call}`)}${t.cut ? row('result', 'cut by a cap') : nothing}${t.spawned ? row('started', t.spawned) : nothing}`; }
      case 'loop': { const l = h.item; return html`<b>${l.kind === 'repeat' ? 'Repeated' : 'Alternating'}: ${l.name}</b>${row('times', l.count)}${row('calls', `${l.from}–${l.to}`)}`; }
      case 'step': return html`<b>${stepWords(h.item)}</b>${row('at', clock(h.item.at))}${h.item.run ? row('run', h.item.run) : nothing}`;
      case 'finding': { const f = h.item; return html`<b>${f.title || f.detector}</b><div style="color:var(--bx-text)">${f.text}</div>${row('detector', f.detector)}${f.calls ? row('calls', `${f.calls[0]}–${f.calls[1]}`) : nothing}${f.possible ? row('', 'possible: for the analyst to confirm') : nothing}`; }
      case 'phase': { const p = h.item; return html`<b>${p.title} (${p.kind})</b><div style="color:var(--bx-text)">${p.summary}</div>${row('calls', `${p.calls[0]}–${p.calls[1]}`)}${row('outcome', p.outcome)}${row('confidence', pct(p.confidence))}`; }
      case 'session': { const s = h.item; return html`<b>${s.provider}: ${s.title}</b>${row('status', s.status)}${row('model calls', s.llm === 'own' ? 'its own sign-in: not visible to xbind' : 'through the connector')}<div>Double-click to open its own trajectory.</div>`; }
      case 'run': { const s = h.item; return html`<b>${s.title}</b>${row('class', s.cls)}${row('calls', s.list.length)}${row('status', s.status)}${s.outcome ? row('came to', s.outcome) : nothing}`; }
      case 'turn': { const t = h.item; const p = t.user?.part ? api.parts.text(t.user.part) : ''; return html`<b>Turn ${t.i + 1}</b>${row('calls', `${t.from}–${t.to}`)}${t.end ? row('ended', t.end.stopReason) : nothing}${p ? html`<div style="color:var(--bx-text)">${p.slice(0, 200)}</div>` : nothing}`; }
      default: return null;
    }
  }

  // ---- the toolbar and the legend ----
  function setMode(m) {
    if (S.mode === m) return;
    S.mode = m;
    const cur = api.current();
    S.M = null;
    rebuild();
    if (cur && S.M?.calls.count) centerOn((S.M.x.u0(cur) + S.M.x.u1(cur)) / 2, S.fitted ? undefined : S.view.k);
    paintBar();
  }
  function paintBar() {
    const seg = (on, label, f, title) => html`<button aria-pressed=${on ? 'true' : 'false'} title=${title || label} @click=${f}>${label}</button>`;
    render(html`
      <span class="lbl">Axis</span>
      ${api.calls.count ? html`<span class="seg">${seg(S.mode === 'calls', 'Calls', () => setMode('calls'), 'one column a call (t)')}${seg(S.mode === 'time', 'Time', () => setMode('time'), 'real time, idle over a minute drawn short (t)')}</span>`
        : html`<span class="m" title="no model call was seen: the timeline by time, idle over a minute drawn short">time</span>`}
      <span class="lbl">Tokens</span>
      <span class="seg">${seg(!S.log, 'Linear', () => { S.log = false; S.dirty = true; schedule(); paintBar(); })}${seg(S.log, 'Log', () => { S.log = true; S.dirty = true; schedule(); paintBar(); }, 'logarithmic (l)')}</span>
      ${api.calls.count ? html`<span class="lbl">Strip</span>
      <select aria-label="The strip under the lanes" @change=${(e) => { S.dim = e.target.value; S.dimMax = dimMax(api.calls, S.dim); S.dirty = true; schedule(); }}>
        ${DIM_NAMES.map((d) => html`<option value=${d} ?selected=${d === S.dim}>${dimLabel(d)}</option>`)}
      </select>` : nothing}
      <span class="sp"></span>
      <span class="lbl">Width</span>
      <button class="ib" title="Narrower: zoom out (−; the wheel)" aria-label="Zoom out" @click=${() => zoomAt(1 / 1.6, GUTTER + plotW() / 2)}><bx-icon name="minus"></bx-icon></button>
      <button class="ib" title="Wider: zoom in (+; the wheel)" aria-label="Zoom in" @click=${() => zoomAt(1.6, GUTTER + plotW() / 2)}><bx-icon name="plus"></bx-icon></button>
      <button class="ib" title="Fit the whole trajectory, both ways (0)" @click=${() => { fit(); S.vz = { k: 1, v0: 0 }; S.dirty = true; schedule(); paintBar(); }}>Fit</button>
      ${api.calls.count ? html`<span class="lbl">Height</span>
      <button class="ib" data-vz="shorter" title="Shorter: the token axis (Shift+↓; Shift+wheel)" aria-label="Shorter" ?disabled=${S.vz.k <= 1} @click=${() => vzoomAt(1 / 1.5, vpivot())}><bx-icon name="minus"></bx-icon></button>
      <button class="ib" data-vz="taller" title="Taller: the token axis (Shift+↑; Shift+wheel, or drag the axis up)" aria-label="Taller" @click=${() => vzoomAt(1.5, vpivot())}><bx-icon name="plus"></bx-icon></button>
      <button class="ib" data-vz="fit" title="Fit the height (h; double-click the axis)" aria-pressed=${S.vz.k > 1 ? 'false' : 'true'} @click=${() => vfit()}>${S.vz.k > 1.001 ? `×${S.vz.k < 10 ? S.vz.k.toFixed(1) : Math.round(S.vz.k)}` : 'Fit'}</button>` : nothing}
      ${api.current() ? html`<button class="ib" title="Zoom to the selected call" @click=${() => { const n = api.current(); centerOn((S.M.x.u0(n) + S.M.x.u1(n)) / 2, Math.max(S.view.k, 48)); }}>Zoom to call ${api.current()}</button>` : nothing}`, bar);
  }
  function paintLegend() {
    if (!api.calls.count && api.head) { // the event log alone: no stacks to name
      render(html`<span><i class="sw" style="background:var(${GROUP_TOKENS.sys})"></i>context its agent reported</span>
        <span><i class="sw" style="background:var(--bx-danger)"></i>its window, error</span><span><i class="sw" style="background:var(--bx-ok)"></i>the person's message</span>
        <span><i class="sw" style="background:var(--bx-warn)"></i>a wait, a hold</span>`, legend);
      return;
    }
    const open = legend.classList.contains('open');
    render(html`<span class="lt"><button class="ib" aria-expanded=${open ? 'true' : 'false'} title="What each colour and mark is" @click=${() => { legend.classList.toggle('open'); paintLegend(); }}>${open ? 'Hide the legend' : 'Legend'}</button></span>
      ${GROUPS.map((g) => html`<span><i class="sw" style="background:var(${GROUP_TOKENS[g]})"></i>${GROUP_WORDS[g]}</span>`)}
      <span title=${`${CACHE_WORDS.cached}; ${CACHE_WORDS.fresh}; no line: ${CACHE_WORDS.unknown}`}><i class="sw cs"></i>cached: muted, under the line; new input above it, full colour</span>
      <span title=${`${CACHE_WORDS.miss}. ${CACHE_WORDS.missed}`}><svg width="10" height="10" aria-hidden="true"><circle cx="5" cy="5" r="4.5" fill="var(--bx-warn)"></circle></svg><i class="sw ms"></i>cache miss: could have been cached</span>
      <span title=${CACHE_WORDS.break}><svg width="10" height="10" aria-hidden="true"><path d="M5 0l5 5-5 5-5-5z" fill="var(--bx-danger)"></path></svg><i class="sw lo"></i>cache break: sent again after the change</span>
      <span title="The provider read much less than the call before sent: its two requests are being read to tell a break from a miss"><svg width="10" height="10" aria-hidden="true"><circle cx="5" cy="5" r="4" fill="none" stroke="var(--bx-muted)" stroke-width="1.5"></circle></svg>being read</span>
      <span><i class="sw" style="background:var(--bx-muted);opacity:.4"></i>faint: a call for something else (the summariser, the titler)</span>
      <span><i class="sw" style="background:var(--bx-warn)"></i>compaction</span>
      <span><i class="sw" style="background:var(--bx-danger)"></i>error, cap</span>
      <span><i class="sw" style="background:var(--bx-accent)"></i>search hit, sub-run, switch</span>`, legend);
  }

  // ---- following the rest of the debugger ----
  const offs = [
    api.on('index', () => { rebuild(); paintLegend(); }), api.on('steps', rebuild),
    api.on('findings', () => { S.dirty = true; schedule(); }), api.on('analyses', () => { S.dirty = true; schedule(); }),
    api.on('search', () => { S.dirty = true; schedule(); }),
    api.on('theme', () => { readTheme(); S.dirty = true; schedule(); }),
    api.on('focus', (r) => {
      if (!S.M || !r || !S.M.calls.count) return;
      const a = S.M.x.u0(Math.max(1, r[0])), b = S.M.x.u1(Math.min(S.M.calls.count, r[1]));
      S.view.k = Math.min(kMax(), Math.max(kMin(), (plotW() * 0.9) / Math.max(1, b - a)));
      centerOn((a + b) / 2);
    }),
  ];
  readTheme();
  rebuild();
  paintBar();

  /** What a ref covers on the axis, in units: a finding all its refs and calls, a fold, a session, a sub-run. */
  function extentOf(k, id) {
    const M = S.M, x = M.x;
    let lo = Infinity, hi = -Infinity;
    const take = (a, b) => { if (Number.isFinite(a)) { lo = Math.min(lo, a); hi = Math.max(hi, Number.isFinite(b) ? b : a); } };
    const tool = (tid) => {
      const t = api.steps.tools.get(tid);
      if (!t) return;
      const u = M.toolU.get(t.id);
      take(u, x.mode === 'time' && t.ms > 0 ? x.timeU(t.at - M.head.t0 + t.ms) : u);
    };
    const step = (seq) => { const e = M.events.find((v) => v.s.seq === seq); if (e) take(e.u, e.u1); };
    if (k === 'finding') {
      const f = api.findings().find((v) => v.id === id);
      if (!f) return null;
      if (f.calls && M.calls.count) take(x.u0(f.calls[0]), x.u1(f.calls[1]));
      for (const ref of f.refs) {
        const [rk, rid] = refParts(ref);
        if (rk === 'tool') tool(rid);
        else if (rk === 'step') step(Number(rid));
        else if (rk === 'call' && M.calls.count) take(x.u0(Number(rid)), x.u1(Number(rid)));
        else if (rk === 'cmp') { const fo = x.folds.find((v) => v.cmp.id === rid); if (fo) take(fo.u0, fo.u1); }
      }
    } else if (k === 'cmp') { const fo = x.folds.find((v) => v.cmp.id === id); if (fo) take(fo.u0 - 1, fo.u1 + 1); }
    else if (k === 'session') { const s = M.sessions.find((v) => v.id === id); if (s) take(s.u0, s.u1); }
    else if (k === 'run') { const s = M.subs.find((v) => v.id === id); if (s) take(x.u0(s.list[0]), x.u1(s.list[s.list.length - 1])); }
    else if (k === 'step') step(Number(id));
    else if (k === 'tool') tool(id);
    return Number.isFinite(lo) ? [lo, hi] : null;
  }

  function follow() {
    const M = S.M;
    if (!M) return;
    const [k, id] = refParts(api.selection());
    const n = api.current();
    const r = extentOf(k, id);
    let a = r ? r[0] : null, b = r ? r[1] : null;
    if (a === null && n && M.calls.count) { a = M.x.u0(n); b = M.x.u1(n); }
    if (a === null) return;
    // a finding, a fold or a session too small to see at this zoom: zoom so it takes a third of the view
    if (r && (b - a) * S.view.k < 60) {
      // a third of the view, but with the calls around it in sight (at least 40 in call mode)
      S.view.k = Math.min(kMax(), M.x.mode === 'calls' ? plotW() / 40 : Infinity, Math.max(S.view.k, plotW() / 3 / Math.max(0.5, b - a)));
      centerOn((a + b) / 2);
      return;
    }
    const v0 = S.view.u0, v1 = v0 + plotW() / S.view.k;
    if (b - a > v1 - v0) { S.view.k = Math.max(kMin(), (plotW() * 0.8) / (b - a)); centerOn((a + b) / 2); return; }
    if (a < v0 || b > v1) centerOn((a + b) / 2);
  }

  return {
    select() { follow(); paintBar(); S.dirty = true; schedule(); },
    update() { rebuild(); },
    focus() { canvas.focus({ preventScroll: true }); },
    key,
    destroy() { ro.disconnect(); for (const f of offs) f(); cancelAnimationFrame(S.raf); clearTimeout(wantTimer); clearTimeout(cacheTimer); clearTimeout(cacheEmit); S.cacheRun?.stop(); },
    /** For the UI harness: the frame times, and hands on the view. */
    test() {
      const f = S.frames.slice();
      const sorted = f.slice().sort((a, b) => a - b);
      return {
        frames: f.length, avg: f.reduce((s, x) => s + x, 0) / Math.max(1, f.length), p95: sorted[Math.floor(sorted.length * 0.95)] || 0, max: sorted[sorted.length - 1] || 0,
        k: S.view.k, u0: S.view.u0, total: S.M?.x.total, axis: S.M?.x.mode || S.mode, lanes: S.lanes.map((l) => l.id), reps: S.G?.reps, hits: S.G?.hits.length,
        folds: S.M?.x.folds.length, clusters: S.M?.clusters.length, subs: S.M?.subs.length, sessions: S.M?.sessions.length, recipes: S.recipes.size,
        W: S.W, H: S.H, fitted: S.fitted, laneMs: S.G?.laneMs,
        vz: { ...S.vz }, main: (() => { const l = mainLane(); return l ? { y: l.y, h: l.h } : null; })(), gutter: GUTTER,
        cache: S.cache ? { notable: S.cache.notable().map((v) => ({ n: v.n, kind: v.kind, cause: v.cause, exact: v.exact, part: v.part })), totals: S.cache.totals(), reading: !!S.cacheRun?.done } : null,
        /** Call n's column as drawn: its x span and the y of its top (in), of the cache's line (cached) and of what could have been cached. */
        colOf(n) { const Y = S.G?.Yl, c = S.M?.calls; if (!Y || !c) return null; const x = GUTTER + (S.M.x.u0(n) - S.view.u0) * S.view.k, v = S.cache?.verdict(n);
          return { x0: x, x1: GUTTER + (S.M.x.u1(n) - S.view.u0) * S.view.k, yIn: Y(c.num('in', n)), yCached: c.num('cached', n) >= 0 ? Y(c.num('cached', n)) : null, yCould: v?.exact ? Y(v.could) : null, base: Y.base, top: Y.top, kind: v?.kind }; },
        vzoom(f, y) { vzoomAt(f, y); }, vfit() { vfit(); }, vpan(dy) { vpanBy(dy); },
        reset() { S.frames.length = 0; },
        drawNow() { S.dirty = true; frame(); return S.frames[S.frames.length - 1]; },
        pan(dx) { panBy(dx); }, zoom(f, x) { zoomAt(f, x ?? GUTTER + plotW() / 2); }, fit() { fit(); S.dirty = true; schedule(); },
        mode(m) { setMode(m); }, center(n, k) { centerOn((S.M.x.u0(n) + S.M.x.u1(n)) / 2, k); },
        xOf(n) { return GUTTER + ((S.M.x.u0(n) + S.M.x.u1(n)) / 2 - S.view.u0) * S.view.k; },
        laneY(id) { const l = S.lanes.find((x) => x.id === id); return l ? l.y + l.h / 2 : null; },
        hit(x, y) { const h = hitAt(x, y); return h ? { kind: h.kind, ref: h.ref } : null; },
        hitsNow() { return (S.G?.hits || []).map((h) => ({ kind: h.kind, ref: h.ref, x0: h.x0, x1: h.x1, y0: h.y0, y1: h.y1 })); },
      };
    },
  };
}

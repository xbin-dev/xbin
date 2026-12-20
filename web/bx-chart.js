/**
 * /vendor/bx-chart.js — `<bx-chart>`: a time series drawn in inline SVG, its
 * cursor shared by every chart of its group (D389; docs/frontend-kit.md
 * §Charts). Dependency-free; theme tokens only.
 *
 *   import '/vendor/bx-chart.js';
 *   chart.series = [{ id, label, unit, kind: 'line'|'area'|'bars', stack?, tone?: 0..5, values: [n|null…] }];
 *   chart.t0 = 1766253600; chart.step = 10;   // unix seconds of values[0], seconds a bucket
 *   chart.marks = [{ t, kind, label }];       // ticks on the time axis
 *   chart.bands = [{ values: [0..1…], label }]; // shaded where > 0
 *   chart.ceiling = { value, label };          // a limit line
 *   chart.group = 'runtime';                   // one cursor for the group
 *   chart.heading = 'Memory';                  // the line above the plot
 *   chart.compact = true;                      // a sparkline: no axes, no tooltip
 *
 * The cursor: a pointer over the plot, a touch dragged along it, or ← → (Home,
 * End; Escape clears) with the chart focused puts it at the nearest bucket of
 * every chart of the group in the document: each draws the line there and
 * says its own values at that time in its heading; the one under the pointer
 * or the keyboard also shows a tooltip. A chart whose time doesn't reach the
 * cursor's draws no line and says "—". Leaving clears it on all.
 * `bx-chart-cursor` (bubbles, composed; detail {group, t}, t null when
 * cleared) follows it. Values are a bucket each: n|null, null being "not
 * known" (a gap, never drawn as zero).
 */
import {
  UNITS, formatValue, formatTime, nearestTenUnit, rescale,
  areaPath, bandPath, barPath, bucketAt, bucketWords, crossesDay, domainOf, geometry,
  dm, hm, latestOf, linePath, placeTip, spanWords, stackValues, timeTicks, yTicks,
} from './bx-chart-model.js';

export { UNITS, formatValue, formatTime, nearestTenUnit, rescale };

const AX = 5;        // the strip under the plot: the time ticks and the marks, px
const LIVE_MS = 800; // the screen reader hears the cursor's values at most this often

// ---- the groups: one cursor each, across shadow roots ----------------------
// A registry, not a DOM query: a chart in one shadow root finds the charts of
// its group in another. Kept on globalThis so two copies of this module in
// one document (another URL of it) still share their groups.
const GROUPS = globalThis[Symbol.for('bx-chart.groups')] ||= new Map();

function groupOf(name) {
  let g = GROUPS.get(name);
  if (!g) { g = { name, charts: new Set(), t: null, step: 0, src: null }; GROUPS.set(name, g); }
  return g;
}

// setCursor(g, t, step, by) — the cursor on the bucket starting at t (of
// step seconds) of the chart `by`, the one the person moves over; t null
// clears it. Every chart of the group follows; `by` tells the page.
function setCursor(g, t, step, by) {
  if (g.t === t && (t === null || g.src === by)) return;
  const moved = g.t !== t;
  g.t = t; g.step = t === null ? 0 : step; g.src = t === null ? null : by;
  for (const c of g.charts) c._follow();
  if (moved && by?.isConnected) {
    by.dispatchEvent(new CustomEvent('bx-chart-cursor', { bubbles: true, composed: true, detail: { group: g.name, t } }));
  }
}

// one ResizeObserver for every chart
const SIZES = typeof ResizeObserver === 'function'
  ? new ResizeObserver((entries) => { for (const e of entries) e.target.__bxChart?._resized(); })
  : null;

const CSS = `
:host { display: block; min-width: 0; position: relative; color: var(--bx-text, #E9EAF0);
  font: var(--bx-font-ui, 450 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
:host([hidden]) { display: none; }
.wrap { position: relative; }
.head { display: flex; flex-wrap: wrap; align-items: baseline; column-gap: 12px; row-gap: 0; min-height: 18px; }
.h { font-weight: 600; white-space: nowrap; }
.h:empty { display: none; }
.sv { display: inline-flex; align-items: baseline; gap: 4px; white-space: nowrap; }
.l { color: var(--bx-muted, #A3A6B6); }
.v { font-variant-numeric: tabular-nums; }
.key { display: inline-block; align-self: center; flex: none; background: currentColor; }
.key.ln { width: 10px; height: 2px; }
.key.sq { width: 8px; height: 8px; }
.t0 { color: var(--bx-term-blue, #6F86FF); } .t1 { color: var(--bx-term-magenta, #FF5FB0); }
.t2 { color: var(--bx-term-cyan, #4FC3DC); } .t3 { color: var(--bx-term-green, #4CD69B); }
.t4 { color: var(--bx-term-yellow, #FFD54A); } .t5 { color: var(--bx-term-red, #FF6B6B); }
.sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.plot { position: relative; height: calc(var(--bx-chart-height, 120px) + ${AX}px); margin-top: 2px; touch-action: pan-y; outline: none; cursor: crosshair; }
:host([compact]) .plot { height: var(--bx-chart-height, 120px); margin-top: 0; }
.plot:focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: var(--bx-focus-offset, 2px); box-shadow: var(--bx-focus-halo, 0 0 0 2px #0B0C12); }
svg { position: absolute; inset: 0; display: block; overflow: visible; }
.grid { stroke: var(--bx-border, #33353F); stroke-width: 1; fill: none; shape-rendering: crispEdges; }
.base { stroke: var(--bx-border-strong, #666A7E); stroke-width: 1; fill: none; shape-rendering: crispEdges; }
.ticks { stroke: var(--bx-border-strong, #666A7E); stroke-width: 1; fill: none; shape-rendering: crispEdges; }
.band { fill: var(--bx-text, #E9EAF0); fill-opacity: 0.07; }
.s .line { fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linejoin: round; stroke-linecap: round; }
:host([compact]) .s .line { stroke-width: 1.25; }
.s .area { fill: currentColor; fill-opacity: 0.14; stroke: none; }
.s .bars { fill: currentColor; stroke: none; shape-rendering: crispEdges; }
.ceil { stroke: var(--bx-muted, #A3A6B6); stroke-width: 1; stroke-dasharray: 4 3; fill: none; shape-rendering: crispEdges; }
.mk { stroke: var(--bx-text, #E9EAF0); stroke-width: 1.5; fill: none; }
.mk.stop { stroke: var(--bx-muted, #A3A6B6); }
.mk-hit { fill: transparent; stroke: none; }
.cur { stroke: var(--bx-text, #E9EAF0); stroke-width: 1; shape-rendering: crispEdges; }
.yl, .cl, .xl { position: absolute; color: var(--bx-muted, #A3A6B6); pointer-events: none; white-space: nowrap;
  font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); font-variant-numeric: tabular-nums; }
.yl { left: 0; padding: 0 2px; background: color-mix(in srgb, var(--bx-panel, #1F2028) 80%, transparent); }
.cl { padding: 0 2px; background: color-mix(in srgb, var(--bx-panel, #1F2028) 80%, transparent); }
.cl { right: 0; }
.xax { position: relative; height: 16px; }
:host([compact]) .xax, :host([compact]) .yl, :host([compact]) .cl, :host([compact]) .tip { display: none; }
.xl { top: 0; }
.tip { position: absolute; z-index: 3; pointer-events: none; padding: 4px 8px; white-space: nowrap;
  background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); border: 1px solid var(--bx-border-strong, #666A7E);
  border-radius: var(--bx-radius, 2px); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
.tip[hidden] { display: none; }
.tip .tt { font-family: var(--bx-mono, "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); font-size: var(--bx-mono-size, 13px); color: var(--bx-muted, #A3A6B6); }
.tip .row { display: flex; align-items: baseline; gap: 6px; }
.tip .row b { font-weight: 600; font-variant-numeric: tabular-nums; }
.tip .mrow { color: var(--bx-muted, #A3A6B6); }
`;

let SHEET = null;
function sheet() {
  if (SHEET === null) {
    try { SHEET = new CSSStyleSheet(); SHEET.replaceSync(CSS); } catch { SHEET = false; }
  }
  return SHEET;
}

const NS = 'http://www.w3.org/2000/svg';
const el = (tag, cls, parent) => { const e = document.createElement(tag); if (cls) e.className = cls; parent?.append(e); return e; };
const sv = (tag, cls, parent) => { const e = document.createElementNS(NS, tag); if (cls) e.setAttribute('class', cls); parent?.append(e); return e; };
// a series' tone: its own (0..5), else its place in the list — the hues in
// their fixed order, never by rank
const toneOf = (s, i) => { const t = s.tone == null ? i % 6 : Number(s.tone); return Number.isInteger(t) && t >= 0 && t <= 5 ? t : 0; };
const kindOf = (s) => (s.kind === 'area' || s.kind === 'bars' ? s.kind : 'line');
const num = (v) => (typeof v === 'number' && Number.isFinite(v) ? v : null);

const Base = globalThis.HTMLElement || class {};

export class BxChart extends Base {
  static get observedAttributes() { return ['group', 'heading', 'compact']; }

  constructor() {
    super();
    this._series = []; this._t0 = 0; this._step = 1; this._marks = []; this._bands = []; this._ceiling = null;
    this._group = ''; this._heading = '';
    this._g = null;          // the group this chart is in (a private one without a name)
    this._w = 0; this._h = 0; // the plot's size, px
    this._geo = null; this._stacks = []; this._n = 0;
    this._queued = false; this._liveAt = 0; this._liveTimer = 0; this._raf = 0; this._pendingX = null;
    const root = this.attachShadow({ mode: 'open', delegatesFocus: true });
    const s = sheet();
    if (s) root.adoptedStyleSheets = [s]; else el('style', '', root).textContent = CSS;
    const wrap = el('div', 'wrap', root);
    this._wrap = wrap;
    this._head = el('div', 'head', wrap);
    this._hEl = el('span', 'h', this._head);
    this._vals = el('span', 'vals', this._head);
    this._vals.style.display = 'contents';
    this._live = el('span', 'sr', this._head);
    this._live.setAttribute('aria-live', 'polite');
    this._plot = el('div', 'plot', wrap);
    this._plot.tabIndex = 0;
    this._plot.setAttribute('role', 'img');
    this._plot.__bxChart = this;
    this._svg = sv('svg', '', this._plot);
    this._svg.setAttribute('aria-hidden', 'true');
    this._svg.setAttribute('focusable', 'false');
    this._bandEl = sv('path', 'band', this._svg);
    this._gridEl = sv('path', 'grid', this._svg);
    this._baseEl = sv('path', 'base', this._svg);
    this._sEl = sv('g', 'series', this._svg);
    this._ceilEl = sv('path', 'ceil', this._svg);
    this._ticksEl = sv('path', 'ticks', this._svg);
    this._marksEl = sv('g', 'marks', this._svg);
    this._curEl = sv('line', 'cur', this._svg);
    this._curEl.style.display = 'none';
    this._ylEls = [el('span', 'yl', this._plot), el('span', 'yl', this._plot)];
    this._clEl = el('span', 'cl', this._plot);
    this._xax = el('div', 'xax', wrap);
    this._tip = el('div', 'tip', wrap);
    this._tip.hidden = true;
    this._tip.setAttribute('aria-hidden', 'true');
    this._sig = '';
    this._valEls = [];
    this._aside = []; // the labels the tooltip covers, out of its way while it is there
    const p = this._plot;
    p.addEventListener('pointermove', (e) => this._point(e));
    p.addEventListener('pointerdown', (e) => this._point(e));
    p.addEventListener('pointerleave', () => this._leave());
    p.addEventListener('pointercancel', () => this._leave());
    p.addEventListener('keydown', (e) => this._key(e));
    p.addEventListener('focus', () => { if (p.matches(':focus-visible') && this._g && this._g.t === null) this._moveTo(this._n - 1); });
    p.addEventListener('blur', () => { if (this._g?.src === this) setCursor(this._g, null, 0, this); });
  }

  // ---- properties ----------------------------------------------------------
  get series() { return this._series; }
  set series(v) { this._series = Array.isArray(v) ? v : []; this._queue(); }
  get t0() { return this._t0; }
  set t0(v) { this._t0 = Number(v) || 0; this._queue(); }
  get step() { return this._step; }
  set step(v) { const s = Number(v); this._step = s > 0 ? s : 1; this._queue(); }
  get marks() { return this._marks; }
  set marks(v) { this._marks = Array.isArray(v) ? v : []; this._queue(); }
  get bands() { return this._bands; }
  set bands(v) { this._bands = Array.isArray(v) ? v : []; this._queue(); }
  get ceiling() { return this._ceiling; }
  set ceiling(v) { this._ceiling = v && num(v.value) !== null ? v : null; this._queue(); }
  get heading() { return this._heading; }
  set heading(v) { this._heading = v == null ? '' : String(v); this._queue(); }
  get group() { return this._group; }
  set group(v) { const g = v == null ? '' : String(v); if (g === this._group) return; this._group = g; this._join(); }
  get compact() { return this.hasAttribute('compact'); }
  set compact(v) { this.toggleAttribute('compact', !!v); }
  /** cursor — the time of the group's cursor (the bucket it was put on), null when there is none. */
  get cursor() { return this._g ? this._g.t : null; }

  attributeChangedCallback(name, _old, v) {
    if (name === 'group') this.group = v;
    else if (name === 'heading') this.heading = v;
    else this._queue();
  }

  connectedCallback() { this._join(); SIZES?.observe(this._plot); this._queue(); }

  disconnectedCallback() {
    SIZES?.unobserve(this._plot);
    this._leaveGroup();
    clearTimeout(this._liveTimer);
    if (this._raf) cancelAnimationFrame(this._raf);
  }

  _leaveGroup() {
    const g = this._g;
    if (!g) return;
    if (g.src === this) setCursor(g, null, 0, this);
    g.charts.delete(this);
    if (g.name && !g.charts.size && GROUPS.get(g.name) === g) GROUPS.delete(g.name);
    this._g = null;
  }

  _join() {
    if (!this.isConnected) return;
    this._leaveGroup();
    this._g = this._group ? groupOf(this._group) : { name: '', charts: new Set(), t: null, step: 0, src: null };
    this._g.charts.add(this);
    this._follow();
  }

  _queue() {
    if (this._queued || !this.isConnected) return;
    this._queued = true;
    queueMicrotask(() => { this._queued = false; this._draw(); });
  }

  _resized() {
    const w = this._plot.clientWidth, h = this._plot.clientHeight;
    if (w !== this._w || h !== this._h + (this.compact ? 0 : AX)) this._draw();
  }

  // ---- drawing -------------------------------------------------------------
  _draw() {
    if (!this.isConnected) return;
    const compact = this.compact;
    const series = this._series;
    const n = Math.max(0, ...series.map((s) => (Array.isArray(s.values) ? s.values.length : 0)),
      ...this._bands.map((b) => (Array.isArray(b.values) ? b.values.length : 0)));
    this._n = n;
    this._stacks = stackValues(series, n);
    const unit = series[0]?.unit || 'count';
    const dom = domainOf(this._stacks, unit, this._ceiling);
    this._dom = dom;
    const W = this._plot.clientWidth;
    const H = Math.max(0, this._plot.clientHeight - (compact ? 0 : AX));
    this._w = W; this._h = H;
    this._hEl.textContent = this._heading;
    this._heads(unit);
    this._label();
    if (!(W > 0) || !(H > 0)) { this._follow(); return; }
    this._svg.setAttribute('width', W);
    this._svg.setAttribute('height', H + (compact ? 0 : AX));
    this._svg.setAttribute('viewBox', `0 0 ${W} ${H + (compact ? 0 : AX)}`);
    const g = geometry(W, H, n, dom.top);
    this._geo = g;
    // the bands, behind everything
    this._bandEl.setAttribute('d', this._bands.map((b) => bandPath(b.values, g, H)).join(''));
    // the gridlines and their values
    const ticks = yTicks(dom.top, unit, H);
    const ys = ticks.map((v) => Math.round(g.y(v)) + 0.5);
    this._gridEl.setAttribute('d', compact ? '' : ys.slice(1).map((y) => `M0 ${y}H${W}`).join(''));
    this._baseEl.setAttribute('d', `M0 ${Math.min(H - 0.5, ys[0])}H${W}`);
    const labels = compact ? [] : ticks.slice(1).reverse();
    this._ylEls.forEach((e, k) => {
      const v = labels[k];
      if (v === undefined) { e.textContent = ''; return; }
      e.textContent = formatValue(unit, v);
      // the top's value under its line; the half's above it
      e.style.top = k === 0 ? `${Math.round(g.y(v)) + 1}px` : `${Math.round(g.y(v)) - 16}px`;
    });
    // the series: one path each
    const sig = series.map((s, i) => `${kindOf(s)}${toneOf(s, i)}`).join(',');
    if (sig !== this._sSig) {
      this._sSig = sig;
      this._sEl.replaceChildren(...series.map((s, i) => {
        const k = kindOf(s);
        const gr = sv('g', `s t${toneOf(s, i)}`);
        if (k === 'area') sv('path', 'area', gr);
        sv('path', k === 'bars' ? 'bars' : 'line', gr);
        return gr;
      }));
    }
    series.forEach((s, i) => {
      const { lo, hi } = this._stacks[i];
      const gr = this._sEl.children[i];
      const k = kindOf(s);
      if (k === 'bars') { gr.firstChild.setAttribute('d', barPath(lo, hi, g)); return; }
      if (k === 'area') gr.firstChild.setAttribute('d', areaPath(lo, hi, g));
      gr.lastChild.setAttribute('d', linePath(hi, g));
    });
    // the ceiling
    const c = this._ceiling;
    if (c && dom.ceilingOn) {
      const y = Math.round(g.y(c.value)) + 0.5;
      this._ceilEl.setAttribute('d', `M0 ${y}H${W}`);
      this._clEl.textContent = `${c.label ? `${c.label} ` : ''}${formatValue(unit, c.value)}`;
      this._clEl.style.top = `${Math.max(0, Math.round(y) - 16)}px`;
    } else {
      this._ceilEl.setAttribute('d', '');
      this._clEl.textContent = c ? `${c.label ? `${c.label} ` : ''}${formatValue(unit, c.value)}, off the scale` : '';
      this._clEl.style.top = '1px';
    }
    // the time axis and the marks under the plot
    if (!compact) this._axis(W, H, n);
    else { this._ticksEl.setAttribute('d', ''); this._marksEl.replaceChildren(); }
    this._follow();
  }

  _axis(W, H, n) {
    const span = n * this._step;
    const tt = timeTicks(this._t0, this._step, n, W);
    this._ticksEl.setAttribute('d', tt.map((k) => `M${Math.round(k.x) + 0.5} ${H}v3`).join(''));
    this._xax.replaceChildren(...tt.map((k) => {
      const e = el('span', 'xl');
      e.textContent = k.text;
      e.style.left = `${k.x}px`;
      e.style.transform = k.align === 'start' ? 'none' : k.align === 'end' ? 'translateX(-100%)' : 'translateX(-50%)';
      if (k.align === 'start') e.style.left = '0px';
      if (k.align === 'end') e.style.left = `${W}px`;
      return e;
    }));
    // marks: a tick each in the strip under the plot (a wake's the tallest),
    // with its words as its title; at most 200 a chart, so an element each
    const marks = this._marks.filter((m) => num(m.t) !== null && m.t >= this._t0 && m.t <= this._t0 + span);
    const days = crossesDay(this._t0, span);
    this._marksEl.replaceChildren(...marks.map((m) => {
      const x = Math.round(((m.t - this._t0) / span) * W) + 0.5;
      const gr = sv('g');
      const tl = sv('title', '', gr);
      tl.textContent = `${m.label || m.kind || 'mark'}, ${days ? `${dm(m.t)} ` : ''}${hm(m.t)}`;
      const hit = sv('rect', 'mk-hit', gr);
      hit.setAttribute('x', x - 4); hit.setAttribute('y', H - 2); hit.setAttribute('width', 8); hit.setAttribute('height', AX + 2);
      const p = sv('path', `mk ${m.kind === 'stop' ? 'stop' : ''}`, gr);
      p.setAttribute('d', m.kind === 'wake' ? `M${x} ${H - 3}V${H + AX}` : `M${x} ${H}V${H + AX}`);
      return gr;
    }));
  }

  // the heading's values: a key, the label, the value, each series; rebuilt
  // only when the series change, and as wide as the widest value it will say,
  // so the line never moves when the cursor comes and goes
  _heads(unit) {
    const series = this._series;
    const sig = series.map((s, i) => `${s.id}\u0000${s.label}\u0000${kindOf(s)}${toneOf(s, i)}`).join('\u0001');
    if (sig !== this._sig) {
      this._sig = sig;
      this._valEls = series.map((s, i) => {
        const box = el('span', 'sv');
        el('i', `key ${kindOf(s) === 'line' ? 'ln' : 'sq'} t${toneOf(s, i)}`, box);
        if (s.label) el('span', 'l', box).textContent = s.label;
        const v = el('span', 'v', box);
        return { box, v };
      });
      this._vals.replaceChildren(...this._valEls.map((e) => e.box));
    }
    series.forEach((s, i) => {
      const vals = Array.isArray(s.values) ? s.values : [];
      let w = 1;
      for (const v of vals) { const l = formatValue(s.unit || unit, v).length; if (l > w) w = l; }
      this._valEls[i].v.style.minWidth = `${w}ch`;
    });
  }

  _label() {
    const n = this._n, step = this._step, t0 = this._t0;
    const parts = [this._heading || 'chart'];
    if (n) parts.push(`${spanWords(n * step)} to ${hm(t0 + n * step)}`);
    const latest = this._series.map((s) => {
      const i = latestOf(s.values);
      return `${s.label || s.id || ''} ${i < 0 ? 'no data' : formatValue(s.unit, s.values[i])}`.trim();
    });
    if (latest.length) parts.push(`latest ${latest.join(', ')}`);
    if (this._ceiling) parts.push(`${this._ceiling.label || 'limit'} ${formatValue(this._series[0]?.unit, this._ceiling.value)}`);
    this._plot.setAttribute('aria-label', parts.join(', '));
  }

  // ---- the cursor ----------------------------------------------------------
  // the bucket this chart shows for the group's cursor: the one holding the
  // middle of the bucket the cursor was put on, -1 for none
  _index() {
    const g = this._g;
    if (!g || g.t === null) return -1;
    return bucketAt(this._t0, this._step, this._n, g.t + g.step / 2);
  }

  // follow the group's cursor: the line, the heading's values, the tooltip
  _follow() {
    const g = this._g;
    const on = !!g && g.t !== null;
    const i = this._index();
    const geo = this._geo;
    if (on && i >= 0 && geo) {
      const x = Math.round(geo.x(i)) + 0.5;
      this._curEl.setAttribute('x1', x); this._curEl.setAttribute('x2', x);
      this._curEl.setAttribute('y1', 0); this._curEl.setAttribute('y2', this._h);
      this._curEl.style.display = '';
    } else this._curEl.style.display = 'none';
    const unit = this._series[0]?.unit || 'count';
    this._series.forEach((s, k) => {
      const e = this._valEls[k];
      if (!e) return;
      const vals = Array.isArray(s.values) ? s.values : [];
      const at = on ? i : latestOf(vals);
      e.v.textContent = at < 0 ? '—' : formatValue(s.unit || unit, vals[at]);
    });
    this.toggleAttribute('data-cursor', on && i >= 0);
    const mine = on && g.src === this;
    this._tipAt(mine && i >= 0 ? i : -1);
    if (mine) this._say(i);
    else clearTimeout(this._liveTimer);
  }

  _tipAt(i) {
    const tip = this._tip;
    for (const e of this._aside) e.style.visibility = '';
    this._aside = [];
    if (i < 0 || this.compact || !this._geo) { tip.hidden = true; return; }
    const t = this._t0 + i * this._step;
    const span = this._n * this._step;
    const rows = [];
    const tt = el('div', 'tt');
    tt.textContent = bucketWords(t, this._step, crossesDay(this._t0, span));
    rows.push(tt);
    this._series.forEach((s, k) => {
      const r = el('div', 'row');
      el('i', `key ${kindOf(s) === 'line' ? 'ln' : 'sq'} t${toneOf(s, k)}`, r);
      el('b', '', r).textContent = formatValue(s.unit, num(s.values?.[i]));
      if (s.label) el('span', 'l', r).textContent = s.label;
      rows.push(r);
    });
    for (const b of this._bands) {
      const v = num(b.values?.[i]);
      if (v === null) continue;
      const r = el('div', 'row');
      el('b', '', r).textContent = formatValue('percent', v * 100);
      el('span', 'l', r).textContent = b.label || 'band';
      rows.push(r);
    }
    for (const m of this._marks) {
      if (!(m.t >= t && m.t < t + this._step)) continue;
      const r = el('div', 'row mrow');
      r.textContent = `${hm(m.t)} ${m.label || m.kind || ''}`.trim();
      rows.push(r);
    }
    tip.replaceChildren(...rows);
    tip.hidden = false;
    // beside the line, inside the chart's box, clear of the chart's labels
    // (placeTip): the y values, the ceiling's words, the times
    const box = this._wrap.getBoundingClientRect();
    const els = [...this._ylEls, this._clEl, ...this._xax.children].filter((e) => e.textContent);
    const labels = els.map((e) => {
      const r = e.getBoundingClientRect();
      return { left: r.left - box.left, right: r.right - box.left, top: r.top - box.top, bottom: r.bottom - box.top, below: e.parentNode === this._plot };
    });
    const at = placeTip({ x: this._plot.offsetLeft + this._geo.x(i), w: tip.offsetWidth, h: tip.offsetHeight,
      bw: box.width, bh: box.height, top: this._plot.offsetTop + 4 }, labels);
    tip.style.left = `${Math.round(at.left)}px`;
    tip.style.top = `${Math.round(at.top)}px`;
    this._aside = at.hide.map((k) => els[k]);
    for (const e of this._aside) e.style.visibility = 'hidden';
  }

  // the readout for a screen reader, at most every LIVE_MS
  _say(i) {
    const text = () => {
      if (i < 0) return '';
      const t = this._t0 + i * this._step;
      const vals = this._series.map((s) => `${s.label || s.id || ''} ${formatValue(s.unit, num(s.values?.[i]))}`.trim());
      return [bucketWords(t, this._step, crossesDay(this._t0, this._n * this._step)), ...vals].join(', ');
    };
    const put = () => {
      const s = text();
      if (s === this._live.textContent) return; // the same words again are not news
      this._liveAt = Date.now();
      this._live.textContent = s;
    };
    clearTimeout(this._liveTimer);
    const wait = this._liveAt + LIVE_MS - Date.now();
    if (wait <= 0) put();
    else this._liveTimer = setTimeout(put, wait);
  }

  _moveTo(i) {
    if (!this._g || this._n <= 0) return;
    const k = Math.max(0, Math.min(this._n - 1, i));
    setCursor(this._g, this._t0 + k * this._step, this._step, this);
  }

  _point(e) {
    if (!this._n || !this._w) return;
    this._pendingX = e.clientX - this._plot.getBoundingClientRect().left;
    if (this._raf) return;
    this._raf = requestAnimationFrame(() => {
      this._raf = 0;
      if (this._pendingX === null) return;
      const i = Math.floor((this._pendingX / this._w) * this._n);
      this._pendingX = null;
      this._moveTo(i);
    });
  }

  _leave() {
    this._pendingX = null;
    if (this._g?.src === this) setCursor(this._g, null, 0, this);
  }

  _key(e) {
    const g = this._g;
    if (!g || !this._n) return;
    if (e.key === 'Escape') { if (g.t !== null) { setCursor(g, null, 0, this); e.preventDefault(); } return; }
    const cur = g.t !== null ? this._index() : -1;
    const last = this._n - 1;
    const from = cur < 0 ? last : cur;
    const to = { ArrowLeft: cur < 0 ? last : from - 1, ArrowRight: cur < 0 ? last : from + 1, Home: 0, End: last }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    this._moveTo(to);
  }
}

if (globalThis.customElements && !customElements.get('bx-chart')) customElements.define('bx-chart', BxChart);

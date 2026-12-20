/**
 * <bx-admin-active .active=${a} .on=${cls} pickTitle="…"> — the admin
 * console's "active sandboxes" (D323), on runtime → resources and runtime →
 * sandboxes alike: the sandboxes running now in three classes (apps,
 * terminals, sub-sandboxes; sbx-model.js), as figures beside a stacked chart
 * of the last minutes. The history is xbind's (GET /runtime's stats.active,
 * GET /sandboxes' active: sampled every 2 s, 3 minutes kept), not the page's;
 * an xbind that keeps none gives the count now (activeOf's history: false)
 * and the chart says so.
 *
 * Each class's figure is a button: it fires `bx-active-pick` (detail: the
 * class id, '' to clear) — the sandboxes tab filters its listing by it, the
 * resources tab opens that tab filtered. `on` marks the class filtered.
 * Hover or focus the chart (arrow keys step through the points) to read the
 * three numbers at a time. Colours are the chart series s0–s2, always beside
 * the class's word.
 *
 * Ranges (sbx-model.js RANGES): 3 minutes of the 2-second series, or an hour
 * or a day of the minute series xbind keeps from its start (active.long). A
 * segmented control picks one and fires `bx-active-range` (detail: its id;
 * the host keeps it in the hash and hands it back as `range`); '' is the
 * default — an hour where the long series is, 3 minutes (and no control)
 * from an older xbind. Beside the figures, the peak of the range's total:
 * the number limits are sized by.
 *
 * The chart is a <bx-chart> (D389) of the host's `group` (charts.js GROUPS):
 * its cursor runs through every chart of the tab, and the line under it
 * reads the numbers and the total at the cursor's time. On an xbind without
 * /vendor/bx-chart.js it is drawn as before (FALLBACK below).
 */
import { LitElement, html, svg, nothing } from 'lit';
import { base, runtimeCss, activeCss } from '../admin-css.js';
import { CLASSES, RANGES, captionOf, hasLong, peakOf, rangeOf, total, windowOf } from './sbx-model.js';
import { bucketsOf, pointAt, spanGrid } from './chart-model.js';
import { hasChart, WithChart } from './charts.js';

// a time on the chart: the clock for the short range; hours and minutes,
// and the day when it isn't today, for the long ones
const at = (t, long) => {
  const d = new Date(t);
  if (!long) return d.toLocaleTimeString();
  const hm = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  return d.toDateString() === new Date().toDateString() ? hm : `${d.toLocaleDateString([], { weekday: 'short' })} ${hm}`;
};

const W = 600, H = 64; // the drawing's own units; it is stretched to the box

export class BxAdminActive extends WithChart(LitElement) {
  static properties = {
    active: { attribute: false }, // {cur, series, intervalSec, history}
    on: { type: String },         // the class the listing is filtered by
    range: { type: String },      // the range asked for ('' the default; RANGES)
    pickTitle: { type: String },  // what a figure's click does, in words
    group: { type: String },      // the <bx-chart> group: the tab's (charts.js GROUPS)
    _i: { state: true },          // the point read out (hover, focus), -1 none
    _t: { state: true },          // the group's cursor (a bucket's start, unix s), null none
  };
  static styles = [base, runtimeCss, activeCss];

  constructor() {
    super(); this._i = -1; this._t = null; this.on = ''; this.range = ''; this.pickTitle = ''; this.group = '';
    // the tab's cursor, from whichever of its charts the person moves over
    this._onCursor = (e) => { if (e.detail?.group === this._group()) this._t = e.detail.t; };
  }

  connectedCallback() { super.connectedCallback(); document.addEventListener('bx-chart-cursor', this._onCursor); }
  disconnectedCallback() { super.disconnectedCallback(); document.removeEventListener('bx-chart-cursor', this._onCursor); }

  _group() { return this.group || 'admin-active'; }

  _pick(id) {
    this.dispatchEvent(new CustomEvent('bx-active-pick', { detail: this.on === id ? '' : id, bubbles: true, composed: true }));
  }

  _setRange(id) {
    this._i = -1; this._t = null;
    this.dispatchEvent(new CustomEvent('bx-active-range', { detail: id, bubbles: true, composed: true }));
  }

  // the range drawn and its window (sbx-model.js windowOf)
  _win() {
    const r = rangeOf(this.range, this.active);
    return { r, ...windowOf(this.active, r) };
  }

  render() {
    const a = this.active;
    if (!a) return html`<span class="muted">loading…</span>`;
    const cur = a.cur || {};
    const w = this._win();
    const peak = peakOf(w.pts);
    const fig = (c) => html`<button class="fig ${this.on === c.id ? 'on' : ''}" data-active-fig=${c.id}
        aria-pressed=${this.on === c.id ? 'true' : 'false'} title=${`${c.title}${this.pickTitle ? `. ${this.pickTitle}` : ''}`}
        @click=${() => this._pick(c.id)}><span class="key-sq k${c.series}"></span><b class="n">${cur[c.id] || 0}</b><span class="w">${c.word}</span></button>`;
    return html`<div class="act" data-active>
      <div class="act-figs" role="group" aria-label="sandboxes running now">
        ${CLASSES.map(fig)}
        <span class="fig total" data-active-fig="total" title="every sandbox running now"><b class="n">${total(cur)}</b><span class="w">total</span></span>
        ${peak && a.history ? html`<span class="fig plain peak" data-active-peak=${peak.n} data-active-peak-t=${peak.t}
          title="the most sandboxes running at once in the range shown: what limits are sized by"><span class="w">peak</span><b class="n">${peak.n}</b><span class="w">at ${at(peak.t, w.r.long)}</span></span>` : nothing}
        ${hasLong(a) ? html`<span class="segs" role="group" aria-label="range" data-active-ranges>${RANGES.map((r) => html`<button class="chip seg ${w.r.id === r.id ? 'on' : ''}"
          data-active-range=${r.id} aria-pressed=${w.r.id === r.id ? 'true' : 'false'} title=${r.words} @click=${() => this._setRange(r.id)}>${r.word}</button>`)}</span>` : nothing}
      </div>
      ${this._chart(w)}
    </div>`;
  }

  _chart(w) {
    const a = this.active;
    const { pts, start, span } = w;
    if (!a.history) {
      return html`<div class="act-chart act-none muted" data-active-chart="none">this xbind keeps no history of them: the count now</div>`;
    }
    if (pts.length < 2) return html`<div class="act-chart act-none muted" data-active-chart="gathering">gathering, ${w.r.long ? 'a point a minute' : `a point every ${a.intervalSec || 2} s`}</div>`;
    if (hasChart) return this._bxChart(w);
    // FALLBACK (an xbind without /vendor/bx-chart.js, D389): the drawing from
    // before the chart component, kept as it was
    const max = Math.max(1, ...pts.map(total));
    const x = (p) => (((p.t - start) / span) * W).toFixed(1);
    const y = (v) => (H - (v / max) * (H - 4)).toFixed(1);
    // stacked: apps at the bottom, then terminals, then sub-sandboxes
    const tops = [(p) => p.apps || 0, (p) => (p.apps || 0) + (p.terminals || 0), (p) => total(p)];
    const bands = tops.map((top, k) => {
      const bot = k ? tops[k - 1] : () => 0;
      const up = pts.map((p) => `${x(p)},${y(top(p))}`);
      const down = pts.slice().reverse().map((p) => `${x(p)},${y(bot(p))}`);
      return svg`<polygon class="f${CLASSES[k].series}" points=${[...up, ...down].join(' ')}></polygon>
        <polyline class="s${CLASSES[k].series}" fill="none" points=${up.join(' ')}></polyline>`;
    });
    const i = this._i >= 0 && this._i < pts.length ? this._i : -1;
    const pt = i >= 0 ? pts[i] : null;
    const caption = captionOf(w.r, w, a, (t) => at(t, w.r.long));
    const label = `running sandboxes, ${caption}, at most ${max}`;
    return html`<div class="act-chart" data-active-chart="series" data-active-range-shown=${w.r.id} data-active-points=${pts.length} tabindex="0" role="img" aria-label=${label}
        @mousemove=${(e) => this._hover(e, pts, start, span)} @mouseleave=${() => { this._i = -1; }}
        @focus=${() => { if (this._i < 0) this._i = pts.length - 1; }} @blur=${() => { this._i = -1; }}
        @keydown=${(e) => this._key(e, pts)}>
      <span class="act-max" title="the most at once in this window">${max}</span>
      <svg viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" aria-hidden="true">
        ${bands}
        ${pt ? svg`<line class="act-cursor" x1=${x(pt)} x2=${x(pt)} y1="0" y2=${H}></line>` : nothing}
      </svg>
      <div class="act-read" aria-live="polite" data-active-read>
        ${pt ? html`<span class="mono">${at(pt.t, w.r.long)}</span>
            ${CLASSES.map((c) => html`<span><span class="key-sq k${c.series}"></span>${c.word} <b class="n">${pt[c.id] || 0}</b></span>`)}
            <span>total <b class="n">${total(pt)}</b></span>`
          : html`<span class="muted" data-active-caption>${caption}</span>`}
      </div>
    </div>`;
  }

  // the chart as a <bx-chart>: the three classes stacked, a bucket a point
  // of the range; under it the numbers and the total at the cursor's time
  // (or the range in words)
  _bxChart(w) {
    const a = this.active;
    const { pts } = w;
    const step = w.r.long ? a.long?.intervalSec || 60 : a.intervalSec || 2;
    const grid = spanGrid(w.start, w.end, step);
    const series = CLASSES.map((c) => ({ id: c.id, label: c.word, unit: 'count', kind: 'area', stack: 'a', tone: c.series,
      values: bucketsOf(pts, grid, (p) => p[c.id] || 0) }));
    const i = this._t !== null ? pointAt(pts, this._t, step) : this._i >= 0 && this._i < pts.length ? this._i : -1;
    const pt = i >= 0 ? pts[i] : null;
    const caption = captionOf(w.r, w, a, (t) => at(t, w.r.long));
    return html`<div class="act-chart act-bx">
      <bx-chart data-active-chart="series" data-active-range-shown=${w.r.id} data-active-points=${pts.length}
        group=${this._group()} .t0=${grid.t0} .step=${grid.step} .series=${series}></bx-chart>
      <div class="act-read" data-active-read>
        ${pt ? html`<span class="mono">${at(pt.t, w.r.long)}</span>
            ${CLASSES.map((c) => html`<span><span class="key-sq k${c.series}"></span>${c.word} <b class="n">${pt[c.id] || 0}</b></span>`)}
            <span>total <b class="n">${total(pt)}</b></span>`
          : html`<span class="muted" data-active-caption>${caption}</span>`}
      </div>
    </div>`;
  }

  _hover(e, pts, start, span) {
    const box = e.currentTarget.querySelector('svg')?.getBoundingClientRect();
    if (!box || !box.width) return;
    const t = start + ((e.clientX - box.left) / box.width) * span;
    let best = 0;
    for (let k = 1; k < pts.length; k++) if (Math.abs(pts[k].t - t) < Math.abs(pts[best].t - t)) best = k;
    this._i = best;
  }

  _key(e, pts) {
    const last = pts.length - 1;
    const i = this._i < 0 ? last : this._i;
    const to = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: last }[e.key];
    if (to === undefined) { if (e.key === 'Escape') this._i = -1; return; }
    e.preventDefault();
    this._i = Math.max(0, Math.min(last, to));
  }

  // the harness: the figures, the range drawn, its points and peak, the point read out
  testApi() {
    const a = this;
    return {
      get cur() { return { ...(a.active?.cur || {}) }; },
      get range() { return a._win().r.id; },
      get points() { return a._win().pts.map((p) => ({ ...p })); },
      get peak() { return peakOf(a._win().pts); },
      read: (i) => { a._i = i; },
    };
  }
}

customElements.define('bx-admin-active', BxAdminActive);

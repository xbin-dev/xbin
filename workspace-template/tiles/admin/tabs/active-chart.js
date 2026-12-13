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
 */
import { LitElement, html, svg, nothing } from 'lit';
import { base, runtimeCss, activeCss } from '../admin-css.js';
import { CLASSES, total } from './sbx-model.js';

const W = 600, H = 64; // the drawing's own units; it is stretched to the box

export class BxAdminActive extends LitElement {
  static properties = {
    active: { attribute: false }, // {cur, series, intervalSec, history}
    on: { type: String },         // the class the listing is filtered by
    pickTitle: { type: String },  // what a figure's click does, in words
    _i: { state: true },          // the point read out (hover, focus), -1 none
  };
  static styles = [base, runtimeCss, activeCss];

  constructor() { super(); this._i = -1; this.on = ''; this.pickTitle = ''; }

  _pick(id) {
    this.dispatchEvent(new CustomEvent('bx-active-pick', { detail: this.on === id ? '' : id, bubbles: true, composed: true }));
  }

  // the points drawn: the last 90 intervals, by time
  _points() {
    const a = this.active;
    const series = (a?.series || []).filter((p) => p && p.t);
    const span = 90 * (a?.intervalSec || 2) * 1000;
    const end = a?.cur?.t || series[series.length - 1]?.t || Date.now();
    return { pts: series.filter((p) => p.t >= end - span), start: end - span, span };
  }

  render() {
    const a = this.active;
    if (!a) return html`<span class="muted">loading…</span>`;
    const cur = a.cur || {};
    const { pts, start, span } = this._points();
    const fig = (c) => html`<button class="fig ${this.on === c.id ? 'on' : ''}" data-active-fig=${c.id}
        aria-pressed=${this.on === c.id ? 'true' : 'false'} title=${`${c.title}${this.pickTitle ? `. ${this.pickTitle}` : ''}`}
        @click=${() => this._pick(c.id)}><span class="key-sq k${c.series}"></span><b class="n">${cur[c.id] || 0}</b><span class="w">${c.word}</span></button>`;
    return html`<div class="act" data-active>
      <div class="act-figs" role="group" aria-label="sandboxes running now">
        ${CLASSES.map(fig)}
        <span class="fig total" data-active-fig="total" title="every sandbox running now"><b class="n">${total(cur)}</b><span class="w">total</span></span>
      </div>
      ${this._chart(pts, start, span)}
    </div>`;
  }

  _chart(pts, start, span) {
    const a = this.active;
    if (!a.history) {
      return html`<div class="act-chart act-none muted" data-active-chart="none">this xbind keeps no history of them: the count now</div>`;
    }
    if (pts.length < 2) return html`<div class="act-chart act-none muted" data-active-chart="gathering">gathering, a point every ${a.intervalSec || 2} s</div>`;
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
    const at = i >= 0 ? pts[i] : null;
    const label = `running sandboxes over the last ${Math.round(span / 60000)} minutes, at most ${max}`;
    return html`<div class="act-chart" data-active-chart="series" tabindex="0" role="img" aria-label=${label}
        @mousemove=${(e) => this._hover(e, pts, start, span)} @mouseleave=${() => { this._i = -1; }}
        @focus=${() => { if (this._i < 0) this._i = pts.length - 1; }} @blur=${() => { this._i = -1; }}
        @keydown=${(e) => this._key(e, pts)}>
      <span class="act-max" title="the most at once in this window">${max}</span>
      <svg viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" aria-hidden="true">
        ${bands}
        ${at ? svg`<line class="act-cursor" x1=${x(at)} x2=${x(at)} y1="0" y2=${H}></line>` : nothing}
      </svg>
      <div class="act-read" aria-live="polite" data-active-read>
        ${at ? html`<span class="mono">${new Date(at.t).toLocaleTimeString()}</span>
            ${CLASSES.map((c) => html`<span><span class="key-sq k${c.series}"></span>${c.word} <b class="n">${at[c.id] || 0}</b></span>`)}
            <span>total <b class="n">${total(at)}</b></span>`
          : html`<span class="muted">last ${Math.round(span / 60000)} minutes, a point every ${a.intervalSec || 2} s</span>`}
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

  // the harness: the figures and the point read out
  testApi() {
    const a = this;
    return { get cur() { return { ...(a.active?.cur || {}) }; }, get points() { return a._points().pts.length; }, read: (i) => { a._i = i; } };
  }
}

customElements.define('bx-admin-active', BxAdminActive);

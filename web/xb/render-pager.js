/**
 * xb/render-pager.js — `pager` in the reference renderer (D419;
 * docs/native-patterns.md "Screens, menus and pickers"): its children side by
 * side, one in front, swiped. Only the page in front and its neighbours are
 * built; the rest hold their place. The track is as tall as the page in
 * front, or `height`, or — alone in a scroll screen — the rest of the screen,
 * each page scrolling itself. What decides is xb/controls-model.js.
 */
import { css, repeat } from '/vendor/lit-all.min.js';
import { html, nothing, P, cls, kids } from '/vendor/xb/render-base.js';
import { tileKey, pagerIndex, pagerMarks, pagerBuilt, pagerWords } from '/vendor/xb/controls-model.js';

// xb-pages: the track that scrolls. It goes to the page `front` names, says
// `page` (detail: its index) when a swipe has come to rest on another, and
// keeps the height of the one in front where nothing gives it one (`fixed`).
// A turn of its own (`_to`: where it goes) that stops on the way, as on a busy
// machine, is no swipe: it is waited for, then finished at once.
if (typeof HTMLElement !== 'undefined' && !customElements.get('xb-pages')) {
  customElements.define('xb-pages', class extends HTMLElement {
    set front(i) { const was = this._front; this._front = i; if (this.isConnected && was !== i) queueMicrotask(() => this.go(was !== undefined)); }
    connectedCallback() {
      this._ro = new ResizeObserver(() => { this.fit(); if (this.clientWidth !== this._w) { this._w = this.clientWidth; this.go(false); } });
      this._ro.observe(this);
      this.addEventListener('scroll', this._scroll = () => { clearTimeout(this._rest); this._rest = setTimeout(() => this.rest(), 140); });
      this._hand = () => { this._to = undefined; }; // the person's from here
      for (const t of ['pointerdown', 'wheel']) this.addEventListener(t, this._hand, { passive: true });
      queueMicrotask(() => this.go(false));
    }
    disconnectedCallback() {
      this._ro?.disconnect(); this.removeEventListener('scroll', this._scroll); clearTimeout(this._rest); this._w = this._to = undefined;
      for (const t of ['pointerdown', 'wheel']) this.removeEventListener(t, this._hand);
    }
    at(i) { const p = this.children[i]; return p ? p.offsetLeft - (Number.parseFloat(getComputedStyle(this).scrollPaddingLeft) || 0) : 0; }
    go(smooth) {
      const p = this.children[this._front];
      if (!p) return;
      const left = Math.min(this.at(this._front), this.scrollWidth - this.clientWidth);
      this._to = undefined;
      if (Math.abs(this.scrollLeft - left) > 1) {
        if (smooth) { this._to = left; this._on = undefined; }
        this.scrollTo({ left, behavior: smooth ? 'smooth' : 'instant' });
      }
      this.fit();
    }
    fit() {
      const p = this.children[this._front];
      for (const c of this.children) if (c !== p) this._ro.unobserve(c);
      if (p) this._ro.observe(p);
      this.style.height = p && !this.hasAttribute('fixed') ? `${p.offsetHeight}px` : '';
    }
    rest() {
      if (this._to !== undefined && Math.abs(this.scrollLeft - this._to) > 1) {
        if (this._on === this.scrollLeft) return this.go(false);
        this._on = this.scrollLeft;
        this._rest = setTimeout(() => this.rest(), 140);
        return undefined;
      }
      this._to = undefined;
      const mid = this.scrollLeft + this.clientWidth / 2;
      let best = 0;
      [...this.children].forEach((c, i) => { if (Math.abs(c.offsetLeft + c.offsetWidth / 2 - mid) < Math.abs(this.children[best].offsetLeft + this.children[best].offsetWidth / 2 - mid)) best = i; });
      if (best !== this._front) this.dispatchEvent(new CustomEvent('page', { detail: best }));
      return undefined;
    }
  });
}

const HEIGHTS = new Set(['xs', 's', 'm', 'l', 'xl']);
const BOXES = new Set(['image', 'map', 'player', 'chart', 'canvas', 'terminal']);

function pager(n, cx) {
  const p = P(n);
  const pages = kids(n);
  const front = pagerIndex(pages.map((c) => c.k), cx.val(n, 'selected', ''));
  const marks = pagerMarks(pages.length, p.dots);
  const go = (i) => { if (pages[i] && i !== front) cx.emit(n, 'change', { key: tileKey(n.k, pages[i].k) }); };
  const tall = HEIGHTS.has(p.height) ? `height:var(--xb-h-${p.height})` : nothing;
  const inner = cx.in('free');
  const keys = (e) => { const d = { ArrowRight: 1, ArrowUp: 1, ArrowLeft: -1, ArrowDown: -1 }[e.key]; if (d) { e.preventDefault(); go(front + d); } };
  return html`<xb-pager data-k=${n.k} class=${cls('pager', p.style === 'cards' && 'cards', tall !== nothing && 'fixed', cx.place === 'group' && 'cell')}>
    <xb-pages class="pgr-track" style=${tall} ?fixed=${tall !== nothing} .front=${front} @page=${(e) => go(e.detail)}>${repeat(pages, (c) => c.k, (c, i) => html`
      <div class=${cls('pgr-page', BOXES.has(c.t) && 'box')} ?inert=${i !== front}>${pagerBuilt(i, front) ? inner.node(c) : nothing}</div>`)}</xb-pages>
    ${pages.length > 1 ? html`<div class=${`pgr-marks ${marks}`} role="slider" tabindex="0" aria-label="Page" aria-valuemin="1" aria-valuemax=${pages.length} aria-valuenow=${front + 1}
      aria-valuetext=${pagerWords(front, pages.length)} @keydown=${keys} @click=${(e) => { const r = e.currentTarget.getBoundingClientRect(); go(front + (e.clientX < r.left + r.width / 2 ? -1 : 1)); }}>${
      marks === 'dots' ? pages.map((c, i) => html`<i class=${i === front ? 'on' : ''}></i>`) : marks === 'count' ? pagerWords(front, pages.length) : nothing}</div>` : nothing}
  </xb-pager>`;
}

export const PAGER = { pager };

export const PAGER_CSS = css`
  xb-pager { display: flex; flex-direction: column; min-width: 0; }
  xb-pager.cell { padding: 0; }
  .pgr-track { position: relative; display: flex; align-items: flex-start; overflow-x: auto; overflow-y: hidden; scroll-snap-type: x mandatory; scrollbar-width: none; overscroll-behavior-x: contain; }
  .pgr-track::-webkit-scrollbar { display: none; }
  .pgr-page { flex: 0 0 100%; min-width: 0; scroll-snap-align: start; scroll-snap-stop: always; display: flex; flex-direction: column; gap: 12px; }
  .pgr-page > * { flex-shrink: 0; }
  /* what scrolls sideways inside a page keeps its swipes */
  .pgr-page * { overscroll-behavior-x: contain; }
  /* to the screen's edges, its pages inside the margin */
  .body > xb-pager, .body.free > xb-stack.v > xb-pager { margin-left: calc(-1 * var(--xb-margin)); margin-right: calc(-1 * var(--xb-margin)); }
  :is(.body, .body.free > xb-stack.v) > xb-pager:not(.cards) > .pgr-track > .pgr-page, xb-pager.cell:not(.cards) > .pgr-track > .pgr-page { padding-left: var(--xb-margin); padding-right: var(--xb-margin); }
  xb-pager.cell .pgr-page { padding-top: 11px; padding-bottom: 11px; }
  .cards > .pgr-track { gap: 10px; }
  .cards > .pgr-track > .pgr-page { flex-basis: calc(100% - 28px); }
  :is(.body, .body.free > xb-stack.v) > .cards > .pgr-track, xb-pager.cell.cards > .pgr-track { padding: 0 var(--xb-margin); scroll-padding: 0 var(--xb-margin); }
  /* a height of its own: a picture takes the box, the rest scrolls in it */
  .fixed > .pgr-track { align-items: stretch; }
  .fixed > .pgr-track > .pgr-page { overflow-y: auto; }
  .fixed > .pgr-track > .pgr-page.box { overflow: hidden; justify-content: center; }
  .pgr-page > xb-image.plain { margin: 0; background: var(--xb-fill); } /* (a list's .plain runs to the edges) */
  .fixed > .pgr-track > .pgr-page.box > xb-image.plain { flex: 1 1 auto; min-height: 0; }
  /* alone in a scroll screen: the rest of it, each page scrolling itself */
  .body.fills > xb-pager { flex: 1 1 auto; min-height: 0; }
  .body.fills > xb-pager > .pgr-track { flex: 1 1 auto; min-height: 0; height: auto !important; align-items: stretch; }
  .body.fills > xb-pager > .pgr-track > .pgr-page { overflow-y: auto; padding-bottom: 32px; }
  .body.fills > xb-pager > .pgr-marks:not(.none) { padding-bottom: 14px; }

  .pgr-marks { display: flex; align-items: center; justify-content: center; gap: 6px; min-height: 28px; color: var(--xb-muted); font: var(--xb-font-footnote); font-variant-numeric: tabular-nums; cursor: pointer; }
  .pgr-marks.none { min-height: 0; height: 0; }
  .pgr-marks i { width: 6px; height: 6px; border-radius: var(--xb-radius); background: color-mix(in srgb, var(--xb-muted) 45%, transparent); transition: width 0.15s; }
  .pgr-marks i.on { width: 18px; background: var(--xb-accent); }
`;

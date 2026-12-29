/**
 * <bx-tile-chips> — the tiles a session is to have beside the one it starts
 * in, a chip each with its ×, on one line at most: those that don't fit are
 * the last chip's "+12", which opens the list of tiles. A long name is cut only
 * where that puts more of them on the line.
 *
 *   <bx-tile-chips .tiles=${['apps/shop', …]}
 *     @bx-tile-chip-out=${(e) => e.detail.tile} @bx-tile-chips-more=…></bx-tile-chips>
 */
import { LitElement, html, css, repeat } from 'lit';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js';
import { shortNames, fitChips, listWords } from '/vendor/several.js';

const GAP = 4, MAX = 168; // MAX: a chip's width, where its name is cut

export class BxTileChips extends LitElement {
  static properties = { tiles: { attribute: false }, disabled: { type: Boolean }, whole: { type: Boolean, reflect: true }, _n: { state: true } };

  static styles = css`
    :host { display: block; min-width: 0; height: 24px; overflow: hidden; }
    .line { display: flex; gap: ${GAP}px; min-width: 0; }
    .c, .more { display: inline-flex; align-items: center; gap: 4px; flex: none; box-sizing: border-box; height: 24px; max-width: ${MAX}px; margin: 0; white-space: nowrap;
      border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: var(--bx-panel-2, #262730); color: var(--bx-text, #E9EAF0);
      font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .c { padding: 0 0 0 5px; }
    :host([whole]) .c { max-width: 100%; }
    .c .w { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
    .c[hidden], .more[hidden] { display: none; }
    bx-icon, bx-tile-icon { flex: none; }
    .x { flex: none; display: inline-flex; align-items: center; justify-content: center; width: 20px; height: 22px; padding: 0; border: 0; background: none; color: var(--bx-muted, #A3A6B6); cursor: pointer; }
    .x:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-control-hover, #33353F); }
    .x bx-icon { width: 12px; height: 12px; }
    .more { padding: 0 8px; background: none; cursor: pointer; font-variant-numeric: tabular-nums; }
    .more:hover { background: var(--bx-control-hover, #33353F); }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: calc(-1 * var(--bx-focus-width, 3px)); }
    @media (pointer: coarse) { :host { height: 32px; } .c, .more { height: 32px; } .x { width: 28px; height: 30px; } }
  `;

  constructor() { super(); this.tiles = []; this.disabled = false; this.whole = false; this._n = Infinity; this._w = new Map(); }

  connectedCallback() {
    super.connectedCallback();
    this._ro = new ResizeObserver(() => this._fit());
    this._ro.observe(this);
    document.fonts?.ready?.then(() => { this._w.clear(); this._n = Infinity; this.requestUpdate(); });
  }
  disconnectedCallback() { super.disconnectedCallback(); this._ro?.disconnect(); this._ro = null; }

  willUpdate(ch) { if (ch.has('tiles')) this._n = Infinity; }
  updated() { this._fit(); }

  // how many stand on the line: each chip's width, and the one its whole name takes, is measured once, while all are drawn
  _fit() {
    if (!this.clientWidth) return;
    for (const c of this.renderRoot.querySelectorAll('.c:not([hidden])')) {
      const w = c.querySelector('.w'), more = w.scrollWidth - w.clientWidth;
      if (c.offsetWidth) this._w.set(c.dataset.tile, { w: Math.min(MAX, c.offsetWidth), whole: Math.ceil(c.getBoundingClientRect().width) + (more > 0 ? more + 1 : 0) });
    }
    if (!this.tiles.every((t) => this._w.has(t))) return;
    const fit = (k) => fitChips(this.tiles.map((t) => this._w.get(t)[k]), this.clientWidth, GAP, this._more || 48), n = fit('w');
    this.whole = fit('whole') >= n || this.tiles.length === 1;
    if (n !== this._n) this._n = n;
    const m = this.renderRoot.querySelector('.more:not([hidden])');
    if (m && m.offsetWidth > (this._more || 0)) { this._more = m.offsetWidth; this._fit(); }
  }

  render() {
    const names = shortNames(this.tiles), n = Math.min(this._n, this.tiles.length), rest = this.tiles.slice(n);
    return html`<div class="line" role="group" aria-label="Tiles beside it">${repeat(this.tiles, (t) => t, (t, i) => html`<span class="c" data-tile=${t} title=${t} ?hidden=${i >= n}>
        <bx-tile-icon tile=${t} size="16"><bx-icon name="window"></bx-icon></bx-tile-icon><span class="w">${names.get(t)}</span>
        <button class="x" title="Leave it out" aria-label=${`Leave ${t} out`} ?disabled=${this.disabled} @click=${() => this._say('bx-tile-chip-out', { tile: t })}><bx-icon name="xmark"></bx-icon></button></span>`)}
      <button class="more" ?hidden=${!rest.length} title=${listWords(rest)} aria-label=${`${rest.length} more`} @click=${() => this._say('bx-tile-chips-more', {})}>+${rest.length}</button></div>`;
  }
  _say(name, detail) { this.dispatchEvent(new CustomEvent(name, { bubbles: true, composed: true, detail })); }
}

customElements.define('bx-tile-chips', BxTileChips);

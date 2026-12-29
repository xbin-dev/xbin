/**
 * <bx-tile-picker> — the list of tiles a session can have beside the one it
 * starts in: a search field that has the keyboard, one press each for the
 * sets one usually wants (Last time, Calls it, It calls, Same folder), and a
 * row a tile with its tick. Over the screen, not over the window alone: a
 * window may be 220 px high. On a phone it is a sheet from the bottom.
 *
 *   <bx-tile-picker first="apps/orders" .ticked=${['apps/shop']} .anchor=${rect}
 *     act="Done" @bx-tile-picker-change=… @bx-tile-picker-close=…></bx-tile-picker>
 *
 *   first    the tile the session starts in: never in the list
 *   ticked   the others ticked when it opens
 *   anchor   the button it opened from ({left, top, right, bottom})
 *   sheet    a phone's sheet
 *   act      'Done' (the ticks are kept as they are made), or the word of what
 *            the press does with them ('Restart'): then it can't be pressed
 *            until they changed, and says on how many tiles
 *   note     a few words beside that button (what it waits for)
 *
 * What may be ticked, and why not, is xbind's word (GET
 * /term/sessions/tiles?cwd=, docs/protocol/agents.md); the model is
 * several.js. Fires bx-tile-picker-change {ticked} at every tick and
 * bx-tile-picker-close {done, ticked}: done is its button (or Ctrl+Enter),
 * else it was shut.
 *
 * The keyboard stays in the search field: the arrows (Page Up, Page Down)
 * move through the rows, Enter ticks the one they are on, or the first that
 * matches, and Escape shuts the list.
 */
import { LitElement, html, css, nothing } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js';
import { MOST, baseOf, pickerRows, presses, matches, allOn, tick, sameSet, step, relation, othersWord, whyShort, tilesWord } from '/vendor/several.js';

const coarse = () => typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;

export class BxTilePicker extends LitElement {
  static properties = {
    first: { type: String },
    ticked: { attribute: false },
    anchor: { attribute: false },
    sheet: { type: Boolean, reflect: true },
    act: { type: String },
    note: { type: String },
    _view: { state: true },  // xbind's answer; null while it is asked
    _fail: { state: true },
    _on: { state: true },    // the ticks as they stand
    _q: { state: true },
    _at: { state: true },    // the row the arrows are on, among those that match
    _full: { state: true },  // a tick that didn't fit
    _pos: { state: true },
    _high: { state: true },  // its height with every row there
  };

  static styles = [scrollCss, css`
    :host { position: fixed; inset: 0; z-index: var(--bx-menu-z, 3800); display: block; color: var(--bx-text, #E9EAF0);
      font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); cursor: default; }
    button, input { font: inherit; letter-spacing: inherit; color: inherit; }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: calc(-1 * var(--bx-focus-width, 3px)); }
    bx-icon, bx-tile-icon { flex: none; }
    .backdrop { position: absolute; inset: 0; }
    :host([sheet]) .backdrop { background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
    .panel { container: list / inline-size; position: fixed; box-sizing: border-box; width: min(520px, calc(100vw - 16px)); max-height: min(560px, calc(100dvh - 16px));
      display: flex; flex-direction: column; overflow: hidden;
      background: linear-gradient(to bottom, var(--bx-pane-menu, #2B2C35), var(--bx-pane-menu-to, #25262E)); border: 1px solid var(--bx-border-strong, #666A7E);
      border-radius: var(--bx-radius, 2px); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
    .panel.hidden { visibility: hidden; }
    :host([sheet]) .panel { left: 0; right: 0; bottom: 0; width: auto; max-height: 88dvh; border-width: 1px 0 0; padding-bottom: env(safe-area-inset-bottom, 0); }

    .find { flex: none; display: flex; align-items: center; gap: 8px; height: 36px; padding: 0 4px 0 12px; border-bottom: 1px solid var(--bx-pane-edge, #41434E); }
    .find:focus-within { box-shadow: inset 0 -2px 0 var(--bx-accent, #8C9BFF); }
    .find > bx-icon { color: var(--bx-muted, #A3A6B6); }
    .q { flex: 1; min-width: 0; height: 100%; padding: 0; border: 0; background: none; outline: none; }
    .q::placeholder { color: var(--bx-subtle, #8E91A2); opacity: 1; }
    .x { flex: none; display: inline-flex; align-items: center; justify-content: center; width: 28px; height: 28px; padding: 0; border: 0; border-radius: var(--bx-radius, 2px); background: none; color: var(--bx-muted, #A3A6B6); cursor: pointer; }
    .x:hover { color: var(--bx-text, #E9EAF0); background: var(--bx-pane-menu-hover, #353740); }

    .presses { flex: none; display: flex; flex-wrap: wrap; gap: 4px; padding: 6px 8px; border-bottom: 1px solid var(--bx-pane-edge, #41434E); }
    .press { display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; height: 24px; padding: 0 8px; cursor: pointer; white-space: nowrap;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: none; }
    .press:hover { background: var(--bx-pane-menu-hover, #353740); }
    .press[aria-pressed="true"] { color: var(--bx-selection-text, #E9EAF0); background: var(--bx-selection, #262C5C); border-color: var(--bx-accent, #8C9BFF); }
    .press .n { color: var(--bx-muted, #A3A6B6); font-variant-numeric: tabular-nums; }
    .press[aria-pressed="true"] .n { color: inherit; }

    .list { flex: 1 1 auto; min-height: 84px; overflow: hidden auto; overscroll-behavior: contain; padding: 4px; }
    /* name, path, what it is to the first one, who else edits it. The last two stand in columns, in the rows that say
       something there; the path has what is left, and goes where that is too little to read. Where a name needs more, the
       columns are as wide as their words, and an empty one gives its place; the name is cut last */
    .row { display: flex; align-items: center; gap: 8px; box-sizing: border-box; min-height: var(--bx-row, 28px); padding: 0 8px; border-radius: var(--bx-radius, 2px); cursor: pointer; white-space: nowrap; }
    .row:hover { background: var(--bx-pane-menu-hover, #353740); }
    .row.at { background: var(--bx-pane-menu-hover, #353740); box-shadow: inset 2px 0 0 var(--bx-accent, #8C9BFF); }
    .box { flex: none; display: inline-flex; align-items: center; justify-content: center; box-sizing: border-box; margin-right: 2px; width: 14px; height: 14px; border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); }
    .box bx-icon { width: 12px; height: 12px; }
    .row[aria-selected="true"] .box { color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); }
    .nm { flex: 1 1 auto; display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; min-width: 0; height: 1lh; overflow: hidden; } /* (one line: a path that wraps is out of it) */
    .nm b { flex: none; max-width: 100%; overflow: hidden; text-overflow: ellipsis; font-weight: 600; }
    .nm .dir { flex: 1 1 0; min-width: 48px; contain: inline-size; overflow: hidden; text-overflow: ellipsis; color: var(--bx-muted, #A3A6B6);
      font: var(--bx-font-code, 500 13px/18px "Atkinson Hyperlegible Mono", ui-monospace, monospace); letter-spacing: var(--bx-tracking-code, -0.025em); }
    .rel, .who { color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .rel, .who { box-sizing: border-box; min-width: min-content; margin-left: -8px; padding-left: 8px; } /* (its gap is its own: an empty one can go) */
    .rel { flex: 0 1000000 92px; }
    .who { flex: 0 1000000 124px; display: inline-flex; align-items: center; gap: 4px; }
    .rel:empty, .who:empty { padding: 0; }
    .rel:empty, .rel:empty + .who:empty { flex-basis: 0; }
    .who .w { max-width: 96px; overflow: hidden; text-overflow: ellipsis; }
    .who .n { display: none; font-variant-numeric: tabular-nums; }
    .row.no { cursor: default; color: var(--bx-subtle, #8E91A2); }
    .row.no:not(.at):hover { background: none; }
    .row.no .rel { flex: 0 1000000 216px; min-width: 104px; color: inherit; overflow: hidden; text-overflow: ellipsis; }
    .row.no bx-tile-icon { opacity: 0.5; }
    .row.no .dir { color: inherit; }
    .say { display: flex; align-items: center; gap: 12px; min-height: 36px; padding: 0 8px; color: var(--bx-muted, #A3A6B6); }
    .grey { cursor: default; }
    .grey i { margin-left: 48px; height: 10px; border-radius: var(--bx-radius, 2px); background: var(--bx-border, #33353F); }

    .end { flex: none; display: flex; align-items: center; gap: 8px; min-height: 40px; padding: 0 8px 0 12px; border-top: 1px solid var(--bx-pane-edge, #41434E); }
    .end .count { font-variant-numeric: tabular-nums; white-space: nowrap; }
    .end .said { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .end .grow { flex: 1; }
    .b { flex: none; box-sizing: border-box; height: 28px; padding: 0 11px; cursor: pointer; font-weight: 600; white-space: nowrap;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: none; }
    .b:hover:not(:disabled) { background: var(--bx-pane-menu-hover, #353740); }
    .b.go { color: var(--bx-accent-ink, #0B0C12); background: var(--bx-accent, #8C9BFF); border-color: var(--bx-accent, #8C9BFF); }
    .b.go:hover:not(:disabled) { background: var(--bx-accent-hover, #A9B4FF); }
    .b:disabled { opacity: 0.45; cursor: default; }

    /* a phone's width: how many others edit it, for who they are */
    @container list (max-width: 430px) { .rel, .row.no .rel, .who { flex-basis: auto; } .row.no .rel { max-width: 158px; text-align: right; } .who .w { display: none; } .who .n { display: inline; } }
    @container list (max-width: 330px) { .nm .dir { display: none; } .press { padding: 0 6px; } }
    @media (max-height: 320px) { .find { height: 30px; } .presses { padding: 4px 8px; flex-wrap: nowrap; overflow: auto hidden; } .press { flex: none; } .end { min-height: 34px; } .b { height: 24px; } .list { min-height: 56px; } }
    @media (pointer: coarse) { .row { min-height: 40px; } .press { height: 32px; } .b { height: 36px; } .end { min-height: 48px; } .find { height: 44px; } }
  `];

  constructor() {
    super();
    this.first = ''; this.ticked = []; this.anchor = null; this.sheet = false; this.act = 'Done'; this.note = '';
    this._view = null; this._fail = ''; this._on = []; this._q = ''; this._at = -1; this._full = false; this._pos = null; this._high = 0;
    this._rows = [];
  }

  connectedCallback() {
    super.connectedCallback();
    this._was = [...this.ticked];
    this._on = [...this.ticked];
    this._load();
    this._onSize = () => this._place();
    window.addEventListener('resize', this._onSize);
    // (placed first: what is hidden takes no keyboard)
    this.updateComplete.then(() => { this._place(); return this.updateComplete; }).then(() => { if (!coarse()) this.renderRoot.querySelector('.q')?.focus({ preventScroll: true }); });
  }
  disconnectedCallback() { super.disconnectedCallback(); window.removeEventListener('resize', this._onSize); }

  async _load() {
    this._fail = '';
    try {
      const r = await fetch(`/api/xbin/term/sessions/tiles?cwd=${encodeURIComponent(this.first)}`);
      const j = await r.json().catch(() => null);
      if (!r.ok || !j) throw new Error((j && j.error) || `the tiles couldn’t be listed (${r.status})`);
      this._rows = pickerRows(j, this.first, this._on);
      this._view = j;
    } catch (e) { this._fail = String(e.message || e); }
    await this.updateComplete;
    this._place();
    // (as high as it is with all of it: a search never moves its edges)
    if (this._view) this._high = this.renderRoot.querySelector('.panel')?.offsetHeight || 0;
  }

  // under the button it opened from, or over it; never past the screen's edges
  _place() {
    const p = this.renderRoot?.querySelector('.panel');
    if (!p || this.sheet) return;
    const a = this.anchor || { left: 8, top: 8, right: 8, bottom: 8 }, M = 8, W = window.innerWidth, H = window.innerHeight;
    const w = p.offsetWidth, h = p.offsetHeight;
    const left = Math.max(M, Math.min(a.left, W - w - M));
    let top = a.bottom + 4;
    if (top + h > H - M) top = a.top - 4 - h >= M ? a.top - 4 - h : H - h - M;
    this._pos = { left, top: Math.max(M, top) };
  }

  get _shown() { return this._q.trim() ? this._rows.filter((r) => matches(r, this._q)) : this._rows; }

  _tick(tiles, on) {
    const t = tick(this._on, tiles, on);
    this._full = t.full;
    if (sameSet(t.ticked, this._on)) return;
    this._on = t.ticked;
    this._tell('bx-tile-picker-change', {});
  }
  _toggle(r) {
    const on = this._on.includes(r.tile);
    if (!on && !r.can) return;
    this._tick([r.tile], !on);
  }
  _tell(name, detail) { this.dispatchEvent(new CustomEvent(name, { bubbles: true, composed: true, detail: { ticked: [...this._on], ...detail } })); }
  _shut(done = false) { this._tell('bx-tile-picker-close', { done }); }
  get _does() { return this.act && this.act !== 'Done'; }
  get _can() { return !this._does || !sameSet(this._was, this._on); }

  _key(e) {
    const rows = this._shown;
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); this._shut(); return; }
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); if (this._can) this._shut(true); return; }
    if (e.target.classList?.contains('q') === false) return; // (a button's own keys)
    if (e.key === 'Enter') {
      e.preventDefault();
      if (e.repeat) return;
      const r = rows[this._at] || (this._q.trim() ? rows.find((x) => x.can || this._on.includes(x.tile)) : null);
      if (!r) return;
      this._toggle(r);
      if (this._q) e.target.select(); // the next search starts over what was typed
      return;
    }
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    const to = step(rows.length, this._at, e.key);
    if (to < 0) return;
    e.preventDefault();
    this._at = to;
    this.updateComplete.then(() => {
      const L = this.renderRoot.querySelector('.list'), el = L?.querySelector('.row.at');
      if (!el) return;
      const l = L.getBoundingClientRect(), b = el.getBoundingClientRect();
      if (b.top < l.top + 4) L.scrollTop -= l.top + 4 - b.top; else if (b.bottom > l.bottom - 4) L.scrollTop += b.bottom - l.bottom + 4;
    });
  }

  render() {
    const rows = this._shown, n = this._on.length + 1, ps = this._view ? presses(this._view, this.first) : [];
    const style = `${this._pos && !this.sheet ? `left:${this._pos.left}px; top:${this._pos.top}px;` : ''}${this._high ? `min-height:min(${this._high}px, calc(100dvh - 16px))` : ''}`;
    const at = rows[this._at];
    return html`<div class="backdrop" @click=${() => this._shut()}></div>
      <div class=${`panel${this._pos || this.sheet ? '' : ' hidden'}`} style=${style} role="dialog" aria-modal="true" aria-label=${`Add tiles to a session in ${this.first}`} @keydown=${(e) => this._key(e)}>
        <div class="find"><bx-icon name="search"></bx-icon>
          <input class="q" type="text" role="combobox" aria-expanded="true" aria-controls="tiles" aria-autocomplete="list" aria-activedescendant=${at ? `r${this._at}` : nothing}
            aria-label="Find a tile" placeholder="Find a tile" autocomplete="off" autocapitalize="off" spellcheck="false" .value=${this._q}
            @input=${(e) => { this._q = e.target.value; this._at = -1; const L = this.renderRoot.querySelector('.list'); if (L) L.scrollTop = 0; }}>
          <button class="x" title="Close" aria-label="Close" @click=${() => this._shut()}><bx-icon name="xmark"></bx-icon></button></div>
        ${ps.length ? html`<div class="presses" role="group" aria-label="Sets of tiles">${ps.map((p) => { const on = allOn(this._on, p.tiles);
          return html`<button class="press" data-press=${p.key} aria-pressed=${on ? 'true' : 'false'} title=${p.tiles.slice(0, 20).join('\n')} @click=${() => this._tick(p.tiles, !on)}>${p.label}<span class="n">${p.tiles.length}</span></button>`; })}</div>` : nothing}
        <div class="list" id="tiles" role="listbox" aria-multiselectable="true" aria-label="Tiles" aria-busy=${this._view || this._fail ? nothing : 'true'}>
          ${this._view ? rows.length ? rows.map((r, i) => this._row(r, i)) : html`<div class="say">${this._rows.length ? 'No tile matches' : 'No other tile'}</div>`
            : this._fail ? html`<div class="say" role="alert"><span>${this._fail}</span><button class="b" data-again @click=${() => this._load()}>Try again</button></div>`
              : [58, 74, 46, 66, 52].map((w) => html`<div class="row grey" aria-hidden="true"><i style=${`width:${w}%`}></i></div>`)}
        </div>
        <div class="end"><span class="count" role="status">${tilesWord(n)}</span>
          ${this._full ? html`<span class="said" data-full>${MOST} at most</span>` : this.note && this._can ? html`<span class="said" data-note>${this.note}</span>` : nothing}<span class="grow"></span>
          ${this._on.length ? html`<button class="b" data-clear title=${`${baseOf(this.first)} alone`} @click=${() => this._tick([...this._on], false)}>Clear</button>` : nothing}
          <button class="b go" data-go ?disabled=${!this._can} @click=${() => this._shut(true)}>${this._does ? `${this.act} on ${tilesWord(n)}` : 'Done'}</button></div>
      </div>`;
  }

  _row(r, i) {
    const on = this._on.includes(r.tile), who = othersWord(r), rel = relation(r), no = !r.can;
    const title = [r.tile, no ? r.why : '', (r.others || []).length ? `also edited by ${r.others.join(', ')}${r.trusted ? ', and trusted by you' : ''}` : ''].filter(Boolean).join('\n');
    return html`<div class=${`row${no ? ' no' : ''}${i === this._at ? ' at' : ''}`} id=${`r${i}`} role="option" data-tile=${r.tile} aria-selected=${on ? 'true' : 'false'} aria-disabled=${no && !on ? 'true' : nothing}
        title=${title} @click=${() => { this._at = i; this._toggle(r); }}>
      <span class="box" aria-hidden="true">${on ? html`<bx-icon name="check"></bx-icon>` : nothing}</span>
      <bx-tile-icon tile=${r.tile} size="16"><bx-icon name="window"></bx-icon></bx-tile-icon>
      <span class="nm"><b>${r.name}</b>${r.name !== r.tile ? html`<span class="dir">${r.tile}</span>` : nothing}</span>
      <span class="rel">${(no ? whyShort(r.why) : rel) || nothing}</span>
      ${no ? nothing : who ? html`<span class="who" aria-label=${`also edited by ${r.others.join(', ')}`}><bx-icon name=${r.others.length > 1 ? 'people' : 'person'}></bx-icon><span class="w">${who}</span><span class="n">${r.others.length}</span></span>` : html`<span class="who"></span>`}
    </div>`;
  }

  // the harness's handle (hack/ui-harness)
  testApi() {
    const p = this;
    return {
      get rows() { return p._shown.map((r) => ({ tile: r.tile, can: r.can, on: p._on.includes(r.tile), rel: relation(r), who: othersWord(r), why: r.can ? '' : whyShort(r.why) })); },
      get presses() { return p._view ? presses(p._view, p.first).map((x) => ({ key: x.key, label: x.label, n: x.tiles.length })) : []; },
      get ticked() { return [...p._on]; },
      get loaded() { return !!p._view; },
      get failed() { return p._fail; },
      tick: (tile) => { const r = p._rows.find((x) => x.tile === tile); if (r) p._toggle(r); return p._on.includes(tile); },
      press: (key) => p.renderRoot.querySelector(`[data-press="${key}"]`)?.click(),
      done: () => p.renderRoot.querySelector('[data-go]')?.click(),
      close: () => p._shut(),
    };
  }
}

customElements.define('bx-tile-picker', BxTilePicker);

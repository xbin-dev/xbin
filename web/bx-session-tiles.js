/**
 * <bx-session-tiles> — a session's "6 tiles": the chip in its head (the Agent
 * tab's status row; for a shell the window's status bar), and the list behind
 * it — each tile with the lines the session changed in it and what its code is
 * doing. A press on a tile opens its window, one on its figures the files'
 * differences, there in the list; Add tiles opens the session again on the
 * tiles it is given, with its conversation.
 *
 *   <bx-session-tiles cwd="apps/orders" .tiles=${tiles} session=${id} agent ?busy=${turnRuns}
 *     .blocks=${() => kitBlocks} .ctx=${chatCtx} .at=${{}}></bx-session-tiles>
 *
 *   cwd      the first tile
 *   tiles    all of them, the first first; null on a session of one tile: then
 *            nothing is drawn, and add() still opens the list of tiles
 *   agent    a coding agent's session: its conversation goes on after a restart
 *            (a shell's window asks first: what runs in it ends)
 *   blocks   () → the transcript in the chat kit's blocks, for the lines
 *   ctx      the ChatCtx its files' differences are asked of
 *   at       anything new: what the blocks or the diffs say moved
 *   waits    the restart that waits for the running turn's end, as xbind says
 *            it of the session ({tiles?, signin?}, null: none)
 *
 * While an agent's turn runs an added tile waits for its end. xbind keeps
 * that, not this element: it draws what xbind says, whoever asked for it, with
 * Cancel, and "now", which stops the turn after a confirmation. A sign-in that
 * waits with the tiles is said here too (alone: agent-switch.js).
 *
 * Fires bx-session-tiles {tiles, what, idle} (the window restarts it; idle:
 * when its turn has ended), bx-restart-cancel, bx-session-tile-open {tile}
 * (its window is wanted).
 */
import { LitElement, html, css, nothing, unsafeCSS } from 'lit';
import { scrollCss } from '/vendor/scroll-css.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js';
import '/vendor/bx-tile-picker.js';
import { liveCssText } from '/vendor/bx-live.js';
import { chatCssText } from '/vendor/chat/css.js';
import { fileRows } from '/vendor/chat/cards.js';
import { onEvent, onReconnect } from '/vendor/events-socket.js';
import { isSeveral, setOf, shortNames, tilesWord, listWords } from '/vendor/several.js';
import { TileStates, changesOf } from '/vendor/several-live.js';
import { waitsWith } from '/vendor/agent-switch-words.js';

const SHEET = typeof matchMedia === 'function' ? matchMedia('(max-width: 820px)') : { matches: false };

/** WORDS: what the head says while the tiles wait for the turn, and the confirmation of "now" (agent-switch-words.js's own way of saying it). */
export const WORDS = Object.freeze({
  pending: (n, signin = '') => `Restarts on ${tilesWord(n)}${signin ? ` with ${signin}` : ''} when this turn ends`, cancel: 'Cancel', now: 'Restart now',
  title: (n) => `Stop the turn and restart on ${tilesWord(n)}?`, body: 'What the turn already did stays; the rest of it is lost', ok: 'Stop and restart', waits: 'when the turn ends',
});
const ICONS = { failed: 'error', other: 'agent', held: 'pause', paused: 'pause' };

export class BxSessionTiles extends LitElement {
  static properties = {
    cwd: { type: String },
    session: { type: String },
    tiles: { attribute: false },
    agent: { type: Boolean },
    busy: { type: Boolean },
    ended: { type: Boolean },
    blocks: { attribute: false },
    ctx: { attribute: false },
    at: { attribute: false },
    waits: { attribute: false },
    _list: { state: true },    // the list is open: {left, top | bottom} of its panel once placed
    _pick: { state: true },    // the picker is open: {anchor}
    _open: { state: true },    // the tile whose files are unfolded
  };

  static styles = [scrollCss, unsafeCSS(chatCssText), unsafeCSS(liveCssText), css`
    :host { display: contents; }
    button { font: inherit; letter-spacing: inherit; color: inherit; }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: calc(-1 * var(--bx-focus-width, 3px)); }
    bx-icon, bx-tile-icon { flex: none; }
    .chip { display: inline-flex; align-items: center; gap: 4px; flex: none; box-sizing: border-box; height: 20px; margin: 0; padding: 0 6px; cursor: pointer; white-space: nowrap; font-variant-numeric: tabular-nums;
      border: 1px solid var(--bx-border, #33353F); border-radius: var(--bx-radius, 2px); background: none; color: var(--bx-text, #E9EAF0); }
    .chip:hover, .chip[aria-expanded="true"] { background: var(--bx-control-hover, #33353F); }
    .chip bx-icon { width: 14px; height: 14px; color: var(--bx-muted, #A3A6B6); }
    .chip.failed { border-color: var(--bx-danger, #FF7A7A); }
    .chip.failed bx-icon { color: var(--bx-danger, #FF7A7A); }
    .pending { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 2px 8px; }
    .pending .w { position: relative; padding-top: 2px; }
    .link { white-space: nowrap; padding: 0; border: 0; background: none; color: var(--bx-accent, #8C9BFF); text-decoration: underline; cursor: pointer; }

    .over { position: fixed; inset: 0; z-index: var(--bx-menu-z, 3800); color: var(--bx-text, #E9EAF0); cursor: default;
      font: var(--bx-font, 14.5px/18px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); }
    .over.sheet { background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
    .panel { container: tiles / inline-size; position: fixed; box-sizing: border-box; width: min(480px, calc(100vw - 16px)); max-height: min(520px, calc(100dvh - 16px)); display: flex; flex-direction: column; overflow: hidden;
      background: linear-gradient(to bottom, var(--bx-pane-menu, #2B2C35), var(--bx-pane-menu-to, #25262E)); border: 1px solid var(--bx-border-strong, #666A7E);
      border-radius: var(--bx-radius, 2px); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }
    .panel.hidden { visibility: hidden; }
    .sheet .panel { left: 0; right: 0; bottom: 0; width: auto; max-height: 88dvh; border-width: 1px 0 0; padding-bottom: env(safe-area-inset-bottom, 0); }
    /* every row's columns are the list's (subgrid): the icon, the name, its figures, its state. A row without figures gives their column to its name */
    .rows { flex: 1 1 auto; min-height: 0; overflow: hidden auto; overscroll-behavior: contain; padding: 4px 12px; display: grid; grid-template-columns: 16px minmax(0, 1fr) auto minmax(118px, auto); column-gap: 8px; align-content: start; }
    .row { display: grid; grid-template-columns: subgrid; grid-column: 1 / -1; margin: 0 -8px; padding: 0 8px; min-height: var(--bx-row, 28px); white-space: nowrap; border-radius: var(--bx-radius, 2px); }
    .row:hover { background: var(--bx-pane-menu-hover, #353740); }
    .t { display: grid; grid-template-columns: subgrid; grid-area: 1 / 1 / 2 / -1; align-items: center; min-width: 0; margin: 0 -8px; padding: 0 8px; border: 0; border-radius: var(--bx-radius, 2px); background: none; text-align: left; cursor: pointer; }
    .nm { grid-column: 2 / 4; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
    .lines .nm { grid-column: 2; }
    .first .nm { font-weight: 600; }
    :host(:not([agent])) .panel { width: min(340px, calc(100vw - 16px)); }
    .st { grid-column: 4; display: grid; grid-template-columns: 14px auto; align-items: center; justify-content: start; gap: 6px; color: var(--bx-muted, #A3A6B6); font: var(--bx-font-meta, 450 14px/16px "Atkinson Hyperlegible Next", system-ui, sans-serif); letter-spacing: var(--bx-tracking-meta, 0.03em); }
    .st bx-icon { width: 14px; height: 14px; }
    .st.failed { color: var(--bx-danger, #FF7A7A); }
    .st.building, .st.starting, .st.held, .st.other { color: var(--bx-text, #E9EAF0); }
    .df { grid-area: 1 / 3; display: inline-flex; align-items: center; justify-content: flex-end; gap: 6px; box-sizing: border-box; margin: 0 -4px; padding: 0 4px; border: 0; border-radius: var(--bx-radius, 2px); background: none; font-variant-numeric: tabular-nums; cursor: pointer; }
    .df[disabled] { cursor: default; }
    .df:not([disabled]):hover { background: var(--bx-control-hover, #33353F); }
    .df bx-icon { width: 12px; height: 12px; color: var(--bx-muted, #A3A6B6); }
    .files { grid-column: 1 / -1; padding: 0 0 6px 20px; min-width: 0; }
    .files .bxc-flist { margin: 0; }
    .end { flex: none; display: flex; align-items: center; gap: 8px; min-height: 40px; padding: 0 8px 0 12px; border-top: 1px solid var(--bx-pane-edge, #41434E); }
    .end .grow { flex: 1; }
    .b { flex: none; display: inline-flex; align-items: center; gap: 6px; box-sizing: border-box; height: 28px; padding: 0 11px; cursor: pointer; font-weight: 600; white-space: nowrap;
      border: 1px solid var(--bx-border-strong, #666A7E); border-radius: var(--bx-radius, 2px); background: none; }
    .b:hover { background: var(--bx-pane-menu-hover, #353740); }
    @container tiles (max-width: 400px) { .rows { column-gap: 6px; grid-template-columns: 16px minmax(0, 1fr) auto auto; } .df { gap: 4px; } .st { gap: 4px; } }
    @media (max-height: 320px) { .end { min-height: 34px; } .b { height: 24px; } }
    @media (pointer: coarse) { .row { min-height: 40px; } .b { height: 36px; } .end { min-height: 48px; } .chip { height: 28px; } }
  `];

  constructor() {
    super();
    this.cwd = ''; this.session = ''; this.tiles = null; this.agent = false; this.busy = false; this.ended = false; this.blocks = null; this.ctx = null; this.waits = null;
    this._list = null; this._pick = null; this._open = '';
    this._states = new TileStates();
    this._key = (e) => { if (e.key === 'Escape' && this._list) { e.preventDefault(); e.stopPropagation(); this._close(); } };
  }

  connectedCallback() {
    super.connectedCallback();
    this._off = onEvent((e) => { if (this._several && this._states.event(e)) this.requestUpdate(); });
    this._offRe = onReconnect(() => { if (this._list) this._seed(); });
  }
  disconnectedCallback() { super.disconnectedCallback(); this._off?.(); this._offRe?.(); document.removeEventListener('keydown', this._key, true); }

  get _several() { return isSeveral({ tiles: this.tiles }); }
  get _pending() { return !this.ended && this.waits?.tiles?.length ? this.waits.tiles : null; } // the tiles that wait for the turn's end
  get _all() { return this._several ? this.tiles : [this.cwd]; }

  willUpdate(ch) {
    if (ch.has('tiles') || ch.has('cwd')) this._states.set(this._all);
    if (ch.has('session') || (ch.has('ended') && this.ended)) this._pick = null;
  }
  updated() {
    if (this._list) this._place();
  }

  // what the tiles' code was doing before this list was looked at, and their holds
  async _seed() {
    const tiles = [...this._all];
    const get = (u) => fetch(u).then((r) => (r.ok ? r.json() : null)).catch(() => null);
    get('/api/xbin/components').then((rows) => { if (Array.isArray(rows)) { this._states.listing(rows); this.requestUpdate(); } });
    await Promise.all(tiles.map((t) => get(`/api/xbin/tile-build?tile=${encodeURIComponent(t)}`).then((d) => { if (this._states.hold(t, d)) this.requestUpdate(); })));
  }

  _show(e) {
    if (this._list) { this._close(); return; }
    this._from = e.currentTarget;
    this._list = {}; this._open = '';
    document.addEventListener('keydown', this._key, true);
    this._seed();
    this.updateComplete.then(() => { this._place(); return this.updateComplete; }).then(() => this.renderRoot.querySelector('.panel .t')?.focus({ preventScroll: true })); // (placed first: what is hidden takes no keyboard)
  }
  _close() {
    this._list = null;
    document.removeEventListener('keydown', this._key, true);
    this._from?.isConnected && this._from.focus?.({ preventScroll: true });
  }

  // over the chip, or under it where there is more room; never past the screen's edges
  _place() {
    const p = this.renderRoot.querySelector('.panel');
    if (!p || SHEET.matches) return;
    const a = this._from?.getBoundingClientRect() || { left: 8, top: 8, bottom: 8 }, M = 8, W = window.innerWidth, H = window.innerHeight, h = p.offsetHeight;
    const left = Math.max(M, Math.min(a.left, W - p.offsetWidth - M));
    const top = a.bottom + 4 + h <= H - M ? a.bottom + 4 : a.top - 4 - h >= M ? a.top - 4 - h : H - h - M;
    if (this._list.left !== left || this._list.top !== Math.max(M, top)) this._list = { left, top: Math.max(M, top) };
  }

  /** add(anchor): the list of tiles, this session's ticked; what it is given the session restarts on. */
  add(anchor = null) {
    if (this.ended) return;
    const at = anchor || (this._from?.isConnected ? this._from.getBoundingClientRect() : this.renderRoot.querySelector('.chip')?.getBoundingClientRect() || this.parentElement?.getBoundingClientRect());
    if (this._list) this._close();
    this._pick = { anchor: at };
  }
  _picked(e) {
    e.stopPropagation();
    this._pick = null;
    if (!e.detail.done) return;
    this._go(setOf(this.cwd, e.detail.ticked), true);
  }
  _go(tiles, idle) {
    this.dispatchEvent(new CustomEvent('bx-session-tiles', { bubbles: true, composed: true, detail: { tiles, idle, what: `on ${tilesWord(tiles.length)}` } }));
  }
  _cancel() { this.dispatchEvent(new CustomEvent('bx-restart-cancel', { bubbles: true, composed: true })); }
  async _now() {
    const tiles = this._pending;
    if (!tiles) return;
    let host = this; // the window's own dialog, as every restart asks (agent-switch.js)
    do { host = host.getRootNode?.()?.host; } while (host && typeof host._confirm !== 'function');
    const ask = host ? host._confirm.bind(host) : async (t, b) => window.confirm(`${t}\n\n${b}`);
    if (await ask(WORDS.title(tiles.length), WORDS.body, WORDS.ok) && this._pending) this._go(tiles, false);
  }
  _window(tile) { this._close(); this.dispatchEvent(new CustomEvent('bx-session-tile-open', { bubbles: true, composed: true, detail: { tile } })); }

  render() {
    const n = this._all.length, worst = this._several && !this.ended ? this._states.worst() : '';
    return html`${this._several ? html`<button class=${`chip${worst === 'failed' ? ' failed' : worst ? ' bx-working' : ''}`} aria-haspopup="dialog" aria-expanded=${this._list ? 'true' : 'false'} data-session-tiles
          title=${listWords(this.tiles.map((t) => { const s = this._states.of(t, this.busy); return s.key === 'live' ? t : `${t}: ${s.word}`; }))} @click=${(e) => this._show(e)}><bx-icon name=${worst === 'failed' ? 'error' : 'grid'}></bx-icon>${tilesWord(n)}</button>` : nothing}
      ${this._pending ? html`<span class="pending" data-tiles-pending><span class="bx-working agent w">${WORDS.pending(this._pending.length, waitsWith(this.waits.signin))}</span>
        <button class="link" @click=${() => this._cancel()}>${WORDS.cancel}</button><button class="link" @click=${() => this._now()}>${WORDS.now}</button></span>` : nothing}
      ${this._list ? this._panel() : nothing}
      ${this._pick ? html`<bx-tile-picker first=${this.cwd} .ticked=${this._all.slice(1)} .anchor=${this._pick.anchor} ?sheet=${SHEET.matches} act="Restart" note=${this.busy ? WORDS.waits : ''}
        @bx-tile-picker-change=${(e) => e.stopPropagation()} @bx-tile-picker-close=${(e) => this._picked(e)}></bx-tile-picker>` : nothing}`;
  }

  _panel() {
    const names = shortNames(this.tiles), ch = this.blocks ? changesOf(this.blocks(), this.tiles) : { by: new Map() }, placed = 'left' in this._list || SHEET.matches;
    return html`<div class=${`over${SHEET.matches ? ' sheet' : ''}`} @click=${(e) => { if (e.target === e.currentTarget) this._close(); }}>
      <div class=${`panel${placed ? '' : ' hidden'}`} style=${'left' in this._list && !SHEET.matches ? `left:${this._list.left}px; top:${this._list.top}px` : ''} role="dialog" aria-label=${`This session’s ${tilesWord(this.tiles.length)}`}>
        <div class="rows">${this.tiles.map((t, i) => this._row(t, i, names.get(t), ch))}</div>
        <div class="end"><span>${tilesWord(this.tiles.length)}</span><span class="grow"></span>${this.ended ? nothing : html`<button class="b" data-add-tiles @click=${() => this.add()}><bx-icon name="plus"></bx-icon>Add tiles</button>`}</div>
      </div></div>`;
  }

  _row(tile, i, name, ch) {
    const c = ch.by.get(tile), s = this._states.of(tile, this.busy), open = this._open === tile && !!ch.set, can = !!c && !!ch.set && !!this.ctx, live = s.key === 'building' || s.key === 'starting';
    const files = can && open ? ch.set.files.filter((f) => (f.tile || this.tiles[0]) === tile) : [];
    return html`<div class=${`row${i ? '' : ' first'}${live ? ' bx-working' : ''}${c && this.agent ? ' lines' : ''}`} data-tile=${tile} data-state=${s.key}>
        <button class="t" title=${tile} aria-label=${`${tile}: ${s.word}. Open its window`} @click=${() => this._window(tile)}>
          <bx-tile-icon tile=${tile} size="16"><bx-icon name="window"></bx-icon></bx-tile-icon><span class="nm">${name}</span>
          <span class=${`st ${s.key}`} title=${s.title || nothing}>${ICONS[s.key] ? html`<bx-icon name=${ICONS[s.key]}></bx-icon>` : html`<i></i>`}<span>${s.word}</span></span></button>
        ${!this.agent || !c ? nothing : html`<button class="df" data-lines ?disabled=${!can} aria-expanded=${can ? (open ? 'true' : 'false') : nothing} title=${`${c.files} file${c.files === 1 ? '' : 's'} changed ${ch.sofar ? 'in this turn so far' : 'in the last turn'}`}
          @click=${() => { this._open = open ? '' : tile; }}><span class="bxc-add">+${c.add}</span><span class="bxc-del">−${c.del}</span>${can ? html`<bx-icon name=${open ? 'chevron-down' : 'chevron-right'}></bx-icon>` : nothing}</button>`}
      </div>${files.length ? html`<div class="files">${fileRows(ch.block, ch.set, files, this.ctx)}</div>` : nothing}`;
  }

  // the harness's handle (hack/ui-harness)
  testApi() {
    const s = this;
    return {
      get n() { return s._several ? s.tiles.length : 1; },
      get open() { return !!s._list; },
      get rows() { return s._list ? [...s.renderRoot.querySelectorAll('.row')].map((r) => ({ tile: r.dataset.tile, state: r.dataset.state, word: r.querySelector('.st').textContent.trim(), lines: (r.querySelector('.df')?.textContent || '').replace(/\s+/g, ' ').trim() })) : []; },
      get pending() { return s._pending ? [...s._pending] : null; },
      get picker() { return s.renderRoot.querySelector('bx-tile-picker')?.testApi() ?? null; },
      show: () => s.renderRoot.querySelector('.chip')?.click(),
      close: () => { if (s._list) s._close(); },
      add: () => s.add(),
      cancel: () => s._cancel(),
    };
  }
}

customElements.define('bx-session-tiles', BxSessionTiles);

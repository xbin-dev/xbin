/**
 * <bx-mobile-screen> — the editor of one of the xbin app's mobile screens
 * (D348; docs/elements.md §The mobile screen editor): xbind's own chrome,
 * served at /vendor/bx-mobile-screen.js, so every workspace gets it with
 * xbind. Two hosts: the scaffold's shell (shell/shell-mobile.js, a mobile
 * screen opened from its sidebar) and xbind's page /xbin/mobile#<screen>
 * (web/mobile-page.js), for any shell.
 *
 * It draws the screen as the app will (xb/card-grid.js): a phone-width
 * column (390 pt; iPad 820) of the grid's columns, each card the app's
 * title bar — the tile's name, its marks — over its body: the tile's own
 * card, live, in a sandboxed frame of its native runtime document with the
 * person's access (/c/<tile>/?native=1&preview=1&card=<span>x<rows>, the
 * frame and its token as <bx-frame> gets them: frame-info.js), or the
 * default card (the tile's status line) for a tile without native code.
 * A tile switched off after it was placed (disabled or hidden, D351) keeps
 * its place and is a static card that says so, never a frame — enabling it
 * brings the live card back where it was; one that is no longer a component
 * at all (deleted, or not readable by this person) likewise, with when it
 * was deleted and until when it can be restored where the host knows its
 * record (data.deleted). Both stay movable and removable; no picker offers
 * a switched-off tile.
 * Around that the editor's own handles: drag a card by its title bar to
 * reorder, its corner to resize (snapping to columns and rows, within the
 * tile's range), its corner button to remove; the bar's emoji and name, the
 * width, Add tiles, Delete; the inspector beside the screen; the keyboard
 * for all of it (the inspector lists the keys).
 *
 *   <bx-mobile-screen .data=${{screen, kind, components, status, …}} .ops=${{edit, meta, …}}>
 *
 * The element holds no layout: it draws `data` and acts through `ops`, the
 * host's (each host keeps the protocol page's rules: mobile-screens.js).
 *   data: screen       the screen as shown (an org screen's draft applied)
 *         kind         'personal' | 'org'
 *         org          for an org screen: {org, rev, updatedBy, updatedAt, canEdit, canMeta, draft: {baseRev, dirty} | null, newer}
 *         components   GET /components' rows; status {path: {level, message}}
 *         building     {path: phase}; prompts {path: n} (decisions waiting, the host's)
 *         adminOrgs    orgs the person may share a screen to; recent: tile paths, newest first
 *         whoLabel     (id) → a person's label
 *         deleted      GET /tiles/deleted's records, where the host has them (an admin's,
 *                      a tile manager's): a card whose tile is gone says when
 *   ops:  edit(fn)     fn(screen) → screen: tiles, order, sizes (an org screen: its draft)
 *         meta({name?, icon?}) → Promise<{ok, message?}>   remove() → Promise
 *         enterDraft() discardDraft() publish() copy() share(org) → Promise<{ok, message}>
 *         pickTile(anchorRect, onScreen) → Promise<path|null>   (optional: the host's own picker)
 *         openTile(path)  (optional; default: the tile's page in a new tab)
 *         tileMenu(path, anchorRect)  (optional: the host's own tile menu, from a card's controls;
 *                      its panels come back through openWindow(path, layout))
 * Events: none — the host re-renders the element with the next data.
 * testApi(): the UI harness's handle (hack/ui-harness/passes/mobileeditor.js).
 */
import { LitElement, html, nothing, unsafeCSS, repeat } from '/vendor/lit-all.min.js';
import '/vendor/bx-icons.js';
import '/vendor/bx-tile-icon.js'; // a card's tile named with its icon (D369)
import { liveCssText } from '/vendor/bx-live.js';
import { dragPointer } from '/vendor/bx-kit.js';
import { infoFor, frameSource } from '/vendor/frame-info.js';
import { GRID, colsFor, colWidth, flow, cellBox, screenHeight, snapSpan, snapRows, cardParam, rowsFor } from '/vendor/xb/card-grid.js';
import { cardsOf, cardRange, clampCard, moveCard, resizeCard, removeCard, addCard, withCards, validIcon, screenIcon, cleanName, switchedOff, deletedRecord, cardKind, cardWords } from '/vendor/mobile-screens.js';
import { mobileCssText } from '/vendor/mobile-screen-css.js';
import { pickerTpl, pickerKey, pickerRows } from '/vendor/mobile-picker.js';
import { openDock, dockTpl, dockWidth, cardTools, tileRow } from '/vendor/mobile-tile-dock.js'; // a card's tile: its controls, its window beside the phone (D407)

const WIDTHS = { phone: GRID.phone, ipad: GRID.ipad };
const WIDTH_KEY = 'xbin-mobile-width'; // this browser's choice of the two
const STATUS_ICON = { ok: 'ok', info: 'info', warn: 'warning', error: 'error' };
const STATUS_WORD = { ok: 'OK', info: 'Info', warn: 'Warning', error: 'Error' };
const tileTitle = (path, c) => c?.title || path.slice(path.lastIndexOf('/') + 1);
const sizeWords = (c) => `${c.span} ${c.span === 1 ? 'column' : 'columns'} by ${c.rows === 'auto' ? 'its content' : `${c.rows} ${c.rows === 1 ? 'row' : 'rows'}`}`;
const remembered = () => { try { return localStorage.getItem(WIDTH_KEY) === 'ipad' ? 'ipad' : 'phone'; } catch { return 'phone'; } };

export class BxMobileScreen extends LitElement {
  static properties = {
    data: { attribute: false },
    ops: { attribute: false },
    width: { reflect: true },     // 'phone' | 'ipad'
    _sel: { state: true },        // the selected card's path
    _drag: { state: true },       // a card being moved {path, x, y, to}
    _size: { state: true },       // a card being resized {path, span, rows}
    _scale: { state: true },      // the device drawn smaller to fit the stage (≤ 1)
    _confirm: { state: true },    // Delete asks first
    _pick: { state: true },       // the editor's own tile picker {x, y, q, at}
    _say: { state: true },        // the bar's line {text, undo?, error?}
    _iconBad: { state: true },    // the emoji field holds what isn't one emoji
    _shareOrg: { state: true },
    _dock: { state: true },       // the tile whose window is docked beside the phone ('' none)
    _dockW: { state: true },
    _stack: { state: true },      // the inspector under the device: a narrow window, or a docked tile window's rest
  };
  static styles = [unsafeCSS(liveCssText), unsafeCSS(mobileCssText)];

  constructor() {
    super();
    this.data = null; this.ops = {};
    this.width = remembered();
    this._sel = ''; this._drag = null; this._size = null; this._scale = 1; this._confirm = false; this._pick = null; this._say = null;
    this._iconBad = false; this._shareOrg = ''; this._dock = ''; this._dockW = dockWidth();
    this._frames = new Map(); // path → {key, f: frameSource result | null, state, height}
    this._onMessage = (e) => this._message(e);
  }

  connectedCallback() {
    super.connectedCallback();
    window.addEventListener('message', this._onMessage);
    this._ro = new ResizeObserver(() => this._fit());
  }
  disconnectedCallback() {
    super.disconnectedCallback();
    window.removeEventListener('message', this._onMessage);
    this._ro?.disconnect();
    clearTimeout(this._sayTimer);
  }
  firstUpdated() { const m = this.renderRoot.querySelector('.main'); if (m) this._ro.observe(m); }
  updated(ch) {
    if (ch.has('width') || ch.has('data')) this._fit();
    if (ch.has('data')) {
      const id = this.data?.screen?.id;
      if (id !== this._shown) { this._shown = id; this._sel = ''; this._confirm = false; this._pick = null; this._say = null; this._iconBad = false; this._dom = []; this._frames = new Map(); }
    }
    this._wantFrames();
  }

  // ---- what is drawn ----
  get _screen() { return this.data?.screen ?? null; }
  get _W() { return WIDTHS[this.width] ?? GRID.phone; }
  get _cols() { return colsFor(this._W); }
  get _editable() { return this.data?.kind === 'org' ? !!this.data?.org?.draft : !!this._screen; }
  _comp(path) { return (this.data?.components ?? []).find((c) => c.path === path) ?? null; }
  get _compOf() { const m = new Map((this.data?.components ?? []).map((c) => [c.path, c])); return (p) => m.get(p) ?? null; }
  get _cards() { return cardsOf(this._screen, this._compOf); }
  // rows a card takes now: an "auto" card the rows its content asked for (3 until it says)
  _rowsNow(c) { return c.rows === 'auto' ? (this._frames.get(c.path)?.autoRows ?? 3) : c.rows; }
  _spanNow(c) { return c.rows === 'auto' ? this._cols : c.span; }

  // the cards in the order and at the sizes drawn now: a move or resize in progress applied
  _drawn() {
    let cards = this._cards;
    const d = this._drag, z = this._size;
    if (z) cards = cards.map((c) => (c.path === z.path ? { ...c, span: z.span, rows: z.rows } : c));
    if (d) { const c = cards.find((x) => x.path === d.path); cards = cards.filter((x) => x.path !== d.path); if (c) cards.splice(d.to, 0, c); }
    const at = flow(cards.map((c) => ({ span: this._spanNow(c), rows: this._rowsNow(c) })), this._cols);
    return { cards, at, height: at.height };
  }

  // The cards in a DOM order that never changes with their order on the
  // screen: an <iframe> moved in the DOM loads again, and a live card would
  // start over at every move. Placement is absolute; the keyboard follows the
  // screen's order (the arrow keys, aria-posinset).
  _stable(cards) {
    const by = new Map(cards.map((c) => [c.path, c]));
    this._dom = [...(this._dom ?? []).filter((p) => by.has(p)), ...cards.map((c) => c.path).filter((p) => !(this._dom ?? []).includes(p))];
    return this._dom.map((p) => by.get(p));
  }

  // ---- fitting the device to the stage ----
  _fit() {
    const m = this.renderRoot?.querySelector('.main');
    if (!m) return;
    // the device and the inspector side by side (the inspector under it in a narrow window)
    this._stack = m.clientWidth < 700;
    const avail = m.clientWidth - (this._stack ? 32 : 32 + 16 + 296);
    const k = Math.min(1, Math.max(0.5, avail / (this._W + 2)));
    if (Math.abs(k - this._scale) > 0.005) this._scale = k;
  }

  // what a card's tile is now: listed, switched off, or no longer a component (mobile-screens.js cardKind)
  _kindOf(path) { const comp = this._comp(path); return cardKind(comp, comp ? null : deletedRecord(this.data?.deleted, path)); }

  // ---- live cards: each tile's native runtime document, framed as <bx-frame> frames a tile ----
  // (never a switched-off tile's: its documents are xbind's "switched off" page)
  // (a tile with a card alone — a card entry, no native view, D350 — runs one too: its card)
  _liveOf(c) { const comp = this._comp(c.path); return !!(comp?.native || comp?.mobile?.screen) && !comp.chrome && !switchedOff(comp); }
  _frameKey(c) { return `${cardParam({ span: this._spanNow(c), rows: c.rows })}|${this._W}|${this._frames.get(c.path)?.nonce ?? 0}`; }
  _wantFrames() {
    const cards = this._cards;
    if (this._dock && !cards.some((c) => c.path === this._dock && this._kindOf(c.path).kind === 'tile')) this._dock = ''; // its card left, or the tile did
    // a card that left the screen forgets its frame: one coming back loads anew, and says so anew
    for (const p of [...this._frames.keys()]) if (!cards.some((c) => c.path === p && this._liveOf(c))) this._frames.delete(p);
    for (const c of cards) {
      if (!this._liveOf(c)) continue;
      const key = this._frameKey(c), cur = this._frames.get(c.path);
      if (cur?.key === key) continue;
      const rec = { ...(cur ?? {}), key, f: cur?.f ?? null, state: 'loading', height: 0, autoRows: cur?.autoRows };
      this._frames.set(c.path, rec);
      this._resolveFrame(c.path, key, c);
    }
  }
  async _resolveFrame(path, key, c) {
    const info = await infoFor(path);
    if (!info || info.chrome) { this._setFrame(path, key, { f: null, state: 'none' }); return; } // never chrome: a card holds a frame token, never the person's session
    const f = await frameSource(path, info), n = this._frames.get(path)?.nonce ?? 0; // (n: a reload is another URL — a frame token is the same one for a second, and a save within it reloaded nothing)
    if (!f.sandboxed) { this._setFrame(path, key, { f: null, state: 'none' }); return; }
    const q = `native=1&preview=1&card=${cardParam({ span: this._spanNow(c), rows: c.rows })}&width=${this._W}${n ? `&n=${n}` : ''}`;
    this._setFrame(path, key, { f: { ...f, url: f.url + (f.url.includes('?') ? '&' : '?') + q } });
  }
  _setFrame(path, key, patch) {
    const cur = this._frames.get(path);
    if (cur?.key !== key) return; // a newer size asked for another
    this._frames.set(path, { ...cur, ...patch });
    this.requestUpdate();
  }
  // xbn:card from a card's preview host: what it drew, and its body's height (content and inset)
  _message(e) {
    if (e.data?.type !== 'xbn:card') return;
    for (const fr of this.renderRoot?.querySelectorAll('iframe[data-path]') ?? []) {
      if (fr.contentWindow !== e.source) continue;
      const path = fr.dataset.path, cur = this._frames.get(path);
      if (!cur) return;
      const state = ['widget', 'none', 'error'].includes(e.data.state) ? e.data.state : 'none';
      const h = Math.max(0, Math.min(2000, Number(e.data.height) || 0));
      this._frames.set(path, { ...cur, state, height: h, autoRows: state === 'widget' && h ? rowsFor(GRID.title + h) : cur.autoRows });
      this.requestUpdate();
      return;
    }
  }
  /** addTile(path): a host's "this tile" (the shell's sidebar row): its card added, or selected when it is there. */
  addTile(path) {
    if (this._cards.some((c) => c.path === path)) { this._sel = path; this._focusCard(path); return; }
    if (!this._editable) { this._sayLine({ text: this.data?.kind === 'org' ? 'A shared screen: Edit layout first.' : 'Not editable.' }, 4000); return; }
    this._addPath(path);
  }
  /** openWindow(path, layout): the tile's window docked beside the phone (a host's menu asks for it). */
  openWindow(path, layout) { this._sel = path; return openDock(this, path, layout); }
  /** reload(path): the card's frame loads again (the tile's code changed). */
  reload(path) { const cur = this._frames.get(path); if (cur && this._liveOf({ path })) { this._frames.set(path, { ...cur, nonce: (cur.nonce ?? 0) + 1 }); this.requestUpdate(); } }

  // ---- edits ----
  _edit(fn) { if (this._editable) this.ops?.edit?.((s) => fn(s)); }
  _move(path, to) { this._edit((s) => moveCard(s, path, to, this._compOf)); }
  _resize(path, size) { this._edit((s) => resizeCard(s, path, size, this._compOf)); }
  _remove(path) {
    const cards = this._cards, i = cards.findIndex((c) => c.path === path);
    if (i < 0 || !this._editable) return;
    const title = tileTitle(path, this._comp(path));
    this._edit((s) => removeCard(s, path, this._compOf));
    this._sayLine({ text: `Removed ${title}.`, undo: () => this._edit((s) => withCards(s, cards)) });
    const next = cards[i + 1] ?? cards[i - 1];
    this._sel = next?.path ?? '';
    if (next) this.updateComplete.then(() => this._focusCard(next.path));
  }
  async _add(anchor) {
    if (!this._editable) return;
    const on = new Set(this._cards.map((c) => c.path));
    if (this.ops?.pickTile) {
      const p = await this.ops.pickTile(anchor, on);
      if (p) this._addPath(p);
      return;
    }
    this._pick = { x: anchor?.left ?? 80, y: (anchor?.bottom ?? 80) + 4, q: '', at: 0 };
    this.updateComplete.then(() => this.renderRoot.querySelector('.pick input')?.focus());
  }
  // (never a switched-off tile's card, whoever offered it: an older shell's own picker still lists one)
  _addPath(p) {
    const off = switchedOff(this._comp(p));
    if (off) { this._sayLine({ text: `${tileTitle(p, this._comp(p))} is switched off (${off}): an admin enables it again in the admin console.` }, 6000); return; }
    this._edit((s) => addCard(s, p, this._compOf));
    this._sel = p;
    this._sayLine({ text: `Added ${tileTitle(p, this._comp(p))}.` });
  }
  _sayLine(s, ms = 8000) { clearTimeout(this._sayTimer); this._say = s; this._sayTimer = setTimeout(() => { this._say = null; }, ms); }
  async _meta(patch) {
    const r = await this.ops?.meta?.(patch);
    if (r && !r.ok) this._sayLine({ text: r.message || 'Not saved.', error: true });
  }
  _nameChange(e) {
    const v = cleanName(e.target.value);
    if (!v) { e.target.value = this._screen?.name ?? ''; return; }
    if (v !== this._screen?.name) this._meta({ name: v });
  }
  _iconInput(e) { const v = e.target.value.trim(); this._iconBad = v !== '' && !validIcon(v); }
  _iconChange(e) {
    const v = e.target.value.trim();
    if (v !== '' && !validIcon(v)) { this._iconBad = true; return; }
    this._iconBad = false;
    if (v !== screenIcon(this._screen)) this._meta({ icon: v });
  }
  _fieldKey(e, revert) {
    if (e.key === 'Enter') { e.preventDefault(); e.target.blur(); }
    if (e.key === 'Escape') { e.preventDefault(); e.target.value = revert; this._iconBad = false; e.target.blur(); }
  }
  async _delete() {
    this._confirm = false;
    const r = await this.ops?.remove?.();
    if (r && !r.ok) this._sayLine({ text: r.message || 'Not deleted.', error: true });
  }
  async _do(fn, ...a) { const r = await fn?.(...a); if (r && r.ok === false) this._sayLine({ text: r.message || 'Not saved.', error: true }); else if (r?.message) this._sayLine({ text: r.message }); }
  _setWidth(w) { this.width = w; try { localStorage.setItem(WIDTH_KEY, w); } catch { /* storage off: this page */ } }

  // ---- gestures: a title bar drags (a press without a move selects), a corner resizes ----
  _toGrid(ev) {
    const r = this.renderRoot.querySelector('.grid').getBoundingClientRect();
    return { x: (ev.clientX - r.left) / this._scale, y: (ev.clientY - r.top) / this._scale };
  }
  // where a card dropped at p lands: how many of the other cards come before p in reading order
  _dropIndex(p, path) {
    const rest = this._cards.filter((c) => c.path !== path);
    const at = flow(rest.map((c) => ({ span: this._spanNow(c), rows: this._rowsNow(c) })), this._cols);
    let n = 0;
    at.forEach((a) => {
      const b = cellBox(a, this._W);
      if (p.y >= b.y + b.h || (p.y >= b.y && p.x > b.x + b.w / 2)) n++;
    });
    return n;
  }
  _dragStart(e, path) {
    if (e.button !== 0 || e.target.closest('button')) return;
    e.preventDefault();
    this._sel = path;
    if (!this._editable) { this._focusCard(path); return; }
    const i = this._cards.findIndex((c) => c.path === path);
    const { at } = this._drawn(), box = cellBox(at[i], this._W), p0 = this._toGrid(e);
    const grab = { x: p0.x - box.x, y: p0.y - box.y };
    let moved = false;
    dragPointer({
      ev: e, cursor: 'grabbing',
      onMove: (ev) => {
        const p = this._toGrid(ev);
        if (!moved && Math.hypot(p.x - p0.x, p.y - p0.y) < 4) return;
        moved = true;
        this._drag = { path, x: p.x - grab.x, y: p.y - grab.y, to: this._dropIndex(p, path) };
      },
      onUp: () => {
        const d = this._drag;
        this._drag = null;
        if (d && d.to !== i) this._move(path, d.to);
        this._focusCard(path);
      },
      onCancel: () => { this._drag = null; this._focusCard(path); },
    });
  }
  _resizeStart(e, path) {
    if (e.button !== 0 || !this._editable) return;
    e.preventDefault(); e.stopPropagation();
    this._sel = path;
    const cards = this._cards, i = cards.findIndex((x) => x.path === path), c = cards[i];
    if (!c) return;
    const box = cellBox(this._drawn().at[i], this._W), p0 = this._toGrid(e), range = cardRange(this._comp(path));
    dragPointer({
      ev: e, cursor: 'nwse-resize',
      onMove: (ev) => {
        const p = this._toGrid(ev);
        const want = { span: snapSpan(box.w + p.x - p0.x, this._W), rows: snapRows(box.h + p.y - p0.y) };
        const got = clampCard(range.onlyAuto ? { ...want, rows: 'auto' } : want, range);
        this._size = { path, span: Math.min(got.span, this._cols), rows: got.rows };
      },
      onUp: () => {
        const z = this._size;
        this._size = null;
        if (z && (z.span !== this._spanNow(c) || z.rows !== c.rows)) this._resize(path, { span: z.span, rows: z.rows });
        this._focusCard(path);
      },
      onCancel: () => { this._size = null; },
    });
  }

  // ---- the keyboard: arrows move the focus, Alt+arrows the card, Shift+arrows its size, Delete removes ----
  _focusCard(path) { this.updateComplete.then(() => this.renderRoot.querySelector(`.card[data-path="${CSS.escape(path)}"]`)?.focus()); }
  _cardKey(e, path) {
    const cards = this._cards, i = cards.findIndex((c) => c.path === path), c = cards[i];
    if (!c) return;
    const k = e.key, back = k === 'ArrowLeft' || k === 'ArrowUp', arrow = back || k === 'ArrowRight' || k === 'ArrowDown';
    if (arrow && e.shiftKey && this._editable) {
      const range = cardRange(this._comp(path)), rows = this._rowsNow(c);
      const want = k === 'ArrowLeft' ? { span: c.span - 1, rows: c.rows } : k === 'ArrowRight' ? { span: c.span + 1, rows: c.rows }
        : { span: c.span, rows: rows + (k === 'ArrowDown' ? 1 : -1) };
      const got = clampCard({ span: Math.min(Math.max(1, want.span), this._cols), rows: want.rows }, range);
      if (got.span !== c.span || got.rows !== c.rows) this._resize(path, got);
      else this._sayLine({ text: `${tileTitle(path, this._comp(path))} is at the end of its range.` }, 3000);
    } else if (arrow && e.altKey && this._editable) {
      const to = i + (back ? -1 : 1);
      if (to >= 0 && to < cards.length) this._move(path, to);
    } else if (arrow && !e.ctrlKey && !e.metaKey) {
      const n = cards[Math.max(0, Math.min(cards.length - 1, i + (back ? -1 : 1)))];
      this._sel = n.path; this._focusCard(n.path);
    } else if (k === 'Home' || k === 'End') {
      const n = cards[k === 'Home' ? 0 : cards.length - 1];
      this._sel = n.path; this._focusCard(n.path);
    } else if ((k === 'Delete' || k === 'Backspace') && this._editable) {
      this._remove(path);
    } else if (k === 'Enter' || k === ' ') {
      this._sel = path;
    } else return;
    e.preventDefault();
  }
  _rootKey(e) {
    if (this._pick) { pickerKey(this, e); return; }
    if ((e.ctrlKey || e.metaKey) && e.key === 'z' && this._say?.undo && !e.target.matches?.('input')) { e.preventDefault(); this._say.undo(); this._say = null; }
    if (e.key === 'Escape' && this._confirm) { e.preventDefault(); this._confirm = false; }
  }

  // ---- drawing ----
  _titleBar(c, comp, k) {
    const path = c.path, st = this.data?.status?.[path], phase = this.data?.building?.[path] ?? '';
    const needs = Number(this.data?.prompts?.[path] ?? 0);
    const level = st?.level && st.level !== 'ok' ? st.level : '';
    const mark = k.kind === 'off' ? ['power', 'switched off'] : k.kind === 'gone' && k.at ? ['trash', 'deleted'] : null;
    return html`<div class="tb ${phase ? 'bx-working' : ''} ${needs ? 'bx-needs-you' : ''}" @pointerdown=${(e) => this._dragStart(e, path)}
        title=${this._editable ? 'drag to move; its corner resizes' : ''}>
      <bx-tile-icon tile=${path} size="16"></bx-tile-icon><span class="tn">${tileTitle(path, comp)}</span>
      ${mark ? html`<span class="mk" title=${cardWords(k).head}><bx-icon name=${mark[0]} label=${mark[1]}></bx-icon></span>` : nothing}
      ${phase ? html`<span class="sr">working: ${phase === 'starting' ? 'starting' : 'building'}</span>` : nothing}
      ${needs ? html`<span class="mk warn" title=${`${needs} waiting for you`}><bx-icon name="key" label=${`${needs} waiting for you`}></bx-icon></span>` : nothing}
      ${level ? html`<span class="mk ${level}" title=${`${STATUS_WORD[level] ?? level}: ${st.message ?? ''}`}><bx-icon name=${STATUS_ICON[level] ?? 'info'} label=${STATUS_WORD[level] ?? level}></bx-icon></span>` : nothing}
      <bx-icon class="chev" name="chevron-right"></bx-icon>
    </div>`;
  }
  // the default card: the tile's status line, "Building…", or what a tap does
  _defaultBody(path, comp, why = '') {
    const st = this.data?.status?.[path], phase = this.data?.building?.[path] ?? '';
    if (st?.message) {
      const lv = STATUS_ICON[st.level] ? st.level : 'info';
      return html`<div class="dc st-${lv}">${lv !== 'ok' && lv !== 'info' ? html`<bx-icon name=${STATUS_ICON[lv]} label=${STATUS_WORD[lv]}></bx-icon>` : nothing}<span class="t">${st.message}</span></div>`;
    }
    if (phase) return html`<div class="dc"><span class="t">${phase === 'starting' ? 'Starting…' : 'Building…'}</span></div>`;
    return html`<div class="dc wait" title=${why}><span class="t">Opens its web page.</span></div>`;
  }
  // a card that draws no tile: switched off, or no longer a component — static, in the editor's look, never a frame
  // (as many whole lines as its body holds: the meta font's 16 px)
  _deadBody(k, path, h) {
    const w = cardWords(k), lines = Math.max(1, Math.floor((h - GRID.title - 2 * GRID.inset - 2) / 16));
    return html`<div class="dc dead" data-dead=${k.kind} title=${`${path}: ${w.line}`} style="--m-lines:${lines}"><span class="t"><b>${w.head}</b>${w.rest}</span></div>`;
  }
  // a live card: its frame, under a grey loading line until it says what it
  // drew (the frame stays drawn, so its runtime gets its animation frames)
  _body(c, comp, k, h) {
    if (k.kind !== 'tile') return this._deadBody(k, c.path, h);
    if (!this._liveOf(c)) return this._defaultBody(c.path, comp, 'the default card: this tile has no native code');
    const fr = this._frames.get(c.path), none = fr?.state === 'none' || fr?.state === 'error';
    return html`${fr?.f ? html`<iframe data-path=${c.path} class=${none ? 'off' : ''} src=${fr.f.url} title=${`${tileTitle(c.path, comp)}: its card`}
        sandbox=${fr.f.sandbox} credentialless=${fr.f.credentialless ? '' : nothing} @load=${() => this._frameLoaded(c.path, fr.key)}></iframe>` : nothing}
      ${none ? this._defaultBody(c.path, comp, fr.state === 'error' ? 'its native code failed to load' : 'the tile draws no card of its own')
        : fr?.state !== 'widget' ? html`<div class="dc wait loading" role="status"><span class="t">Loading its card…</span></div>` : nothing}`;
  }
  // a frame that loaded and never said what it drew (a refusal, an error page): the default card, after a while
  _frameLoaded(path, key) {
    setTimeout(() => { const cur = this._frames.get(path); if (cur?.key === key && cur.state === 'loading') { this._frames.set(path, { ...cur, state: 'none' }); this.requestUpdate(); } }, 10000);
  }
  _card(c, at, k, n) {
    const comp = this._comp(c.path), b = cellBox(at, this._W), d = this._drag, z = this._size, kind = this._kindOf(c.path);
    const lifted = d?.path === c.path, sizing = z?.path === c.path, sel = this._sel === c.path;
    const pos = lifted ? { ...b, x: d.x, y: d.y } : b;
    const tab = (this._sel ? sel : k === 0) ? 0 : -1;
    const dead = kind.kind !== 'tile' ? `, ${cardWords(kind).head.toLowerCase()}` : '';
    return html`<div class="card ${sel ? 'sel' : ''} ${lifted ? 'lift' : ''} ${sizing ? 'sizing' : ''} ${dead ? 'dead' : ''}" data-path=${c.path} tabindex=${tab} role="listitem" aria-posinset=${k + 1} aria-setsize=${n}
        style="left:${pos.x}px;top:${pos.y}px;width:${b.w}px;height:${b.h}px"
        aria-label=${`${tileTitle(c.path, comp)}${dead}, ${sizeWords(c)}, card ${k + 1} of ${n}`}
        @focus=${() => { this._sel = c.path; }} @keydown=${(e) => this._cardKey(e, c.path)}>
      ${this._titleBar(c, comp, kind)}
      <div class="cb">${this._body(c, comp, kind, b.h)}</div>
      ${sel && kind.kind === 'tile' && !lifted && !sizing ? cardTools(this, c.path) : nothing}
      ${this._editable ? html`
        <button class="rm" tabindex="-1" title="remove from this screen" aria-label=${`remove ${tileTitle(c.path, comp)}`} @click=${() => this._remove(c.path)}><bx-icon name="xmark"></bx-icon></button>
        <div class="rs" title="drag to resize" @pointerdown=${(e) => this._resizeStart(e, c.path)}></div>` : nothing}
      ${sizing ? html`<span class="chip">${z.span} × ${z.rows === 'auto' ? 'auto' : z.rows}</span>` : nothing}
    </div>`;
  }

  _bar() {
    const s = this._screen, org = this.data?.org, metaOk = this.data?.kind !== 'org' || !!org?.canMeta;
    return html`<div class="bar">
      <div class="ident">
        <input class="emoji" aria-label="Screen emoji" title=${metaOk ? 'one emoji, shown in the screens list (your system\'s emoji picker: Win + . or Ctrl+Cmd+Space)' : ''}
          .value=${screenIcon(s)} ?readonly=${!metaOk} aria-invalid=${this._iconBad ? 'true' : 'false'} maxlength="16" placeholder="—"
          @input=${(e) => this._iconInput(e)} @change=${(e) => this._iconChange(e)} @keydown=${(e) => this._fieldKey(e, screenIcon(s))}>
        <input class="name" aria-label="Screen name" .value=${s?.name ?? ''} ?readonly=${!metaOk}
          @change=${(e) => this._nameChange(e)} @keydown=${(e) => this._fieldKey(e, s?.name ?? '')}>
        ${this.data?.kind === 'org' ? html`<span class="kind" title="an organisation's mobile screen"><bx-icon name="org"></bx-icon>${org?.org}</span>` : nothing}
      </div>
      ${this._iconBad ? html`<span class="err-line" role="alert">One emoji, or nothing.</span>` : nothing}
      <div class="seg" role="group" aria-label="Width">
        <button aria-pressed=${this.width === 'phone' ? 'true' : 'false'} title="a phone: 390 pt, 4 columns" @click=${() => this._setWidth('phone')}><bx-icon name="device"></bx-icon>Phone</button>
        <button aria-pressed=${this.width === 'ipad' ? 'true' : 'false'} title="an iPad: 820 pt, 8 columns" @click=${() => this._setWidth('ipad')}>iPad</button>
      </div>
      <span class="spacer"></span>
      ${this._say ? html`<span class=${this._say.error ? 'err-line' : 'note'} role="status">${this._say.text}</span>
        ${this._say.undo ? html`<button class="quiet" @click=${() => { this._say.undo(); this._say = null; }}>Undo</button>` : nothing}` : nothing}
      ${this._editable ? html`<button class="primary add" @click=${(e) => this._add(e.currentTarget.getBoundingClientRect())}><bx-icon name="plus"></bx-icon>Add tiles</button>` : nothing}
      ${(this.data?.kind !== 'org' || org?.canMeta) && this.ops?.remove ? (this._confirm
        ? html`<span class="confirm" role="group" aria-label="delete this screen?">Delete “${s?.name}”${this.data?.kind === 'org' ? ` for everyone in ${org?.org}` : ''}?
            <button class="danger" @click=${() => this._delete()}>Delete</button><button class="quiet" @click=${() => { this._confirm = false; }}>Cancel</button></span>`
        : html`<button class="quiet danger del" title="delete this mobile screen" @click=${() => { this._confirm = true; this.updateComplete.then(() => this.renderRoot.querySelector('.confirm .quiet')?.focus()); }}><bx-icon name="trash"></bx-icon>Delete</button>`) : nothing}
    </div>`;
  }
  _orgStrip() {
    const o = this.data?.org;
    if (this.data?.kind !== 'org' || !o) return nothing;
    const who = (id) => this.data?.whoLabel?.(id) ?? id ?? 'someone';
    if (!o.draft) {
      return html`<div class="org">
        <bx-icon name="lock"></bx-icon><span class="who">Shared with everyone in <b>${o.org}</b>.</span>
        ${o.updatedBy ? html`<span class="who">Saved by ${who(o.updatedBy)}, rev ${o.rev ?? 1}.</span>` : nothing}
        <span class="spacer"></span>
        ${this.ops?.copy ? html`<button @click=${() => this._do(this.ops.copy)}>Copy to my screens</button>` : nothing}
        ${o.canEdit ? html`<button class="primary" @click=${() => this._do(this.ops.enterDraft)}>Edit layout</button>`
          : html`<span class="who">Read-only for you.</span>`}
      </div>`;
    }
    return html`<div class="org">
      <bx-icon name="pencil"></bx-icon><span class="who">Editing a draft of <b>${this._screen?.name}</b>, based on rev ${o.draft.baseRev}.</span>
      ${o.draft.dirty ? html`<span class="who">Unsaved changes.</span>` : nothing}
      ${o.newer ? html`<span class="newer"><bx-icon name="warning" label="Warning"></bx-icon> rev ${o.rev} was saved by ${who(o.updatedBy)} since.</span>` : nothing}
      <span class="spacer"></span>
      <button class="quiet" @click=${() => this._do(this.ops.discardDraft)}>${o.newer ? 'Reload theirs' : 'Discard'}</button>
      ${o.newer ? html`<button class="danger" ?disabled=${!o.draft.dirty} @click=${() => this._do(this.ops.publish, true)}>Overwrite with mine</button>`
        : html`<button class="primary" ?disabled=${!o.draft.dirty} @click=${() => this._do(this.ops.publish)}>Save and update for everyone</button>`}
    </div>`;
  }

  _inspector(drawn) {
    const c = drawn.cards.find((x) => x.path === this._sel);
    return html`<aside class="insp" aria-label="details">${c ? this._cardPanel(c, drawn) : this._screenPanel(drawn)}</aside>`;
  }
  _cardPanel(c, drawn) {
    const comp = this._comp(c.path), range = cardRange(comp), i = drawn.cards.indexOf(c), n = drawn.cards.length;
    const ed = this._editable, cols = this._cols, rowsNow = this._rowsNow(c), fr = this._frames.get(c.path), k = this._kindOf(c.path);
    const dead = k.kind !== 'tile';
    const kind = dead ? `${cardWords(k).line} Its place on this screen is kept${k.kind === 'off' ? ': enabling it brings its card back here.' : ' until you remove it.'}`
      : !this._liveOf(c) ? 'The default card: its title bar and status line. A tap opens its web page.'
      : fr?.state === 'none' ? 'Its native code draws no card: the app shows the default card.' : fr?.state === 'error' ? 'Its native code failed to load here: the app shows the default card.'
        : 'Live: the tile\'s own card, drawn by its native code with your access.';
    const rangeWords = comp?.mobile?.card ? `The tile allows ${range.minSpan}–${Math.min(range.maxSpan, GRID.maxSpan)} columns and ${range.onlyAuto ? 'only a height that follows its content' : `${range.minRows}–${range.maxRows} rows${range.auto ? ', or its content\'s height' : ''}`}.`
      : 'The tile sets no range: any size.';
    const set = (size) => this._resize(c.path, clampCard({ ...c, ...size }, range));
    return html`
      <div><h3><bx-tile-icon tile=${c.path} size="20"></bx-tile-icon>${tileTitle(c.path, comp)}</h3><div class="path mono">${c.path}</div></div>
      ${tileRow(this, c.path, dead)}
      <div><div class="lbl">Card</div><div class="note" data-card-note=${k.kind}>${kind}</div></div>
      <div><div class="lbl">Size</div>
        <div class="row step"><button aria-label="narrower" title="narrower (Shift+Left)" ?disabled=${!ed || c.span <= range.minSpan} @click=${() => set({ span: Math.min(c.span, cols) - 1 })}><bx-icon name="minus"></bx-icon></button>
          <span class="v" data-span=${c.span}>${Math.min(c.span, cols)} of ${cols} columns</span>
          <button aria-label="wider" title="wider (Shift+Right)" ?disabled=${!ed || c.span >= Math.min(range.maxSpan, cols)} @click=${() => set({ span: c.span + 1 })}><bx-icon name="plus"></bx-icon></button></div>
        <div class="row step"><button aria-label="shorter" title="shorter (Shift+Up)" ?disabled=${!ed || range.onlyAuto || rowsNow <= range.minRows} @click=${() => set({ rows: rowsNow - 1 })}><bx-icon name="minus"></bx-icon></button>
          <span class="v" data-rows=${c.rows}>${c.rows === 'auto' ? `${rowsNow} rows, auto` : `${c.rows} ${c.rows === 1 ? 'row' : 'rows'}`}</span>
          <button aria-label="taller" title="taller (Shift+Down)" ?disabled=${!ed || range.onlyAuto || (c.rows !== 'auto' && c.rows >= range.maxRows)} @click=${() => set({ rows: rowsNow + 1 })}><bx-icon name="plus"></bx-icon></button></div>
        ${range.auto ? html`<label class="check note"><input type="checkbox" .checked=${c.rows === 'auto'} ?disabled=${!ed || range.onlyAuto}
            @change=${(e) => set({ rows: e.target.checked ? 'auto' : rowsNow })}><span>Height follows its content, full width</span></label>` : nothing}
        <div class="note">${rangeWords}</div></div>
      <div><div class="lbl">Order</div>
        <div class="row"><button ?disabled=${!ed || i <= 0} title="Alt+Left" @click=${() => this._move(c.path, i - 1)}>Move earlier</button>
          <button ?disabled=${!ed || i >= n - 1} title="Alt+Right" @click=${() => this._move(c.path, i + 1)}>Move later</button>
          <span class="note">${i + 1} of ${n}</span></div></div>
      <div class="row">
        <button ?disabled=${dead} title=${dead ? cardWords(k).head : ''} @click=${() => (this.ops?.openTile ? this.ops.openTile(c.path) : window.open(`/c/${c.path}/`, '_blank', 'noopener'))}><bx-icon name="popout"></bx-icon>Open the tile</button>
        ${ed ? html`<button class="danger" @click=${() => this._remove(c.path)}><bx-icon name="xmark"></bx-icon>Remove</button>` : nothing}
      </div>`;
  }
  _screenPanel(drawn) {
    const n = drawn.cards.length, W = this._W, cols = this._cols, live = drawn.cards.filter((c) => this._liveOf(c)).length;
    const kinds = drawn.cards.map((c) => this._kindOf(c.path).kind), off = kinds.filter((x) => x === 'off').length, gone = kinds.filter((x) => x === 'gone').length;
    const dead = [off ? `${off} switched off` : '', gone ? `${gone} no longer in this workspace` : ''].filter(Boolean).join(', ');
    const orgs = this.data?.adminOrgs ?? [], org = orgs.includes(this._shareOrg) ? this._shareOrg : orgs[0];
    return html`
      <div><div class="lbl">This screen</div>
        <div class="note">${n ? `${n} ${n === 1 ? 'tile' : 'tiles'}, ${live} with a card of its own${dead ? `; ${dead}` : ''}.` : 'No tiles yet.'} A card's title bar opens the tile on the phone; its body is the tile's.</div></div>
      <div><div class="lbl">The grid</div><div class="metrics">
        <span>Width</span><b>${W} pt, ${cols} columns of ${colWidth(W).toFixed(1).replace(/\.0$/, '')} pt</b>
        <span>Rows</span><b>${GRID.row} pt, 1–${GRID.maxRows} to a card</b>
        <span>Gaps</span><b>${GRID.gap} pt, ${GRID.margin} pt margins</b>
        <span>Title bar</span><b>${GRID.title} pt, body inset ${GRID.inset} pt</b></div></div>
      ${this.data?.kind !== 'org' && orgs.length && this.ops?.share ? html`<div><div class="lbl">Share</div>
        <div class="row"><select aria-label="organisation" @change=${(e) => { this._shareOrg = e.target.value; }}>${orgs.map((o) => html`<option value=${o} ?selected=${o === org}>${o}</option>`)}</select>
          <button @click=${() => this._do(this.ops.share, org)}>Share with ${org}</button></div>
        <div class="note">Its members get a copy as their organisation's mobile screen.</div></div>` : nothing}
      <div><div class="lbl">Keyboard, on a card</div><dl class="keys">
        <dt><kbd>Arrows</kbd></dt><dd>the previous or next card</dd>
        <dt><kbd>Alt + Left, Right</kbd></dt><dd>move it earlier or later</dd>
        <dt><kbd>Shift + Left, Right</kbd></dt><dd>narrower or wider</dd>
        <dt><kbd>Shift + Up, Down</kbd></dt><dd>shorter or taller</dd>
        <dt><kbd>Delete</kbd></dt><dd>remove it (Ctrl + Z puts it back)</dd></dl></div>`;
  }

  render() {
    const s = this._screen;
    if (!s) return html`<div class="main"><div class="stage"><p class="caption">This mobile screen is gone.</p></div></div>`;
    const drawn = this._drawn(), W = this._W, cols = this._cols, ed = this._editable, k = this._scale;
    const gridH = Math.max(screenHeight(drawn.height), screenHeight(4));
    const devH = 44 + gridH + 2, cw = colWidth(W);
    const d = this._drag, slotAt = d ? drawn.at[drawn.cards.findIndex((c) => c.path === d.path)] : null;
    return html`<div class="root ${ed ? 'edit' : ''}" style="display:contents" @keydown=${(e) => this._rootKey(e)}>
      ${this._bar()}
      ${this._orgStrip()}
      <div class="work"><div class="main">
        <div class="stage ${this._stack ? 'stack' : ''}"><div class="devcol" style="max-width:${Math.max((W + 2) * k, 280)}px">
          <div class="scaled" style="width:${(W + 2) * k}px;height:${devH * k}px">
            <div class="device ${ed ? 'edit' : ''}" style="width:${W + 2}px;height:${devH}px;transform:scale(${k});--m-title:${GRID.title}px;--m-inset:${GRID.inset}px">
              <div class="nav"><span class="back"><bx-icon name="chevron-left"></bx-icon></span>${screenIcon(s) ? html`<span>${screenIcon(s)}</span>` : nothing}<span class="nm">${s.name}</span></div>
              <div class="grid ${d || this._size ? 'busy' : ''}" role="list" aria-label=${`the cards of ${s.name}`} style="height:${gridH}px">
                ${Array.from({ length: cols }, (_, i) => html`<div class="col" style="left:${GRID.margin + i * (cw + GRID.gap)}px;width:${cw}px"></div>`)}
                ${slotAt ? html`<div class="slot" style=${(() => { const b = cellBox(slotAt, W); return `left:${b.x}px;top:${b.y}px;width:${b.w}px;height:${b.h}px`; })()}></div>` : nothing}
                ${repeat(this._stable(drawn.cards), (c) => c.path, (c) => { const i = drawn.cards.indexOf(c); return this._card(c, drawn.at[i], i, drawn.cards.length); })}
                ${drawn.cards.length ? nothing : html`<div class="empty"><b>No tiles on this screen yet.</b>
                  <span>Each tile you add is a card: its title bar, and the tile's own card or its status line.</span>
                  ${ed ? html`<button class="primary" @click=${(e) => this._add(e.currentTarget.getBoundingClientRect())}><bx-icon name="plus"></bx-icon>Add tiles</button>` : nothing}</div>`}
              </div>
            </div>
          </div>
          <p class="caption">${W === GRID.phone ? 'A phone' : 'An iPad'}, ${W} pt wide: ${cols} columns. ${ed ? 'Drag a card by its title bar; its corner resizes it.' : ''}</p>
        </div>
        ${this._inspector(drawn)}</div>
      </div>${dockTpl(this)}</div>
      ${this._pick ? pickerTpl(this) : nothing}
    </div>`;
  }

  testApi() {
    const el = this;
    return {
      get screenId() { return el._screen?.id ?? ''; },
      get editable() { return el._editable; },
      get width() { return el.width; },
      setWidth: (w) => el._setWidth(w),
      // the cards as drawn: order, size, place (pt, from the grid's top left) and what the body shows
      get cards() {
        const d = el._drawn();
        return d.cards.map((c, i) => {
          const k = el._kindOf(c.path);
          // state: a live card's (loading | widget | none | error), default, or — a card that draws no tile — off | gone
          return { path: c.path, span: c.span, rows: c.rows, col: d.at[i].col, row: d.at[i].row, ...cellBox(d.at[i], el._W),
            live: el._liveOf(c), state: k.kind !== 'tile' ? k.kind : el._liveOf(c) ? (el._frames.get(c.path)?.state ?? 'loading') : 'default',
            ...(k.kind !== 'tile' ? { words: cardWords(k).line, deleted: !!k.at } : {}) };
        });
      },
      get selected() { return el._sel; },
      select: (path) => { el._sel = path; el._focusCard(path); },
      card: (path) => el.renderRoot.querySelector(`.card[data-path="${CSS.escape(path)}"]`),
      frame: (path) => el.renderRoot.querySelector(`iframe[data-path="${CSS.escape(path)}"]`),
      get pickerOpen() { return !!el._pick; },
      pickerRows: () => pickerRows(el).map((r) => ({ path: r.path, on: r.on })),
      get scale() { return el._scale; },
      get line() { return el._say?.text ?? ''; },
      get docked() { return el._dock; },
      openWindow: (path, layout) => el.openWindow(path, layout),
      window: () => el.renderRoot.querySelector('.dock bx-frame')?.testApi() ?? null, // the docked tile window's own
    };
  }
}

customElements.define('bx-mobile-screen', BxMobileScreen);

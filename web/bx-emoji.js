/**
 * bx-emoji.js — the emoji picker of the workspace's chrome: a screen's
 * emoji, a folder's, a tab group's. A pop-up the size of a menu, or a
 * phone's bottom sheet.
 *
 *   import { pickEmoji, emojiCss } from '/vendor/bx-emoji.js';
 *   const e = await pickEmoji({ anchor: button.getBoundingClientRect(), value: '🚦' });
 *
 *   pickEmoji({anchor, x, y, value, title, sheet, clear}) → Promise<string | null>
 *     anchor   a DOMRect the pop-up opens under; or x, y in px. It stays inside the window
 *     value    the emoji there is now: marked in the grid, and Remove is offered (clear: false: it isn't)
 *     title    what the emoji is for: the sheet's head, and the pop-up's name for a screen reader
 *     sheet    a bottom sheet, as <bx-menu sheet>: the caller knows its narrow layout
 *     → the emoji picked; '' to have none (Remove); null when dismissed (Escape, a press outside)
 *   One at a time: a second call dismisses the first. The focus goes back where it was.
 *
 *   emojiCss   css`` with .emo, the class of whatever draws an emoji in the chrome: the one place its font
 *              (--bx-emoji-font: OpenMoji's line drawings, in the text's colour), size (16 px) and filter are
 *              set. Its text is iconText(emoji) of /vendor/mobile-screens.js, or a browser draws the system's
 *
 * The keys: typing searches (names, keywords, or an emoji itself), the
 * arrows, Page Up/Down, Home and End walk the grid while the search keeps
 * the focus, Enter picks, Tab goes round the search, the groups and Remove.
 * The list (/vendor/emoji-data.js, ~90 KB) and its search
 * (/vendor/emoji-model.js) load on the first open. Only the rows in view are
 * drawn. testApi(): the UI harness's handle (hack/ui-harness/passes/emojipicker.js).
 */
import { LitElement, html, css, nothing, unsafeCSS } from '/vendor/lit-all.min.js';
import { scrollCssText } from '/vendor/bx-scroll.js';
import { deepActive } from '/vendor/bx-kit.js';
import { iconText } from '/vendor/mobile-screens.js';
import '/vendor/bx-icons.js';

export const emojiCss = css`
  .emo { flex: none; display: inline-flex; align-items: center; justify-content: center; width: 1em; height: 1em; font-family: var(--bx-emoji-font, "OpenMoji Black", sans-serif);
    filter: var(--bx-emoji-filter, none); font-size: 16px; font-style: normal; font-weight: 400; font-synthesis: none; letter-spacing: 0; line-height: 1; text-transform: none; white-space: pre; }
`;

// the grid's measures in px: a menu's rows, or a finger's (the cells share the width, so a sheet's columns follow the window)
const POP = { cols: 11, row: 28, head: 24, view: 248 };
const SHEET = { cell: 40, row: 42, head: 28, view: 400 };
const OVER = 3;     // rows drawn past each edge
const M = 8;        // the pop-up's distance to the window's edges

// the list and its search: once a document, and again only after a failure (at an address of its own: a browser may keep a failed import's)
let loading = null, tries = 0;
const load = () => (loading ??= Promise.all(['emoji-model', 'emoji-data'].map((f) => import(`/vendor/${f}.js${tries ? `?again=${tries}` : ''}`)))
  .then(([model, data]) => ({ model, groups: model.parseGroups(data.GROUPS) }))
  .catch((e) => { loading = null; tries++; throw e; }));
let loaded = null; // …as it is once here: an open after the first draws the grid in its first frame

export class BxEmojiPicker extends LitElement {
  static properties = {
    anchor: { attribute: false },
    x: { type: Number },
    y: { type: Number },
    value: { type: String },
    label: { type: String },
    sheet: { type: Boolean, reflect: true },
    clear: { type: Boolean },
    _lib: { state: true },      // {model, groups} once loaded
    _failed: { state: true },
    _q: { state: true },
    _at: { state: true },       // the cell Enter picks, by its number in the grid (-1 none)
    _walk: { state: true },     // the arrows moved it there: it wears the focus ring
    _top: { state: true },      // the grid's scroll
    _view: { state: true },     // …and its height
    _tip: { state: true },      // a group's name while its button is under the pointer or has the focus
    _pos: { state: true },
    _w: { state: true },        // the window's width: a sheet's columns
  };

  static styles = [unsafeCSS(scrollCssText), emojiCss, css`
    :host { position: fixed; inset: 0; z-index: var(--bx-emoji-z, 4100); display: block;
      font: var(--bx-font, 14.5px/18px system-ui, sans-serif); letter-spacing: var(--bx-tracking-ui, 0.04em); color: var(--bx-text, #E9EAF0); }
    * { box-sizing: border-box; }
    button, input { font: inherit; letter-spacing: inherit; color: inherit; }
    button { padding: 0; border: 0; border-radius: var(--bx-radius, 2px); background: none; cursor: pointer; }
    ::placeholder { color: var(--bx-subtle, #8E91A2); opacity: 1; }
    :focus-visible { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: calc(-1 * var(--bx-focus-width, 3px)); }
    .back { position: absolute; inset: 0; touch-action: none; }
    :host([sheet]) .back { background: var(--bx-scrim, rgba(0, 0, 0, 0.55)); }
    .pop { position: fixed; display: flex; flex-direction: column; width: 332px; max-width: calc(100vw - 16px); max-height: calc(100vh - 16px); outline: none; overflow: hidden;
      background: linear-gradient(to bottom, var(--bx-pane-menu, #2B2C35), var(--bx-pane-menu-to, #25262E)); border: 1px solid var(--bx-border-strong, #666A7E);
      border-radius: var(--bx-radius, 2px); box-shadow: var(--bx-shadow-pop, 0 12px 32px rgba(0, 0, 0, 0.6)); }

    .find { flex: none; position: relative; padding: 6px 6px 4px; }
    .find bx-icon { position: absolute; left: 14px; top: 50%; transform: translateY(calc(-50% + 1px)); color: var(--bx-muted, #A3A6B6); pointer-events: none; }
    .q { display: block; width: 100%; height: var(--bx-control-h, 28px); padding: 0 8px 0 30px; border: 1px solid var(--bx-border-strong, #666A7E);
      border-radius: var(--bx-radius, 2px); background: var(--bx-panel, #1F2028); color: var(--bx-text, #E9EAF0); }
    .walk .q:focus-visible { outline: none; }

    /* the groups: a tab's 2 px underline on the one in view; quiet until then */
    .cats { flex: none; display: flex; padding: 0 6px; border-bottom: 1px solid var(--bx-pane-edge, #41434E); }
    .cat { flex: 1 1 0; min-width: 0; height: 28px; display: flex; align-items: center; justify-content: center; border-bottom: 2px solid transparent; border-radius: 0;
      color: var(--bx-muted, #A3A6B6); }
    .cat .emo { font-size: 16px; filter: grayscale(1); opacity: 0.85; }
    .cat:hover { background: var(--bx-pane-menu-hover, #353740); }
    .cat[aria-current="true"] { color: var(--bx-text, #E9EAF0); border-bottom-color: var(--bx-accent, #8C9BFF); }
    .cat[aria-current="true"] .emo, .cat:hover .emo { opacity: 1; }

    .grid { flex: 0 1 248px; min-height: 0; overflow: hidden auto; overscroll-behavior: contain; padding: 0 6px; scrollbar-gutter: stable;
      background: var(--bx-pane-menu-to, #25262E); } /* (one shade: a heading that sticks covers the rows under it) */
    .sec { position: relative; }
    .hd { position: sticky; top: 0; z-index: 1; height: 24px; padding: 7px 4px 3px; background: var(--bx-pane-menu-to, #25262E); font: var(--bx-font-micro, 800 13px/14px system-ui, sans-serif);
      letter-spacing: var(--bx-tracking-micro, 0.09em); text-transform: uppercase; color: var(--bx-muted, #A3A6B6); white-space: nowrap; }
    .row { position: absolute; left: 0; right: 0; height: 28px; display: grid; grid-template-columns: repeat(var(--cols), minmax(0, 1fr)); }
    .c { display: flex; align-items: center; justify-content: center; height: 100%; min-width: 0; overflow: hidden; }
    .c .emo { font-size: 20px; }
    .c.on { background: var(--bx-pane-menu-hover, #353740); }
    .c.now { background: var(--bx-selection, #262C5C); box-shadow: inset 0 0 0 1px var(--bx-accent, #8C9BFF); }
    .walk .c.on { outline: var(--bx-focus-outline, 3px solid #3DD6F5); outline-offset: calc(-1 * var(--bx-focus-width, 3px)); }
    .ph { justify-self: center; align-self: center; width: 18px; height: 18px; border-radius: var(--bx-radius, 2px); background: var(--bx-pane-menu-hover, #353740); }
    .none { padding: 12px 6px; color: var(--bx-muted, #A3A6B6); overflow-wrap: anywhere; }
    .none button { margin-top: 8px; }

    .foot { flex: none; display: flex; align-items: center; gap: 8px; height: 34px; padding: 0 6px 0 10px; border-top: 1px solid var(--bx-pane-edge, #41434E); }
    .foot .emo { flex: none; font-size: 18px; }
    .foot .nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .btn { flex: none; min-height: 26px; padding: 0 8px; font-weight: 600; border: 1px solid var(--bx-border-strong, #666A7E); background: var(--bx-panel, #1F2028); }
    .btn:hover { background: var(--bx-pane-menu-hover, #353740); }

    /* ---- a phone's sheet: every target 40 px or more ---- */
    :host([sheet]) .pop { left: 0; right: 0; width: auto; max-width: none; max-height: none; border-width: 1px 0 0; border-radius: 0; padding-bottom: env(safe-area-inset-bottom);
      animation: bx-emoji-in var(--bx-dur-panel, 200ms) var(--bx-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
    @keyframes bx-emoji-in { from { transform: translateY(24px); opacity: 0.6; } to { transform: none; opacity: 1; } }
    @media (prefers-reduced-motion: reduce) { :host([sheet]) .pop { animation: none; } }
    .shead { flex: none; display: flex; align-items: center; padding: 2px 2px 0 12px; }
    .shead .t { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; }
    .shead button { width: 40px; height: 40px; display: flex; align-items: center; justify-content: center; }
    :host([sheet]) .q { height: 40px; }
    :host([sheet]) .cat { height: 40px; }
    :host([sheet]) .cat .emo { font-size: 20px; }
    :host([sheet]) .grid { flex: 1 1 0; }
    :host([sheet]) .hd { height: 28px; padding-top: 10px; }
    :host([sheet]) .row { height: 42px; }
    :host([sheet]) .c .emo { font-size: 27px; }
    :host([sheet]) .foot { height: 48px; }
    :host([sheet]) .btn { min-height: 40px; padding: 0 12px; }
  `];

  constructor() {
    super();
    this.anchor = null; this.x = 0; this.y = 0; this.value = ''; this.label = ''; this.sheet = false; this.clear = true;
    this._lib = loaded; this._failed = false; this._q = ''; this._at = -1; this._walk = false; this._top = 0; this._view = 0; this._tip = ''; this._pos = null; this._w = innerWidth;
    this._opener = null; this._last = '';
    this._onKey = (e) => this._key(e);
    this._onFit = () => this._place();
  }

  connectedCallback() {
    super.connectedCallback();
    this._opener = deepActive();
    if (this._opener?.tagName === 'IFRAME') { try { this._opener.blur(); } catch { /* fine */ } } // out of a tile's document, or it keeps the keys
    // the window's capture, before any other listener: a dialog or a menu under the picker has its own Escape
    window.addEventListener('keydown', this._onKey, true);
    window.addEventListener('resize', this._onFit);
    window.visualViewport?.addEventListener('resize', this._onFit); // a phone's keyboard: the sheet stands on it
    if (!this._lib) this._load();
    this.updateComplete.then(async () => { this._place(); await this.updateComplete; this._focus(); }); // (hidden until placed, and what is hidden takes no focus)
  }
  disconnectedCallback() {
    super.disconnectedCallback();
    window.removeEventListener('keydown', this._onKey, true);
    window.removeEventListener('resize', this._onFit);
    window.visualViewport?.removeEventListener('resize', this._onFit);
    const o = this._opener;
    if (o?.isConnected && [document.body, null].includes(deepActive())) { try { o.focus({ preventScroll: true }); } catch { /* fine */ } }
  }
  async _load() {
    this._failed = false;
    try { loaded = await load(); this._lib = loaded; if (this._q) this._at = this._grid().n ? 0 : -1; } catch { this._failed = true; }
  }

  // ---- where it stands ----
  _place() {
    const p = this.renderRoot.querySelector('.pop'), W = innerWidth, H = innerHeight, v = window.visualViewport;
    this._w = W;
    if (!p) return;
    if (this.sheet) { // on the window's bottom, or on the keyboard's top
      const h = v?.height ?? H, up = Math.max(0, H - h - (v?.offsetTop ?? 0));
      this._pos = `bottom:${up}px;height:${Math.min(Math.round(h * 0.84), 560)}px`;
    } else {
      const w = p.offsetWidth, h = p.offsetHeight, a = this.anchor;
      let left = a ? a.left : this.x, top = a ? a.bottom + 4 : this.y;
      if (left + w > W - M) left = (a ? a.right : left) - w;
      if (top + h > H - M && (a ? a.top - 4 : top) - h >= M) top = (a ? a.top - 4 : top) - h;
      this._pos = `left:${Math.round(Math.max(M, Math.min(left, W - M - w)))}px;top:${Math.round(Math.max(M, Math.min(top, H - M - h)))}px`;
    }
    this.updateComplete.then(() => { this._view = this._scroller?.clientHeight ?? 0; });
  }
  // the search has the keys at once; on a touch screen the sheet itself, or its keyboard would cover the grid nobody has seen yet
  _focus() { (this.sheet && matchMedia('(pointer: coarse)').matches ? this.renderRoot.querySelector('.pop') : this._find)?.focus({ preventScroll: true }); }
  get _find() { return this.renderRoot.querySelector('.q'); }
  get _scroller() { return this.renderRoot.querySelector('.grid'); }

  // ---- what the grid holds: the recent ones and the groups, or what the search found ----
  get _m() { return this.sheet ? { cols: Math.max(4, Math.floor((this._w - 24) / SHEET.cell)), row: SHEET.row, head: SHEET.head, view: SHEET.view } : POP; }
  _grid() {
    const { model, groups } = this._lib, m = this._m, q = this._q.trim(), key = `${q}|${m.cols}`;
    if (this._g?.key === key && this._g.groups === groups) return this._g.grid;
    this._recent ??= model.recents();
    const sections = q ? [{ key: 'found', label: '', items: model.search(groups, q) }]
      : [{ key: 'recent', label: 'Recent', items: this._recent.slice(0, 2 * m.cols).map((e) => ({ e, n: model.nameOf(groups, e) || 'emoji' })) }, ...groups];
    this._g = { key, groups, grid: model.gridOf(sections, m) };
    return this._g.grid;
  }
  _search(v) {
    this._q = v; this._walk = false; this._top = 0;
    this._at = this._lib && v.trim() && this._grid().n ? 0 : -1;
    if (this._scroller) this._scroller.scrollTop = 0;
  }
  _go(key) {
    const g = this._lib && this._grid();
    if (!g?.n) return;
    const { step, boxOf } = this._lib.model, s = this._scroller;
    // the first step lands on the emoji there is now, else on the first
    const now = this._at < 0 && this.value ? g.sections.filter((x) => x.key !== 'recent').flatMap((x) => { const i = x.items.findIndex((it) => it.e === this.value); return i < 0 ? [] : [x.at + i]; })[0] ?? -1 : -1;
    this._at = now >= 0 ? now : step(g, this._at, key, Math.max(1, Math.floor(s.clientHeight / g.row) - 1));
    this._walk = true; this._tip = '';
    const b = boxOf(g, this._at);
    if (b.top - b.head < s.scrollTop) s.scrollTop = b.top - b.head;
    else if (b.bottom > s.scrollTop + s.clientHeight) s.scrollTop = b.bottom - s.clientHeight;
    this._top = s.scrollTop;
  }
  _toGroup(key) {
    if (this._q) { this._search(''); if (this._find) this._find.value = ''; }
    const sec = this._grid().sections.find((x) => x.key === key);
    this.updateComplete.then(() => { const s = this._scroller; if (sec && s) { s.scrollTop = sec.top; this._top = s.scrollTop; } });
    this._at = -1; this._walk = false;
  }

  // ---- the end of it ----
  _done(value) {
    if (this._over) return;
    this._over = true;
    if (value) this._lib?.model.remember(value);
    this.dispatchEvent(new CustomEvent('bx-emoji-done', { detail: { value } }));
  }
  dismiss() { this._done(null); }
  _pick(i) { const it = this._lib && this._lib.model.itemAt(this._grid(), i); if (it) this._done(it.e); }

  // ---- keys and the pointer ----
  _key(e) {
    e.stopPropagation(); // the picker's alone while it is open; what the browser does with a key it still does
    if (e.isComposing) return;
    const at = deepActive(), q = this._find, inQ = at === q, cat = at?.classList?.contains('cat'), stop = () => e.preventDefault();
    if (e.key === 'Escape') { stop(); this.dismiss(); return; }
    if (e.key === 'Tab') {
      stop();
      const l = [...this.renderRoot.querySelectorAll('.q, .cat[tabindex="0"], .shead button, .none button, .foot button')], i = l.indexOf(at);
      l[(i + (e.shiftKey ? -1 : 1) + l.length) % l.length]?.focus();
      return;
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const onButton = at?.tagName === 'BUTTON' && this.renderRoot.contains(at);
    switch (e.key) {
      case 'Enter': if (!onButton) { stop(); this._pick(this._at); } return;
      case 'ArrowLeft': case 'ArrowRight':
        if (e.shiftKey) return;
        if (cat) { // along the groups
          stop();
          const l = [...this.renderRoot.querySelectorAll('.cat')];
          l[(l.indexOf(at) + (e.key === 'ArrowLeft' ? -1 : 1) + l.length) % l.length].focus();
          return;
        }
        // in the search's words the caret moves, until it stands at their end or the arrows walk already
        if (inQ && q.value && !this._walk && !(e.key === 'ArrowRight' && q.selectionStart === q.value.length)) return;
        stop(); this._go(e.key); return;
      case 'Home': case 'End': if (e.shiftKey || (inQ && q.value && !this._walk)) return; stop(); this._go(e.key); return;
      case 'ArrowUp': case 'ArrowDown': case 'PageUp': case 'PageDown':
        stop();
        if (onButton) this._focus();
        this._go(e.key);
        return;
      default:
        if (e.key.length === 1 && !inQ && !(e.key === ' ' && onButton)) q?.focus(); // typing goes on searching, from anywhere
    }
  }
  _cellOf(e) { const c = e.target.closest?.('.c'); return c ? +c.dataset.i : -1; }
  _hover(e) {
    if (e.pointerType === 'touch') return;
    const at = `${e.clientX},${e.clientY}`; // (the grid scrolled under a still pointer: the arrows' cell stays)
    if (at === this._last) return;
    this._last = at;
    const i = this._cellOf(e);
    if (i >= 0 && (i !== this._at || this._walk)) { this._at = i; this._walk = false; }
  }
  _leave() { this._last = ''; if (!this._walk) this._at = this._q.trim() && this._lib && this._grid().n ? 0 : -1; }

  // ---- what is drawn ----
  _rows(g) {
    const from = this._top - OVER * g.row, to = this._top + (this._view || this._m.view) + OVER * g.row;
    return g.sections.map((s) => {
      const y = s.top + s.head, a = Math.max(0, Math.floor((from - y) / g.row)), b = Math.min(s.rows, Math.ceil((to - y) / g.row)), rows = [];
      for (let r = a; r < b; r++) {
        const at = r * g.cols;
        rows.push(html`<div class="row" role="row" style="top:${s.head + r * g.row}px">${s.items.slice(at, at + g.cols).map((it, k) => {
          const i = s.at + at + k;
          return html`<button class="c ${i === this._at ? 'on' : ''} ${it.e === this.value ? 'now' : ''}" id="c${i}" data-i=${i} role="gridcell" tabindex="-1" aria-label=${it.n}
            aria-selected=${it.e === this.value ? 'true' : 'false'}><span class="emo" data-bx-content>${iconText(it.e)}</span></button>`;
        })}</div>`);
      }
      return html`<div class="sec" role="rowgroup" aria-label=${s.label || 'Found'} data-key=${s.key} style="height:${s.height}px">${s.label ? html`<div class="hd" role="presentation">${s.label}</div>` : nothing}${rows}</div>`;
    });
  }
  _body() {
    if (this._failed) return html`<div class="none" role="alert">The emoji did not load.<br><button class="btn" @click=${() => this._load()}>Try again</button></div>`;
    if (!this._lib) return html`<div class="sec" aria-hidden="true"><div class="hd"></div>${Array.from({ length: 8 }, (_, r) => html`<div class="row" style="top:${this._m.head + r * this._m.row}px">${Array.from({ length: this._m.cols }, () => html`<i class="ph"></i>`)}</div>`)}</div>`;
    const g = this._grid();
    return g.n ? this._rows(g) : html`<div class="none" role="status">No emoji for “${this._q.trim()}”.</div>`;
  }
  _cats() {
    const g = this._lib && this._grid(), groups = this._lib?.groups ?? [], found = !!this._q.trim();
    const shown = found || !g ? '' : (g.sections.findLast((s) => s.top <= this._top + 1) ?? g.sections[0])?.key;
    const has = !!this._recent?.length, first = has ? 'recent' : groups[0]?.key;
    const btn = (key, label, face) => html`<button class="cat" data-key=${key} aria-label=${label} aria-current=${key === shown ? 'true' : 'false'} tabindex=${key === (shown || first) ? 0 : -1}
      @click=${() => this._toGroup(key)} @pointerenter=${() => { this._tip = label; }} @pointerleave=${() => { this._tip = ''; }} @focus=${() => { this._tip = label; }} @blur=${() => { this._tip = ''; }}>${face}</button>`;
    return html`<div class="cats" role="toolbar" aria-label="Groups">${has ? btn('recent', 'Recent', html`<bx-icon name="clock"></bx-icon>`) : nothing}
      ${groups.map((x) => btn(x.key, x.label, html`<span class="emo" data-bx-content>${iconText(x.rep)}</span>`))}${this._lib ? nothing : html`<span class="cat"></span>`}</div>`;
  }
  _foot() {
    const it = this._lib && (this._lib.model.itemAt(this._grid(), this._at) ?? (this.value ? { e: this.value, n: this._lib.model.nameOf(this._lib.groups, this.value) } : null));
    return html`<div class="foot">${this._tip || !it ? nothing : html`<span class="emo" data-bx-content>${iconText(it.e)}</span>`}<span class="nm">${this._tip || it?.n || ''}</span>
      ${this.value && this.clear ? html`<button class="btn rm" @click=${() => this._done('')}>Remove emoji</button>` : nothing}</div>`;
  }
  render() {
    const name = this.label || 'Emoji', body = this._body(), g = this._lib && this._grid();
    return html`
      <div class="back" @click=${() => this.dismiss()} @contextmenu=${(e) => { e.preventDefault(); this.dismiss(); }} @wheel=${(e) => e.preventDefault()}></div>
      <div class="pop ${this._walk ? 'walk' : ''}" role="dialog" aria-modal="true" aria-label=${name} tabindex="-1" style="--cols:${this._m.cols};${this._pos ?? 'visibility:hidden'}">
        ${this.sheet ? html`<div class="shead"><span class="t">${name}</span><button aria-label="Close" @click=${() => this.dismiss()}><bx-icon name="xmark"></bx-icon></button></div>` : nothing}
        <div class="find"><bx-icon name="search"></bx-icon><input class="q" type="search" placeholder="Search emoji" aria-label="Search emoji" autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="done"
          role="combobox" aria-expanded="true" aria-controls="grid" aria-activedescendant=${g && this._at >= 0 ? `c${this._at}` : nothing} @input=${(e) => this._search(e.target.value)}></div>
        ${this._cats()}
        <div class="grid" id="grid" role="grid" aria-label="Emoji" aria-busy=${this._lib || this._failed ? 'false' : 'true'} @scroll=${(e) => { this._top = e.currentTarget.scrollTop; }}
          @pointermove=${(e) => this._hover(e)} @pointerleave=${() => this._leave()} @mousedown=${(e) => { if (this._cellOf(e) >= 0) e.preventDefault(); }} @click=${(e) => this._pick(this._cellOf(e))}>${body}</div>
        ${this._foot()}
      </div>`;
  }

  testApi() {
    const el = this, $ = (s) => el.renderRoot.querySelector(s);
    return {
      get ready() { return !!el._lib; },
      get failed() { return el._failed; },
      get query() { return el._q; },
      get active() { const it = el._lib?.model.itemAt(el._grid(), el._at); return it ? { emoji: it.e, name: it.n, at: el._at } : null; },
      get foot() { return $('.foot .nm').textContent; },
      get groups() { return el._lib ? el._grid().sections.map((s) => ({ key: s.key, count: s.items.length })) : []; },
      get group() { return $('.cat[aria-current="true"]')?.dataset.key ?? ''; },
      get cols() { return el._m.cols; },
      get drawn() { return el.renderRoot.querySelectorAll('.c').length; },
      results: (n = 20) => (el._lib ? el._grid().sections.flatMap((s) => s.items).slice(0, n).map((it) => it.e) : []),
      get focus() { const a = el.renderRoot.activeElement; return a?.matches('.q') ? 'search' : a?.matches('.pop') ? 'panel' : a?.getAttribute('aria-label') || a?.textContent.trim() || ''; },
      cell: (e) => [...el.renderRoot.querySelectorAll('.c')].find((c) => c.textContent === iconText(e)) ?? null,
    };
  }
}
customElements.define('bx-emoji-picker', BxEmojiPicker);

let open = null; // the one shown
export async function pickEmoji({ anchor, x, y, value = '', title = '', sheet = false, clear = true } = {}) {
  open?.dismiss();
  return new Promise((resolve) => {
    const el = Object.assign(new BxEmojiPicker(), { anchor: anchor ?? null, x: x ?? 0, y: y ?? 0, value, label: title, sheet, clear });
    open = el;
    el.addEventListener('bx-emoji-done', (e) => { if (open === el) open = null; el.remove(); resolve(e.detail.value); }, { once: true });
    document.body.append(el);
  });
}

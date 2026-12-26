/**
 * xb/render.js — the Lit reference renderer of the native vocabulary.
 *
 * Draws a native tree (native/spec/tree.md; the vocabulary is xb/vocab.js)
 * as a phone UI in the browser, the way the xbin app draws it with SwiftUI —
 * for previews (`bx preview --native`, the runtime document with
 * `?preview=1`), fixture screenshots and tests. It is never used by the web
 * shell, and a tile never imports it.
 *
 *   import '/vendor/xb/render.js';           // defines <xb-view> and xb-*
 *   const view = document.createElement('xb-view');
 *   view.theme = 'dark';                      // '' follows prefers-color-scheme
 *   view.text = 'large';                      // iOS xxxLarge type scale
 *   view.compact = true;                      // a widget's card: tight margins, clipped
 *   view.onevent = (k, type, payload, n) => xbn.event(k, type, payload, n);
 *   view.apply(msg);                          // {op:'mount'|'patch'} from the runtime
 *   view.setTree({v: 1, root});               // or a whole tree (fixtures)
 *
 * The view keeps its own copy of the tree ("what the app shows"): a user
 * change to a controlled prop (a field's value, a toggle, a sheet's open…)
 * is written into that copy and reported with the event that carries it
 * (tree.md §6), so an unchanged re-render needs no patch. Renderer-owned
 * state (an unbound disclosure's open, an uncontrolled tab) lives beside it,
 * per node key. Every node is drawn as an xb-<primitive> element carrying
 * data-k=<key>, so tests can find and drive it.
 *
 * Other hooks: view.oncopy(text) (default: the clipboard), view.loadImage(src)
 * → URL (default: src resolved against the document), view.onupload(node,
 * file) (what a composer or an `attach` button uploads; default: none).
 *
 * The control kit (D350): view.onaction(node, action, {value, index}) runs a
 * node's `action` as the app does (xb/actions.js; default: copy only) and
 * resolves to what came back ({kind, ok, status, body}); view.live = false
 * draws a kept copy — no runtime: every action runs, no JS handler is
 * asked; view.now pins the clock a `time` reads (default: the real one,
 * redrawn as it moves); view.locale its locale; view.cardState =
 * {state: 'loading'|'error'|'empty', text} draws a card's state in the
 * app's own look instead of its tree (cardState(), tree.md §15).
 */
import { LitElement, html, css, nothing, repeat } from '/vendor/lit-all.min.js';
import { applyOps, cloneJSON } from '/vendor/xb/rt-diff.js';
import { VOCAB } from '/vendor/xb/vocab.js';
import { TOKENS, TYPE_CLASSES } from '/vendor/xb/render-theme.js';
import { own, cls, icon, str } from '/vendor/xb/render-base.js';
import { STRUCTURE, STRUCTURE_CSS } from '/vendor/xb/render-structure.js';
import { CONTENT, CONTENT_CSS } from '/vendor/xb/render-content.js';
import { CONTROLS, CONTROLS_CSS, overlays, OVERLAY_CSS, pressKeys } from '/vendor/xb/render-controls.js';
import { PICKERS_CSS } from '/vendor/xb/render-pickers.js';
import { CHAT, CHAT_CSS } from '/vendor/xb/render-chat.js';
import { AGENT, AGENT_CSS } from '/vendor/xb/render-agent.js';
import { KIT, KIT_CSS } from '/vendor/xb/render-kit.js';
import { LISTS, LISTS_CSS } from '/vendor/xb/render-lists.js';
import { PAGER, PAGER_CSS } from '/vendor/xb/render-pager.js';
import { EDITS, EDITS_CSS } from '/vendor/xb/render-edits.js';
import { MEDIA, MEDIA_CSS, openFiles } from '/vendor/xb/render-media.js';
import { FIELDS, FIELDS_CSS } from '/vendor/xb/render-fields.js';
import { STEPS, STEPS_CSS } from '/vendor/xb/render-steps.js';
import { DOCK, DOCK_CSS } from '/vendor/xb/render-dock.js';
import { COMPOSER, COMPOSER_CSS, checkHearing, endHearing } from '/vendor/xb/render-composer.js';
import { actionOf } from '/vendor/xb/actions.js';
import '/vendor/xb/render-chart.js';

const R = { ...STRUCTURE, ...CONTENT, ...CONTROLS, ...CHAT, ...AGENT, ...KIT, ...LISTS, ...PAGER, ...EDITS, ...MEDIA, ...FIELDS, ...STEPS, ...DOCK, ...COMPOSER };

// Every primitive is an xb-<name> element (a plain custom element — the
// view's shadow root styles them all), so the DOM reads like the tree.
for (const name of [...Object.keys(VOCAB.prims), 'unknown']) {
  const tag = `xb-${name}`;
  if (!customElements.get(tag) && name !== 'chart') customElements.define(tag, class extends HTMLElement {});
}

// xb-edge: a list's or transcript's start/end sentinel — fires `edge` (detail:
// in view) when it comes into or goes out of view (rev 2 `edge` events).
if (!customElements.get('xb-edge')) {
  customElements.define('xb-edge', class extends HTMLElement {
    connectedCallback() {
      this.io = new IntersectionObserver((es) => {
        const e = es[es.length - 1];
        if (e) this.dispatchEvent(new CustomEvent('edge', { detail: e.isIntersecting }));
      });
      this.io.observe(this);
    }
    disconnectedCallback() { this.io?.disconnect(); }
  });
}

// xb-more: fires `more` on its host when it scrolls into view (list/transcript paging).
if (!customElements.get('xb-more')) {
  customElements.define('xb-more', class extends HTMLElement {
    connectedCallback() {
      this.io = new IntersectionObserver((es) => {
        if (es.some((e) => e.isIntersecting)) this.dispatchEvent(new CustomEvent('more'));
      });
      this.io.observe(this);
    }
    disconnectedCallback() { this.io?.disconnect(); }
  });
}

class Cx {
  constructor(v, place, extra) { this.v = v; this.place = place; this.x = extra || {}; }
  in(place, extra) { return new Cx(this.v, place ?? this.place, extra ? { ...this.x, ...extra } : this.x); }
  node(n) { return drawNode(n, this); }
  kids(n, place) {
    const c = place ? this.in(place) : this;
    return repeat(n.c || [], (x) => x.k, (x) => drawNode(x, c));
  }
  val(n, prop, d) {
    if (own(n.p, prop)) return n.p[prop];
    const u = this.v.uiOf(n.k);
    return own(u, prop) ? u[prop] : d;
  }
  on(n, type) { return Array.isArray(n.e) && n.e.includes(type); }
  emit(n, type, payload) { this.v.emit(n, type, payload); }
  act(n, type, payload) { return this.v.act(n, type, payload); }
  ui(k) { return this.v.uiOf(k); }
  update() { this.v.requestUpdate(); }
}

function drawNode(n, cx) {
  if (!n || typeof n !== 'object') return nothing;
  const f = R[n.t];
  if (f) return f(n, cx);
  return html`<xb-unknown data-k=${n.k} class=${cls(cx.place === 'group' && 'cell')}>
    ${icon('ui-unknown')}<span>${str(n.t)}</span></xb-unknown>`;
}

// Roots that lay themselves out over the whole view; anything else gets a
// scrolling body with margins.
const FULL = new Set(['screen', 'nav', 'fragment', 'split', 'tabs', 'sheet', 'transcript']);

const BASE_CSS = css`
  :host {
    display: block; position: relative; height: 100%; overflow: hidden;
    background: var(--xb-bg); color: var(--xb-text);
    font: var(--xb-font-body); letter-spacing: -0.2px;
    -webkit-font-smoothing: antialiased; -webkit-tap-highlight-color: transparent;
    text-size-adjust: 100%;
  }
  * { box-sizing: border-box; }
  .root { position: absolute; inset: 0; contain: layout paint; display: flex; flex-direction: column; }
  .root > * { flex: 1 1 auto; min-height: 0; }
  .loose { overflow: auto; padding: 16px var(--xb-margin) 32px; display: flex; flex-direction: column; gap: 12px; }
  .loose > * { flex-shrink: 0; }
  /* compact: a widget's card (tree.md §13) — a fixed size, tight margins, no scrolling */
  :host([compact]) .loose { overflow: hidden; padding: var(--xb-card-inset, 10px); gap: 8px; } /* a mobile screen's card: 8 (preview-host &card=, D348) */
  /* a card's state in the app's own look (cardState, tree.md §15) */
  .cstate { display: flex; flex-direction: column; gap: 8px; padding: var(--xb-card-inset, 10px); overflow: hidden; }
  .cstate-line { display: flex; align-items: flex-start; gap: 6px; font: var(--xb-font-footnote); color: var(--xb-muted); }
  .cstate-line.error { color: var(--xb-danger); }
  .cstate-line .ic { width: 15px; height: 15px; flex: none; }
  pre { tab-size: 4; }
  button { font: inherit; color: inherit; letter-spacing: inherit; background: none; border: 0; padding: 0; margin: 0; cursor: pointer; }
  button:disabled { cursor: default; }
  button:focus-visible, input:focus-visible, textarea:focus-visible, select:focus-visible {
    outline: 2px solid color-mix(in srgb, var(--xb-accent) 70%, transparent); outline-offset: 1px;
  }
  input, textarea, select { font: inherit; color: inherit; letter-spacing: inherit; }
  .ic { width: var(--xb-icon); height: var(--xb-icon); flex: none; display: block; }
  .ic-unknown { opacity: 0.5; }
  .spin { width: 20px; height: 20px; flex: none; animation: xb-spin 1s steps(12) infinite; color: var(--xb-muted); }
  @keyframes xb-spin { to { transform: rotate(360deg); } }
  xb-unknown { display: flex; align-items: center; gap: 8px; padding: 10px 12px; color: var(--xb-muted);
    /* theme-ok: the app's shapes (the native renderer draws them; plan §6) */
    border: 1px dashed var(--xb-border); border-radius: 8px; font: var(--xb-font-footnote); }
  xb-unknown.cell { border: 0; border-radius: 0; padding: 11px 16px; }
  xb-fragment { display: contents; }
  [hidden] { display: none !important; }
`;

export class XbView extends LitElement {
  static properties = {
    theme: { reflect: true },
    text: { reflect: true },
    compact: { type: Boolean, reflect: true }, // draw a widget's card: tight, clipped (tree.md §13)
    live: { type: Boolean }, // false: a kept copy, no runtime — actions run, handlers aren't asked (D350)
    now: { type: Number }, // a pinned clock for `time` (ms); unset: the real one
    cardState: { attribute: false }, // {state, text}: the card's state, drawn instead of its tree (§15)
  };

  static styles = [TOKENS, TYPE_CLASSES, BASE_CSS, STRUCTURE_CSS, CONTENT_CSS, CONTROLS_CSS, PICKERS_CSS, CHAT_CSS, AGENT_CSS, KIT_CSS, LISTS_CSS, PAGER_CSS, EDITS_CSS, MEDIA_CSS, FIELDS_CSS, STEPS_CSS, DOCK_CSS, COMPOSER_CSS, OVERLAY_CSS];

  constructor() {
    super();
    this.theme = '';
    this.text = '';
    this.root = null; // the tree the view shows (its own copy)
    this.n = undefined; // n of the last applied mount/patch
    this.onevent = null;
    this.oncopy = null;
    this.onupload = null;
    this.ondictate = null; // (say) => stop: the app's ear, played by the host (D426, render-composer.js)
    this.loadImage = null;
    this.onaction = null;
    this.live = true;
    this.now = undefined;
    this.locale = '';
    this.cardState = null;
    this.actions = []; // every action the view ran: {k, action, result}
    this.events = []; // every event the view sent: [k, type, payload, n]
    this._ui = new Map();
    this._images = new Map();
    this._overlay = null; // {kind: 'confirm'|'menu'|'image', …}
    this._shown = new Set();
  }

  // ── input ───────────────────────────────────────────────────────────────
  setTree(tree) {
    const root = tree && tree.root ? tree.root : tree;
    this.root = root ? cloneJSON(root) : null;
    this.n = undefined;
    this._changed();
  }

  // apply(msg): a runtime message. mount/patch change the tree (true);
  // everything else is the host's business (false).
  apply(msg) {
    if (!msg || typeof msg !== 'object') return false;
    if (msg.op === 'mount') {
      this.root = cloneJSON(msg.root);
    } else if (msg.op === 'patch') {
      if (!this.root) return false;
      try { this.root = applyOps(this.root, cloneJSON(msg.ops)); } catch (e) {
        console.error('[xb-view] patch failed; asking for a remount', e);
        this.dispatchEvent(new CustomEvent('xb-remount'));
        return false;
      }
    } else return false;
    if (typeof msg.n === 'number') this.n = msg.n;
    this._changed();
    return true;
  }

  get tree() { return this.root ? { v: 1, root: cloneJSON(this.root) } : null; }

  _changed() {
    const live = new Set();
    const walk = (x) => { live.add(x.k); for (const c of x.c || []) walk(c); };
    if (this.root) walk(this.root);
    for (const k of this._ui.keys()) if (!live.has(k)) this._ui.delete(k);
    this.requestUpdate();
  }

  // ── state and events ────────────────────────────────────────────────────
  uiOf(k) {
    let u = this._ui.get(k);
    if (!u) { u = {}; this._ui.set(k, u); }
    return u;
  }

  // emit(n, type, payload): the user acted on node n. When the event reports
  // a prop (vocab `reports`), the view first shows the new value: bound props
  // are updated in the tree copy (and the event always goes out, so the
  // runtime's shadow stays true), unbound ones are the renderer's own. Other
  // events go out only when the tile listens.
  emit(n, type, payload = {}) {
    const rep = VOCAB.prims[n.t]?.events?.[type]?.reports;
    let bound = false;
    if (rep) {
      const v = own(rep, 'value') ? rep.value : payload[rep.from || rep.prop];
      if (v !== undefined) {
        if (own(n.p, rep.prop)) { n.p[rep.prop] = cloneJSON(v); bound = true; }
        else this.uiOf(n.k)[rep.prop] = cloneJSON(v);
      }
    }
    this.requestUpdate();
    if (!bound && !(Array.isArray(n.e) && n.e.includes(type))) return false;
    const pl = cloneJSON(payload);
    this.events.push([n.k, type, pl, this.n]);
    if (this.events.length > 1000) this.events.shift();
    if (typeof this.onevent === 'function') this.onevent(n.k, type, pl, this.n);
    this.dispatchEvent(new CustomEvent('xb-event', { detail: { k: n.k, type, payload: pl, n: this.n } }));
    return true;
  }

  // act(n, type, payload): a tap or a change on a node that may carry an
  // `action` (D350, tree.md §14). A JS handler for it wins while the runtime
  // is live; otherwise the view runs the action through the host (the app's
  // executor), showing the node busy meanwhile, and a live runtime that
  // listens hears `done`. A change of a controlled value is reported either
  // way (the runtime's shadow stays true; an unbound one is the view's).
  act(n, type, payload = {}) {
    const a = actionOf(n, payload);
    const listens = Array.isArray(n.e) && n.e.includes(type);
    if (!a || (listens && this.live)) return this.emit(n, type, payload);
    const several = type === 'select'; // a picker of several (rev 4): the call carries them all
    if (type === 'change' || several) this.emit(n, type, payload);
    const u = this.uiOf(payload.index == null ? n.k : `${n.k}#${payload.index}`);
    if (u.acting) return false;
    u.acting = true;
    this.requestUpdate();
    const run = typeof this.onaction === 'function' ? this.onaction : (_, x) => (x.copy != null ? this.copy(x.copy).then((ok) => ({ kind: 'copy', ok })) : { ok: false });
    Promise.resolve().then(() => run(n, a, { value: several ? payload.values : payload.value, index: payload.index })).then((r) => {
      this.actions.push({ k: n.k, action: a, result: r ?? null });
      if (r?.kind === 'call' && !r.refused && !r.cancelled && this.live && Array.isArray(n.e) && n.e.includes('done')) {
        const done = { status: r.status ?? 0, ok: !!r.ok, body: r.body ?? null };
        if (payload.index != null) done.index = payload.index; // a kv's or an agenda's line
        this.emit(n, 'done', done);
      }
    }, (e) => console.error('[xb-view] action failed', e)).finally(() => { u.acting = false; this.requestUpdate(); });
    return true;
  }

  // clock(): what a `time` reads — the pinned `now`, else the real clock
  // (the view redraws itself while relative times are on screen).
  clock() { return Number.isFinite(this.now) ? this.now : Date.now(); }

  connectedCallback() {
    super.connectedCallback();
    this._keys = (e) => pressKeys(this, e); // buttons' shortcuts (button rev 6)
    window.addEventListener('keydown', this._keys);
    this._tick = setInterval(() => { if (!Number.isFinite(this.now) && this.renderRoot?.querySelector?.('xb-time, [data-ticks]')) this.requestUpdate(); }, 15000);
  }
  disconnectedCallback() { window.removeEventListener('keydown', this._keys); clearInterval(this._tick); endHearing(this); super.disconnectedCallback(); }

  // ── services for primitives ─────────────────────────────────────────────
  async copy(text) {
    if (typeof this.oncopy === 'function') return this.oncopy(String(text));
    try { await navigator.clipboard.writeText(String(text)); return true; } catch { return false; }
  }

  // confirm({title, message, label, destructive}) → Promise<bool>: the
  // confirmation dialog a button's `confirm` shows before its tap.
  confirm(opts) {
    return new Promise((resolve) => {
      this._overlay = { kind: 'confirm', opts: opts || {}, resolve };
      this.requestUpdate();
    });
  }

  // openMenu(n, anchor, sub): a menu's popover under its button; `sub` (a
  // submenu, rev 2): in place of the open one, at the same spot.
  openMenu(n, anchor, sub = false) {
    const prev = this._overlay;
    if (sub && prev?.kind === 'menu') { this._overlay = { ...prev, n }; this.requestUpdate(); return; }
    const r = anchor.getBoundingClientRect();
    const me = this.getBoundingClientRect();
    // (from a bottom toolbar it opens upwards)
    const up = anchor.closest?.('.bottombar') ? me.bottom - r.top + 6 : 0;
    this._overlay = { kind: 'menu', n, at: { top: r.bottom - me.top + 6, left: r.left - me.left, right: me.right - r.right, up } };
    this.requestUpdate();
  }

  // openPick(n, chosen): the options of a `sheet` picker (rev 4), over everything.
  openPick(n, chosen) { this._overlay = { kind: 'pick', n, chosen: [...chosen], from: [...chosen], q: '' }; this.requestUpdate(); }

  // openTip(tip, anchor): a `tip`'s words under its info button.
  openTip(tip, anchor) {
    const r = anchor.getBoundingClientRect(), me = this.getBoundingClientRect();
    this._overlay = { kind: 'tip', tip, at: { top: r.bottom - me.top + 4, left: r.left - me.left - 16, width: me.width } };
    this.requestUpdate();
  }

  closeOverlay(result) {
    const o = this._overlay;
    this._overlay = null;
    if (o?.resolve) o.resolve(result);
    this.requestUpdate();
  }

  // image(src) → a URL to draw, or '' while it loads.
  image(src) {
    src = str(src);
    if (!src) return '';
    if (src.startsWith('data:')) return src;
    const have = this._images.get(src);
    if (typeof have === 'string') return have;
    if (!have) {
      if (typeof this.loadImage !== 'function') {
        try { return new URL(src, document.baseURI).href; } catch { return ''; }
      }
      const p = Promise.resolve(this.loadImage(src)).then((u) => {
        this._images.set(src, u || '');
        this.requestUpdate();
      }, () => { this._images.set(src, ''); this.requestUpdate(); });
      this._images.set(src, p);
    }
    return '';
  }

  // imageFailed(src): it was asked for, and there is none
  imageFailed(src) { return this._images.get(src) === ''; }

  // the image full screen; `low`, a small copy, stands there until it is
  showImage(src, alt, low = '') { this._overlay = { kind: 'image', src, alt, low }; this.requestUpdate(); }

  // openFiles(files, index): the viewer on `files` ({name, mime, src, size?}),
  // the app's viewer (D419: `files`, a message's file, native.preview)
  openFiles(files, index = 0) { openFiles(this, files, index); }

  // screens report `appear` once each time they come on screen
  shown(n, cx) { if (cx.on(n, 'appear')) this._shownNow.add(n); }

  // ── drawing ─────────────────────────────────────────────────────────────
  render() {
    this._shownNow = new Set();
    const r = this.root;
    const cx = new Cx(this, 'free', {});
    const cs = this.cardState;
    const body = cs && ['loading', 'error', 'empty'].includes(cs.state) ? cardStateView(cs, cx)
      : !r ? nothing : FULL.has(r.t) ? cx.node(r) : html`<div class="loose">${cx.node(r)}</div>`;
    return html`<div class="root" part="root">${body}</div>${overlays(this)}`;
  }

  // Rev 2 scroll anchors: before a render, where each anchored child sits;
  // after it, the scroller moves by however far the child moved.
  willUpdate() {
    this._anchors = [];
    for (const el of this.renderRoot?.querySelectorAll?.('[data-anchor]') ?? []) {
      const child = anchorChild(el, el.dataset.anchor);
      const sc = scroller(el);
      if (child && sc) this._anchors.push({ k: el.dataset.k, key: el.dataset.anchor, top: child.getBoundingClientRect().top, sc });
    }
  }

  // Rev 2 jumps: a changed scrollTo scrolls its child (or start/end) into
  // view; a list or transcript first drawn with an anchor opens at it.
  _scrollJumps() {
    for (const el of this.renderRoot.querySelectorAll('[data-anchor]')) {
      const u = this.uiOf(el.dataset.k);
      if (u.anchored) continue;
      const child = anchorChild(el, el.dataset.anchor);
      if (!child) continue;
      u.anchored = true;
      const sc = scroller(el);
      if (sc) sc.scrollTop += child.getBoundingClientRect().top - sc.getBoundingClientRect().top - 8;
    }
    for (const a of this._anchors || []) {
      const el = this.renderRoot.querySelector(`[data-k="${CSS.escape(a.k)}"]`);
      const child = el && anchorChild(el, a.key);
      if (child) a.sc.scrollTop += child.getBoundingClientRect().top - a.top;
    }
    for (const el of this.renderRoot.querySelectorAll('[data-scroll-to]')) {
      const u = this.uiOf(el.dataset.k);
      const to = el.dataset.scrollTo;
      if (u.scrolledTo === to) continue;
      u.scrolledTo = to;
      const key = to.split('#')[0];
      const sc = scroller(el);
      if (key === 'start' || key === 'end') {
        if (sc) sc.scrollTop = key === 'start' ? 0 : sc.scrollHeight;
      } else anchorChild(el, key)?.scrollIntoView({ block: 'nearest' });
    }
  }

  updated() {
    this._scrollJumps();
    checkHearing(this);
    // transcripts with `follow` stay at the bottom while the user is there
    // (not while an `anchor` holds a child in place)
    for (const el of this.renderRoot.querySelectorAll('xb-transcript.follow:not([data-anchor])')) {
      if (this.uiOf(el.dataset.k).atBottom !== false) el.scrollTop = el.scrollHeight;
    }
    const now = new Set([...this._shownNow].map((n) => n.k));
    for (const n of this._shownNow) if (!this._shown.has(n.k)) this.emit(n, 'appear', {});
    this._shown = now;
  }

  // find(k): the node with key k in the view's tree, or null.
  find(k) {
    const walk = (x) => { if (x.k === k) return x; for (const c of x.c || []) { const f = walk(c); if (f) return f; } return null; };
    return this.root ? walk(this.root) : null;
  }

  cx(place = 'free') { return new Cx(this, place, {}); }
}

// cardStateView({state, text}): a card's state as the app draws it — loading
// the house grey (a stat's and a line's shapes, never a spinner), error and
// empty one line (tree.md §15).
function cardStateView(cs, cx) {
  const sk = (kind) => KIT.skeleton({ k: `#state-${kind}`, t: 'skeleton', p: { kind, lines: 2 } }, cx);
  if (cs.state === 'loading') return html`<div class="cstate">${sk('stat')}${sk('text')}</div>`;
  return html`<div class="cstate"><div class=${`cstate-line ${cs.state}`} role="status">${icon(cs.state === 'error' ? 'ui-alert' : 'info')}<span>${
    cs.text || (cs.state === 'error' ? 'Could not load' : 'Nothing here')}</span></div></div>`;
}

// anchorChild(el, key): the child of a list/transcript element named by a
// tile's key= (a wire key ending in `:key`) or by its wire key.
function anchorChild(el, key) {
  for (const c of el.querySelectorAll('[data-k]')) {
    const k = c.dataset.k;
    if (k === key || k.endsWith(`:${key}`)) return c;
  }
  return null;
}
// scroller(el): the element that scrolls el (itself, for a transcript).
function scroller(el) {
  for (let x = el; x; x = x.parentElement) {
    const o = getComputedStyle(x).overflowY;
    if ((o === 'auto' || o === 'scroll') && x.scrollHeight > x.clientHeight) return x;
  }
  return null;
}

if (!customElements.get('xb-view')) customElements.define('xb-view', XbView);



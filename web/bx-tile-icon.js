/**
 * bx-tile-icon.js (/vendor/bx-tile-icon.js) — a tile's icon wherever the
 * workspace names the tile (D369, docs/tile-icons.md): the square plate xbind
 * serves as PNG (D368, docs/protocol/tiles.md §Tile icons).
 *
 *   <bx-tile-icon tile="apps/calendar" size="16"></bx-tile-icon>
 *   <bx-tile-icon tile="apps/calendar" size="16"><bx-icon name="calendar"></bx-icon></bx-tile-icon>
 *   <bx-tile-icon tile="apps/calendar" size="24" label="Calendar"></bx-tile-icon>   standing alone (a dock)
 *
 *   feedTileIcons(rows | promise) — a page that already reads
 *                     /api/xbin/components hands each listing over (every
 *                     time it reads it again). A page that never does gets one
 *                     read made for it, shared by all its icons, read again on
 *                     a tile's change event (reload, grants, users).
 *   tileIconTag(path) → the row's iconImage, '' for none, undefined before a listing
 *   tileIconSrc(tile, px, tag, ground), tileIconSrcset(…), servedSize(px), ICON_SIZES
 *
 * What it draws, at `size` CSS pixels square (16 when absent):
 *   - the row has iconImage: <img src="/api/xbin/tile-icon?tile=…&size=…&v=<tag>">
 *     with a 1x/2x/3x srcset from the sizes xbind serves (the smallest at least
 *     the drawn size times the density), &ground=night on a dark theme; a grey
 *     square of the same size until the picture has loaded (no spinner, and
 *     nothing moves when it arrives); the plate edge to edge — no border, no
 *     rounding, no tint;
 *   - no listing yet: the grey square;
 *   - the row has no iconImage (an xbind before tile icons, a tile not in the
 *     listing) or the picture fails: its children — today's glyph, or nothing
 *     (then the element takes no room at all: display: contents). Never a
 *     broken image.
 * Decorative beside a name (aria-hidden); with label= it is an image with that
 * name. Dimming is the host's business: opacity on the element dims the whole
 * plate; nothing here recolours it.
 *
 * A page the workspace owns (the shell, a template's page) may run against an
 * older xbind that has no such module: import it dynamically, and keep the
 * glyph as the child — an undefined <bx-tile-icon> shows its children
 * (`bx-tile-icon:not(:defined) { display: contents }` keeps rows as they were).
 */
import { scheme, onAppearance } from '/vendor/bx-theme.js';

export const ICON_SIZES = Object.freeze([16, 24, 32, 48, 64, 96, 128, 180, 256, 512]);

/** servedSize(px) → the smallest size xbind serves that is at least px (512 above it). */
export const servedSize = (px) => ICON_SIZES.find((s) => s >= Math.ceil(Number(px) || 0)) ?? ICON_SIZES[ICON_SIZES.length - 1];

const enc = (s) => encodeURIComponent(String(s)).replace(/%2F/g, '/');

/** tileIconSrc(tile, px, tag, ground, wrap?) → the URL of the picture at one served size. */
export function tileIconSrc(tile, px, tag, ground = 'day', wrap = (u) => u) {
  const g = ground === 'night' ? '&ground=night' : '';
  return wrap(`/api/xbin/tile-icon?tile=${enc(tile)}&size=${servedSize(px)}${g}&v=${enc(tag)}`);
}

/** tileIconSrcset(tile, px, tag, ground, wrap?) → "<url> 1x, <url> 2x, <url> 3x" (one entry per distinct size). */
export function tileIconSrcset(tile, px, tag, ground = 'day', wrap = (u) => u) {
  const out = [], seen = new Set();
  for (const x of [1, 2, 3]) {
    const n = servedSize(px * x);
    if (seen.has(n)) continue;
    seen.add(n);
    out.push(`${tileIconSrc(tile, n, tag, ground, wrap)} ${x}x`);
  }
  return out.join(', ');
}

// ---- the page's tags: one listing, the host's or one read for it ----

const tags = new Map(); // path → iconImage ('' for none)
let known = false;      // a listing has arrived
let owner = '';         // '' | 'host' (a page feeds) | 'self' (this module reads)
let seq = 0;            // the latest listing wins over a slower earlier one
const live = new Set(); // connected elements
const listeners = new Set();

function apply(list) {
  tags.clear();
  for (const r of Array.isArray(list) ? list : []) {
    if (r && typeof r.path === 'string') tags.set(r.path, typeof r.iconImage === 'string' ? r.iconImage : '');
  }
  known = true;
  for (const el of live) el.redraw?.();
  for (const cb of listeners) { try { cb(); } catch { /* a listener's own problem */ } }
}

/** feedTileIcons(rows | Promise<rows>): the host's /components listing (each time it reads it). */
export function feedTileIcons(list) {
  owner = 'host';
  const n = ++seq;
  if (list && typeof list.then === 'function') {
    list.then((l) => { if (n === seq && Array.isArray(l)) apply(l); }, () => {});
    return;
  }
  if (Array.isArray(list)) apply(list);
}

/** tileIconTag(path) → the tile's iconImage, '' when it has none (or isn't listed), undefined before a listing. */
export function tileIconTag(path) {
  if (!known) return undefined;
  let p = String(path ?? '');
  for (;;) { // a sub-path window (apps/x/compose) is its tile's
    if (tags.has(p)) return tags.get(p);
    const i = p.lastIndexOf('/');
    if (i < 1) return '';
    p = p.slice(0, i);
  }
}

/** onTileIcons(cb) → unsubscribe: cb() after every listing applied (tests, hosts that draw from tags). */
export function onTileIcons(cb) { listeners.add(cb); return () => listeners.delete(cb); }

let selfTimer = 0;
async function readSelf() {
  const n = ++seq;
  try {
    const r = await (globalThis.xbin?.fetch ?? fetch)('/api/xbin/components');
    const l = r.ok ? await r.json() : [];
    if (n === seq) apply(l);
  } catch { if (n === seq) apply([]); } // nothing to show: every icon its glyph
}
function selfRead() {
  if (owner || selfTimer) return;
  // a host that feeds in the same task as it draws claims the page first
  selfTimer = setTimeout(() => {
    if (owner) return;
    owner = 'self';
    readSelf();
    let again = 0;
    const follow = (e) => {
      if (owner !== 'self' || !['reload', 'grants', 'users'].includes(e?.type)) return;
      clearTimeout(again);
      again = setTimeout(readSelf, 300); // a save burst is one read
    };
    if (globalThis.xbin?.events?.on) globalThis.xbin.events.on(follow);
    else import('/vendor/events-socket.js').then((m) => m.onEvent(follow)).catch(() => {});
  }, 0);
}

/** __resetTileIcons(): tests only — forget the listing and who feeds it. */
export function __resetTileIcons() { tags.clear(); known = false; owner = ''; seq++; clearTimeout(selfTimer); selfTimer = 0; }

// ---- the theme's ground and the document's credential ----

let ground = '';
function groundNow() {
  if (!ground) {
    ground = scheme() === 'light' ? 'day' : 'night';
    onAppearance(() => {
      const g = scheme() === 'light' ? 'day' : 'night';
      if (g === ground) return;
      ground = g;
      for (const el of live) el.redraw?.();
    });
  }
  return ground;
}
// A sandboxed tile document has no cookie: its picture requests carry the
// frame token as xbin.url() builds it (the injected client).
const wrapper = () => (globalThis.document?.querySelector?.('meta[name="xbin-sandbox"]') && globalThis.xbin?.url
  ? (u) => globalThis.xbin.url(u) : (u) => u);

/** iconView(tile, size, tag, ground, wrap?) → {state, src?, srcset?}: what an element shows. */
export function iconView(tile, size, tag, g = 'day', wrap) {
  if (tag === undefined) return { state: 'wait' };
  if (!tag) return { state: 'none' };
  return { state: 'load', src: tileIconSrc(tile, size, tag, g, wrap), srcset: tileIconSrcset(tile, size, tag, g, wrap) };
}

const CSS = ':host{display:inline-block;flex:none;position:relative;width:var(--bx-tile-icon-size,16px);height:var(--bx-tile-icon-size,16px);'
  + 'vertical-align:-0.2em;line-height:0}'
  + ':host([state="wait"]),:host([state="load"]){background:var(--bx-border,#33353F)}'
  + ':host([state="none"]){display:contents}'
  + 'img{display:block;width:100%;height:100%;border:0;margin:0;padding:0;opacity:0}'
  + ':host([state="ready"]) img{opacity:1}:host([state="wait"]) img,:host([state="none"]) img{display:none}'
  + ':host(:not([state="none"])) slot{display:none}';
let sheet = null;
try { sheet = new CSSStyleSheet(); sheet.replaceSync(CSS); } catch { sheet = null; }

if (typeof customElements !== 'undefined' && typeof HTMLElement !== 'undefined' && !customElements.get('bx-tile-icon')) {
  customElements.define('bx-tile-icon', class extends HTMLElement {
    static observedAttributes = ['tile', 'size', 'label'];
    #img = null;
    #key = '';
    connectedCallback() { live.add(this); if (!known) selfRead(); this.redraw(); }
    disconnectedCallback() { live.delete(this); }
    attributeChangedCallback() { if (this.isConnected) this.redraw(); }
    /** the tile's tag as this element draws it ('' none, undefined waiting) — for tests and the harness */
    get tag() { return tileIconTag(this.getAttribute('tile') || ''); }
    redraw() {
      if (!this.#img) {
        const root = this.shadowRoot || this.attachShadow({ mode: 'open' });
        if (sheet) root.adoptedStyleSheets = [sheet];
        root.innerHTML = `${sheet ? '' : `<style>${CSS}</style>`}<img part="img" alt="" decoding="async" draggable="false"><slot></slot>`;
        this.#img = root.querySelector('img');
        this.#img.addEventListener('load', () => { if (this.getAttribute('state') === 'load') this.setAttribute('state', 'ready'); });
        this.#img.addEventListener('error', () => { this.#key = ''; this.setAttribute('state', 'none'); });
      }
      const size = Math.max(8, Math.min(512, Number(this.getAttribute('size')) || 16));
      this.style.setProperty('--bx-tile-icon-size', `${size}px`);
      const label = this.getAttribute('label') || '';
      if (label) { this.setAttribute('role', 'img'); this.setAttribute('aria-label', label); this.removeAttribute('aria-hidden'); }
      else { this.setAttribute('aria-hidden', 'true'); this.removeAttribute('role'); this.removeAttribute('aria-label'); }
      const tile = this.getAttribute('tile') || '';
      const v = iconView(tile, size, tileIconTag(tile), groundNow(), wrapper());
      if (v.state !== 'load') { this.#key = ''; this.setAttribute('state', v.state); return; }
      if (v.src === this.#key) return; // the same picture: stays as it is (ready, or still loading)
      const had = this.getAttribute('state') === 'ready';
      this.#key = v.src;
      // a new tag keeps the old picture until the new one is there
      if (!had) this.setAttribute('state', 'load');
      this.#img.srcset = v.srcset;
      this.#img.src = v.src;
      if (this.#img.complete && this.#img.naturalWidth) this.setAttribute('state', 'ready');
    }
  });
}

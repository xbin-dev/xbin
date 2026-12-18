// hack/bx-tile-icon.test.mjs — <bx-tile-icon> (web/bx-tile-icon.js, D369): the
// picture's URL and srcset from the sizes xbind serves, the theme's ground,
// the listing it learns tags from (a host's, or one it reads itself), what it
// shows against an xbind without icons (its glyph, or nothing), and a tag that
// changes. The element runs on the smallest fake DOM it touches. Run by
// `make js-test`.
import { test, mock } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';

installHooks(); // /vendor/bx-theme.js as xbind serves it (web/)

// ---- the fake DOM: a window with the theme's event, a document, elements ----
let schemeNow = 'dark';
const win = new EventTarget();
win.matchMedia = () => null;
globalThis.window = win;
const metas = new Map();
globalThis.document = {
  documentElement: {},
  querySelector: (sel) => (sel === 'meta[name="xbin-sandbox"]' ? metas.get('xbin-sandbox') ?? null : null),
};
globalThis.getComputedStyle = () => ({ getPropertyValue: (n) => (n === '--bx-scheme' ? schemeNow : ''), colorScheme: '' });

class FakeImg extends EventTarget {
  constructor() { super(); this.src = ''; this.srcset = ''; this.complete = false; this.naturalWidth = 0; }
  addEventListener(t, f) { super.addEventListener(t, f); }
  loaded() { this.complete = true; this.naturalWidth = 16; this.dispatchEvent(new Event('load')); }
  failed() { this.dispatchEvent(new Event('error')); }
}
class FakeEl {
  constructor() { this.attrs = new Map(); this.isConnected = false; this.shadowRoot = null; this.style = { props: {}, setProperty(k, v) { this.props[k] = v; } }; }
  getAttribute(n) { return this.attrs.has(n) ? this.attrs.get(n) : null; }
  setAttribute(n, v) { const old = this.getAttribute(n); this.attrs.set(n, String(v)); if (this.isConnected && this.constructor.observedAttributes?.includes(n)) this.attributeChangedCallback(n, old, String(v)); }
  removeAttribute(n) { this.attrs.delete(n); }
  attachShadow() {
    const img = new FakeImg();
    this.shadowRoot = { adoptedStyleSheets: [], html: '', set innerHTML(v) { this.html = v; }, querySelector: () => img };
    this.img = img;
    return this.shadowRoot;
  }
  connect() { this.isConnected = true; this.connectedCallback(); return this; }
}
let Klass = null;
globalThis.HTMLElement = FakeEl;
globalThis.customElements = { get: () => undefined, define: (n, c) => { if (n === 'bx-tile-icon') Klass = c; } };

const M = await import('../web/bx-tile-icon.js');
const make = (attrs) => { const el = new Klass(); for (const [k, v] of Object.entries(attrs)) el.attrs.set(k, String(v)); return el; };
const flush = () => new Promise((r) => setTimeout(r, 5));

test('the served size is the smallest at least the drawn size', () => {
  assert.equal(M.servedSize(16), 16);
  assert.equal(M.servedSize(17), 24);
  assert.equal(M.servedSize(20), 24);
  assert.equal(M.servedSize(60), 64);
  assert.equal(M.servedSize(170), 180);
  assert.equal(M.servedSize(9999), 512);
  assert.deepEqual([...M.ICON_SIZES], [16, 24, 32, 48, 64, 96, 128, 180, 256, 512]);
});

test('the srcset is 1x, 2x and 3x of the drawn size, rounded up to served sizes, the tag in every URL', () => {
  assert.equal(M.tileIconSrc('apps/cal', 16, 'abc'), '/api/xbin/tile-icon?tile=apps/cal&size=16&v=abc');
  assert.equal(M.tileIconSrcset('apps/cal', 16, 'abc'),
    '/api/xbin/tile-icon?tile=apps/cal&size=16&v=abc 1x, /api/xbin/tile-icon?tile=apps/cal&size=32&v=abc 2x, /api/xbin/tile-icon?tile=apps/cal&size=48&v=abc 3x');
  assert.match(M.tileIconSrcset('apps/cal', 20, 't'), /size=24&v=t 1x, .*size=48&v=t 2x, .*size=64&v=t 3x$/);
  assert.match(M.tileIconSrcset('apps/cal', 24, 't'), /size=24&v=t 1x, .*size=48&v=t 2x, .*size=96&v=t 3x$/);
  assert.equal(M.tileIconSrcset('apps/cal', 512, 't'), '/api/xbin/tile-icon?tile=apps/cal&size=512&v=t 1x', 'one entry per distinct size');
  assert.equal(M.tileIconSrc('apps/a b&c', 16, 'x/y'), '/api/xbin/tile-icon?tile=apps/a%20b%26c&size=16&v=x/y', 'a path is a query value');
});

test('the ground: night on a dark theme, absent (day) on a light one', () => {
  assert.match(M.tileIconSrc('apps/x', 16, 't', 'night'), /&size=16&ground=night&v=t$/);
  assert.doesNotMatch(M.tileIconSrc('apps/x', 16, 't', 'day'), /ground/);
  assert.deepEqual(M.iconView('apps/x', 16, undefined), { state: 'wait' });
  assert.deepEqual(M.iconView('apps/x', 16, ''), { state: 'none' });
  assert.equal(M.iconView('apps/x', 16, 't', 'night').state, 'load');
});

test('a host feeds the listing: tags by path, sub-path windows are their tile\'s, the latest listing wins', async () => {
  M.__resetTileIcons();
  assert.equal(M.tileIconTag('apps/x'), undefined, 'nothing known before a listing');
  M.feedTileIcons([{ path: 'apps/x', iconImage: 't1' }, { path: 'apps/y' }]);
  assert.equal(M.tileIconTag('apps/x'), 't1');
  assert.equal(M.tileIconTag('apps/x/compose'), 't1');
  assert.equal(M.tileIconTag('apps/y'), '', 'a row without iconImage: none');
  assert.equal(M.tileIconTag('apps/gone'), '', 'a tile not listed: none');
  let slow; const first = new Promise((r) => { slow = r; });
  M.feedTileIcons(first);
  M.feedTileIcons(Promise.resolve([{ path: 'apps/x', iconImage: 't3' }]));
  await flush();
  slow([{ path: 'apps/x', iconImage: 't2' }]);
  await flush();
  assert.equal(M.tileIconTag('apps/x'), 't3', 'an earlier read that answers late does not win');
});

test('the element: grey square while waiting and loading, the picture once loaded, srcset with the ground', async () => {
  M.__resetTileIcons();
  M.feedTileIcons(new Promise(() => {})); // a host claims the page; its listing hasn't come
  schemeNow = 'dark';
  const el = make({ tile: 'apps/cal', size: '20' }).connect();
  assert.equal(el.getAttribute('state'), 'wait');
  assert.equal(el.style.props['--bx-tile-icon-size'], '20px');
  assert.equal(el.getAttribute('aria-hidden'), 'true', 'beside a name it is decorative');
  M.feedTileIcons([{ path: 'apps/cal', iconImage: 'tagA', iconOwn: true }]);
  assert.equal(el.getAttribute('state'), 'load', 'the grey square stays until the picture is there');
  assert.equal(el.img.src, '/api/xbin/tile-icon?tile=apps/cal&size=24&ground=night&v=tagA');
  assert.match(el.img.srcset, /size=24&ground=night&v=tagA 1x, .*size=48&ground=night&v=tagA 2x, .*size=64&ground=night&v=tagA 3x/);
  el.img.loaded();
  assert.equal(el.getAttribute('state'), 'ready');
  schemeNow = 'light';
  win.dispatchEvent(new Event('xbin-appearance'));
  assert.equal(el.img.src, '/api/xbin/tile-icon?tile=apps/cal&size=24&v=tagA', 'the light theme asks for the day ground');
  assert.equal(el.getAttribute('state'), 'ready', 'the old picture stays until the new one is there');
  const named = make({ tile: 'apps/cal', label: 'Calendar' }).connect();
  assert.equal(named.getAttribute('role'), 'img');
  assert.equal(named.getAttribute('aria-label'), 'Calendar');
});

test('a tag change (the icon file or the title changed) asks for the new picture', () => {
  M.__resetTileIcons();
  M.feedTileIcons([{ path: 'apps/cal', iconImage: 'one' }]);
  const el = make({ tile: 'apps/cal', size: '16' }).connect();
  el.img.loaded();
  let heard = 0;
  const off = M.onTileIcons(() => heard++);
  M.feedTileIcons([{ path: 'apps/cal', iconImage: 'two' }]);
  off();
  assert.equal(heard, 1);
  assert.match(el.img.src, /&v=two$/);
  M.feedTileIcons([{ path: 'apps/cal', iconImage: 'two' }]);
  assert.match(el.img.src, /&v=two$/, 'the same tag: nothing asked again');
});

test('against an xbind without icons (no iconImage on any row) the element shows its children, never an image', () => {
  M.__resetTileIcons();
  M.feedTileIcons([{ path: 'apps/cal', icon: 'calendar', title: 'Calendar' }]);
  const el = make({ tile: 'apps/cal', size: '16' }).connect();
  assert.equal(el.getAttribute('state'), 'none', 'display: contents — the glyph child, or no box at all');
  assert.equal(el.img.src, '', 'no picture asked for');
  M.feedTileIcons([{ path: 'apps/cal', iconImage: 'later' }]);
  assert.equal(el.getAttribute('state'), 'load');
  el.img.failed();
  assert.equal(el.getAttribute('state'), 'none', 'a picture that fails falls back to the glyph: never a broken image');
});

test('a page nobody feeds reads /components once for all its icons; a sandboxed page sends its frame token', async () => {
  M.__resetTileIcons();
  let reads = 0;
  globalThis.fetch = async (u) => { reads++; assert.equal(u, '/api/xbin/components'); return { ok: true, json: async () => [{ path: 'apps/cal', iconImage: 'z' }] }; };
  const handlers = [];
  globalThis.xbin = { events: { on: (cb) => handlers.push(cb) }, url: (p) => `https://ws.example${p}&frame=TOKEN` };
  metas.set('xbin-sandbox', { content: 'allow-scripts' });
  mock.timers.enable({ apis: ['setTimeout'] });
  const settle = () => new Promise((r) => setImmediate(r));
  try {
    const a = make({ tile: 'apps/cal' }).connect();
    make({ tile: 'apps/cal' }).connect();
    assert.equal(a.getAttribute('state'), 'wait');
    assert.equal(reads, 0, 'a host drawing in the same task may still claim the page');
    mock.timers.tick(0);
    await settle();
    assert.equal(reads, 1, 'one read for the page');
    assert.equal(a.img.src, 'https://ws.example/api/xbin/tile-icon?tile=apps/cal&size=16&v=z&frame=TOKEN');
    handlers[0]({ type: 'reload', component: 'apps/cal' });
    handlers[0]({ type: 'reload', component: 'apps/cal' });
    handlers[0]({ type: 'status', component: 'apps/cal' });
    mock.timers.tick(300);
    await settle();
    assert.equal(reads, 2, 'a tile\'s change event reads it again, a burst once');
  } finally {
    mock.timers.reset();
    metas.delete('xbin-sandbox');
    delete globalThis.xbin;
  }
});

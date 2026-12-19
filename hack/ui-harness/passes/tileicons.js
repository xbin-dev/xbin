// hack/ui-harness/passes/tileicons.js — covers D369's surfaces: a tile is
// named with its icon (<bx-tile-icon>, web/bx-tile-icon.js). In the
// harness's own workspace three builtin tiles get an icon.svg from the
// owner's set (apps/webhooks, apps/sandbox-terminal, apps/llm-gw), one an
// icon.png (apps/bridge: xbind's own drawing of an SVG, written back as the
// file), one a broken SVG (apps/ic-broken) and one nothing (apps/ic-none).
// Wide (1400×900) and at 430 px (3× density), in the run's theme:
//   1. while the pictures are held back every icon is a grey square of its
//      size; once they arrive nothing around it moved (the name beside it,
//      the icon's own box);
//   2. on every surface — the sidebar's rows, a window's head in Canvas,
//      Fixed, Document and Tiled, Open tile ▸'s rows, the admin console's
//      components table, the phone's drawer and Tiled switcher — each
//      picture is its tile's: the URL names the tile and the row's
//      iconImage, ground=night on the dark theme, and its natural size is
//      the served size for the drawn size × the density (16 → 16 at 1×,
//      48 at 3×);
//   3. the broken and the missing icons show what the contract says (the
//      fallback plate: a row with iconImage and no iconOwn); until xbind's
//      fallback lands (the icons-system stream) the pass stands it in —
//      rows without iconImage get a tag, /tile-icon a grey plate — and says
//      so in a STANDIN line;
//   4. no row grew: every row holding an icon has the height it has with
//      the icons taken out (display: none);
//   5. on rows with no iconImage (an xbind before tile icons) every icon
//      shows its child — the sidebar its glyph, 16 px — and no picture is
//      asked for.
// Shots: tileicons-wide-<theme>, tileicons-open-<theme>, tileicons-tiled-
// <theme>, tileicons-admin-<theme>, tileicons-phone-<theme>. The files and
// the screen are put back at the end.
const path = require('path');
const zlib = require('zlib');
const { URL, fs, login, closeCtx, unroutedAll, openShell, usePersonalScreen, settle, sh, shot, checker, waitFor, sleep, THEME, gotoTab } = require('../lib');

const WS = process.env.WS || '';
const SVG = {
  'apps/webhooks': '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#00C2F2"/><circle cx="12" cy="8" r="4" fill="#0B0C12"/><circle cx="12" cy="8" r="2" fill="#00C2F2"/><path d="M10 12H14V18H10ZM10 18L14 18L14 22L16 24L18 24L20 22L20 18L18 16L22 12L24 12L26 14L26 24L22 28L14 28L10 24Z" fill="#0B0C12"/></svg>',
  'apps/sandbox-terminal': '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#00A86B"/><path d="M4 4L10 4L22 16L10 28L4 28L16 16ZM20 24H28V28H20Z" fill="#0B0C12"/></svg>',
  'apps/llm-gw': '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#DB0072"/><path d="M10 4H14V10H10ZM18 4H22V10H18ZM6 10H26V18H6ZM10 18H22V22H10ZM14 22H18V28H14Z" fill="#FFFFFF"/></svg>',
};
// drawn by xbind and written back as apps/bridge's icon.png (the bridge's own plate)
const BRIDGE_SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#00C2F2"/><path d="M4 8H28V28H22V20L20 16H12L10 20V28H4Z" fill="#0B0C12"/></svg>';
const PNG_TILE = 'apps/bridge', BROKEN = 'apps/ic-broken', NONE = 'apps/ic-none';
const OWN = [...Object.keys(SVG), PNG_TILE];
const ALL = [...OWN, BROKEN, NONE];
const SIZES = [16, 24, 32, 48, 64, 96, 128, 180, 256, 512];
const served = (px) => SIZES.find((s) => s >= Math.ceil(px)) ?? 512;

// a solid plate as PNG (the stand-in for xbind's fallback): RGB, one colour
const crcT = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; return c >>> 0; });
const crc = (b) => { let c = 0xffffffff; for (const x of b) c = crcT[(c ^ x) & 0xff] ^ (c >>> 8); return (c ^ 0xffffffff) >>> 0; };
const chunk = (type, data) => { const t = Buffer.from(type), len = Buffer.alloc(4), cr = Buffer.alloc(4); len.writeUInt32BE(data.length); cr.writeUInt32BE(crc(Buffer.concat([t, data]))); return Buffer.concat([len, t, data, cr]); };
function plate(n, rgb = [0x66, 0x6a, 0x7e]) {
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(n, 0); ihdr.writeUInt32BE(n, 4); ihdr[8] = 8; ihdr[9] = 2;
  const row = Buffer.concat([Buffer.from([0]), Buffer.from(Array.from({ length: n }, () => rgb).flat())]);
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk('IHDR', ihdr), chunk('IDAT', zlib.deflateSync(Buffer.concat(Array(n).fill(row)))), chunk('IEND', Buffer.alloc(0))]);
}

async function until(fn, label, timeout = 20000) {
  const deadline = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > deadline) throw new Error(`timed out: ${label}`);
    await sleep(150);
  }
}

// Every <bx-tile-icon> in the page, through every shadow root and the
// admin tile's frame: where it is (the surface), its state, its box, its
// picture, the box of the name beside it and the height of its row.
const SCAN = () => {
  const out = [];
  const surfaceOf = (el) => {
    for (const [sel, name] of [['.item', 'sidebar'], ['.card .head', 'head'], ['.tswitch', 'switch'], ['.it', 'menu'], ['.shead', 'sheet'],
      ['.titlebar', 'titlebar'], ['.spawn', 'spawn'], ['tr', 'table'], ['.dhead', 'deploy']]) {
      const r = el.closest(sel);
      if (r) return { name, row: r };
    }
    return { name: 'other', row: el.parentElement };
  };
  const box = (e) => { const r = e?.getBoundingClientRect(); return r ? { x: Math.round(r.x * 10) / 10, y: Math.round(r.y * 10) / 10, w: Math.round(r.width * 10) / 10, h: Math.round(r.height * 10) / 10 } : null; };
  const walk = (root) => {
    for (const el of root.querySelectorAll('*')) {
      if (el.localName === 'bx-tile-icon') {
        const img = el.shadowRoot?.querySelector('img'), s = surfaceOf(el);
        const name = el.nextElementSibling ?? el.parentElement?.nextElementSibling ?? null;
        out.push({ tile: el.getAttribute('tile'), size: Number(el.getAttribute('size') || 16), state: el.getAttribute('state') || '', surface: s.name,
          box: box(el), name: box(name), row: box(s.row), bg: getComputedStyle(el).backgroundColor, visible: !!el.offsetParent || getComputedStyle(el).display === 'contents',
          src: img?.currentSrc || '', natural: img?.naturalWidth || 0, opacity: getComputedStyle(el).opacity });
      }
      if (el.shadowRoot) walk(el.shadowRoot);
    }
  };
  walk(document);
  return out;
};
const scan = async (page) => {
  const all = [];
  for (const f of page.frames()) { try { all.push(...await f.evaluate(SCAN)); } catch { /* a frame that went away */ } }
  return all;
};
// KEPT(): every row that holds an icon (its surface's row element) and its
// height, with the icons and then with them taken out (display: none, in
// the document and every shadow root; display: none keeps the element, so
// the same walk finds the same rows), and put back — in one task, so
// nothing the page does meanwhile moves a row. (Measured in three calls, a
// row of the admin console's table that the page redrew between them — a
// backend building, on a loaded machine — "grew" 36→54 with no icon in it.)
const KEPT = () => {
  const surf = ['.item', '.card .head', '.tswitch button', '.it', 'tr', '.dhead'];
  const roots = [];
  const walk = (root) => { roots.push(root); for (const el of root.querySelectorAll('*')) if (el.shadowRoot) walk(el.shadowRoot); };
  walk(document);
  const rows = () => {
    const out = [];
    for (const root of roots) {
      for (const el of root.querySelectorAll('bx-tile-icon')) {
        for (const sel of surf) { const r = el.closest(sel); if (r) { out.push({ key: `${sel} ${el.getAttribute('tile')}`, h: Math.round(r.getBoundingClientRect().height * 10) / 10 }); break; } }
      }
    }
    return out;
  };
  const styles = roots.map((r) => { const n = document.createElement('style'); n.textContent = 'bx-tile-icon{display:none!important}'; return [r === document ? document.head : r, n]; });
  const a = rows();
  if (!a.length) return { a, b: [] };
  for (const [r, n] of styles) r.appendChild(n);
  const b = rows();
  for (const [, n] of styles) n.remove();
  return { a, b };
};
// heights with the icons, then without: no row grew
async function rowsKept(page, check, where) {
  let n = 0;
  const grew = [];
  for (const f of page.frames()) {
    let m;
    try { m = await f.evaluate(KEPT); } catch { continue; }
    m.a.forEach((r, i) => { n++; if (m.b[i] && Math.abs(r.h - m.b[i].h) > 0.5) grew.push(`${r.key} ${m.b[i].h}→${r.h}`); });
  }
  check(n > 0 && !grew.length, `${where}: no row holding an icon grew (${n} rows${grew.length ? `; grew: ${grew.slice(0, 4).join(', ')}` : ''})`);
}

async function tileIcons(browser) {
  const { check, skip, done } = checker(`tile-icons-${THEME}`);
  check(!!WS, 'WS is set (run.sh exports it)');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 900 } });
  const api = (method, p, data) => A.ctx.request.fetch(`${URL}/api/xbin${p}`, { method, headers: { 'Content-Type': 'application/json' }, ...(data === undefined ? {} : { data: JSON.stringify(data) }) });
  const rows = async () => (await (await api('GET', '/components')).json()).filter((c) => ALL.includes(c.path));
  const original = await (await api('GET', '/prefs/layout')).json().catch(() => null);
  const written = []; // [file, what it held before (null: nothing)] — a builtin tile's own icon.svg the pass draws over comes back
  const put = (tile, name, data) => {
    const f = path.join(WS, tile, name);
    fs.mkdirSync(path.dirname(f), { recursive: true });
    if (!written.some(([w]) => w === f)) written.push([f, fs.existsSync(f) ? fs.readFileSync(f) : null]);
    fs.writeFileSync(f, data);
  };
  // the pictures' gate (below): opened again in the end, whatever happened
  let open = () => {}, gate = new Promise((r) => { open = r; });
  try {
    // ---- the workspace: the icon files ----
    // Each own icon is waited for as the pass's file: its tag changed from the one listed before the write, and its own
    // (iconOwn, on an xbind that says it). The builtin tiles ship icons of their own now: "tagged" alone was met by
    // those before xbind saw the pass's files — on a loaded machine its tags then changed under the pass, and every
    // surface drew "wrong" pictures (13 of 20 beside a whole run). The same for the PNG: its own, not the fallback
    // xbind lists between the SVG gone and the PNG seen.
    const before = new Map((await rows()).map((c) => [c.path, c.iconImage || '']));
    const says = (await rows()).some((c) => 'iconOwn' in c);
    const mine = (c, not) => !!c?.iconImage && c.iconImage !== not && (c.iconOwn === true || !says);
    for (const [t, svg] of Object.entries(SVG)) put(t, 'icon.svg', svg);
    put(PNG_TILE, 'icon.svg', BRIDGE_SVG);
    for (const t of [BROKEN, NONE]) {
      put(t, 'index.html', `<!doctype html><title>${t}</title><h1>${t}</h1>\n`);
      put(t, 'xbin.json', JSON.stringify({ title: t === BROKEN ? 'Broken icon' : 'No icon' }) + '\n');
    }
    put(BROKEN, 'icon.svg', '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" fill="#00C2F2"><script>alert(1)</script></svg');
    const bridgeTag = await until(async () => { const c = (await rows()).find((x) => x.path === PNG_TILE); return mine(c, before.get(PNG_TILE)) && c.iconImage; }, 'apps/bridge has its SVG drawn');
    const png = await (await A.ctx.request.fetch(`${URL}/api/xbin/tile-icon?tile=${PNG_TILE}&size=512&v=${bridgeTag}`)).body();
    check(png.length > 100 && png.slice(1, 4).toString() === 'PNG', `xbind drew ${PNG_TILE}'s SVG at 512 (${png.length} bytes)`);
    fs.rmSync(path.join(WS, PNG_TILE, 'icon.svg'));
    put(PNG_TILE, 'icon.png', png);
    await until(async () => {
      const r = await rows(), of = (t) => r.find((c) => c.path === t);
      return r.length === ALL.length && Object.keys(SVG).every((t) => mine(of(t), before.get(t))) && mine(of(PNG_TILE), bridgeTag);
    }, 'every own icon tagged as the pass\'s file (the PNG its own tag)');
    const real = await rows();
    const fallback = real.filter((c) => [BROKEN, NONE].includes(c.path) && c.iconImage);
    const stand = fallback.length < 2;
    if (stand) skip(`STANDIN: this xbind lists ${[BROKEN, NONE].filter((t) => !fallback.find((c) => c.path === t)).join(', ')} without iconImage (no fallback yet, icons-system stream): the pass stands the fallback in`);
    else check(fallback.every((c) => !c.iconOwn), 'the broken and the missing icon are the fallback (iconImage, no iconOwn)');
    if (real.some((c) => c.iconOwn)) check(OWN.every((t) => real.find((c) => c.path === t)?.iconOwn), 'the own icons say iconOwn');
    const tagOf = new Map(real.map((c) => [c.path, c.iconImage || `standin-${c.path.replace(/\W/g, '')}`]));

    // ---- a page whose pictures wait on a gate, with the fallback stood in where xbind has none ----
    // (the shell asks /components again whenever the workspace changes — the files this pass writes and takes away —
    // so a listing may be out through this handler when a page closes: each closes unrouted first, lib unroutedAll)
    const wire = async (page) => {
      await page.route('**/api/xbin/components', async (route) => {
        const res = await route.fetch();
        const list = await res.json().catch(() => null);
        if (!Array.isArray(list)) return route.fulfill({ response: res });
        for (const c of list) if (!c.iconImage && stand) c.iconImage = `standin-${c.path.replace(/\W/g, '')}`;
        return route.fulfill({ response: res, json: list });
      });
      await page.route('**/api/xbin/tile-icon?**', async (route) => {
        await gate;
        const u = new globalThis.URL(route.request().url()), tag = u.searchParams.get('v') || '';
        if (tag.startsWith('standin-')) return route.fulfill({ status: 200, contentType: 'image/png', body: plate(Number(u.searchParams.get('size'))) });
        return route.continue();
      });
    };
    const page = A.page;
    await wire(page);
    await openShell(page);
    await usePersonalScreen(page);
    for (const t of ALL) await sh(page, (s, t) => s.openTile(t), t);
    await waitFor(page, (s, all) => all.every((p) => s.isOpen(p)), ALL, { label: 'the six tiles open' });
    await until(async () => (await scan(page)).filter((i) => i.surface === 'head').length >= ALL.length, 'every head has its icon');

    // 1. grey while held, nothing moves when the pictures arrive
    const held = (await scan(page)).filter((i) => ['sidebar', 'head'].includes(i.surface) && ALL.includes(i.tile) && i.visible);
    check(held.length >= ALL.length && held.every((i) => i.state === 'load' || i.state === 'wait'), `held back: every icon waits as a grey square (${held.map((i) => i.state).join(' ')})`);
    check(held.every((i) => i.bg !== 'rgba(0, 0, 0, 0)' && Math.abs(i.box.w - i.size) < 0.6 && Math.abs(i.box.h - i.size) < 0.6), 'the grey square has the drawn size and a colour (the theme\'s border grey)');
    await shot(page, `tileicons-grey-${THEME}`);
    open();
    await until(async () => (await scan(page)).filter((i) => ALL.includes(i.tile) && ['sidebar', 'head'].includes(i.surface)).every((i) => i.state === 'ready'), 'every picture loaded');
    const after = await scan(page);
    // the icon's box, and where the name beside it starts (its width may change with a badge that comes meanwhile: a backend building)
    const at = (b) => (b ? `${b.x},${b.y}` : '');
    const moved = held.filter((h) => { const a = after.find((x) => x.tile === h.tile && x.surface === h.surface); return !a || JSON.stringify(a.box) !== JSON.stringify(h.box) || at(a.name) !== at(h.name); });
    check(!moved.length, `nothing moved when the pictures arrived (${moved.map((m) => `${m.surface}:${m.tile}`).join(', ') || 'all in place'})`);
    check(after.filter((i) => i.state === 'ready').every((i) => i.bg === 'rgba(0, 0, 0, 0)'), 'a loaded icon has no grey behind it');

    // 2. each picture is its tile's, on every surface
    const own = (list, where, dpr = 1) => {
      const mine = list.filter((i) => ALL.includes(i.tile) && i.state === 'ready');
      const bad = mine.filter((i) => {
        const tag = tagOf.get(i.tile);
        // the candidate for this density (its URL's size), whose density-corrected natural width is the drawn size's served one over the density
        return !i.src.includes(`tile=${i.tile}&`) || !i.src.includes(`&v=${encodeURIComponent(tag)}`) || !i.src.includes(`&size=${served(i.size * dpr)}&`)
          || Math.abs(i.natural - served(i.size * dpr) / dpr) >= 1
          || (THEME === 'dark') !== i.src.includes('&ground=night') || Math.abs(i.box.w - i.size) > 0.6;
      });
      check(mine.length > 0 && !bad.length, `${where}: every icon is its tile's picture at ${dpr}× — URL, tag, ground, the density's size (${mine.length} icons${bad.length ? `; wrong: ${bad.slice(0, 3).map((b) => `${b.tile} ${b.natural} ${b.src.slice(-60)}`).join(' | ')}` : ''})`);
      return mine;
    };
    const wide = own(after.filter((i) => i.surface === 'sidebar'), 'the sidebar');
    check(ALL.every((t) => wide.some((i) => i.tile === t)), 'the sidebar draws all six, the broken and the missing as the fallback');
    own(after.filter((i) => i.surface === 'head'), 'Canvas: the windows\' heads');
    await rowsKept(page, check, 'Canvas and the sidebar');
    await shot(page, `tileicons-wide-${THEME}`);

    for (const mode of ['fixed', 'doc', 'tiled']) {
      await sh(page, (s, m) => s.setScreenMode(null, m), mode);
      await settle(page);
      await until(async () => (await scan(page)).filter((i) => i.surface === 'head' && ALL.includes(i.tile) && i.state === 'ready').length >= (mode === 'doc' ? 1 : ALL.length), `${mode}: the heads drawn`);
      own((await scan(page)).filter((i) => i.surface === 'head'), `${mode}: the windows' heads`);
      await rowsKept(page, check, mode);
      if (mode === 'tiled') await shot(page, `tileicons-tiled-${THEME}`);
    }
    await sh(page, (s) => s.setScreenMode(null, 'canvas'));
    await settle(page);

    // Open tile ▸: the find box filters to the tiles; every row wears its icon
    for (const t of ALL) await sh(page, (s, t) => s.closeTile(t), t);
    await settle(page);
    await sh(page, (s) => s.openCanvasMenu({ x: 700, y: 400 }));
    await waitFor(page, (s) => s.menuOpen, null, { label: 'the canvas menu' });
    const menu = page.locator('bx-menu');
    await menu.locator('.it', { hasText: 'Open tile' }).first().click();
    await menu.locator('input').last().fill('apps/');
    await settle(page);
    await until(async () => (await scan(page)).filter((i) => i.surface === 'menu' && ALL.includes(i.tile) && i.state === 'ready').length === ALL.length, 'Open tile: six rows with their icons');
    own((await scan(page)).filter((i) => i.surface === 'menu'), 'Open tile ▸');
    await rowsKept(page, check, 'Open tile ▸');
    await shot(page, `tileicons-open-${THEME}`);
    await sh(page, (s) => s.closeMenu());

    // the admin console's components table (a page of its own: it reads /components for its icons)
    const adm = await A.ctx.newPage();
    gate = Promise.resolve();
    await wire(adm);
    await gotoTab(adm, 'runtime', 'components');
    await until(async () => (await scan(adm)).filter((i) => i.surface === 'table' && ALL.includes(i.tile) && i.state === 'ready').length >= ALL.length, 'admin: the components table\'s icons');
    own((await scan(adm)).filter((i) => i.surface === 'table'), 'the admin console\'s components');
    await rowsKept(adm, check, 'the admin console\'s components');
    await shot(adm, `tileicons-admin-${THEME}`);
    await unroutedAll(adm);
    await adm.close();

    // ---- an xbind whose rows carry no iconImage (any before tile icons): the glyphs as before, no picture asked ----
    const old = await A.ctx.newPage();
    let asked = 0;
    await old.route('**/api/xbin/components', async (route) => {
      const res = await route.fetch();
      const list = await res.json().catch(() => null);
      if (Array.isArray(list)) for (const c of list) { delete c.iconImage; delete c.iconOwn; }
      return route.fulfill({ response: res, json: list });
    });
    await old.route('**/api/xbin/tile-icon?**', (route) => { asked++; return route.abort(); });
    await openShell(old);
    await usePersonalScreen(old);
    await until(async () => (await scan(old)).filter((i) => i.surface === 'sidebar').length >= ALL.length, 'older xbind: the sidebar drawn');
    const was = (await scan(old)).filter((i) => ['sidebar', 'head'].includes(i.surface));
    check(was.length > 0 && was.every((i) => i.state === 'none') && asked === 0, `an xbind without iconImage: every icon shows its children, no picture asked (${was.length} icons, ${asked} asked)`);
    const glyphs = await old.evaluate(() => {
      const side = document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-side')?.shadowRoot;
      return [...(side?.querySelectorAll('.item[data-path] .tic') ?? [])].map((t) => { const g = t.querySelector('bx-tile-icon > bx-icon'); return !!g && g.getBoundingClientRect().width === 16; });
    });
    check(glyphs.length > 0 && glyphs.every(Boolean), `…the sidebar's rows show their glyph, 16 px, as before (${glyphs.filter(Boolean).length} of ${glyphs.length})`);
    await rowsKept(old, check, 'an xbind without iconImage');
    await unroutedAll(old);
    await old.close();

    // ---- 430 px at 3×: the drawer's rows and the Tiled switcher ----
    const P = await browser.newContext({ viewport: { width: 430, height: 860 }, deviceScaleFactor: 3, storageState: await A.ctx.storageState() });
    const ph = await P.newPage();
    await wire(ph);
    await openShell(ph);
    await usePersonalScreen(ph);
    for (const t of [...OWN, NONE]) await sh(ph, (s, t) => s.openTile(t), t);
    await sh(ph, (s) => s.setScreenMode(null, 'tiled'));
    await sh(ph, (s) => s.setDrawer(true));
    await settle(ph);
    await until(async () => (await scan(ph)).filter((i) => i.surface === 'sidebar' && ALL.includes(i.tile) && i.state === 'ready').length >= ALL.length, 'phone: the drawer\'s icons');
    own((await scan(ph)).filter((i) => i.surface === 'sidebar'), 'the phone\'s drawer', 3);
    await rowsKept(ph, check, 'the phone\'s drawer');
    await shot(ph, `tileicons-phone-${THEME}`);
    await sh(ph, (s) => s.setDrawer(false));
    await settle(ph);
    await until(async () => (await scan(ph)).filter((i) => i.surface === 'switch' && i.state === 'ready').length >= 5, 'phone: the switcher\'s icons');
    own((await scan(ph)).filter((i) => i.surface === 'switch'), 'the Tiled switcher', 3);
    const noSide = await ph.evaluate(() => document.documentElement.scrollWidth <= innerWidth);
    check(noSide, 'no sideways scroll at 430 px');
    await shot(ph, `tileicons-phonetiled-${THEME}`);
    await closeCtx(P, ph);
  } finally {
    open();
    for (const [f, was] of written.reverse()) { try { if (was) fs.writeFileSync(f, was); else fs.rmSync(f); } catch { /* gone */ } }
    for (const t of [BROKEN, NONE]) { try { fs.rmSync(path.join(WS, t), { recursive: true }); } catch { /* gone */ } }
    if (original) await api('PUT', '/prefs/layout', original);
    await closeCtx(A.ctx, A.page);
  }
  done();
}

module.exports = { tileIcons };

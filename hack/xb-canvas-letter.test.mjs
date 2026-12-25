// A letter in a `canvas` (rev 3, D419) in headless Chromium, drawn by the
// reference renderer:
//   - `fit`: the island is as tall as its page, a wide page scaled down to it
//     (a third at most), and no page makes the height run away or swing
//     (100vh, a media query on the height, an animation) — xb/fit-page.js,
//     the very function the app runs in its island;
//   - `images="web"`: pictures from https and nothing else, without a referrer
//     or a cookie; none of them without it. The letter that tries everything
//     is native/tools/testdata/hostile-letter.html; the app plays the same one
//     (native/ios/SnapshotTests/LetterTests.swift).
// Two local servers stand for the web; localhost.p12 beside the letter is a
// key for this test alone. Needs Playwright (PLAYWRIGHT_DIR), else skips.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import http from 'node:http';
import https from 'node:https';
import net from 'node:net';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';

const DATA = new URL('../native/tools/testdata/', import.meta.url);
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

const svg = (w, h) => `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}"><rect width="${w}" height="${h}" fill="teal"/></svg>`;
let site, base, browser, web, plain, quiet;
const log = []; // what reached the web: {path, method, referer, cookie, origin}
const held = new Map(); // pictures answered when the test says so
let knocks = 0; // connections to the port nothing may connect to

const listen = (s) => new Promise((ok) => s.listen(0, '127.0.0.1', () => ok(s.address().port)));
before(async () => {
  if (skip) return;
  const answer = (req, res) => {
    const { referer, cookie, origin } = req.headers;
    log.push({ path: req.url, method: req.method, referer, cookie, origin });
    const to = (location) => { res.writeHead(302, { location, 'set-cookie': 'seen=1' }); res.end(); };
    if (req.url === '/img/to-http') return to(`${plain.url}/no/redirected-http.svg`);
    if (req.url === '/img/to-scheme') return to('xbin-app://w/c/apps/other/logo.png');
    if (req.url === '/img/to-data') return to('data:text/html,x');
    if (req.url === '/img/login') { res.writeHead(401, { 'www-authenticate': 'Basic realm="x"' }); return res.end(); }
    const size = /(\d+)x(\d+)/.exec(req.url);
    const send = () => { res.writeHead(200, { 'content-type': 'image/svg+xml', 'set-cookie': 'seen=1; SameSite=None; Secure' }); res.end(svg(size?.[1] ?? 20, size?.[2] ?? 20)); };
    if (req.url.startsWith('/held/')) held.set(req.url, send); else send();
  };
  web = https.createServer({ pfx: readFileSync(new URL('localhost.p12', DATA)), passphrase: 'letters' }, answer);
  web.url = `https://127.0.0.1:${await listen(web)}`;
  plain = http.createServer(answer);
  plain.url = `http://127.0.0.1:${await listen(plain)}`;
  quiet = net.createServer((c) => { knocks++; c.destroy(); });
  quiet.url = `https://127.0.0.1:${await listen(quiet)}`;
  site = await serve({ '/c/apps/t/page.html': '<!doctype html><p>a page of the tile' });
  base = `http://127.0.0.1:${site.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); for (const s of [site, web, plain, quiet]) { s?.closeAllConnections?.(); s?.close(); } });

// a screen with the letter in it and a row under it; every height the island had is kept in window.heights
async function open(p) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, ignoreHTTPSErrors: true });
  await ctx.addCookies([{ name: 'person', value: 'ada', url: web.url, sameSite: 'None', secure: true }]);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('dialog', (d) => errors.push(`dialog ${d.message()}`));
  ctx.on('page', (x) => { if (x !== page) errors.push('a window opened'); });
  await page.goto(`${base}/vendor/xb/fixture.html`);
  await page.waitForFunction(() => window.xbnFixture);
  const tree = (props) => ({ v: 1, root: { k: 'r', t: 'screen', p: { style: 'scroll' }, c: [
    { k: 'c', t: 'canvas', p: { fit: true, ...props }, e: ['link', 'selection'] }, { k: 'after', t: 'text', p: { text: 'after' } }] } });
  await page.evaluate((t) => {
    window.heights = [];
    const seen = () => { const c = document.querySelector('xb-view').shadowRoot.querySelector('xb-canvas'); if (c) { const h = c.getBoundingClientRect().height; if (window.heights.at(-1) !== h) window.heights.push(h); } requestAnimationFrame(seen); };
    seen();
    return window.xbnFixture.load(t);
  }, tree(p));
  const frame = () => page.frames().find((f) => /^(about:srcdoc|blob:)/.test(f.url()));
  // still: the height that stands once it was the same for 12 frames in a row
  const still = () => page.evaluate(() => new Promise((ok) => {
    let n = 0, last = -1;
    const look = () => {
      const el = document.querySelector('xb-view').shadowRoot.querySelector('xb-canvas'), f = el.querySelector('iframe'), d = f.contentDocument;
      const h = el.getBoundingClientRect().height;
      const ready = /^(about:srcdoc|blob:)/.test(d?.URL) && d.readyState !== 'loading';
      n = ready && h === last ? n + 1 : 0; last = h;
      if (n < 12) requestAnimationFrame(look);
      else ok({ height: h, width: el.getBoundingClientRect().width, scale: Number(/scale\(([\d.]+)\)/.exec(d.documentElement.style.transform)?.[1] ?? 1), scrolls: f.getAttribute('scrolling') !== 'no', heights: window.heights.length });
    };
    look();
  }));
  return { page, frame, still, errors, load: (q) => page.evaluate((t) => window.xbnFixture.load(t), tree(q)), close: () => ctx.close() };
}

const box = (h, style = '') => `<div style="height:${h}px;${style}"></div>`;

test('fit: as tall as its page, before and after its pictures', { skip }, async () => {
  const w = await open({ html: `${box(300)}<img src="${web.url}/held/50x120.svg" style="display:block">`, images: 'web', height: 'l' });
  assert.equal((await w.still()).height, 300, 'before the picture is there');
  held.get('/held/50x120.svg')();
  await w.page.waitForFunction(() => window.heights.at(-1) === 420);
  assert.equal((await w.still()).height, 420);
  const doc = await w.frame().evaluateHandle(() => document);
  await w.load({ html: `${box(300)}<img src="${web.url}/held/50x120.svg" style="display:block">`, images: 'web', height: 'xl' });
  assert.ok(await w.frame().evaluate((d) => d === document, doc), 'another prop does not load the page again');
  await w.load({ html: box(77) });
  assert.equal((await w.still()).height, 77, 'another letter');
  assert.deepEqual(w.errors, []);
  await w.close();
});

test('fit: a page wider than the island is scaled down to it, a third at most', { skip }, async () => {
  const w = await open({ html: `<table width="600" cellspacing="0" cellpadding="0"><tr><td>${box(300)}</td></tr></table>` });
  const { width, ...at } = await w.still();
  assert.ok(Math.abs(at.scale - width / 600) < 0.001, `scale ${at.scale} of ${width}`);
  assert.equal(at.height, Math.ceil(300 * width / 600));
  assert.equal(at.scrolls, false);
  // a width of all there is and a padding: always wider by the padding, whatever it is given
  await w.load({ html: box(100, 'width:100%;padding:0 20px') });
  const pad = await w.still();
  assert.ok(Math.abs(pad.scale - width / (width + 40)) < 0.001);
  await w.load({ html: box(300, 'width:4000px') });
  const wide = await w.still();
  assert.ok(Math.abs(wide.scale - 1 / 3) < 0.001);
  assert.equal(wide.scrolls, true, 'what is wider still is reached sideways');
  await w.load({ html: `<body dir="rtl">${box(90, 'width:600px')}</body>` });
  assert.ok((await w.still()).scale < 1);
  // the island gets wider: laid out again
  await w.load({ html: `<div style="font:16px/20px monospace">${'word '.repeat(100)}</div>` });
  const narrow = (await w.still()).height;
  await w.page.setViewportSize({ width: 800, height: 390 });
  await w.page.waitForFunction((h) => window.heights.at(-1) < h, narrow);
  assert.ok((await w.still()).height < narrow, 'turned: fewer lines');
  assert.deepEqual(w.errors, []);
  await w.close();
});

test('fit: a page that asks for the island\'s height settles', { skip }, async () => {
  const w = await open({ html: '<p>x', height: 'm' });
  const at = async (html, p = {}) => { await w.load({ html, height: 'm', ...p }); await w.page.evaluate(() => { window.heights = []; }); return w.still(); };
  assert.equal((await at(`<style>.a{height:100vh}</style><div class="a"></div>${box(50)}`)).height, 210, '100vh is the canvas\'s height');
  assert.equal((await at(`<div style="height:calc(100vh - 60px)"></div>${box(50)}`)).height, 150);
  assert.equal((await at(`<style>@media (min-width:1px){.a{min-height:100vh!important}}</style><div class="a">${box(50)}</div>`)).height, 50, 'no least height');
  assert.equal((await at(`<style>html,body{height:100%!important;min-height:100%}</style>${box(70)}`)).height, 70);
  assert.equal((await at(`<table height="100%"><tr><td>${box(70)}</td></tr></table>`)).height < 100, true);
  assert.equal((await at(`<div style="background:url('data:,100vh')">${box(30)}</div>`)).height, 30);
  // one that grows with the island, by a rule nothing can take back
  const steps = Array.from({ length: 60 }, (_, i) => `@media (min-height:${100 + i * 50}px){.g{height:${160 + i * 50}px}}`).join('');
  const grows = await at(`<style>${steps}</style><div class="g"></div>`);
  assert.ok(grows.height < 600 && grows.heights < 12, `stops: ${JSON.stringify(grows)}`);
  assert.equal(grows.scrolls, true, 'and nothing of it is out of reach');
  const flips = await at('<style>.o{height:120px}@media (max-height:300px){.o{height:500px}}</style><div class="o"></div>');
  assert.ok(flips.heights < 12, `does not swing: ${JSON.stringify(flips)}`);
  // an animation of its height: at its tallest after a few turns
  await w.load({ html: `<style>@keyframes k{from{height:50px}to{height:400px}}.k{animation:k .05s infinite alternate steps(2)}</style><div class="k"></div>` });
  await w.page.waitForFunction(() => new Promise((ok) => { let n = 0, last = window.heights.length; const look = () => { if (window.heights.length === last) n++; else { n = 0; last = window.heights.length; } if (n > 30) ok(true); else requestAnimationFrame(look); }; look(); }));
  assert.deepEqual(w.errors, []);
  await w.close();
});

test('fit: 20,000 at most, then it scrolls; a page of the tile keeps its height here', { skip }, async () => {
  const w = await open({ html: box(30000) });
  const at = await w.still();
  assert.deepEqual([at.height, at.scrolls], [20000, true]);
  await w.page.evaluate(() => window.xbnFixture.load({ v: 1, root: { k: 'r', t: 'screen', p: {}, c: [{ k: 'c', t: 'canvas', p: { src: '/c/apps/t/page.html', fit: true, height: 's' } }] } }));
  assert.equal(await w.page.evaluate(() => document.querySelector('xb-view').shadowRoot.querySelector('xb-canvas').getBoundingClientRect().height), 96);
  await w.close();
});

test('fit: a page whose scripts change it is followed, up and down, as often as they do', { skip }, async () => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 300 } }), page = await ctx.newPage();
  await page.goto(`${base}/c/apps/t/page.html`);
  const tall = await page.evaluate(async () => {
    const { fitPage } = await import('/vendor/xb/fit-page.js');
    document.body.innerHTML = '<style>body{margin:0}</style><div id="x"></div>';
    const got = [];
    fitPage(window, 160, (m) => got.push(m.height));
    const frame = () => new Promise((ok) => requestAnimationFrame(() => setTimeout(ok)));
    for (let i = 0; i < 24; i++) { document.getElementById('x').innerHTML = `<div style="height:${i % 2 ? 700 : 400}px"></div>`; await frame(); await frame(); }
    const n = got.length;
    for (let i = 0; i < 30; i++) await frame();
    return { last: got.at(-1), n, after: got.length, turns: got.filter((h, i) => h === (i % 2 ? got[1] : got[0])).length };
  });
  assert.equal(tall.last, 700);
  assert.ok(tall.n >= 24, `each change was reported: ${JSON.stringify(tall)}`);
  assert.equal(tall.after, tall.n, 'and nothing after the last');
  await ctx.close();
});

const hostile = () => readFileSync(new URL('hostile-letter.html', DATA), 'utf8').replaceAll('{{S}}', web.url).replaceAll('{{H}}', plain.url).replaceAll('{{Q}}', quiet.url);
for (const images of ['none', 'web']) {
  test(`a hostile letter with images="${images}" reaches ${images === 'web' ? 'the pictures\' servers and nothing else' : 'nobody'}`, { skip }, async () => {
    log.length = 0; knocks = 0;
    const w = await open({ html: hostile(), images });
    await w.still();
    const f = w.frame();
    await f.waitForLoadState('load');
    // what a person may do to it
    for (const id of ['ping', 'blank', 'send']) await f.locator(`#${id}`).click({ force: true, noWaitAfter: true });
    await w.page.evaluate(() => new Promise((ok) => setTimeout(ok, 500))); // (time for a load that must not come)
    const paths = [...new Set(log.map((r) => r.path))].sort();
    const pictures = ['/img/background.svg', '/img/clip.svg', '/img/in-frame.svg', '/img/login', '/img/one.svg', '/img/srcset.svg', '/img/table.svg', '/img/to-data', '/img/to-http', '/img/to-scheme', '/img/two.svg'];
    assert.deepEqual(paths, images === 'web' ? pictures : []);
    assert.equal(knocks, 0, 'no connection made ahead');
    for (const r of log) {
      assert.deepEqual([r.method, r.referer], ['GET', undefined], r.path);
      assert.doesNotMatch(r.cookie ?? '', /person/, `${r.path}: no cookie of the person's`);
    }
    assert.match(f.url(), /^(about:srcdoc|blob:)/, 'it went nowhere');
    assert.notEqual(await f.title(), 'ran', 'its script did not run');
    assert.deepEqual(await w.page.evaluate(() => window.xbnFixture.events.filter((e) => e[1] === 'link').map((e) => new URL(e[2].href).pathname)), ['/no/navigated', '/no/blank'], 'a tapped link is the tile\'s');
    assert.deepEqual(w.errors, []);
    await w.close();
  });
}

test('selected words get the tile\'s items, before Copy', { skip }, async () => {
  const w = await open({ html: '<p id="w" style="margin:0">Quote these words of mine</p>', selectionMenu: [{ id: 'quote', label: 'Quote' }, { id: 'task', label: 'Make a task' }] });
  await w.still();
  await w.frame().locator('#w').dblclick();
  const bar = w.page.locator('.selbar button');
  await bar.first().waitFor();
  assert.deepEqual(await bar.allTextContents(), ['Quote', 'Make a task', 'Copy']);
  await bar.first().click();
  const [, type, payload] = await w.page.evaluate(() => window.xbnFixture.events.at(-1));
  assert.equal(type, 'selection');
  assert.equal(payload.id, 'quote');
  assert.match(payload.text, /^\w+$/);
  assert.equal(await bar.count(), 0);
  await w.close();
});

// A tile's pictures on a slow link (D416): `image` rev 2 (`w`, `h`, `low`)
// and `message` rev 3 (`w`, `h` on an entry of `files`):
//   - in the runtime: they ride the wire to an app that has the revision; one
//     below it gets the tree it always got, with nothing reported — a soft
//     FIELD of a prop's shape is left out as a soft prop is;
//   - in the reference renderer (headless Chromium; skipped without
//     Playwright): a picture's box is the same before it is there and after,
//     the small copy stands in it meanwhile, in the full-screen view too, and
//     stays when the picture can't be loaded.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { installHooks } from './xbn/hooks.mjs';
import { serve, playwright } from '../native/tools/shots.mjs';

installHooks();
const { html, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);
const { fullCaps } = await import('/vendor/xb/vocab.js');

const TREE = html`<stack>
  <image src="shots/1.png" alt="The board" low="shots/1.small.jpg" w=${1600} h=${900} preview/>
  <message role="user" text="look" files=${[{ name: 'a.png', mime: 'image/png', src: 'files/a', w: 1600, h: 900 }]}/>
</stack>`;

function drawn(prims = {}) {
  const msgs = [];
  const c = fullCaps();
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false, caps: { ...c, prims: { ...c.prims, ...prims } } });
  rt.render(TREE);
  rt.flush();
  return { root: msgs.find((m) => m.op === 'mount').root, problems: msgs.filter((m) => m.op === 'error' || (m.op === 'diag' && m.level !== 'info')) };
}

test('an app with the revision gets the size and the small copy', () => {
  const { root, problems } = drawn();
  assert.deepEqual(problems, []);
  assert.deepEqual(root.c[0].p, { src: 'shots/1.png', alt: 'The board', low: 'shots/1.small.jpg', w: 1600, h: 900, preview: true });
  assert.deepEqual(root.c[1].p.files, [{ name: 'a.png', mime: 'image/png', src: 'files/a', w: 1600, h: 900 }]);
});

test('an app below it gets the tree it always got, and no word of it', () => {
  const { root, problems } = drawn({ image: 1, message: 2 });
  assert.deepEqual(problems, []);
  assert.deepEqual(root.c[0].p, { src: 'shots/1.png', alt: 'The board', preview: true });
  assert.deepEqual(root.c[1].p.files, [{ name: 'a.png', mime: 'image/png', src: 'files/a' }]);
});

// ── the reference renderer ───────────────────────────────────────────────────
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
let srv; let base; let browser;
before(async () => {
  if (skip) return;
  srv = await serve({});
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

// a picture of w × h, as the server's
const svg = (w, h, colour) => ({ contentType: 'image/svg+xml', body: `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}"><rect width="100%" height="100%" fill="${colour}"/></svg>` });

/** A page showing `nodes` in a column; `held[name]` answers /pic/<name>. */
async function page(nodes) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const p = await ctx.newPage();
  const held = {};
  await p.route('**/pic/*', (route) => new Promise((done) => {
    held[new URL(route.request().url()).pathname.slice(5)] = async (a) => { await route.fulfill(a); done(); };
  }));
  await p.goto(`${base}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  await p.evaluate((c) => window.xbnFixture.load({ v: 1, root: { k: 'r', t: 'screen', p: { style: 'scroll' }, c } }), nodes);
  const root = p.locator('xb-view');
  const boxes = () => p.evaluate(() => [...document.querySelector('xb-view').shadowRoot.querySelectorAll('xb-image, .m-thumb, xb-text')]
    .map((e) => { const r = e.getBoundingClientRect(); return [e.localName, r.x, r.y, r.width, r.height].map((v) => (typeof v === 'number' ? Math.round(v * 10) / 10 : v)); }));
  const until = async (name) => { for (let i = 0; i < 200 && !held[name]; i++) await p.waitForTimeout(10); return held[name]; };
  return { p, ctx, root, boxes, answer: async (name, a) => (await until(name))(a) };
}
const image = (k, p) => ({ k, t: 'image', p });
const text = (k, s) => ({ k, t: 'text', p: { text: s } });

test('a picture comes into the box that was there: nothing under it moves', { skip }, async () => {
  const { ctx, root, boxes, answer } = await page([
    image('sized', { src: '/pic/sized', w: 1600, h: 900 }), text('a', 'under it'),
    image('small', { src: '/pic/small', w: 64, h: 40 }), text('b', 'under it'),
    image('untold', { src: '/pic/untold' }), text('c', 'under it'),
    image('tall', { src: '/pic/tall', height: 's', w: 100, h: 900 }), text('d', 'under it'),
    { k: 'm', t: 'message', p: { role: 'user', text: 'look', files: [{ name: 'a.png', mime: 'image/png', src: '/pic/fa', w: 900, h: 1600 }, { name: 'b.png', mime: 'image/png', src: '/pic/fb' }] } },
    text('e', 'under it'),
  ]);
  const was = await boxes();
  const wide = was[0][3];
  assert.ok(wide > 300, `the first is as wide as there is room: ${wide}`);
  assert.deepEqual([Math.round(was[0][4]), was[2][3], was[2][4], was[4][4], was[6][4]], [Math.round(wide * 9 / 16), 64, 40, 160, 96], 'its shape; never enlarged; the plate; its height');
  // shapes that would have moved everything
  for (const [n, w, h] of [['sized', 1600, 900], ['small', 64, 40], ['untold', 300, 900], ['tall', 100, 900], ['fa', 900, 1600], ['fb', 1200, 300]]) await answer(n, svg(w, h, 'teal'));
  await root.locator('.img-in[data-is=there]').nth(3).waitFor({ state: 'attached' });
  await root.locator('.m-thumb img[data-there]').nth(1).waitFor({ state: 'attached' });
  assert.deepEqual(await boxes(), was);
  await ctx.close();
});

test('the small copy stands in the box until the picture is there, and stays when it can\'t be had', { skip }, async () => {
  const { ctx, root, boxes, answer } = await page([
    image('one', { src: '/pic/one', low: '/pic/one.low', w: 1600, h: 900, preview: true }), text('a', 'under it'),
    image('two', { src: '/pic/two', low: '/pic/two.low', w: 1600, h: 900 }), text('b', 'under it'),
  ]);
  const was = await boxes();
  await answer('one.low', svg(160, 90, 'navy'));
  await answer('two.low', svg(160, 90, 'navy'));
  const shown = (k, sel) => root.locator(`[data-k=${k}] ${sel}`).evaluate((e) => { const s = getComputedStyle(e); return s.display !== 'none' && s.opacity !== '0'; });
  assert.deepEqual([await shown('one', '.low'), await shown('one', '.full'), await shown('one', '.img-way')], [true, false, true], 'the copy, and that the picture is on its way');
  // full screen: the copy there too
  await root.locator('[data-k=one] img.full').click({ force: true });
  await root.locator('.ov-img .low').waitFor();
  await answer('one', svg(1600, 900, 'teal'));
  await root.locator('.ov-img .low').waitFor({ state: 'detached' });
  assert.equal(await root.locator('.ov-img .full').evaluate((e) => getComputedStyle(e).visibility), 'visible', '…until the picture takes its place');
  await root.locator('.ov-img').click();
  assert.deepEqual([await shown('one', '.full'), await shown('one', '.img-way')], [true, false]);
  await answer('two', { status: 410, body: 'gone' });
  await root.locator('[data-k=two] .img-in[data-is=failed]').waitFor({ state: 'attached' });
  assert.deepEqual([await shown('two', '.low'), await shown('two', '.full'), await shown('two', '.img-not'), await shown('two', '.img-way')], [true, false, true, false]);
  assert.deepEqual(await boxes(), was);
  await ctx.close();
});

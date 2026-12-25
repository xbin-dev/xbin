// Rows and lists (D419) in the reference renderer, in headless Chromium: the
// tile the app's UI tests drive (native/ios/scripts/testdata/e2e-tiles/
// ux-lists, XbinUxListsTests) in the preview host, with a real runtime — a
// swipe and its buttons, all the way, a swiped menu's sheet of actions, the
// menu by a long press and a right click, rows picked by taps and down the
// circles, a row dragged. The tile's first line says what it heard. Needs
// Playwright with Chromium (PLAYWRIGHT_DIR); without it the tests skip.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';

const at = (f) => readFileSync(new URL(`../${f}`, import.meta.url), 'utf8');
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
const PAGE = `<!doctype html><html><head><meta charset="utf-8">
<meta name="xbin-native-preview" content="1">
<script type="module">
import '/vendor/xb-native.js';
await import('/vendor/xb/preview-host.js');
await import('/t/lists.js');
</script></head><body></body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = await serve({ '/t/lists.js': at('native/ios/scripts/testdata/e2e-tiles/ux-lists/native.js'), '/t/lists.html': PAGE });
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

async function open(scene) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US' });
  const p = await ctx.newPage();
  const errors = [];
  p.on('pageerror', (e) => errors.push(`page error: ${e.message}`));
  p.on('console', (m) => { if (m.type() === 'error') errors.push(`console: ${m.text()}`); });
  await p.goto(`${base}/t/lists.html#${scene}`);
  await p.waitForFunction(() => window.xbnPreview?.tree()?.root);
  const view = p.locator('xb-view');
  const row = (text) => view.locator('xb-row', { hasText: text });
  const heard = (what) => p.waitForFunction((w) => window.xbnPreview.view.shadowRoot.textContent.includes(`heard ${w}`), what, { timeout: 5000 })
    .catch(async () => assert.fail(`the tile did not hear ${what}: ${await view.locator('xb-text').first().textContent()}`));
  // drag(row, x0, x1): the pointer across a row, by fractions of its width
  const drag = async (r, x0, x1) => {
    const b = await r.locator('.row-main').boundingBox();
    await p.mouse.move(b.x + b.width * x0, b.y + b.height / 2);
    await p.mouse.down();
    await p.mouse.move(b.x + b.width * x1, b.y + b.height / 2, { steps: 8 });
    await p.mouse.up();
  };
  const done = async () => { assert.deepEqual(errors, []); assert.deepEqual(await p.evaluate(() => window.xbnPreview.errors), []); await ctx.close(); };
  return { p, view, row, heard, drag, done };
}

test('swipes, all the way too; a swiped menu\'s choices; the menu by a long press and a right click', { skip }, async () => {
  const { p, view, row, heard, drag, done } = await open('mail');
  assert.equal(await view.locator('.row-more').count(), 0, 'menu="press": no ⋯');
  assert.equal(await view.locator('.body.flat').count(), 1, 'a plain list makes its screen plain');
  const ada = row('Ada Okafor');
  await ada.locator('.row-title').click();
  await heard('tap m:1');
  await drag(ada, 0.8, 0.4);
  assert.deepEqual(await ada.locator('.sw').allTextContents(), ['Snooze', 'Flag', 'Archive'], 'full: the first at the edge; Junk is the menu\'s alone');
  assert.deepEqual(await ada.locator('.sw').evaluateAll((bs) => bs.map((b) => [...b.classList].at(-1))), ['sw-plain', 'sw-warn', 'sw-ok']);
  await ada.locator('.sw', { hasText: 'Snooze' }).click();
  await view.locator('.choices .as-btn', { hasText: 'Next week' }).click();
  await heard('snooze m:1 next week');
  // held
  const b = await ada.boundingBox();
  await p.mouse.move(b.x + 200, b.y + 30);
  await p.mouse.down();
  await view.locator('.pop').waitFor();
  await p.mouse.up();
  assert.deepEqual((await view.locator('.pop .b-label').allTextContents()), ['Read', 'Archive', 'Snooze', 'Junk'], 'what only swipes is not in it');
  await view.locator('.pop .btn', { hasText: 'Snooze' }).click();
  await view.locator('.pop .btn', { hasText: 'Tomorrow' }).click();
  await heard('snooze m:1 tomorrow');
  // all the way, both ways
  await drag(ada, 0.05, 0.9);
  await heard('read m:1');
  assert.equal(await ada.locator('.row-unread').count(), 0);
  await drag(row('Northwind Bank'), 0.95, 0.05);
  await heard('archive m:2');
  assert.equal(await row('Northwind Bank').count(), 0);
  await row('Mo Farah').click({ button: 'right' });
  await view.locator('.pop .btn', { hasText: 'Junk' }).click();
  await heard('junk m:3');
  await view.locator('.sec-more').click();
  await heard('see all');
  await done();
});

test('rows are picked by taps and down the circles, and dragged', { skip }, async () => {
  const { p, view, row, heard, drag, done } = await open('pick');
  await row('Step one').locator('.row-title').click();
  await heard('tap one');
  assert.equal(await view.locator('.row-more').count(), 6, 'a ⋯ by default');
  // held, then moved: below the fourth
  const one = await row('Step one').boundingBox(), four = await row('Step four').boundingBox();
  await p.mouse.move(one.x + 100, one.y + 20);
  await p.mouse.down();
  await p.waitForTimeout(500);
  await p.mouse.move(one.x + 100, four.y + four.height * 0.8, { steps: 10 });
  assert.equal(await view.locator('xb-row.dragging').count(), 1);
  await p.mouse.up();
  await heard('move one before five: two three four one five six');
  assert.deepEqual(await view.locator('xb-row .row-title').allTextContents(), ['two', 'three', 'four', 'one', 'five', 'six'].map((s) => `Step ${s}`));
  await view.locator('xb-toolbar button', { hasText: 'Select' }).click();
  await view.locator('.row-pick').first().waitFor();
  assert.equal(await view.locator('.row-more').count(), 0, 'picking: no menus');
  await row('Step three').locator('.row-title').click();
  await heard('select three');
  await row('Step two').locator('.row-title').click();
  await heard('select two three');
  await drag(row('Step two'), 0.8, 0.3);
  assert.equal(await view.locator('.sw').count(), 0, 'picking: no swipes');
  await heard('select');
  // down the circles, from one that is not picked
  const from = await row('Step four').locator('.row-pick').boundingBox(), to = await row('Step five').locator('.row-pick').boundingBox();
  await p.mouse.move(from.x + 20, from.y + 20);
  await p.mouse.down();
  await p.mouse.move(to.x + 20, to.y + 20, { steps: 8 });
  await p.mouse.up();
  await heard('select');
  assert.match(await view.locator('xb-text').first().textContent(), /four one five$/);
  // by the handle, to the end
  const grip = await row('Step two').locator('.row-grip').boundingBox(), six = await row('Step six').boundingBox();
  await p.mouse.move(grip.x + 20, grip.y + 20);
  await p.mouse.down();
  await p.mouse.move(grip.x + 20, six.y + six.height + 10, { steps: 8 });
  await p.mouse.up();
  await heard('move two before the end: three four one five six two');
  await done();
});

test('letters go to their section; separators and picking in a list among other things', { skip }, async () => {
  const { view, row, heard, done } = await open('letters');
  const strip = view.locator('.index-strip button');
  assert.ok(await strip.count() > 15);
  await strip.last().click();
  await row('Zoe').waitFor();
  assert.ok((await row('Zoe').boundingBox()).y < 844, 'the last letter\'s section is on screen');
  await done();
  const c = await open('card');
  assert.deepEqual(await c.view.locator('xb-separator').allTextContents(), ['Today', 'New']);
  await c.row('Day b').locator('.row-title').click();
  await c.heard('select b');
  await c.done();
  void heard;
});

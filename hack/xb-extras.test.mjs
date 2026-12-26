// A month that shows what is on, a small picture in a row, a field for code
// (`field` rev 4, `row` rev 7) in the reference renderer, in headless
// Chromium: the tile the app's UI tests drive (native/ios/scripts/testdata/
// e2e-tiles/ux-extras, XbinUxExtrasTests) in the preview host. Needs
// Playwright with Chromium (PLAYWRIGHT_DIR); without it the tests skip.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';

const at = (f, how) => readFileSync(new URL(`../native/ios/scripts/testdata/e2e-tiles/ux-extras/${f}`, import.meta.url), how);
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
const PAGE = `<!doctype html><html><head><meta charset="utf-8">
<meta name="xbin-native-preview" content="1">
<script type="module">
import '/vendor/xb-native.js';
await import('/vendor/xb/preview-host.js');
await import('/t/native.js');
</script></head><body></body></html>`;

let srv, base, browser;
before(async () => {
  if (skip) return;
  srv = await serve({ '/t/native.js': at('native.js', 'utf8'), '/t/red.png': at('red.png'), '/t/tile.html': PAGE });
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

async function open(button) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US' });
  const p = await ctx.newPage();
  p.setDefaultTimeout(5000);
  const errors = [];
  p.on('pageerror', (e) => errors.push(`page error: ${e.message}`));
  await p.goto(`${base}/t/tile.html`);
  await p.waitForFunction(() => window.xbnPreview?.tree()?.root);
  // what a tile hands over as a picture's address, as the app has it: here, gone, and (`hold`) on its way
  await p.evaluate(() => {
    window.asked = [];
    window.xbnPreview.view.loadImage = (src) => { window.asked.push(src); return window.hold ?? Promise.resolve(src === 'red.png' ? '/t/red.png' : ''); };
    window.hold = new Promise((r) => { window.release = () => { window.hold = null; r('/t/red.png'); }; });
  });
  const view = p.locator('xb-view');
  const heard = (what) => p.waitForFunction((w) => window.xbnPreview.view.shadowRoot.textContent.includes(`Heard: ${w}`), what)
    .catch(async () => assert.fail(`the tile did not hear ${what}: ${await view.locator('xb-text').last().textContent()}`));
  await view.locator('xb-button', { hasText: button }).click();
  const done = async () => { assert.deepEqual(errors, []); assert.deepEqual(await p.evaluate(() => window.xbnPreview.errors), []); await ctx.close(); };
  return { p, view, heard, done };
}

test('a month: its marks, the month turned to by hand and by the tile, its days fetched', { skip }, async () => {
  const { view, heard, done } = await open('Month');
  const day = (label) => view.locator(`.cal-d[aria-label="${label}"]`);
  const dots = (label) => day(label).locator('.cal-dots i').count();
  await view.locator('.cal-dots').first().waitFor();
  assert.deepEqual(await view.locator('.cal-d:has(.cal-dots)').evaluateAll((l) => l.map((b) => b.ariaLabel)),
    ['March 4, Dentist', 'March 11, 3 events', 'March 18, 2 to confirm', 'March 25, A holiday, 7 birthdays']);
  assert.deepEqual([await dots('March 4, Dentist'), await dots('March 11, 3 events'), await dots('March 25, A holiday, 7 birthdays')], [1, 3, 3]);
  const place = async () => (await day('March 11, 3 events').boundingBox()).y;
  const before = await place();
  assert.equal(await day('March 11, 3 events').getAttribute('aria-pressed'), 'true');
  await view.getByRole('button', { name: 'Next month' }).click();
  await heard('days 2027-04 | month 2027-04');
  assert.equal(await dots('April 8, 2 birthdays'), 2);
  await day('April 8, 2 birthdays').click();
  await heard('day 2027-04-08');
  // the tile sets a day in another month: it turns there, and says so
  await view.locator('xb-button', { hasText: '8 May' }).click();
  await heard('days 2027-05 | month 2027-05');
  assert.equal(await day('May 8, Moving house').getAttribute('aria-pressed'), 'true');
  // the tile turns it by `month`: nothing to be told
  await view.locator('xb-button', { hasText: 'Back to March' }).click();
  await heard('days 2027-03 | days 2027-05');
  assert.equal(await place(), before, 'the days stand where they stood');
  await done();
});

test('small pictures: grey, then there; the small copy first; the icon where there is none', { skip }, async () => {
  const { p, view, heard, done } = await open('Pictures');
  const pic = (title) => view.locator('xb-row', { has: p.locator('.row-title', { hasText: new RegExp(`^${title}$`) }) }).locator('.row-pic');
  await pic('Kettle').waitFor();
  const shows = async (title) => ((await pic(title).locator('img').count()) ? 'picture' : (await pic(title).locator('.ic').count()) ? 'icon' : 'grey');
  assert.deepEqual([await shows('red.png'), await shows('gone.png'), await shows('Lamp'), await shows('Budget')], ['grey', 'grey', 'grey', 'icon']);
  assert.equal((await p.evaluate(() => window.asked)).join(), 'red.png,gone.png', 'inside.png: its small copy alone');
  const box = async (l) => { const b = await l.boundingBox(); return [Math.round(b.x), Math.round(b.width), Math.round(b.height)]; };
  const boxes = async () => [await box(pic('red.png')), await box(pic('Lamp')), await box(pic('Kettle'))];
  const was = await boxes();
  assert.deepEqual(was.map((b) => b[1]), [26, 40, 56], 'larger beside two and three lines');
  await p.evaluate(() => window.release());
  await view.locator('.row-pic img').first().waitFor();
  assert.deepEqual(await boxes(), was, 'its square was there before it');
  const x = async (title) => Math.round((await view.locator('.row-title', { hasText: title }).first().boundingBox()).x);
  assert.equal(await x('red.png'), await x('notes.md'), 'a row with an icon keeps the line');
  assert.equal(await x('Lamp'), await x('Budget'), '…and one with `picture={}`');
  await view.locator('xb-row', { hasText: 'Lamp' }).click();
  await heard('row Lamp');
  await done();
});

test('a picture that is gone: the next one, else the icon', { skip }, async () => {
  const { p, view, done } = await open('Pictures');
  await p.evaluate(() => { const v = window.xbnPreview.view; v._images.clear(); window.hold = null; v.requestUpdate(); });
  const pic = (title) => view.locator('xb-row', { hasText: title }).locator('.row-pic');
  await pic('Lamp').locator('img').waitFor(); // (its small copy is gone: the picture itself)
  assert.equal(await pic('inside.png').locator('img').getAttribute('src'), '/t/red.png');
  await pic('gone.png').locator('.ic').waitFor();
  await done();
});

test('code: fixed-width, nothing corrected, keys that go round what is selected, Return keeps the indentation', { skip }, async () => {
  const { p, view, done } = await open('Code');
  const line = view.locator('input.f-input'), script = view.locator('textarea.f-input');
  for (const f of [line, script]) {
    assert.match(await f.evaluate((e) => getComputedStyle(e).fontFamily), /Mono/);
    assert.deepEqual(await f.evaluate((e) => [e.getAttribute('autocorrect'), e.getAttribute('autocapitalize'), e.spellcheck]), ['off', 'off', false]);
  }
  // (a key asks the tile, which answers with `insert`: a moment, no longer than between two of a person's keys)
  const key = async (l, f, then) => { await view.locator('.ibar xb-button', { hasText: l }).click(); await p.waitForFunction(([e, v]) => e.value === v, [await f.elementHandle(), then]); };
  await line.click();
  await p.keyboard.type('sum');
  await key('(', line, 'sum()');
  await p.keyboard.type('a');
  assert.deepEqual(await line.evaluate((e) => [e.value, e.selectionStart]), ['sum(a)', 5]);
  await p.keyboard.press('Control+A');
  await key('{', line, '{sum(a)}');
  assert.deepEqual(await line.evaluate((e) => [e.value, e.selectionStart, e.selectionEnd]), ['{sum(a)}', 1, 7], 'round what was selected, which stays selected');
  await script.click();
  await p.keyboard.type('if x:\n');
  await key('Tab', script, 'if x:\n\t');
  await p.keyboard.type('y = "1"\nz');
  assert.equal(await script.inputValue(), 'if x:\n\ty = "1"\n\tz');
  assert.equal(await line.inputValue(), '{sum(a)}', 'a key puts it into its own field');
  await done();
});

// Words in the reference renderer (D419), by a person's clicks in headless
// Chromium: a suggested rewrite decided change by change (`edits`), links in
// plain text, a selection across paragraphs with the tile's own items over it.
// What the app does with the same trees is WordsViewTests and
// XbinUxTextTests. Needs Playwright (PLAYWRIGHT_DIR), else skips.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
const fixture = (name) => JSON.parse(readFileSync(new URL(`../native/fixtures/${name}/expected.json`, import.meta.url), 'utf8'));
let site, browser;
before(async () => { if (skip) return; site = await serve(); browser = await pw.chromium.launch(); });
after(async () => { await browser?.close(); site?.close(); });

async function open(tree) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 } });
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`http://127.0.0.1:${site.address().port}/vendor/xb/fixture.html`);
  await page.waitForFunction(() => window.xbnFixture);
  await page.evaluate((t) => window.xbnFixture.load(t), tree);
  return { page, errors, last: () => page.evaluate(() => window.xbnFixture.events.at(-1)?.slice(0, 3)), load: (t) => page.evaluate((x) => window.xbnFixture.load(x), t), close: () => ctx.close() };
}

test('edits: each change is decided, the focus goes on, a decision is taken back', { skip }, async () => {
  const w = await open(fixture('mail-edits'));
  const at = w.page.locator('xb-edits[data-k="r.1.1"]'), place = at.locator('.ed-at'), on = at.locator('.ed.on');
  assert.equal(await place.textContent(), '3 of 9', 'the first that is open');
  assert.equal(await on.getAttribute('aria-label'), 'replaces “have a look at” with “see”');
  await at.getByRole('button', { name: 'Accept', exact: true }).click();
  let [k, type, e] = await w.last();
  assert.deepEqual([k, type, e.open, e.decisions.slice(0, 4)], ['r.1.1', 'decide', 6, ['accept', 'reject', 'accept', 'open']]);
  assert.match(e.text, /^Hi Marta,\n\nThank you for the photos, .*We was hoping to come by next week to see it\. Is Friday/);
  assert.equal(await place.textContent(), '4 of 9');
  await at.getByRole('button', { name: 'Next change' }).click();
  await at.getByRole('button', { name: 'Previous change' }).click();
  await at.locator('.ed', { hasText: 'Best regards' }).click();
  assert.equal(await place.textContent(), '9 of 9', 'a click on a change goes to it');
  assert.equal(await at.getByRole('button', { name: 'Next change' }).isDisabled(), true);
  await at.getByRole('button', { name: 'Reject', exact: true }).click();
  assert.equal(await place.textContent(), '4 of 9', 'round to the first that is open');
  // the first one, accepted, is opened again
  await at.locator('.ed').first().click();
  assert.equal(await at.getByRole('button', { name: 'Accept', exact: true }).getAttribute('aria-pressed'), 'true');
  await at.getByRole('button', { name: 'Accept', exact: true }).click();
  [k, type, e] = await w.last();
  assert.equal(e.decisions[0], 'open');
  assert.equal(await place.textContent(), '1 of 9', 'and stays in focus');
  // the disabled one says nothing
  const n = await w.page.evaluate(() => window.xbnFixture.events.length);
  const off = w.page.locator('xb-edits[data-k="r.1.3"]');
  assert.equal(await off.getByRole('button', { name: 'Accept', exact: true }).isDisabled(), true);
  assert.equal(await w.page.evaluate(() => window.xbnFixture.events.length), n);
  assert.deepEqual(w.errors, []);
  await w.close();
});

test('edits the tile does not bind keep their own decisions, until the texts change', { skip }, async () => {
  const tree = (old, now) => ({ v: 1, root: { k: 'r', t: 'screen', p: {}, c: [{ k: 's', t: 'section', c: [{ k: 'e', t: 'edits', p: { parts: [{ same: 'a ' }, { old, new: now }, { same: ' b' }, { old: ' ', new: '\n' }, { same: 'c' }] }, e: ['decide'] }] }] } });
  const w = await open(tree('one', 'two'));
  const at = w.page.locator('xb-edits');
  assert.match(await at.locator('.ed-text').textContent(), /a onetwo b\u2423\u23CE\nc/, 'a break and a space alone are seen');
  await at.getByRole('button', { name: 'Accept', exact: true }).click();
  assert.equal((await w.last())[2].text, 'a two b c');
  assert.equal(await at.locator('.ed-at').textContent(), '2 of 2');
  await w.load(tree('three', 'four'));
  assert.equal(await at.locator('.ed-at').textContent(), '1 of 2');
  assert.equal(await at.locator('.ed.ed-open').count(), 2);
  await w.close();
});

test('links in plain text are the tile\'s; a selection across paragraphs offers its items', { skip }, async () => {
  const w = await open(fixture('words-selected'));
  await w.page.locator('xb-text a').nth(1).click();
  assert.deepEqual(await w.last(), ['r.0', 'link', { href: 'tel:+420777123456' }]);
  await w.page.locator('xb-message a').click();
  assert.deepEqual((await w.last()).slice(1), ['link', { href: 'https://example.com/counts' }]);
  const from = await w.page.locator('.md-h2').boundingBox(), to = await w.page.locator('xb-markdown blockquote').boundingBox();
  await w.page.mouse.move(from.x + 2, from.y + 8);
  await w.page.mouse.down();
  await w.page.mouse.move(to.x + 200, to.y + 14, { steps: 8 });
  await w.page.mouse.up();
  const bar = w.page.locator('.selbar button');
  await bar.first().waitFor();
  assert.deepEqual(await bar.allTextContents(), ['Quote', 'Make a task', 'Copy']);
  await bar.nth(1).click();
  const [k, type, e] = await w.last();
  assert.deepEqual([k, type, e.id], ['r.1', 'selection', 'task']);
  assert.match(e.text, /^What moves[^]*Stop the importer\.[^]*If a count/);
  assert.equal(await bar.count(), 0);
  // nothing selected: no menu
  await w.page.mouse.click(from.x + 2, from.y + 8);
  await w.page.evaluate(() => new Promise((ok) => setTimeout(() => requestAnimationFrame(ok))));
  assert.equal(await bar.count(), 0);
  assert.deepEqual(w.errors, []);
  await w.close();
});

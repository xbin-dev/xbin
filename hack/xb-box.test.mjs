// hack/xb-box.test.mjs — what floats over a screen's end in the reference
// renderer (D425, D426): the composer's box, its mic, a dock, an approval
// that shows what would run. What the app does alike is ComposerBoxTests and
// DictationTests (XbinRendererModel).
//
//   PLAYWRIGHT_DIR=~/lcad-wasm node --test hack/xb-box.test.mjs
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';

let chromium = null;
try { ({ chromium } = playwright()); } catch { /* none here */ }
const skip = chromium ? false : 'no playwright (PLAYWRIGHT_DIR)';

let srv, browser, page;
const tree = (name) => JSON.parse(readFileSync(new URL(`../native/fixtures/${name}/expected.json`, import.meta.url), 'utf8'));
before(async () => {
  if (skip) return;
  srv = await serve();
  browser = await chromium.launch();
  page = await (await browser.newContext({ viewport: { width: 390, height: 844 }, reducedMotion: 'reduce' })).newPage();
  await page.goto(`http://127.0.0.1:${srv.address().port}/vendor/xb/fixture.html?theme=light`);
  await page.waitForFunction(() => window.xbnFixture);
  await page.evaluate(() => window.xbnFixture.ready);
});
after(async () => { await browser?.close(); srv?.close(); });

const load = (t) => page.evaluate((x) => { window.xbnFixture.events.length = 0; return window.xbnFixture.load(x); }, typeof t === 'string' ? tree(t) : t);
const events = () => page.evaluate(() => window.xbnFixture.events.map(([k, type, payload]) => [k, type, payload]));
const rect = (sel) => page.locator(sel).first().evaluate((e) => { const r = e.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, height: r.height, left: r.left, right: r.right }; });
// a frame after the last change: the dock measures itself (ResizeObserver)
const settle = () => page.evaluate(() => window.xbnFixture.settle());

const talk = (composer = {}, more = []) => ({ k: 'r', t: 'screen', p: { title: 'Talk', style: 'scroll' }, c: [
  { k: 'r.0', t: 'transcript', p: { follow: true }, c: Array.from({ length: 30 }, (_, i) => ({ k: `r.0.${i}`, t: 'message', p: { role: 'assistant', text: `Line ${i}` } })) },
  ...more,
  { k: 'r.9', t: 'composer', p: { style: 'box', value: '', placeholder: 'Follow up', ...composer }, e: ['input', 'send', 'stop'],
    c: [{ k: 'r.9.0', t: 'toolbar', c: [{ k: 'r.9.0.0', t: 'button', p: { label: 'maple-4.1' }, e: ['tap'] }] }] },
] });

test('the box is one line until somebody writes, and keeps the caret while a control in it is pressed', { skip }, async () => {
  await load(talk());
  await settle();
  const idle = await rect('.cb');
  assert.ok(idle.height <= 46, `one line (${idle.height})`);
  const [text, bar] = [await rect('.cb textarea'), await rect('.cb-bar')];
  assert.ok(bar.top < text.bottom && bar.left >= text.right, 'the controls stand beside the words');
  await page.locator('.cb textarea').click();
  await settle();
  const open = await rect('.cb');
  assert.ok(open.height > idle.height + 20, 'the caret gives the text its line and the controls a row');
  assert.ok((await rect('.cb-bar')).top >= (await rect('.cb textarea')).bottom);
  assert.equal(open.bottom, idle.bottom, 'it grows upwards');
  await page.locator('.cb-bar button').click();
  assert.deepEqual((await events()).at(-1), ['r.9.0.0', 'tap', {}]);
  assert.ok(await page.evaluate(() => document.querySelector('xb-view').shadowRoot.activeElement?.tagName === 'TEXTAREA'), 'and the caret stays');
  // six lines, then it scrolls
  await page.locator('.cb textarea').fill('1\n2\n3\n4\n5\n6');
  const six = (await rect('.cb')).height;
  await page.locator('.cb textarea').fill('1\n2\n3\n4\n5\n6\n7\n8\n9');
  assert.equal((await rect('.cb')).height, six);
  // the last message ends above it all the while
  await settle();
  assert.ok((await rect('[data-k="r.0.29"]')).bottom <= (await rect('.cb')).top);
});

test('a turn that runs: Stop, and Send beside it once something is written', { skip }, async () => {
  const names = () => page.locator('.cb-end button').evaluateAll((bs) => bs.map((b) => b.getAttribute('aria-label')));
  await load(talk({ busy: true }));
  assert.deepEqual(await names(), ['Stop']);
  await load(talk({ busy: true, dictate: true }));
  assert.deepEqual(await names(), ['Stop', 'Dictate']);
  await load(talk({ busy: true, dictate: true, value: 'then the tests' }));
  assert.deepEqual(await names(), ['Stop', 'Send']);
  await page.locator('[aria-label=Send]').click();
  assert.deepEqual((await events()).at(-1), ['r.9', 'send', { value: 'then the tests' }]);
  await load(talk({ dictate: true, disabled: true }));
  assert.deepEqual(await names(), ['Send'], 'nothing is said into one that is off');
});

test('the mic: the tile hears the words that were accepted, and nothing of the rest', { skip }, async () => {
  const ear = () => page.evaluate(() => { const v = window.xbnFixture.view; window.ear = { on: 0, say: null }; v.ondictate = (say) => { window.ear.on++; window.ear.say = say; return () => { window.ear.on--; }; }; });
  const say = async (w) => { await page.evaluate((x) => window.ear.say(x), w); await settle(); };
  const on = () => page.evaluate(() => window.ear.on);
  await ear();
  await load(talk({ dictate: true }));
  assert.equal(await on(), 0, 'nothing starts by itself');
  await page.locator('[aria-label=Dictate]').click();
  await say('check the exports');
  assert.equal(await page.locator('.cb-heard').textContent(), 'check the exports');
  assert.deepEqual(await events(), [], 'nothing while it is said');
  await page.locator('[aria-label="Cancel dictation"]').click();
  assert.equal(await on(), 0);
  assert.deepEqual(await events(), [], 'nor after ✕');
  await page.locator('[aria-label=Dictate]').click();
  await say('and tell finance');
  await page.locator('[aria-label="Use these words"]').click();
  assert.deepEqual(await events(), [['r.9', 'input', { value: 'and tell finance' }]]);
  assert.equal(await on(), 0);
  // the tile takes `dictate` back: the mic doesn't stay on unseen
  await load(talk({ dictate: true }));
  await page.locator('[aria-label=Dictate]').click();
  await page.evaluate(() => { const v = window.xbnFixture.view; delete v.find('r.9').p.dictate; v.requestUpdate(); });
  await settle();
  assert.equal(await on(), 0, 'no longer asked for: off');
  // the composer goes while it is heard: the mic with it, and the words
  await load(talk({ dictate: true }));
  await page.locator('[aria-label=Dictate]').click();
  await say('a secret');
  await load({ k: 'r', t: 'screen', p: { title: 'Elsewhere' }, c: [] });
  assert.equal(await on(), 0, 'a composer that left hears nothing');
  await load(talk({ dictate: true }));
  assert.equal(await page.locator('.cb-heard').count(), 0);
  assert.deepEqual(await events(), []);
});

test('a dock takes half of the screen at most, over the box; the transcript ends above it and comes back down', { skip }, async () => {
  const dock = (text) => ({ k: 'r.5', t: 'dock', p: { tone: 'warn' }, c: [{ k: 'r.5.0', t: 'approval', p: { title: 'Run a command', code: text,
    options: [{ id: 'yes', label: 'Approve', kind: 'allow_once' }, { id: 'no', label: 'Deny', kind: 'reject_once' }] }, e: ['choose'] }] });
  await load(talk({}, [dock('npm test')]));
  await settle();
  const small = await rect('xb-dock');
  assert.ok(small.height < 200);
  assert.ok(small.bottom <= (await rect('.cb')).top, 'over the box');
  assert.ok((await rect('[data-k="r.0.29"]')).bottom <= small.top, 'the last row above it');
  await load(talk({}, [dock(Array.from({ length: 60 }, (_, i) => `line ${i}`).join('\n'))]));
  await page.locator('.ap-code button').click();
  await settle();
  const big = await rect('xb-dock');
  assert.ok(big.height <= 844 / 2 + 1, `half at most (${big.height})`);
  const yes = await rect('.b-ans.r-primary'), no = await rect('.b-ans.r-destructive');
  assert.ok(yes.bottom <= big.bottom && yes.top > big.top, 'its answers in sight with all of the code open');
  assert.ok(yes.left > no.right, 'the likely one at the end of the row');
  assert.ok((await rect('[data-k="r.0.29"]')).bottom <= big.top);
  await page.locator('.b-ans.r-primary').click();
  assert.deepEqual((await events()).at(-1), ['r.5.0', 'choose', { id: 'yes', feedback: '' }]);
  await load(talk());
  await settle();
  const last = await rect('[data-k="r.0.29"]');
  assert.ok((await rect('.cb')).top - last.bottom < 40, 'the end again over the box');
});

test('an approval: eight lines and the rest by a tap, answers in rows of their own only where their words need it, the old one as it was', { skip }, async () => {
  await load('approval-looks');
  await settle();
  assert.equal(await page.locator('.appr2').count(), 2);
  assert.equal(await page.locator('.appr').count(), 1, 'without the new props the card of before');
  const at = (sel) => page.locator(sel).evaluateAll((l) => l.map((b) => [b.textContent.trim(), Math.round(b.getBoundingClientRect().top)]).sort((a, b) => a[1] - b[1]).map((x) => x[0]));
  assert.deepEqual(await at('.appr2:not(.settled) .b-ans'), ['Approve', 'Always allow writes in finance', 'Deny'], 'a column in the order given');
  assert.equal(await page.locator('.ap-code[cut]').count(), 0, 'three lines are not cut');
  await load('agent-dock');
  await settle();
  assert.equal(await page.locator('.ap-code[cut] .ap-more').textContent(), 'Show all 13 lines');
  const cut = (await rect('.ap-code pre')).height;
  await page.locator('.ap-code button').click();
  await settle();
  assert.ok((await rect('.ap-code pre')).height > cut);
  assert.equal(await page.locator('.ap-more').textContent(), 'Show less');
});

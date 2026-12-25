// A chat between people in the reference renderer (message rev 4, composer
// rev 4, D419; web/xb/render-people.js), driven in headless Chromium: what is
// drawn, and what the tile hears of a chip, a quote, a file, Try again, the
// menu a press opens, and the caret. Needs Playwright (PLAYWRIGHT_DIR), as
// xb-render.test.mjs; without it the tests skip.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { serve, playwright } from '../native/tools/shots.mjs';

const ROOT = new URL('..', import.meta.url).pathname;
const PEOPLE = JSON.parse(readFileSync(join(ROOT, 'native/fixtures/chat-people/expected.json'), 'utf8'));
delete PEOPLE.root.c[1].p.focus; // (its composer would take the caret at once; the last test is about that)
let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';

let srv; let browser; let p; let view; const errors = [];
before(async () => {
  if (skip) return;
  srv = await serve({});
  browser = await pw.chromium.launch();
  p = await (await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US' })).newPage();
  p.on('pageerror', (e) => errors.push(e.message));
  await p.goto(`http://127.0.0.1:${srv.address().port}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  view = p.locator('xb-view');
});
after(async () => { await browser?.close(); srv?.close(); });

const load = async (tree) => { await p.evaluate((t) => { window.xbnFixture.load(t); window.xbnFixture.events.length = 0; }, tree); };
const heard = () => p.evaluate(() => window.xbnFixture.events.splice(0).map(([k, type, payload]) => [k.split(':').pop(), type, payload]));
const msg = (id) => view.locator(`xb-message[data-k="r.0.0:${id}"]`);
const chat = (...c) => ({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'T', style: 'scroll' }, c: [{ k: 'r.0', t: 'transcript', c }] } });

test('one picture for a sender\'s messages in a row, by the last; the bubbles keep one line', { skip }, async () => {
  await load(PEOPLE);
  const at = await p.evaluate(() => [...document.querySelector('xb-view').shadowRoot.querySelectorAll('.m-person')].map((e) => [
    e.dataset.k.split(':').pop(), !!e.querySelector('.m-av'), Math.round(e.querySelector('.m-bubble').getBoundingClientRect().left)]));
  assert.deepEqual(at.map(([k, shown]) => [k, shown]), [['m1', true], ['m2', true], ['m4', false], ['m5', false], ['m6', true], ['m8', true], ['m9', true]]);
  assert.equal(new Set(at.map((x) => x[2])).size, 1, 'one line');
  const foot = await p.evaluate(() => {
    const b = document.querySelector('xb-view').shadowRoot.querySelector('xb-message[data-k="r.0.0:m8"] .m-bubble');
    return [b.getBoundingClientRect().bottom, b.querySelector('.m-av').getBoundingClientRect().bottom];
  });
  assert.equal(foot[0], foot[1], 'at the foot of the bubble, not of the reactions under it');
  assert.equal(await msg('m3').locator('.m-av').count(), 0, 'none by the person\'s own');
});

test('what a tap says: a reaction, a quote, a file, Try again', { skip }, async () => {
  await load(PEOPLE);
  const chips = msg('m4').locator('.m-react');
  assert.deepEqual(await chips.evaluateAll((xs) => xs.map((x) => [x.getAttribute('aria-label'), x.getAttribute('aria-pressed')])),
    [['🌱, 4, Chloé, Dara and Eoin', 'true'], ['❤️', 'false']]);
  await chips.nth(1).click();
  await msg('m8').locator('.m-quote').click();
  await msg('m6').locator('.m-file').nth(1).click();
  await msg('mine-16').locator('.m-retry').click();
  assert.deepEqual(await heard(), [['m4', 'react', { emoji: '❤️' }], ['m8', 'quote', {}], ['m6', 'file', { index: 1 }], ['mine-16', 'retry', {}]]);
  assert.deepEqual(await view.locator('.m-status').allInnerTexts().then((x) => x.map((s) => s.replace(/\s+/g, ' ').trim())),
    ['Read', 'Delivered', 'Sent', 'Not sent Try again', 'Sending…']);
});

test('menu="press": nothing by the message; a press opens reactions, Reply, the tile\'s items, a submenu, Select text', { skip }, async () => {
  await load(PEOPLE);
  const more = await msg('m9').locator('.m-more').boundingBox();
  assert.ok(more.width <= 1 && more.height <= 1, 'the ⋯ takes no room (a keyboard still finds it)');
  const press = () => msg('m9').locator('.m-bubble').click({ button: 'right' });
  const pop = view.locator('.pop');
  await press();
  assert.deepEqual((await pop.innerText()).split('\n').map((s) => s.trim()).filter(Boolean),
    ['👍', '❤️', '😂', '😮', '🙏', '🌱', 'Reply', 'Copy', 'Remind me', 'Select text']);
  await pop.getByText('Reply').click();
  await press();
  await pop.getByLabel('React 😮').click();
  await press();
  await pop.getByText('Remind me').click();
  await pop.getByText('Tomorrow').click();
  assert.deepEqual(await heard(), [['m9', 'reply', {}], ['m9', 'react', { emoji: '😮' }], ['m9.0.1.1', 'tap', {}]]);
  await press();
  await pop.getByText('Select text').click();
  assert.equal(await pop.count(), 0);
});

test('without anything of rev 4 a message is as it was; Reply is first in a ⋯ too', { skip }, async () => {
  const actions = (k) => ({ k: `${k}.0`, t: 'actions', c: [{ k: `${k}.0.0`, t: 'button', p: { label: 'Copy it' }, e: ['tap'] }] });
  await load(chat({ k: 'r.0.0:a', t: 'message', p: { text: 'plain' } }, { k: 'r.0.0:b', t: 'message', p: { text: 'with a menu' }, c: [actions('r.0.0:b')] },
    { k: 'r.0.0:c', t: 'message', p: { text: 'answered' }, e: ['reply'], c: [actions('r.0.0:c')] },
    { k: 'r.0.0:d', t: 'message', p: { text: 'nobody hears', emojis: ['👍'], reactions: [{ emoji: '👍', count: 0 }], status: 'read', avatar: {} } }));
  assert.equal(await msg('a').locator('.m-more').count(), 0);
  assert.equal(await msg('b').locator('.m-more:not(.away)').count(), 1);
  await msg('b').locator('.m-more').click();
  assert.equal((await view.locator('.pop').innerText()).trim(), 'Copy it');
  await view.locator('.ov-catch').click();
  await msg('c').locator('.m-more:not(.away)').click();
  assert.match(await view.locator('.pop').innerText(), /^Reply\s+Copy it\s+Select text$/);
  await view.locator('.ov-catch').click();
  assert.equal(await msg('d').locator('.m-more, .m-react, .m-status, .m-av').count(), 0);
});

test('the composer takes the caret for a new `focus`, and says when it has it', { skip }, async () => {
  const screen = (focus) => ({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'T', style: 'scroll' }, c: [
    { k: 'r.0', t: 'transcript', c: [] }, { k: 'r.1', t: 'composer', p: { value: '', ...(focus === undefined ? {} : { focus }) }, e: ['focus'] }] } });
  const has = () => p.evaluate(() => document.querySelector('xb-view').shadowRoot.activeElement?.tagName ?? null);
  const set = (focus) => p.evaluate((ops) => window.xbnFixture.view.apply({ op: 'patch', ops }), [['set', 'r.1', { focus }]]);
  const settle = () => p.evaluate(() => window.xbnFixture.view.updateComplete);
  await load(screen());
  assert.equal(await has(), null, 'no token: no caret');
  await set('1'); await settle();
  assert.equal(await has(), 'TEXTAREA');
  assert.deepEqual(await heard(), [['r.1', 'focus', { value: true }]]);
  await p.evaluate(() => document.querySelector('xb-view').shadowRoot.activeElement.blur());
  assert.deepEqual(await heard(), [['r.1', 'focus', { value: false }]]);
  assert.equal(await has(), null);
  await set('1'); await settle();
  assert.equal(await has(), null, 'the same value again: no');
  await set('2'); await settle();
  assert.equal(await has(), 'TEXTAREA');
  assert.deepEqual(errors, []);
});

// `field` rev 3 and `tokenfield` in the reference renderer (D419,
// web/xb/render-fields.js), driven as a person drives them in a headless
// Chromium. Skipped without Playwright (PLAYWRIGHT_DIR), as xb-render.test.mjs.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { serve, playwright } from '../native/tools/shots.mjs';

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

// one screen of these nodes; events() gives [key, type, payload] of what the tile heard
async function open(children) {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, timezoneId: 'UTC', locale: 'en-US', permissions: ['clipboard-read', 'clipboard-write'] });
  const p = await ctx.newPage();
  const errors = [];
  p.on('pageerror', (e) => errors.push(e.message));
  p.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
  await p.goto(`${base}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  await p.evaluate((c) => window.xbnFixture.load({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'T' }, c } }), children);
  let n = 1;
  return {
    p, errors,
    at: (k, sel) => p.locator(`xb-view [data-k="${k}"] ${sel}`),
    events: () => p.evaluate(() => window.xbnFixture.events.map((e) => [e[0], e[1], e[2]])),
    set: (k, props) => p.evaluate(([m]) => window.xbnFixture.apply(m), [{ op: 'patch', n: ++n, ops: [['set', k, props]] }]),
    done: async () => { assert.deepEqual(errors, []); await ctx.close(); },
  };
}
const E = ['input', 'change', 'submit', 'focus', 'suggestion'];
const T = ['input', 'add', 'remove', 'tap', 'focus'];
const caret = (l) => l.evaluate((el) => (el.getRootNode().activeElement === el ? [el.selectionStart, el.selectionEnd] : null));

test('focus: the first value, then each other one; where the caret goes', { skip }, async () => {
  const t = await open([{ k: 'a', t: 'field', p: { label: 'A', value: 'one' }, e: E },
    { k: 'b', t: 'field', p: { kind: 'multiline', value: '\n> quoted', focus: '1', caret: 'start' }, e: E }]);
  const a = t.at('a', 'input'), b = t.at('b', 'textarea');
  await assert.doesNotReject(t.p.waitForFunction(() => document.querySelector('xb-view').shadowRoot.activeElement?.localName === 'textarea'));
  assert.deepEqual(await caret(b), [0, 0]);
  await t.set('a', { focus: 'x', caret: 'all' });
  assert.deepEqual(await caret(a), [0, 3]);
  await b.focus();
  await t.set('a', { hint: 'a render that asks for nothing' });
  assert.equal(await caret(a), null);
  await t.set('a', { focus: '' });
  assert.equal(await caret(a), null);
  assert.deepEqual((await t.events()).filter((e) => e[1] === 'focus'), [['b', 'focus', { value: true }], ['b', 'focus', { value: false }],
    ['a', 'focus', { value: true }], ['a', 'focus', { value: false }], ['b', 'focus', { value: true }]]);
  await t.done();
});

test('writing: the marks, a list that goes on, a snippet at the caret, the limit', { skip }, async () => {
  const t = await open([{ k: 'm', t: 'field', p: { kind: 'multiline', plain: true, maxLines: 0, format: 'markdown', value: '' }, e: E,
    c: [{ k: 'tb', t: 'toolbar', c: [{ k: 'own', t: 'button', p: { label: 'Attach', icon: 'paperclip' }, e: ['tap'] }] }] },
  { k: 'l', t: 'field', p: { label: 'L', max: 5, value: '' }, e: E }]);
  const m = t.at('m', 'textarea');
  assert.equal(await t.at('m', '.ibar').count(), 0, 'no bar without the caret');
  await m.focus();
  await t.at('m', '[aria-label="Numbered list"]').click();
  await m.pressSequentially('one');
  await m.press('Enter');
  await t.at('m', '[aria-label="Bold"]').click();
  await m.pressSequentially('two');
  assert.equal(await t.at('m', '[aria-label="Bold"]').getAttribute('aria-pressed'), 'true');
  await t.at('m', '[aria-label="Bold"]').click();
  await m.press('Enter');
  await m.press('Enter');
  assert.equal(await m.inputValue(), '1. one\n2. **two**\n');
  assert.deepEqual((await t.events()).at(-1), ['m', 'input', { value: '1. one\n2. **two**\n' }]);
  await t.at('m', '[data-k="own"] button').click();
  assert.deepEqual((await t.events()).at(-1), ['own', 'tap', {}]);
  await m.evaluate((el) => el.setSelectionRange(0, 0));
  await m.press('Shift+End'); // "1. one" selected
  await t.set('m', { insert: { id: '1', text: 'Hi' } });
  assert.equal(await m.inputValue(), 'Hi\n2. **two**\n');
  assert.deepEqual((await t.events()).at(-1), ['m', 'input', { value: 'Hi\n2. **two**\n' }]);
  await t.set('m', { insert: { id: '1', text: 'Again' } });
  assert.equal(await m.inputValue(), 'Hi\n2. **two**\n', 'the id says when');

  const l = t.at('l', 'input');
  await l.fill('abcd');
  assert.equal(await t.at('l', '.f-count').innerText(), '4/5');
  await l.evaluate((el) => el.setSelectionRange(1, 1));
  await t.p.evaluate(() => navigator.clipboard.writeText('123456'));
  await l.press('ControlOrMeta+v');
  assert.equal(await l.inputValue(), 'a1bcd', 'what was put in is cut, not what stood there');
  assert.equal(await t.at('l', '.f-count').getAttribute('aria-label'), '5 of 5 characters, the limit');
  await t.done();
});

test('suggestions under a field: a choice sets the value and says which', { skip }, async () => {
  const t = await open([{ k: 'c', t: 'field', p: { label: 'City', value: '', clear: true, suggestions: [{ value: 'Lodz', label: 'Łódź' }, { value: 'London' }] }, e: E }]);
  const c = t.at('c', 'input');
  await c.focus();
  await c.pressSequentially('Lo');
  await t.at('c', '.sg').first().click();
  assert.deepEqual((await t.events()).slice(-3), [['c', 'input', { value: 'Lodz' }], ['c', 'change', { value: 'Lodz' }], ['c', 'suggestion', { value: 'Lodz' }]]);
  assert.equal(await c.inputValue(), 'Lodz');
  assert.equal(await t.at('c', '.sg').count(), 0, 'nothing more to offer');
  assert.notEqual(await caret(c), null, 'the caret stays');
  await t.at('c', '[aria-label="Clear text"]').click();
  assert.deepEqual((await t.events()).at(-1), ['c', 'input', { value: '' }]);
  await t.done();
});

test('tokens: typed, pasted, taken away by backspace, left half typed', { skip }, async () => {
  const people = [{ id: '1', text: 'Ada', detail: 'ada@x.org' }, { id: '2', text: 'Bob', detail: 'bob@y.org' }];
  const t = await open([{ k: 'f', t: 'field', p: { value: '' } },
    { k: 't', t: 'tokenfield', p: { label: 'To', kind: 'email', value: people, query: '', suggestions: [{ value: 'grace@n.org', label: 'Grace' }] }, e: T }]);
  const i = t.at('t', 'input'), f = t.at('f', 'input');
  const heard = async (type) => (await t.events()).filter((e) => e[1] === type).map((e) => e[2]);
  await i.focus();
  await i.pressSequentially('carol@z.org,');
  assert.deepEqual(await heard('add'), [{ text: 'carol@z.org' }]);
  assert.equal(await i.inputValue(), '');
  await t.p.evaluate(() => navigator.clipboard.writeText('Ada <ada@x.org>, bob@y.org; carol@z.org'));
  await i.press('ControlOrMeta+v');
  assert.deepEqual((await heard('add')).slice(1), [{ text: 'ada@x.org', name: 'Ada' }, { text: 'bob@y.org' }, { text: 'carol@z.org' }]);
  await i.pressSequentially('gr');
  await t.at('t', '.sg').click();
  assert.deepEqual((await heard('add')).at(-1), { text: 'Grace', value: 'grace@n.org' });
  await i.press('Backspace');
  assert.equal(await t.at('t', '.tok.on').innerText(), 'Bob', 'the last one is selected first');
  assert.equal(await t.at('t', '.tf-d').innerText(), 'bob@y.org');
  assert.deepEqual(await heard('remove'), []);
  await i.press('Backspace');
  assert.deepEqual(await heard('remove'), [{ id: '2' }]);
  await t.at('t', '.tk-w').first().click();
  assert.deepEqual(await heard('tap'), [{ id: '1' }]);
  await t.at('t', '[aria-label="Remove Ada"]').click();
  assert.deepEqual((await heard('remove')).at(-1), { id: '1' });
  await i.focus();
  await i.pressSequentially('dan');
  await f.focus();
  assert.equal(await i.inputValue(), 'dan', 'no address yet: kept');
  const before = (await heard('add')).length;
  await i.focus();
  await i.pressSequentially('@d.org');
  await f.focus();
  assert.deepEqual((await heard('add')).slice(before), [{ text: 'dan@d.org' }], 'an address when the field is left: added');
  assert.equal(await i.inputValue(), '');
  await t.done();
});

test('days and colours: bounds, the month in place', { skip }, async () => {
  const t = await open([{ k: 'd', t: 'field', p: { label: 'Day', kind: 'datetime', calendar: true, value: '', from: '2026-12-10T10:00', to: '2026-12-20T18:00' }, e: E },
    { k: 'w', t: 'field', p: { label: 'When', kind: 'datetime', value: '2026-12-25T14:30', to: '2026-12-31T00:00' }, e: E },
    { k: 'c', t: 'field', p: { label: 'Colour', kind: 'color', value: '#1F3DFF' }, e: E }]);
  assert.equal(await t.at('d', '.cal-d.on').count(), 0, 'no day that nobody chose');
  assert.equal(await t.at('d', '.cal-d:not(:disabled)').count(), 11);
  await t.at('d', '.cal-d:not(:disabled)').first().click();
  assert.deepEqual((await t.events()).slice(-2), [['d', 'input', { value: '2026-12-10T10:00' }], ['d', 'change', { value: '2026-12-10T10:00' }]], 'nine in the morning is before `from`');
  assert.equal(await t.at('w', 'input').getAttribute('max'), '2026-12-31T00:00');
  assert.equal(await t.at('w', 'input').inputValue(), '2026-12-25T14:30');
  assert.equal(await t.at('c', 'input').inputValue(), '#1f3dff');
  await t.done();
});

// Screens, menus and pickers in the Lit reference renderer (D419), driven in
// headless Chromium: what a person does, and what the tile hears. The rules
// behind it are hack/xb-controls-model.test.mjs's; the app's half is
// XbinUxSTests. Needs Playwright (PLAYWRIGHT_DIR), else the tests skip.
import { test, before, after } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { serve, playwright } from '../native/tools/shots.mjs';

let pw = null;
try { pw = playwright(); } catch { /* skipped below */ }
const skip = pw ? false : 'Playwright not found (set PLAYWRIGHT_DIR)';
let srv, browser, base;
before(async () => {
  if (!pw) return;
  srv = await serve();
  base = `http://127.0.0.1:${srv.address().port}`;
  browser = await pw.chromium.launch();
});
after(async () => { await browser?.close(); srv?.close(); });

const fixture = (name) => JSON.parse(readFileSync(new URL(`../native/fixtures/${name}/expected.json`, import.meta.url), 'utf8'));

// open(tree) → a page showing it, with what it sends
async function open(tree, opts = {}) {
  const ctx = await browser.newContext({ viewport: opts.viewport ?? { width: 390, height: 844 }, hasTouch: !!opts.touch, reducedMotion: 'reduce' });
  const p = await ctx.newPage();
  const errors = [];
  p.on('pageerror', (e) => errors.push(e.message));
  await p.goto(`${base}/vendor/xb/fixture.html`);
  await p.waitForFunction(() => window.xbnFixture);
  if (opts.now) await p.evaluate((t) => window.xbnFixture.now(t), opts.now);
  await p.evaluate((t) => window.xbnFixture.load(t), tree);
  const v = p.locator('xb-view');
  return {
    p, v,
    events: () => p.evaluate(() => window.xbnFixture.events.splice(0).map(([k, type, payload]) => [k, type, payload])),
    done: async () => { await ctx.close(); assert.deepEqual(errors, []); },
  };
}

test('chips: one is chosen and marked so, a tap chooses another; several toggle', { skip }, async () => {
  const s = await open(fixture('search-tokens'));
  assert.equal(await s.v.getByRole('radio', { name: 'Unread 12' }).getAttribute('aria-checked'), 'true');
  await s.v.getByRole('radio', { name: 'Unread 12' }).click(); // already chosen: nothing
  await s.v.getByRole('radio', { name: 'Flagged' }).click();
  assert.deepEqual(await s.events(), [['r.2', 'change', { value: 'flagged' }]]);
  // to the screen's edges, no card round them
  const box = await s.v.locator('.fchips').boundingBox();
  assert.deepEqual([box.x, box.width], [0, 390]);
  await s.done();

  const m = await open(fixture('picker-styles'));
  await m.v.getByRole('checkbox', { name: 'Urgent' }).first().click();
  await m.v.getByRole('checkbox', { name: 'Later' }).first().click();
  assert.deepEqual(await m.events(), [['r.1.0', 'select', { values: ['urgent', 'later', 'money'] }], ['r.1.0', 'select', { values: ['urgent', 'money'] }]]);
  await m.v.getByRole('checkbox', { name: 'Tuesday' }).click();
  await m.v.getByRole('radio', { name: 'All' }).click();
  assert.deepEqual(await m.events(), [['r.3.0', 'select', { values: [1, 2] }], ['r.2.0', 'change', { value: 'all' }]]);
  await m.done();
});

test('a sheet picker: sections, a search over many; several are reported once, on Done', { skip }, async () => {
  const s = await open(fixture('picker-styles'));
  await s.v.getByRole('button', { name: 'Folder: Invoices' }).click();
  const dialog = s.v.getByRole('dialog', { name: 'Folder' });
  assert.deepEqual(await dialog.locator('.sec-title').allTextContents(), ['Mailboxes', 'Folders']);
  await dialog.getByRole('searchbox').fill('weekend');
  assert.equal(await dialog.getByRole('radio').count(), 1);
  await dialog.getByRole('radio').click();
  assert.deepEqual(await s.events(), [['r.0.0', 'change', { value: 'lists' }]]);
  assert.equal(await dialog.count(), 0);

  await s.v.getByRole('button', { name: 'Labels: 3 chosen' }).click();
  const labels = s.v.getByRole('dialog', { name: 'Labels' });
  assert.equal(await labels.getByRole('searchbox').count(), 0); // five options
  await labels.getByRole('checkbox', { name: 'Money' }).click();
  await labels.getByRole('checkbox', { name: 'Waiting' }).click();
  assert.deepEqual(await s.events(), []);
  await labels.getByRole('button', { name: 'Done' }).click();
  assert.deepEqual(await s.events(), [['r.0.1', 'select', { values: ['private'] }]]);
  await s.v.getByRole('button', { name: 'Labels: Private' }).click();
  await labels.getByRole('button', { name: 'Done' }).click();
  assert.deepEqual(await s.events(), []); // nothing changed
  await s.done();
});

test('a menu whose tap is a button\'s: a press held opens it; choices and toggles in a menu are ticked', { skip }, async () => {
  const s = await open(fixture('menu-choices'));
  const send = s.v.locator('.bar').getByRole('button', { name: 'Send' });
  await send.click();
  assert.deepEqual(await s.events(), [['r.0.1', 'tap', {}]]);
  await send.click({ delay: 700 });
  await s.v.getByRole('menu').getByRole('button', { name: 'Tonight, 21:00' }).click();
  assert.deepEqual(await s.events(), [['r.0.1.0.0', 'tap', {}]]);

  const view = s.v.locator('.bar').getByRole('button', { name: 'View' });
  await view.click();
  const menu = s.v.getByRole('menu');
  assert.equal(await menu.getByRole('menuitemradio', { name: 'Sender' }).getAttribute('aria-checked'), 'true');
  await menu.getByRole('menuitemradio', { name: 'Date' }).click();
  await view.click();
  await menu.getByRole('menuitemcheckbox', { name: 'Files' }).click();
  await view.click();
  await menu.getByRole('menuitemcheckbox', { name: 'Threads' }).click();
  await view.click();
  await menu.getByRole('button', { name: 'Text size' }).click(); // style="menu": a submenu
  await menu.getByRole('menuitemradio', { name: 'Small' }).click();
  assert.deepEqual(await s.events(), [['r.0.0.0', 'change', { value: 'date' }], ['r.0.0.2', 'select', { values: ['from'] }],
    ['r.0.0.4', 'change', { value: true }], ['r.0.0.3', 'change', { value: 's' }]]);
  assert.equal(await s.v.getByRole('button', { name: 'Off' }).isDisabled(), true);
  await s.done();
});

test('shortcuts: the first enabled button on screen, not while a field is typed in without ⌘', { skip }, async () => {
  const b = (k, label, p = {}) => ({ k, t: 'button', p: { label, ...p }, e: ['tap'] });
  const s = await open({ v: 1, root: { k: 'r', t: 'fragment', c: [
    { k: 'r.0', t: 'screen', p: { title: 'T' }, c: [b('a', 'Reply', { shortcut: 'cmd+r' }), b('b', 'Reload', { shortcut: 'cmd+r' }),
      b('d', 'Delete', { shortcut: 'delete' }), b('x', 'Off', { shortcut: 'cmd+shift+d', disabled: true }), { k: 'f', t: 'field', p: { label: 'Note', value: 'hi' } }] },
    { k: 's', t: 'sheet', p: { open: false, title: 'S' }, e: ['dismiss'], c: [b('c', 'Send', { shortcut: 'cmd+r' })] }] } });
  await s.p.keyboard.press('Meta+r');
  await s.p.keyboard.press('Backspace');
  await s.p.keyboard.press('Meta+Shift+d');
  assert.deepEqual(await s.events(), [['a', 'tap', {}], ['d', 'tap', {}]]);
  await s.v.getByRole('textbox').focus();
  await s.p.keyboard.press('Backspace');
  await s.p.keyboard.press('Meta+r');
  assert.deepEqual((await s.events()).filter((e) => e[1] === 'tap'), [['a', 'tap', {}]]);
  // the sheet in front has the keys
  await s.p.evaluate(() => window.xbnFixture.apply({ op: 'patch', n: 2, ops: [['set', 's', { open: true }]] }));
  await s.p.keyboard.press('Meta+r');
  assert.deepEqual((await s.events()).filter((e) => e[1] === 'tap'), [['c', 'tap', {}]]);
  assert.equal(await s.v.getByRole('button', { name: 'Reply' }).getAttribute('aria-keyshortcuts'), 'Meta+R');
  await s.done();

  // a button on each page: the one in front has the keys
  const g = await open({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'T' }, c: [{ k: 'g', t: 'pager', p: { selected: 'b' }, c: [
    { k: 'g.0:a', t: 'stack', c: [b('g.0:a.0', 'One', { shortcut: 'cmd+r' })] }, { k: 'g.0:b', t: 'stack', c: [b('g.0:b.0', 'Two', { shortcut: 'cmd+r' })] }] }] } });
  await g.p.keyboard.press('Meta+r');
  assert.deepEqual(await g.events(), [['g.0:b.0', 'tap', {}]]);
  await g.done();
});

test('a pager: a swipe turns the page, only the neighbours are built, a wide table keeps its swipes', { skip }, async () => {
  const s = await open(fixture('pager-letters'));
  const built = () => s.p.evaluate(() => [...document.querySelector('xb-view').shadowRoot.querySelectorAll('.pgr-page')].flatMap((x, i) => (x.childElementCount ? [i] : [])));
  assert.deepEqual(await built(), [0, 1, 2]);
  const marks = s.v.getByRole('slider', { name: 'Page' });
  assert.equal(await marks.getAttribute('aria-valuetext'), '2 of 24');
  // the finger's swipe, as the scroll it makes
  await s.p.evaluate(() => { document.querySelector('xb-view').shadowRoot.querySelector('xb-pages').scrollBy({ left: 390, behavior: 'instant' }); });
  await s.p.waitForFunction(() => window.xbnFixture.events.length);
  assert.deepEqual(await s.events(), [['r.1', 'change', { key: 'm3' }]]);
  assert.deepEqual(await built(), [1, 2, 3]);
  assert.equal(await marks.getAttribute('aria-valuetext'), '3 of 24');
  // VoiceOver's adjustable, a keyboard's arrows
  await marks.focus();
  await s.p.keyboard.press('ArrowRight');
  assert.deepEqual(await s.events(), [['r.1', 'change', { key: 'm4' }]]);
  // the tile turns it
  await s.p.evaluate(() => window.xbnFixture.apply({ op: 'patch', n: 2, ops: [['set', 'r.1', { selected: 'm1' }]] }));
  await s.p.waitForFunction(() => document.querySelector('xb-view').shadowRoot.querySelector('xb-pages').scrollLeft === 0);
  assert.deepEqual(await built(), [0, 1]);
  assert.deepEqual(await s.events(), []); // its own turn is no event
  await s.done();

  const c = await open(fixture('pager-cards'));
  const track = c.v.locator('xb-pages').first();
  const h = (await track.boundingBox()).height;
  await c.v.locator('.pgr-marks.dots').first().click({ position: { x: 300, y: 10 } });
  assert.deepEqual(await c.events(), [['r.0', 'change', { key: 'wed' }]]);
  await c.p.waitForFunction((was) => document.querySelector('xb-view').shadowRoot.querySelector('xb-pages').getBoundingClientRect().height < was - 20, h); // as tall as Wednesday
  assert.equal(await c.v.locator('.pgr-marks').nth(2).getAttribute('class'), 'pgr-marks none');
  await c.done();
});

test('a pager under a line of chips has the rest of the screen, each page scrolling itself; beside anything else it is as tall as its page', { skip }, async () => {
  const pages = [{ k: 'a', t: 'list', p: { style: 'plain' }, c: Array.from({ length: 40 }, (_, i) => ({ k: `a${i}`, t: 'row', p: { title: `Row ${i}` } })) }, { k: 'b', t: 'text', p: { text: 'Two' } }];
  const screen = (first) => ({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'T' }, c: [first, { k: 'g', t: 'pager', p: { selected: 'a', dots: false }, c: pages }] } });
  const look = async (first) => { const s = await open(screen(first)); const r = await s.p.evaluate(() => {
    const root = document.querySelector('xb-view').shadowRoot, body = root.querySelector('.body'), page = root.querySelector('.pgr-page');
    return { fills: body.classList.contains('fills'), own: page.scrollHeight > page.clientHeight + 1, screen: body.scrollHeight > body.clientHeight + 1 };
  }); await s.done(); return r; };
  assert.deepEqual(await look({ k: 'c', t: 'picker', p: { style: 'chips', value: 'x', options: [{ value: 'x', label: 'X' }] } }), { fills: true, own: true, screen: false });
  assert.deepEqual(await look({ k: 'c', t: 'notice', p: { text: 'No' } }), { fills: false, own: false, screen: true });
});
test('a pager: a turn that stops on its way is no swipe back; a finger put on it is', { skip }, async () => {
  for (const [name, finger, want] of [['stops', false, ['wed']], ['stops, then goes on', false, ['wed']], ['a finger', true, ['wed', 'tue']]]) {
    const c = await open(fixture('pager-cards'));
    // a busy machine: the smooth scroll makes a tenth of its way and stands there longer than a swipe takes to rest
    await c.p.evaluate(([goesOn, finger]) => {
      const t = document.querySelector('xb-view').shadowRoot.querySelector('xb-pages');
      const real = t.scrollTo.bind(t);
      t.style.scrollSnapType = 'none';
      t.scrollTo = (o) => {
        if (o.behavior !== 'smooth') return real(o);
        t.scrollLeft += (o.left - t.scrollLeft) / 10;
        if (finger) t.dispatchEvent(new PointerEvent('pointerdown'));
        if (goesOn) setTimeout(() => real({ left: o.left, behavior: 'instant' }), 200);
      };
      window.pagerRest = () => { const p = t.children[t._front]; return Math.abs(t.scrollLeft - Math.min(t.at(t._front), t.scrollWidth - t.clientWidth)) <= 1 && !!p; };
    }, [name.endsWith('goes on'), finger]);
    await c.v.locator('.pgr-marks.dots').first().click({ position: { x: 300, y: 10 } });
    if (finger) await c.p.waitForFunction(() => window.xbnFixture.events.length === 2);
    else await c.p.waitForFunction(() => window.pagerRest());
    await c.p.waitForTimeout(320); // (two rests: nothing more is said)
    assert.deepEqual((await c.events()).map((e) => e[2].key), want, name);
    await c.done();
  }
});

test('search: its words, a token deleted by a Backspace, the caret put in; a sheet that holds; a banner', { skip }, async () => {
  const s = await open(fixture('search-tokens'));
  const field = s.v.getByRole('searchbox', { name: 'Search mail' });
  await s.p.waitForFunction(() => document.querySelector('xb-view').shadowRoot.activeElement?.type === 'search'); // searchFocus, a first value
  await field.press('Backspace');
  await s.v.getByRole('button', { name: 'Close' }).click();
  await s.v.getByRole('button', { name: 'You are offline' }).click();
  await s.v.getByRole('button', { name: 'Try now' }).click();
  assert.deepEqual(await s.events(), [['r', 'remove-token', { id: 'from-ada' }], ['r.3', 'dismiss', {}], ['r.3', 'tap', {}], ['r.3.0', 'tap', {}]]);
  await s.done();

  const h = await open(fixture('sheet-hold-fit'));
  await h.v.locator('.scrim').click({ position: { x: 20, y: 20 } });
  await h.v.getByRole('button', { name: 'Close' }).click();
  assert.deepEqual(await h.events(), [['r.1', 'attempt', {}], ['r.1', 'attempt', {}]]);
  assert.equal(await h.v.getByRole('dialog').count(), 1);
  assert.ok((await h.v.getByRole('dialog').boundingBox()).height < 420, 'as tall as what it holds');
  await h.done();
});

test('a timer ticks by itself, each second, read out with which way it runs', { skip }, async () => {
  const at = Date.now() + 63_000;
  const s = await open({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'T' }, c: [{ k: 't', t: 'time', p: { at, format: 'timer' } }] } });
  const t = s.v.getByRole('timer');
  const first = await t.textContent();
  assert.match(first, /^1:0[123]$/);
  await s.p.waitForFunction((w) => document.querySelector('xb-view').shadowRoot.querySelector('xb-ticker').textContent !== w, first);
  assert.match(await t.getAttribute('aria-label'), /^1 minute( \d seconds?)? left$/);
  await s.done();
});

test('a wide view\'s sidebar button is the sidebar, not a list', { skip }, async () => {
  const s = await open({ v: 1, root: { k: 'r', t: 'split', p: { columns: 'all' }, e: ['columns'], c: [
    { k: 'a', t: 'screen', p: { title: 'A' }, c: [] }, { k: 'b', t: 'screen', p: { title: 'B' }, c: [] }] } }, { viewport: { width: 1180, height: 820 } });
  const b = s.v.getByRole('button', { name: 'Sidebar' });
  const drawn = await b.locator('svg').innerHTML();
  const { ICON_SVG } = await import('../web/xb/render-icons.js');
  const norm = (x) => x.replace(/<!--.*?-->/g, '').replace(/><\/(rect|path|line)>/g, '/>').trim();
  assert.equal(norm(drawn), norm(ICON_SVG.sidebar));
  await b.click();
  assert.deepEqual(await s.events(), [['r', 'columns', { value: 'detail' }]]);
  await s.done();
});

test('a terminal alone in a scroll screen, or under a line of chips, takes the rest of it; beside anything else it is a box', { skip }, async () => {
  const shell = { k: 't', t: 'terminal', p: { src: 'pty', title: 'api' } }, chips = { k: 'c', t: 'picker', p: { style: 'chips', value: '1', options: [{ value: '1', label: 'api' }, { value: '2', label: 'api 2' }] } };
  const box = async (c) => {
    const s = await open({ v: 1, root: { k: 'r', t: 'screen', p: { title: 'api', style: 'scroll' }, c } });
    const b = await s.v.locator('xb-terminal').boundingBox(), bar = await s.v.locator('.term-bar').isVisible();
    await s.done();
    return [b.x, b.width, Math.round(b.y + b.height), bar];
  };
  assert.deepEqual(await box([shell]), [0, 390, 844, false], 'edge to edge, to the foot, no bar of its own');
  assert.deepEqual(await box([chips, shell]), [0, 390, 844, false]);
  const [x, , foot, bar] = await box([{ k: 'w', t: 'text', p: { text: 'Before you type' } }, shell]);
  assert.ok(x > 0 && foot < 600 && bar, 'a box among other things');
});

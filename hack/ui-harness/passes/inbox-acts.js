// hack/ui-harness/passes/inbox-acts.js — covers D423 on the web: the buttons
// a tile puts on its notification, against the real routes and a tile of the
// pass's own with a real backend (apps/mailbox: node, written into the
// workspace here), which keeps what it heard:
//   1. the popup of a row with buttons wears them; the page has nothing of
//      what they call; Archive there: the tile hears one request, as the
//      person, the popup and the row go, History says Archive;
//   2. a reply in the panel: a field in place, the list's keys stay out of
//      it, Esc closes it and keeps the words, Enter sends them as `text`;
//   3. a failure: the tile's status in xbind's words, the row still there,
//      unread, its buttons back; a second press runs again;
//   4. a slow tile: the working mark on the pressed button in two browsers,
//      no button to press meanwhile, the row gone from both when it ends;
//   5. a button that opens lands on the tile at its place and calls nothing;
//   6. a tile switched off: the refusal's words under the row;
//   7. /xbin/inbox shows the same; 390×844: the panel, a reply open.
// Screenshots inboxacts-*-<theme>.png.
const path = require('path');
const { URL, fs, sleep, log, THEME, login, closeCtx, sh, waitFor, openShell, usePersonalScreen, openTile, tileFrame, shot, checker } = require('../lib');

const WS = process.env.WS;
const TILE = 'apps/mailbox';
const CHIP = 'bx-shell .top button.chip.inbox';
const PANEL = 'bx-shell bx-inbox';
const SERVER = `const http = require('http');
const heard = [], waiting = [];
http.createServer((req, res) => {
  let body = '';
  req.on('data', (d) => { body += d; });
  req.on('end', () => {
    const done = (code, v) => { res.statusCode = code; res.setHeader('Content-Type', 'application/json'); res.end(JSON.stringify(v)); };
    if (req.url === '/heard') return done(200, heard);
    if (req.url === '/release') { waiting.splice(0).forEach((f) => f()); return done(200, {}); }
    heard.push({ method: req.method, url: req.url, body, user: req.headers['x-xbin-user'], from: req.headers['x-xbin-from'] });
    if (req.url.includes('/fail')) return done(500, { error: 'the words of the tile' });
    if (req.url.includes('/slow')) return waiting.push(() => done(200, {}));
    done(200, {});
  });
}).listen(process.env.XBIN_SOCKET);
`;
const PAGE = `<!doctype html><html><head><title>Mailbox</title></head><body><h1>Mailbox</h1><p id="at"></p>
<script type="module">const at = () => { document.getElementById('at').textContent = location.hash; }; addEventListener('hashchange', at); at();</script></body></html>
`;

const until = async (fn, label, timeout = 15000) => {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await Promise.resolve().then(fn).catch(() => null);
    if (v) return v;
    if (Date.now() > end) { log(`inboxActs: timed out: ${label}`); return null; }
    await sleep(100);
  }
};
const act = (id, label, p, more = {}) => ({ id, label, call: { path: p }, ...more });
const MAIL = (n) => [
  act('archive', 'Archive', `messages/${n}/archive`, { icon: 'archive', call: { path: `messages/${n}/archive`, body: { n } } }),
  act('reply', 'Reply…', `messages/${n}/reply`, { icon: 'reply', input: { placeholder: 'Your reply', button: 'Send' } }),
  act('delete', 'Delete', '', { icon: 'trash', destructive: true, call: { method: 'DELETE', path: `messages/${n}` } }),
  { id: 'thread', label: 'See the thread', open: `#thread=${n}` },
];

async function notify(page, body) {
  const f = await tileFrame(page, TILE);
  await f.waitForFunction(() => !!(window.xbin && window.xbin.fetch), null, { timeout: 20000, polling: 100 });
  return f.evaluate(async (b) => {
    const r = await window.xbin.fetch('/api/xbin/notify', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, { user: 'admin', ...body });
}
const heard = async (page) => (await tileFrame(page, TILE)).evaluate(async (t) => (await window.xbin.fetch(`/api/${t}/heard`)).json(), TILE);
const row = async (ctx, id) => ((await (await ctx.request.get(`${URL}/api/xbin/notifications?view=all&limit=500`)).json()).items || []).find((r) => r.id === id);
const drawn = async (page, host, id) => page.evaluate(([h, x]) => {
  const el = h === 'shell' ? document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox') : document.querySelector('bx-inbox');
  return el.testApi().drawn().find((d) => d.id === x) || null;
}, [host, id]);

async function inboxActs(browser) {
  const { check, done } = checker(`inboxacts-${THEME}`);
  if (!WS) throw new Error('inboxActs writes its tile into the workspace: run it through run.sh ($WS)');
  const dir = path.join(WS, TILE);
  fs.mkdirSync(path.join(dir, 'backend'), { recursive: true });
  fs.writeFileSync(path.join(dir, 'xbin.json'), JSON.stringify({ title: 'Mailbox', runtime: 'node' }));
  fs.writeFileSync(path.join(dir, 'backend', 'server.js'), SERVER);
  fs.writeFileSync(path.join(dir, 'index.html'), PAGE);
  const S = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const { ctx, page } = S;
  try {
    await until(async () => (await (await ctx.request.get(`${URL}/api/xbin/components`)).json()).some((c) => c.path === TILE), 'the tile is known');
    await openShell(page);
    await usePersonalScreen(page);
    await waitFor(page, (t) => t.inbox()?.state === 'ready', null, { label: 'the inbox read' });
    await ctx.request.post(`${URL}/api/xbin/notifications/dismiss`, { data: { all: true } });
    await openTile(page, TILE);
    await openTile(page, 'apps/offline'); // …and this one in front: a row of the mailbox pops up
    const front = async (p) => { await page.locator(`.card[data-path="${p}"] .head`).first().dispatchEvent('pointerdown', { button: 0, isPrimary: true, pointerId: 1 }); await page.mouse.up(); };
    await front('apps/offline');

    // ---- 1. the popup's buttons ----
    const n1 = await notify(page, { title: 'Ann: lunch on Friday?', body: 'The place by the canal, 12:30?', link: '#thread=1', collapseId: 'm-1', actions: MAIL(1) });
    const id1 = n1.body?.id;
    check(n1.status === 202 && !!id1, `the tile's notification with buttons is taken (${JSON.stringify(n1)})`);
    const pop = page.locator(`bx-shell bx-inbox-popups [data-pop="${id1}"]`);
    await until(async () => (await pop.locator('[data-act]').count()) === 4, 'the popup\'s buttons');
    check(JSON.stringify(await pop.locator('[data-act]').allInnerTexts()) === JSON.stringify(['Archive', 'Reply…', 'Delete', 'See the thread']), `its popup wears the four (${JSON.stringify(await pop.locator('[data-act]').allInnerTexts())})`);
    await shot(page, `inboxacts-popup-${THEME}`, { fullPage: false });
    const held = await sh(page, (t) => JSON.stringify(t.inbox() ? [...document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox').store.inbox.rows.values()] : []));
    check(held.includes('Archive') && !/messages\/|"call"|DELETE/.test(held), 'the page holds nothing of what a button calls');
    await pop.locator('[data-act="archive"]').click();
    check(!!(await until(async () => (await row(ctx, id1))?.state === 'resolved', 'archived')), 'Archive on the popup: the row is resolved');
    check(!!(await until(async () => (await pop.count()) === 0, 'popup gone')), '…and its popup is gone');
    const h1 = await heard(page);
    check(h1.length === 1 && h1[0].method === 'POST' && h1[0].url === '/messages/1/archive' && h1[0].body === '{"n":1}' && h1[0].user === 'admin' && h1[0].from === TILE, `the tile heard it once, as its own page, for the person (${JSON.stringify(h1)})`);

    // ---- 2. a reply in the panel ----
    const n2 = await notify(page, { title: 'Bo: the contract', body: 'Can you look before noon?', link: '#thread=2', collapseId: 'm-2', actions: MAIL(2) });
    const id2 = n2.body?.id;
    await notify(page, { title: 'Weekly digest', body: '12 letters', collapseId: 'digest' });
    await page.locator(CHIP).click();
    const r2 = page.locator(`${PANEL} .row[data-row="${id2}"]`);
    await r2.locator('[data-act]').first().waitFor();
    await shot(page, `inboxacts-panel-${THEME}`, { fullPage: false });
    await r2.locator('[data-act="reply"]').click();
    const box = r2.locator('textarea');
    await box.waitFor();
    check(await box.evaluate((el) => el.getRootNode().activeElement === el), 'Reply opens a field with the keyboard in it');
    await box.pressSequentially('Yes');
    for (const k of ['ArrowUp', 'ArrowDown', 'Delete', 'Backspace']) await box.press(k);
    check(await box.inputValue() === 'Ye' && (await row(ctx, id2)).state !== 'dismissed', `the list's keys stay out of it (${await box.inputValue()})`);
    await box.press('Escape');
    check(await page.locator(`${PANEL} .win`).count() === 1 && await box.count() === 0, 'Esc closes the field, not the panel');
    await r2.locator('[data-act="reply"]').click();
    check(await box.inputValue() === 'Ye', 'what was typed is still there');
    await box.fill('Yes, at 11.');
    await box.press('Shift+Enter');
    await box.pressSequentially('Al');
    await shot(page, `inboxacts-reply-${THEME}`, { fullPage: false });
    await box.press('Enter');
    check(!!(await until(async () => (await row(ctx, id2))?.state === 'resolved', 'replied')) && await until(async () => (await r2.count()) === 0, 'row gone'), 'Enter sends it: the row leaves the inbox');
    const h2 = (await heard(page)).at(-1);
    check(h2.url === '/messages/2/reply' && h2.body === JSON.stringify({ text: 'Yes, at 11.\nAl' }), `the words are the body's text (${JSON.stringify(h2)})`);
    await page.locator(`${PANEL} [data-history]`).click();
    const did = await until(async () => { const d = await drawn(page, 'shell', id2); return d?.did ? d.did : ''; }, 'history');
    check(did === 'Reply…', `History says which button settled it (${did})`);
    await page.locator(`${PANEL} [data-back]`).click();

    // ---- 3. a failure ----
    const id3 = (await notify(page, { title: 'Cy: invoice 88', body: 'Due today', collapseId: 'm-3', actions: [act('pay', 'Pay it', 'fail/pay'), act('archive', 'Archive', 'messages/3/archive', { icon: 'archive' })] })).body?.id;
    const r3 = page.locator(`${PANEL} .row[data-row="${id3}"]`);
    await r3.locator('[data-act="pay"]').click();
    const why = await until(async () => (await drawn(page, 'shell', id3))?.acts?.why, 'the failure said');
    check(why === 'mailbox answered 500.', `a failure says the tile's status, never its words (${why})`);
    const f3 = await row(ctx, id3);
    check(f3.state === 'unread' && f3.acted?.state === 'failed' && await r3.locator('[data-act="pay"]').isEnabled(), `the row is as it was, its buttons back (${f3.state}, ${JSON.stringify(f3.acted)})`);
    await shot(page, `inboxacts-failed-${THEME}`, { fullPage: false });
    await r3.locator('[data-act="pay"]').click();
    check(!!(await until(async () => (await heard(page)).filter((h) => h.url === '/fail/pay').length === 2, 'pressed again')), 'pressed again, it runs again');

    // ---- 4. a slow tile, seen in two browsers ----
    const T = await login(browser, 'admin', 'admin', { viewport: { width: 1100, height: 800 } });
    try {
      const id4 = (await notify(page, { title: 'Di: the big export', body: '4 GB', collapseId: 'm-4', actions: [act('go', 'Start it', 'slow/export'), act('later', 'Later', 'messages/4/later')] })).body?.id;
      await T.page.goto(`${URL}/xbin/inbox`);
      await until(async () => (await drawn(T.page, 'page', id4))?.acts?.ids.length === 2, 'the page\'s buttons');
      check(true, '/xbin/inbox shows the row with its buttons');
      const r4 = page.locator(`${PANEL} .row[data-row="${id4}"]`);
      await r4.locator('[data-act="go"]').click();
      const both = await until(async () => (await drawn(page, 'shell', id4))?.acts?.busy === 'go' && (await drawn(T.page, 'page', id4))?.acts?.busy === 'go', 'working in both');
      check(!!both, 'while it runs the button wears the working mark, in both browsers');
      check(await T.page.locator(`bx-inbox .row[data-row="${id4}"] [data-act="later"]`).isDisabled(), 'and no other can be pressed');
      await shot(T.page, `inboxacts-running-${THEME}`, { fullPage: false });
      await (await tileFrame(page, TILE)).evaluate(async (t) => { await window.xbin.fetch(`/api/${t}/release`, { method: 'POST' }); }, TILE);
      check(!!(await until(async () => !(await drawn(page, 'shell', id4)) && !(await drawn(T.page, 'page', id4)), 'gone in both')), 'done, the row leaves both');
      check((await heard(page)).filter((h) => h.url === '/slow/export').length === 1, 'the tile heard it once');
    } finally { await closeCtx(T.ctx, T.page); }

    // ---- 5. a button that opens ----
    const before = (await heard(page)).length;
    const id5 = (await notify(page, { title: 'Ed: photos', body: '8 pictures', link: '#thread=5', collapseId: 'm-5', actions: MAIL(5) })).body?.id;
    await page.locator(`${PANEL} .row[data-row="${id5}"] [data-act="thread"]`).click();
    check(!!(await until(async () => sh(page, (t, p) => t.frameFor(p)?.hash === 'thread=5', TILE), 'landed')), 'See the thread lands on the tile at its place');
    check((await heard(page)).length === before && (await row(ctx, id5)).opened > 0 && (await row(ctx, id5)).state === 'unread', 'it called nothing; the row is opened, and stands');

    // ---- 6. switched off ----
    await ctx.request.post(`${URL}/api/xbin/lifecycle`, { data: { component: TILE, state: 'disabled' } });
    if (!(await page.locator(`${PANEL} .win`).count())) await page.locator(CHIP).click();
    await page.locator(`${PANEL} .row[data-row="${id5}"] [data-act="archive"]`).click();
    const off = await until(async () => (await drawn(page, 'shell', id5))?.acts?.why, 'the refusal said');
    check(off === 'mailbox is switched off', `a tile switched off: said under the row (${off})`);
    await ctx.request.post(`${URL}/api/xbin/lifecycle`, { data: { component: TILE, state: 'enabled' } });
    const text = await page.locator(`${PANEL} .win`).innerText();
    check(!text.includes('·'), 'no "·" in the panel');

    // ---- 7. a phone ----
    const P = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, hasTouch: true });
    try {
      await P.page.goto(`${URL}/xbin/inbox`);
      const p5 = P.page.locator(`bx-inbox .row[data-row="${id5}"]`);
      await p5.locator('[data-act="reply"]').click();
      await p5.locator('textarea').fill('On my way, there in ten minutes.');
      const wide = await P.page.evaluate(() => document.documentElement.scrollWidth);
      check(wide <= 390, `390 px: nothing wider than the phone (${wide})`);
      const cut = await P.page.evaluate(() => [...document.querySelector('bx-inbox').shadowRoot.querySelectorAll('bx-inbox-acts')].flatMap((a) => [...a.renderRoot.querySelectorAll('button, a')]).filter((b) => b.scrollWidth > b.clientWidth + 1).map((b) => b.textContent.trim()));
      check(cut.length === 0, `no button's label is cut (${JSON.stringify(cut)})`);
      await shot(P.page, `inboxacts-390-${THEME}`, { fullPage: false });
    } finally { await closeCtx(P.ctx, P.page); }
  } finally { await closeCtx(ctx, page); }
  done();
}

module.exports = { inboxActs };

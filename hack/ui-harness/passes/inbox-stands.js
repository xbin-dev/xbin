// hack/ui-harness/passes/inbox-stands.js — what stands in front of a person
// (D438; docs/elements.md §The notification inbox), on the real routes, with
// two browsers of one person and a second person beside them. Parts:
//   rules   a tile's notifications: one that isn't quiet stands in both
//           browsers, whole and then a line, over a reload, the tile in front
//           or not; a quiet one doesn't, isn't counted, ends when it is opened;
//           opening one lands and leaves it; held back while its exact place
//           is on screen, not under a maximized window, in a hidden one, or
//           elsewhere in the tile; its × in one browser takes it from both; a
//           refused × brings it back; a new send stands again; done where its
//           sender says, and at its time; three, important first, and "N
//           more"; a press right after a line went lands on nothing; dragged
//           along its edge; a picture; the second person sees nothing
//   session a tile agent's permission request (the scripted agent): held back
//           while its transcript is on screen, there when the person leaves,
//           gone from both when it is answered by API
//   agent   the workspace agent's request (the real holder: sandboxes): held
//           back in the dock that shows it, standing beside the dock's other
//           views, gone when it is answered there, and when by API
// Pictures inbox-stands-*-<theme>.png.
const { URL, log, THEME, closeCtx, sh, fr, waitFor, openTile, tileFrame, shot, checker } = require('../lib');
const K = require('./inbox-kit');
const R = require('./wsagentpage');

const { until, notify, row, pops, has, pop, more, chipCount, shell } = K;
const A = 'apps/pinned', B = 'apps/leads', C = 'apps/offline';
const ids = (l) => l.map((p) => p.id);
const gone = (page, id, what) => until(async () => !(await has(page, id)), what);
const there = (page, id, what) => until(() => has(page, id), what);
const keep = (page, name) => shot(page, `inbox-stands-${name}-${THEME}`, { fullPage: false });
const setHash = async (page, p, h) => { await (await tileFrame(page, p)).evaluate((x) => { location.hash = x; }, h); await waitFor(page, (t, [p2, x]) => t.frameFor(p2)?.hash === x, [p, h], { label: `${p} at #${h}` }); };
// the moment after a line came or went is over: they take a press again
const still = (page) => page.evaluate(async () => {
  const el = document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox-popups');
  await Promise.all([...el.shadowRoot.querySelectorAll('.still')].flatMap((s) => s.getAnimations()).map((a) => a.finished.catch(() => {})));
});

async function rules(browser, check) {
  const S = await shell(browser), { ctx, page } = S;
  const T = await shell(browser), U = await shell(browser, { who: ['dev1', 'devpass123'] });
  const mine = async (body, tile = B) => { const n = await notify(page, tile, body); if (n.status !== 202 || !n.body?.id) throw new Error(`notify: ${JSON.stringify(n)}`); return n.body.id; };
  try {
    await K.clean(ctx);
    for (const p of [A, B, C]) await openTile(page, p);
    await K.toFront(page, B);
    const theirs = await chipCount(U.page);

    // ---- one that isn't quiet stands, in both; a quiet one doesn't ----
    const n1 = await mine({ title: 'Invoice 88 is due', body: 'Northwind waits for the payment.', link: '#invoice/88', collapseId: 'inv-88' }); // (its own window is the one in front)
    const i1 = await mine({ title: 'Contract expires today', body: 'Sign before 17:00.', link: '#lead/42', level: 'important' }, A);
    const q1 = await mine({ title: 'Index rebuilt', body: 'ready again', level: 'quiet', link: '#index' });
    for (const [P, who] of [[page, 'one browser'], [T.page, 'the other']]) {
      const l = await until(async () => { const v = await pops(P); return v.length === 2 && v; }, `both stand in ${who}`);
      check(JSON.stringify(ids(l)) === JSON.stringify([i1, n1]) && l.every((p) => p.whole), `${who}: both stand, whole, the important one first, one from the tile in front too (${JSON.stringify(l)})`);
    }
    await until(async () => (await K.ib(page, (i) => i.live())).some((r) => r.id === q1), 'the quiet one is in the list');
    const c1 = await K.counts(ctx);
    check(!(await has(page, q1)) && await chipCount(page) === 2 && c1.web === 2, `a quiet one is in the list, with no pop-up and not counted (${await chipCount(page)}, xbind's web ${c1.web})`);
    await keep(page, 'came');
    // the pointer on them in the second browser: whole there while they are lines in the first
    await still(T.page);
    await pop(T.page, n1).hover();
    await until(async () => (await pops(page)).every((p) => !p.whole), 'lines');
    check(ids(await pops(page)).length === 2, 'after a few seconds each is one line, and stands');
    check((await pops(T.page)).every((p) => p.whole), 'under the pointer they stay whole');
    await T.page.mouse.move(300, 700);
    await until(async () => (await pops(T.page)).every((p) => !p.whole), 'lines there too');
    await keep(page, 'lines');
    await page.reload();
    await waitFor(page, (t) => t?.inbox()?.state === 'ready', null, { timeout: 20000, label: 'reloaded' });
    const l2 = await until(async () => { const v = await pops(page); return v.length === 2 && v; }, 'over a reload');
    check(l2.every((p) => !p.whole), 'over a reload they stand, as lines');
    check((await pops(U.page)).length === 0 && await chipCount(U.page) === theirs && !(await K.rows(U.ctx)).some((r) => [n1, i1, q1].includes(r.id)), 'another person sees nothing of them');

    // ---- opening one lands and leaves it; held back at its place ----
    for (const p of [A, B, C]) await tileFrame(page, p);
    await still(page);
    await pop(page, i1).locator('a.open').click();
    await waitFor(page, (t, p) => t.frameFor(p)?.hash === 'lead/42', A, { label: 'landed' });
    const o1 = await until(async () => { const r = await row(ctx, i1); return r?.opened ? r : null; }, 'opened');
    check(o1.state === 'unread' && await chipCount(page) === 2, `opening one lands on its place and ends nothing: opened, still counted (${o1.state}, ${await chipCount(page)})`);
    await gone(page, i1, 'held back at its place');
    check(await has(T.page, i1) && await chipCount(page) === 2, 'its place on screen, its pop-up is held back here, not in the other browser');
    const seen = await mine({ title: 'Lead 42 was enriched', level: 'quiet', link: '#lead/42' }, A);
    const looked = await until(async () => { const r = await row(ctx, seen); return r?.state === 'read' && r; }, 'the quiet one read where it is');
    check(looked.via === 'web' && (await row(ctx, i1)).state === 'unread', 'a quiet one about what is on screen ends by being looked at; the other one doesn\'t');
    await setHash(page, A, 'lead/43');
    await there(page, i1, 'elsewhere in the tile');
    check(true, 'elsewhere in that tile, it stands again');
    await setHash(page, A, 'lead/42');
    await gone(page, i1, 'back at its place');
    await sh(page, (t, p) => t.maximize(`tile:${p}`), C);
    await there(page, i1, 'under a maximized window');
    check(true, 'its place under a maximized window isn\'t on screen: it stands');
    await keep(page, 'maximized');
    const bar = await page.locator(`.card[data-path="${C}"] .head`).first().boundingBox(), top = await pop(page, i1).boundingBox();
    check(top.y >= bar.y + bar.height, `the window's own title bar stays free (${Math.round(bar.y + bar.height)} → ${Math.round(top.y)})`);
    await sh(page, (t) => t.restoreWindow());
    await gone(page, i1, 'its window back');
    check((await row(ctx, i1)).state === 'unread', 'being looked at ended nothing');
    // the tile in a window of the top bar, put aside at the place
    await setHash(page, A, 'lead/1');
    await there(page, i1, 'elsewhere');
    await sh(page, (t, p) => t.flushSave().then(() => fetch('/api/xbin/prefs/layout')).then((r) => r.json()).then((l) => fetch('/api/xbin/prefs/layout', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ...l, side: { ...l.side, pins: [{ path: p }] } }) })), A);
    await page.reload();
    await waitFor(page, (t, p) => t?.inbox()?.state === 'ready' && t.pins.includes(p), A, { timeout: 20000, label: 'pinned' });
    await page.locator(`.pins [data-pin="${A}"]`).click();
    await waitFor(page, (t, p) => !!t.pinFrame(p)?.hash || !!t.pinFrame(p)?.shadowRoot?.querySelector('iframe'), A, { label: 'its window' });
    const P = await until(async () => { const h = await page.locator(`.pinw[data-pin-window="${A}"] iframe`).elementHandle(); const f = h && await h.contentFrame(); return f && await f.evaluate(() => !!window.xbin?.fetch) ? f : null; }, 'its page');
    await P.evaluate(() => { location.hash = 'lead/42'; });
    await gone(page, i1, 'at the place in a pinned tile\'s window');
    const beside = async () => { const [b, w] = [await page.locator(`${K.POPS} .stack`).boundingBox(), await page.locator(`.pinw[data-pin-window="${A}"]`).boundingBox()]; return b.x + b.width <= w.x && Math.round(w.x - b.x - b.width); };
    const at = await until(async () => { const d = await beside(); return d === 12 && d; }, '12 px beside it').catch(() => beside()); // (they get there in steps)
    check(at === 12, `the window open over the tab right where they stand: they stand beside it (${at} px)`);
    await keep(page, 'pinned');
    await page.locator(`.pins [data-pin="${A}"]`).click();
    await there(page, i1, 'that window hidden');
    await until(async () => { const b = await page.locator(`${K.POPS} .stack`).boundingBox(); return Math.round(b.x + b.width) === 1428; }, 'back at the edge');
    check(true, 'a pinned tile\'s window at the place holds it back while it is shown, and not once it is hidden');

    // ---- × in one browser, for the web everywhere ----
    await still(page);
    await pop(page, n1).locator('.x').click();
    await gone(T.page, n1, 'gone in the other browser');
    const d1 = await until(async () => { const r = await row(ctx, n1); return r?.state === 'dismissed' ? r : null; }, 'dismissed');
    await until(async () => await chipCount(page) === 1 && await chipCount(T.page) === 1, 'counted once less');
    check(d1.via === 'web' && d1.away?.web > 0 && !d1.away?.app, `its × puts it away on the web, in both browsers (${d1.state} ${d1.via} ${JSON.stringify(d1.away)})`);
    await page.reload();
    await waitFor(page, (t) => t?.inbox()?.state === 'ready', null, { timeout: 20000, label: 'reloaded' });
    await there(page, i1, 'the other one');
    check(!(await has(page, n1)), '…over a reload too');
    const again = await notify(page, B, { title: 'Invoice 88 is overdue', body: 'Second reminder.', link: '#invoice/88', collapseId: 'inv-88' });
    const back = await until(async () => (await pops(T.page)).find((p) => p.id === n1), 'sent again');
    check(again.body?.id === n1 && back.whole && back.title === 'Invoice 88 is overdue', `sent again, it stands again, whole (${JSON.stringify(back)})`);
    // refused: it is back
    const refuse = (r) => r.fulfill({ status: 500, json: { error: 'no' } });
    await ctx.route('**/api/xbin/notifications/dismiss', refuse);
    await still(page);
    await pop(page, n1).locator('.x').click();
    await until(async () => (await K.ib(page, (i) => i.calls)).filter((c) => c === 'POST /dismiss').length === 1 && has(page, n1), 'back after a refusal');
    check(await row(ctx, n1).then((r) => r.state) === 'unread', 'a × xbind refused: the pop-up is back');
    await ctx.unroute('**/api/xbin/notifications/dismiss', refuse);

    // ---- done where its sender says so; at its time ----
    await K.call(page, B, '/notify/resolve', { ref: 'inv-88' });
    await Promise.all([gone(page, n1, 'done here'), gone(T.page, n1, 'done there')]);
    check((await row(ctx, n1)).state === 'resolved', 'its sender says it is done: gone from both');
    const e1 = await mine({ title: 'The room is free until 14:00', expires: Math.floor(Date.now() / 1000) + 3 });
    await there(page, e1, 'one with an end');
    await Promise.all([gone(page, e1, 'its time is over'), gone(T.page, e1, 'there too')]);
    check((await row(ctx, e1)).state === 'expired', 'past its sender\'s time it goes by itself');
    // a quiet one ends by being opened
    await page.locator(K.CHIP).click();
    await page.locator(`${K.PANEL} .row .open[data-id="${q1}"]`).click();
    await until(async () => (await row(ctx, q1))?.state === 'read', 'the quiet one is read');
    check(true, 'a quiet one ends by being opened');

    await page.mouse.move(300, 700); // off them (the × just pressed went from under it: its word of leaving is lost to the page)
    // ---- three, important first, then the rest; a press after a line went; dragged ----
    const many = [];
    for (let i = 0; i < 4; i++) many.push(await mine({ title: `Lead ${i + 1} asks for a quote`, body: 'Answer today.', link: `#lead/9${i}`, ...(i === 0 ? { needs: true, collapseId: 'q0' } : {}) }));
    await until(async () => (await pops(page)).length === 3 && (await more(page)) === 2, 'three and two more');
    await until(async () => (await pops(page)).every((p) => !p.whole), 'all lines');
    const l3 = await pops(page);
    check(JSON.stringify(ids(l3)) === JSON.stringify([i1, many[0], many[3]]) && (await page.locator(`${K.POPS} [data-more-pops]`).innerText()).trim() === '2 more', `three at most: the important one, the one that waits, the newest; "2 more" (${JSON.stringify(l3.map((p) => p.title))})`);
    await keep(page, 'three');
    const shield = await page.evaluate(async () => {
      const el = document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox-popups'), xs = () => [...el.shadowRoot.querySelectorAll('.pop .x')];
      await Promise.all([...el.shadowRoot.querySelectorAll('.still')].flatMap((s) => s.getAnimations()).map((a) => a.finished.catch(() => {})));
      const r = xs()[0].getBoundingClientRect(), at = () => el.shadowRoot.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.closest('.x, .still')?.className;
      const before = at();
      xs()[1].click();
      await el.updateComplete;
      const during = at();
      await Promise.all([...el.shadowRoot.querySelectorAll('.still')].flatMap((s) => s.getAnimations()).map((a) => a.finished.catch(() => {})));
      return [before, during, at()];
    });
    check(JSON.stringify(shield) === JSON.stringify(['x', 'still', 'x']), `right after a line went, a press lands on nothing, and a moment later on what is there (${shield})`);
    await until(async () => (await row(ctx, many[0]))?.state === 'dismissed' && (await more(page)) === 1, 'the next one moved up');
    // along its edge
    await still(page);
    const from = await page.locator(`${K.POPS} .stack`).boundingBox(), openedBefore = (await row(ctx, many[3])).opened || 0;
    const [mx, my] = [from.x + 100, from.y + 45];
    await page.mouse.move(mx, my); await page.mouse.down(); await page.mouse.move(mx, my + 20, { steps: 2 }); await page.mouse.move(mx, my + 200, { steps: 4 }); await page.mouse.up();
    const to = await page.locator(`${K.POPS} .stack`).boundingBox();
    check(Math.abs(to.y - from.y - 200) <= 2 && Math.abs(to.x - from.x) <= 1 && (await K.rows(ctx)).filter((r) => many.includes(r.id)).every((r) => (r.opened || 0) === (r.id === many[3] ? openedBefore : 0)), `dragged down its edge it stays there, and opened nothing (${Math.round(from.y)} → ${Math.round(to.y)})`);
    await page.reload();
    await waitFor(page, (t) => t?.inbox()?.state === 'ready', null, { timeout: 20000, label: 'reloaded' });
    await until(async () => Math.abs((await page.locator(`${K.POPS} .stack`).boundingBox()).y - to.y) <= 2, 'still there');
    await page.setViewportSize({ width: 1440, height: 260 });
    await until(async () => { const b = await page.locator(`${K.POPS} .stack`).boundingBox(); return b.y + b.height <= 260; }, 'in a low window');
    check(true, 'it stays there over a reload, and in a low window still whole on screen');
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.locator(`${K.POPS} [data-more-pops]`).click();
    await page.locator(`${K.PANEL} .win`).waitFor();
    check(!(await page.locator(`${K.POPS} .stack`).isVisible()), '"N more" opens the list, which takes the pop-ups\' place');
    await page.keyboard.press('Escape');

    // ---- a picture; the second person can't have it ----
    await K.clean(ctx);
    const pic = await (await tileFrame(page, B)).evaluate(() => { const c = document.createElement('canvas'); c.width = c.height = 200; const g = c.getContext('2d'); g.fillStyle = '#9BC'; g.fillRect(0, 0, 200, 200); g.fillStyle = '#EC9'; g.beginPath(); g.arc(100, 80, 40, 0, 7); g.fill(); g.fillStyle = '#457'; g.beginPath(); g.arc(100, 210, 80, 0, 7); g.fill(); return c.toDataURL('image/png'); });
    const p1 = await mine({ title: 'Lunch on Friday?', body: 'The place by the canal, 12:30?', link: '#m=1', needs: true, collapseId: 'm-1', picture: pic, person: { name: 'Ann Smith' } });
    const p2 = await mine({ title: 'Movement at the gate', link: '#cam=2', picture: pic });
    await until(async () => (await pops(page)).length === 2, 'both');
    const look = (id) => pop(page, id).locator('.pic').evaluate(async (e) => { const i = e.querySelector('img'); await i.decode(); const r = e.getBoundingClientRect(); return { src: i.getAttribute('src'), w: Math.round(r.width), h: Math.round(r.height), round: getComputedStyle(e).borderRadius === '50%', drawn: i.naturalWidth > 0, alt: i.alt }; });
    const [v1, v2] = [await look(p1), await look(p2)];
    check(v1.src === `/api/xbin/notifications/${p1}/picture?c=1` && v1.drawn && v1.round && v1.w === 40 && v1.h === 40 && v1.alt === 'Ann Smith' && (await pop(page, p1).innerText()).includes('Ann Smith'), `the picture of whom it is from: xbind's, round, with the name (${JSON.stringify(v1)})`);
    check(v2.drawn && !v2.round, `one that shows nobody is square (${JSON.stringify(v2)})`);
    check((await U.ctx.request.get(URL + v1.src)).status() === 404 && (await pops(U.page)).length === 0, 'the other person can\'t have it');
    await keep(page, 'picture');

    // ---- a phone ----
    const M = await shell(browser, { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
    try {
      await until(async () => (await pops(M.page)).length === 2, 'on a phone\'s width');
      const g = await M.page.evaluate(() => { const el = document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox-popups'), s = el.shadowRoot.querySelector('.stack').getBoundingClientRect(); return { l: s.left, r: innerWidth - s.right, h: s.height, wide: document.documentElement.scrollWidth, x: [...el.shadowRoot.querySelectorAll('.x')].map((b) => { const r = b.getBoundingClientRect(); return Math.min(r.width, r.height); }) }; });
      check(g.l >= 0 && g.r >= 0 && g.wide <= 390 && g.h <= 80 && Math.round(Math.min(...g.x)) >= 36, `390 px: the same lines, the phone's width, room for a finger (${JSON.stringify(g)})`);
      await still(M.page);
      await pop(M.page, p2).locator('.x').tap();
      await gone(page, p2, 'put away on a phone\'s browser');
      check(!!(await row(ctx, p2)).away?.web, 'a phone\'s browser is the web');
      await keep(M.page, 'phone');
    } finally { await closeCtx(M.ctx, M.page); }
  } finally {
    await K.clean(ctx);
    for (const X of [T, U, S]) await closeCtx(X.ctx, X.page);
  }
}

// ---- a tile agent's permission request ----
async function session(browser, check, skip) {
  if (process.env.HARNESS_ISOLATE === '1') { skip('a tile agent\'s request: the scripted agent (XBIN_AGENT_FAKE, a host path) runs unisolated'); return; }
  const TILE = 'apps/crawler', S = await shell(browser, { viewport: { width: 1500, height: 1400 } }), { ctx, page } = S, T = await shell(browser);
  const end = async () => { for (const s of await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`); };
  try {
    await end();
    await K.clean(ctx);
    await openTile(page, TILE);
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f) => f.newAgent());
    await waitFor(page, (t) => t.frameFor('apps/crawler')?.testApi().agent()?.provider !== undefined, null, { label: 'providers' });
    await fr(page, TILE, (f) => f.agent().setProvider('fake'));
    await fr(page, TILE, (f) => f.agent().send('perm please'));
    await waitFor(page, (t) => t.frameFor('apps/crawler')?.testApi().agent()?.status === 'waiting_permission', null, { label: 'it waits' });
    // its window whole on screen: where it stands follows its card, and the card the layout both browsers share
    await until(() => page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => { el.scrollIntoView({ block: 'start' }); const r = el.querySelector('bx-frame').shadowRoot.querySelector('bx-agent')?.getBoundingClientRect(); return !!r && r.top > 40 && r.bottom < innerHeight && r.right < innerWidth; }), 'its window in view');
    const { sid, pid } = await fr(page, TILE, (f) => ({ sid: f.agent().sessionId, pid: f.agent().pending[0].pid }));
    const r = await until(async () => (await K.rows(ctx)).find((x) => x.kind === 'agent.permission' && x.state === 'unread'), 'its notification');
    check(r.link === `agent/${sid}` && r.needs && r.level === 'important', `a permission request is told as important, and waits (${r.link}, ${r.level})`);
    await there(T.page, r.id, 'in the other browser');
    await until(async () => (await sh(page, (t) => t.inboxPopups().held)).includes(r.id), 'held back beside its card');
    check(!(await has(page, r.id)) && await chipCount(page) === 1, 'the transcript that asks is on screen: no pop-up over it, and it is counted');
    await fr(page, TILE, (f) => f.closeTerminal());
    await there(page, r.id, 'the person left');
    check((await row(ctx, r.id)).state === 'unread', 'the person leaves with it undone: it stands');
    const a = await ctx.request.post(`${URL}/api/xbin/term/sessions/${sid}/permissions/${pid}`, { data: { decision: 'allow_once' } });
    if (!a.ok()) throw new Error(`the answer: ${a.status()} ${await a.text()}`);
    await Promise.all([gone(page, r.id, 'answered'), gone(T.page, r.id, 'answered there')]);
    check(a.ok() && (await row(ctx, r.id)).state === 'resolved', `answered by API: done, gone from both (${a.status()} ${(await row(ctx, r.id)).state})`);
  } finally {
    await end().catch(() => {});
    await fr(page, TILE, (f) => f.closeTerminal()).catch(() => {});
    await sh(page, (t, p) => t.closeTile(p), TILE).catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.request.delete(`${URL}/api/xbin/prefs/${encodeURIComponent(`term:${TILE.replace(/\//g, ':')}`)}`).catch(() => {});
    await closeCtx(T.ctx, T.page);
    await closeCtx(ctx, page);
  }
}

// ---- the workspace agent's request, answered in its dock and by API ----
async function agent(browser, check, skip) {
  const why = R.noHolder();
  if (why) { skip(`the workspace agent's request: ${why}`); return; }
  const S = await shell(browser, { viewport: { width: 1600, height: 1000 } }), { ctx, page } = S, call = R.caller(ctx), found = await R.snapshot(call);
  let T = null;
  try {
    if ((await R.shipped(call)) !== R.AGENT) { skip(`this xbind ships no ${R.AGENT}`); return; }
    await R.connectModel(call);
    await R.agentOn(call);
    await R.nothingWaits(call);
    await R.noteTile(call);
    await K.clean(ctx);
    T = await shell(browser);
    await openTile(T.page, A);
    const dock = 'bx-shell bx-agent-dock', chip = page.locator('bx-shell button.chip.agent');
    await page.reload();
    await waitFor(page, (t) => t?.inbox()?.state === 'ready', null, { timeout: 20000, label: 'reloaded' });
    await chip.click();
    const f = await R.agentFrame(page, dock);
    await R.pickMain(f);
    const ask = async (n) => {
      await R.say(f, `Set the note.\nws: tile_call {"tile":"${R.NOTE}","method":"PUT","path":"/note","body":"\\"stands ${n}\\"","why":"set the note"}`);
      const req = await until(async () => (((await call('GET', '/delegate/requests')).data || {}).requests || []).find((r) => r.state === 'pending'), 'the request');
      const r = await until(async () => (await K.rows(ctx)).find((x) => x.link === `xbin/agent#r=${req.id}` && x.state === 'unread'), 'its notification');
      await there(T.page, r.id, 'in the other browser');
      return { req, id: r.id };
    };
    const held = (id) => until(async () => (await sh(page, (t) => t.inboxPopups().held)).includes(id), 'held back');
    const one = await ask('one');
    await held(one.id);
    check(!(await has(page, one.id)) && await has(T.page, one.id), 'the dock shows the approval: no pop-up beside it; in the other browser it stands');
    // the dock's other things aren't its place
    await page.evaluate((d) => { document.querySelector('bx-shell').shadowRoot.querySelector(d).show('prefs'); }, 'bx-agent-dock');
    await there(page, one.id, 'the dock on something else');
    const [box, d] = [await page.locator(`${K.POPS} .stack`).boundingBox(), await page.locator(dock).boundingBox()];
    check(box.x + box.width <= d.x, `it stands beside the dock, never over it (${Math.round(box.x + box.width)} ≤ ${Math.round(d.x)})`);
    await keep(page, 'dock');
    await page.evaluate((d) => { document.querySelector('bx-shell').shadowRoot.querySelector(d).show('chat'); }, 'bx-agent-dock');
    await held(one.id);
    // a phone, where the dock is the page: nothing else over what it asks
    const other = (await notify(T.page, A, { title: 'Invoice 88 is due', link: '#invoice/88' })).body.id;
    await there(page, other, 'another one, beside the dock');
    await page.setViewportSize({ width: 390, height: 844 });
    await until(async () => (await pops(page)).length === 0 && !(await page.locator(`${K.POPS} .stack`).count()), 'none over an approval that fills a phone');
    await chip.click();
    await until(async () => (await pops(page)).length === 2, 'the dock closed: both');
    check(true, 'on a phone nothing stands over the dock while it asks for a decision; closed, both are there');
    await page.setViewportSize({ width: 1600, height: 1000 });
    await chip.click();
    await held(one.id);
    // allowed in the dock
    const allow = page.locator(`${dock} bx-agent-foot button[data-allow]`);
    await until(async () => (await allow.getAttribute('aria-disabled')) === 'false' && await allow.isEnabled(), 'Allow armed', 60000);
    await allow.click();
    await gone(T.page, one.id, 'answered in the dock');
    check((await until(async () => { const r = await row(ctx, one.id); return r.state === 'resolved' && r; }, 'done')).state === 'resolved', 'allowed in the dock: done, gone from the other browser');
    await until(async () => (await f.evaluate(() => !document.querySelector('bx-chat-composer[busy]') && !globalThis.wsAgentPage.testApi().updating)), 'its turn ended', 90000);
    // denied by API, the dock closed
    const two = await ask('two');
    await chip.click();
    await there(page, two.id, 'the dock closed');
    await call('POST', `/delegate/requests/${two.req.id}/deny`, {});
    await Promise.all([gone(page, two.id, 'denied'), gone(T.page, two.id, 'denied there')]);
    check((await row(ctx, two.id)).state === 'resolved', 'the dock closed, it stands; denied by API it is done, gone from both');
  } finally {
    await R.nothingWaits(call).catch(() => {});
    if (T) await closeCtx(T.ctx, T.page);
    await closeCtx(ctx, page);
    await R.putBackChecked(browser, found, check);
  }
}

const PARTS = { rules, session, agent };
async function inboxStands(browser) {
  const part = process.env.HARNESS_PART, { check, skip, done } = checker(`inbox-stands-${part ? `${part}-` : ''}${THEME}`);
  for (const [name, fn] of Object.entries(PARTS)) if (!part || part === name) await fn(browser, check, skip);
  log('inbox-stands: done');
  done();
}

module.exports = { inboxStands };

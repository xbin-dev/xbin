// hack/ui-harness/passes/inbox.js — covers D347's web inbox: xbind's
// <bx-inbox> (/vendor/bx-inbox.js) hooked by the shell (shell/shell-inbox.js)
// and /xbin/inbox, against the real routes (a tile's own page notifies its
// person: POST /api/xbin/notify from the frame):
//   1. a tile notifies → the chip counts it and a short popup is raised (a
//      row from the tile in front raises none); a collapse counts sends;
//   2. opening the row lands on its tile at the link's fragment, the panel
//      closes, the row is opened (on the server) and stands: counted (D438);
//   3. a second browser of the same person: an important row's popup stays
//      in both (past the short popup's time), opened in the second it stays
//      in the first, dismissed there it closes and the count drops;
//   4. dismiss one (gone, in History as Dismissed), History, Restore (back,
//      unread); dismissing a source, Undo;
//   5. quiet raises nothing and isn't counted;
//   6. filters: Unread, Needs you, Important, a source;
//   7. the keyboard: the chip's panel takes focus, ↓ moves, Delete
//      dismisses, Enter opens, Esc closes with focus back on the chip;
//   8. Settings › Notifications: xbind's rows joined with the shell's
//      Dismissed row; a source capped Quiet (the next row from it quiet,
//      uncounted), Unmute; quiet hours stored and said not to act yet;
//   9. the Agent tab tells xbind what was seen: a turn of the scripted agent
//      ends while its transcript is on screen → the session's row is read
//      (unisolated: the scripted agent is a host path);
//  10. /xbin/inbox lists the rows and opens one into the workspace;
//  11. 390×844: the panel is the page under the top bar;
//  12. an older xbind: /vendor/bx-inbox.js missing → no chip; the routes
//      missing (404) → no chip;
//  13–18. (inbox-places.js) a row opens its exact place — the workspace
//      agent's conversation, a scheduled job; a tile agent's notify_user row
//      under its tile; the phone top bar at 320–430 px; the one alert that
//      points a shell without the chip to /xbin/inbox; a row of a tile
//      switched off, and of one deleted (D351): kept, marked, never a 404.
// Screenshots inbox-*-<theme>.png; INBOX_SHOTS=<dir> also writes the review
// set there (1440×900 and 2560×1440 at 1.5×, dark and light: empty, one
// row, a hundred rows in several groups, sticky popups, history, the
// settings section, 390×844).
const path = require('path');
const { URL, OUT, fs, sleep, log, THEME, login, closeCtx, sh, fr, waitFor, openShell, usePersonalScreen, openTile, tileFrame, shot, checker } = require('../lib');
const places = require('./inbox-places');

const A = 'apps/pinned', B = 'apps/leads', C = 'apps/offline';
const CHIP = 'bx-shell .top button.chip.inbox';
const PANEL = 'bx-shell bx-inbox';
const ib = (page, fn, arg) => sh(page, (t, a) => new Function('i', 'arg', `return (${a.f})(i, arg)`)(t.inbox(), a.arg), { f: fn.toString(), arg: arg ?? null });
const pops = (page) => sh(page, (t) => t.inboxPopups()?.shown() ?? []);
const chipCount = async (page) => { const c = page.locator(`${CHIP} [data-inbox-count]`); return (await c.count()) ? Number((await c.innerText()).trim()) : 0; };
async function until(fn, label, timeout = 10000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}
const soft = (p) => p.then((v) => v, () => null);

// notify(page, tile, body): the tile's own page notifies its person (a frontend's POST /notify)
async function notify(page, tile, body) {
  const f = await tileFrame(page, tile);
  // its page's client first (a fresh instance builds and loads the tile while the pass goes on); polled, not on
  // animation frames: a frame below the fold gets none
  await f.waitForFunction(() => !!(window.xbin && window.xbin.fetch), null, { timeout: 20000, polling: 100 });
  return f.evaluate(async (b) => {
    const r = await window.xbin.fetch('/api/xbin/notify', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return { status: r.status, body: await r.json().catch(() => null) };
  }, { user: 'admin', ...body });
}
// rows(ctx, q): the person's rows on the server
async function rows(ctx, q = 'view=all&limit=500') {
  const r = await ctx.request.get(`${URL}/api/xbin/notifications?${q}`);
  return r.ok() ? (await r.json()).items || [] : [];
}
const row = async (ctx, id) => (await rows(ctx)).find((x) => x.id === id) || null;
const clean = (ctx) => ctx.request.post(`${URL}/api/xbin/notifications/dismiss`, { data: { all: true } });

async function shell(browser, opts = {}) {
  const S = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 }, ...opts });
  await openShell(S.page);
  await usePersonalScreen(S.page);
  await waitFor(S.page, (t) => t.inboxChip !== 'loading', null, { timeout: 15000, label: 'the inbox chip decided' });
  return S;
}

async function flow(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  try {
    await clean(ctx);
    await ctx.request.put(`${URL}/api/xbin/notifications/prefs`, { data: {} });
    check(await sh(page, (t) => t.inboxChip) === 'shown' && await page.locator(CHIP).count() === 1, 'the top bar has the inbox chip');
    await waitFor(page, (t) => t.inbox()?.state === 'ready', null, { label: 'the inbox read' });
    for (const p of [A, B, C]) await openTile(page, p);
    // C in front (its title bar pressed): A's and B's rows are from elsewhere
    const toFront = async (p) => { await page.locator(`.card[data-path="${p}"] .head`).first().dispatchEvent('pointerdown', { button: 0, isPrimary: true, pointerId: 1 }); await page.mouse.up(); };
    await toFront(C);

    // ---- 1. a tile notifies: the count and a short popup ----
    const before = await chipCount(page);
    const n1 = await notify(page, A, { title: 'Lead assigned to you', body: 'Acme Corp, 40 seats', link: '#lead/42', group: { key: 'lead=42', title: 'Acme Corp' }, collapseId: 'lead-42' });
    check(n1.status === 202 && n1.body?.id, `the tile's notify made a row (${JSON.stringify(n1)})`);
    const id1 = n1.body?.id;
    const counted = await soft(until(async () => (await chipCount(page)) === before + 1, 'the chip counts it'));
    check(!!counted, `the chip counts the new row (${before} → ${await chipCount(page)})`);
    const p1 = await soft(until(async () => (await pops(page)).find((p) => p.id === id1), 'its popup'));
    check(p1 && !p1.sticky, `a normal row raises a short popup (${JSON.stringify(p1)})`);
    await shot(page, `inbox-popup-${THEME}`, { fullPage: false });
    // a row from the tile in front: counted, no popup
    const nC = await notify(page, C, { title: 'Crawl finished', body: 'C is in front' });
    await soft(until(async () => (await ib(page, (i) => i.live())).some((r) => r.id === nC.body?.id), 'C row read by the page'));
    await sleep(300);
    const pc = (await pops(page)).find((p) => p.id === nC.body?.id);
    check(!!nC.body?.id && !pc, `a normal row from the tile in front raises no popup (${JSON.stringify(await pops(page))})`);
    // a collapse: the same collapseId takes the row over, its count chip
    const k0 = (await row(ctx, id1))?.count || 0;
    await notify(page, A, { title: 'Lead assigned to you', body: 'Acme Corp, 45 seats now', link: '#lead/42', group: { key: 'lead=42', title: 'Acme Corp' }, collapseId: 'lead-42' });
    const col = await soft(until(async () => { const r = await row(ctx, id1); return r && r.count === k0 + 1 ? r : null; }, 'collapsed'));
    check(col && col.body.includes('45'), `a send with the same collapseId takes the row over (count ${k0} → ${col?.count})`);

    // ---- 2. open it: the tile, at the fragment; opened, and it stands (D438) ----
    const closedCount = await chipCount(page);
    await page.locator(CHIP).click();
    await page.locator(`${PANEL} .win`).waitFor();
    const drawnN = await soft(until(async () => (await page.locator(`${PANEL} .row .open[data-id="${id1}"] .n`).count()) === 1, 'count chip'));
    check(!!drawnN && (await page.locator(`${PANEL} .row .open[data-id="${id1}"] .n`).innerText()).trim() === String(k0 + 1), `the row wears a count chip: ${k0 + 1} sends`);
    await sleep(300);
    check(closedCount > 0 && await chipCount(page) === closedCount, `opening the panel does not clear the count (${closedCount} → ${await chipCount(page)})`);
    await shot(page, `inbox-panel-${THEME}`, { fullPage: false });
    const unread0 = await chipCount(page);
    await page.locator(`${PANEL} .row .open[data-id="${id1}"]`).click();
    const landed = await soft(waitFor(page, (t, p) => t.frameFor(p)?.hash === 'lead/42', A, { timeout: 10000, label: 'landed' }).then(() => true));
    check(!!landed, `opening the row lands on ${A} at #lead/42 (${await sh(page, (t, p) => t.frameFor(p)?.hash, A)})`);
    check(await page.locator(`${PANEL} .win`).count() === 0, 'the panel closed');
    const r1 = await soft(until(async () => { const r = await row(ctx, id1); return r && r.opened ? r : null; }, 'opened on the server'));
    check(r1?.state === 'unread', `the row is opened on the server, and stands (${r1?.state}, opened ${r1?.opened})`);
    check(await chipCount(page) === unread0, `opening it moves no count (${unread0} → ${await chipCount(page)})`);
    check(await sh(page, (t) => t.routeMessage) == null, 'no "can\'t be shown" strip');

    // ---- 3. a second browser: an important row stays in both; read there, gone here ----
    const T = await shell(browser);
    try {
      const nI = await notify(page, B, { title: 'Contract expires today', body: 'Sign before 17:00', link: '#contract/9', level: 'important' });
      const idI = nI.body?.id;
      check(nI.body?.level === 'important', `the important row is stored important (${JSON.stringify(nI.body)})`);
      const both = await soft(until(async () => (await pops(page)).some((p) => p.id === idI && p.sticky) && (await pops(T.page)).some((p) => p.id === idI && p.sticky), 'sticky in both'));
      check(!!both, 'an important row raises a popup in both browsers');
      const nS = await notify(page, A, { title: 'Short one', body: 'goes by itself' });
      await soft(until(async () => (await pops(page)).some((p) => p.id === nS.body?.id), 'short one shown'));
      await shot(page, `inbox-sticky-${THEME}`, { fullPage: false });
      await sleep(7200);
      const after = await pops(page);
      check(after.some((p) => p.id === idI) && !after.some((p) => p.id === nS.body?.id), `past the short popup's time the important one stays, the short one is gone (${JSON.stringify(after.map((p) => p.title))})`);
      const cBefore = await chipCount(page);
      // opened in the second browser: its panel, the row
      await T.page.locator(CHIP).click();
      await T.page.locator(`${PANEL} .row .open[data-id="${idI}"]`).click();
      const seenI = await soft(until(async () => { const r = await row(ctx, idI); return r?.opened ? r : null; }, 'opened there'));
      check(seenI?.state === 'unread' && (await pops(page)).some((p) => p.id === idI), 'opened in the second browser, it still stands in the first');
      // put away there: its panel, Dismiss
      await T.page.locator(CHIP).click();
      await T.page.locator(`${PANEL} .row[data-row="${idI}"] button.x`).click();
      const gone = await soft(until(async () => !(await pops(page)).some((p) => p.id === idI), 'closed in the first'));
      check(!!gone, 'dismissed in the second browser, the popup closes in the first');
      check(!!(await soft(until(async () => (await chipCount(page)) === cBefore - 1, 'count drops in the first'))), `…and the count drops there (${cBefore} → ${await chipCount(page)})`);
      check(!(await pops(T.page)).some((p) => p.id === idI), 'the second browser\'s popup closed as it opened the row');
    } finally { await closeCtx(T.ctx, T.page); }

    // ---- 4. dismiss, History, Restore; a source and Undo ----
    const d1 = await notify(page, B, { title: 'Weekly digest', body: '12 new leads', link: '#digest' });
    const idD = d1.body?.id;
    await page.locator(CHIP).click();
    await page.locator(`${PANEL} .row .open[data-id="${idD}"]`).waitFor();
    await page.locator(`${PANEL} .row[data-row="${idD}"] button.x`).click();
    check(!!(await soft(until(async () => (await page.locator(`${PANEL} .row[data-row="${idD}"]`).count()) === 0, 'gone'))), 'Dismiss takes the row out of the list');
    check(!!(await soft(until(async () => (await row(ctx, idD))?.state === 'dismissed', 'dismissed on the server'))), 'the row is dismissed on the server');
    await page.locator(`${PANEL} [data-history]`).click();
    const inHist = await soft(until(async () => (await page.locator(`${PANEL} .row.hist .open[data-id="${idD}"]`).count()) === 1, 'in history'));
    check(!!inHist && (await page.locator(`${PANEL} .row.hist .open[data-id="${idD}"] .st`).innerText()).trim().toLowerCase() === 'dismissed', 'History lists it as Dismissed');
    await shot(page, `inbox-history-${THEME}`, { fullPage: false });
    await page.locator(`${PANEL} [data-restore="${idD}"]`).click();
    const back = await soft(until(async () => { const r = await row(ctx, idD); return r && r.state === 'unread' ? r : null; }, 'restored'));
    check(!!back, `Restore brings it back, and it stands (${(await row(ctx, idD))?.state})`);
    await page.locator(`${PANEL} [data-back]`).click();
    check(!!(await soft(until(async () => (await page.locator(`${PANEL} .row .open[data-id="${idD}"]`).count()) === 1, 'listed again'))), 'the restored row is in the inbox again');
    // everything from a source, and Undo (offered for more than one row)
    const d2 = await notify(page, B, { title: 'Lead went cold', body: 'no answer in 30 days', link: '#lead/7' });
    await page.locator(`${PANEL} .row .open[data-id="${d2.body?.id}"]`).waitFor();
    const liveB = (await rows(ctx, `view=inbox&source=${encodeURIComponent(B)}`)).length;
    await page.locator(`${PANEL} [data-dismiss-source="${B}"]`).click();
    const undo = await soft(until(async () => (await page.locator(`${PANEL} [data-undo]`).count()) === 1, 'undo line'));
    check(!!undo && liveB > 1, `dismissing a source offers Undo (${liveB} rows; ${undo ? await page.locator(`${PANEL} [data-undo]`).innerText() : ''})`);
    check(!!(await soft(until(async () => (await rows(ctx, `view=inbox&source=${encodeURIComponent(B)}`)).length === 0, 'source gone'))), 'everything from the source is dismissed');
    await page.locator(`${PANEL} [data-undo-btn]`).click();
    check(!!(await soft(until(async () => (await rows(ctx, `view=inbox&source=${encodeURIComponent(B)}`)).length === liveB, 'undone'))), 'Undo brings them back');

    // ---- 5. quiet raises nothing ----
    // (what Undo brought back counts again: the page's count is xbind's before the next is sent)
    const standing = async () => (await (await ctx.request.get(`${URL}/api/xbin/notifications?limit=1`)).json()).counts.unread;
    await soft(until(async () => (await chipCount(page)) === await standing(), 'the count is the server\'s'));
    const cQ = await chipCount(page);
    const nQ = await notify(page, A, { title: 'Index rebuilt', body: 'nothing to do', level: 'quiet' });
    await soft(until(async () => (await ib(page, (i) => i.live())).some((r) => r.id === nQ.body?.id), 'quiet listed'));
    await sleep(500);
    check((await ib(page, (i) => i.live())).some((r) => r.id === nQ.body?.id && r.level === 'quiet'), 'a quiet row is in the inbox');
    check(!(await pops(page)).some((p) => p.id === nQ.body?.id), 'a quiet row raises no popup');
    check(await chipCount(page) === cQ, `a quiet row isn't counted (${cQ} → ${await chipCount(page)})`);

    // ---- 6. filters ----
    await notify(page, C, { title: 'Approve the export?', body: 'The crawler waits for you', needs: true, link: '#ask/1' });
    await soft(until(async () => (await ib(page, (i) => i.live())).some((r) => r.needs), 'needs row'));
    const shown = async () => (await ib(page, (i) => i.drawn())).map((d) => d.id);
    const live = async () => ib(page, (i) => i.live());
    await ib(page, (i) => i.setFilter('unread'));
    const L = await live();
    const u = await shown();
    check(u.length > 0 && u.every((id) => L.find((r) => r.id === id)?.state === 'unread'), `Unread: only unread rows (${u.length})`);
    await ib(page, (i) => i.setFilter('needs'));
    const nd = await shown();
    check(nd.length === L.filter((r) => r.needs).length && nd.length > 0, `Needs you: the waiting rows (${nd.length})`);
    check(await page.locator(`${PANEL} .sh.needs.bx-needs-you`).count() === 1, 'the Needs you heading wears the needs-you mark');
    await ib(page, (i) => i.setFilter('important'));
    const im = await shown();
    check(im.every((id) => L.find((r) => r.id === id)?.level === 'important'), `Important: only important rows (${im.length})`);
    await ib(page, (i) => i.setFilter('all'));
    await page.locator(`${PANEL} select[data-source-filter]`).selectOption(A);
    const sa = await shown();
    check(sa.length > 0 && sa.every((id) => L.find((r) => r.id === id)?.source === A), `a source: only its rows (${sa.length})`);
    await page.locator(`${PANEL} select[data-source-filter]`).selectOption('');
    check(await sh(page, () => !!document.querySelector('bx-shell').shadowRoot.querySelector('.top button.chip.inbox.bx-needs-you')), 'an unread row that waits: the chip wears the needs-you mark');
    const text = await page.locator(`${PANEL} .win`).innerText();
    check(!text.includes('·'), 'no "·" in the panel');
    await page.keyboard.press('Escape');

    // ---- 7. the keyboard ----
    await page.locator(CHIP).focus();
    await page.keyboard.press('Enter');
    await page.locator(`${PANEL} .win`).waitFor();
    const f0 = await soft(until(async () => ib(page, () => { const a = document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox').shadowRoot.activeElement; return a && a.classList.contains('open') ? a.dataset.id : null; }), 'a row has focus'));
    check(!!f0, `the panel's first row has the keyboard (${f0})`);
    await page.keyboard.press('ArrowDown');
    const f1 = await ib(page, () => document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox').shadowRoot.activeElement?.dataset.id);
    check(f1 && f1 !== f0, `↓ moves to the next row (${f0} → ${f1})`);
    await page.keyboard.press('Delete');
    check(!!(await soft(until(async () => (await row(ctx, f1))?.state === 'dismissed', 'Delete dismissed'))), 'Delete dismisses the row with the keyboard');
    const f2 = await soft(until(async () => ib(page, () => document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox').shadowRoot.activeElement?.dataset.id), 'focus moved on'));
    check(!!f2 && f2 !== f1, `…and the keyboard moves to a neighbour (${f2})`);
    await page.keyboard.press('Escape');
    check(await page.locator(`${PANEL} .win`).count() === 0, 'Esc closes the panel');
    const onChip = await sh(page, () => document.querySelector('bx-shell').shadowRoot.activeElement?.matches('.top button.chip.inbox'));
    check(!!onChip, 'the chip has the keyboard again');
    await page.keyboard.press('Enter');
    await page.locator(`${PANEL} .win`).waitFor();
    const target = await soft(until(async () => ib(page, () => document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox').shadowRoot.activeElement?.dataset.id), 'row focus'));
    await page.keyboard.press('Enter');
    check(!!(await soft(until(async () => !!(await row(ctx, target))?.opened, 'Enter opened'))), 'Enter opens the row');
    if (await page.locator(`${PANEL} .win`).count()) await page.keyboard.press('Escape');
  } finally { await closeCtx(ctx, page); }
}

async function settings(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  try {
    await openTile(page, A);
    await notify(page, A, { title: 'Settings probe', body: 'a source to cap' });
    await sh(page, (t) => t.openSettings('notifications'));
    const W = 'bx-shell bx-settings';
    const joined = await soft(until(async () => (await page.locator(`${W} bx-inbox-prefs tr[data-source="${A}"]`).count()) === 1 && (await page.locator(`${W} [data-setting="dismissed"]`).count()) === 1, 'joined section'));
    check(!!joined, 'Settings › Notifications: xbind\'s sources, then the shell\'s Dismissed row, in one section');
    const navN = await page.locator(`${W} nav button.item[data-id="notifications"]`).count();
    check(navN === 1, `one Notifications in the navigation (${navN})`);
    const qhText = await page.locator(`${W} [data-setting="quiet-hours"] .bxs-about`).innerText();
    check(/Nothing follows them yet/.test(qhText), `quiet hours say what they do today (${qhText})`);
    await shot(page, `inbox-settings-${THEME}`, { fullPage: false });
    // cap A quiet: the next row from it is quiet and uncounted; Unmute
    await page.locator(`${W} tr[data-source="${A}"] button[data-cap="quiet"]`).click();
    const capped = await soft(until(async () => ((await (await ctx.request.get(`${URL}/api/xbin/notifications/prefs`)).json()).sources || {})[A] === 'quiet', 'capped'));
    check(!!capped, 'a cap is saved as it is clicked');
    await sh(page, (t) => t.closeSettings());
    const c0 = await chipCount(page);
    const nq = await notify(page, A, { title: 'After the cap', body: 'should be quiet' });
    check(nq.body?.level === 'quiet', `the next row from the capped source is quiet (${JSON.stringify(nq.body)})`);
    await sleep(800);
    check(await chipCount(page) === c0 && !(await pops(page)).some((p) => p.id === nq.body?.id), 'uncounted, no popup');
    await sh(page, (t) => t.openSettings('notifications'));
    await page.locator(`${W} tr[data-source="${A}"] button[data-unmute]`).click();
    check(!!(await soft(until(async () => !((await (await ctx.request.get(`${URL}/api/xbin/notifications/prefs`)).json()).sources || {})[A], 'unmuted'))), 'Unmute lifts the cap');
    await page.locator(`${W} [data-setting="quiet-hours"] label.bxs-switch`).click();
    const qh = await soft(until(async () => (await (await ctx.request.get(`${URL}/api/xbin/notifications/prefs`)).json()).quietHours, 'quiet hours'));
    check(qh && qh.from === '22:00' && qh.to === '07:00' && !!qh.tz, `quiet hours stored (${JSON.stringify(qh)})`);
    await page.locator(`${W} [data-setting="quiet-hours"] label.bxs-switch`).click();
    check(!!(await soft(until(async () => !(await (await ctx.request.get(`${URL}/api/xbin/notifications/prefs`)).json()).quietHours, 'off'))), 'and switched off again');
    await sh(page, (t) => t.closeSettings());
  } finally { await closeCtx(ctx, page); }
}

// the Agent tab on screen reads its session's rows (unisolated: the scripted agent is a host path)
async function agentSeen(browser, check, skip) {
  if (process.env.HARNESS_ISOLATE === '1') { skip('the Agent tab\'s seen rows: the scripted agent (XBIN_AGENT_FAKE, a host path) runs unisolated'); return; }
  const TILE = 'apps/crawler';
  const S = await shell(browser, { viewport: { width: 1400, height: 1300 } });
  const { ctx, page } = S;
  try {
    for (const s of await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f) => f.newAgent());
    await waitFor(page, (t) => (t.frameFor('apps/crawler')?.testApi().agent()?.provider) !== undefined, null, { timeout: 15000, label: 'providers loaded' });
    await fr(page, TILE, (f) => f.agent().setProvider('fake'));
    await fr(page, TILE, (f) => f.agent().send('hello there'));
    await waitFor(page, (t) => t.frameFor('apps/crawler')?.testApi().agent()?.sessionId, null, { timeout: 15000, label: 'session' });
    const sid = await fr(page, TILE, (f) => f.agent().sessionId);
    const turn = await soft(until(async () => (await rows(ctx, `view=all&source=xbin&group=${encodeURIComponent(`agent/${sid}`)}`)).find((r) => r.kind === 'agent.turn'), 'the turn\'s row', 20000));
    check(!!turn, `the turn's end made a row for the session (${turn?.id})`);
    const read = await soft(until(async () => { const r = turn && await row(ctx, turn.id); return r && r.state === 'read' ? r : null; }, 'read while on screen', 8000));
    check(read && read.via === 'web', `the transcript on screen: the session's row is read by the web (${(turn && (await row(ctx, turn.id)))?.state} via ${read?.via})`);
  } finally {
    // leave nothing for the next pass: the session ended, the window's saved state gone (a phone draws it over the page)
    for (const s of await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json().catch(() => [])) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`).catch(() => {});
    await fr(page, TILE, (f) => f.closeTerminal()).catch(() => {});
    await sh(page, (t, p) => t.closeTile(p), TILE).catch(() => {});
    await sh(page, (t) => t.flushSave()).catch(() => {});
    await ctx.request.delete(`${URL}/api/xbin/prefs/${encodeURIComponent(`term:${TILE.replace(/\//g, ':')}`)}`).catch(() => {});
    await closeCtx(ctx, page);
  }
}

async function inboxPage(browser, check) {
  const S = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const { ctx, page } = S;
  try {
    await page.goto(`${URL}/xbin/inbox`);
    await page.locator('bx-inbox[page] .win').waitFor();
    const n = await soft(until(async () => (await page.locator('bx-inbox[page] .row .open').count()) > 0, 'page rows'));
    check(!!n, `/xbin/inbox lists the rows (${await page.locator('bx-inbox[page] .row .open').count()})`);
    check(await page.locator('bx-inbox[page] [data-close]').count() === 0 && await page.locator('bx-inbox[page] a.home').count() === 1, 'the page has no Close, a way back to the workspace');
    await shot(page, `inbox-page-${THEME}`, { fullPage: false });
    const first = page.locator(`bx-inbox[page] .row .open[href*="tile=${A}"]`).first();
    if (await first.count()) {
      const id = await first.getAttribute('data-id');
      await Promise.all([page.waitForURL(/\/c\/root\/\?.*tile=apps\/pinned|\/\?tile=apps\/pinned/, { timeout: 15000 }).catch(() => {}), first.click()]);
      check(/tile=apps\/pinned/.test(page.url()), `opening a row goes to the workspace at the tile (${page.url()})`);
      check(!!(await soft(until(async () => !!(await row(ctx, id))?.opened, 'opened from the page'))), 'and it is opened');
    } else check(false, `no row of ${A} on the page`);
  } finally { await closeCtx(ctx, page); }
}

async function narrow(browser, check) {
  const S = await shell(browser, { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  const { ctx, page } = S;
  try {
    check(await page.locator(CHIP).count() === 1, 'a phone\'s top bar has the chip');
    await page.locator(CHIP).tap();
    await page.locator(`${PANEL} .win`).waitFor();
    const box = await page.locator(`${PANEL} .win`).boundingBox();
    const top = await page.locator('bx-shell .top').boundingBox();
    check(box && Math.abs(box.x) <= 1 && Math.abs(box.width - 390) <= 1 && Math.abs(box.y - (top.y + top.height)) <= 1 && Math.abs(box.y + box.height - 844) <= 1,
      `the panel is the page under the top bar (${JSON.stringify(box)}; top bar ends at ${top.y + top.height})`);
    await shot(page, `inbox-narrow-${THEME}`, { fullPage: false });
    await page.locator(CHIP).tap();
    check(await page.locator(`${PANEL} .win`).count() === 0, 'the chip closes it again');
  } finally { await closeCtx(ctx, page); }
}

async function older(browser, check) {
  for (const [what, glob, status] of [['/vendor/bx-inbox.js missing', '**/vendor/bx-inbox.js', 404], ['the routes missing', '**/api/xbin/notifications?*', 404]]) {
    const S = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
    try {
      await S.ctx.route(glob, (r) => r.fulfill({ status, contentType: 'application/json', body: '{"error":"no such route"}' }));
      await openShell(S.page);
      await waitFor(S.page, (t) => t.inboxChip !== 'loading', null, { timeout: 15000, label: 'decided' });
      await sleep(300);
      const k = await sh(S.page, (t) => t.inboxChip);
      check(k === 'hidden' && await S.page.locator(CHIP).count() === 0 && await S.page.locator('bx-shell .top button.chip.me').count() === 1, `an older xbind (${what}): no chip, the rest of the top bar as it was (${k})`);
    } finally { await closeCtx(S.ctx, S.page); }
  }
}

// ---- INBOX_SHOTS=<dir>: the review set (faked lists: their shape exact) ----
const NOW = () => Math.floor(Date.now() / 1000);
function fakeRows(n) {
  const t = NOW(), out = [];
  const src = [
    ['apps/agent', 'tile', [['c=12', 'Plan the offsite'], ['c=31', 'Quarterly report'], ['proj=4', 'Website relaunch']]],
    ['apps/crm', 'tile', [['deal=88', 'Acme Corp renewal'], ['', '']]],
    ['xbin', 'xbin', [['agent/s_9k2', 'fix the flaky build'], ['agent-jobs/0a1b2c3d4e5f6071', 'Nightly digest']]],
    ['wsagent', 'wsagent', [['xbin/agent', 'Your workspace agent']]],
    ['apps/mail', 'tile', [['', '']]],
  ];
  const titles = ['Waiting for your answer', 'Turn finished', 'Build failed on main', 'New reply from Dana', 'Digest: 14 new items', 'Deploy finished', 'Asks to run git push', 'Report ready', 'Meeting in 10 minutes', 'Schedule skipped'];
  const bodies = ['The agent asks whether to use the staging database or a fresh one for the migration test.', 'Done: 3 files changed, tests pass.', 'go test ./... failed in internal/push: TestInbox (exit 1)', 'Sounds good, let us meet on Thursday at 10 and go through the numbers.', 'Including two that mention your name.', '', 'git push origin main', 'The quarterly report is in /reports/q4.pdf', 'Standup in the main room', 'The run was skipped: the tile was held.'];
  for (let i = 0; i < n; i++) {
    const [source, sender, groups] = src[i % src.length];
    const [key, title] = groups[Math.floor(i / src.length) % groups.length];
    const lvl = i % 17 === 3 ? 'important' : i % 7 === 5 ? 'quiet' : 'normal';
    const needs = i === 2 || i === 9 || i === 21;
    const tile = sender === 'tile' ? source : sender === 'xbin' ? 'apps/agent' : '';
    const link = sender === 'tile' ? `c/${source}/#${key || 'x'}` : sender === 'xbin' ? (key.startsWith('agent/') ? key : 'agent-jobs/0a1b2c3d4e5f6071') : 'xbin/agent#r=0123456789abcdef01234567';
    out.push({ id: `n_fake${String(i).padStart(4, '0')}`, sender, source, tile, ...(key ? { group: { key, title } } : {}), ref: `r${i}`, kind: 'tile.x',
      title: titles[i % titles.length], body: bodies[i % bodies.length], link, level: lvl, needs, state: i % 3 === 0 || i < 6 ? 'unread' : 'read',
      at: t - i * 1300, created: t - i * 1300 - 60, updated: t - i * 1300, count: i % 11 === 4 ? 3 : 1, seq: 1000 - i, via: '' });
  }
  return out;
}
async function fakeInbox(ctx, items, history = []) {
  const counts = { unread: items.filter((r) => r.state === 'unread' && r.level !== 'quiet').length, needs: items.filter((r) => r.needs).length, important: items.filter((r) => r.state === 'unread' && r.level === 'important').length, badge: 0 };
  await ctx.route('**/api/xbin/notifications?*', (r) => {
    const q = new globalThis.URL(r.request().url()).searchParams;
    if (q.has('since')) return r.fulfill({ json: { items: [], seq: 1000, counts } });
    if (q.get('view') === 'history') return r.fulfill({ json: { items: history, counts, seq: 1000 } });
    return r.fulfill({ json: { items, counts, seq: 1000 } });
  });
  await ctx.route('**/api/xbin/notifications/prefs', (r) => r.fulfill({ json: { sources: { 'apps/mail': 'quiet' }, caps: ['all', 'normal', 'quiet', 'off'], known: [
    { source: 'apps/agent', sender: 'tile', tile: 'apps/agent', last: NOW() - 60, rows: 41 }, { source: 'xbin', sender: 'xbin', last: NOW() - 3600, rows: 12 },
    { source: 'wsagent', sender: 'wsagent', last: NOW() - 7200, rows: 6 }, { source: 'apps/crm', sender: 'tile', tile: 'apps/crm', last: NOW() - 90000, rows: 9 },
    { source: 'apps/mail', sender: 'tile', tile: 'apps/mail', last: NOW() - 400000, rows: 3 }] } }));
}
async function reviewShots(browser, dir) {
  fs.mkdirSync(dir, { recursive: true });
  const sizes = [{ tag: 'w1440', viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 }, { tag: 'w2560', viewport: { width: 2560, height: 1440 }, deviceScaleFactor: 1.5 }];
  const all = fakeRows(100);
  const imp = [0, 1, 2, 3, 4].map((i) => ({ ...all[i], id: `n_imp${i}`, level: 'important', state: 'unread', needs: false, title: ['Contract expires today', 'Payment failed', 'Production is down', 'Sign-in needed', 'Disk almost full'][i], updated: NOW() - i * 30 }));
  const hist = fakeRows(12).map((r, i) => ({ ...r, id: `n_h${i}`, state: ['dismissed', 'resolved', 'expired'][i % 3] }));
  const sets = [['empty', [], false], ['one', [all[0]], true], ['hundred', all, true], ['sticky', imp, false], ['history', all.slice(0, 20), true]];
  for (const scheme of ['dark', 'light']) {
    for (const sz of sizes) {
      for (const [tag, items, openPanel] of sets) {
        const S = await login(browser, 'admin', 'admin', { viewport: sz.viewport, deviceScaleFactor: sz.deviceScaleFactor, colorScheme: scheme });
        try {
          await S.page.addInitScript(() => { try { localStorage.removeItem('xbin-inbox-closed'); localStorage.removeItem('xbin-inbox-filter'); } catch { /* */ } });
          await fakeInbox(S.ctx, items, hist);
          await openShell(S.page);
          await waitFor(S.page, (t) => t.inboxChip === 'shown', null, { timeout: 15000 });
          if (openPanel || tag === 'empty') {
            await S.page.locator(CHIP).click();
            await S.page.locator(`${PANEL} .win`).waitFor();
            if (tag === 'history') { await S.page.locator(`${PANEL} [data-history]`).click(); await sleep(300); }
          }
          await sleep(400);
          await S.page.screenshot({ path: path.join(dir, `${sz.tag}-${tag}-${scheme}.png`) });
          if (tag === 'hundred' && sz.tag === 'w1440') {
            await sh(S.page, (t) => t.openSettings('notifications'));
            await sleep(800);
            await S.page.screenshot({ path: path.join(dir, `${sz.tag}-settings-${scheme}.png`) });
          }
        } finally { await closeCtx(S.ctx, S.page); }
      }
    }
    for (const [tag, items] of [['narrow', all], ['narrow-sticky', imp]]) {
      const P = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, colorScheme: scheme, hasTouch: true, isMobile: true });
      try {
        await P.page.addInitScript(() => { try { localStorage.removeItem('xbin-inbox-closed'); } catch { /* */ } });
        await fakeInbox(P.ctx, items, hist);
        await openShell(P.page);
        await waitFor(P.page, (t) => t.inboxChip === 'shown', null, { timeout: 15000 });
        if (tag === 'narrow') { await P.page.locator(CHIP).tap(); await P.page.locator(`${PANEL} .win`).waitFor(); }
        await sleep(400);
        await P.page.screenshot({ path: path.join(dir, `w390-${tag}-${scheme}.png`) });
      } finally { await closeCtx(P.ctx, P.page); }
    }
  }
  log(`inbox: the review set in ${dir}`);
}

async function inbox(browser) {
  const { check, skip, done } = checker(`inbox-${THEME}`);
  // INBOX_ONLY=topBar,job…: those parts of inbox-places.js alone (a quick look while working on one)
  if (process.env.INBOX_ONLY) { for (const p of process.env.INBOX_ONLY.split(',')) await places[p](browser, check); done(); return; }
  await flow(browser, check);
  await settings(browser, check);
  await places.pointer(browser, check); // (before admin opens /xbin/inbox below: that ends the pointer for good)
  await agentSeen(browser, check, skip);
  await inboxPage(browser, check);
  await narrow(browser, check);
  await older(browser, check);
  await places.conversation(browser, check);
  await places.job(browser, check);
  await places.door(browser, check);
  await places.topBar(browser, check);
  await places.gone(browser, check);
  if (process.env.INBOX_SHOTS) await reviewShots(browser, process.env.INBOX_SHOTS);
  log(`inbox: screenshots in ${OUT}`);
  done();
}

module.exports = { inbox };

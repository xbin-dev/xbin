// hack/ui-harness/passes/inbox.js — covers D347's web inbox as D438 has it:
// xbind's <bx-inbox> (/vendor/bx-inbox.js) hooked by the shell
// (shell/shell-inbox.js) and /xbin/inbox, against the real routes (a tile's
// own page notifies its person: POST /api/xbin/notify from the frame). What
// stands in front of the person is inbox-stands.js's; here, the list:
//   1. a collapse counts sends, a count beside the row; opening the panel
//      changes nothing;
//   2. opening a row lands on its tile at the link's fragment, the panel
//      closes, the row is opened (on the server) and still counted;
//   3. its three parts, in their order: Needs you, Take note, Quiet; a place
//      with one row is said beside it;
//   4. dismiss one (gone, in History as Dismissed, away on the web), History
//      says how each ended (done, expired, on the phone), Restore (back, and
//      standing); dismissing a source, only what is shown under it, Undo;
//      Quiet's own Dismiss, which leaves what waits; Dismiss all, which leaves
//      what came since;
//   6. filters: the parts, a source;
//   7. the keyboard: the chip's panel takes focus, ↓ moves, Delete
//      dismisses, Enter opens, Esc closes with focus back on the chip;
//   8. Settings › Notifications: xbind's rows joined with the shell's
//      Dismissed row; a source capped Quiet (the next row from it quiet,
//      uncounted), Unmute; quiet ones on the phone; quiet hours stored and
//      said not to act yet;
//   9. the Agent tab tells xbind what was seen: a turn of the scripted agent
//      ends while its transcript is on screen → the session's quiet row is read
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
const { URL, OUT, fs, sleep, log, THEME, login, closeCtx, sh, fr, waitFor, openShell, openTile, shot, checker } = require('../lib');
const places = require('./inbox-places');

const A = 'apps/pinned', B = 'apps/leads', C = 'apps/offline';
const { CHIP, PANEL, until, soft, notify, rows, row, clean, shell, ib, pops, chipCount, toFront, call, counts } = require('./inbox-kit');

async function flow(browser, check) {
  const S = await shell(browser);
  const { ctx, page } = S;
  const send = async (tile, body) => { const n = await notify(page, tile, body); if (n.status !== 202 || !n.body?.id) throw new Error(`notify: ${JSON.stringify(n)}`); return n.body.id; };
  const drawn = () => ib(page, (i) => i.drawn()), live = () => ib(page, (i) => i.live());
  const listed = (id) => until(async () => (await live()).some((r) => r.id === id), 'the row is in the list');
  const open = async () => { if (!(await page.locator(`${PANEL} .win`).count())) await page.locator(CHIP).click(); await page.locator(`${PANEL} .win`).waitFor(); };
  try {
    await clean(ctx);
    await ctx.request.put(`${URL}/api/xbin/notifications/prefs`, { data: {} });
    check(await page.locator(CHIP).count() === 1, 'the top bar has the inbox chip');
    for (const p of [A, B, C]) await openTile(page, p);
    await toFront(page, C);

    // ---- 1. sends of one row; the panel open changes nothing ----
    const lead = (n) => ({ title: 'Lead assigned to you', body: `Acme Corp, ${n} seats`, link: '#lead/42', group: { key: 'lead=42', title: 'Acme Corp' }, collapseId: 'lead-42' });
    const id1 = await send(A, lead(40));
    await until(async () => (await chipCount(page)) === 1, 'counted');
    await send(A, lead(45));
    const col = await until(async () => { const r = await row(ctx, id1); return r?.count === 2 && r; }, 'collapsed');
    check(col.body.includes('45') && await chipCount(page) === 1, 'a send with the same collapseId takes the row over: one row, counted once');
    await open();
    await until(async () => (await page.locator(`${PANEL} .row .open[data-id="${id1}"] .n`).innerText()).trim() === '2', 'a count of sends');
    const d1 = (await drawn()).find((x) => x.id === id1);
    check(d1.part === 'know' && d1.section === A && d1.group === 'lead=42' && d1.place === 'Acme Corp', `listed under its source, its place beside it (${JSON.stringify([d1.part, d1.section, d1.group, d1.place])})`);
    check(await chipCount(page) === 1 && !(await row(ctx, id1)).opened, 'the panel open changes nothing');
    check((await pops(page)).length === 0 && !(await page.locator('bx-shell bx-inbox-popups .stack').isVisible()), 'it takes the pop-ups\' place meanwhile');

    // ---- 2. open it: the tile, at the fragment; opened, still there ----
    await page.locator(`${PANEL} .row .open[data-id="${id1}"]`).click();
    await waitFor(page, (t, p) => t.frameFor(p)?.hash === 'lead/42', A, { label: 'landed' });
    check(await page.locator(`${PANEL} .win`).count() === 0, `opening the row lands on ${A} at #lead/42, the panel closed`);
    const r1 = await until(async () => { const r = await row(ctx, id1); return r?.opened && r; }, 'opened on the server');
    check(r1.state === 'unread' && await chipCount(page) === 1, `it is opened, and stays, counted (${r1.state})`);
    check(await sh(page, (t) => t.routeMessage) == null, 'no "can\'t be shown" strip');

    // ---- 3. the three parts ----
    const idQ = await send(A, { title: 'Index rebuilt', body: 'ready again', level: 'quiet' });
    const idN = await send(C, { title: 'Approve the export?', body: 'The crawler waits for you', needs: true, link: '#ask/1', collapseId: 'ask-1' });
    const idI = await send(B, { title: 'Contract expires today', body: 'Sign before 17:00', link: '#contract/9', level: 'important' });
    await Promise.all([idQ, idN, idI].map(listed));
    await open();
    const parts = await until(async () => { const d = await drawn(); return d.length === 4 && d; }, 'all four drawn');
    check(JSON.stringify(parts.map((x) => [x.part, x.id])) === JSON.stringify([['needs', idN], ['know', idI], ['know', id1], ['quiet', idQ]]), `what waits, then what to know (the important one first), then what is quiet (${JSON.stringify(parts.map((x) => [x.part, x.section]))})`);
    check(await page.locator(`${PANEL} .part.needs .ph.bx-needs-you`).count() === 1 && await page.locator(`${CHIP}.bx-needs-you`).count() === 1, 'what waits wears the needs-you mark, the chip too');
    const text = await page.locator(`${PANEL} .win`).innerText();
    check(!text.includes('·') && !/unread/i.test(text), 'no "·" in the panel, and nothing calls what stands unread');
    await shot(page, `inbox-panel-${THEME}`, { fullPage: false });

    // ---- 4. dismiss, History, Restore; a source; what is quiet; all ----
    await page.locator(`${PANEL} .row[data-row="${idI}"] button.x`).click();
    await until(async () => (await page.locator(`${PANEL} .row[data-row="${idI}"]`).count()) === 0, 'gone');
    const away = await until(async () => { const r = await row(ctx, idI); return r?.state === 'dismissed' && r; }, 'dismissed on the server');
    await until(async () => (await chipCount(page)) === 2, 'counted no more');
    check(away.away?.web > 0 && !away.away?.app, `Dismiss puts it away on the web (${JSON.stringify(away.away)}), counted no more`);
    const idD = await send(A, { title: 'Payment failed', body: 'Card declined', collapseId: 'pay' });
    await until(async () => (await live()).some((r) => r.id === idD), 'one more');
    await call(page, A, '/notify/resolve', { ref: 'pay' });
    await until(async () => (await row(ctx, idD)).state === 'resolved', 'done');
    await page.locator(`${PANEL} [data-history]`).click();
    const ended = await until(async () => { const d = Object.fromEntries((await drawn()).map((x) => [x.id, x.ended])); return d[idI] && d[idD] && d; }, 'both in History');
    check(ended[idI] === 'Dismissed' && ended[idD] === 'Done', `History says how each ended (${ended[idI]}, ${ended[idD]})`);
    await shot(page, `inbox-history-${THEME}`, { fullPage: false });
    await page.locator(`${PANEL} [data-restore="${idI}"]`).click();
    await until(async () => (await row(ctx, idI))?.state === 'unread', 'restored');
    check(!(await row(ctx, idI)).away?.web && await until(async () => (await chipCount(page)) === 3, 'counted again'), 'Restore brings it back: it stands again');
    await page.locator(`${PANEL} [data-back]`).click();
    // a source's Dismiss: what is under it in that part, not what of it is quiet
    await page.locator(`${PANEL} .part.know [data-dismiss-source="${A}"]`).click();
    await until(async () => (await row(ctx, id1))?.state === 'dismissed', 'the source\'s, there');
    check((await row(ctx, idQ)).state === 'unread', 'a source\'s Dismiss takes what stands under it there, not what else is from it');
    await page.locator(`${PANEL} .part.quiet [data-dismiss-quiet]`).click();
    await until(async () => (await row(ctx, idQ))?.state === 'dismissed', 'the quiet ones');
    check((await row(ctx, idN)).state === 'unread' && (await row(ctx, idI)).state === 'unread', 'Quiet\'s Dismiss leaves what waits and what to know');
    // Dismiss all: what is shown, as it is shown (one sent again since is another), and Undo
    await ctx.route('**/api/xbin/notifications/dismiss', async (r) => { await send(C, { title: 'Approve the export now?', needs: true, link: '#ask/1', collapseId: 'ask-1' }); await r.continue(); });
    await page.locator(`${PANEL} [data-dismiss-all]`).click();
    await until(async () => (await row(ctx, idI))?.state === 'dismissed', 'all');
    await ctx.unroute('**/api/xbin/notifications/dismiss');
    check((await row(ctx, idN)).state === 'unread' && !!(await until(async () => (await live()).some((r) => r.id === idN && r.count === 2), 'listed')), 'Dismiss all takes what was shown: one sent again as it was pressed stands');
    check((await page.locator(`${PANEL} [data-undo]`).innerText()).includes('Dismissed 2 notifications'), 'dismissing many offers Undo');
    await page.locator(`${PANEL} [data-undo-btn]`).click();
    await until(async () => (await row(ctx, idI))?.state === 'unread', 'undone');
    check(true, 'Undo brings them back');

    // ---- 6. filters ----
    await send(A, { title: 'Weekly digest', body: '12 new leads', level: 'quiet' });
    await until(async () => new Set((await drawn()).map((x) => x.part)).size === 3, 'all three parts');
    for (const f of ['needs', 'know', 'quiet']) {
      await page.locator(`${PANEL} [data-filter="${f}"]`).click();
      const d = await drawn(), n = (await live()).filter((r) => r.kind === f).length, k = await page.locator(`${PANEL} [data-filter="${f}"] .k`).innerText();
      check(d.length === n && n > 0 && d.every((x) => x.part === f) && Number(k) === n, `the filter ${f}: that part alone (${n})`);
    }
    await page.locator(`${PANEL} [data-filter="all"]`).click();
    await page.locator(`${PANEL} select[data-source-filter]`).selectOption(A);
    const L = await live(), sa = await drawn();
    check(sa.length > 0 && sa.every((x) => L.find((r) => r.id === x.id)?.source === A), `a source: only its rows (${sa.length})`);
    await page.locator(`${PANEL} select[data-source-filter]`).selectOption('');
    await page.keyboard.press('Escape');

    // ---- 7. the keyboard ----
    const at = () => ib(page, () => { const a = document.querySelector('bx-shell').shadowRoot.querySelector('bx-inbox').shadowRoot.activeElement; return a && a.classList.contains('open') ? a.dataset.id : null; });
    await page.locator(CHIP).focus();
    await page.keyboard.press('Enter');
    await page.locator(`${PANEL} .win`).waitFor();
    const f0 = await until(at, 'a row has focus');
    check(f0 === (await drawn())[0].id, 'the panel\'s first row has the keyboard');
    await page.keyboard.press('ArrowDown');
    const f1 = await at();
    check(f1 === (await drawn())[1].id, '↓ moves to the next row');
    await page.keyboard.press('Delete');
    await until(async () => (await row(ctx, f1))?.state === 'dismissed', 'Delete dismissed');
    const f2 = await until(at, 'focus moved on');
    check(f2 !== f1, 'Delete dismisses the row, and the keyboard moves to a neighbour');
    await page.keyboard.press('Escape');
    check(await page.locator(`${PANEL} .win`).count() === 0 && await sh(page, () => !!document.querySelector('bx-shell').shadowRoot.activeElement?.matches('.top button.chip.inbox')), 'Esc closes the panel, the chip has the keyboard again');
    await page.keyboard.press('Enter');
    await page.locator(`${PANEL} .win`).waitFor();
    const target = await until(at, 'row focus');
    await page.keyboard.press('Enter');
    await until(async () => { const r = await row(ctx, target); return r?.opened || r?.state === 'read'; }, 'Enter opened it');
    check(true, 'Enter opens the row');
  } finally { await clean(ctx); await closeCtx(ctx, page); }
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
    const phone = () => ctx.request.get(`${URL}/api/xbin/notifications/prefs`).then((r) => r.json()).then((p) => p.phoneQuiet), pressed = () => page.locator(`${W} [data-phone-quiet][aria-pressed="true"]`).innerText();
    check(await phone() === 'silent' && await pressed() === 'Without a sound', `quiet ones reach the phone without a sound, for one who never chose (${await phone()}, ${await pressed()})`);
    await page.locator(`${W} [data-phone-quiet="none"]`).click();
    await until(async () => await phone() === 'none' && await pressed() === 'Not at all', 'none kept');
    await page.locator(`${W} [data-phone-quiet="silent"]`).click();
    await until(async () => await phone() === 'silent', 'and back');
    check(true, '…or not at all, as it is clicked');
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
  const S = await shell(browser);
  const { ctx, page } = S;
  try {
    await openTile(page, A);
    const id = (await notify(page, A, { title: 'Lead assigned to you', body: 'Acme Corp', link: '#lead/7' })).body.id;
    await page.goto(`${URL}/xbin/inbox`);
    await page.locator('bx-inbox[page] .win').waitFor();
    const n = await soft(until(async () => (await page.locator('bx-inbox[page] .row .open').count()) > 0, 'page rows'));
    check(!!n, `/xbin/inbox lists the rows (${await page.locator('bx-inbox[page] .row .open').count()})`);
    check(await page.locator('bx-inbox[page] [data-close]').count() === 0 && await page.locator('bx-inbox[page] a.home').count() === 1, 'the page has no Close, a way back to the workspace');
    const web = (await counts(ctx)).web;
    check(await page.title() === `(${web}) Notifications — xbin`, `its title counts what stands on the web (${await page.title()})`);
    await shot(page, `inbox-page-${THEME}`, { fullPage: false });
    const link = page.locator(`bx-inbox[page] .row .open[data-id="${id}"]`);
    await Promise.all([page.waitForURL(/tile=apps\/pinned/, { timeout: 15000 }), link.click()]);
    await until(async () => (await row(ctx, id))?.opened, 'opened from the page');
    check((await row(ctx, id)).state === 'unread', `opening a row goes to the workspace at the tile (${page.url()}), and leaves it standing`);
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
          await S.page.addInitScript(() => { try { localStorage.removeItem('xbin-inbox-filter'); } catch { /* */ } });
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

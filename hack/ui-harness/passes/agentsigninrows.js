// hack/ui-harness/passes/agentsigninrows.js — a tile agent's start and its
// coding agent's sign-in, decided in xbin's chrome (D266, D267): on
// agentchrome.js's faked delegation (fakeDelegation: nothing is started),
// with xbind's own sign-in store — the sheet's in-place card runs xbind's
// guided sign-in on fakebin's `claude setup-token` (run.sh puts it first on
// xbind's PATH), the rows name the saved sign-in from the person's own list.
//
// (a) the sheet's signed-out line: a start that would begin signed out says
//     so above its buttons and makes "Start signed out — it will wait for
//     you to sign in" the secondary; with no saved sign-in the card is in
//     place — signed in through it, the saved sign-in's line is offered,
//     unticked, and ticking it makes Start the primary again, and what
//     Start sends carries it; started signed out, nothing of it is sent.
// (c) the rows of Waiting for you: a start whose one sign-in decision is
//     the saved sign-in's line has that line on its row — the sheet's
//     words, the sign-in's name, its warning — unticked; a scripted click
//     or one before it is armed ticks nothing, and it is forgotten when the
//     list closes; where the start would begin signed out without it the
//     row says so and Start is disabled until it is ticked; ticking re-arms
//     the row's buttons; Start sends exactly what the sheet's Start sends
//     with it ticked and unticked; with no saved sign-in to tick the row is
//     Deny and Review… and says why.
// Light, 1280 and 430: signin-row-*.png, signin-sheet-*.png.
'use strict';
const { URL, login, closeCtx, checker, log, shot, shotEl } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const { afterDecision } = require('./agentchrome-settle');

const TILE = 'apps/signin-rows'; // the admin's own tile, made here: a saved sign-in goes into a session there without a trust line
const DOCK = 'bx-agent-dock', TRAY = `${DOCK} bx-agent-needs`, SHEET = `${DOCK} bx-agent-approve`;
const row = (id) => `${TRAY} li[data-id="${id}"]`;
const API = `${URL}/api/xbin/agent/signins`;
const CODE = 'harness-code#harness-state'; // what fakebin's claude signs in with
const TOKEN_MARK = 'sk-ant-oat01-harness';
const BRIEF = 'Goal: export the crawl as CSV.\nDone when: the export test passes.';
const ROW_OUT = 'Claude Code would start signed out. Tick your sign-in to start it here.'; // (SIGNED_OUT.row, agent-start-words.js)
const ROW_HOLD = "Claude Code isn't signed in here — Review… to sign in";
const SHEET_OUT = "Claude Code would start signed out, and your workspace agent can't sign it in. Use your sign-in for this session above, or sign in there. Started signed out, it waits for you to sign in, its brief held until you do.";
const START_OUT = 'Start signed out — it will wait for you to sign in';
const HARNESSES = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] }];
const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();
let n = 0;
// a start in the shape xbind files it (docs/protocol/delegation.md): its sign-in as the case says
const start = (id, s = {}) => ({ id, user: 'admin', agent: 'system/agent', kind: 'session', method: 'POST', target: '/api/xbin/term/sessions', tile: TILE,
  summary: 'the agent\'s own words', body: JSON.stringify({ cwd: TILE, kind: 'agent', prompt: BRIEF }), bodyShown: true, bodySize: Buffer.byteLength(JSON.stringify({ cwd: TILE, kind: 'agent', prompt: BRIEF })),
  bodySha256: 'ab', state: 'pending', created: iso(-90000 + 100 * n++), expires: iso(86000000),
  preview: { class: 'session', tile: TILE, session: { tile: TILE, provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
    signIn: 'connector', prompt: BRIEF, choices: { harnesses: HARNESSES }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } } });

async function agentSigninRows(browser) {
  const { check, done } = checker('agent-signin-rows');
  const seen = []; // every answer of the sign-in routes read here: none may carry the token
  for (const width of [1280, 430]) {
    const tag = width < 640 ? '-430' : '';
    const L = `[${width}]`;
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width, height: 1000 }, colorScheme: 'light' });
    const get = async (path = '') => { const r = await ctx.request.get(API + path); const t = await r.text(); seen.push(t); return t ? JSON.parse(t) : {}; };
    const claude = async () => ((await get()).harnesses || []).find((h) => h.id === 'claude') || { signins: [] };
    for (const sg of (await claude()).signins) await ctx.request.delete(`${API}/${sg.id}`);
    // the admin's own tile, once
    const registered = async () => { const h = ((await get(`?tile=${encodeURIComponent(TILE)}`)).harnesses || []).find((x) => x.id === 'claude'); return !!h && !!h.here && h.here.inject === true; };
    if (!(await registered())) {
      const made = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: TILE, owner: 'user:admin', runtime: 'static', title: 'Sign-in rows' } });
      if (!made.ok() && made.status() !== 409) check(false, `${L} the admin's own tile ${TILE} is made (${made.status()} ${await made.text()})`);
      for (let i = 0; i < 150 && !(await registered()); i++) await page.waitForTimeout(100);
    }
    const here = ((await get(`?tile=${encodeURIComponent(TILE)}`)).harnesses || []).find((x) => x.id === 'claude');
    check(!!here && here.guided && here.here && here.here.inject === true, `${L} on ${TILE} a saved Claude Code sign-in would go in, and xbind runs its guided sign-in (${JSON.stringify(here && { guided: here.guided, here: here.here })})`);

    const S = await fakeDelegation(ctx);
    const refresh = () => page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    const sentTo = (re) => S.sent.filter((c) => re.test(`${c.m} ${c.p}`));
    const body = (id) => JSON.stringify((sentTo(new RegExp(`/${id}/approve$`))[0] || {}).body);
    const text = (sel) => page.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim()).catch(() => '');
    const armed = (parts) => page.waitForFunction((p) => { const el = p.reduce((x, s) => x && (x.shadowRoot || x).querySelector(s), document); return el && el.getAttribute('aria-disabled') === 'false'; }, parts, { timeout: 5000 });
    const open = async () => { if (!(await page.$(TRAY))) await page.click(`${DOCK} [data-needs]`); await page.waitForSelector(`${TRAY} .hd`); };
    const close = async () => { if (await page.$(TRAY)) await page.click(`${DOCK} [data-needs]`); await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs')); };
    const settle = () => page.waitForTimeout(700); // CHOICES.armMs, and a little
    const acts = (id) => page.$$eval(`${row(id)} .acts button`, (bs) => bs.map((b) => b.textContent.trim())).catch(() => []);
    const gone = (id) => page.waitForFunction((i) => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs')?.shadowRoot.querySelector(`li[data-id="${i}"]`), id, { timeout: 5000 }).then(() => true, () => false);
    const review = async (id) => { await page.evaluate((i) => { document.querySelector('bx-agent-dock').review('request', i); }, id); await page.waitForSelector(`${SHEET} [role="dialog"]`); };
    const decided = (id) => afterDecision(page, S, id); // (the dock then shows the next that waits: put off — agentchrome-settle.js)
    const allowOf = () => page.$eval(`${SHEET} button[data-allow]`, (b) => ({ label: b.textContent.trim(), primary: b.classList.contains('primary'), out: b.dataset.signedOut === 'true' })).catch(() => null);
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);

    // ---- (c, no saved sign-in) a start that would begin signed out: Deny and Review…, and why, in one line ----
    S.requests = [start('n1', { signIn: 'needed' })];
    await refresh(); await open(); await page.waitForSelector(row('n1'));
    check(JSON.stringify(await acts('n1')) === '["Deny","Review…"]' && (await text(`${row('n1')} [data-row-hold]`)) === ROW_HOLD,
      `${L} signed out, nothing saved to tick: Deny and Review…, and "${ROW_HOLD}" (${(await acts('n1')).join(' | ')} / ${await text(`${row('n1')} [data-row-hold]`)})`);
    check(!(await text(TRAY)).includes('·'), `${L} no "·" in the list`);
    await shotEl(page, row('n1'), `signin-row-needs-signin${tag}`);

    // ---- (a) its sheet: the signed-out line above the buttons, Start signed out the secondary, the card in place ----
    await page.click(`${row('n1')} button[data-act]`);
    await page.waitForSelector(`${SHEET} [data-signed-out]`);
    const CARD = `${SHEET} [data-row="signin"] bx-agent-signin`;
    await page.waitForSelector(`${CARD} button.start`);
    let a = await allowOf();
    check((await text(`${SHEET} .banner[data-signed-out]`)) === SHEET_OUT && a && a.label === START_OUT && !a.primary && a.out
      && !(await page.$eval(`${SHEET} button[data-deny]`, (b) => b.classList.contains('primary'))),
      `${L} the sheet says it would start signed out, above its buttons; "${START_OUT}" is the secondary, Deny quiet (${JSON.stringify(a)})`);
    const cardButtons = await page.$$eval(`${CARD} button`, (bs) => bs.map((b) => b.textContent.trim())).catch(() => []);
    check(cardButtons.includes('Sign in') && /Needs your Claude Code sign-in/.test(await text(`${SHEET} [data-row="signin"]`)), `${L} …and the sign-in card is right there (${cardButtons.join(' | ')})`);
    await shot(page, `signin-sheet-signed-out-card${tag}`, { fullPage: false });
    // signed in through the card: xbind's guided sign-in — the link, the code — saved, and offered at once as the line, unticked
    await page.click(`${CARD} button.start`);
    await page.waitForSelector(`${CARD} input.code:not([disabled])`, { timeout: 20000 });
    check(/^https:\/\/claude\.com\/cai\/oauth\/authorize\?/.test(await page.getAttribute(`${CARD} a.open`, 'href') || ''), `${L} the card shows the CLI's link, read by xbind`);
    await page.fill(`${CARD} input.code`, CODE);
    await page.press(`${CARD} input.code`, 'Enter');
    await page.waitForSelector(`${SHEET} input[data-signin]`, { timeout: 30000 });
    const saved = (await claude()).signins;
    const sid = saved.length === 1 ? saved[0].id : '';
    a = await allowOf();
    check(saved.length === 1 && saved[0].default && (await page.$eval(`${SHEET} [data-row="signin"]`, (e) => e.dataset.signinId)) === sid && !(await page.$eval(`${SHEET} input[data-signin]`, (e) => e.checked))
      && !!(await page.$(`${SHEET} [data-signed-out]`)) && a.label === START_OUT && !a.primary,
      `${L} signed in on the sheet: one sign-in saved, offered at once as the line, unticked; still "${START_OUT}" until it is ticked (${JSON.stringify(saved.map((x) => [x.id, x.name, x.default]))} ${JSON.stringify(a)})`);
    await page.waitForFunction(() => { const n = [...document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').shadowRoot.querySelectorAll('[data-row="signin"] bx-agent-signin[view="name"]')][0];
      return n && n.shadowRoot.querySelector('.label')?.dataset.known === 'true'; });
    await shot(page, `signin-sheet-signed-out-saved${tag}`, { fullPage: false });
    // ticked — the person's own click, once armed: Start is the primary again, and what it sends carries the sign-in
    await armed(['bx-agent-dock', 'bx-agent-approve', 'input[data-signin]']);
    await page.click(`${SHEET} input[data-signin]`);
    await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').shadowRoot.querySelector('[data-signed-out]'));
    a = await allowOf();
    check(a.label === 'Start' && a.primary && !a.out, `${L} ticked: the line above the buttons goes, Start is the primary again (${JSON.stringify(a)})`);
    await shot(page, `signin-sheet-ticked${tag}`, { fullPage: false });
    await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`);
    await decided('n1');
    check(/"signin":true/.test(body('n1')) && body('n1').includes(`"signInId":"${sid}"`), `${L} …and Start sends the sign-in, the one the sheet showed (${body('n1')})`);

    // ---- (c) the rows, with the saved sign-in ----
    S.requests = [start('ra', { signInId: sid }), start('rb', { signIn: 'needed', signInId: sid }), start('sa', { signInId: sid }), start('sb', { signIn: 'needed', signInId: sid }),
      start('so', { signIn: 'needed', signInId: sid }), start('rt', { signInId: sid, signInTrust: { tile: TILE, basis: 'tb_rows', ownerKind: 'org', owner: 'sales', ownerName: 'Sales', editors: ['dev1'], allowed: true } })];
    await refresh(); await close(); await open(); await page.waitForSelector(row('rt'));
    await settle();
    const tickOf = (id) => page.$eval(`${row(id)} input[data-row-signin]`, (e) => ({ checked: e.checked, armed: e.getAttribute('aria-disabled') === 'false' })).catch(() => null);
    const startOf = (id) => page.$eval(`${row(id)} button[data-send]`, (b) => ({ label: b.textContent.trim(), disabled: b.disabled, primary: b.classList.contains('primary') })).catch(() => null);
    for (const id of ['ra', 'rb']) {
      const line = await text(`${row(id)} [data-row-tick]`), warn = await text(`${row(id)} [data-row-tick-warn]`);
      const name = await page.evaluate((i) => { const li = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelector(`li[data-id="${i}"]`);
        const n = li && li.querySelector('[data-row-tick] bx-agent-signin[view="name"]'); return n ? { sid: n.getAttribute('sid'), known: n.shadowRoot.querySelector('.label')?.dataset.known, label: n.shadowRoot.textContent.trim() } : null; }, id);
      check(JSON.stringify(await acts(id)) === '["Deny","Review…","Start"]' && (await tickOf(id)).checked === false && line.startsWith('Use my Claude Code sign-in for this session')
        && name && name.sid === sid && name.known === 'true' && name.label === saved[0].name && /YOUR SIGN-IN/.test(warn) && /could expose your sign-in/.test(warn),
        `${L} ${id}: its one sign-in decision on its row — the sheet's line, the sign-in named from your list, its warning — unticked; Deny, Review…, Start (${line} / ${JSON.stringify(name)})`);
    }
    check((await startOf('ra')).disabled === false && !(await page.$(`${row('ra')} [data-row-signed-out]`)), `${L} ra runs on the workspace's model either way: Start is there, unticked`);
    check((await startOf('rb')).disabled === true && (await text(`${row('rb')} [data-row-signed-out]`)) === ROW_OUT, `${L} rb would start signed out: "${ROW_OUT}", Start disabled until the tick (${JSON.stringify(await startOf('rb'))})`);
    check(JSON.stringify(await acts('rt')) === '["Deny","Review…"]' && !(await page.$(`${row('rt')} input[data-row-signin]`)), `${L} the sign-in's line with a trust line: the sheet's — Deny and Review… (${(await acts('rt')).join(' | ')})`);
    check(!(await text(TRAY)).includes('·'), `${L} no "·" in the list with its ticks`);
    const lay = await page.$eval(row('rb'), (li) => { const t = li.querySelector('.tx').getBoundingClientRect(), x = li.querySelector('.acts').getBoundingClientRect(); return { right: x.left >= t.right - 1, below: x.top >= t.bottom - 1 }; });
    check(width >= 640 ? lay.right : lay.below, `${L} the row's actions ${width >= 640 ? 'at its end' : 'under its text'} with the tick (${JSON.stringify(lay)})`);
    check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${L} no horizontal scroll`);
    await shotEl(page, row('rb'), `signin-row-tick-off${tag}`);
    await shot(page, `signin-rows${tag}`, { fullPage: false });
    // Start, disabled, sends nothing; a script's click and an early one tick nothing
    await page.click(`${row('rb')} button[data-send]`, { force: true });
    await page.$eval(`${row('rb')} input[data-row-signin]`, (e) => e.click());
    await page.waitForTimeout(150); // (a negative)
    check(sentTo(/\/rb\/approve$/).length === 0 && (await tickOf('rb')).checked === false, `${L} a click on the disabled Start sends nothing; a scripted click ticks nothing`);
    await close(); await open();
    await page.click(`${row('rb')} input[data-row-signin]`, { force: true });
    check((await tickOf('rb')).checked === false, `${L} a click the moment the list shows ticks nothing (${JSON.stringify(await tickOf('rb'))})`);
    // the person's own click, once armed: ticked, the line goes, Start comes — and waits a moment again
    await armed(['bx-agent-dock', 'bx-agent-needs', 'li[data-id="rb"] input[data-row-signin]']);
    await page.click(`${row('rb')} input[data-row-signin]`);
    check((await tickOf('rb')).checked && !(await page.$(`${row('rb')} [data-row-signed-out]`)) && (await startOf('rb')).disabled === false, `${L} ticked by your own click: the signed-out line goes, Start is enabled`);
    await shotEl(page, row('rb'), `signin-row-tick-on${tag}`);
    await page.click(`${row('rb')} button[data-send]`, { force: true });
    await page.waitForTimeout(150);
    check(sentTo(/\/rb\/approve$/).length === 0, `${L} …and waits a moment again: a click right after the tick sends nothing`);
    await settle();
    await page.click(`${row('rb')} button[data-send]`);
    check(await gone('rb') && /"signin":true/.test(body('rb')), `${L} rb started from its row, ticked (${body('rb')})`);
    // never remembered: ticked, the list closed and opened again — unticked
    await settle();
    await armed(['bx-agent-dock', 'bx-agent-needs', 'li[data-id="ra"] input[data-row-signin]']);
    await page.click(`${row('ra')} input[data-row-signin]`);
    const was = (await tickOf('ra')).checked;
    await close(); await open(); await page.waitForSelector(row('ra'));
    check(was && (await tickOf('ra')).checked === false, `${L} a tick is forgotten when the list closes (ticked ${was}, then ${JSON.stringify(await tickOf('ra'))})`);
    await settle();
    await page.click(`${row('ra')} button[data-send]`);
    check(await gone('ra') && !/"signin"/.test(body('ra')), `${L} ra started from its row, unticked: nothing of the sign-in sent (${body('ra')})`);
    await close();

    // ---- the sheet's twins: one body for the row's Start and the sheet's, in each tick state ----
    await review('sa'); await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`); await decided('sa');
    check(body('ra') === body('sa') && /"knows":\[[^\]]*"seen-text"/.test(body('ra')), `${L} unticked: the row's Start sends exactly what the sheet's sends (${body('ra')}${body('ra') === body('sa') ? '' : ` vs ${body('sa')}`})`);
    await review('sb');
    a = await allowOf();
    check(!!(await page.$(`${SHEET} [data-signed-out]`)) && a.label === START_OUT && !a.primary, `${L} with a saved sign-in, unticked: the sheet's signed-out line, "${START_OUT}" the secondary (${JSON.stringify(a)})`);
    await armed(['bx-agent-dock', 'bx-agent-approve', 'input[data-signin]']);
    await page.click(`${SHEET} input[data-signin]`);
    a = await allowOf();
    check(a.label === 'Start' && a.primary && !(await page.$(`${SHEET} [data-signed-out]`)), `${L} …ticked: Start, the primary (${JSON.stringify(a)})`);
    await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`); await decided('sb');
    check(body('rb') === body('sb'), `${L} ticked: the row's Start sends exactly what the sheet's sends (${body('rb')}${body('rb') === body('sb') ? '' : ` vs ${body('sb')}`})`);
    // started signed out — the sheet's choice: nothing of the sign-in is sent
    await review('so'); await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    check((await allowOf()).label === START_OUT, `${L} so: "${START_OUT}"`);
    await page.click(`${SHEET} button[data-allow]`); await decided('so');
    check(!!sentTo(/\/so\/approve$/).length && !/"signin"/.test(body('so')), `${L} started signed out from the sheet: no sign-in sent (${body('so')})`);

    S.requests = []; await refresh();
    for (const sg of (await claude()).signins) await ctx.request.delete(`${API}/${sg.id}`);
    await closeCtx(ctx, page);
    log(`agentSigninRows ${L}: done`);
  }
  check(!seen.join('\n').includes(TOKEN_MARK), 'no answer of the sign-in routes carried the token');
  done();
}

module.exports = { agentSigninRows };

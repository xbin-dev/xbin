// hack/ui-harness/passes/agentsigninrows.js — a tile agent's start and its
// coding agent's sign-in, decided in xbin's chrome (D266, D267, D268): on
// agentchrome.js's faked delegation (fakeDelegation: nothing is started),
// with xbind's own sign-in store — the sheet's in-place card runs xbind's
// guided sign-in on fakebin's `claude setup-token` (run.sh puts it first on
// xbind's PATH), the rows name the saved sign-in from the person's own list.
// The starts are in the shape this xbind files them: approving one is
// accepting the saved sign-in it names (signInWithStart, D268).
//
// (a) the sheet's signed-out line: a start that would begin signed out says
//     so above its buttons and makes "Start signed out — it will wait for
//     you to sign in" the secondary; with no saved sign-in the card is in
//     place — signed in through it, the sheet names the sign-in as a red
//     warning (no tick), the signed-out line goes and Start is the primary
//     again, and what Start sends accepts it (knows signin-with-start, the
//     sign-in shown in seen). "Start without my sign-in" — the sheet's one
//     quiet control — says what it then runs on, brings the signed-out line
//     back, makes Start wait again, and sends signin: false.
// (c) the rows of Waiting for you: a start that names the sign-in offers
//     Start like any other, the sign-in's warning and name on the row — no
//     tick, no disabled Start, no opt-out; a click before the row is armed
//     sends nothing; Start sends exactly what the sheet's Start sends; with
//     a trust line it is Deny and Review…; with no saved sign-in the row is
//     Deny and Review… and says why.
// (d) "accepting 6 times is not great": six starts on the saved sign-in —
//     Select all selects all six; the bar shows the warning itself before
//     its Allow (YOUR SIGN-IN, "6 of these run on your sign-in", the
//     sign-in's name from the person's own list, the risk); a click the
//     moment it shows, and Enter, send nothing; a change of the selection
//     (the warning's count) makes it wait again; one Allow selected sends
//     six approvals, each exactly its row's own Start (the word, the
//     sign-in its row showed, once, nothing remembered).
// Light, 1280 and 430: signin-row-*.png, signin-sheet-*.png, signin-group-*.png.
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
const ROW_HOLD = "Claude Code isn't signed in here — Review… to sign in";
const SHEET_OUT = "Claude Code would start signed out, and your workspace agent can't sign it in. Use your sign-in for this session above, or sign in there. Started signed out, it waits for you to sign in, its brief held until you do.";
const START_OUT = 'Start signed out — it will wait for you to sign in';
const SHEET_WITHOUT = "Without your sign-in Claude Code would start signed out, and your workspace agent can't sign it in. Started signed out, it waits for you to sign in, its brief held until you do."; // (SIGNED_OUT.without)
const FACT = 'This session runs on your Claude Code sign-in.', RISK = 'Your workspace agent directs it and reads what it prints, so what it tells the coding agent could expose your sign-in.'; // (offerWords)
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
    signIn: 'connector', signInWithStart: true, prompt: BRIEF, choices: { harnesses: HARNESSES }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } } });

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
    const acts = (id) => page.$$eval(`${row(id)} .acts button:not([data-ask-changes])`, /* (D269: the words, agentdecide.js) */ (bs) => bs.map((b) => b.textContent.trim())).catch(() => []);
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
    // signed in through the card: xbind's guided sign-in — the link, the code — saved, and named at once as what the session runs on
    await page.click(`${CARD} button.start`);
    await page.waitForSelector(`${CARD} input.code:not([disabled])`, { timeout: 20000 });
    check(/^https:\/\/claude\.com\/cai\/oauth\/authorize\?/.test(await page.getAttribute(`${CARD} a.open`, 'href') || ''), `${L} the card shows the CLI's link, read by xbind`);
    await page.fill(`${CARD} input.code`, CODE);
    await page.press(`${CARD} input.code`, 'Enter');
    await page.waitForSelector(`${SHEET} [data-row="signin"][data-signin-with-start="with"]`, { timeout: 30000 });
    const saved = (await claude()).signins;
    const sid = saved.length === 1 ? saved[0].id : '';
    await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').shadowRoot.querySelector('[data-signed-out]'));
    a = await allowOf();
    const srow = await text(`${SHEET} [data-row="signin"]`);
    check(saved.length === 1 && saved[0].default && (await page.$eval(`${SHEET} [data-row="signin"]`, (e) => e.dataset.signinId)) === sid && !(await page.$(`${SHEET} input[data-signin]`))
      && /YOUR SIGN-IN/.test(srow) && srow.includes(FACT) && srow.includes(RISK) && /Start without my sign-in/.test(srow) && a.label === 'Start' && a.primary && !a.out,
      `${L} signed in on the sheet: one sign-in saved, named at once as a red warning — no tick — and Start is the primary again (${JSON.stringify(saved.map((x) => [x.id, x.name, x.default]))} ${JSON.stringify(a)} / ${srow})`);
    await page.waitForFunction(() => { const n = [...document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').shadowRoot.querySelectorAll('[data-row="signin"] bx-agent-signin[view="name"]')][0];
      return n && n.shadowRoot.querySelector('.label')?.dataset.known === 'true'; });
    await shot(page, `signin-sheet-with-signin${tag}`, { fullPage: false });
    await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`);
    await decided('n1');
    check(body('n1').includes('"signin-with-start"') && !/"signin":/.test(body('n1')) && body('n1').includes(`"signInId":"${sid}"`), `${L} …and Start accepts the sign-in, the one the sheet showed (${body('n1')})`);

    // ---- (c) the rows, with the saved sign-in ----
    S.requests = [start('ra', { signInId: sid }), start('rb', { signIn: 'needed', signInId: sid }), start('sa', { signInId: sid }), start('sb', { signIn: 'needed', signInId: sid }),
      start('so', { signIn: 'needed', signInId: sid }), start('rt', { signInId: sid, signInTrust: { tile: TILE, basis: 'tb_rows', ownerKind: 'org', owner: 'sales', ownerName: 'Sales', editors: ['dev1'], allowed: true } })];
    await refresh(); await close(); await open(); await page.waitForSelector(row('rt'));
    const startOf = (id) => page.$eval(`${row(id)} button[data-send]`, (b) => ({ label: b.textContent.trim(), disabled: b.disabled, primary: b.classList.contains('primary') })).catch(() => null);
    // a click the moment the list shows sends nothing (the row's Start is armed like the sheet's)
    await page.click(`${row('rb')} button[data-send]`, { force: true });
    await page.waitForTimeout(150); // (a negative)
    check(sentTo(/\/rb\/approve$/).length === 0, `${L} a click the moment the list shows sends nothing`);
    await settle();
    for (const id of ['ra', 'rb']) {
      const warn = await text(`${row(id)} [data-row-signin-with]`), risk = await text(`${row(id)} [data-row-signin-risk]`);
      const name = await page.evaluate((i) => { const li = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelector(`li[data-id="${i}"]`);
        const n = li && li.querySelector('[data-row-signin-with] bx-agent-signin[view="name"]'); return n ? { sid: n.getAttribute('sid'), known: n.shadowRoot.querySelector('.label')?.dataset.known, label: n.shadowRoot.textContent.trim() } : null; }, id);
      check(JSON.stringify(await acts(id)) === '["Deny","Review…","Start"]' && !(await page.$(`${row(id)} input[data-row-signin]`)) && !(await page.$(`${row(id)} [data-signin-without]`))
        && /YOUR SIGN-IN/.test(warn) && warn.includes(FACT) && risk === RISK && name && name.sid === sid && name.known === 'true' && name.label === saved[0].name
        && (await startOf(id)).disabled === false && !(await page.$(`${row(id)} [data-row-signed-out]`)),
        `${L} ${id}: Start like any other, the sign-in's warning and name on the row — no tick, no opt-out (${warn} / ${JSON.stringify(name)} / ${JSON.stringify(await startOf(id))})`);
    }
    check(JSON.stringify(await acts('rt')) === '["Deny","Review…"]' && !(await page.$(`${row('rt')} [data-row-signin-with]`)), `${L} with a trust line, trusting is the sheet's: Deny and Review… (${(await acts('rt')).join(' | ')})`);
    check(!(await text(TRAY)).includes('·'), `${L} no "·" in the list with its sign-ins`);
    const lay = await page.$eval(row('rb'), (li) => { const t = li.querySelector('.tx').getBoundingClientRect(), x = li.querySelector('.acts').getBoundingClientRect(); return { right: x.left >= t.right - 1, below: x.top >= t.bottom - 1 }; });
    check(width >= 640 ? lay.right : lay.below, `${L} the row's actions ${width >= 640 ? 'at its end' : 'under its text'} with the sign-in's warning (${JSON.stringify(lay)})`);
    check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${L} no horizontal scroll`);
    await shotEl(page, row('rb'), `signin-row-with-signin${tag}`);
    await shot(page, `signin-rows${tag}`, { fullPage: false });
    await page.click(`${row('rb')} button[data-send]`);
    check(await gone('rb') && body('rb').includes('"signin-with-start"') && !/"signin":/.test(body('rb')) && body('rb').includes(`"signInId":"${sid}"`), `${L} rb started from its row, on the sign-in it names (${body('rb')})`);
    await settle();
    await page.click(`${row('ra')} button[data-send]`);
    check(await gone('ra') && body('ra').includes('"signin-with-start"'), `${L} ra started from its row (${body('ra')})`);
    await close();

    // ---- the sheet's twins: one body for the row's Start and the sheet's ----
    await review('sa'); await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`); await decided('sa');
    check(body('ra') === body('sa') && /"knows":\[[^\]]*"seen-text"/.test(body('ra')), `${L} the row's Start sends exactly what the sheet's sends (${body('ra')}${body('ra') === body('sa') ? '' : ` vs ${body('sa')}`})`);
    await review('sb');
    a = await allowOf();
    check(!(await page.$(`${SHEET} [data-signed-out]`)) && a.label === 'Start' && a.primary, `${L} on the sign-in it names, it starts signed in: Start, the primary (${JSON.stringify(a)})`);
    await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`); await decided('sb');
    check(body('rb') === body('sb'), `${L} …the row's Start and the sheet's: one body (${body('rb')}${body('rb') === body('sb') ? '' : ` vs ${body('sb')}`})`);
    // "Start without my sign-in" — the sheet's one quiet control: it says what it runs on then, the signed-out line comes back, Start waits again
    await review('so'); await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} [data-signin-without="out"]`);
    await page.waitForSelector(`${SHEET} [data-signed-out]`);
    a = await allowOf();
    const optRow = await text(`${SHEET} [data-row="signin"]`);
    const waits = await page.$eval(`${SHEET} button[data-allow]`, (b) => b.getAttribute('aria-disabled'));
    check((await text(`${SHEET} .banner[data-signed-out]`)) === SHEET_WITHOUT && a.label === START_OUT && !a.primary && /^Starts without your sign-in\./.test(optRow) && /Use my sign-in/.test(optRow) && waits === 'true',
      `${L} opted out: "${optRow}", the signed-out line, "${START_OUT}" the secondary — and it waits again (${JSON.stringify(a)} ${waits})`);
    await shot(page, `signin-sheet-optout${tag}`, { fullPage: false });
    await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`); await decided('so');
    check(/"signin":false/.test(body('so')) && body('so').includes('"signin-with-start"'), `${L} started without the sign-in: signin: false, said (${body('so')})`);

    // ---- (d) six starts on the sign-in: Select all, the bar's warning, one armed Allow selected ----
    const SIX = ['x1', 'x2', 'x3', 'x4', 'x5', 'x6'];
    S.requests = SIX.map((id) => start(id, { signInId: sid }));
    await refresh(); await open(); await page.waitForSelector(row('x6'));
    const barAllow = () => page.$eval(`${TRAY} [data-bar-allow]`, (b) => ({ label: b.textContent.trim(), armed: b.getAttribute('aria-disabled') === 'false' })).catch(() => null);
    const sixSent = () => sentTo(/\/x\d\/approve$/).length;
    check((await text(`${TRAY} [data-select-all]`)) === 'Select all that can be allowed (6)', `${L} "Select all that can be allowed (6)": the six on the sign-in (${await text(`${TRAY} [data-select-all]`)})`);
    await page.click(`${TRAY} [data-select-all]`);
    await page.waitForSelector(`${TRAY} [data-bar-signin]`);
    const b0 = await barAllow();
    await page.click(`${TRAY} [data-bar-allow]`, { force: true });
    await page.waitForTimeout(150); // (a negative)
    check(b0 && b0.label === 'Allow selected (6)' && !b0.armed && sixSent() === 0, `${L} six selected: Allow selected (6) — a click the moment it shows sends nothing (${JSON.stringify(b0)})`);
    await page.waitForFunction(() => { const n = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs').shadowRoot.querySelector('[data-bar-signin] bx-agent-signin[view="name"]');
      return n && n.shadowRoot.querySelector('.label')?.dataset.known === 'true'; }, null, { timeout: 5000 });
    const w6 = await text(`${TRAY} [data-bar-signin]`);
    const names = await page.$$eval(`${TRAY} [data-bar-signin] bx-agent-signin[view="name"]`, (els) => els.map((e) => [e.getAttribute('sid'), e.shadowRoot.textContent.trim()]));
    const first = await page.$eval(`${TRAY} [data-bar]`, (b) => { const w = b.querySelector('[data-bar-signin]'), a = b.querySelector('[data-bar-allow]'); return (w.compareDocumentPosition(a) & Node.DOCUMENT_POSITION_FOLLOWING) > 0; });
    check(/^YOUR SIGN-IN/.test(w6) && w6.includes('6 of these run on your sign-in') && JSON.stringify(names) === JSON.stringify([[sid, saved[0].name]])
      && w6.includes('Your workspace agent directs these sessions and reads what they print, so what it tells their coding agents could expose your sign-in.') && first,
      `${L} the bar's warning, before its Allow: YOUR SIGN-IN, the count, the sign-in's name once, the risk (${w6} / ${JSON.stringify(names)})`);
    check(!w6.includes('·') && (await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1)), `${L} no "·" in the bar, no horizontal scroll`);
    await armed(['bx-agent-dock', 'bx-agent-needs', 'button[data-bar-allow]']);
    // a change of the selection — the warning says 5 — waits again
    await page.click(`${row('x6')} input.pick`);
    const b5 = await barAllow();
    check(b5 && b5.label === 'Allow selected (5)' && !b5.armed && /5 of these run on your sign-in/.test(await text(`${TRAY} [data-bar-signin]`)), `${L} one unselected: the warning says 5, and Allow selected waits again (${JSON.stringify(b5)})`);
    await page.click(`${row('x6')} input.pick`);
    await armed(['bx-agent-dock', 'bx-agent-needs', 'button[data-bar-allow]']);
    await page.focus(`${TRAY} [data-bar-allow]`); await page.keyboard.press('Enter');
    await page.waitForTimeout(150); // (a negative)
    check(sixSent() === 0, `${L} Enter on Allow selected decides nothing`);
    await page.$eval(TRAY, (e) => { e.scrollTop = 0; });
    await shot(page, `signin-group-bar${tag}`, { fullPage: false });
    await shotEl(page, `${TRAY} [data-bar]`, `signin-group-bar-only${tag}`);
    await page.click(`${TRAY} [data-bar-allow]`);
    await page.waitForSelector(`${TRAY} [data-group-done]`, { timeout: 15000 });
    const bodies = SIX.map((id) => (sentTo(new RegExp(`/${id}/approve$`))[0] || {}).body || null);
    check(bodies.every((b) => b && JSON.stringify(b) === body('ra')) && bodies.every((b) => b.grant === 'once' && !b.remember && !('signin' in b) && b.seen.signInId === sid && b.knows.includes('signin-with-start'))
      && /6 allowed/.test(await text(`${TRAY} [data-group-done]`)) && S.requests.every((r) => r.state === 'approved'),
      `${L} one Allow selected: six approvals, each its row's own Start — the word, the sign-in its row showed, once, nothing remembered (${JSON.stringify(bodies[0])})`);
    await close();

    S.requests = []; await refresh();
    for (const sg of (await claude()).signins) await ctx.request.delete(`${API}/${sg.id}`);
    await closeCtx(ctx, page);
    log(`agentSigninRows ${L}: done`);
  }
  check(!seen.join('\n').includes(TOKEN_MARK), 'no answer of the sign-in routes carried the token');
  done();
}

module.exports = { agentSigninRows };

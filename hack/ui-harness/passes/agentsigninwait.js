// hack/ui-harness/passes/agentsigninwait.js — a tile agent the person's
// workspace agent started that comes up signed out (D267), against a
// production-mode xbind of its own (journey.js boot: --isolate, the
// release's build of the workspace agent, the scripted model, and the
// scripted coding agent planted in the tile, run with --require-login: it
// is signed out until a sign-in reaches it). The person has a saved
// sign-in for it; the sheet names it and Start would accept it (D268), but
// the person picks "Start without my sign-in", so the session comes up
// signed out and waits for its person:
//
// (1) its row says needsSignin — and what the agent reads of it names no
//     sign-in; the dock's Waiting for you lists "… needs you to sign in"
//     with Sign in…;
// (2) Sign in… opens the tile's window on that session: its card says the
//     workspace agent started it and offers "Use my <name> sign-in in this
//     session", armed like Allow;
// (3) the person's click restarts the session on that sign-in: the session
//     that takes its place is signed in, the brief the start was approved
//     with is sent there exactly once, Waiting for you no longer lists it,
//     and still exactly one sign-in is saved.
//
// Screenshots (light): signin-agent-started-card(-430).png — the card with
// "Use my … sign-in in this session". Needs HARNESS_ISOLATE=1, make sealed.
'use strict';
const { checker, log, shot, shotEl, OUT, sleep, fr, waitFor } = require('../lib');
const J0 = require('./journey');
const R = require('./wsagentpage');
const { toggleApprovals } = require('./dockpanel');

const DOCK = 'bx-agent-dock', TRAY = `${DOCK} bx-agent-needs`, SHEET = `${DOCK} bx-agent-approve`;
const TILE = 'apps/eui';
const FAKE = 'fake'; // the scripted coding agent planted in the tile (journey.js boot, XBIN_AGENT_FAKE), with claude's sign-in
const PERSON = { id: 'ada', name: 'Ada Admin', password: require('crypto').randomBytes(12).toString('base64url') }; // (made per run, never logged)
const SECRET = 'sk-ant-oat01-FAKEFAKE-harness-signin-wait-0001'; // an obvious fake: the scripted agent takes any token
const GOAL = 'Turn the eui page into a scoreboard for two teams';
const BRIEF = { tile: TILE, goal: `${GOAL}: a name and a score each, plus and minus buttons, and a reset.`, done_when: 'Opening apps/eui shows both teams and their scores, and the buttons change them.',
  leave_alone: 'Other tiles.', check_by: 'Open the page and press each button once.' };
const ws = (words, steps) => `${words}\nws: ${steps.join(' ;; ')}`;
const j = (name, args) => `${name} ${JSON.stringify(args)}`;
const until = async (fn, ms = 60000, every = 250) => { const end = Date.now() + ms; for (;;) { const v = await fn(); if (v || Date.now() > end) return v; await sleep(every); } };

/** login(browser, X, opts): the person's own session on the pass's xbind. */
async function login(browser, X, opts = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 1, colorScheme: 'light', ...opts });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => log(`agentSigninWait: PAGE ERROR ${e.message}`));
  await page.goto(`${X.url}/login`);
  await page.fill('input[name=username]', PERSON.id);
  await page.fill('input[name=password]', PERSON.password);
  await Promise.all([page.waitForNavigation(), page.click('button')]);
  return { ctx, page };
}

function caller(ctx, X) {
  return async (method, p, data) => {
    const r = await ctx.request.fetch(`${X.url}${p.startsWith('/api/') ? p : `/api/xbin${p}`}`, { method, ...(data !== undefined ? { data } : {}), failOnStatusCode: false, timeout: 120000 });
    const text = await r.text();
    let json = null;
    try { json = JSON.parse(text); } catch { /* not JSON */ }
    return { status: r.status(), data: json, text };
  };
}

async function agentSigninWait(browser) {
  const { check, skip, done } = checker('agent-signin-wait');
  const why = J0.noJourney();
  if (why) { skip(`a signed-out tile agent the workspace agent started (D267): ${why}`); done(); return; }
  const X = await J0.boot('signinwait', { fake: { tile: TILE, args: ['--require-login'] } });
  const contexts = [];
  try {
    const { ctx, page } = await J0.openPage(browser, 'agentSigninWait');
    contexts.push(ctx);
    const J = J0.journey('signinwait', () => page);
    await J0.firstLogin(J, page, X);
    await J0.firstRunSheet(J, page, PERSON);
    const call = caller(ctx, X);
    const made = await call('POST', '/create', { path: TILE, runtime: 'static', title: 'eui' });
    check(made.status === 200, `the empty page tile ${TILE} is made, the person's own (${made.status} ${made.text.slice(0, 120)})`);
    const pasted = await call('POST', '/agent/signins', { harness: FAKE, secret: SECRET, name: 'Personal' });
    const mine = async () => (((await call('GET', '/agent/signins')).data || {}).harnesses || []).find((h) => h.id === FAKE)?.signins || [];
    check(pasted.status >= 200 && pasted.status < 300 && (await mine()).length === 1, `the person saves a sign-in for the scripted coding agent (${pasted.status} ${pasted.status < 300 ? '' : pasted.text.slice(0, 160)})`);
    const all = async () => ((await call('GET', '/term/sessions?origin=agent&compact=1')).data || []).filter((x) => (x.cwd || '').replace(/^\/+|\/+$/g, '') === TILE);

    // ---- the brief and its start, approved on the sheet without the sign-in's line ----
    await page.goto(`${X.url}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    const f = await R.agentFrame(page);
    await R.say(f, ws('make eui a scoreboard', ['workspace_map', j('tile_agent_brief', BRIEF)]), 120000);
    const sid = await f.evaluate(() => globalThis.wsAgentPage.testApi().sel);
    const brief = ((((await call('GET', `/api/${R.AGENT}/ws/sessions/${sid}/cards`)).data) || {}).briefs || []).find((b) => b.tile === TILE);
    check(!!brief, `the agent wrote a brief for ${TILE}`);
    await R.say(f, ws('go ahead', [j('tile_agent_start', { brief: brief && brief.id })]), 120000);
    const req = await until(async () => (((await call('GET', '/delegate/requests')).data || {}).requests || []).find((r) => r.state === 'pending' && r.kind === 'session'), 60000);
    check(!!req, `the start waits for the person (${req && req.id})`);
    await f.waitForSelector('.wsc-brief [data-marker="approval"]', { timeout: 60000 });
    await f.click('.wsc-brief [data-marker="approval"]');
    await page.waitForSelector(`${SHEET} [role="dialog"]`);
    await page.selectOption(`${SHEET} [data-select="harness"]`, FAKE);
    await page.waitForSelector(`${SHEET} [data-row="signin"][data-signin-with-start="with"]`, { timeout: 10000 });
    check(!(await page.$(`${SHEET} input[data-signin]`)) && /This session runs on your/.test(await page.textContent(`${SHEET} [data-row="signin"]`)),
      'the sheet names the saved sign-in Start would accept — no tick (D268) — and the person picks "Start without my sign-in"');
    await page.click(`${SHEET} [data-signin-without="out"]`);
    await page.waitForSelector(`${SHEET} [data-opted-out]`);
    await R.armed(page, ['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
    await page.click(`${SHEET} button[data-allow]`);
    const used = await until(async () => { const r = (await call('GET', `/delegate/requests/${req.id}`)).data; return r && ['used', 'failed'].includes(r.state) ? r : null; }, 120000);
    check(used && used.state === 'used' && used.chosen && used.chosen.provider === FAKE && !used.useSignin, `the start opened, on the scripted agent, without the sign-in (${JSON.stringify(used && { chosen: used.chosen, useSignin: used.useSignin })})`);
    if (await page.$(`${SHEET} [role="dialog"]`)) await page.keyboard.press('Escape');

    // ---- (1) it comes up signed out and waits for its person ----
    const waiting = await until(async () => { const ss = await all(); return ss.length === 1 && ss[0].needsSignin ? ss[0] : null; }, 120000);
    check(!!waiting, `the session comes up signed out: its row says needsSignin (${JSON.stringify(waiting || (await all()))})`);
    if (!waiting) return;
    check(!JSON.stringify(waiting).includes('Personal') && !('signin' in waiting), `what the agent reads of it names no sign-in (${JSON.stringify(waiting)})`);
    await toggleApprovals(page);
    const ROW = `${TRAY} li[data-kind="session"][data-id="${waiting.id}"]`;
    await page.waitForSelector(ROW, { timeout: 30000 });
    const rowText = (await page.textContent(ROW)).replace(/\s+/g, ' ').trim();
    const act = (await page.textContent(`${ROW} button[data-act]`)).trim();
    check(/needs you to sign in/.test(rowText) && /started by your agent/.test(rowText) && /only you can sign in/.test(rowText) && act === 'Sign in…' && !rowText.includes('·'),
      `Waiting for you lists it: "${rowText}" — ${act}`);
    await shotEl(page, ROW, 'signin-agent-started-row');

    // ---- (2) Sign in… opens the tile's window on that session: its card offers the saved sign-in, for this session ----
    const USE = `bx-frame[src="${TILE}"] bx-agent-signin:not([view]) button.use`;
    const onCard = async (P) => {
      await P.waitForSelector('bx-shell', { timeout: 30000 });
      await waitFor(P, (t, a) => { const api = t.frameFor(a.tile)?.testApi(); return !!api && api.tabs.some((_, i) => { const ag = api.agent(i); return !!ag && ag.sessionId === a.id && !!ag.signin && !!ag.signin.usable; }); },
        { tile: TILE, id: waiting.id }, { timeout: 60000, label: 'the tile\'s window on the session, its card offering the saved sign-in' });
      await P.waitForSelector(USE, { timeout: 30000 });
    };
    // (the looks first, light, each in a context of its own: the click is made on the page that followed Sign in…)
    for (const width of [1280, 430]) {
      const tag = width < 640 ? '-430' : '';
      const V = await login(browser, X, { viewport: { width, height: 900 } });
      contexts.push(V.ctx);
      try {
        await V.page.goto(`${X.url}/?tile=${TILE}&session=${encodeURIComponent(waiting.id)}`);
        await onCard(V.page);
        await sleep(700);
        await shotEl(V.page, `bx-frame[src="${TILE}"] .pop`, `signin-agent-started-card${tag}`).catch(() => shot(V.page, `signin-agent-started-card${tag}`, { fullPage: false }));
        if (!tag) await shot(V.page, 'signin-agent-started-page', { fullPage: false });
      } catch (e) {
        await shot(V.page, `signin-agent-started-card${tag}-failed`, { fullPage: false }).catch(() => {});
        check(false, `${width} px: the card on the session (${e.message.split('\n')[0]})`);
      }
      await V.ctx.close(); contexts.pop();
    }
    await Promise.all([page.waitForNavigation({ timeout: 30000 }), page.click(`${ROW} button[data-act]`)]);
    await onCard(page); // (the shell takes the link's session off the URL as it lands: the window on it is the proof)
    check(true, 'Sign in… lands on the tile and that session: its window shows the session\'s card');
    const card = await fr(page, TILE, (fa, t, id) => { const i = fa.tabs.findIndex((_, k) => fa.agent(k)?.sessionId === id); const s = fa.agent(i).signin; return { byAgent: s.byAgent, usable: s.usable && s.usable.name, phase: s.phase }; }, waiting.id);
    const label = (await page.textContent(USE)).trim();
    const hint = (await page.textContent(`bx-frame[src="${TILE}"] bx-agent-signin:not([view]) [data-agent-started]`).catch(() => '')).replace(/\s+/g, ' ').trim();
    check(card.byAgent && card.usable === 'Personal' && label === 'Use my Personal sign-in in this session' && /Your workspace agent started this session/.test(hint) && /sent once it is signed in/.test(hint),
      `the card: the agent started it, and the saved sign-in for this session ("${label}"; ${hint})`);

    // ---- (3) the person's own click: it restarts on that sign-in, and the held brief goes in once ----
    await page.locator(`${USE}[aria-disabled="false"]`).click({ timeout: 15000 });
    const next = await until(async () => { const ss = (await all()).filter((s) => s.id !== waiting.id && s.status !== 'ended'); return ss.length === 1 && !ss[0].needsSignin && (ss[0].turn >= 1 || ss[0].status === 'idle' || ss[0].pending > 0) ? ss[0] : null; }, 120000);
    check(!!next, `the session restarts, signed in (${JSON.stringify(next || (await all()))})`);
    if (next) {
      const evs = async (id) => (((await call('GET', `/term/sessions/${encodeURIComponent(id)}/events`)).data || {}).events || []);
      const briefs = async (id) => (await evs(id)).filter((e) => e.type === 'message.delta' && e.data && e.data.role === 'user' && String(e.data.text || '').includes(GOAL)).length;
      await sleep(3000); // (a negative: no second copy comes)
      const n = await briefs(next.id);
      const said = (await evs(next.id)).filter((e) => e.type === 'notice').map((e) => (e.data && e.data.text) || '').join(' | ');
      check(n === 1, `the brief it was approved with is sent into it exactly once (${n}; ${said.slice(0, 200)})`);
      check(!JSON.stringify(next).includes('Personal') && !('signin' in next), `what the agent reads of the new session names no sign-in either (${JSON.stringify(next)})`);
    }
    const gone = await until(async () => !(await all()).some((s) => s.needsSignin), 30000);
    check(!!gone, 'no session of the tile waits for a sign-in any more');
    await page.goto(`${X.url}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    await toggleApprovals(page).catch(() => {});
    await page.waitForSelector(`${TRAY} .hd`, { timeout: 15000 }).catch(() => {});
    const rows = await page.$$eval(`${TRAY} li[data-id]`, (ls) => ls.map((l) => `${l.dataset.kind}:${l.textContent.replace(/\s+/g, ' ').trim().slice(0, 80)}`)).catch(() => []);
    check(!rows.some((r) => /needs you to sign in/.test(r)), `Waiting for you no longer lists it (${JSON.stringify(rows)})`);
    const kept = await mine();
    check(kept.length === 1 && kept[0].name === 'Personal', `still exactly one sign-in saved (${JSON.stringify(kept.map((x) => x.name))})`);
    log(`agentSigninWait: screenshots in ${OUT}`);
  } catch (e) {
    check(false, `the pass stopped: ${e.message.split('\n')[0]}`); // (said, not lost under done's own throw)
    log(`agentSigninWait: ${e.stack}`);
  } finally {
    for (const c of contexts) await c.close().catch(() => {});
    await X.stop();
    done();
  }
}

module.exports = { agentSigninWait };

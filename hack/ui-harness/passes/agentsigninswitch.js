// hack/ui-harness/passes/agentsigninswitch.js — covers D361: the Agent
// tab's sign-in line is a menu that switches THIS open session to another
// sign-in, on the real API with the scripted coding agent (it signs in the
// way Claude Code does: a saved token in its environment), unisolated:
//   1. two saved sign-ins, Personal (the default) and Work; two sessions on
//      the admin's own tile, both on Personal;
//   2. the first tab's line opens the menu: "Sign in with", Personal
//      ticked, Work offered, Add a sign-in…, Sign-ins…; no middle dot;
//   3. Work chosen: the tab restarts in place on it — its line says "your
//      saved sign-in: Work", the session says "Now signed in with Work.",
//      the agent's own word on its account is Work's token — and the
//      default is still Personal, the other session still the same one;
//   4. a turn at work: the switch waits for it ("Switches to Personal when
//      this turn ends", the one working mark), which xbind keeps with the
//      session: Cancel takes it back there, and chosen again it goes once
//      the turn ended, with the window closed and the message sent meanwhile
//      answered on Personal — in the tab it had.
// Both themes, 1400 wide: agent-signin-switch-menu-{dark,light}.png.
'use strict';
const { URL, login, closeCtx, openShell, usePersonalScreen, openTile, fr, waitFor, shotEl, checker } = require('../lib');

const TILE = 'apps/agent-switch'; // the admin's own tile, made here
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const PERSONAL = 'sk-ant-oat01-FAKEFAKE-switch-personal-0001', WORK = 'sk-ant-oat01-FAKEFAKE-switch-work-0002'; // obvious fakes
const enc = encodeURIComponent;

async function agentSigninSwitch(browser) {
  const { check, skip, done } = checker('agent-signin-switch');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent is a host path: run it unisolated'); return done(); }
  for (const scheme of ['dark', 'light']) {
    const L = `[${scheme}]`;
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 1000 }, colorScheme: scheme });
    const errs = [];
    page.on('pageerror', (e) => errs.push(e.message));
    const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
    const sessions = async () => ((await get(`/term/sessions?cwd=${enc(TILE)}`)) || []).map((s) => s.id);
    for (const id of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${enc(id)}`);
    for (const h of (await get('/agent/signins'))?.harnesses || []) for (const s of h.signins || []) await ctx.request.delete(`${API}/agent/signins/${s.id}`);
    await ctx.request.put(`${API}/agent/signins/policy`, { data: { enabled: true } });
    await ctx.request.post(`${API}/agent/signins`, { data: { harness: 'fake', secret: PERSONAL, name: 'Personal' } });
    await ctx.request.post(`${API}/agent/signins`, { data: { harness: 'fake', secret: WORK, name: 'Work' } });
    const made = await ctx.request.post(`${API}/create`, { data: { path: TILE, owner: 'user:admin', runtime: 'static', title: 'Agent switch' } });
    if (!made.ok() && made.status() !== 409) check(false, `${L} the admin's own tile ${TILE} is made (${made.status()} ${await made.text()})`);

    // ---- 1. two sessions on Personal ----
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await fr(page, TILE, (f) => f.open('term'));
    const start = async () => {
      await fr(page, TILE, (f) => f.newAgent());
      await waitFor(page, (t, p) => !(t.frameFor(p)?.testApi().agent()?.sessionId) && (t.frameFor(p)?.testApi().agent()?.provider) !== undefined, TILE, { timeout: 15000, label: 'a new agent tab, providers loaded' });
      await fr(page, TILE, (f) => f.agent().setProvider('fake'));
      await fr(page, TILE, (f) => f.agent().send('hello'));
      await waitFor(page, (t, p) => t.frameFor(p)?.testApi().agent()?.status === 'idle' && /your saved sign-in: Personal/.test(t.frameFor(p)?.testApi().agent()?.signinChip || ''), TILE,
        { timeout: 20000, label: 'a session on Personal, its first turn done' });
      return fr(page, TILE, (f) => f.agent().sessionId);
    };
    const other = await start();
    const first = await start();
    const idx = await fr(page, TILE, (f) => f.tabs.findIndex((t) => t.id === f.agent().sessionId));

    // ---- 2. the menu ----
    await fr(page, TILE, (f, t, i) => f.agent(i).switcher.openMenu(), idx);
    await waitFor(page, (t, a) => t.frameFor(a.tile)?.testApi().agent(a.i)?.switcher?.open && t.frameFor(a.tile).testApi().agent(a.i).switcher.items.length > 3, { tile: TILE, i: idx }, { timeout: 10000, label: 'the menu opened' });
    const items = await fr(page, TILE, (f, t, i) => f.agent(i).switcher.items, idx);
    const by = Object.fromEntries(items.map((x) => [x.label, x]));
    check(items[0].kind === 'header' && items[0].label === 'Sign in with' && by.Personal?.checked && by.Work && !by.Work.disabled && !by.Work.checked
      && by['Add a sign-in…'] && by['Sign-ins…'], `${L} the menu: Personal ticked, Work offered, Add a sign-in…, Sign-ins… (${JSON.stringify(items.map((x) => [x.label, x.hint, x.checked, x.disabled]))})`);
    check(!JSON.stringify(items).includes('·'), `${L} no middle dot in the menu`);
    await shotEl(page, `${FRAME} .pop`, `agent-signin-switch-menu-${scheme}`);

    // ---- 3. Work: this session, in place ----
    await fr(page, TILE, (f, t, i) => f.agent(i).switcher.choose('Work'), idx);
    await waitFor(page, (t, a) => { const ag = t.frameFor(a.tile)?.testApi().agent(a.i); return !!ag && ag.sessionId && ag.sessionId !== a.sid && ag.status === 'idle' && /your saved sign-in: Work/.test(ag.signinChip || ''); },
      { tile: TILE, i: idx, sid: first }, { timeout: 30000, label: 'restarted in place on Work' });
    const now = await fr(page, TILE, (f, t, i) => f.agent(i).sessionId, idx);
    const evs = await (await ctx.request.get(`${API}/term/sessions/${enc(now)}/events`)).text();
    check(evs.includes('Now signed in with Work.') && !evs.includes('FAKEFAKE'), `${L} the session says it in one line, and no secret (${evs.length} bytes)`);
    await fr(page, TILE, (f, t, i) => f.agent(i).send('whoami'), idx);
    await waitFor(page, (t, a) => t.frameFor(a.tile)?.testApi().agent(a.i)?.status === 'idle', { tile: TILE, i: idx }, { timeout: 15000, label: 'whoami' });
    const who = await (await ctx.request.get(`${API}/term/sessions/${enc(now)}/events`)).text();
    check(/account: token …0002/.test(who), `${L} the agent's own word: Work's token`);
    const list = await get('/agent/signins');
    const fake = (list?.harnesses || []).find((h) => h.id === 'fake');
    check(fake && fake.signins.find((s) => s.default)?.name === 'Personal', `${L} the default is still Personal`);
    const live = await sessions();
    check(live.includes(other) && !live.includes(first) && live.includes(now), `${L} the other session is the same one, still running (${JSON.stringify(live)})`);

    // ---- 4. a turn at work: the switch waits ----
    await fr(page, TILE, (f, t, i) => f.agent(i).send('slow'), idx);
    await waitFor(page, (t, a) => t.frameFor(a.tile)?.testApi().agent(a.i)?.status === 'running', { tile: TILE, i: idx }, { timeout: 10000, label: 'a turn at work' });
    const choosePersonal = async () => {
      await fr(page, TILE, (f, t, i) => f.agent(i).switcher.openMenu(), idx);
      await waitFor(page, (t, a) => t.frameFor(a.tile)?.testApi().agent(a.i)?.switcher?.open, { tile: TILE, i: idx }, { timeout: 10000, label: 'the menu opened' });
      await fr(page, TILE, (f, t, i) => f.agent(i).switcher.choose('Personal'), idx);
    };
    await choosePersonal();
    const waits = (label) => waitFor(page, (t, a) => t.frameFor(a.tile)?.testApi().agent(a.i)?.switcher?.pending === a.label, { tile: TILE, i: idx, label }, { timeout: 10000, label: label ? 'xbind says what waits' : 'nothing waits' });
    await waits('Personal');
    const pend = await fr(page, TILE, (f, t, i) => f.agent(i).switcher.pending, idx);
    const mark = await page.locator(`${FRAME} bx-agent bx-agent-switch [data-switch-pending] .bx-working`).count();
    check(pend === 'Personal' && mark === 1, `${L} the switch waits for the turn, with the working mark (${pend}, ${mark})`);
    const row = async (id) => ((await get(`/term/sessions?cwd=${enc(TILE)}`)) || []).find((x) => x.id === id || (x.was || []).includes(id));
    check((await row(now)).restart?.signin?.name === 'Personal', `${L} it is in the session's row, for every client (${JSON.stringify((await row(now)).restart)})`);
    await fr(page, TILE, (f, t, i) => f.agent(i).switcher.cancel(), idx); await waits('');
    check(!(await row(now)).restart, `${L} Cancel takes it back`);
    await choosePersonal(); await waits('Personal');
    await fr(page, TILE, (f, t, i) => f.agent(i).send('whoami'), idx);
    const ref = await fr(page, TILE, (f, t, i) => f.tabs[i].key, idx);
    await fr(page, TILE, (f) => f.closeTerminal());
    let went = null; for (let i = 0; i < 300 && !(went && went.id !== now && went.status === 'idle' && went.turn !== 0 && went.signin?.name === 'Personal'); i++) { went = await row(now); await page.waitForTimeout(100); }
    check(went && went.id !== now && !(await sessions()).includes(now), `${L} the turn ended with the window closed: another session took its place (${JSON.stringify(went?.was)})`);
    await fr(page, TILE, (f) => f.open('term'));
    await waitFor(page, (t, a) => { const ag = t.frameFor(a.tile)?.testApi().agent(a.i); return !!ag && ag.sessionId === a.id && ag.status === 'idle' && /your saved sign-in: Personal/.test(ag.signinChip || '') && ag.blocks.some((x) => /account: token …0001/.test(x.text || '')); },
      { tile: TILE, i: idx, id: went.id }, { timeout: 30000, label: 'switched once the turn ended, and the message that waited is answered there, on Personal' });
    check(await fr(page, TILE, (f, t, i) => f.tabs[i].key, idx) === ref, `${L} in the tab it had`);
    const turned = await (await ctx.request.get(`${API}/term/sessions/${enc(now)}/events`)).text().catch(() => '');
    check(!/"cancelled"|stopReason":"cancelled/.test(turned), `${L} the turn ended on its own, not stopped`);
    check(errs.length === 0, `${L} no page errors (${errs.join(' | ')})`);
    for (const id of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${enc(id)}`);
    for (const h of (await get('/agent/signins'))?.harnesses || []) for (const s of h.signins || []) await ctx.request.delete(`${API}/agent/signins/${s.id}`);
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { agentSigninSwitch };

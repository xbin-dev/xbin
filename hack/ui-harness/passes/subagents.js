// hack/ui-harness/passes/subagents.js — covers D345: sub-agents of xbin
// Agent, through a real xbind — xbin Agent's program the scripted ACP agent
// (run.sh's XBIN_AGENT_PROGRAM), its children the scripted agent too (the
// provider "fake"), the workspace's model hack/fakeopenai on the connector:
//   1. Settings, You, Coding agents: "Let xbin Agent start other coding
//      agents" off by default; one click switches it on; a row per coding
//      agent with its choice there (My sign-in / Workspace models), xbin
//      Agent's fixed; the default coding agent for sub-agents;
//   2. a sub-agent started in the background (agent_spawn through the
//      session's own MCP client): its card in the parent's transcript —
//      the coding agent, the label, its state, the answer's first lines —
//      its result in the parent's conversation once, marked as a
//      sub-agent's; its tab right after its parent's, with the lead;
//   3. a sub-agent that waits for its person: "needs you" (the needs-you
//      mark) on its tab, on its parent's tab and on its card; the card's
//      open shows its session; answered, it finishes.
// Screenshots: subagents-*.png.
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, sh, fr, shot, shotEl, checker } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const VIEW = { viewport: { width: 1400, height: 1300 } };
const P = 'bx-shell bx-settings bx-harness-prefs';
const enc = encodeURIComponent;

async function until(fn, label, timeout = 20000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}

async function subagents(browser) {
  const { check, skip, done } = checker('subagents');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the agent passes run unisolated (run.sh): internal/term runs sub-agents end to end'); return done(); }
  const fake = process.env.FAKEOPENAI_ADDR;
  if (!fake) { skip('no FAKEOPENAI_ADDR (run.sh sets it): nothing to connect as the workspace\'s model'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const put = (p, data) => ctx.request.put(API + p, { data });
  const sessions = async () => (await get(`/term/sessions?cwd=${enc(TILE)}`)) || [];
  const endSessions = async () => { for (const s of await sessions()) await ctx.request.delete(`${API}/term/sessions/${enc(s.id)}`); };
  const prefs = () => get('/agent/prefs');
  await put('/agent/prefs', { subagents: null });
  await endSessions();
  await put('/llm/upstreams/subagents', { baseURL: `http://${fake}/v1`, key: 'sk-fake-SUBAGENTS-pass-0000' });
  await put('/llm/config', { defaults: { model: 'subagents/fake-chat' } });
  try {
    // ---- 1. the settings ----
    await openShell(page);
    await sh(page, (t) => t.openSettings('coding-agents'));
    const on = `${P} [data-setting="subagents"] input[data-sub-on]`;
    await page.locator(on).waitFor({ timeout: 15000 });
    await settle(page);
    const rowIds = await page.locator(`${P} [data-setting="subagents"] tr[data-sub]`).evaluateAll((rs) => rs.map((r) => r.dataset.sub));
    const xbinFixed = (await page.locator(`${P} tr[data-sub="xbin"] td`).first().innerText().catch(() => '')).trim();
    check(!(await page.locator(on).isChecked()) && rowIds[0] === 'xbin' && rowIds.includes('claude') && rowIds.includes('fake') && xbinFixed === 'Workspace models',
      `off by default; a row per coding agent, xbin Agent's fixed (${rowIds}; ${xbinFixed})`);
    const claudeModels = await page.locator(`${P} tr[data-sub="claude"] input[data-sub-use="connector"]`).isChecked();
    check(claudeModels, 'a coding agent\'s sub-agents run on the workspace\'s models by default, visible without opening anything');
    await shot(page, `subagents-settings-off-${THEME}-1440`, { fullPage: false });
    await page.locator(`${on} + .bxs-track`).click(); // one click
    await until(async () => (await prefs())?.subagents?.on === true, 'switched on');
    await page.locator(`${P} tr[data-sub="fake"] input[data-sub-default]`).click();
    await until(async () => (await prefs())?.subagents?.harness === 'fake', 'the default for sub-agents');
    await page.locator(`${P} tr[data-sub="claude"] input[data-sub-use="signin"]`).click();
    await until(async () => (await prefs())?.subagents?.use?.claude === 'signin', 'claude on my sign-in');
    await settle(page);
    const note = (await page.locator(`${P} tr[data-sub="claude"] [data-sub-note]`).innerText().catch(() => '')).trim();
    check(/^(No saved sign-in|Can't start): /.test(note), `a choice that can't hold says so (${note})`);
    const words = await page.locator(`${P} [data-setting="subagents"]`).innerText();
    check(!words.includes('·'), 'no middot in the block');
    await shot(page, `subagents-settings-on-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.closeSettings());

    // ---- 2. a sub-agent in the background ----
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 240, y: 60, w: 1100, h: 1000 }); // room for the cards in the shots
    await fr(page, TILE, (f) => f.startKind('agent', 'xbin'));
    const pid = await until(async () => (await fr(page, TILE, (f) => (f.agent()?.provider === 'xbin' ? f.agent()?.sessionId : null))), 'the parent session');
    await until(async () => (await sessions()).some((s) => s.id === pid && s.status === 'idle'), 'the parent idle');
    await fr(page, TILE, (f) => f.agent().send('mcp agent_spawn {"task":"paras 3","label":"Parser fix","wait":false}'));
    const card = await until(async () => {
      const bs = await fr(page, TILE, (f) => f.agent().blocks);
      const c = bs.find((b) => b.sub && b.sub.title === 'Parser fix');
      return c && c.sub.state === 'done' && bs.some((b) => b.kind === 'msg' && b.from === 'subagent' && b.child === c.sub.ref) ? c.sub : null;
    }, 'the card done, the result delivered');
    check(card.provider === 'Fake agent (tests)' && /Paragraph 1 of the answer/.test(card.answer || ''), `the card: the coding agent, the label, done, the answer's first lines (${JSON.stringify(card).slice(0, 200)})`);
    const delivered = (await fr(page, TILE, (f) => f.agent().blocks)).filter((b) => b.kind === 'msg' && b.from === 'subagent' && b.child === card.ref);
    check(delivered.length === 1, `its result came into the parent's conversation once, marked as a sub-agent's (${delivered.length})`);
    const fromWord = await page.locator(`${FRAME} [data-from="subagent"]`).first().innerText().catch(() => '');
    check(/from a sub-agent of this session/.test(fromWord), `the message says whose it is (${fromWord})`);
    const tabsAfter = await until(async () => {
      const t = await fr(page, TILE, (f) => ({ tabs: f.tabs, panes: f.ide.panes }));
      return t.tabs.some((x) => x.id === card.ref) ? t : null;
    }, 'the child\'s tab');
    const child = tabsAfter.tabs.find((x) => x.id === card.ref);
    const pane = tabsAfter.panes.find((p) => p.tabs.length > 1) || tabsAfter.panes[0];
    const refs = await fr(page, TILE, (f) => f.ide.panes.flatMap((p) => p.tabs));
    check(child.parent === pid && refs.length >= 2, `its tab names its parent (${child.parent}; ${pane.tabs})`);
    const order = await page.locator(`${FRAME} .ptab`).evaluateAll((ts) => ts.map((t) => (t.classList.contains('sub') ? 'sub' : 'top') + ':' + t.innerText.replace(/\s+/g, ' ').trim()));
    const pi = order.findIndex((x) => x.startsWith('top:')), ci = order.findIndex((x) => x.startsWith('sub:') && x.includes('Parser fix'));
    check(ci === pi + 1 && order[ci].includes('↳'), `the child's tab right after its parent's, with the lead (${order.join(' | ')})`);
    await page.locator(`${FRAME} .bxc-agent[data-ref="${card.ref}"]`).first().scrollIntoViewIfNeeded().catch(() => {});
    const peek = (await page.locator(`${FRAME} .bxc-agent[data-ref="${card.ref}"] [data-peek]`).first().innerText().catch(() => '')).trim();
    check(peek === 'Paragraph 1 of the answer, streamed.', `the folded card shows the answer's first line (${peek})`);
    await settle(page);
    await shotEl(page, `${FRAME} .pop`, `subagents-card-${THEME}`);

    // ---- 3. a sub-agent that waits for its person ----
    await fr(page, TILE, (f, t, id) => { const i = f.tabs.findIndex((x) => x.id === id); if (i >= 0) f.setActiveTab(i); }, pid).catch(() => {});
    await fr(page, TILE, (f) => f.agent().send('mcp agent_spawn {"task":"perm please","label":"Asker","wait":false}'));
    const asker = await until(async () => {
      const bs = await fr(page, TILE, (f) => f.agent().blocks);
      const c = bs.find((b) => b.sub && b.sub.title === 'Asker');
      return c && c.sub.state === 'approval' ? c.sub : null;
    }, 'the asker waits for the person');
    check(asker.needs === 'needs you: an approval', `its card says it needs you (${asker.needs})`);
    const marked = await until(async () => {
      const ts = await page.locator(`${FRAME} .ptab.bx-needs-you`).evaluateAll((els) => els.map((e) => e.innerText.replace(/\s+/g, ' ').trim()));
      return ts.length >= 2 ? ts : null;
    }, 'needs you on both tabs').catch(() => []);
    check(marked.length === 2 && marked.every((x) => /needs you/.test(x)), `"needs you" on its tab and its parent's (${marked.join(' | ')})`);
    const cardMarked = await page.locator(`${FRAME} .bxc-agent.bx-needs-you[data-ref="${asker.ref}"]`).count();
    check(cardMarked >= 1, 'its card wears the needs-you mark');
    await page.locator(`${FRAME} .bxc-agent[data-ref="${asker.ref}"]`).first().scrollIntoViewIfNeeded().catch(() => {});
    await settle(page);
    await shotEl(page, `${FRAME} .pop`, `subagents-needs-you-${THEME}`);
    await page.locator(`${FRAME} .bxc-agent[data-ref="${asker.ref}"] button.bxc-open`).first().click();
    const shown = await until(async () => { const id = await fr(page, TILE, (f) => f.agent()?.sessionId); return id === asker.ref ? id : null; }, 'the card opens its session').catch(() => null);
    check(shown === asker.ref, `open shows the sub-agent's session (${shown})`);
    const detail = await get(`/term/sessions/${enc(asker.ref)}`);
    const perm = detail && detail.permissions && detail.permissions[0];
    if (perm) await ctx.request.post(`${API}/term/sessions/${enc(asker.ref)}/permissions/${enc(perm.pid)}`, { data: { optionId: 'once' } });
    await fr(page, TILE, (f, t, id) => { const i = f.tabs.findIndex((x) => x.id === id); if (i >= 0) f.setActiveTab(i); }, pid).catch(() => {});
    const fin = await until(async () => {
      const bs = await fr(page, TILE, (f) => f.agent().blocks);
      const c = bs.find((b) => b.sub && b.sub.ref === asker.ref);
      return c && c.sub.state === 'done' ? c.sub : null;
    }, 'the asker finished').catch(() => null);
    check(!!fin && /listed/.test(fin.answer || ''), `answered by its person, it finishes (${fin && fin.answer})`);
    await page.locator(`${FRAME} .bxc-agent[data-ref="${asker.ref}"]`).first().scrollIntoViewIfNeeded().catch(() => {});
    await settle(page);
    await shotEl(page, `${FRAME} .pop`, `subagents-done-${THEME}`);
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await endSessions();
    await ctx.request.delete(`${API}/llm/upstreams/subagents`);
    await put('/agent/prefs', { subagents: null });
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { subagents };

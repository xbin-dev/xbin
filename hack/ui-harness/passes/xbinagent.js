// hack/ui-harness/passes/xbinagent.js — covers D342: xbin Agent, the default
// coding agent, through a real xbind — its program the scripted ACP agent
// (run.sh's XBIN_AGENT_PROGRAM: hack/fakeacp stands in for the workspace
// agent's build in tile mode), its model the LLM connector with
// hack/fakeopenai as its one upstream:
//   1. GET /agent/providers: xbin Agent first, available, the default;
//   2. the tile window's launcher: its card first; a session started from
//      the launcher's default (+, no coding agent named) is xbin Agent,
//      named so in the Agent tab, and takes a prompt (it runs with
//      XBIN_AGENT_MODE=tile and the connector's model in its environment);
//   3. it lists in Recent sessions and resumes (the agent replays it);
//   4. Settings, You, Coding agents: its row first, "Workspace models", the
//      Default radio on it while nothing is picked; Settings, Workspace,
//      Coding agents (unisolated: the Shown switches alone) lists it;
//   5. no model connected: listed as not offered, with the reason and what
//      an admin does; the default falls back to the first offered.
// Screenshots: xbin-agent-*.png.
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, sh, fr, waitFor, shot, shotEl, checker } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const VIEW = { viewport: { width: 1400, height: 1300 } };
const enc = encodeURIComponent;

async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}

async function xbinAgent(browser) {
  const { check, skip, done } = checker('xbin-agent');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the agent passes run unisolated (run.sh): test/isolated and internal/term run xbin Agent in sandboxes'); return done(); }
  const fake = process.env.FAKEOPENAI_ADDR;
  if (!fake) { skip('no FAKEOPENAI_ADDR (run.sh sets it): nothing to connect as the workspace\'s model'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const put = (p, data) => ctx.request.put(API + p, { data });
  const rows = () => get(`/agent/providers?cwd=${enc(TILE)}&all=1`);
  const endSessions = async () => { for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${API}/term/sessions/${enc(s.id)}`); };
  const connect = async () => {
    await put('/llm/upstreams/xbinagent', { baseURL: `http://${fake}/v1`, key: 'sk-fake-XBINAGENT-pass-0000' });
    await put('/llm/config', { defaults: { model: 'xbinagent/fake-chat' } });
  };
  const disconnect = () => ctx.request.delete(`${API}/llm/upstreams/xbinagent`);
  await put('/agent/prefs', { harness: '', lastKind: '', harnesses: { xbin: null } });
  await endSessions();
  try {
    // ---- 1. the providers ----
    await connect();
    const r1 = await until(async () => { const r = await rows(); return r && r[0] && r[0].id === 'xbin' && !r[0].unavailable ? r : null; }, 'xbin Agent available').catch(() => null);
    const def = (r) => (r || []).filter((x) => x.default).map((x) => x.id);
    check(!!r1 && r1[0].name === 'xbin Agent' && r1[0].connectorOnly && r1[0].hostProgram && JSON.stringify(def(r1)) === '["xbin"]' && r1[0].llm && r1[0].llm.use === 'connector',
      `GET /agent/providers: xbin Agent first, available, the default, on the connector (${JSON.stringify(r1 && r1.slice(0, 2).map((x) => ({ id: x.id, default: x.default, unavailable: x.unavailable, llm: x.llm })))})`);

    // ---- 2. the launcher, and a session from its default ----
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await page.locator(`${FRAME} .launcher .lcard[data-provider]`).first().waitFor({ timeout: 15000 });
    await settle(page);
    const cards = await page.locator(`${FRAME} .launcher [data-start-cells] .lcard[data-provider]`).evaluateAll((bs) => bs.map((b) => b.dataset.provider));
    const first = (await page.locator(`${FRAME} .launcher .lcard[data-provider="xbin"]`).innerText().catch(() => '')).replace(/\s+/g, ' ').trim();
    check(cards[0] === 'xbin' && /^xbin Agent (last )?workspace connector$/.test(first), `the launcher: xbin Agent's card first (${cards}; ${first})`);
    await shotEl(page, `${FRAME} .pop`, `xbin-agent-launcher-${THEME}`);
    await fr(page, TILE, (f) => f.newAgent()); // the + of a window with no coding agent named: the default
    await until(async () => (await fr(page, TILE, (f) => f.agent()?.provider)) === 'xbin', 'the default picked').catch(() => {});
    check((await fr(page, TILE, (f) => f.agent()?.provider)) === 'xbin', 'a session from the launcher\'s default: xbin Agent');
    await fr(page, TILE, (f) => f.agent().send('printenv XBIN_AGENT_MODE'));
    await waitFor(page, (t) => (t.frameFor('apps/crawler')?.testApi().agent()?.blocks || []).some((b) => b.kind === 'turn'), null, { timeout: 20000, label: 'the turn ends' });
    const blocks = await fr(page, TILE, (f) => f.agent().blocks);
    const said = blocks.filter((b) => b.kind === 'msg' && b.role === 'agent').map((b) => b.text).join(' ');
    const id = await fr(page, TILE, (f) => f.agent().sessionId);
    const row = ((await get(`/term/sessions?cwd=${enc(TILE)}`)) || []).find((s) => s.id === id) || {};
    check(/printenv: tile/.test(said) && row.provider === 'xbin', `it takes a prompt: runs in tile mode (${said.slice(0, 80)}; ${row.provider} ${row.mode})`);
    await settle(page);
    await shotEl(page, `${FRAME} .pop`, `xbin-agent-tab-${THEME}`);

    // ---- 3. history, resume ----
    await ctx.request.delete(`${API}/term/sessions/${enc(id)}`);
    const hist = await until(async () => { const h = await get(`/agent/history?cwd=${enc(TILE)}`); const e = (h || []).find((x) => x.id === id); return e ? e : null; }, 'its history').catch(() => null);
    check(!!hist && hist.provider === 'xbin' && hist.loadable, `it lists in history, resumable (${JSON.stringify(hist && { provider: hist.provider, loadable: hist.loadable, turns: hist.turns })})`);
    await until(async () => fr(page, TILE, (f, t, hid) => f.history.some((x) => x.id === hid), id), 'listed in the window').catch(() => {});
    const recent = await fr(page, TILE, (f, t, hid) => (f.history.find((x) => x.id === hid) || {}).provider || '', id);
    check(recent === 'xbin', `the window's Recent sessions has it (${recent})`);
    await fr(page, TILE, (f, t, hid) => f.resumeHistory(hid), id);
    const again = await until(async () => { const s = ((await get(`/term/sessions?cwd=${enc(TILE)}`)) || []).find((x) => x.provider === 'xbin' && x.id !== id); return s || null; }, 'resumed').catch(() => null);
    check(!!again, `it resumes (${again && again.id})`);
    await endSessions();
    // a tab nobody named (the agent titles a session after its first turn) is called by its coding agent's name
    await fr(page, TILE, (f) => f.startKind('agent', 'xbin'));
    await until(async () => (await fr(page, TILE, (f) => f.agent()?.sessionId)), 'the card\'s session').catch(() => {});
    const tabs = (await page.locator(`${FRAME} [role=tab]`).allInnerTexts().catch(() => [])).map((x) => x.replace(/\s+/g, ' ').trim());
    check(tabs.some((x) => /^xbin Agent/.test(x)), `its tab is called xbin Agent, with the agent mark (${tabs.join(' | ')})`);
    await settle(page);
    await shotEl(page, `${FRAME} .pop`, `xbin-agent-new-tab-${THEME}`);
    await endSessions();

    // ---- 4. settings ----
    await sh(page, (t) => t.openSettings('coding-agents'));
    const P = 'bx-shell bx-settings bx-harness-prefs';
    await page.locator(`${P} tbody[data-harness="xbin"]`).waitFor({ timeout: 15000 });
    await settle(page);
    const pIds = await page.locator(`${P} tbody[data-harness]`).evaluateAll((ts) => ts.map((t) => t.dataset.harness));
    const chip = await page.locator(`${P} tbody[data-harness="xbin"] [data-signin-chip]`).innerText().catch(() => '');
    const radio = await page.locator(`${P} tbody[data-harness="xbin"] input[data-default-radio]`).isChecked().catch(() => false);
    const ver = await page.locator(`${P} tbody[data-harness="xbin"] td.ver`).innerText().catch(() => '');
    check(pIds[0] === 'xbin' && chip === 'Workspace models' && radio, `You, Coding agents: first, Workspace models, the default while nothing is picked (${pIds}; ${chip}; ${radio}; version ${ver})`);
    await shot(page, `xbin-agent-prefs-${THEME}-1440`, { fullPage: false });
    await page.locator(`${P} tbody[data-harness="xbin"] button.x`).click();
    await settle(page);
    const none = await page.locator(`${P} tbody[data-harness="xbin"] [data-signins-none]`).innerText().catch(() => '');
    check(/^Runs on the workspace's models, metered to you$/.test(none), `its details: no sign-in (${none})`);
    await shot(page, `xbin-agent-prefs-open-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.openSettings('workspace-coding-agents'));
    const W = 'bx-shell bx-settings bx-harness-admin';
    await page.locator(`${W} tbody[data-harness="xbin"]`).waitFor({ timeout: 15000 });
    await settle(page);
    const wIds = await page.locator(`${W} tbody[data-harness]`).evaluateAll((ts) => ts.map((t) => t.dataset.harness));
    check(wIds[0] === 'xbin' && await page.locator(`${W} tbody[data-harness="xbin"] input[data-shown]`).isChecked(), `Workspace, Coding agents: xbin Agent first, shown (${wIds})`);
    await shot(page, `xbin-agent-admin-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.closeSettings());

    // ---- 5. no model connected: not offered, with why; the default falls back ----
    await disconnect();
    const r2 = await until(async () => { const r = await rows(); return r && r[0] && r[0].id === 'xbin' && r[0].unavailable ? r : null; }, 'xbin Agent unavailable').catch(() => null);
    check(!!r2 && /^xbin Agent runs on the workspace's language models, and none is connected: an admin connects one in the admin console/.test(r2[0].unavailable) && JSON.stringify(def(r2)) === '["claude"]',
      `no model: unavailable with why, the default falls back (${r2 && r2[0].unavailable}; ${JSON.stringify(def(r2))})`);
    await page.reload();
    await openShell(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await page.locator(`${FRAME} .launcher .lnot`).waitFor({ timeout: 15000 }).catch(() => {});
    await settle(page);
    const off = page.locator(`${FRAME} .launcher .lnot[data-not-offered="xbin"]`);
    const not = `${await off.getAttribute('title').catch(() => '')} (${(await off.innerText().catch(() => '')).replace(/\s+/g, ' ')})`;
    const cards2 = await page.locator(`${FRAME} .launcher [data-start-cells] .lcard[data-provider]`).evaluateAll((bs) => bs.map((b) => b.dataset.provider));
    check(/xbin Agent isn’t offered here: xbin Agent runs on the workspace's language models, and none is connected.*\(xbin Agent no model connected\)$/.test(not) && !cards2.includes('xbin'), `the launcher shows it, not to be pressed, with why, and offers the rest (${not}; ${cards2})`);
    await shotEl(page, `${FRAME} .pop`, `xbin-agent-unavailable-${THEME}`);
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await disconnect();
    await endSessions();
    await put('/agent/prefs', { harness: '', lastKind: '', harnesses: { xbin: null } });
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { xbinAgent };

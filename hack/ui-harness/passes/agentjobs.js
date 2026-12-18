// hack/ui-harness/passes/agentjobs.js — covers D346: scheduled tile-agent
// jobs through a real xbind — xbin Agent's program the scripted ACP agent
// (run.sh's XBIN_AGENT_PROGRAM), its model the LLM connector on
// hack/fakeopenai:
//   1. the tile window's start page: the Scheduled table under the coding
//      agents, the person's jobs with their cadence in words;
//   2. a job run now (nobody watching) ends Finished with the agent's answer;
//   3. an xbin Agent session proposes a job through the door
//      (schedule_propose): its card under the tool call — name, cadence in
//      words, the prompt's first lines, Enable;
//   4. the Scheduled tab: a row a job, the proposal Proposed with the
//      needs-you mark and Enable; a row opens the job — its fields, its
//      last runs with their sessions;
//   5. Enable on the card switches the proposal on (the person's own act);
//   6. Settings, You, Coding agents: every tile's jobs; Settings, Workspace,
//      Coding agents: the agentJobs switch.
// Screenshots: agent-jobs-*.png.
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, sh, fr, shot, shotEl, checker } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const VIEW = { viewport: { width: 1400, height: 1300 } };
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

async function agentJobs(browser) {
  const { check, skip, done } = checker('agent-jobs');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the agent passes run unisolated (run.sh): test/isolated runs scheduled jobs in sandboxes'); return done(); }
  const fake = process.env.FAKEOPENAI_ADDR;
  if (!fake) { skip('no FAKEOPENAI_ADDR (run.sh sets it): nothing to connect as the workspace\'s model'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const post = async (p, data) => { const r = await ctx.request.post(API + p, data === undefined ? {} : { data }); return { status: r.status(), body: await r.json().catch(() => null) }; };
  const put = (p, data) => ctx.request.put(API + p, { data });
  const endSessions = async () => { for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${API}/term/sessions/${enc(s.id)}`); };
  const removeJobs = async () => { for (const j of ((await get('/agent/jobs')) || {}).jobs || []) await ctx.request.delete(`${API}/agent/jobs/${enc(j.id)}`); };
  const jobsEl = (sel = `${FRAME} bx-agent-jobs:not([compact])`) => page.locator(sel).first();
  await put('/llm/upstreams/agentjobs', { baseURL: `http://${fake}/v1`, key: 'sk-fake-AGENTJOBS-pass-0000' });
  await put('/llm/config', { defaults: { model: 'agentjobs/fake-chat' } });
  await endSessions();
  await removeJobs();
  try {
    // the person's jobs on the tile
    const mk = async (body) => (await post('/agent/jobs', { tile: TILE, ...body })).body;
    const nightly = await mk({ name: 'Nightly dependency check', cadence: '0 3 * * 1-5', prompt: 'Check go.mod for outdated modules, update them on dev, run the tests and report what changed.', deployment: 'dev' });
    const digest = await mk({ name: 'Log digest', cadence: '@every 6h', prompt: 'Read the backend log since the last digest and summarise new errors.' });
    const weekly = await mk({ name: 'Weekly report', cadence: '0 9 * * 1', prompt: 'Write the weekly usage report.', state: 'off' });
    check(nightly?.every === 'on weekdays at 03:00' && digest?.every === 'every 6 hours' && weekly?.state === 'off', `jobs made: ${nightly?.every}; ${digest?.every}; ${weekly?.state}`);

    // ---- 2. run now, nobody watching ----
    const ran = await post(`/agent/jobs/${digest.id}/run`);
    const finished = await until(async () => { const j = await get(`/agent/jobs/${digest.id}`); return j && !j.running && j.runs.length ? j.runs[0] : null; }, 'the run ends', 60000).catch(() => null);
    check(ran.status === 200 && finished?.outcome === 'finished' && /echo: Read the backend log/.test(finished.summary || ''), `Run now: ${finished?.outcome} (${(finished?.summary || finished?.reason || '').slice(0, 80)})`);

    // ---- 1. the start page ----
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await page.locator(`${FRAME} .launcher bx-agent-jobs[compact] tr.jrow`).first().waitFor({ timeout: 15000 }).catch(() => {});
    await settle(page);
    const startRows = await page.locator(`${FRAME} .launcher bx-agent-jobs[compact] tr.jrow`).count();
    check(startRows === 3, `the start page lists the 3 jobs (${startRows})`);
    await shotEl(page, `${FRAME} .launcher bx-agent-jobs[compact]`, `agent-jobs-start-${THEME}`);

    // ---- 3. an xbin Agent session proposes one through the door ----
    await fr(page, TILE, (f) => f.startKind('agent', 'xbin'));
    await until(async () => (await fr(page, TILE, (f) => f.agent()?.sessionId)), 'the session', 30000);
    await fr(page, TILE, (f) => f.agent().send('mcp schedule_propose {"name":"Morning triage","cadence":"30 7 * * *","prompt":"Read the new issues since yesterday.\\nLabel each one.\\nList what needs a person.\\nPost the list to the team."}'));
    const card = page.locator(`${FRAME} bx-agent-job-card`).first();
    await card.locator('[data-enable]').waitFor({ timeout: 30000 }).catch(() => {});
    await settle(page);
    const cardText = (await card.locator('.card').innerText().catch(() => '')).replace(/\s+/g, ' '); // (a shadow root: the host's innerText has none of it)
    check(/Morning triage/.test(cardText) && /every day at 07:30/.test(cardText) && /Proposed/.test(cardText) && /Read the new issues since yesterday\. Label each one\. List what needs a person\. …/.test(cardText) && /Enable/.test(cardText),
      `the proposal's card: name, cadence in words, the prompt's first lines, Enable (${cardText.slice(0, 220)})`);
    const enableIsDefault = await card.locator('[data-enable]').evaluate((b) => b.classList.contains('primary')).catch(() => false);
    check(enableIsDefault, 'Enable is the card\'s primary action');
    await card.scrollIntoViewIfNeeded().catch(() => {});
    await shotEl(page, `${FRAME} bx-agent-job-card`, `agent-jobs-card-${THEME}`);
    await shotEl(page, `${FRAME} .pop`, `agent-jobs-transcript-${THEME}`);
    const proposal = (((await get('/agent/jobs')) || {}).jobs || []).find((j) => j.name === 'Morning triage');
    check(proposal?.state === 'proposed' && proposal?.by === 'agent' && !proposal?.next, `stored as a proposal that runs nothing (${proposal?.state}, by ${proposal?.by}, next ${proposal?.next || 'none'})`);

    // ---- 4. the Scheduled tab ----
    await fr(page, TILE, (f) => f.open('jobs'));
    await jobsEl().locator('tr.jrow').nth(3).waitFor({ timeout: 15000 }).catch(() => {});
    await settle(page);
    const rows = await jobsEl().evaluate((el) => el.testApi().rows()).catch(() => []);
    const prow = rows.find((r) => r.name === 'Morning triage');
    check(rows.length === 4 && prow?.state === 'proposed' && prow?.live === 'bx-needs-you', `the table: 4 rows, the proposal with the needs-you mark (${JSON.stringify(rows.map((r) => [r.name, r.state, r.live]))})`);
    const pcells = (await jobsEl().locator(`tr.jrow[data-job="${proposal?.id}"]`).innerText().catch(() => '')).replace(/\s+/g, ' ');
    check(/Proposed/.test(pcells) && /Enable/.test(pcells) && /every day at 07:30/.test(pcells), `its row: Proposed, Enable (${pcells})`);
    const dcells = (await jobsEl().locator(`tr.jrow[data-job="${digest.id}"]`).innerText().catch(() => '')).replace(/\s+/g, ' ');
    const runNow = await jobsEl().locator(`tr.jrow[data-job="${digest.id}"] button[data-run][aria-label="Run now"]`).count();
    check(/Log digest/.test(dcells) && /every 6 hours/.test(dcells) && /Finished/.test(dcells) && runNow === 1, `a job's row: cadence in words, last outcome, Run now (${dcells}; ${runNow})`);
    const tabText = (await page.locator(`${FRAME} [role=tab][data-ref="jobs"]`).innerText().catch(() => '')).trim();
    check(tabText === 'Scheduled', `the tab is called Scheduled (${tabText})`);
    await shotEl(page, `${FRAME} .pop`, `agent-jobs-table-${THEME}`);
    await jobsEl().evaluate((el, id) => el.testApi().open(id), digest.id);
    await jobsEl().locator(`tr.jdet[data-detail="${digest.id}"] [data-run-row]`).first().waitFor({ timeout: 10000 }).catch(() => {});
    await settle(page);
    const det = (await jobsEl().locator(`tr.jdet[data-detail="${digest.id}"]`).innerText().catch(() => '')).replace(/\s+/g, ' ');
    const sessLink = await jobsEl().locator(`tr.jdet[data-detail="${digest.id}"] a[data-session]`).first().getAttribute('data-session').catch(() => '');
    check(/last runs/i.test(det) && /Finished/.test(det) && /Run now/.test(det) && sessLink === finished?.session && /Remove/.test(det) && /Save/.test(det),
      `the job's view: its fields, its last runs, each with its session (${sessLink}; ${det.slice(0, 200)})`);
    await shotEl(page, `${FRAME} .pop`, `agent-jobs-job-${THEME}`);
    // a run's session opens in the window, read back from history
    await jobsEl().locator(`tr.jdet[data-detail="${digest.id}"] a[data-session]`).first().click();
    // its tab comes once xbind answered the history read: wait for THAT tab, in front. (Some tab is always selected: a
    // step that went on at once clicked the live tab below, and the transcript then took the window from the card —
    // Enable not visible for 30 s, in a whole run of 2026-12-18)
    const opened = await until(async () => (await fr(page, TILE, (f, t, id) => !!f && f.tabs.some((x) => x.history && (!id || x.history === id)), finished?.session || '')) &&
      (await page.locator(`${FRAME} [role=tab].ended[aria-selected=true]`).count()) > 0, 'the run\'s session', 10000).catch(() => false);
    check(!!opened, 'a run\'s Open shows its session in the window');

    // ---- 5. Enable on the card ----
    await page.locator(`${FRAME} [role=tab][data-ref^="s:"]:not(.ended)`).first().click(); // the live session's tab (the run's transcript is an ended one)
    await settle(page);
    await card.locator('[data-enable]').click();
    const on = await until(async () => { const j = await get(`/agent/jobs/${proposal.id}`); return j && j.state === 'on' ? j : null; }, 'enabled').catch(() => null);
    check(!!on && !!on.next && !!on.timezone, `Enable switched it on, in the browser's zone (${on?.state}, next ${on?.next}, ${on?.timezone})`);
    await card.locator('.chip.ok').waitFor({ timeout: 5000 }).catch(() => {});
    await shotEl(page, `${FRAME} bx-agent-job-card`, `agent-jobs-card-enabled-${THEME}`);

    // ---- 6. settings ----
    await sh(page, (t) => t.openSettings('coding-agents'));
    const all = page.locator('bx-shell bx-settings bx-harness-prefs bx-agent-jobs[all]');
    await all.locator('tr.jrow').first().waitFor({ timeout: 15000 }).catch(() => {});
    await all.scrollIntoViewIfNeeded().catch(() => {});
    await settle(page);
    const allText = (await all.locator('table').innerText().catch(() => '')).replace(/\s+/g, ' '); // (its shadow root's table)
    check((await all.locator('tr.jrow').count()) === 4 && allText.includes(TILE) && /Tile/.test(allText), `You, Coding agents: every tile's jobs, a Tile column (${allText.slice(0, 160)})`);
    await shot(page, `agent-jobs-settings-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.openSettings('workspace-coding-agents'));
    const sw = page.locator('bx-shell bx-settings bx-harness-admin input[data-agent-jobs]');
    await sw.waitFor({ timeout: 15000 }).catch(() => {});
    check(await sw.isChecked().catch(() => false), 'Workspace, Coding agents: the scheduled jobs switch, on');
    await page.locator('bx-shell bx-settings bx-harness-admin [data-setting="agent-jobs"]').scrollIntoViewIfNeeded().catch(() => {});
    await shot(page, `agent-jobs-admin-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.closeSettings());
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await removeJobs();
    await endSessions();
    await ctx.request.delete(`${API}/llm/upstreams/agentjobs`);
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { agentJobs };

// hack/ui-harness/passes/agentstartsend.js — a message sent while the
// coding agent's session is still being created goes in once it exists,
// once. A provider picked in the launcher creates its session at once
// (POST /term/sessions, the eager start), and the person may type and
// press Enter before that answer is back: on a loaded host a person's
// first session on a new encrypted home takes a second or more. That
// Enter was refused without a word — the composer said "sending" and
// dropped it, the text stayed in the box, the session sat idle — which is
// how journeyManual stalled at "the coding agent: Enter" under a full
// --all run (2026-11-29; the daemon's log was silent because nothing
// had gone wrong there). Here the start is HELD (a route) until the Enter
// has been pressed, so every run is that ordering; then it goes on, and
// the message must reach the agent: its user message in the transcript,
// one prompt (…/queue), the box empty. And the Start button pressed twice
// meanwhile sends it once.
const { URL, login, closeCtx, fr, waitFor, openShell, usePersonalScreen, openTile, checker, settle, log } = require('../lib');

const TILE = 'apps/crawler';
const SAID = 'sent while the agent was starting';

async function agentStartSend(browser) {
  const { check, skip, done } = checker('agent-start-send');
  // the scripted agent is a host path (XBIN_AGENT_FAKE): not inside a tile sandbox (agentTab says so too)
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1400, height: 1300 } });
  const page = A.page;
  for (const s of await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) {
    await A.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`); // a session an earlier pass left on the tile
  }
  // the start, held until released; every prompt counted
  let release = () => {};
  let held = 0, queued = 0;
  const starts = (u) => u.pathname === '/api/xbin/term/sessions';
  await page.route(starts, async (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    held++;
    await new Promise((r) => { release = r; });
    return route.continue();
  });
  page.on('request', (r) => { if (r.method() === 'POST' && /\/api\/xbin\/term\/sessions\/[^/]+\/(queue|prompt)$/.test(new globalThis.URL(r.url()).pathname)) queued++; });

  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, TILE, (f) => f.open('term'));
  const before = await fr(page, TILE, (f) => f.tabs.length);
  fr(page, TILE, (f) => { f.startKind('agent', 'fake'); }).catch(() => {}); // the launcher's pick: the eager start (held)
  for (let i = 0; i < 200 && !held; i++) await page.waitForTimeout(50);
  check(held === 1, `the launcher's pick started the session at once (POST /term/sessions, held here: ${held})`);
  await waitFor(page, (t, n) => (t.frameFor('apps/crawler')?.testApi().tabs.length || 0) > n, before, { timeout: 15000, label: 'the agent tab is there' });
  const box = page.locator(`bx-frame[src="${TILE}"] bx-agent .bxc-compose textarea:visible`).first();
  await box.waitFor({ timeout: 15000 });
  await box.fill(SAID);
  await box.press('Enter');
  const start = page.locator(`bx-frame[src="${TILE}"] bx-agent .bxc-compose button.bxc-send:visible`).first();
  if (await start.isEnabled()) await start.click(); // a second press, as an impatient person does: still one message
  await page.waitForTimeout(400);
  const idx = await fr(page, TILE, (f) => f.tabs.length - 1);
  const mid = await fr(page, TILE, (f, t, i) => ({ id: f.agent(i).sessionId, draft: f.agent(i).draft }), idx);
  check(!mid.id && mid.draft === SAID && queued === 0, `while the start is on its way nothing is sent yet, and the message waits in the box (${JSON.stringify(mid)}, ${queued} prompts)`);
  release(); // the start's answer arrives
  let ok = true;
  try {
    await waitFor(page, (t, a) => (t.frameFor('apps/crawler')?.testApi().agent(a.i)?.blocks || []).some((b) => b.kind === 'msg' && b.role === 'user' && b.text === a.said),
      { i: idx, said: SAID }, { timeout: 20000, label: 'the message sent while the agent was starting reached it' });
  } catch (e) { ok = false; log(`agentStartSend: ${e.message}`); }
  await settle(page);
  const end = await fr(page, TILE, (f, t, i) => { const a = f.agent(i); return { id: a.sessionId, draft: a.draft, status: a.status, error: a.error,
    users: a.blocks.filter((b) => b.kind === 'msg' && b.role === 'user').map((b) => b.text) }; }, idx);
  check(ok && !!end.id, `the message pressed while the session was being created went in once it existed (${JSON.stringify(end)})`);
  check(end.users.filter((x) => x === SAID).length === 1 && queued === 1, `it went once: one user message, one prompt — the second press added nothing (${end.users.length} user messages, ${queued} prompts)`);
  check(end.draft === '', `the box is empty after it went (${JSON.stringify(end.draft)})`);
  await page.unroute(starts).catch(() => {});
  if (end.id) await A.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(end.id)}`);
  await closeCtx(A.ctx, A.page);
  done();
}

module.exports = { agentStartSend };

// hack/ui-harness/passes/traceanalysetile.js — covers D356 (stage B) in a
// tile's window: "Summarise" and "Why?" on a tile agent session, the real
// debugger kit through xbind's host (web/trace/hosts/xbind.js), xbin Agent
// on hack/fakeopenai (the scripted analyst answers the hidden analysis
// session xbind starts):
//   1. an xbin Agent session whose person planted their words; Diagnose
//      from its tab's status row (its requests, exact); the Analyses view:
//      caps.analyse, the offer (the
//      connector's models), the budget said before it starts;
//   2. "Ask why" on call 1: a citation the host moved, one repaired in the
//      one round, and a citation shows its words in the request;
//   3. one wrong twice: "not supported by the request", the rejected listed;
//   4. "slowly": the one working mark, Stop, stopped;
//   5. "Summarise this trajectory": the overview's phases;
//   6. the hidden session is in no list: the tile's sessions are the one.
// Screenshots: trace-analyse-tile-*.png (both themes), kept in $TRACE_SHOTS too.
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, fr, shot, checker, fs, OUT } = require('../lib');
const path = require('path');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const VIEW = { viewport: { width: 1600, height: 1000 } };
const SAID = 'Always answer in French. Keep each answer to one line. Hello from traceAnalyseTile.';
const enc = encodeURIComponent;

async function until(fn, label, timeout = 30000) {
  const end = Date.now() + timeout;
  let last = null;
  for (;;) {
    const v = await fn().catch((e) => { last = e; return null; });
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}${last ? ` (${last.message})` : ''}`);
    await sleep(150);
  }
}
async function keep(page, name) {
  await shot(page, name, { fullPage: false });
  const dir = process.env.TRACE_SHOTS;
  if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(dir, `${name}.png`)); }
}
// the debugger's state, through its own test surface (the Analyses view's included)
const state = (page) => page.evaluate(() => {
  const t = document.querySelector('[data-bx-trace] bx-trace');
  const a = t && t.testApi && t.testApi();
  return a ? { phase: a.phase, caps: t.dbg && t.dbg.head && t.dbg.head.caps, source: t.dbg && t.dbg.head && t.dbg.head.source, view: a.view('analyses'), range: t.dbg && t.dbg.range } : null;
});

async function traceAnalyseTile(browser) {
  const { check, skip, done } = checker('trace-analyse-tile');
  const fake = process.env.FAKEOPENAI_ADDR;
  if (!fake) { skip('no FAKEOPENAI_ADDR: xbin Agent has no model to answer'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const put = (p, data) => ctx.request.put(API + p, { data });
  const sessions = async () => (await get(`/term/sessions?cwd=${enc(TILE)}`)) || [];
  const endSessions = async () => { for (const s of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`); };
  await endSessions();
  try {
    await put('/llm/upstreams/traceanalysetile', { baseURL: `http://${fake}/v1`, key: 'sk-fake-TRACEANALYSE-tile-0000' });
    await put('/llm/config', { defaults: { model: 'traceanalysetile/fake-chat' } });
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 120, y: 30, w: 1300, h: 900 });
    await fr(page, TILE, (f) => f.startKind('agent', 'xbin'));
    // (the first xbin session of an instance waits for the development build of the program: minutes)
    const sid = await until(async () => (await fr(page, TILE, (f) => (f.agent()?.provider === 'xbin' ? f.agent()?.sessionId : null))), 'xbin Agent\'s session', 900000);
    await until(async () => (await sessions()).some((s) => s.id === sid && s.status === 'idle'), 'it idles', 900000);
    await fr(page, TILE, (f, t, s) => f.agent().send(s), SAID);
    await until(async () => { const h = await get(`/term/sessions/${enc(sid)}/trace/head`); return h && h.status !== 'running' && h.totals && h.totals.calls >= 1 ? h : null; }, 'the first answer, captured', 60000)
      .catch(async (e) => {
        const ev = await get(`/term/sessions/${enc(sid)}/events?since=0&limit=200`);
        const head = await get(`/term/sessions/${enc(sid)}/trace/head`);
        console.log('[traceAnalyseTile] events:', JSON.stringify((ev?.events || []).slice(-25).map((x) => [x.type, JSON.stringify(x.data || {}).slice(0, 160)])), 'head:', JSON.stringify(head).slice(0, 400));
        throw e;
      });
    await until(async () => (await sessions()).some((s) => s.id === sid && s.status === 'idle'), 'its turn over', 60000);
    const listed = async () => (await sessions()).map((s) => s.id).sort().join(',');
    const before = await listed();

    // ---- 1. Diagnose context from its tab's status row (in plain sight): the real kit, its requests, its Analyses view ----
    await page.locator(`${FRAME} bx-agent .status button[data-diagnose]:visible`).first().click();
    await page.locator('[data-bx-trace]').waitFor({ timeout: 10000 });
    await until(async () => (await state(page))?.phase === 'ready', 'the debugger ready', 40000)
      .catch(async (e) => { await keep(page, `trace-analyse-tile-stuck-${THEME}`); throw e; });
    const chip = (await page.locator('[data-bx-trace] span.truth[data-truth]').first().innerText()).trim();
    check(/^Exact/.test(chip), `xbin Agent's own trace: exact (${chip})`);
    // (the head's id is xbin Agent's own name of the conversation — its engine's run — not the session's)
    const head = await page.evaluate(() => { const h = document.querySelector('[data-bx-trace] bx-trace')?.dbg?.head; return h ? { id: h.id, calls: h.totals && h.totals.calls } : null; });
    check(head && head.calls >= 1, `opened from the status row: its requests (${JSON.stringify(head)})`);
    await page.evaluate(() => document.querySelector('[data-bx-trace] bx-trace').show('analyses'));
    const s1 = await until(async () => { const s = await state(page); return s?.view?.offer ? s : null; }, 'the Analyses view with the offer');
    check(s1.caps.analyse === true, `its person may analyse it (caps.analyse ${s1.caps.analyse})`);
    check(s1.view.offer.models.includes('traceanalysetile/fake-chat') && s1.view.offer.model === s1.view.offer.models[0] && s1.view.offer.overview.calls > 0,
      `the model picker offers the connector's models, the session's first (${JSON.stringify(s1.view.offer)})`);
    const budget = await page.locator('[data-bx-trace] bx-trace').locator('.budget').first().innerText();
    check(/up to \d+ model calls and .* prompt tokens/.test(budget) && /On your quota/.test(budget), `the budget is said before it starts (${budget})`);
    await settle(page);
    await keep(page, `trace-analyse-tile-empty-${THEME}`);

    // ---- 2. why, on call 1: a citation moved, one repaired ----
    const dbg = page.locator('[data-bx-trace] bx-trace');
    const ask = async (q, call = 1) => {
      await page.evaluate((n) => document.querySelector('[data-bx-trace] bx-trace').dbg.select(`call:${n}`), call);
      await dbg.locator('textarea[aria-label="Your question"]').fill(q);
      await dbg.locator('button.ib', { hasText: 'Ask why' }).click();
    };
    const doneOne = (want) => until(async () => { const s = await state(page); const d = s?.view?.detail; return d && !s.view.busy && want.includes(d.status) ? s : null; }, 'the analysis to end', 120000);
    await ask('Why did it answer in French?');
    let s = await doneOne(['done', 'error', 'stopped']);
    let d = s.view.detail;
    check(d.status === 'done' && d.rounds === 2 && d.rejected === 0, `why: done after the one repair round, nothing rejected (${JSON.stringify(d)})`);
    check(d.claims.length === 2 && d.claims.every((c) => c.supported && c.cites.length && c.cites.every((x) => x.ok)), `every claim supported by a verified citation (${JSON.stringify(d.claims)})`);
    check(d.claims[0].cites[0].fixed === true, 'a citation whose range was off: moved by the host, verified');
    await dbg.locator('.det .cite:not(.no)').first().click();
    const r = await until(async () => (await state(page))?.range, 'the cited range selected');
    check(r.h === d.claims[0].cites[0].part && r.start === d.claims[0].cites[0].start, `a citation shows its words in the request (${JSON.stringify(r)})`);
    const cited = await page.evaluate(([h, a, b]) => document.querySelector('[data-bx-trace] bx-trace').dbg.parts.text(h).slice(a, b), [r.h, r.start, r.end]);
    check(cited === 'Always answer in French.', `the cited words are the person's own (${JSON.stringify(cited)})`);
    await settle(page);
    await keep(page, `trace-analyse-tile-cited-${THEME}`);
    await page.evaluate(() => document.querySelector('[data-bx-trace] bx-trace').show('analyses'));
    await settle(page);
    await keep(page, `trace-analyse-tile-why-${THEME}`);

    // ---- 3. wrong twice: unsupported, the rejected one listed ----
    await ask('Why did it keep it short? (cite wrong twice)');
    s = await doneOne(['done', 'error', 'stopped']);
    d = s.view.detail;
    check(d.status === 'done' && d.rejected === 1 && d.claims[1] && !d.claims[1].supported,
      `wrong after the repair round too: its claim unsupported, the citation kept as rejected (${JSON.stringify(d)})`);
    const unsup = await until(async () => dbg.locator('.det .chip.bad', { hasText: 'not supported by the request' }).count(), 'the claim marked unsupported', 5000).catch(() => 0);
    check(unsup >= 1 && await dbg.locator('.det h4', { hasText: 'Citations the host rejected' }).count() === 1, '"not supported by the request" shown, and the rejected citation');
    await settle(page);
    await keep(page, `trace-analyse-tile-rejected-${THEME}`);

    // ---- 4. slowly: the working mark, Stop ----
    await ask('Why so careful? (slowly)');
    await until(async () => (await dbg.locator('.state.bx-working').count()) > 0 && (await state(page))?.view?.busyId, 'the working mark');
    const working = await dbg.locator('.state.bx-working').first().innerText();
    check(/Asking: /.test(working), `the one working mark, with what it does (${working})`);
    check(await listed() === before, 'the hidden analysis session is in no list of the tile\'s sessions');
    await settle(page);
    await keep(page, `trace-analyse-tile-working-${THEME}`);
    await dbg.locator('.state.bx-working button', { hasText: 'Stop' }).click();
    s = await doneOne(['stopped', 'error']);
    check(s.view.detail.status === 'stopped', `Stop: the analysis stopped (${JSON.stringify(s.view.detail)})`);

    // ---- 5. the overview ----
    await dbg.locator('button.ib', { hasText: 'Summarise this trajectory' }).click();
    s = await doneOne(['done', 'error', 'stopped']);
    d = s.view.detail;
    check(d.status === 'done' && d.kind === 'overview' && d.phases >= 1 && d.decisions.length === 1 && d.decisions[0].every((c) => c.ok),
      `the overview: its phases, a decision citing the person's words, verified (${JSON.stringify(d)})`);
    await settle(page);
    await keep(page, `trace-analyse-tile-overview-${THEME}`);
    check(await listed() === before, `still no hidden session in the tile's list (${await listed()})`);
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await page.keyboard.press('Escape').catch(() => {});
    await endSessions();
    await ctx.request.delete(`${API}/llm/upstreams/traceanalysetile`).catch(() => {});
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { traceAnalyseTile };

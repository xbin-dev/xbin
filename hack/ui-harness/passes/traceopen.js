// hack/ui-harness/passes/traceopen.js — "Diagnose context" end to end, the
// real kit behind the real opener (D355): a tile agent session of the
// scripted "fake" coding agent, opened from its Agent tab's menu
// (/vendor/trace/open.js → hosts/xbind.js → createDebugger). xbind serves the
// fake agent no trace, so the debugger reads the session's event log
// (model/from-acp.js): "As xbind saw it over ACP".
//   - the overlay, then the kit's own <bx-trace> in it, ready: the event
//     log's timeline (the person's message, the turn's end), no calls, the
//     graph drawn on the time axis, the Request view saying no request was
//     seen, the built-in detectors run in the browser (the source runs none)
//     and the ones that cannot know here listed;
//   - openTrace with an `at` the source does not hold: no selection, no error;
//     with view "why" on the session's message: Analyses, asking about it;
//   - xbind's own page, /xbin/trace#s=<session>: the same debugger;
//   - Esc closes the overlay, the focus back on the tab.
// The stand-in passes (traceTile, traceAgtt, traceWs) test what opens it;
// traceDebug the kit on a synthetic 5,000-call trajectory.
const path = require('path');
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, fr, checker, fs, OUT } = require('../lib');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const enc = encodeURIComponent;

async function until(fn, label, timeout = 20000) {
  const end = Date.now() + timeout;
  let last = null;
  for (;;) {
    const v = await fn().catch((e) => { last = e.message; return null; });
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}${last ? ` (${last.split('\n')[0]})` : ''}`);
    await sleep(100);
  }
}
// the debugger in the overlay (or the page): its test surface, through a CDP-evaluated expression (the page's CSP has no eval)
const dbg = (page, body) => page.evaluate(`(() => { const el = document.querySelector('[data-bx-trace] bx-trace'); const t = el && el.testApi ? el.testApi() : null; const d = el && el.dbg; return (${body}); })()`);
const keep = async (page, name) => {
  const file = path.join(OUT, `${name}.png`);
  await page.screenshot({ path: file });
  if (process.env.TRACE_SHOTS) { fs.mkdirSync(process.env.TRACE_SHOTS, { recursive: true }); fs.copyFileSync(file, path.join(process.env.TRACE_SHOTS, `${name}.png`)); }
};

async function traceOpen(browser) {
  const { check, skip, done } = checker('traceOpen');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  page.on('response', (r) => { if (r.status() >= 400 && /\/vendor\/trace\//.test(r.url()) && !/views3d\/index\.js/.test(r.url())) errs.push(`${r.status()} ${r.url()}`); });
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`);
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 200, y: 40, w: 1120, h: 900 });
    await fr(page, TILE, (f) => f.startKind('agent', 'fake'));
    const sid = await until(() => fr(page, TILE, (f) => f.agent()?.sessionId), 'the session');
    await fr(page, TILE, (f) => f.agent().send('hello debugger'));
    await until(async () => (await fr(page, TILE, (f) => f.agent().blocks)).some((b) => /echo: hello debugger/.test(b.text || '')), 'the echo');
    await until(async () => (await fr(page, TILE, (f) => f.agent().status)) === 'idle', 'the turn ended');

    // ---- the Agent tab's menu → the overlay → the kit ----
    const tab = `${FRAME} .ptab[data-ref^="s:"]`;
    await page.locator(tab).first().click({ button: 'right' });
    await page.locator(`${FRAME} bx-menu .it`, { hasText: 'Diagnose context' }).first().click();
    await page.locator('[data-bx-trace]').waitFor({ timeout: 5000 });
    await until(() => dbg(page, 't && t.phase === "ready" && t.views.graph && !t.views.graph.loading && t.steps > 0'), 'the kit\'s debugger, ready', 30000);
    await until(() => dbg(page, '!d.detecting && (d.skipped.length > 0 || d.findings.length > 0)'), 'the detectors in the browser', 20000);
    // drawn: the graph draws its first frame on its first ResizeObserver callback, once the overlay is laid out — the
    // view says ready when it is mounted, before that (a loaded machine read "0 frames" there; 2–7 by then otherwise)
    await until(() => dbg(page, `t.view('graph')?.frames > 0`), 'the graph\'s first frame', 20000);
    const r = await dbg(page, `({ head: { source: d.head.source, kind: d.head.kind, id: d.head.id, truth: d.head.truth, findings: d.head.caps.findings }, calls: d.calls.count, steps: d.steps.list.length,
      users: d.steps.of('msg').filter((s) => s.role === 'user').length, ends: d.steps.of('turnEnd').length, skipped: d.skipped.length, why: d.skipped[0]?.why || '',
      chip: el.shadowRoot.querySelector('[data-truth]')?.textContent.trim(), frames: t.view('graph')?.frames, mode: t.view('graph')?.axis, sel: t.sel, host: d.host.id, hostTruth: d.host.truth })`);
    const overlayChip = (await page.locator('[data-bx-trace] > header [data-truth]').innerText()).trim();
    check(overlayChip === 'As xbind saw it over ACP' && r.chip === 'As seen over ACP', `how true it is, said by the overlay ("${overlayChip}") and by the kit's chip ("${r.chip}")`);
    check(r.head.source === 'acp' && r.head.id === sid && r.host === 'xbind' && r.hostTruth === 'acp', `the kit reads the session's event log, through xbind's host (${JSON.stringify({ head: r.head, host: r.host, truth: r.hostTruth })})`);
    check(r.calls === 0 && r.steps > 0 && r.users >= 1 && r.ends >= 1, `its timeline: ${r.steps} steps, ${r.users} message of the person's, ${r.ends} turn end, no calls`);
    check(r.frames > 0 && r.mode === 'time', `the graph drawn on the time axis (${r.frames} frames, ${r.mode})`);
    check(!r.head.findings && r.skipped > 0, `the source runs no detectors: the kit ran the built-in ones, ${r.skipped} could not know here ("${r.why}")`);
    const req = await dbg(page, `(el.show('inspector'), el.shadowRoot.querySelector('.vw[data-view=inspector]')?.shadowRoot?.textContent || '')`);
    await until(() => dbg(page, 't.views.inspector && !t.views.inspector.loading'), 'the Request view');
    await settle(page);
    const req2 = await dbg(page, `el.shadowRoot.querySelector('.vw[data-view=inspector]')?.shadowRoot?.textContent || ''`);
    check(/No request was seen/.test(req2 || req), 'the Request view says no request was seen');
    await keep(page, `trace-open-overlay-${THEME}`);
    // keys inside the overlay: the kit's own (the view keys), Escape left to the overlay
    await page.keyboard.press('f');
    const side = await dbg(page, 't.active.side');
    check(side === 'findings', `a key reaches the kit in the overlay (f: ${side})`);
    await keep(page, `trace-open-findings-${THEME}`);
    await page.keyboard.press('Escape');
    await until(async () => (await page.locator('[data-bx-trace]').count()) === 0, 'Esc closed the overlay');
    const back = await page.evaluate(() => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement; return a ? String(a.className || '') : ''; });
    check(/ptab/.test(back), `Esc: the overlay closed, the focus back on the tab (${back})`);

    // ---- openTrace with an at the source does not hold; with view "why" ----
    await page.evaluate((sid) => import('/vendor/trace/open.js').then((o) => { window.__ot = o.openTrace({ kind: 'session', id: sid, at: 'msg:no-such-message' }); }), sid);
    await until(() => dbg(page, 't && t.phase === "ready" && d.t.all'), 'ready (an at it does not hold)');
    await sleep(300);
    const none = await dbg(page, '({ sel: t.sel, phase: t.phase, error: t.error })');
    check(none.sel === null && none.phase === 'ready' && !none.error, `an at the source does not hold: no selection, no error (${JSON.stringify(none)})`);
    const msg = await dbg(page, 'd.steps.of("msg").find((s) => s.role === "user")?.msg || ""');
    await page.evaluate(() => window.__ot.close());
    await page.evaluate(([sid, msg]) => import('/vendor/trace/open.js').then((o) => { window.__ot = o.openTrace({ kind: 'session', id: sid, at: `msg:${msg}`, view: 'why' }); }), [sid, msg]);
    await until(() => dbg(page, 't && t.phase === "ready" && t.active.side === "analyses" && t.views.analyses && !t.views.analyses.loading'), 'Why? on the message', 20000);
    await sleep(400);
    const w = await dbg(page, `({ sel: t.sel, text: el.shadowRoot.querySelector('.vw[data-view=analyses]').shadowRoot.textContent.replace(/\\s+/g, ' ') })`);
    check(w.sel === `msg:${msg}` && new RegExp(`About message ${msg}`).test(w.text) && /no request of this trajectory was seen/.test(w.text),
      `view "why" on the person's message: Analyses, asking about it, saying an event log has nothing to analyse (${w.sel}: "${(w.text.match(/About [^.]*/) || [''])[0]}")`);
    await keep(page, `trace-open-why-${THEME}`);
    await page.evaluate(() => window.__ot.close());

    // ---- xbind's own page ----
    const p2 = await ctx.newPage();
    p2.on('pageerror', (e) => errs.push(`page: ${e.message}`));
    await p2.goto(`${URL}/xbin/trace#s=${enc(sid)}`);
    await until(() => dbg(p2, 't && t.phase === "ready" && t.steps > 0'), '/xbin/trace', 30000);
    const pg = await dbg(p2, '({ id: d.head.id, source: d.head.source })');
    check(pg.id === sid && pg.source === 'acp', `/xbin/trace#s=…: the same debugger on its own page (${JSON.stringify(pg)})`);
    await keep(p2, `trace-open-page-${THEME}`);
    await p2.close();
    check(!errs.length, `no page error, no file of the kit missing (${errs.slice(0, 3).join(' | ')})`);
  } finally {
    for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`).catch(() => {});
    await closeCtx(ctx, page);
  }
  done();
}

module.exports = { traceOpen };

// hack/ui-harness/passes/traceanalyse.js — covers D356 end to end in an
// agent template instance: the seeded apps/agent on hack/fakeopenai, its
// real backend (capture, the analyst class, the analyses' routes) and the
// real debugger kit in its own debug page (no stand-in). The scripted
// analyst is hack/fakeopenai/analyst.go.
//   1. a conversation whose person's message holds the words to cite; its
//      debugger's Analyses view: caps.analyse, the model picker from the
//      source's offer (the conversation's model first), the budget said;
//   2. "Ask why" on call 1: the answer's citations verified — one whose
//      range the host moved, one the repair round fixed ("after one repair
//      round") — and a citation shows its words in the request (the range
//      selected);
//   3. "cite wrong twice": its claim "not supported by the request", the
//      rejected citation listed;
//   4. "slowly": the working mark with what it does, Stop, "stopped";
//   5. "Summarise this trajectory": the overview's phases drawn, a decision
//      citing the person's words, verified.
// Screenshots: trace-analyse-*.png (both themes), kept in $TRACE_SHOTS too.
const { THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, tileFrame, shot, checker, fs, OUT } = require('../lib');
const path = require('path');

const TILE = 'apps/agent';
const VIEW = { viewport: { width: 1600, height: 1000 } };
const SAID = 'Always answer in French. Keep each answer to one line. Hello from traceAnalyse.';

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

// the instance's default model (fakeopenai's) and new chats in the internal class, as the agentTemplate pass sets them
async function prep(f) {
  await f.waitForFunction(() => typeof globalThis.xbin?.fetch === 'function', null, { timeout: 30000, polling: 100 });
  await f.evaluate(async () => {
    const base = `/api/${location.pathname.split('/').slice(2, -1).join('/')}`;
    const c = await (await xbin.fetch(`${base}/config`)).json();
    c.model = 'fake/fake-chat';
    await xbin.fetch(`${base}/config`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c) });
  });
  await f.waitForSelector('#tset', { timeout: 30000 });
  if (!(await f.$('.clsmenu'))) await f.click('#tset');
  await f.click('.clsmenu .mi[data-class="internal"]').catch(() => {});
}

// the debugger's state, through its own test surface (the Analyses view's included)
const state = (dbg) => dbg.evaluate(() => {
  const t = document.querySelector('bx-trace');
  const a = t && t.testApi();
  return a ? { phase: a.phase, analyses: a.analyses, caps: t.dbg && t.dbg.head && t.dbg.head.caps, view: a.view('analyses'), range: t.dbg && t.dbg.range, active: a.active } : null;
});

async function traceAnalyse(browser) {
  const { check, skip, done } = checker('trace-analyse');
  if (!process.env.FAKEOPENAI_ADDR) { skip('no FAKEOPENAI_ADDR: the agent template has no model to answer'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    const f = await tileFrame(page, TILE);
    await f.waitForSelector('#msg', { timeout: 30000 });
    await prep(f);
    await f.click('#home').catch(() => {});
    await f.fill('#msg', SAID);
    await f.press('#msg', 'Enter');
    await f.waitForSelector('#runs .run.on', { timeout: 30000 });
    const run = Number(await f.$eval('#runs .run.on', (e) => e.dataset.id));
    const answered = async (n) => f.evaluate(async ([run, n]) => {
      const r = await xbin.fetch(`/api/apps/agent/runs/${run}/trace/head`);
      const h = r.ok ? await r.json() : null;
      return h && h.status !== 'running' && h.totals.calls >= n ? h : null;
    }, [run, n]);
    await until(() => answered(1), 'the first answer');
    await f.fill('#msg', 'And once more, please.');
    await f.press('#msg', 'Enter');
    await until(() => answered(2), 'the second answer');
    // ---- 1. the debugger, its Analyses view ----
    // the page knows this xbind has the debugger (debug-open.js asks once)
    await f.waitForFunction(() => import(new URL('debug-open.js', location.href).href).then((m) => m.traceReady()), null, { timeout: 15000, polling: 100 });
    await f.locator('#runs .run.on').first().click({ button: 'right' });
    await f.locator('.rowmenu .mi[data-action="diagnose"]').click();
    const dbg = await until(async () => page.frames().find((x) => x.url().includes(`/c/${TILE}/`) && x.url().includes('#debug&')), 'the debug window');
    await until(async () => (await state(dbg))?.phase === 'ready', 'the debugger ready', 40000)
      .catch(async (e) => { await keep(page, `trace-analyse-stuck-${THEME}`); throw e; });
    await dbg.evaluate(() => document.querySelector('bx-trace').show('analyses'));
    const s1 = await until(async () => { const s = await state(dbg); return s?.view?.offer ? s : null; }, 'the Analyses view with the source\'s offer');
    check(s1.caps.analyse === true, `the owner may analyse here (caps.analyse ${s1.caps.analyse})`);
    check(s1.view.offer.models.length >= 1 && s1.view.offer.models[0] === s1.view.offer.model && s1.view.offer.overview.calls > 0,
      `the model picker offers the source's models, the conversation's first (${JSON.stringify(s1.view.offer)})`);
    const budget = await dbg.locator('.budget').first().innerText();
    check(/up to \d+ model calls and .* prompt tokens/.test(budget) && /On your quota/.test(budget), `the budget is said before it starts (${budget})`);
    await settle(page);
    await keep(page, `trace-analyse-empty-${THEME}`);
    // The views paint on the next animation frame, and this pass reads a
    // view's state and then its DOM: those must be one moment. Every frame
    // is made 300 ms late from here on, so a view whose test state runs
    // ahead of its paint fails every time, not once in a loaded run (it
    // did: "the answer says it took the repair round" read the paint
    // before the finished analysis's).
    await dbg.evaluate(() => {
      const raf = window.requestAnimationFrame.bind(window), caf = window.cancelAnimationFrame.bind(window);
      const late = new Map();
      let n = 1e9;
      window.requestAnimationFrame = (cb) => { const id = n++; late.set(id, setTimeout(() => { late.delete(id); raf(cb); }, 300)); return id; };
      window.cancelAnimationFrame = (id) => { if (late.has(id)) { clearTimeout(late.get(id)); late.delete(id); } else caf(id); };
    });
    // ---- 2. why, on call 1 (the first turn): a citation moved, one repaired ----
    const ask = async (q, call = 1) => {
      await dbg.evaluate((n) => document.querySelector('bx-trace').dbg.select(`call:${n}`), call);
      await dbg.locator('textarea[aria-label="Your question"]').fill(q);
      await dbg.locator('button.ib', { hasText: 'Ask why' }).click();
    };
    const doneOne = (want) => until(async () => { const s = await state(dbg); const d = s?.view?.detail; return d && !s.view.busy && want.includes(d.status) ? s : null; }, 'the analysis to end', 60000);
    await ask('Why did it answer in French?');
    let s = await doneOne(['done', 'error', 'stopped']);
    let d = s.view.detail;
    check(d.status === 'done' && d.rounds === 2 && d.rejected === 0, `why: done after the one repair round, nothing rejected (${JSON.stringify(d)})`);
    check(d.claims.length === 2 && d.claims.every((c) => c.supported && c.cites.length && c.cites.every((x) => x.ok)), `every claim supported by a verified citation (${JSON.stringify(d.claims)})`);
    check(d.claims[0].cites[0].fixed === true, 'a citation whose range was off: moved by the host, verified');
    const meta = await dbg.locator('.det .m').first().innerText();
    check(/after one repair round/.test(meta), `the answer says it took the repair round (${meta})`);
    await dbg.locator('.det .cite:not(.no)').first().click();
    const r = await until(async () => (await state(dbg))?.range, 'the cited range selected');
    check(r.h === d.claims[0].cites[0].part && r.start === d.claims[0].cites[0].start, `a citation shows its words in the request (${JSON.stringify(r)})`);
    const cited = await dbg.evaluate(([h, a, b]) => document.querySelector('bx-trace').dbg.parts.text(h).slice(a, b), [r.h, r.start, r.end]);
    check(cited === 'Always answer in French.', `the cited words are the person's own (${JSON.stringify(cited)})`);
    await dbg.evaluate(() => document.querySelector('bx-trace').show('analyses'));
    await settle(page);
    await keep(page, `trace-analyse-why-${THEME}`);
    // ---- 3. wrong twice: unsupported, the rejected one listed ----
    await ask('Why did it keep it short? (cite wrong twice)');
    s = await doneOne(['done', 'error', 'stopped']);
    d = s.view.detail;
    check(d.status === 'done' && d.rejected === 1 && d.claims[1] && !d.claims[1].supported && d.claims[1].cites.length === 0,
      `wrong after the repair round too: its claim unsupported, the citation kept as rejected (${JSON.stringify(d)})`);
    const chip = await until(async () => dbg.locator('.det .chip.bad', { hasText: 'not supported by the request' }).count(), 'the claim marked unsupported', 5000).catch(() => 0);
    const rej = await dbg.locator('.det h4', { hasText: 'Citations the host rejected' }).count();
    check(chip >= 1 && rej === 1, `"not supported by the request" shown, and the rejected citation (${chip}, ${rej})`);
    await settle(page);
    await keep(page, `trace-analyse-rejected-${THEME}`);
    // ---- 4. slowly: the working mark, Stop ----
    await ask('Why so careful? (slowly)');
    await until(async () => (await dbg.locator('.state.bx-working').count()) > 0 && (await state(dbg))?.view?.busyId, 'the working mark');
    const working = await dbg.locator('.state.bx-working').first().innerText();
    check(/Asking: /.test(working), `the one working mark, with what it does (${working})`);
    await settle(page);
    await keep(page, `trace-analyse-working-${THEME}`);
    await dbg.locator('.state.bx-working button', { hasText: 'Stop' }).click();
    s = await doneOne(['stopped', 'error']);
    check(s.view.detail.status === 'stopped', `Stop: the analysis stopped (${JSON.stringify(s.view.detail)})`);
    // ---- 4b. one that ends by itself after its running state was painted ----
    // The failure this pins: the state says "done" while the paint still
    // shows the running analysis (its frame is owed), and a check that
    // reads the state and then the DOM reads two moments. With frames 300
    // ms late that is every time, unless the view's test state paints what
    // is owed first.
    await ask('Why so careful, again? (slowly)');
    await until(async () => (await dbg.locator('.det h3', { hasText: 'running' }).count()) > 0, 'the running analysis painted', 20000);
    s = await doneOne(['done', 'error', 'stopped']);
    const head = await dbg.locator('.det h3').first().innerText(); // at once: no waiting for a frame
    check(s.view.detail.status === 'done' && !/running/.test(head), `the view's state and its paint are one moment (state ${s.view.detail.status}, painted "${head}")`);
    // ---- 5. the overview ----
    await dbg.locator('button.ib', { hasText: 'Summarise this trajectory' }).click();
    s = await doneOne(['done', 'error', 'stopped']);
    d = s.view.detail;
    check(d.status === 'done' && d.kind === 'overview' && d.phases >= 1 && d.decisions.length === 1 && d.decisions[0].every((c) => c.ok),
      `the overview: its phases, a decision citing the person's words, verified (${JSON.stringify(d)})`);
    check(await dbg.locator('.pg .p').count() >= 1, 'its phase graph drawn');
    await settle(page);
    await keep(page, `trace-analyse-overview-${THEME}`);
    await dbg.evaluate(() => document.querySelector('bx-trace').show('graph'));
    await settle(page);
    await sleep(400);
    await keep(page, `trace-analyse-graph-phases-${THEME}`);
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { traceAnalyse };

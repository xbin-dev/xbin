// hack/ui-harness/passes/traceagtt.js — covers D355 in an agent template
// instance (host H2, the seeded apps/agent on hack/fakeopenai): the
// instance's own debug page, opened as a window of its own, the kit stood in
// for (trace-standin.js). Its backend's trace routes are stubbed where the
// pass says so (the capture stream mounts them), else a plain 404.
//   1. on an xbind whose kit can't draw (TRACE 1) and on an instance without
//      debug/: no entry anywhere — the row menu, the top bar, a message;
//   2. the kit there: the conversation row's menu has Diagnose context; it
//      opens a shell window framing the tile's own page at #debug&trace=<run>
//      — its own document (xbin.self apps/agent), its own identity — and
//      the kit gets the agtt DbgCtx, the source over /runs/{id}/trace, and
//      the builder's extensions (one view, one detector, one node kind, no
//      problems);
//   3. Ctrl/⌘+Shift+D, the top bar's title right-click and its Diagnose, a
//      message's Inspect request (at msg:<id>, the inspector);
//   4. a backend without trace routes: the window says to update the template.
// Screenshots: trace-agtt-*.png (both themes), kept in $TRACE_SHOTS too.
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, tileFrame, shot, checker, fs, OUT } = require('../lib');
const { standIn, calls } = require('../trace-standin');
const path = require('path');

const TILE = 'apps/agent';
const VIEW = { viewport: { width: 1440, height: 1000 } };

async function until(fn, label, timeout = 20000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}
async function keep(page, name) {
  await shot(page, name, { fullPage: false });
  const dir = process.env.TRACE_SHOTS;
  if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(dir, `${name}.png`)); }
}

// the instance's default model (fakeopenai's), through its own config API, and new chats in the internal class —
// as the agentTemplate pass sets them
// traceKnown: the page knows whether this xbind has the debugger (debug-open.js asks once), and it does
const traceKnown = (f, timeout) => f.waitForFunction(() => import(new URL('debug-open.js', location.href).href).then((m) => m.traceReady()), null, { timeout, polling: 100 });

async function prep(f) {
  // the page's markup (#msg) is there before its injected client (a module script) has run: wait for xbin itself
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

const HEAD = (id) => ({ v: 1, id: String(id), kind: 'run', title: 'stub head', source: 'engine', truth: 'exact', status: 'idle', t0: 0, t1: null, rev: 1,
  caps: { exact: true, body: true, search: true, findings: true, analyse: true, watch: true }, runs: [], sessions: [], cut: false, models: [], window: null, notes: [] });

async function traceAgtt(browser) {
  const { check, skip, done } = checker('trace-agtt');
  if (!process.env.FAKEOPENAI_ADDR) { skip('no FAKEOPENAI_ADDR: the agent template has no model to answer'); return done(); }
  // ---- 1. no kit that draws (an xbind of kit revision 1: its rev.js says TRACE 1): no entry ----
  {
    const A = await login(browser, 'admin', 'admin', VIEW);
    // this xbind's kit draws (revision 2): an older one is stood for by its rev.js
    await A.ctx.route(/\/vendor\/trace\/rev\.js$/, (r) => r.fulfill({ status: 200, contentType: 'text/javascript; charset=utf-8', headers: { 'cache-control': 'no-store' }, body: 'export const TRACE = 1;\n' }));
    await openShell(A.page);
    await usePersonalScreen(A.page);
    await openTile(A.page, TILE);
    const f = await tileFrame(A.page, TILE);
    await f.waitForSelector('#msg', { timeout: 30000 });
    await prep(f);
    await f.click('#home').catch(() => {});
    await f.fill('#msg', 'hello from traceAgtt one');
    await f.press('#msg', 'Enter');
    await f.waitForFunction(() => document.querySelector('#top .title')?.textContent.includes('traceAgtt one'), null, { timeout: 30000, polling: 100 })
      .catch(async (e) => { await keep(A.page, `trace-agtt-stuck-${THEME}`); throw e; });
    await f.waitForSelector('#runs .run.on', { timeout: 15000 });
    await f.locator('#runs .run.on').first().click({ button: 'right' });
    const items = await f.$$eval('.rowmenu .mi', (els) => els.map((e) => e.textContent.trim()));
    await f.press('.rowmenu', 'Escape');
    await f.click('#head-more');
    const top = await f.locator('.rowmenu [data-action="diagnose"]').count();
    const acts = await f.locator('[data-diagnose]').count();
    check(!items.includes('Diagnose context') && top === 0 && acts === 0, `an xbind whose kit can't draw the debugger: no entry (${items}; top ${top}; ${acts})`);
    await closeCtx(A.ctx, A.page);
  }
  // ---- 2–4. the kit there (stood in for) ----
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  await standIn(ctx);
  let stubHead = true;
  const headCalls = [];
  await ctx.route(/\/api\/apps\/agent\/runs\/(\d+)\/trace\/head(\?.*)?$/, (r) => {
    const id = /runs\/(\d+)\/trace/.exec(r.request().url())[1];
    headCalls.push(id);
    return stubHead ? r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(HEAD(id)) }) : r.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found\n' });
  });
  const errs = [], heads = [];
  page.on('pageerror', (e) => errs.push(e.message));
  page.on('response', (q) => { if (/\/api\/apps\/agent/.test(q.url()) && q.frame().url().includes('#debug')) heads.push(`${q.status()} ${q.url().replace(/^https?:\/\/[^/]+/, '')}`); });
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    const f = await tileFrame(page, TILE);
    await f.waitForSelector('#msg', { timeout: 30000 });
    await prep(f);
    await f.click('#home').catch(() => {});
    await f.fill('#msg', 'hello from traceAgtt two');
    await f.press('#msg', 'Enter');
    await f.waitForFunction(() => document.querySelector('#top .title')?.textContent.includes('traceAgtt two'), null, { timeout: 20000, polling: 100 });
    await f.waitForSelector('#runs .run.on', { timeout: 15000 }); // (the list follows the new conversation a moment after its title)
    const run = Number(await f.$eval('#runs .run.on', (e) => e.dataset.id));
    await traceKnown(f, 10000)
      .catch(async (e) => {
        const why = await f.evaluate(() => Promise.all([import('/vendor/trace/rev.js').then((m) => m.TRACE, (x) => 'err ' + x.message),
          import(new URL('debug/ext.js', location.href).href).then(() => 'ok', (x) => 'err ' + x.message), typeof xbin.window,
          import(new URL('debug-open.js', location.href).href).then(async (m) => { await m.traceRevision(); return [m.traceReady()]; }, (x) => 'err ' + x.message)]));
        throw new Error(`${e.message} — ${JSON.stringify(why)}`);
      });
    // the row's menu
    await f.locator('#runs .run.on').first().click({ button: 'right' });
    const items = await f.$$eval('.rowmenu .mi', (els) => els.map((e) => e.textContent.trim()));
    check(items.includes('Diagnose context'), `the conversation's row menu: Diagnose context (${items})`);
    await settle(page);
    await keep(page, `trace-agtt-row-menu-${THEME}`);
    await f.locator('.rowmenu .mi[data-action="diagnose"]').click();
    const win = page.locator(`.spawn bx-frame[src^="${TILE}#debug"]`); // (its src keeps the place it was opened at: #debug&trace=…)
    await win.waitFor({ timeout: 10000 });
    const dbg = await until(async () => page.frames().find((x) => x.url().includes(`/c/${TILE}/`) && x.url().includes('#debug&')), 'the debug window\'s frame');
    const c1 = await until(async () => { const c = (await calls(dbg)).calls || []; return c[0] && (c[0].head || c[0].headError) ? c[0] : null; }, 'the stand-in in the window')
      .catch(async (e) => { await keep(page, `trace-agtt-stuck-${THEME}`); throw new Error(`${e.message}: ${await dbg.evaluate(() => location.href + ' | ' + document.body.innerText.slice(0, 400))} | heads ${heads.join(' ')}`); });
    const who = await dbg.evaluate(() => ({ self: globalThis.xbin && globalThis.xbin.self, hash: location.hash, path: location.pathname }));
    check(who.self === TILE && who.path === `/c/${TILE}/` && who.hash === `#debug&trace=${run}`, `a window of the tile's own: its page in debug mode, its identity, the conversation's address (${JSON.stringify(who)})`);
    const meAns = await dbg.evaluate(() => xbin.fetch('/api/apps/agent/me').then(async (r) => `${r.status} ${(await r.text()).slice(0, 160)}`));
    check(c1.host.id === 'agtt' && c1.host.role === 'owner' && c1.host.me && ['close', 'copy', 'link', 'openInHost'].every((k) => c1.host.fns.includes(k)), `the agtt DbgCtx (${JSON.stringify(c1.host)}; /me ${meAns})`);
    check(c1.head && c1.head.id === String(run) && headCalls.includes(String(run)), `the source reads the instance's /runs/${run}/trace (${JSON.stringify(c1.head && c1.head.id)})`);
    const ext = c1.extensions[0] || {};
    check(c1.extensions.length === 1 && ext.id === 'agent-template' && ext.views.join() === 'x.tool-time' && ext.detectors.join() === 'x.slow-tool' && ext.kinds.join() === 'x.render' && ext.problems.length === 0,
      `the builder's extensions: a view, a detector, a node kind, no problems (${JSON.stringify(c1.extensions)})`);
    const winTitle = (await page.locator('.spawn .shead').first().innerText()).replace(/\s+/g, ' ');
    // (the conversation is named by its first words until the scripted model's title lands — "Titled <its first
    // four words>" — which may be before the window opened or after: either is this conversation's name)
    check(/Diagnose context: .*(traceAgtt two|Titled hello from traceAgtt)/.test(winTitle), `the window says what it is, by the conversation's name (${winTitle})`);
    await settle(page);
    await keep(page, `trace-agtt-window-${THEME}`);
    // one window at a time: the shortcut replaces it
    await f.locator('#msg').click();
    await page.keyboard.press('Control+Shift+D');
    await until(async () => (await page.locator('.spawn').count()) === 1 && page.frames().some((x) => x.url().includes('#debug&')), 'the shortcut\'s window');
    check(await page.locator('.spawn').count() === 1, 'Ctrl+Shift+D: the debugger window, one at a time');
    const closeWin = async () => { await page.locator('.spawn .wc.close').first().click(); await until(async () => (await page.locator('.spawn').count()) === 0, 'the window closed'); };
    await closeWin();
    // the head: its ⋯, and the same at its title's right-click
    await f.click('#head-more');
    const more = await f.$$eval('.rowmenu .mi', (els) => els.map((e) => e.textContent.trim()));
    await f.press('.rowmenu', 'Escape');
    await f.locator('#top .title').click({ button: 'right' });
    const tm = await f.$$eval('.rowmenu .mi', (els) => els.map((e) => e.textContent.trim()));
    check(tm.filter((x) => x === 'Diagnose context').length === 1 && tm.join() === more.join(), `the head's ⋯ and the title's right-click are one menu, Diagnose context once in it (${tm})`);
    await keep(page, `trace-agtt-title-menu-${THEME}`);
    await f.press('.rowmenu', 'Escape');
    // a message's Inspect request
    const msg = f.locator('.bxc-row[data-kind="assistant"]').last();
    await msg.waitFor({ timeout: 20000 });
    await msg.hover();
    const acts = await msg.locator('.bxc-acts .bxc-act').evaluateAll((bs) => bs.map((b) => b.getAttribute('aria-label')));
    check(acts.join() === 'Copy as Markdown,Inspect request,Why?', `an agent message's actions (${acts})`);
    await msg.locator('[data-diagnose="request"]').click();
    const d3 = await until(async () => page.frames().find((x) => /#debug&trace=\d+&at=msg%3A\d+&view=inspector/.test(x.url())), 'the window on the message');
    check(!!d3, `Inspect request: the window at the message, the inspector (${d3 && d3.url().split('#')[1]})`);
    // ---- 4. a backend from before the debugger ----
    await closeWin();
    stubHead = false;
    await f.locator('#runs .run.on').first().click({ button: 'right' });
    await f.locator('.rowmenu .mi[data-action="diagnose"]').click();
    const d4 = await until(async () => { const x = page.frames().find((y) => y.url().endsWith(`#debug&trace=${run}`)); return x && (await x.locator('.say').count()) ? x : null; }, 'the old backend\'s word');
    const said = (await d4.locator('.say b').innerText()).trim();
    check(/predates the debugger: update the template/.test(said), `a backend without trace routes: the window says to update the template (${said})`);
    await settle(page);
    await keep(page, `trace-agtt-old-backend-${THEME}`);
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await closeCtx(ctx, page);
  }
  // ---- an instance without debug/: no entry that would lead to a 404 ----
  {
    const B = await login(browser, 'admin', 'admin', VIEW);
    await standIn(B.ctx);
    await B.ctx.route(/\/c\/apps\/agent\/debug\//, (r) => r.fulfill({ status: 404, body: '' }));
    await openShell(B.page);
    await usePersonalScreen(B.page);
    await openTile(B.page, TILE);
    const f = await tileFrame(B.page, TILE);
    await f.waitForSelector('#runs .run', { timeout: 30000 });
    await f.locator('#runs .run').first().click();
    await sleep(800);
    await f.locator('#runs .run').first().click({ button: 'right' });
    const items = await f.$$eval('.rowmenu .mi', (els) => els.map((e) => e.textContent.trim()));
    const n = await f.locator('[data-diagnose]').count();
    check(!items.includes('Diagnose context') && n === 0, `an instance without debug/: no entry (${items}; ${n})`);
    await closeCtx(B.ctx, B.page);
  }
  return done();
}

module.exports = { traceAgtt };

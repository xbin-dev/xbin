// hack/ui-harness/passes/tracews.js — covers D355 in the workspace agent's
// chrome (host H3), on /xbin/agent with the delegation faked
// (agentchrome.js fakeDelegation) and a stand-in page in the dock's frame
// that says what the real one (ws/page.js) says:
//   1. the conversation on screen (xbin:agent-waits {run}) puts Diagnose
//      context in the dock's ⋯; it frames the agent's own page in debug
//      mode — the page's frame URL, its sandbox, at #debug&trace=<run> — over the
//      window; Esc closes it and the focus is back on ⋯;
//   2. the page's ⋯ (xbin:agent-trace {run, at, view}): the same, at that
//      message and view; nothing that isn't an id is taken;
//   3. a tile agent's card (xbin:agent-trace {session}): xbind's own
//      debugger on that session (open.js; the kit stood in for);
//   4. a page that says no conversation: no entry in the dock's ⋯.
// Screenshots: trace-ws-*.png (both themes), kept in $TRACE_SHOTS too.
const { URL, THEME, login, closeCtx, sleep, shot, checker, fs, OUT } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const { standIn, calls } = require('../trace-standin');
const path = require('path');

const DOCK = 'bx-agent-dock';
// (in debug mode — #debug&… — the page says where it is, as the template's debug/boot.js would draw the debugger there)
const PAGE = `<!doctype html><html><head><meta charset="utf-8"><meta name="color-scheme" content="dark light"></head>
<body style="margin:0;font:14px/20px system-ui,sans-serif;background:Canvas;color:CanvasText"><main style="padding:12px 16px"><p id="where">A conversation with the workspace agent.</p></main><script>
  window.say = (m) => parent.postMessage(m, '*');
  if (location.hash.startsWith('#debug')) document.getElementById('where').textContent = 'the agent’s own page in debug mode at ' + location.hash;
</script></body></html>`;
const DEBUG = `<!doctype html><html><body style="margin:0;background:Canvas;color:CanvasText;font:14px system-ui"><p id="where"></p><script>
  document.getElementById('where').textContent = 'the agent\\'s own debug page at ' + location.pathname + location.hash;
</script></body></html>`;

async function until(fn, label, timeout = 15000) {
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

async function traceWs(browser) {
  const { check, done } = checker('trace-ws');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 860 } });
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  try {
    await fakeDelegation(ctx);
    await standIn(ctx);
    await ctx.route('**/ws-trace-page.html', (r) => r.fulfill({ contentType: 'text/html', body: PAGE }));
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    await page.evaluate(() => { const d = document.querySelector('bx-agent-dock'); d.show('chat'); d.page = '/ws-trace-page.html'; });
    const f = await until(async () => { const x = page.frames().find((y) => /\/ws-trace-page\.html(#?)$/.test(y.url())); return x && (await x.evaluate(() => !!window.say)) ? x : null; }, 'the stand-in page');
    const say = (m) => f.evaluate((x) => window.say(x), m);
    const menu = async () => {
      await page.locator(`${DOCK} [data-menu]`).click();
      const items = await page.locator(`${DOCK} .menu [role="menuitem"]`).evaluateAll((bs) => bs.map((b) => b.textContent.trim()));
      return items;
    };

    // ---- 4. no conversation said: no entry ----
    await say({ type: 'xbin:agent-waits', ids: [], busy: false, draft: false });
    await sleep(200);
    const none = await menu();
    check(!none.includes('Diagnose context'), `no conversation on screen: no Diagnose context in the dock's ⋯ (${none})`);
    await page.keyboard.press('Escape');

    // ---- 1. the dock's ⋯ ----
    await say({ type: 'xbin:agent-waits', ids: [], busy: false, draft: false, run: 42 });
    await sleep(200);
    const items = await menu();
    check(items.includes('Diagnose context'), `the dock's ⋯: Diagnose context (${items})`);
    await keep(page, `trace-ws-dock-menu-${THEME}`);
    await page.locator(`${DOCK} .menu [data-view="trace"]`).click();
    const over = page.locator(`${DOCK} .trace-over`);
    await over.waitFor({ timeout: 5000 });
    const fr = await over.locator('iframe').evaluate((x) => ({ src: x.getAttribute('src'), sandbox: x.getAttribute('sandbox') }));
    const pageSandbox = await page.locator(`${DOCK} .body > iframe`).first().getAttribute('sandbox').catch(() => null);
    check(fr.src === '/ws-trace-page.html#debug&trace=42', `it frames the agent's own page in debug mode, at the conversation (${fr.src})`);
    check(fr.sandbox === pageSandbox && !!fr.sandbox, `…sandboxed as the page is (${fr.sandbox})`);
    const where = await until(async () => { const x = page.frames().find((y) => y.url().includes('/ws-trace-page.html#debug')); return x ? x.evaluate(() => document.getElementById('where')?.textContent) : null; }, 'the debug page');
    check(/#debug&trace=42$/.test(where), `the page loads there (${where})`);
    const box = await over.boundingBox();
    check(box && box.x === 0 && box.y === 0 && box.width === 1280 && box.height === 860, `over the whole window (${JSON.stringify(box)})`);
    await settle2(page);
    await keep(page, `trace-ws-overlay-${THEME}`);
    await page.keyboard.press('Escape');
    await until(async () => (await over.count()) === 0, 'the overlay closed');
    const back = await page.evaluate(() => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement; return a ? a.getAttribute('data-menu') ?? a.getAttribute('data-view') ?? a.tagName : null; });
    check(back === '', `Esc: the focus goes back to ⋯ (${back})`);

    // ---- 2. the page's own ⋯ / a message: at, view ----
    await say({ type: 'xbin:agent-trace', run: 42, at: 'msg:7', view: 'why', html: '<b>x</b>' });
    await over.waitFor({ timeout: 5000 });
    const src2 = await over.locator('iframe').getAttribute('src');
    check(src2 === '/ws-trace-page.html#debug&trace=42&at=msg%3A7&view=why', `the page's ask: that message, that view, nothing else (${src2})`);
    await page.keyboard.press('Escape');
    await say({ type: 'xbin:agent-trace', run: '42', session: '../x' });
    await sleep(300);
    check(await over.count() === 0 && await page.locator('[data-bx-trace]').count() === 0, 'an ask that names no id opens nothing');

    // ---- 3. a tile agent's session: xbind's own debugger ----
    await say({ type: 'xbin:agent-trace', session: 'abc123' });
    const top = page.locator('[data-bx-trace]');
    await top.waitFor({ timeout: 5000 });
    check((await top.getAttribute('data-kind')) === 'session' && (await top.getAttribute('data-id')) === 'abc123', 'a tile agent\'s session: xbind\'s own debugger on it');
    await until(async () => (await top.getAttribute('data-state')) !== 'loading', 'the overlay settled');
    await keep(page, `trace-ws-session-${THEME}`);
    await page.keyboard.press('Escape');
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
    void calls;
  } finally {
    await closeCtx(ctx, page);
  }
  return done();
}
const settle2 = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));

module.exports = { traceWs };

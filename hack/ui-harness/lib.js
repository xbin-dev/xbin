// hack/ui-harness/lib.js — shared plumbing for the harness passes (shots.js):
// Playwright bootstrap, login, the shell's test surface, wait-for helpers,
// screenshots, <select> dumps, and the PASS/FAIL checker.
//
// Passes drive the UI through `testApi()` on bx-shell / bx-frame / bx-admin
// (stable names over private state) plus a few DOM hooks that are part of
// the markup contract (.card[data-path], .item[data-path], .admin-pop,
// .float[data-path], .spawn, details[data-sec], [data-netset], [data-set]).
// `make js-check` refuses a private-member access (dot underscore) here.
const path = require('path');
const fs = require('fs');

// Playwright, loaded on first use: `node shots.js --list` (and the needs.js
// test that reads it) works where it isn't installed
let playwright;
const pw = new Proxy({}, { get: (_, k) => {
  if (!playwright) {
    try { playwright = require('playwright'); } catch { /* fall through */ }
    const dir = process.env.PLAYWRIGHT_DIR;
    if (!playwright && !dir) throw new Error('playwright not found: npm i -g playwright (+ npx playwright install chromium) or set PLAYWRIGHT_DIR');
    if (!playwright) playwright = require(path.join(dir, 'node_modules', 'playwright'));
  }
  return playwright[k];
} });
const URL = process.env.URL || 'http://127.0.0.1:8697';
const OUT = process.env.OUT || path.join(__dirname, 'out');
fs.mkdirSync(OUT, { recursive: true });

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
// HARNESS_LOG_TIME=1: each line ends with the seconds since this process
// started (where a pass spends its time; all.js --profile sets it)
const T0 = Date.now();
const log = process.env.HARNESS_LOG_TIME ? (...a) => console.log('[shots]', ...a, `@${((Date.now() - T0) / 1000).toFixed(1)}s`) : (...a) => console.log('[shots]', ...a);

// launch(opts): a Chromium for the harness — shots.js's, and a pass's own
// (one without --hide-scrollbars, one with tile pages out of process) — in
// a network namespace of its own with xbind's port (and the journey
// passes' own xbind's: passes/journey.js) relayed in (quietnet.js), so no
// network change on this machine fails one of its requests; and whose
// routed pages keep a route, so that taking one off loses none
// (standroute.js)
// HARNESS_LAYOUT_AUDIT=1: every screenshot also writes down the text that
// doesn't fit its box (audit.js)
const launch = async (opts = {}) => {
  const browser = require('./standroute').routesStand(await require('./quietnet').launch(pw, opts,
    [+new globalThis.URL(URL).port || 80, +process.env.JOURNEY_PORT || +(process.env.PORT || 8697) + 3], log));
  return process.env.HARNESS_LAYOUT_AUDIT ? require('./audit').watch(browser, log) : browser;
};

// The system theme every context reports (D184: documents that opt in follow
// it): dark unless HARNESS_THEME=light. Playwright's own default is light,
// which would flip every screenshot once the shell and tiles follow the
// system. A pass that needs one (appearance, themeCanary) passes colorScheme
// itself; themed() makes it the default for contexts a pass creates.
const THEME = process.env.HARNESS_THEME || 'dark';
if (THEME !== 'light' && THEME !== 'dark') throw new Error(`HARNESS_THEME=${THEME}: light or dark`);
function themed(browser) {
  const newContext = browser.newContext.bind(browser);
  browser.newContext = (opts = {}) => newContext({ colorScheme: THEME, ...opts });
  const newPage = browser.newPage.bind(browser);
  browser.newPage = (opts = {}) => newPage({ colorScheme: THEME, ...opts });
  return browser;
}

// navWatch(page): what moved the page's main frame, for a failure's words
// (navsSaid): each document it committed, each navigation the page asked
// for and why (CDP Page.frameRequestedNavigation: a script, a reload, a
// form…), a crash, the close. Playwright says "Execution context was
// destroyed, most likely because of a navigation." for ANY call that failed
// in the browser for a reason that isn't the script's own error or a closed
// page — a pending promise of the page's that nothing in it held, collected,
// reads exactly so — and each sh() call marks its document, so the failure
// also says whether the document that ran the call is still there.
async function navWatch(page) {
  const navs = []; const t0 = Date.now();
  page.__navs = navs; page.__t0 = t0; page.__calls = 0;
  const at = () => `+${((Date.now() - t0) / 1000).toFixed(3)}s`;
  page.on('framenavigated', (f) => { if (f === page.mainFrame()) navs.push(`${at()} committed ${new globalThis.URL(f.url()).pathname}`); });
  page.on('crash', () => navs.push(`${at()} the renderer crashed`));
  page.on('close', () => navs.push(`${at()} closed`));
  try {
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('Page.enable');
    const main = (await cdp.send('Page.getFrameTree')).frameTree.frame.id;
    cdp.on('Page.frameRequestedNavigation', (e) => { if (e.frameId === main) navs.push(`${at()} asked (${e.reason}, ${e.disposition}) ${String(e.url).replace(/^https?:\/\/[^/]+/, '')}`); });
  } catch { /* the committed ones say enough */ }
}
async function navsSaid(page, e, call) {
  if (!page.__navs || !/Execution context was destroyed/.test(e?.message || '')) return e;
  const mark = await page.evaluate(() => window.__harnessDoc ?? null).catch(() => undefined);
  const doc = mark === undefined ? 'the main frame cannot be read now'
    : mark !== null && mark <= call.n ? `the document that ran it is still there (marked by call #${mark}): no navigation ended it, it failed in the browser`
      : 'the main frame holds another document now';
  e.message += ` [call #${call.n}, begun +${((call.at - page.__t0) / 1000).toFixed(3)}s: ${doc}; the main frame since the page opened: ${page.__navs.slice(-8).join('; ') || 'nothing'}]`;
  return e;
}

async function login(browser, user, pass, ctxOpts = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1400, height: 900 }, deviceScaleFactor: 1, colorScheme: THEME, ...ctxOpts });
  const page = await ctx.newPage();
  await navWatch(page);
  page.on('pageerror', (e) => log(`${user}: PAGE ERROR`, e.message));
  page.on('console', (m) => { if (m.type() === 'error') log(`${user}: console.error`, m.text().slice(0, 200)); });
  await page.goto(`${URL}/login`);
  await page.fill('input[name=username]', user);
  await page.fill('input[name=password]', pass);
  await Promise.all([page.waitForNavigation(), page.click('button')]);
  return { ctx, page };
}

// privateHosts(request, on): the workspace setting imports.privateHosts
// (D293), as an admin sets it — request is a signed-in admin's
// (ctx.request). Imports are fetched from public hosts unless it is on, and
// the passes import from repositories of their own on 127.0.0.1 (gitremote.js,
// a git daemon): each turns it on first, as an admin whose repositories live
// on the server's own network does. → the value it had.
async function privateHosts(request, on = true) {
  const was = !!(await (await request.get(`${URL}/api/xbin/workspace-settings`)).json().catch(() => null))?.imports?.privateHosts;
  const r = await request.put(`${URL}/api/xbin/workspace-settings`, { data: { imports: { privateHosts: !!on } } });
  if (!r.ok()) throw new Error(`PUT /workspace-settings imports.privateHosts=${!!on}: ${r.status()} ${await r.text()}`);
  return was;
}

// settle: two animation frames — lit has rendered whatever the last state
// change queued. Use after a state mutation, before reading the DOM.
const settle = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));

// In-page function plumbing: fn's SOURCE travels to the browser and runs
// with the shell's test surface as `t` (undefined until <bx-shell> upgraded).
const inPage = `(function (src, arg) {
  const el = document.querySelector('bx-shell');
  const t = el && el.testApi ? el.testApi() : undefined;
  return new Function('t', 'arg', 'return (' + src + ')(t, arg)')(t, arg);
})`;

// sh(page, (t, arg) => …, arg): run against the shell's test surface.
// (each call marks its document, window.__harnessDoc: the first call's number in it — navsSaid)
const sh = (page, fn, arg) => {
  const call = { n: page.__calls = (page.__calls | 0) + 1, at: Date.now() };
  return page.evaluate(`(window.__harnessDoc = window.__harnessDoc || ${call.n}, ${inPage}(${JSON.stringify(fn.toString())}, ${JSON.stringify(arg ?? null)}))`)
    .catch(async (e) => { throw await navsSaid(page, e, call); });
};
// fr(page, path, (f, t, arg) => …, arg): run against a mounted tile frame's test surface.
const fr = (page, src, fn, arg) => sh(page, (t, a) => new Function('f', 't', 'arg', `return (${a.fsrc})(f, t, arg)`)(t.frameFor(a.src)?.testApi(), t, a.arg), { src, fsrc: fn.toString(), arg: arg ?? null });

// waitFor(page, (t, arg) => truthy, arg, {timeout, label}): poll the page,
// then settle. The label names the wait in the timeout error.
async function waitFor(page, fn, arg, { timeout = 10000, label = '' } = {}) {
  try {
    await page.waitForFunction(`${inPage}(${JSON.stringify(fn.toString())}, ${JSON.stringify(arg ?? null)})`, null, { timeout, polling: 50 });
  } catch (e) {
    throw new Error(`waitFor ${label || fn.toString().slice(0, 100)}: ${e.message.split('\n')[0]}`);
  }
  await settle(page);
}

// Playwright selectors pierce open shadow roots, so a plain CSS wait reaches
// into bx-shell / bx-frame / bx-tile-admin.
async function waitSel(page, selector, { timeout = 10000, state = 'visible' } = {}) {
  await page.waitForSelector(selector, { timeout, state });
  await settle(page);
}

// openShell: the workspace root with the shell upgraded and its layout loaded.
async function openShell(page) {
  await page.goto(`${URL}/`);
  await page.waitForSelector('bx-shell', { timeout: 15000 });
  await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'shell layout loaded' });
}
// usePersonalScreen: start on a personal screen (a sidebar click on an org
// screen would open a draft).
async function usePersonalScreen(page) {
  await sh(page, (t) => t.usePersonalScreen());
  await settle(page);
}
// sideView(page, key): the sidebar's Tiles | Screens | Mobile screens ('mobile') shown (D405)
async function sideView(page, key) {
  const t = page.locator(`bx-side .view[data-view="${key}"]`);
  if (await t.count()) await t.click(); // (pulled out: shown already)
  await settle(page);
}
// meMenu(page, label, how): the top bar's last button (settings, docs, sign out: D436), and that line of its menu
const ME = 'bx-shell .top button.chip.me';
async function meMenu(page, label = 'Settings', how = 'click') {
  await page.locator(ME)[how]();
  await page.locator('bx-shell bx-menu[open] .it', { hasText: label })[how]();
}
async function openTile(page, p) {
  await sh(page, (t, p) => t.openTile(p), p);
  await waitSel(page, `.card[data-path="${p}"] bx-frame`, { state: 'attached' });
}
// foldPrompts: fold the decisions popover (D195) over a tile's window — a
// seeded tile with an interface to bind wears one over the top of its page
async function foldPrompts(page, p) {
  await sh(page, (t, p) => t.query(`.pqpop[data-prompts-for="${p}"] .pqx`)?.click(), p);
  await settle(page);
}
async function closeTile(page, p) {
  await sh(page, (t, p) => t.closeTile(p), p);
  await settle(page);
}
// tileFrame: the Playwright Frame of a mounted tile's document.
async function tileFrame(page, p, { timeout = 15000 } = {}) {
  const deadline = Date.now() + timeout;
  for (;;) {
    const f = page.frames().find((f) => f.url().includes(`/c/${p}/`));
    if (f) return f;
    if (Date.now() > deadline) throw new Error(`tile frame ${p} never appeared`);
    await sleep(100);
  }
}

// The admin tile is its own document (not the shell): navigate by hash and
// wait for the tab's own text. A hash-only change never switches tabs (the
// constructor reads the hash), hence the reload.
async function gotoTab(page, hash, waitText) {
  await page.goto(`${URL}/c/tiles/admin/#${hash}`);
  await page.reload();
  await page.waitForSelector(`text=${waitText}`, { timeout: 15000 });
  await settle(page);
}

async function shot(page, name, opts = {}) {
  // A full-page shot leaves Chromium at another scroll offset than its
  // scroll anchoring remembers: the next layout snaps the page back and a
  // click right after the shot lands elsewhere (passes/sandboxes.js traced
  // it). Put the scroll back where it was.
  const at = await page.evaluate(() => [scrollX, scrollY]).catch(() => null);
  await page.screenshot({ path: `${OUT}/${name}.png`, fullPage: true, ...opts });
  if (at) await page.evaluate(([x, y]) => window.scrollTo(x, y), at).catch(() => {});
  log('wrote', name + '.png');
}

// shotEl: screenshot one element (a pop-up window): a page shot may not frame it.
async function shotEl(page, selector, name) {
  const el = page.locator(selector).first();
  await el.scrollIntoViewIfNeeded().catch(() => {});
  await el.screenshot({ path: `${OUT}/${name}.png` });
  log('wrote', name + '.png');
}

// Text dump of every <select> under a selector (native dropdowns don't render
// in screenshots) → out/<name>.txt
async function dumpSelects(page, name, selector = 'select') {
  const rows = await page.locator(selector).evaluateAll((sels) => sels.map((s) => ({
    title: s.title, value: s.value,
    options: [...s.options].map((o) => `${o.selected ? '*' : ' '} [${o.value}] ${o.textContent.trim()}${o.title ? '   // ' + o.title.replace(/\n/g, ' ⏎ ') : ''}`),
  })));
  const txt = rows.map((r, i) => `select#${i} value=${JSON.stringify(r.value)}${r.title ? ' title=' + JSON.stringify(r.title) : ''}\n  ${r.options.join('\n  ')}`).join('\n\n');
  fs.writeFileSync(`${OUT}/${name}.txt`, txt + '\n');
  log('wrote', name + '.txt');
}

// closeCtx: flush the shell's debounced layout save (400 ms) before closing
// the context — otherwise the pass's last change (a closed tile, a screen
// switch) never reaches the server and the NEXT pass starts from stale state.
// And the pass's own routes finish first (unroutedAll).
async function closeCtx(ctx, page) {
  await sh(page, (t) => t?.flushSave?.()).catch(() => {});
  await unroutedAll(ctx);
  await ctx.close();
}

// unroutedAll(target): a page's or a context's routes (a context's pages'
// too) taken off before it closes, the handlers under way let go: what
// they still do is for a page that is going, and its errors are dropped. A
// page asks again for what a route of the pass forwards (route.fetch) when
// it likes — a listing a change of the workspace sent it for — and a
// handler still out at the close rejected at the browser's close,
// uncaught, after every check passed (tileIcons: "route.fetch: Target
// page, context or browser has been closed … while running route
// callback"). (Not behavior 'wait': a handler under way never settled
// once, importSource's on a loaded machine, and the close waited forever.)
async function unroutedAll(target) {
  for (const p of typeof target.pages === 'function' ? target.pages() : []) await p.unrouteAll({ behavior: 'ignoreErrors' });
  await target.unrouteAll({ behavior: 'ignoreErrors' });
}

// checker(name): PASS/FAIL lines to out/<name>.txt; done() throws when any failed.
// skip(msg): a part this environment can't exercise — a SKIP line (also in
// shots.log) with the reason, never a timeout and never a silent pass.
function checker(name) {
  const file = `${OUT}/${name}.txt`;
  fs.writeFileSync(file, '');
  const fails = [];
  // one line a check, always: the runner counts a file only when every line of it is a PASS/FAIL/SKIP line (all.js
  // checks()), so a message that quoted a page's text with a line break in it took the whole pass's tally to 0
  const line = (msg) => String(msg).replace(/\s*[\r\n]+\s*/g, ' ⏎ ');
  const check = (cond, msg) => { fs.appendFileSync(file, `${cond ? 'PASS' : 'FAIL'} ${line(msg)}\n`); if (!cond) fails.push(msg); };
  const skip = (msg) => { fs.appendFileSync(file, `SKIP ${line(msg)}\n`); log(`SKIP ${name}: ${msg}`); };
  const done = () => { if (fails.length) throw new Error(`${name}: ${fails.length} check(s) failed:\n  ${fails.join('\n  ')}`); };
  return { check, skip, done };
}

// The terminal window's pickers (the session in view's network, tile API,
// VM, GPU) sit on its status bar along the bottom (D202, web/frame-status.js),
// and only while there is a session — an empty window shows the launcher
// and no pickers (before D202 the bar drew pickers for none: a pass that
// wants them starts a session first). A window under 640 px folds them into
// one chip whose menu holds the same choices, so a pass that needs the
// selects keeps the window wide (the default 680 px is). showPickers opens
// that menu on a narrow window (a no-op on a wide one); PICKERS scopes a
// selector to the status bar.
const showPickers = (page, src) => fr(page, src, (f) => { if (f.narrow) f.setTools(true); });
const PICKERS = '.status';

// The seeded agent tiles keep their data in encrypted resources (gocryptfs);
// without the binary xbind HOLDS them and every call is a 502. run.sh looks
// for it the way xbind does (XBIN_GOCRYPTFS, next to bin/xbind, PATH) and sets
// HARNESS_NO_GOCRYPTFS to the reason when there is none; the passes that need
// those tiles skip on it rather than time out.
const noGocryptfs = () => process.env.HARNESS_NO_GOCRYPTFS || '';

module.exports = { pw, launch, URL, OUT, fs, sleep, log, THEME, themed, login, navWatch, privateHosts, closeCtx, unroutedAll, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, ME, meMenu, openTile, sideView, foldPrompts, closeTile, tileFrame, gotoTab, shot, shotEl, dumpSelects, checker, showPickers, PICKERS, noGocryptfs };

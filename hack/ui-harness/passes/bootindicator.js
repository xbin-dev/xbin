// hack/ui-harness/passes/bootindicator.js — D298: the boot indicator, with
// the page's module held back (a Playwright route), so a slow link is a
// held request and nothing is timed by sleeping:
//   1. the shell (/c/shell/bx-shell.js held), in the system's dark and light:
//      <bx-shell> undefined, theme.css's bar and "Loading the workspace…"
//      from the first paint, the canvas colour the shell will paint, the
//      bar still under reduced motion; 2 s after the navigation began (not
//      before) the second line, "Still loading on a slow connection" and
//      how much has arrived as an element of its own, which moves as more
//      arrives; at 390 px nothing overflows. Released: the shell is defined,
//      works, and nothing of the indicator is left;
//   2. a shell that throws instead: once the page has loaded, the indicator
//      says the workspace didn't start, still, and its line where to look;
//   3. an xbind page (/xbin/limits, its module held): "Loading…", the line
//      from the page's own bx-boot.js, gone when released;
//   4. tile documents: theme.css's rules never match one that uses none of
//      these elements (nor xbind's pages' elements anywhere but as the
//      body's child); a tile that nests a <bx-shell> gets the indicator
//      from CSS, and no second line (not a top-level document).
// Stills, dark and light: the held shell (1280 and 390), the failed
// shell, the held /xbin/limits — also copied to $B8_SHOTS when it is set.
const path = require('path');
const { URL, fs, log, login, closeCtx, openShell, usePersonalScreen, openTile, tileFrame, waitFor, shot, checker } = require('../lib');

const ROOTS = ['bx-shell', 'bx-agent-dock', 'bx-llm-page', 'bx-system-page', 'bx-limits-page', 'bx-partitions-page', 'bx-devices-page', 'bx-settings', 'bx-inbox'];

// keep: a still copied where a batch collects them ($B8_SHOTS), when set
function keep(name) {
  const dir = process.env.B8_SHOTS;
  if (!dir) return;
  fs.mkdirSync(dir, { recursive: true });
  fs.copyFileSync(`${process.env.OUT || path.join(__dirname, '..', 'out')}/${name}.png`, path.join(dir, `${name}.png`));
}
// still: a screenshot with the bar at rest (reduced motion: the accent in
// the middle of its track), so the stills don't depend on the frame caught
async function still(page, name) {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await shot(page, name, { fullPage: false });
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  keep(name);
}

// hold(page, glob): every request to glob waits until release()
async function hold(page, glob) {
  let release;
  const gate = new Promise((r) => { release = r; });
  await page.route(glob, async (route) => { await gate; await route.continue(); });
  return { release: () => release() };
}

// the indicator as the page draws it on its root element `name`
const state = (name) => {
  const el = document.querySelector(name);
  const b = el && getComputedStyle(el, '::before'), a = el && getComputedStyle(el, '::after');
  const line = document.querySelector('[data-bx-boot-slow]');
  return {
    present: !!el,
    defined: !!customElements.get(name),
    before: b ? { content: b.content, position: b.position, width: b.width, animation: b.animationName, bg: b.backgroundImage } : null,
    after: a ? { content: a.content, color: a.color } : null,
    box: el ? { display: getComputedStyle(el).display, height: el.getBoundingClientRect().height, bg: getComputedStyle(el).backgroundColor } : null,
    canvas: getComputedStyle(document.documentElement).getPropertyValue('--bx-bg').trim(),
    scheme: getComputedStyle(document.documentElement).getPropertyValue('--bx-scheme').trim(),
    line: line ? { text: line.textContent, words: line.firstElementChild?.textContent, size: line.querySelector('[data-bx-boot-size]')?.textContent ?? null, at: window.__bxSlowAt } : null,
    boot: document.documentElement.dataset.bxBoot ?? null,
    overflow: document.documentElement.scrollWidth > innerWidth,
    now: performance.now(),
    responseEnd: performance.getEntriesByType('navigation')[0]?.responseEnd ?? null,
  };
};

// when the second line was added (ms since the navigation began)
function markSlowLine() {
  new MutationObserver((_, o) => {
    if (document.querySelector('[data-bx-boot-slow]')) { window.__bxSlowAt = performance.now(); o.disconnect(); }
  }).observe(document, { childList: true, subtree: true });
}

const rgb = (hex) => { const n = parseInt(hex.slice(1), 16); return `rgb(${n >> 16}, ${(n >> 8) & 255}, ${n & 255})`; };

async function heldShell(browser, check, scheme) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { colorScheme: scheme, viewport: { width: 1280, height: 800 } });
  await ctx.addInitScript(markSlowLine);
  const held = await hold(page, '**/c/shell/bx-shell.js');
  await page.goto(`${URL}/c/root/`, { waitUntil: 'commit' });
  // (at `commit` the document may have no <body> yet, and no <bx-shell>: nothing to ask the style of — asked again)
  await page.waitForFunction(() => { const el = document.querySelector('bx-shell') || document.body; return !!el && getComputedStyle(el, '::after').content.includes('Loading the workspace'); }, null, { timeout: 15000 });
  let s = await page.evaluate(state, 'bx-shell');
  check(!s.defined && s.after.content === '"Loading the workspace…"', `${scheme}: the held shell is undefined and says "Loading the workspace…" (${s.after?.content})`);
  check(s.before.position === 'fixed' && s.before.width === '120px' && s.before.animation === 'bx-boot-bar' && /gradient/.test(s.before.bg),
    `${scheme}: the accent bar, moving (${JSON.stringify(s.before)})`);
  check(s.scheme === scheme, `${scheme}: the page follows the system's ${scheme} (--bx-scheme ${s.scheme})`);
  check(s.box.display === 'block' && s.box.height === 800 && s.box.bg === rgb(s.canvas),
    `${scheme}: the undefined shell holds the shell's box and canvas colour (${JSON.stringify(s.box)}, --bx-bg ${s.canvas})`);
  log(`bootIndicator: ${scheme}: the indicator drawn by ${Math.round(s.now)} ms after the navigation began (the HTML's last byte at ${Math.round(s.responseEnd)} ms)`);

  await page.waitForSelector('[data-bx-boot-slow] [data-bx-boot-size]', { timeout: 15000 });
  s = await page.evaluate(state, 'bx-shell');
  check(s.line.words === 'Still loading on a slow connection' && /^(\d+(\.\d)? (KB|MB)|\d+ files?) so far$/.test(s.line.size),
    `${scheme}: the second line and its figure as an element of its own ("${s.line.words}" + "${s.line.size}")`);
  check(s.line.at >= 1900, `${scheme}: the line came 2 s after the navigation began, not before (${Math.round(s.line.at)} ms)`);

  if (scheme === 'dark') {
    // more arrives: the figure moves within a tick or two
    const was = s.line.size;
    await page.evaluate(() => fetch(`/vendor/theme.css?harness=${Date.now()}`).then((r) => r.text()));
    const moved = await page.waitForFunction((w) => document.querySelector('[data-bx-boot-size]')?.textContent !== w, was, { timeout: 5000 }).then(() => true, () => false);
    check(moved, `dark: the figure updates as more arrives (was "${was}")`);
    // reduced motion: a static bar, still there
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const still2 = await page.evaluate(state, 'bx-shell');
    check(still2.before.animation === 'none' && still2.before.width === '120px', `dark, reduced motion: the bar stays, static (${still2.before.animation})`);
    await page.emulateMedia({ reducedMotion: 'no-preference' });
  }
  await still(page, `boot-indicator-shell-${scheme}`);
  await page.setViewportSize({ width: 390, height: 800 });
  const n = await page.evaluate(state, 'bx-shell');
  check(!n.overflow, `${scheme}, 390 px: nothing overflows the width`);
  await still(page, `boot-indicator-shell-390-${scheme}`);
  await page.setViewportSize({ width: 1280, height: 800 });

  // released: the shell starts and nothing of the indicator is left
  held.release();
  await page.waitForFunction(() => !!customElements.get('bx-shell'), null, { timeout: 30000 });
  await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 20000, label: 'the released shell loaded its layout' });
  s = await page.evaluate(state, 'bx-shell');
  check(s.defined && s.before.content === 'none' && s.after.content === 'none' && !s.line && s.boot == null,
    `${scheme}: released, the shell is up and nothing of the indicator is left (${JSON.stringify({ before: s.before.content, after: s.after.content, line: s.line, boot: s.boot })})`);
  check(s.box.display === 'flex', `${scheme}: the shell's own :host box (${s.box.display})`);

  // a shell that throws: once the page has loaded, it says so
  await page.unroute('**/c/shell/bx-shell.js');
  await page.route('**/c/shell/bx-shell.js', (route) => route.fulfill({ status: 200, contentType: 'text/javascript', body: 'throw new Error("bootIndicator: a shell that never starts");\n' }));
  await page.goto(`${URL}/c/root/`, { waitUntil: 'commit' });
  const failed = await page.waitForFunction(() => document.documentElement.dataset.bxBoot === 'failed', null, { timeout: 20000 }).then(() => true, () => false);
  s = await page.evaluate(state, 'bx-shell');
  check(failed && s.after.content === '"The workspace didn\'t start"' && s.before.animation === 'none' &&
    s.line?.words === 'The browser\'s console says why' && s.line?.size == null,
  `${scheme}: a shell that throws — "${s.after.content}", the bar still, the line "${s.line?.text}"`);
  await still(page, `boot-indicator-failed-${scheme}`);
  await ctx.close();
}

async function heldPage(browser, check, scheme) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { colorScheme: scheme, viewport: { width: 1280, height: 800 } });
  await ctx.addInitScript(markSlowLine);
  const held = await hold(page, '**/vendor/limits-page.js');
  await page.goto(`${URL}/xbin/limits`, { waitUntil: 'commit' });
  await page.waitForFunction(() => { const el = document.querySelector('bx-limits-page') || document.body; return !!el && getComputedStyle(el, '::after').content.includes('Loading'); }, null, { timeout: 15000 });
  let s = await page.evaluate(state, 'bx-limits-page');
  check(!s.defined && s.after.content === '"Loading…"' && s.before.animation === 'bx-boot-bar', `/xbin/limits ${scheme}: held, "Loading…" and the bar (${s.after.content})`);
  await page.waitForSelector('[data-bx-boot-slow] [data-bx-boot-size]', { timeout: 15000 });
  s = await page.evaluate(state, 'bx-limits-page');
  check(s.line.words === 'Still loading on a slow connection' && s.line.at >= 1900, `/xbin/limits ${scheme}: the page's own bx-boot.js adds the line at ${Math.round(s.line.at)} ms`);
  await still(page, `boot-indicator-limits-${scheme}`);
  held.release();
  await page.waitForFunction(() => !!customElements.get('bx-limits-page') && !!document.querySelector('bx-limits-page').shadowRoot, null, { timeout: 30000 });
  s = await page.evaluate(state, 'bx-limits-page');
  check(s.after.content === 'none' && !s.line, `/xbin/limits ${scheme}: released, the page is up and the indicator gone`);
  await ctx.close();
}

async function tileDocs(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 800 } });
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, 'apps/welcome');
  const f = await tileFrame(page, 'apps/welcome');
  await f.waitForLoadState('load');
  const r = await f.evaluate((roots) => {
    const linked = !!document.querySelector('link[rel~="stylesheet"][href*="/vendor/theme.css"]');
    const drawn = (el) => ['::before', '::after'].some((p) => /Loading|didn't start/.test(getComputedStyle(el, p).content));
    const any = [...document.querySelectorAll('*')].some(drawn);
    // xbind's pages' elements anywhere but as the body's child: never
    const wrap = document.createElement('div');
    for (const n of roots.slice(1)) wrap.append(document.createElement(n));
    document.body.append(wrap);
    const nested = [...wrap.children].some(drawn);
    wrap.remove();
    // a tile that nests a shell: the CSS indicator, no second line
    const shellEl = document.createElement('bx-shell');
    document.body.append(shellEl);
    const shellDrawn = getComputedStyle(shellEl, '::after').content;
    return { linked, any, nested, shellDrawn, defined: !!customElements.get('bx-shell'), shellEl: true };
  }, ROOTS);
  check(r.linked, 'the welcome tile links theme.css (the case the rules must not match)');
  check(!r.any, 'a tile document using none of the elements shows no indicator anywhere');
  check(!r.nested, 'xbind\'s pages\' elements inside a tile\'s <div> never draw it');
  check(r.defined || r.shellDrawn === '"Loading the workspace…"', `a tile nesting a <bx-shell>: the indicator from CSS (${r.shellDrawn})`);
  // no second line in a framed document, even well past its delay
  const t0 = await f.evaluate(() => performance.now());
  await f.waitForFunction((from) => performance.now() > Math.max(from, 2000) + 1500, t0, { timeout: 10000 });
  const line = await f.evaluate(() => { const l = !!document.querySelector('[data-bx-boot-slow]'); document.querySelector('body > bx-shell')?.remove(); return l; });
  check(!line, 'a framed document gets no second line (top-level documents only)');
  await closeCtx(ctx, page);
}

async function bootIndicator(browser) {
  const { check, done } = checker('boot-indicator');
  for (const scheme of ['dark', 'light']) await heldShell(browser, check, scheme);
  for (const scheme of ['dark', 'light']) await heldPage(browser, check, scheme);
  await tileDocs(browser, check);
  log('bootIndicator: done');
  done();
}

module.exports = { bootIndicator };

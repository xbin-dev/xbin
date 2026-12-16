// hack/ui-harness/passes/tabstrip.js — a pane's tab strip in the terminal
// window (D202) scrolls when its tabs don't fit, and a tab the user scrolled
// into view can be clicked or tapped. The window keeps each pane's ACTIVE
// tab in view (frame-ide-view.js revealTabs) — only when it changes: before
// D202 the bar did so after every render, and a press anywhere in the
// window re-renders it (the window comes to the front) — the strip jumped
// back between pointerdown and pointerup, so the click never reached the
// tab (on a phone the tap landed on another tab's ✕ and ended that session).
//
// "Selected" is read as the strip shows it: the tapped tab is the one marked
// on, and its session is the one in view. The frame's own list of sessions
// follows the server's listing (term-sessions.js tabsFrom: a tab still
// waiting for its id goes after the listed ones), so its order can differ
// from the strip's, which keeps the order the tabs came in: a session whose
// start was slow (32 runs at once, 2026-12-16) is last in the list and first
// in the strip. The third run makes that happen on purpose (its first
// session's socket held back until the others have theirs) — reading the
// list's index (`activeTab === 0`) there fails every time, while the tap
// selects the tapped tab.
const { URL, sleep, login, closeCtx, settle, sh, fr, waitFor, openShell, usePersonalScreen, openTile, checker } = require('../lib');

const TILE = 'apps/crawler';
const N = 9;

// the strip as drawn: its scroll, the tab marked on (its ref), the session in view's tab (the frame's), the list's index
async function strip(page) {
  return sh(page, (t, src) => {
    const f = t.frameFor(src), s = f.renderRoot.querySelector('.pane.focus .ptabs .strip'), api = f.testApi();
    return { left: s.scrollLeft, over: s.scrollWidth - s.clientWidth, active: api.activeTab, narrow: api.narrow,
      on: s.querySelector('.ptab.on')?.dataset.ref || '', inView: api.ide.sessionRef() || '', first: api.ide.sessionRef(0) || '' };
  }, TILE);
}

// lateFirst(page): the first session's socket held back (its start slow) until the rest have started
async function lateFirst(page) {
  let held = null, n = 0;
  const go = () => { if (held) { const w = held; held = null; w.connectToServer(); } };
  await page.routeWebSocket(/\/ws\/term\?/, (ws) => {
    if (new globalThis.URL(ws.url()).searchParams.has('session') || n++ > 0) { ws.connectToServer(); return; }
    held = ws;
  });
  return go;
}

// one run: N shells, the last active, the strip scrolled back to its start
// by hand, then a press on the first tab
async function run(browser, check, name, ctxOpts, press, { late = false } = {}) {
  const { ctx, page } = await login(browser, 'admin', 'admin', ctxOpts);
  const release = late ? await lateFirst(page) : null;
  for (const s of await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
  await ctx.request.put(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`, { data: { open: true, active: 0, pop: { dx: 24, dy: 44, w: 560, h: 360 } } });
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await fr(page, TILE, (f) => f.open('term'));
  await settle(page);
  for (let i = 0; i < 60 && (await fr(page, TILE, (f) => f.tabs.length)) < N; i++) {
    await fr(page, TILE, (f) => f.newTerm());
    await sleep(150);
  }
  if (release) { // the others first, then the first one's
    await waitFor(page, (t, a) => t.frameFor(a.src).testApi().tabs.filter((x) => x.id).length >= a.n - 1, { src: TILE, n: N }, { timeout: 60000, label: 'every other tab has its session' });
    release();
  }
  await waitFor(page, (t, a) => t.frameFor(a.src).testApi().tabs.filter((x) => x.id).length >= a.n, { src: TILE, n: N }, { timeout: 60000, label: 'every tab has its session' });
  // the strip's last tab chosen (the frame's list may hold the tabs in another order: see the top)
  const last = await fr(page, TILE, (f) => {
    const p = f.ide.panes.find((x) => x.focus), ref = p.tabs[p.tabs.length - 1];
    f.setActiveTab(f.tabs.findIndex((_, i) => f.ide.sessionRef(i) === ref));
    return ref;
  });
  await settle(page);
  // the card to the top of the pane: its window follows it (D66), so the
  // tab strip is on screen wherever the card was placed (scrolling the
  // viewport-fixed window itself into view scrolls nothing)
  await sh(page, (t, p) => t.query(`.card[data-path="${p}"]`)?.scrollIntoView({ block: 'start' }), TILE);
  await sleep(200);
  await settle(page);
  const s0 = await strip(page);
  check(s0.narrow && s0.over > 40 && s0.left > 0 && s0.on === last, `${name}: the strip overflows and shows the active last tab (${last}; ${JSON.stringify(s0)})`);
  // the user scrolls back to the start
  await sh(page, (t, src) => { t.frameFor(src).renderRoot.querySelector('.pane.focus .ptabs .strip').scrollLeft = 0; }, TILE);
  await sleep(100);
  const ids = await fr(page, TILE, (f) => f.tabs.map((x) => x.id));
  const first = page.locator(`bx-frame[src="${TILE}"] .pane.focus .ptab[data-ref^="s:"]`).first();
  const tapped = await first.getAttribute('data-ref');
  if (late) check(s0.first && s0.first !== tapped, `${name}: the slow first session is not first in the frame's list, as it is in the strip (list's first ${s0.first}, strip's ${tapped})`);
  const box = await first.locator('.lbl').boundingBox();
  await press(page, box.x + Math.min(8, box.width / 2), box.y + box.height / 2);
  await sleep(300);
  const s1 = await strip(page);
  const after = await fr(page, TILE, (f) => f.tabs.map((x) => x.id));
  check(s1.on === tapped && s1.inView === tapped && s1.left === 0, `${name}: the tab scrolled into view was selected, its session in view (tapped ${tapped}; ${JSON.stringify(s1)})`);
  check(after.length === ids.length, `${name}: no session ended by the press (${ids.length} → ${after.length})`);
  // leave nothing behind: the tabs' sessions end, the window closes
  await fr(page, TILE, (f) => { while (f?.tabs.length) f.closeTab(0); });
  await fr(page, TILE, (f) => f.closeTerminal());
  await settle(page);
  await closeCtx(ctx, page);
}

async function tabStrip(browser) {
  const { check, done } = checker('tab-strip');
  await run(browser, check, 'mouse', { viewport: { width: 1400, height: 1800 } }, async (page, x, y) => {
    await page.mouse.move(x, y);
    await page.mouse.down();
    await sleep(100); // the window re-renders on pointerdown (it comes to the front)
    await page.mouse.up();
  });
  const tap = (page, x, y) => page.touchscreen.tap(x, y);
  await run(browser, check, 'phone', { viewport: { width: 400, height: 800 }, hasTouch: true, isMobile: true }, tap);
  await run(browser, check, 'phone, a slow first session', { viewport: { width: 400, height: 800 }, hasTouch: true, isMobile: true }, tap, { late: true });
  done();
}

module.exports = { tabStrip };

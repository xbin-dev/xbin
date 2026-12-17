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
//
// The third run also forces the order that lost that first tab (237 runs at
// once, 2026-12-17): the second tab's session frame is held until a listing
// that names its session has landed, so the listing meets two tabs still
// starting and a session neither has said is its own. The frame took it for
// the FIRST tab's (a guess), and when the second tab's terminal then said it
// was its own, the first tab was removed as a duplicate — its terminal
// unmounted, its session back later as a new tab at the end. Now: the first
// tab stays where it is with its key and ref, no tab is removed, no terminal
// is handed another tab's session, and the server's sessions are the tabs.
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

// forcedOrder(page): the first tab's socket held back whole (its start slow,
// go() lets it through), the second's connected but what the server says
// held (its session frame late, second() lets it through)
async function forcedOrder(page) {
  const st = { n: 0, first: null, second: null, queue: [], hold: true };
  await page.routeWebSocket(/\/ws\/term\?/, (ws) => {
    if (new globalThis.URL(ws.url()).searchParams.has('session')) { ws.connectToServer(); return; }
    const i = st.n++;
    if (i === 0) { st.first = ws; return; }
    if (i > 1) { ws.connectToServer(); return; }
    st.second = ws.connectToServer();
    st.second.onMessage((m) => (st.hold ? st.queue.push(m) : ws.send(m)));
    st.release = () => { st.hold = false; for (const m of st.queue.splice(0)) ws.send(m); };
  });
  st.go = () => { const w = st.first; st.first = null; try { w?.connectToServer(); } catch { /* the page closed it: its tab went */ } };
  return st;
}

// until(fn): a node-side condition, polled (the route's sockets), at most 30 s
async function until(fn, label) {
  for (let i = 0; i < 600; i++) { const v = await fn(); if (v) return v; await sleep(50); }
  throw new Error(`until ${label}: timed out`);
}

// the frame's tabs as identities: key, ref, id, and whether the id is a guess
const tabsOf = (page) => fr(page, TILE, (f) => f.tabs.map((x) => ({ key: x.key, ref: x.ref, id: x.id, guess: x.guess })));
// the caller's sessions on the tile, as the server lists them
const serverIds = async (ctx) => (await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()).map((s) => s.id);

// watchTabs(page): every session element the window mounts (data-key), and
// every session id it hands one ([key, id]) — read by tabLog(page)
async function watchTabs(page) {
  await sh(page, (t, src) => {
    const root = t.frameFor(src).renderRoot, log = { seen: [], given: [] };
    globalThis.tabStripLog = log;
    const note = (el) => {
      if (!el.matches?.('bx-terminal, bx-agent')) return;
      if (!log.seen.includes(el.dataset.key)) log.seen.push(el.dataset.key);
      if (el.getAttribute('session')) log.given.push([el.dataset.key, el.getAttribute('session')]);
    };
    root.querySelectorAll('bx-terminal, bx-agent').forEach(note);
    new MutationObserver((ms) => {
      for (const m of ms) {
        if (m.type === 'attributes') { if (m.target.getAttribute('session')) log.given.push([m.target.dataset.key, m.target.getAttribute('session')]); }
        else m.addedNodes.forEach(note);
      }
    }).observe(root, { subtree: true, childList: true, attributes: true, attributeFilter: ['session'] });
  }, TILE);
}
const tabLog = (page) => sh(page, (t, src) => ({ ...globalThis.tabStripLog, mounted: [...t.frameFor(src).renderRoot.querySelectorAll('bx-terminal, bx-agent')].map((el) => el.dataset.key) }), TILE);

// one run: N shells, the last active, the strip scrolled back to its start
// by hand, then a press on the first tab
async function run(browser, check, name, ctxOpts, press, { late = false } = {}) {
  const { ctx, page } = await login(browser, 'admin', 'admin', ctxOpts);
  const st = late ? await forcedOrder(page) : null;
  for (const id of await serverIds(ctx)) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(id)}`);
  await ctx.request.put(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`, { data: { open: true, active: 0, pop: { dx: 24, dy: 44, w: 560, h: 360 } } });
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await fr(page, TILE, (f) => f.open('term'));
  await settle(page);
  let one = null; // the first tab: {key, ref}
  if (st) {
    await watchTabs(page);
    await fr(page, TILE, (f) => f.newTerm());
    await until(() => st.first, 'the first tab dials');
    [one] = await tabsOf(page);
    await fr(page, TILE, (f) => f.newTerm());
    await until(() => st.second, 'the second tab dials');
    // its session exists (the first's does not: its socket never reached xbind), and a listing naming it has landed
    const [x] = await until(async () => { const l = await serverIds(ctx); return l.length === 1 && l; }, "the second tab's session on the server");
    await waitFor(page, (t, a) => t.frameFor(a.src).testApi().listing.ids.includes(a.x), { src: TILE, x }, { timeout: 30000, label: 'a listing that names the second tab\'s session' });
    const mid = await tabsOf(page);
    check(mid.length === 2 && mid.find((t) => t.key === one.key)?.id !== x,
      `${name}: a listing that lands before the second tab's session frame does not give the first tab, still starting, the second's session (${x}; ${JSON.stringify(mid)})`);
    st.release();
    const two = (await tabsOf(page)).find((t) => t.key !== one.key);
    await waitFor(page, (t, a) => t.frameFor(a.src).testApi().tabs.some((y) => y.key === a.key && y.id === a.x), { src: TILE, key: two.key, x }, { timeout: 30000, label: 'the second tab has its session' });
    const after = await tabsOf(page);
    const still = after.find((t) => t.key === one.key);
    check(after.length === 2 && !!still && still.ref === one.ref && !still.id,
      `${name}: once the second tab's terminal says the session is its own, the first tab is still there, starting, with its key and ref (${JSON.stringify({ one, after })})`);
  }
  for (let i = 0; i < 60 && (await fr(page, TILE, (f) => f.tabs.length)) < N; i++) {
    await fr(page, TILE, (f) => f.newTerm());
    await sleep(150);
  }
  if (st) { // the others first, then the first one's
    await waitFor(page, (t, a) => t.frameFor(a.src).testApi().tabs.filter((x) => x.id).length >= a.n - 1, { src: TILE, n: N }, { timeout: 60000, label: 'every other tab has its session' });
    st.go();
  }
  await waitFor(page, (t, a) => t.frameFor(a.src).testApi().tabs.filter((x) => x.id).length >= a.n, { src: TILE, n: N }, { timeout: 60000, label: 'every tab has its session' });
  if (st) {
    const end = await tabsOf(page), log = await tabLog(page), srv = await serverIds(ctx);
    const first = end.find((t) => t.key === one.key);
    check(!!first && first.ref === one.ref && !!first.id && end.filter((t) => t.id === first.id).length === 1,
      `${name}: the slow first tab kept its key and ref and has a session of its own (${JSON.stringify({ one, first })})`);
    const gone = log.seen.filter((k) => !log.mounted.includes(k));
    check(!gone.length && end.length === N, `${name}: no tab was removed — every terminal the window mounted is still there (${N} tabs; gone ${JSON.stringify(gone)}, ${end.length} now)`);
    const handed = new Map();
    for (const [k, id] of log.given) handed.set(id, new Set([...(handed.get(id) || []), k]));
    const twice = [...handed].filter(([, ks]) => ks.size > 1).map(([id, ks]) => [id, [...ks]]);
    check(!twice.length, `${name}: no terminal was handed another tab's session (${JSON.stringify(twice)})`);
    const ids = end.map((t) => t.id).sort();
    check(JSON.stringify([...srv].sort()) === JSON.stringify(ids), `${name}: the server's sessions are the tabs' (${srv.length} on the server, ${ids.length} tabs)`);
  }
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
  if (late) check(tapped === `s:${one.ref}`, `${name}: the strip keeps the order the tabs came in: the slow first tab is first (${tapped}, the first tab's s:${one.ref})`);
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

// hack/ui-harness/passes/termsessions.js — the terminal session directory
// (D73): a user's sessions live on the server, so (a) a second browser
// signed in as the same user shows the same tabs, names included, and
// attaches to the same session; (b) another user on the first browser sees
// none of them and never asks for them; (c) the pref-held window state and
// the legacy browser record are adopted, not trusted; (e) the window's pref
// names the tab in view by its session — a new tab's too, once it has one,
// however late its session comes — so the next visit opens on it. The
// session tabs are in the window's panes (D202): `.ptab[data-ref^="s:"]`.
const { URL, login, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shot, checker } = require('../lib');

async function termSessions(browser) {
  const { check, done } = checker('term-sessions');
  const TAB = '.pane .ptab[data-ref^="s:"]'; // a session's tab (D202: the panes' strips)
  const tabs = (page) => page.locator(`bx-frame[src="apps/crawler"] ${TAB} .lbl`).allTextContents();
  const sessionId = (page) => page.locator('bx-frame[src="apps/crawler"] bx-terminal').first().getAttribute('session');
  const openCrawlerTerm = async (page) => {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, 'apps/crawler');
    // the home screen's default tiles can push the card (and its window) below the fold
    await page.locator('.card[data-path="apps/crawler"]').evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await fr(page, 'apps/crawler', (f) => f.open('term'));
    await fr(page, 'apps/crawler', (f) => { if (!f.tabs.length) f.newTerm(); }); // first open shows the launcher, not a bash CLI
    // the window follows its card, which earlier passes may have left in the
    // screen's right column: keep its right edge (the ✕ is there since D202) on screen
    await fr(page, 'apps/crawler', (f) => { const p = f.pop; if (p && p.x + p.w > innerWidth - 8) f.setPop({ ...p, x: Math.max(8, innerWidth - p.w - 16) }); });
    await settle(page);
    await waitSel(page, 'bx-frame[src="apps/crawler"] bx-terminal[session]', { timeout: 20000 });
  };
  // The `windows` pass leaves the shared per-user window pref off-screen (it
  // tests clamping) — reset it to a clean on-screen box BEFORE opening, so the
  // restored window (anchored to the tile, D66) is reachable. This pass
  // exercises the tab strip, not geometry.
  const resetWindow = (ctx) => ctx.request.put(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`,
    { data: { open: true, active: 0, pop: { dx: 24, dy: 44, w: 680, h: 360 } } });
  // dblclick the tab near its left edge (the label side): a one-char tab's
  // centre lands on the ✕, and the exact label box shifts with the window.
  const renameTab = (page, i = 0) => page.locator(`bx-frame[src="apps/crawler"] ${TAB}`).nth(i).dblclick({ position: { x: 6, y: 9 } });

  // ---- A: admin opens a terminal and names the tab ----
  const A = await login(browser, 'admin', 'admin');
  const purge = async (ctx) => { // sessions earlier passes left on the tile
    for (const s of await (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
  };
  await purge(A.ctx);
  await resetWindow(A.ctx);
  await openCrawlerTerm(A.page);
  const idA = await sessionId(A.page);
  check(!!idA, `A opened a session (${idA})`);
  // whatever this host adds to the window (a GPU picker, the VM toggle — on
  // the status bar since D202), the session's tab and the window's ✕ sit
  // inside the window with nothing over them, the ✕ at its top-right
  const reach = await sh(A.page, (t, TAB) => {
    const f = t.frameFor('apps/crawler'), root = f.renderRoot, box = f.testApi().popElement().getBoundingClientRect();
    const clear = (el) => {
      const r = el?.getBoundingClientRect();
      return !!r && r.width > 0 && r.left >= box.left && r.right <= box.right
        && root.elementFromPoint(r.left + Math.min(8, r.width / 2), r.top + r.height / 2)?.closest('.ptab, .winx') === el;
    };
    const x = root.querySelector('.titlebar .winx')?.getBoundingClientRect();
    return { tab: clear(root.querySelector(TAB)), close: clear(root.querySelector('.titlebar .winx')), corner: !!x && box.right - x.right < 4, narrow: f.testApi().narrow };
  }, TAB);
  check(reach.tab && reach.close && reach.corner, `the tab and the window's ✕ are in the window, uncovered, the ✕ at its corner (${JSON.stringify(reach)})`);
  await renameTab(A.page);
  // the rename is a bx-dialog (no native prompt any more): answer it through the frame's test surface
  await waitFor(A.page, (t) => !!t.frameFor('apps/crawler')?.testApi().dialog, null, { timeout: 5000, label: 'the rename dialog' });
  await fr(A.page, 'apps/crawler', (f) => f.answerDialog('ok', { v: 'deploy' }));
  await settle(A.page);
  // the window state reaches the server on a 400 ms debounce: wait for it, not for time
  for (let i = 0; i < 40; i++) {
    const w = await (await A.ctx.request.get(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`)).json().catch(() => null);
    if (w && w.open && w.pop) break;
    await new Promise((r) => setTimeout(r, 100));
  }
  const dirA = await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json();
  check(dirA.length === 1 && dirA[0].id === idA && dirA[0].name === 'deploy' && dirA[0].cwd === 'apps/crawler',
    `the directory lists A's session with its name (${JSON.stringify(dirA.map((s) => [s.id, s.name, s.clients]))})`);
  check(await A.page.evaluate(() => localStorage.getItem('bx-term:apps/crawler')) === null, 'the browser keeps no session record any more');

  // ---- B: the same user in a second browser (fresh storage) sees and attaches to it ----
  const B = await login(browser, 'admin', 'admin');
  await openShell(B.page);
  await usePersonalScreen(B.page);
  await openTile(B.page, 'apps/crawler');
  await waitFor(B.page, (t) => !!t.frameFor('apps/crawler')?.testApi().terminalOpen, null, { timeout: 15000, label: "A's open window restored in B" });
  await waitSel(B.page, 'bx-frame[src="apps/crawler"] bx-terminal[session]', { timeout: 20000 });
  const idB = await sessionId(B.page);
  const tabsB = await tabs(B.page);
  check(idB === idA, `B attached to the same session (${idB})`);
  check(tabsB.length === 1 && tabsB[0] === 'deploy', `B shows A's tab, named (${JSON.stringify(tabsB)})`);
  await shot(B.page, 'term-sessions-b', { fullPage: false });
  // a tab opened in B appears in A (the term event → re-list)
  await fr(B.page, 'apps/crawler', (f) => f.newTerm());
  await waitFor(A.page, (t, TAB) => t.frameFor('apps/crawler')?.renderRoot.querySelectorAll(TAB).length === 2, TAB, { timeout: 15000, label: "B's new tab to appear in A" });
  const dirAB = await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json();
  check(dirAB.length === 2, `two sessions now (${dirAB.length})`);
  check((await tabs(A.page)).length === 2, `A's tab bar followed (${JSON.stringify(await tabs(A.page))})`);

  // ---- C: another user on A's browser: none of admin's tabs, no request for them ----
  const asked = [];
  A.page.on('request', (r) => { if (/\/ws\/term\?session=/.test(r.url())) asked.push(r.url()); });
  await A.page.evaluate(() => fetch('/logout', { method: 'POST' }));
  await A.page.goto(`${URL}/login`);
  await A.page.fill('input[name=username]', 'dev1');
  await A.page.fill('input[name=password]', 'devpass123');
  await Promise.all([A.page.waitForNavigation(), A.page.click('button')]);
  await purge(A.ctx); // dev1's own leftovers from earlier passes — the directory is per user, so this touches none of admin's
  await openShell(A.page);
  await usePersonalScreen(A.page);
  await openTile(A.page, 'apps/crawler');
  await settle(A.page); await settle(A.page);
  const dev1Open = await fr(A.page, 'apps/crawler', (f) => f.terminalOpen);
  // first open on a fresh tile shows the chooser cards, not a bash CLI
  await fr(A.page, 'apps/crawler', (f) => f.open('term'));
  await waitFor(A.page, (t) => (t.frameFor('apps/crawler')?.renderRoot.querySelectorAll('.launcher .lcard').length || 0) >= 2, null, { timeout: 10000, label: 'the first-open launcher cards' });
  const cardNames = await A.page.$$eval('bx-frame[src="apps/crawler"] .launcher .lname', (els) => els.map((e) => e.textContent));
  check(cardNames.includes('Bash'), `first open shows the chooser cards, no auto bash (${JSON.stringify(cardNames)})`);
  check((await A.page.locator('bx-frame[src="apps/crawler"] bx-terminal').count()) === 0, 'no bash terminal auto-opened on first open');
  const dev1Dir = await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json();
  check(dev1Dir.length === 0 && dirAB.length === 2, `dev1's directory on the tile is empty while admin's two live on (${dev1Dir.length}, ${(await (await B.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()).length})`);
  check(!dev1Open, 'no window opened for dev1 from admin\'s state');
  check(asked.length === 0, `dev1's browser never asked for admin's sessions (${asked.join(', ')})`);
  await fr(A.page, 'apps/crawler', (f) => f.newTerm());
  await waitSel(A.page, 'bx-frame[src="apps/crawler"] bx-terminal[session]', { timeout: 20000 });
  const idD = await sessionId(A.page);
  const tabsD = await tabs(A.page);
  check(!!idD && idD !== idA && !dirAB.some((s) => s.id === idD), `dev1 got a fresh session of their own (${idD})`);
  check(tabsD.length === 1 && tabsD[0] === 'Bash', `dev1's shell tab is named Bash (${JSON.stringify(tabsD)})`);
  // and admin, in B, still sees exactly admin's two
  check(dirAB.every((s) => s.id !== idD), 'the two directories do not mix');

  // ---- D: the legacy browser record is adopted once and removed ----
  await fr(A.page, 'apps/crawler', (f) => f.closeTerminal());
  await A.page.evaluate((id) => localStorage.setItem('bx-term:apps/crawler', JSON.stringify({ open: true, active: 0, pop: { dx: 10, dy: 10, w: 500, h: 300 }, sessions: [{ id, name: 'legacy name' }] })), idD);
  await A.ctx.request.delete(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`);
  await A.page.reload();
  await A.page.waitForSelector('bx-shell', { timeout: 15000 });
  await waitFor(A.page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'shell after reload' });
  await usePersonalScreen(A.page);
  await openTile(A.page, 'apps/crawler');
  await waitFor(A.page, (t) => !!t.frameFor('apps/crawler')?.testApi().terminalOpen, null, { timeout: 15000, label: 'the legacy window state reopens the window' });
  await waitFor(A.page, (t, TAB) => (t.frameFor('apps/crawler')?.renderRoot.querySelector(`${TAB} .lbl`)?.textContent || '') === 'legacy name', TAB, { timeout: 10000, label: 'the legacy tab name to be adopted' });
  check(await A.page.evaluate(() => localStorage.getItem('bx-term:apps/crawler')) === null, 'the legacy record is gone after adoption');
  const dirD = await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json();
  check(dirD[0]?.name === 'legacy name', `the adopted name is on the server (${JSON.stringify(dirD.map((s) => s.name))})`);

  // ---- tidy: end every session opened here, drop the prefs ----
  for (const id of [...dirAB.map((s) => s.id), idD]) await B.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(id)}`);
  await A.ctx.request.delete(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`);
  await B.ctx.request.delete(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`);
  await sh(A.page, (t) => t.closeTile('apps/crawler'));
  await closeCtx(A.ctx, A.page);
  await closeCtx(B.ctx, B.page);

  // ---- E: the window's pref names its active tab by its session — also a tab that got its session only after it became
  //      the active one: a new tab whose sandbox took its time. The pref was saved 400 ms after the tab came, named no
  //      session then, and was never saved again: its layout kept the tab before it as the one in view, and the next
  //      visit opened the window on that one. (After the tidy: no other page of admin's saves the window) ----
  const E = await login(browser, 'admin', 'admin');
  await purge(E.ctx);
  await resetWindow(E.ctx);
  const prefOf = async (ctx) => (await ctx.request.get(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`)).json().catch(() => null);
  // the second tab's session is made 1.5 s after the tab — a sandbox that takes its time to start (an isolated xbind,
  // a loaded machine). (Its terminal's socket reaches xbind that much later, what the page sent kept for it; routed
  // before the shell loads — the route patches new documents)
  let holdNext = false;
  await E.page.routeWebSocket(/\/ws\/term\?cwd=/, (ws) => {
    const hold = holdNext;
    holdNext = false;
    if (!hold) { ws.connectToServer(); return; }
    const sent = [];
    let server = null;
    ws.onMessage((m) => (server ? server.send(m) : sent.push(m)));
    setTimeout(() => { server = ws.connectToServer(); server.onMessage((m) => ws.send(m)); for (const m of sent.splice(0)) server.send(m); }, 1500);
  });
  await openCrawlerTerm(E.page); // its first tab, a shell with its session
  holdNext = true;
  await fr(E.page, 'apps/crawler', (f) => f.newTerm()); // a second, the one in view
  await waitFor(E.page, (t) => { const a = t.frameFor('apps/crawler')?.testApi(); return !!a && a.tabs.length === 2 && a.tabs.every((x) => x.id); }, null, { timeout: 20000, label: 'two tabs with their sessions' });
  const [t1, t2] = await fr(E.page, 'apps/crawler', (f) => f.tabs.map((x) => x.id));
  const activeE = await fr(E.page, 'apps/crawler', (f) => f.tabs[f.activeTab]?.id);
  let wE = null;
  for (let i = 0; i < 30 && !(wE && wE.activeId === t2); i++) { await new Promise((r) => setTimeout(r, 100)); wE = await prefOf(E.ctx); } // (a 400 ms debounce)
  const inView = wE && wE.ide && wE.ide.panes ? Object.values(wE.ide.panes).map((p) => p.active) : [];
  check(activeE === t2 && !!wE && wE.activeId === t2 && inView.includes(`s#${t2}`), `the window's pref names the tab in view by its session once it has one (${JSON.stringify({ t1, t2, activeE, pref: wE && { active: wE.active, activeId: wE.activeId, inView } })})`);
  await closeCtx(E.ctx, E.page);
  // the next visit opens the window on that tab
  const E2 = await login(browser, 'admin', 'admin');
  await openShell(E2.page);
  await usePersonalScreen(E2.page);
  await openTile(E2.page, 'apps/crawler');
  await waitFor(E2.page, (t) => { const a = t.frameFor('apps/crawler')?.testApi(); return !!a && a.terminalOpen && a.tabs.length === 2 && a.tabs.every((x) => x.id); }, null, { timeout: 20000, label: 'the window restored with its two tabs' });
  await settle(E2.page);
  const back = await fr(E2.page, 'apps/crawler', (f) => ({ active: f.tabs[f.activeTab]?.id, tabs: f.tabs.map((x) => x.id) }));
  check(back.active === t2, `the next visit opens the window on the tab that was in view (${JSON.stringify({ t1, t2, back })})`);
  for (const id of back.tabs) await E2.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(id)}`);
  await E2.ctx.request.delete(`${URL}/api/xbin/prefs/term%3Aapps%3Acrawler`);
  await sh(E2.page, (t) => t.closeTile('apps/crawler'));
  await closeCtx(E2.ctx, E2.page);
  done();
}

module.exports = { termSessions };

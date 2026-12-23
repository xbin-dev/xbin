// hack/ui-harness/passes/maxwindow.js — a window takes the whole canvas
// (D397, shell/win-max.js), in every display mode: Maximize puts the tile's
// card over <main>'s box without reloading its page or losing its scroll,
// the other windows hidden and not unmounted; the title bar carries the
// screen's windows (a click, the arrow keys, no height added); restoring
// finds every card and the page's scroll as they were. Then: the box follows
// the sidebar, the browser window and a person's font size; a reload keeps
// it, another browser tab and the saved layout know nothing of it; closing
// the window, opening one from the sidebar, a link to a hidden tile; the
// tile's own terminal and its menu over it; a double click; a press on the
// maximized title bar moves nothing; floats and pop-outs minimize to a row
// at the canvas's foot and come back; a reader of a shared screen; a title
// bar too narrow for its name; a phone has none of it.
const { URL, login, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, tileFrame, shot, checker, THEME } = require('../lib');

const A = 'apps/pinned', B = 'apps/offline', C = 'apps/reloady';
const LONG = `<h1>long</h1>${Array.from({ length: 80 }, (_, i) => `<p>line ${i}</p>`).join('')}`;

async function maxWindow(browser) {
  const { check, done } = checker(`max-window-${THEME}`);
  const { ctx, page } = await login(browser, 'admin', 'admin');
  const prefs = `${URL}/api/xbin/prefs/layout`;
  const original = await (await ctx.request.get(prefs)).json();
  await openShell(page);

  const rect = (sel) => sh(page, (t, s) => { const r = t.query(s)?.getBoundingClientRect(); return r ? [r.left, r.top, r.width, r.height].map((v) => Math.round(v)) : null; }, sel);
  const near = (a, b) => !!a && !!b && a.every((v, i) => Math.abs(v - b[i]) <= 1);
  const card = (p) => `.card[data-path="${p}"]`;
  const visible = (p) => page.locator(`bx-canvas ${card(p)}`).isVisible();
  const state = () => sh(page, (t) => ({ max: t.maximized, min: t.minimized }));
  const press = (p, cls) => page.locator(`bx-canvas ${card(p)} .head .wc.${cls}`).click();
  const mark = async (p) => { await (await tileFrame(page, p)).evaluate(() => { window.xbinMark = 'kept'; }); };
  const marked = async (p) => (await tileFrame(page, p)).evaluate(() => window.xbinMark === 'kept').catch(() => false);
  const tabs = () => page.locator('bx-canvas .card.maxw .wtab, bx-shell .spawn.maxw .wtab').evaluateAll((l) => l.map((e) => `${e.dataset.win}${e.getAttribute('aria-selected') === 'true' ? '*' : ''}`));
  const mainRect = () => rect('main');
  const place = (tiles, mode) => sh(page, (t, a) => { t.setGeom(() => a.tiles); return t.setScreenMode(null, a.mode); }, { tiles, mode });

  const id = await sh(page, (t) => t.addScreen('canvas'));
  const grid = [{ path: A, x: 0, y: 0, w: 480, h: 384 }, { path: B, x: 480, y: 0, w: 480, h: 384 }, { path: C, x: 0, y: 480, w: 480, h: 480 }];

  // ---- 1. every mode ----
  for (const mode of ['canvas', 'fixed', 'doc', 'tiled']) {
    await place(grid, mode);
    for (const p of [A, B, C]) await waitSel(page, `bx-canvas ${card(p)} bx-frame`, { state: 'attached' });
    for (const p of [A, B, C]) await mark(p);
    const doc = await tileFrame(page, B);
    await doc.evaluate((h) => { document.body.innerHTML = h; }, LONG);
    await settle(page);
    // (Document mode: the frame has grown to its page)
    if (mode === 'doc') await waitFor(page, (t, p) => t.frameFor(p).getBoundingClientRect().height > 1000, B, { label: 'the long page grew its card' });
    else await doc.evaluate(() => { document.documentElement.scrollTop = 200; });
    await sh(page, (t) => { t.query('main').scrollTop = 120; });
    await settle(page);
    const before = await Promise.all([A, B, C].map((p) => rect(card(p)))), top0 = await sh(page, (t) => t.query('main').scrollTop);
    await sh(page, (t, p) => t.maximize(`tile:${p}`), B);
    await settle(page);
    check(near(await rect(card(B)), await mainRect()), `${mode}: the window covers the canvas's pane (${await rect(card(B))} = ${await mainRect()})`);
    const frameBox = await rect(`${card(B)} bx-frame`), m = await mainRect();
    check(Math.abs(frameBox[3] - (m[3] - 28)) <= 1, `${mode}: its page fills it under a 28 px title bar, no height added (${frameBox} in ${m})`);
    const inner = await doc.evaluate(() => innerHeight);
    check(Math.abs(inner - frameBox[3]) <= 1, `${mode}: the page's viewport is that box (${inner})`);
    check(!(await visible(A)) && !(await visible(C)) && await visible(B), `${mode}: the other windows are hidden`);
    check((await marked(A)) && (await marked(B)) && (await marked(C)), `${mode}: no page was loaded again`);
    if (mode !== 'doc') check(await doc.evaluate(() => document.documentElement.scrollTop) === 200, `${mode}: its scroll stayed`);
    check((await tabs()).join() === `tile:${A},tile:${B}*,tile:${C}`, `${mode}: the switcher holds the screen's windows, this one selected (${await tabs()})`);
    if (mode === 'canvas') await shot(page, `max-window-${THEME}`, { fullPage: false });
    // the arrow keys, then a click
    await page.locator(`bx-canvas .card.maxw .wtab[data-win="tile:${B}"]`).focus();
    await page.keyboard.press('ArrowRight');
    await waitFor(page, (t, p) => t.maximized === `tile:${p}`, C, { label: 'the arrow shows the next' });
    const at = await page.evaluate(() => { let e = document.activeElement; while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement; return e?.dataset?.win; });
    check(at === `tile:${C}` && await visible(C) && !(await visible(B)), `${mode}: → shows the next window and the keyboard goes with it (${at})`);
    await page.locator(`bx-canvas .card.maxw .wtab[data-win="tile:${A}"]`).click();
    await settle(page);
    check((await state()).max === `tile:${A}` && await visible(A), `${mode}: a click on a window's tab shows it`);
    await press(A, 'max');
    await settle(page);
    check((await state()).max === '' && await visible(A) && await visible(B), `${mode}: Restore shows them all`);
    if (mode === 'doc') await waitFor(page, (t, a) => a.every(([p, h]) => Math.abs(t.query(`.card[data-path="${p}"]`).getBoundingClientRect().height - h) <= 1), [A, B, C].map((p, i) => [p, before[i][3]]), { label: 'the cards at their heights again' }).catch((e) => check(false, String(e.message)));
    await sh(page, (t, y) => { t.query('main').scrollTop = y; }, top0);
    await settle(page);
    const after = await Promise.all([A, B, C].map((p) => rect(card(p))));
    check(before.every((r, i) => near(r, after[i])), `${mode}: every card where it was, as large (${JSON.stringify(before)} → ${JSON.stringify(after)})`);
    check((await marked(A)) && (await marked(B)) && (await marked(C)), `${mode}: still the same pages`);
  }

  // the page's own scroll outlives it: scrolled down, maximized, restored
  await place(grid, 'canvas');
  await sh(page, (t) => { t.query('main').scrollTop = 200; });
  await settle(page);
  const s0 = await sh(page, (t) => t.query('main').scrollTop);
  await press(C, 'max'); await settle(page);
  await press(C, 'max'); await settle(page);
  check(s0 > 50 && await sh(page, (t) => t.query('main').scrollTop) === s0, `the canvas keeps its scroll (${s0})`);

  // ---- 2. the pane changes under it ----
  await sh(page, (t, p) => t.maximize(`tile:${p}`), A);
  await settle(page);
  const w0 = (await mainRect())[2];
  await page.locator('bx-side button[aria-label="collapse the sidebar"]').click();
  await settle(page);
  check((await mainRect())[2] > w0 + 100 && near(await rect(card(A)), await mainRect()), 'the sidebar collapsed: the window takes the room');
  await page.setViewportSize({ width: 1100, height: 700 });
  await settle(page); await settle(page);
  check(near(await rect(card(A)), await mainRect()), 'a smaller browser window: it follows');
  await page.setViewportSize({ width: 1400, height: 900 });
  await page.locator('bx-shell aside.collapsed .expand').click();
  await ctx.request.put(`${URL}/api/xbin/prefs/settings`, { data: { fontSize: 16 } });
  await sh(page, (t) => t.flushSave());

  // ---- 3. a reload keeps it; nothing else knows ----
  await page.reload();
  await waitFor(page, (t, p) => t?.maximized === `tile:${p}`, A, { timeout: 15000, label: 'still maximized after a reload' });
  await waitSel(page, `bx-canvas ${card(A)}.maxw bx-frame`, { state: 'attached' });
  await waitFor(page, () => document.querySelector('bx-shell').style.zoom !== '', null, { label: 'the larger font size' });
  await settle(page);
  check(near(await rect(card(A)), await mainRect()), `a font size of 16: the zoom is divided out (${await rect(card(A))} = ${await mainRect()})`);
  await ctx.request.delete(`${URL}/api/xbin/prefs/settings`);
  const saved = JSON.stringify(await (await ctx.request.get(prefs)).json());
  check(!/max/i.test(saved.replace(/"name":"[^"]*"/g, '')), 'the saved layout says nothing of it');
  const p2 = await ctx.newPage();
  await openShell(p2);
  await waitFor(p2, (t, i) => t.activeScreen === i && t.openTiles.length === 3, id, { label: 'the same screen in another tab' });
  check(await sh(p2, (t) => t.maximized) === '', 'another browser tab shows the screen as it is');
  await p2.close();
  await page.reload();
  await waitFor(page, (t, p) => t?.maximized === `tile:${p}`, A, { timeout: 15000, label: 'maximized again' });
  await waitSel(page, `bx-canvas ${card(A)}.maxw bx-frame`, { state: 'attached' });

  // ---- 4. its terminal and its menu over it ----
  await press(A, 'term');
  await waitFor(page, (t, p) => !!t.frameFor(p)?.testApi().popElement(), A, { label: 'the terminal window' });
  await settle(page);
  const over = await sh(page, (t, p) => {
    const pop = t.frameFor(p).testApi().popElement(), r = pop.getBoundingClientRect(), m = t.query('main').getBoundingClientRect();
    let e = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    while (e?.shadowRoot) { const n = e.shadowRoot.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); if (!n || n === e) break; e = n; }
    return { on: pop.contains(e) || e?.getRootNode()?.host?.closest?.('.pop') === pop || !!e?.closest?.('.pop'), inPane: r.left >= m.left - 1 && r.top >= m.top - 1, r: [r.left, r.top, r.width, r.height] };
  }, A);
  check(over.on && over.inPane, `the tile's terminal window opens over it, inside the pane (${JSON.stringify(over)})`);
  await fr(page, A, (f) => f.setPop({ x: -900, y: -900, w: 500, h: 300 }));
  await settle(page); await settle(page);
  const pr = await sh(page, (t, p) => { const r = t.frameFor(p).testApi().popElement().getBoundingClientRect(), m = t.query('main').getBoundingClientRect(); return [r.left - m.left, r.top - m.top]; }, A);
  check(pr.every((v) => Math.abs(v) <= 1), `placed off the pane it stops at its corner (${pr})`);
  await shot(page, `max-window-terminal-${THEME}`, { fullPage: false });
  await fr(page, A, (f) => f.closeTerminal());
  await page.locator(`bx-canvas ${card(A)} .head button[aria-label="tile menu"]`).click();
  const line = page.locator('bx-menu[open] button.it', { hasText: 'Restore' });
  await line.waitFor({ timeout: 5000 });
  check(await line.isVisible(), 'the tile menu opens over it and offers Restore');
  await line.click();
  await settle(page);
  check((await state()).max === '', 'and Restore restores');

  // ---- 5. a double click; a press on the maximized bar ----
  const bar = async (p) => { const r = await page.locator(`bx-canvas ${card(p)} .head .spacer`).boundingBox(); return [r.x + r.width / 2, r.y + 14]; };
  let [x, y] = await bar(A);
  await page.mouse.dblclick(x, y);
  await settle(page);
  check((await state()).max === `tile:${A}`, 'a double click on the title bar maximizes');
  const geo = await sh(page, (t) => JSON.stringify(t.openTiles));
  [x, y] = await bar(A);
  await page.mouse.move(x, y); await page.mouse.down(); await page.mouse.move(x - 200, y + 200, { steps: 5 }); await page.mouse.up();
  await settle(page);
  check(await sh(page, (t) => JSON.stringify(t.openTiles)) === geo && (await state()).max === `tile:${A}`, 'a drag of the maximized title bar moves nothing');
  await page.mouse.dblclick(x, y);
  await settle(page);
  check((await state()).max === '', 'a double click restores');

  // ---- 6. closed; opened; the sidebar; a link ----
  await press(B, 'max'); await settle(page);
  await press(B, 'close');
  await waitFor(page, (t) => t.openTiles.length === 2, null, { label: 'closed' });
  check((await state()).max === '' && await visible(A), 'closing it leaves the screen as it was');
  await sh(page, (t, p) => t.openTile(p), B);
  await settle(page);
  check((await state()).max === '', 'opened again it is a window like any other');
  await sh(page, (t, p) => { t.closeTile(p); t.maximize('tile:apps/pinned'); }, B);
  await settle(page);
  const row = (p) => page.locator(`bx-side .item[data-path="${p}"]`).first();
  await row(B).click();
  await waitFor(page, (t, p) => t.maximized === `tile:${p}`, B, { label: 'the opened tile is the one shown' });
  check(await visible(B) && !(await visible(A)), 'a tile opened from the sidebar takes the maximized window\'s place');
  await row(A).click();
  await settle(page);
  check((await state()).max === `tile:${A}` && await sh(page, (t, p) => t.isOpen(p), A), 'a hidden one\'s row shows it, and closes nothing');
  await page.evaluate((p) => window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: p } })), C);
  await waitFor(page, (t, p) => t.maximized === `tile:${p}`, C, { label: 'a link shows the tile it names' });
  check(await visible(C), 'a link to a hidden tile shows it');
  await sh(page, (t) => t.restoreWindow());
  await settle(page);

  // the sidebar: the active window's row filled, the open ones ruled (D400)
  await page.mouse.move(700, 10); // off the row clicked last: its hover is a fill too
  await settle(page);
  const side = await page.locator('bx-side .item.open[data-path]').evaluateAll((l) => l.map((e) => ({ p: e.dataset.path, on: e.classList.contains('active'), bg: getComputedStyle(e).backgroundColor, rule: getComputedStyle(e, '::before').width })));
  const filled = [...new Set(side.filter((r) => r.bg !== 'rgba(0, 0, 0, 0)').map((r) => r.p))];
  check(filled.join() === C && side.every((r) => r.rule === '2px') && side.length >= 3, `the sidebar fills the active window's tile alone, the open ones have a rule (${JSON.stringify(side)})`);
  check(await page.locator('bx-canvas .lsq').count() === 0, 'no live square on tiles that are live');

  // ---- 7. floats and pop-outs ----
  await sh(page, (t, p) => t.setGeom((l) => l.map((o) => (o.path === p ? { ...o, float: { x: 500, y: 200, w: 520, h: 300, z: 120 } } : o))), B);
  await waitSel(page, `bx-canvas .float[data-path="${B}"] bx-frame`, { state: 'attached' });
  await mark(B);
  check(await page.locator(`bx-canvas ${card(A)} .wc.min`).count() === 0 && await page.locator(`bx-canvas ${card(B)} .wc.min`).count() === 1, 'Minimize is on the float, not on a grid tile');
  await press(B, 'min');
  await settle(page);
  check((await state()).min.join() === `tile:${B}` && !(await visible(B)) && await page.locator(`bx-shell .minrow .wtab[data-win="tile:${B}"]`).isVisible(), 'minimized: gone from the canvas, waiting in the row at its foot');
  const mr = await rect('.minrow'), mm = await mainRect();
  check(Math.abs(mr[1] + mr[3] - (mm[1] + mm[3])) <= 1 && mr[0] === mm[0], `the row sits at the canvas's foot (${mr} in ${mm})`);
  await shot(page, `max-window-minimized-${THEME}`, { fullPage: false });
  await sh(page, (t) => t.flushSave()); // (the float is the layout's; that it waits is this tab's)
  await page.reload();
  await waitFor(page, (t, p) => t?.minimized.includes(`tile:${p}`), B, { timeout: 15000, label: 'minimized after a reload' });
  await waitSel(page, `bx-canvas .float[data-path="${B}"] bx-frame`, { state: 'attached' });
  await mark(B);
  await page.locator(`bx-shell .minrow .wtab[data-win="tile:${B}"]`).click();
  await settle(page);
  check((await state()).min.length === 0 && await visible(B) && await marked(B), 'a click brings it back, its page as it was');
  check(await page.locator('bx-shell .minrow').count() === 0, 'and the row goes');

  await (await tileFrame(page, A)).evaluate(() => { window.xbin.window({ path: '', title: 'helper', x: 300, y: 300, width: 420, height: 240 }); });
  await page.locator('bx-shell .spawn').waitFor({ timeout: 10000 });
  const sp = await sh(page, (t) => `spawn:${t.spawnWindows[0].id}`);
  await page.locator('bx-shell .spawn .wc.max').click();
  await settle(page);
  check(near(await rect('.spawn'), await mainRect()) && (await tabs()).at(-1) === `${sp}*`, `a pop-out maximizes too, last in the switcher (${await tabs()})`);
  await page.locator(`bx-shell .spawn.maxw .wtab[data-win="tile:${A}"]`).click();
  await settle(page);
  check(await visible(A) && !(await page.locator('bx-shell .spawn').isVisible()), 'from it to a tile: the pop-out hides');
  await (await tileFrame(page, A)).evaluate(() => { window.xbin.window({ path: '', title: 'second', x: 340, y: 340, width: 420, height: 240 }); });
  await waitFor(page, (t) => t.spawnWindows.length === 2, null, { label: 'a second pop-out' });
  await settle(page);
  check(await page.locator('bx-shell .spawn', { hasText: 'second' }).isVisible() && await visible(A), 'one opened from the maximized tile shows over it');
  await sh(page, (t) => t.restoreWindow());
  await settle(page);
  await page.locator('bx-shell .spawn', { hasText: 'helper' }).locator('.wc.min').click();
  await settle(page);
  check((await state()).min.join() === sp, 'a pop-out minimizes into the row');
  await page.locator('bx-shell .minrow .wtab').click();
  await settle(page);
  check(await page.locator('bx-shell .spawn', { hasText: 'helper' }).isVisible(), 'and comes back');
  await sh(page, (t) => t.setSpawnWindows([]));

  // ---- 8. a narrow title bar ----
  await sh(page, (t, p) => t.setFloat(p, { x: 400, y: 200, w: 260, h: 240 }), B);
  await settle(page); await settle(page);
  const nar = await page.locator(`bx-canvas ${card(B)} .head`).evaluate((h) => { const nm = h.querySelector('.nm'); return { fold: h.dataset.fold, name: nm.scrollWidth <= nm.clientWidth + 1, right: h.lastElementChild.getBoundingClientRect().right <= h.getBoundingClientRect().right + 1,
    shown: [...h.querySelectorAll('.wc')].filter((b) => b.offsetWidth).map((b) => b.getAttribute('aria-label').split(' ')[0]) }; });
  check(/^term adm/.test(nar.fold) && nar.name && nar.right && ['Maximize', 'tile', 'close'].every((w) => nar.shown.includes(w)), `a narrow bar keeps the name whole; the terminal and tile admin are in the menu (${JSON.stringify(nar)})`);
  await sh(page, (t, p) => t.setFloat(p, { w: 720 }), B);
  await settle(page); await settle(page);
  check(await page.locator(`bx-canvas ${card(B)} .head`).evaluate((h) => !h.dataset.fold), 'wide again, they are back');

  // ---- 9. a reader of a shared screen ----
  const mk = await ctx.request.put(`${URL}/api/xbin/screens/org`, { data: { org: 'devs', name: 'Max HQ', edit: 'admins', tiles: [{ path: 'apps/crawler', x: 0, y: 0, w: 576, h: 384 }, { path: C, x: 576, y: 0, w: 576, h: 384 }] } });
  const oid = (await mk.json()).id;
  check(mk.ok() && !!oid, `a shared screen (${mk.status()})`);
  await waitFor(page, (t, i) => t.orgScreens.some((s) => s.id === i), oid, { label: 'the shared screen arrives' });
  await sh(page, (t, i) => t.openOrgScreen(i), oid);
  await waitSel(page, `bx-canvas ${card(C)} bx-frame`, { state: 'attached' });
  await press(C, 'max');
  await settle(page);
  const org = (await (await ctx.request.get(`${URL}/api/xbin/screens`)).json()).org.find((s) => s.id === oid);
  check((await state()).max === `tile:${C}` && near(await rect(card(C)), await mainRect()) && !(await sh(page, (t, i) => t.orgDraft(i), oid)) && org.rev === 1,
    `view mode: the reader maximizes; no draft opens and the screen stays at rev ${org.rev}`);
  await shot(page, `max-window-shared-${THEME}`, { fullPage: false });
  await sh(page, (t, i) => t.setScreen(i), id);
  await settle(page);
  check((await state()).max === '', 'the state is the screen\'s: another has its own');
  await sh(page, (t, i) => t.openOrgScreen(i), oid);
  await settle(page);
  check((await state()).max === `tile:${C}`, 'and it is there on the way back');

  // ---- 10. a phone ----
  await page.setViewportSize({ width: 400, height: 800 });
  await settle(page); await settle(page);
  check((await state()).max === '' && await page.locator('bx-canvas .wc.max, bx-canvas .wc.min').count() === 0 && await visible('apps/crawler'), 'a phone: no buttons, the tiles stacked as ever');
  await page.setViewportSize({ width: 1400, height: 900 });
  await settle(page);

  await ctx.request.delete(`${URL}/api/xbin/screens/org`, { data: { id: oid, org: 'devs' } });
  await sh(page, (t) => t.flushSave());
  await ctx.request.put(prefs, { data: original, headers: { 'X-Prefs-Writer': 'harness-max' } });
  await closeCtx(ctx, page);
  done();
}

module.exports = { maxWindow };

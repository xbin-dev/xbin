// hack/ui-harness/passes/tilepins.js — tiles pinned in the shell's top bar (D437):
//
//   1. a tile's row dragged from the sidebar onto the bar: a place held open
//      where it lands, over the tabs too, with no render of the shell; away,
//      nothing is left of it; a tab over the pins isn't theirs
//   2. a tile's window dragged up onto the bar in every mode, floating too: the
//      window stands where it was before it is let go and after, its page and
//      every other one never loaded again, the screen's layout as it was; off
//      the bar again it is a drag like any
//   3. from the tile's menu, in and out; the pins reordered by dragging
//   4. its window: under the pin, on no screen; hidden with its page kept and
//      back as it was; closed for good; over another tab, over the mobile
//      screen editor, over a tab's floats and terminal; maximized
//   5. two at once: beside each other, the one pressed last in front (in its
//      page too); one that is covered comes to the front
//   6. moved, resized, remembered over a reload; its menu: reload it alone,
//      open it on the screen, unpin
//   7. a tile's status and its waiting decisions on its pin; switched off it
//      has none, its place kept
//   8. many pins at 1000 px: the chips stay, the tabs keep their room
//   9. a phone: the page under the bar, one at a time, the menu pins
const { URL, login, closeCtx, settle, sh, fr, waitFor, openShell, shot, checker, THEME } = require('../lib');

const A = 'apps/pinned', B = 'apps/offline', C = 'apps/reloady', D = 'apps/welcome';
async function tilePins(browser) {
  const { check, done } = checker(`tilepins-${THEME}`);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const api = async (m, p, d) => { const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, data: d }); return r.json().catch(() => ({})); };
  const was = await api('GET', '/prefs/layout'), org = (await api('GET', '/screens')).org ?? [];
  const at = (path, x, y = 0) => ({ path, x, y, w: 480, h: 384 }), two = [at(A, 0), at(B, 480)];
  const S = (id, name, mode, tiles = two) => ({ id, name, ...(mode ? { mode } : {}), tiles });
  await api('PUT', '/prefs/layout', { screens: [S('sc', 'Canvas'), S('sf', 'Fixed', 'fixed'), S('sd', 'Document', 'doc'), S('st', 'Tiled', 'tiled'),
    S('sl', 'Floating', '', [at(A, 0), { ...at(B, 480), float: { x: 700, y: 300, w: 480, h: 320, z: 150 } }]),
    { id: 'tm', name: 'Pocket', mode: 'mobile', parked: true, tiles: [{ path: A, mobile: { i: 0, span: 2, rows: 3 } }] }],
  active: 'sc', hiddenOrg: Object.fromEntries(org.map((o) => [o.id, true])), side: { width: 240, tab: 'tiles', folders: [] } });
  await openShell(page);
  page.setDefaultTimeout(8000);

  const loaded = () => waitFor(page, (t) => !!t && t.screens.length > 0 && t.openTiles.length > 0, null, { timeout: 15000, label: 'the shell' });
  const layout = async () => { await sh(page, (t) => t.flushSave()); return api('GET', '/prefs/layout'); };
  const pins = () => sh(page, (t) => t.pins), stored = async () => (await layout()).side.pins ?? [];
  const names = (l) => l.map((p) => p.slice(p.indexOf('/') + 1)).join(' ');
  const wins = async () => (await sh(page, (t) => t.pinWindows)).filter((w) => w.shown).map((w) => names([w.path]) + (w.front ? '*' : '')).join(' ');
  const pin = (p) => page.locator(`.pins [data-pin="${p}"]`), win = (p) => page.locator(`.pinw[data-pin-window="${p}"]`);
  const row = (p) => page.locator(`bx-side .item[data-path="${p}"]`).first(), card = (p) => page.locator(`bx-canvas .card[data-path="${p}"]`);
  const box = async (l) => { const b = await l.boundingBox(); return b && [b.x, b.y, b.width, b.height].map(Math.round); };
  const near = (a, b, by = 1) => !!a && !!b && a.every((v, i) => Math.abs(v - b[i]) <= by);
  const page_ = async (p) => (await win(p).locator('iframe').elementHandle()).contentFrame();
  const inPage = async (p, fn, a) => { const f = await page_(p); await f.waitForLoadState('domcontentloaded'); return f.evaluate(fn, a); };
  const goto = async (id) => { await page.locator(`.tabs .tab[data-screen="${id}"]`).click(); await settle(page); };
  const menuLine = (w) => page.locator('bx-menu .it:visible', { hasText: w });
  // (what comes onto another element is its dragenter, and only the next move a dragover: twice to the same place)
  const over = async (x, y = 20) => { await page.mouse.move(x, y, { steps: 3 }); await page.mouse.move(x, y); await settle(page); };
  const take = async (l, dx = 60) => { const b = await l.boundingBox(); await page.mouse.move(b.x + dx, b.y + 14); await page.mouse.down(); await page.mouse.move(b.x + dx + 4, b.y + 11, { steps: 3 }); };
  // the bar as seen: each pin, and the place held open, by where it stands now
  const seen = async () => {
    await page.evaluate(() => Promise.all(document.querySelector('bx-shell').shadowRoot.querySelector('.pins').getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
    return page.locator('.pins .pin, .pins .pinghost').evaluateAll((l) => l.map((e) => ({ n: e.dataset.pin?.replace(/.*\//, '') ?? `{${e.querySelector('bx-tile-icon')?.getAttribute('tile')?.replace(/.*\//, '') ?? ''}}`, x: e.getBoundingClientRect().left })).sort((a, b) => a.x - b.x).map((e) => e.n).join(' '));
  };
  const clean = async () => { await settle(page); return await page.locator('.pins[data-dragging], .pins[data-hold], .pins .pinghost, .pins [data-dragged]').count() === 0 && page.locator('.pins .pin').evaluateAll((l) => l.every((e) => !e.style.translate)); };
  const centre = async (l) => { const b = await l.boundingBox(); return [b.x + b.width / 2, b.y + b.height / 2]; };

  // ---- 1. from the sidebar ----
  check(await page.locator('.pins').isHidden() && (await pins()).length === 0, 'no pins: nothing in the bar for them');
  await page.evaluate(() => { const s = document.querySelector('bx-shell'), r = s.requestUpdate.bind(s); window.asked = 0; s.requestUpdate = (...a) => { if (/shell-pins/.test(new Error().stack)) window.asked++; return r(...a); }; });
  await take(row(A));
  await over(700);
  check(await seen() === '{pinned}', `a place is held open for it, wherever on the bar the pointer is, over the tabs too (${await seen()})`);
  check(await page.locator('.tabs[data-dragging], .tabs .tabghost').count() === 0, 'the tabs don\'t take it');
  await page.mouse.move(700, 600, { steps: 3 }); await settle(page);
  check(await clean() && await page.locator('.pins').isHidden(), 'away from the bar nothing is left of it');
  await page.mouse.up();
  check((await pins()).length === 0, 'and let go there it is not pinned');
  const place = async (p, x, y) => { await take(row(p)); await over(x, y); const s = await seen(); await page.mouse.up(); await settle(page); return s; };
  await place(A, 700);
  check(names(await pins()) === 'pinned' && await clean(), `let go on the bar it is pinned (${await pins()})`);
  let [px] = await centre(pin(A));
  const s1 = await place(B, px + 60), s2 = await place(C, (await centre(pin(A)))[0]); // (the pins before the place give way to the left: the place is under the pointer)
  check(s1 === 'pinned {offline}' && s2 === 'pinned {reloady} offline' && names(await pins()) === 'pinned reloady offline', `the next beside it, one between them, each where it was shown (${s1}; ${s2}; ${names(await pins())})`);
  await take(row(B)); await over((await centre(pin(A)))[0]);
  check(await seen() === 'offline pinned reloady', `one that is pinned already only moves (${await seen()})`);
  await page.keyboard.press('Escape'); await page.mouse.up();
  check(await clean() && names(await pins()) === 'pinned reloady offline', 'Escape: as it was');
  check(await page.evaluate(() => window.asked) <= 6, `the preview asks for no render of the shell (${await page.evaluate(() => window.asked)}, three pinned)`);
  await take(page.locator('.tabs .tab[data-screen="sf"]'), 20); await over((await centre(pin(C)))[0]);
  check(await clean() && await seen() === 'pinned reloady offline', 'a tab over the pins isn\'t taken by them');
  await page.mouse.move(700, 600); await page.mouse.up(); await settle(page);
  check(JSON.stringify(await stored()) === JSON.stringify([A, C, B].map((path) => ({ path }))), 'the list is the layout\'s side.pins');
  const unpin = async (...l) => { for (const p of l) { await pin(p).click({ button: 'right' }); await menuLine('Unpin from the top bar').click(); await settle(page); } };
  await unpin(A, B, C);
  check((await pins()).length === 0, 'the menu on a pin unpins');

  // ---- 2. a tile's window, up onto the bar ----
  const own = async (p) => { const f = await (await card(p).locator('iframe').first().elementHandle()).contentFrame(); await f.waitForLoadState(); return f; }; // (its page on the screen, whatever a pin's window shows)
  const mark = async (p) => (await own(p)).evaluate(() => { window.kept = 1; });
  const marked = async (p) => (await own(p)).evaluate(() => window.kept === 1);
  for (const [id, mode] of [['sc', 'Canvas'], ['sf', 'Fixed width'], ['sd', 'Document'], ['st', 'Tiled'], ['sl', 'a floating window']]) {
    await goto(id);
    for (const p of [A, B]) await mark(p);
    await settle(page);
    const before = [await box(card(A)), await box(card(B))], scr = JSON.stringify((await layout()).screens);
    await take(card(B).locator('.head'), 40);
    await page.mouse.move(900, 200, { steps: 4 }); await settle(page);
    await over(900);
    const held = await seen(), during = [await box(card(A)), await box(card(B))];
    const drawn = await page.locator('bx-canvas .ghost, bx-canvas .dmark, bx-canvas .tghost, bx-canvas .tchip, bx-canvas .dragging').count();
    if (id === 'st') await shot(page, `tilepins-window-${THEME}`, { fullPage: false });
    await page.mouse.up(); await settle(page);
    const after = [await box(card(A)), await box(card(B))];
    check(held === '{offline}' && before.every((r, i) => near(r, during[i])) && !drawn, `${mode}: over the bar the pin's place shows and the window is back where it was (${held}, ${JSON.stringify(during)}, ${drawn} marks)`);
    check(names(await pins()) === 'offline' && before.every((r, i) => near(r, after[i])) && JSON.stringify((await layout()).screens) === scr, `${mode}: let go it is pinned, and nothing on the screen moved`);
    check(await marked(A) && await marked(B), `${mode}: no page was loaded again`);
    await unpin(B);
  }
  await goto('sc');
  await take(card(B).locator('.head'), 40); await over(900); await page.mouse.move(700, 620, { steps: 5 }); await settle(page);
  check(await clean(), 'taken off the bar again, the bar lets go of it');
  await page.mouse.up(); await settle(page);
  const moved = (await layout()).screens.find((x) => x.id === 'sc').tiles.find((o) => o.path === B);
  check((await pins()).length === 0 && moved.y >= 480, `and it is a drag like any (${JSON.stringify(moved)})`);
  await sh(page, (t, l) => t.setGeom(() => l), two);
  await take(card(B).locator('.head'), 40); await over(900); await page.keyboard.press('Escape'); await settle(page);
  check(await clean(), 'Escape over the bar lets go of it'); await page.mouse.up(); await settle(page);
  check((await pins()).length === 0, 'and pins nothing');

  // ---- 3. the menu; the order ----
  await card(A).locator('.head').click({ button: 'right', position: { x: 60, y: 12 } });
  await menuLine('Pin to the top bar').click(); await settle(page);
  check(names(await pins()) === 'pinned', 'the tile\'s menu pins it');
  await row(C).click({ button: 'right' }); await menuLine('Pin to the top bar').click(); await settle(page);
  await row(D).click({ button: 'right' }); await menuLine('Pin to the top bar').click(); await settle(page);
  check(names(await pins()) === 'pinned reloady welcome', `one that is on no screen too (${names(await pins())})`);
  const grab = async (p) => { const [x, y] = await centre(pin(p)); await page.mouse.move(x, y); await page.mouse.down(); await page.mouse.move(x + 3, y); await page.mouse.move(x + 8, y); };
  const to = (await centre(pin(D)))[0];
  await grab(A); await page.mouse.move(to, 20, { steps: 3 }); await settle(page);
  check(await seen() === 'reloady welcome pinned' && names(await pins()) === 'pinned reloady welcome', `a pin dragged: the others make room before it is let go (${await seen()})`);
  await shot(page, `tilepins-reorder-${THEME}`, { fullPage: false, clip: { x: 800, y: 0, width: 800, height: 60 } });
  await page.mouse.move(to, 300); await settle(page);
  check(await seen() === 'pinned reloady welcome', 'off the bar they stand as they were');
  await page.mouse.move(to, 20); await page.mouse.up(); await settle(page);
  check(names(await pins()) === 'reloady welcome pinned' && await clean() && await wins() === '', `let go, in the order shown, and nothing opened (${names(await pins())})`);

  // ---- 4. the window ----
  const before = JSON.stringify((await layout()).screens);
  await pin(A).click(); await settle(page);
  const pb = await box(pin(A)), wb = await box(win(A)), bar = await box(page.locator('.top'));
  check(near(wb, [Math.min(pb[0], 1600 - 8 - 480), bar[1] + bar[3] + 8, 480, 560]) && await wins() === 'pinned*', `a click opens it under its pin (${wb} under ${pb})`);
  check(await pin(A).getAttribute('aria-pressed') === 'true' && await win(A).locator('bx-frame').evaluate((e) => e.hasAttribute('no-edit')), 'its pin is pressed; its page alone');
  await inPage(A, () => { window.kept = 1; document.body.innerHTML = '<input id="i"><p style="height:3000px">long</p>'; document.querySelector('#i').value = 'typed'; document.scrollingElement.scrollTop = 240; });
  await pin(A).click(); await settle(page);
  check(await win(A).isHidden() && await wins() === '' && await pin(A).getAttribute('aria-pressed') === 'false', 'another click hides it');
  await pin(A).click(); await settle(page);
  const kept = () => inPage(A, () => [window.kept, document.querySelector('#i')?.value, document.scrollingElement.scrollTop].join());
  check(await win(A).isVisible() && await kept() === '1,typed,240', `and brings it back as it was (${await kept()})`);
  check(await card(A).count() === 1 && JSON.stringify((await layout()).screens) === before, 'it is on no screen: the layout\'s screens are as they were');
  await goto('st');
  check(await win(A).isVisible() && await kept() === '1,typed,240', 'another tab shown, it stays');
  await sh(page, (t) => t.openMobile('tm'));
  await waitFor(page, (t) => t.mobileOpen === 'tm' && !!t.mobileEditor(), null, { label: 'the mobile screen editor' });
  const top = async (l) => l.evaluate((e) => { const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2; let h = document.elementFromPoint(x, y); while (h?.shadowRoot) { const n = h.shadowRoot.elementFromPoint(x, y); if (!n || n === h) break; if (h === e || e.contains(h)) return true; h = n; } return e === h || e.contains(h); });
  check(await top(win(A)) && await kept() === '1,typed,240', 'over the mobile screen editor too');
  await shot(page, `tilepins-mobile-editor-${THEME}`, { fullPage: false });
  await goto('sl');
  check(await sh(page, (t) => t.floatOf('apps/offline')?.z) >= 150 && await win(A).evaluate((e) => +e.style.zIndex) > 150, 'over the floats of a tab come to, whatever they were stacked at');
  await win(A).locator('.wc.max').click(); await settle(page);
  check(near(await box(win(A)), await box(page.locator('main'))) && await kept() === '1,typed,240', `it maximizes over the canvas (${await box(win(A))})`);
  await win(A).locator('.shead').dblclick({ position: { x: 200, y: 12 } }); await settle(page);
  check(near(await box(win(A)), wb), 'and two clicks on its title bar put it back');
  // the terminal of a tile on the tab: under it, over it once pressed, under it again when the tab comes back with it open
  await goto('sc');
  await mark(A);
  await card(A).locator('.wc.term').click();
  const pop = page.locator(`bx-canvas .card[data-path="${A}"] .pop`);
  await pop.waitFor(); await settle(page);
  await sh(page, (t, p) => t.frameFor(p).testApi().setPop({ x: 900, y: 120, w: 640, h: 420 }), A); await settle(page);
  const z = async (l) => l.evaluate((e) => +e.style.zIndex);
  check(await z(pop) > await z(win(A)), 'a tile\'s terminal window opened is over it');
  await pin(A).click(); await settle(page);
  check(await wins() === 'pinned*' && await z(win(A)) > await z(pop), 'the pin of a window that is under it brings that to the front');
  await pop.locator('.titlebar').click({ position: { x: 40, y: 12 } }); await settle(page);
  check(await z(pop) > await z(win(A)), 'pressed, the terminal is over it again');
  await win(A).locator('.shead').click({ position: { x: 20, y: 12 } }); await settle(page);
  check(await z(win(A)) > await z(pop), 'and the window over that once it is pressed');
  await fr(page, A, (f) => { f.newTerm(); });
  await waitFor(page, (t, p) => t.frameFor(p).testApi().tabs.length === 1 && !!t.frameFor(p).testApi().tabs[0].id, A, { label: 'a shell in it' });
  await win(A).locator('.shead').click({ position: { x: 20, y: 12 } });
  await goto('st');
  await pop.waitFor(); await settle(page);
  check(await z(win(A)) > await z(pop) && await wins() === 'pinned*', 'a terminal left open comes back with the next tab under the window');
  await fr(page, A, (f) => f.closeTab(0));
  await goto('sc');
  await mark(A);
  await win(A).locator('button[title="close"]').click(); await settle(page);
  check(await win(A).count() === 0 && await pin(A).getAttribute('aria-pressed') === 'false' && await marked(A), 'closed, its frame is gone, and the tile\'s own on the screen isn\'t');
  await sh(page, (t, p) => t.frameFor(p).testApi().closeTerminal(), A);
  await pin(A).click(); await settle(page);
  check(await inPage(A, () => window.kept ?? 0) === 0, 'opened again it is a new page');

  // ---- 5. two at once ----
  await pin(C).click(); await settle(page);
  const [ra, rc] = [await box(win(A)), await box(win(C))];
  check(await wins() === 'pinned reloady*' && (rc[0] + rc[2] <= ra[0] || ra[0] + ra[2] <= rc[0] || Math.abs(ra[0] - rc[0]) > 240), `two at once, neither over the other (${ra}; ${rc})`);
  await shot(page, `tilepins-two-${THEME}`, { fullPage: false });
  await inPage(A, () => { window.kept = 1; });
  const [ax, ay] = [ra[0] + ra[2] / 2, ra[1] + ra[3] / 2];
  await page.mouse.click(ax, ay);
  await waitFor(page, (t) => t.pinWindows.find((w) => w.path === 'apps/pinned').front, null, { label: 'a click into its page brings a window to the front' });
  check(await wins() === 'pinned* reloady' && await z(win(A)) > await z(win(C)) && await inPage(A, () => window.kept) === 1, 'a click into its page brings one to the front, and loads nothing');
  await win(A).locator('.shead').click({ position: { x: 20, y: 12 } });
  const drag = async (p, dx, dy) => { const b = await win(p).locator('.shead').boundingBox(); await page.mouse.move(b.x + 100, b.y + 14); await page.mouse.down(); await page.mouse.move(b.x + 100 + dx, b.y + 14 + dy, { steps: 5 }); await page.mouse.up(); await settle(page); };
  await drag(A, rc[0] - ra[0] + 20, 30);
  check(near(await box(win(A)), [rc[0] + 20, ra[1] + 30, 480, 560]), `moved by its title bar (${await box(win(A))})`);
  await pin(C).click(); await settle(page);
  check(await wins() === 'pinned reloady*', 'the pin of a covered window brings it to the front, not away');
  await pin(C).click(); await settle(page);
  check(await wins() === 'pinned' && await win(C).count() === 1, 'and then hides it');
  const lb = await box(win(A));
  await page.mouse.click(lb[0] + 200, lb[1] + 300, { button: 'right' });
  await menuLine('Unpin from the top bar').waitFor();
  check(await menuLine('Open full page').count() === 1, 'a right click in its page is the tile\'s menu');
  await page.keyboard.press('Escape'); await settle(page);
  // a window its page opens is over it
  await inPage(A, () => { window.xbin.window({ path: '', title: 'helper', x: 500, y: 200, width: 300, height: 200 }); });
  await page.locator('.spawn[data-spawn]').waitFor(); await settle(page);
  check(await z(page.locator('.spawn[data-spawn]')) > await z(win(A)), 'a window its page opens is over it');
  await page.locator('.spawn[data-spawn] .wc.close').click();

  // ---- 6. where it was; its menu ----
  await drag(A, -5000, 5000);
  const low = await box(win(A));
  check(near(low, [8, 1000 - 8 - 560, 480, 560]), `it stays inside the page (${low})`);
  await drag(A, 300, -200);
  const corner = await win(A).locator('.rsz').boundingBox();
  await page.mouse.move(corner.x + 8, corner.y + 8); await page.mouse.down(); await page.mouse.move(corner.x + 128, corner.y - 72, { steps: 4 }); await page.mouse.up(); await settle(page);
  const put = await box(win(A));
  check(near(put, [308, 232, 600, 480]), `resized at its corner (${put})`);
  check(near(Object.values((await stored()).find((p) => p.path === A)).slice(1), put), `kept with the pin (${JSON.stringify((await stored()).find((p) => p.path === A))})`);
  await page.reload(); await loaded(); await waitFor(page, (t) => t.pins.length === 3, null, { label: 'the pins' });
  check(await page.locator('.pinw').count() === 0, 'after a reload none is open');
  await pin(A).click(); await settle(page);
  check(near(await box(win(A)), put), `and it opens where it was put (${await box(win(A))})`);
  await page.setViewportSize({ width: 860, height: 560 }); await settle(page); await settle(page);
  const small = await box(win(A)), sb = await box(page.locator('.top'));
  check(small[0] >= 8 && small[0] + small[2] <= 852 && small[1] >= sb[3] && small[1] + small[3] <= 552, `a smaller browser window: inside it (${small})`);
  await page.setViewportSize({ width: 1600, height: 1000 }); await settle(page); await settle(page);
  check(near(await box(win(A)), put) && near(Object.values((await stored()).find((p) => p.path === A)).slice(1), put), 'and back where it was in the larger one');
  await mark(B); await inPage(A, () => { window.kept = 1; });
  const winMenu = async (p, w) => { await win(p).locator('button[title="window menu"]').click(); await menuLine(w).click(); await settle(page); };
  await winMenu(A, 'Reload');
  await waitFor(page, (t, p) => !!t.pinFrame(p)?.shadowRoot.querySelector('iframe'), A, { label: 'its page again' });
  check(await inPage(A, () => window.kept ?? 0) === 0 && await marked(B) && near(await box(win(A)), put), 'Reload loads its page again, and no other');
  await pin(D).click(); await settle(page);
  await winMenu(D, 'Open on this screen');
  check(await sh(page, (t, p) => t.isOpen(p), D) && await win(D).isHidden(), 'Open on this screen: a tile there, its window away');
  await sh(page, (t, p) => t.closeTile(p), D);
  await winMenu(A, 'Unpin');
  check(names(await pins()) === 'reloady welcome' && await win(A).count() === 0, 'Unpin: the pin and its window are gone');

  // ---- 7. status, decisions, a tile that goes away ----
  await row(A).click({ button: 'right' }); await menuLine('Pin to the top bar').click(); await settle(page);
  await (await own(A)).evaluate(() => window.xbin.status('error', 'No route to it'));
  await page.locator(`.pins [data-pin="${A}"] .pdot`).waitFor();
  check(/Error: No route to it/.test(await pin(A).getAttribute('aria-label')) && /^pinned/.test(await pin(A).getAttribute('title')), `its status is a mark on the pin and words in its name (${await pin(A).getAttribute('title')})`);
  await (await own(A)).evaluate(() => window.xbin.clearStatus());
  await waitFor(page, (t) => !t.query('.pins .pdot'), null, { label: 'cleared' });
  const waits = await sh(page, (t) => Object.entries(t.prompts).filter(([, p]) => p.n).map(([k]) => k)), asks = waits.find((p) => ![A, B, C, D].includes(p));
  await row(asks).click({ button: 'right' }); await menuLine('Pin to the top bar').click(); await settle(page);
  check(await pin(asks).locator('[data-prompts]').count() === 1 && /waiting for your decision/.test(await pin(asks).getAttribute('title')), `a decision waiting on it is marked (${asks})`);
  await unpin(asks);
  await pin(C).click(); await settle(page);
  await api('POST', '/lifecycle', { component: C, state: 'disabled' });
  await waitFor(page, (t, p) => !t.pins.includes(p), C, { label: 'a tile switched off has no pin' });
  check(await win(C).count() === 0 && (await stored()).map((p) => p.path).join() === [C, D, A].join(), `nor a window; its place is kept (${(await stored()).map((p) => p.path)})`);
  await api('POST', '/lifecycle', { component: C, state: 'enabled' });
  await waitFor(page, (t, p) => t.pins[0] === p, C, { label: 'enabled again it is back where it was' });

  // ---- 8. many, in little room ----
  const all = (await api('GET', '/components')).filter((c) => !['root', 'shell'].includes(c.path) && !c.template).map((c) => ({ path: c.path }));
  const l = await layout();
  await api('PUT', '/prefs/layout', { ...l, side: { ...l.side, pins: all } });
  await page.setViewportSize({ width: 1000, height: 700 });
  await page.reload(); await loaded(); await waitFor(page, (t, n) => t.pins.length === n, all.length, { label: 'every tile pinned' });
  const m = await page.evaluate(() => { const r = document.querySelector('bx-shell').shadowRoot, b = (e) => { const q = e.getBoundingClientRect(); return [q.left, q.right].map(Math.round); }, t = r.querySelector('.top'), g = r.querySelector('.pins');
    return { bar: [t.scrollWidth, t.clientWidth], last: b(t.lastElementChild), tabs: b(r.querySelector('.tabs')), pins: b(g), more: g.scrollWidth > g.clientWidth }; });
  check(m.bar[0] <= m.bar[1] && m.last[1] <= 1000 && m.more && m.tabs[1] - m.tabs[0] >= 120 && m.pins[1] - m.pins[0] >= 56, `${all.length} pins at 1000 px scroll among themselves; the bar holds everything (${JSON.stringify(m)})`);
  await page.locator('.pins').hover(); await page.mouse.wheel(0, 2000); await settle(page);
  check(await pin(all.at(-1).path).evaluate((e) => { const r = e.getBoundingClientRect(), g = e.parentElement.getBoundingClientRect(); return r.right <= g.right + 1; }), 'the wheel goes to the last of them');
  await shot(page, `tilepins-1000-${THEME}`, { fullPage: false });

  // ---- 9. a phone ----
  await api('PUT', '/prefs/layout', { ...l, side: { ...l.side, pins: [{ path: C }, { path: A, x: 300, y: 200, w: 600, h: 480 }] } });
  await page.setViewportSize({ width: 390, height: 800 });
  await page.reload(); await loaded(); await waitFor(page, (t) => t.pins.length === 2, null, { label: 'the pins on a phone' });
  await pin(A).click(); await settle(page);
  const tb = await box(page.locator('.top'));
  check(near(await box(win(A)), [0, tb[1] + tb[3], 390, 800 - tb[1] - tb[3]]) && await top(win(A)), `a phone: the page under the top bar (${await box(win(A))})`);
  await shot(page, `tilepins-phone-${THEME}`, { fullPage: false });
  await pin(C).click(); await settle(page);
  check(await wins() === 'reloady*' && await win(A).count() === 1, 'one at a time: the other is hidden, not closed');
  await pin(C).click(); await settle(page);
  check(await wins() === '', 'and the screen is back');
  await pin(A).evaluate((e) => e.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, composed: true, pointerType: 'touch', button: 0, clientX: 200, clientY: 20 })));
  await menuLine('Unpin from the top bar').click(); await settle(page);
  check(names(await pins()) === 'reloady', 'held, a pin has its tile\'s menu, which unpins it');
  await card(B).locator('button[aria-label="tile menu"]').click(); await menuLine('Pin to the top bar').click(); await settle(page);
  check(names(await pins()) === 'reloady offline', 'and a tile\'s menu pins');

  await sh(page, (t) => t.flushSave());
  await api('PUT', '/prefs/layout', was);
  await closeCtx(ctx, page);
  done();
}
module.exports = { tilePins };

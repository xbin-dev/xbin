// hack/ui-harness/passes/sidebar.js — the shell's sidebar and what it opens (D405–D407):
//
//   1. the sections: Tiles, Screens, Mobile screens, System, in that order;
//      each folds, keeps its fold, and its header stays in view
//   2. A–Z: every tile once, in order, filed ones too; the tree has them all
//   3. a tile dragged into a folder with the mouse; a screen too: the one
//      folder shows in both sections, each with its own rows
//   4. closing a tab keeps its screen in the sidebar, a click brings it back
//      as it was; Delete… takes it away; an untouched new one goes with its tab
//   5. mobile screens are tabs: two open, one in front, none closes the web
//      tabs; back and forward; a reload keeps them; × leaves the screen
//   6. the keyboard: arrows, fold, Enter; the filter over every section
//   7. a section's height, dragged and kept
//   8. the editor: the selected card's controls, the tile's window beside
//      the phone — a real shell in it — the card reloading as its file is
//      saved, and the tile's own window left as it was
const path = require('path');
const { URL, fs, login, closeCtx, settle, sh, waitFor, openShell, shot, checker, sleep } = require('../lib');

const S = 'bx-side';
const sec = (k) => `${S} .sec[data-sec="${k}"]`;
const row = (p) => `${S} .item[data-path="${p}"]`;

async function sidebar(browser) {
  const { check, done } = checker('sidebar');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const api = async (m, p, d) => { const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, data: d }); return r.json().catch(() => ({})); };
  const was = await api('GET', '/prefs/layout');
  const TILE = 'apps/sbcard', WS = process.env.WS || '';
  await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: TILE, title: 'Sidebar card' } });
  const native = (w) => `import { html, render, widget } from '/vendor/xb-native.js';
render(html\`<screen title="S"><section><row title="S" detail="${w}"/></section></screen>\`);
widget(html\`<text style="title">${w}</text>\`);\n`;
  fs.writeFileSync(path.join(WS, TILE, 'native.js'), native('first words'));
  for (let i = 0; i < 100 && !(await api('GET', '/components')).find((c) => c.path === TILE)?.native; i++) await sleep(100);
  const comps = (await api('GET', '/components')).filter((c) => !c.template && c.path !== 'root' && !/^(offloaded|disabled|hidden)/.test(c.state ?? ''));
  const T = (id, name, tiles, x = {}) => ({ id, name, tiles: tiles.map((p, i) => ({ path: p, x: i * 480, y: 0, w: 480, h: 360 })), ...x });
  await api('PUT', '/prefs/layout', { screens: [T('sba', 'Alpha', ['apps/pinned', 'apps/crawler']), T('sbb', 'Beta', ['apps/focusy']),
    { id: 'sbm', name: 'Pocket', mode: 'mobile', parked: true, tiles: [{ path: TILE, mobile: { i: 0, span: 2, rows: 3 } }, { path: 'apps/pinned', mobile: { i: 1, span: 2, rows: 3 } }] },
    { id: 'sbn', name: 'Second', mode: 'mobile', parked: true, tiles: [] }], active: 'sba', side: { width: 240, folders: [{ id: 'fd', name: 'Desk', open: true, items: [] }] } });
  await openShell(page);
  const reload = async () => { await sh(page, (t) => t.flushSave()); await page.reload(); await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'the shell is back' }); await settle(page); };
  const layout = async () => { await sh(page, (t) => t.flushSave()); return api('GET', '/prefs/layout'); };
  const names = (k) => page.locator(`${sec(k)} .item .nm`).allTextContents();
  const tab = (id) => page.locator(`.tabs .tab[data-screen="${id}"], .tabs .tab[data-mobile="${id}"]`);

  // ---- 1. the sections ----
  check((await page.locator(`${S} .sec`).evaluateAll((l) => l.map((e) => e.dataset.sec))).join() === 'tiles,screens,mobile,sys', 'Tiles, Screens, Mobile screens, System, in that order');
  check(await page.locator(`${sec('sys')} .sysfoot`).count() === 0 && /cpu [\s\S]*mem /.test(await page.locator(`${sec('sys')} .sum`).innerText()), 'System is one line until it is unfolded');
  await page.locator(`${sec('sys')} .sect`).click();
  check(/Vault/.test(await page.locator(`${sec('sys')} .sysfoot`).innerText()), 'unfolded, it has the machine and the vault');
  await page.locator(`${sec('sys')} .sect`).click();
  await page.locator(`${sec('screens')} .sect`).click();
  await reload();
  check(await page.locator(`${sec('screens')} .item`).count() === 0 && await page.locator(`${sec('mobile')} .item`).count() >= 2, 'a folded section stays folded over a reload, the others open');
  await page.locator(`${sec('screens')} .sect`).click();
  const inView = await page.locator(`${S} .sech`).evaluateAll((l) => l.map((e) => { const r = e.getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight && r.height > 20; }));
  check(inView.length === 4 && inView.every(Boolean), 'every section\'s header is in view');
  check(!(await page.locator(`${sec('mobile')} .st`).evaluate((e) => e.scrollWidth > e.clientWidth)), 'the longest header is whole at the default width');

  // ---- 2. A–Z ----
  const tree = new Set(await page.locator(`${sec('tiles')} .item`).evaluateAll((l) => l.map((e) => e.dataset.path)));
  const closed = await page.locator(`${sec('tiles')} .group[aria-expanded="false"]`).count();
  check(closed === 0 && comps.every((c) => tree.has(c.path)), `the tree has every tile (${comps.filter((c) => !tree.has(c.path)).map((c) => c.path).join() || tree.size})`);
  await page.locator(`${sec('tiles')} .az`).click();
  const flat = await page.locator(`${sec('tiles')} .item`).evaluateAll((l) => l.map((e) => e.dataset.path)), words = await names('tiles');
  check(flat.length === tree.size && new Set(flat).size === flat.length && await page.locator(`${sec('tiles')} .group`).count() === 0, `A–Z: every tile once, no groups (${flat.length})`);
  check(words.every((w, i) => !i || words[i - 1].localeCompare(w, undefined, { sensitivity: 'base', numeric: true }) <= 0), 'in alphabetical order');
  check((await layout()).side.sec.tiles.az === true, 'the choice is kept with the layout');
  await page.locator(`${sec('tiles')} .az`).click();

  // ---- 3. filing by drag ----
  const desk = (k) => `${sec(k)} .group.folder[data-folder="fd"]`;
  check(await page.locator(desk('tiles')).count() === 1 && await page.locator(desk('screens')).count() === 0, 'an empty folder shows where it was made: Tiles');
  await page.locator(row('apps/pinned')).first().dragTo(page.locator(desk('tiles')));
  await page.locator(`.tabs .tab[data-screen="sbb"]`).dragTo(page.locator(desk('tiles')));
  await settle(page);
  let l = await layout();
  check(l.side.folders[0].items.join() === 'apps/pinned,#screen:sbb', `a tile's row and a screen's tab dragged into the folder (${l.side.folders[0].items})`);
  check(await page.locator(desk('screens')).count() === 1 && await page.locator(row('apps/pinned')).count() === 1, 'the folder is in both sections now, the tile listed once');
  await page.locator(`${sec('mobile')} .item[data-mobile="sbn"]`).dragTo(page.locator(desk('screens')));
  await settle(page);
  check((await layout()).side.folders[0].items.at(-1) === '#mobile:sbn' && await page.locator(desk('mobile')).count() === 1, 'a mobile screen files too');

  // ---- 4. closing, reopening, deleting a screen ----
  await tab('sbb').locator('.x').click();
  await settle(page);
  l = await layout();
  check(await tab('sbb').count() === 0 && l.screens.find((s) => s.id === 'sbb')?.tiles.length === 1, 'closing the tab asks nothing and keeps the screen');
  const beta = page.locator(`${sec('screens')} .item[data-screen="sbb"]`);
  check(await beta.count() === 1 && !(await beta.evaluate((e) => e.classList.contains('open'))), 'it is in Screens, not marked open');
  await beta.click();
  check(await sh(page, (t) => t.activeScreen) === 'sbb' && await tab('sbb').count() === 1, 'a click opens it as a tab again');
  await page.locator(`${sec('screens')} .new`).click();
  const fresh = await sh(page, (t) => t.activeScreen);
  await tab(fresh).locator('.x').click();
  await settle(page);
  check(!(await layout()).screens.some((s) => s.id === fresh), 'a new screen nobody touched goes with its tab');
  page.once('dialog', (d) => d.accept());
  await beta.click({ button: 'right' });
  await page.locator('bx-menu .it', { hasText: 'Delete…' }).click();
  await settle(page);
  l = await layout();
  check(!l.screens.some((s) => s.id === 'sbb') && !l.side.folders[0].items.includes('#screen:sbb'), 'Delete… takes it away, out of its folder too');

  // ---- 5. mobile screens as tabs ----
  const m = (id) => page.locator(`${sec('mobile')} .item[data-mobile="${id}"]`);
  await m('sbm').click();
  await waitFor(page, (t) => t.mobileOpen === 'sbm' && !!t.mobileEditor(), null, { label: 'the mobile screen opens' });
  await m('sbn').click();
  await waitFor(page, (t) => t.mobileOpen === 'sbn', null, { label: 'the second opens' });
  check(await tab('sbm').count() === 1 && await tab('sbn').getAttribute('aria-selected') === 'true' && await tab('sba').getAttribute('aria-selected') === 'false', 'both are tabs, the second selected, no web tab');
  await page.goBack();
  await waitFor(page, (t) => t.mobileOpen === 'sbm', null, { label: 'back: the first' });
  await page.goBack();
  await waitFor(page, (t) => !t.mobileOpen, null, { label: 'back again: the web screen' });
  check(await tab('sba').getAttribute('aria-selected') === 'true' && await tab('sbm').count() === 1, 'back walks the tabs, which stay');
  await page.goForward();
  await waitFor(page, (t) => t.mobileOpen === 'sbm', null, { label: 'forward' });
  check((await layout()).active === 'sba', 'the layout\'s active screen is the web one throughout');
  await reload();
  await waitFor(page, (t) => t.mobileOpen === 'sbm', null, { label: 'a reload shows it again' });
  check(await tab('sbm').count() === 1 && await tab('sbn').count() === 1, 'a reload keeps the tabs');
  await tab('sbn').dragTo(tab('sba'));
  await settle(page);
  check((await page.locator('.tabs .tab').evaluateAll((x) => x.map((e) => e.dataset.mobile || e.dataset.screen).filter(Boolean)))[0] === 'sbn', 'tabs of both kinds share one order');
  await tab('sbn').locator('.x').click();
  await settle(page);
  check(await tab('sbn').count() === 0 && await m('sbn').count() === 1 && await sh(page, (t) => t.mobileOpen) === 'sbm', '× closes the tab alone');
  await tab('sba').click();
  check(!(await sh(page, (t) => t.mobileOpen)), 'a web tab brings the canvas back');

  // ---- 6. the keyboard, the filter ----
  await page.locator(`${sec('tiles')} .group.folder`).first().focus();
  await page.keyboard.press('ArrowRight'); // unfolded: goes in
  check(await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-side').shadowRoot.activeElement?.dataset.path) === 'apps/pinned', 'right goes into an unfolded folder');
  await page.keyboard.press('ArrowLeft'); await page.keyboard.press('ArrowLeft');
  check(await page.locator(desk('tiles')).getAttribute('aria-expanded') === 'false', 'left goes out, then folds');
  await page.keyboard.press('ArrowRight');
  await page.locator(`${sec('screens')} .item[data-screen="sba"]`).focus();
  await page.keyboard.press('Shift+F10');
  check(await page.locator('bx-menu[open] .it', { hasText: 'Rename…' }).count() === 1, 'Shift+F10 opens the row\'s menu');
  await page.keyboard.press('Escape');
  await page.locator(`${S} .side-q`).fill('pocket');
  check((await names('mobile')).join() === 'Pocket' && await page.locator(sec('tiles')).count() === 0, 'the filter narrows every section, and leaves out those with nothing');
  await page.locator(`${S} .side-q`).fill('zzzz');
  check(await page.locator(`${S} .empty`, { hasText: 'No matches' }).count() === 1, 'and says when nothing matches');
  await page.locator(`${S} .side-q`).press('Escape');
  await shot(page, 'sidebar', { fullPage: false });

  // ---- 7. a section's height ----
  const h0 = (await page.locator(sec('mobile')).boundingBox()).height, g = await page.locator(`${sec('mobile')} .grab`).boundingBox();
  await page.mouse.move(g.x + 60, g.y + 3); await page.mouse.down(); await page.mouse.move(g.x + 60, g.y - 57, { steps: 4 }); await page.mouse.up();
  await settle(page);
  const h1 = (await page.locator(sec('mobile')).boundingBox()).height;
  await reload();
  const h2 = (await page.locator(sec('mobile')).boundingBox()).height;
  check(Math.abs(h1 - h0 - 60) <= 3 && Math.abs(h2 - h1) <= 2, `its edge dragged: ${h0} to ${h1}, kept over a reload (${h2})`);

  // a click before the layout is in: nothing is written over it (the save is 400 ms after the click)
  await sh(page, (t) => t.flushSave());
  const kept = await api('GET', '/prefs/layout');
  let puts = 0;
  await page.route('**/api/xbin/prefs/layout', async (r) => { if (r.request().method() === 'GET') await sleep(1500); else puts++; return r.continue().catch(() => {}); });
  await page.reload({ waitUntil: 'commit' });
  await page.locator(`${sec('tiles')} .sect`).click();
  await sleep(700);
  const early = puts;
  await waitFor(page, (t) => t.screens.length > 0, null, { timeout: 15000, label: 'the late layout is in' });
  await page.unroute('**/api/xbin/prefs/layout');
  const after = await api('GET', '/prefs/layout');
  check(early === 0 && after.screens.length === kept.screens.length, `a click before a slow layout arrives saves nothing over it (${early} writes, ${after.screens.length} of ${kept.screens.length} screens)`);

  // ---- 8. the editor's tile controls and docked window ----
  const pref = `/prefs/${encodeURIComponent(`term:${TILE.replaceAll('/', ':')}`)}`;
  await m('sbm').click();
  const ED = 'bx-mobile-screen', card = `${ED} .card[data-path="${TILE}"]`;
  await waitFor(page, (t, p) => t.mobileEditor()?.cards.find((c) => c.path === p)?.state === 'widget', TILE, { timeout: 20000, label: 'the live card' });
  check(await page.locator(`${ED} .ctools`).count() === 0, 'no controls until a card is selected');
  await page.locator(`${card} .tb`).click({ position: { x: 40, y: 12 } });
  check(await page.locator(`${card} .ctools button`).count() === 4 && await page.locator(`${ED} [data-tile-controls]`).count() === 1, 'the selected card has its tile\'s controls, the inspector has them in words');
  await page.locator(`${card} .ctools button[aria-label="Tile menu"]`).click();
  check(await page.locator('bx-menu[open] .cell', { hasText: 'Terminal' }).count() === 1, 'the tile\'s own menu opens from there');
  await page.locator('bx-menu[open] .cell', { hasText: 'Terminal' }).click();
  const win = (fn, arg) => sh(page, (t, a) => new Function('w', 'arg', `return (${a.f})(w, arg)`)(t.mobileEditor().window(), a.arg), { f: fn.toString(), arg: arg ?? null });
  await waitFor(page, (t) => !!t.mobileEditor()?.window()?.terminalOpen, null, { label: 'its Terminal docks the tile\'s window' });
  const dock = await page.locator(`${ED} .dock`).boundingBox(), main = await page.locator('main').boundingBox(), dev = await page.locator(`${ED} .device`).boundingBox();
  check(dock.x + dock.width <= main.x + main.width + 1 && dock.width >= 380 && dev.x + dev.width <= dock.x && dev.width > 190, 'it stands beside the phone, neither over the other');
  check(await page.locator(`${ED} .dock iframe`).count() === 0, 'and loads no second copy of the tile');
  await win((w) => w.newTerm());
  await waitFor(page, (t) => { const w = t.mobileEditor()?.window(); return w?.tabs.some((x) => x.id && x.kind === 'shell' && !x.ended); }, null, { timeout: 30000, label: 'a shell runs in it' });
  await shot(page, 'sidebar-mobile-dock', { fullPage: false });
  fs.writeFileSync(path.join(WS, TILE, 'native.js'), native('second words'));
  let live = false;
  for (let i = 0; i < 100 && !live; i++) { live = await page.frameLocator(`${card} iframe`).getByText('second words').count().catch(() => 0) > 0; if (!live) await sleep(150); }
  check(live, 'a save of the tile\'s code shows on its card, the window still open');
  // two reloads within a second, whose frame tokens may be one and the same: another URL each time
  const src = () => page.locator(`${card} iframe`).getAttribute('src').then((u) => u.replace(/frame=[^&]*/, ''));
  const seen = [await src()];
  for (let i = 0; i < 2; i++) {
    await page.locator(`${card} .ctools button[aria-label="Reload the card"]`).click();
    for (let k = 0; k < 40 && (await src()) === seen.at(-1); k++) await sleep(50);
    seen.push(await src());
  }
  check(new Set(seen).size === 3, `each reload of a card is a load of its own (${seen.join(' ')})`);
  await page.locator(`${ED} .card[data-path="apps/pinned"] .tb`).click({ position: { x: 40, y: 12 } });
  check(await sh(page, (t) => t.mobileEditor().docked) === TILE, 'another card selected leaves the window on its tile');
  await page.locator(`${ED} .dock .winx`).click();
  await waitFor(page, (t) => !t.mobileEditor().docked, null, { label: '✕ closes it' });
  await sleep(600); // the window pref's save (400 ms)
  const w = await api('GET', pref);
  check(!!w && Object.keys(w).length > 1 && !w.open, `the tile's own window wasn't left open by it (${JSON.stringify(w?.open)})`);

  for (const t of (await api('GET', `/term/sessions?cwd=${encodeURIComponent(TILE)}`)).sessions ?? []) await ctx.request.delete(`${URL}/api/xbin/term/sessions/${t.id}`);
  await api('PUT', '/prefs/layout', was);
  await closeCtx(ctx, page);
  done();
}
module.exports = { sidebar };

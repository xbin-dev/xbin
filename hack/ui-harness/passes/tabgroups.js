// hack/ui-harness/passes/tabgroups.js — tab groups in the shell's strip and sidebar (D434):
//
//   1. dragging a tab: over another's middle three quarters that one lights
//      up; over an edge the tabs move apart to the new order, before anything
//      is dropped, with no render of the shell; let go outside, nothing moved
//   2. dropped onto: a name is asked for (Cancel: nothing happened; empty: a
//      free one), then the group's tab with its own glyph, its tabs unfolded
//      beside it, on one line; kept over a reload
//   3. folding, with the shown screen named; into it, within it, out of it;
//      a group moved whole; one dragged onto another tab only goes beside it
//   4. its menu: a screen of it, rename, an icon, ungroup, close and back
//   5. the sidebar: dragged there it is a bracket around its screens, listed
//      nowhere else; into a folder; a screen dropped in and dragged out; its
//      button opens what is closed; a closed screen dragged to the strip
//   6. org and mobile screens in a group; the last web tab can't be closed
//      with its group; an older shell's save keeps the groups
//   7. pinned tabs (D436): the icon alone, first; no ×; dragging keeps to its
//      side; a pinned group; over a reload; unpinned
const { URL, login, closeCtx, settle, sh, waitFor, openShell, shot, checker, sleep } = require('../lib');

const S = 'bx-side';
async function tabGroups(browser) {
  const { check, done } = checker('tabgroups');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const api = async (m, p, d) => { const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, data: d }); return r.json().catch(() => ({})); };
  const was = await api('GET', '/prefs/layout');
  const T = (id, name, tiles = [], x = {}) => ({ id, name, tiles: tiles.map((p, i) => ({ path: p, x: i * 480, y: 0, w: 480, h: 360 })), ...x });
  const put = (x = {}) => api('PUT', '/prefs/layout', { screens: [T('ta', 'Home', ['apps/pinned']), T('tb', 'Release'), T('tc', 'Bugs'), T('td', 'Metrics'), T('te', 'Inbox'),
    { id: 'tm', name: 'Pocket', mode: 'mobile', parked: true, tiles: [{ path: 'apps/pinned', mobile: { i: 0, span: 2, rows: 3 } }] }],
  active: 'ta', tabOrder: ['ta', 'tb', 'tc', 'td', 'te'], hiddenOrg: Object.fromEntries(org.map((o) => [o.id, true])), side: { width: 260, tab: 'screens', folders: [{ id: 'fd', name: 'Desk', open: true, for: 'screens', items: [] }] }, ...x });
  const org = (await api('GET', '/screens')).org ?? [];
  await put();
  await openShell(page);
  const reload = async () => { await sh(page, (t) => t.flushSave()); await page.reload(); await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'the shell is back' }); await settle(page); };
  const layout = async () => { await sh(page, (t) => t.flushSave()); return api('GET', '/prefs/layout'); };
  const groups = async () => (await layout()).side.tabGroups ?? [];
  const tab = (id) => page.locator(`.tabs .tab[data-tab="${id}"]`), head = (name) => page.locator('.tabs .tab.group', { hasText: name });
  // the strip as read: tabs by name, a group's own as [name]
  const strip = () => page.locator('.tabs .tab:not(.add)').evaluateAll((l) => l.map((e) => (e.dataset.group ? `[${e.querySelector('.gn').textContent}]` : e.querySelector('.emo') ? e.querySelector('span:not(.emo)').textContent : e.querySelector('span').textContent)).join(' '));
  // …and as seen, by where each stands now: a preview's order
  const seen = async () => {
    await page.evaluate(() => Promise.all(document.querySelector('bx-shell').shadowRoot.querySelector('.tabs').getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
    return page.locator('.tabs .tab:not(.add), .tabs .tabghost').evaluateAll((l) => l.map((e) => ({ n: e.dataset.group ? `[${e.querySelector('.gn').textContent}]` : e.querySelector('span')?.textContent ?? `{${e.textContent}}`, x: e.getBoundingClientRect().left })).sort((a, b) => a.x - b.x).map((e) => e.n).join(' '));
  };
  page.setDefaultTimeout(6000); // (nothing here waits for more than a render)
  const boxOf = (l) => l.boundingBox();
  // take(from, fx): the mouse down on it and moved enough for a drag to begin; over(to, fx): moved to that share of its width
  const take = async (l) => { const b = await boxOf(l); await page.mouse.move(b.x + Math.min(30, b.width / 2), b.y + b.height / 2); await page.mouse.down(); await page.mouse.move(b.x + Math.min(30, b.width / 2) + 6, b.y + b.height / 2, { steps: 3 }); };
  const rest = (l) => l.evaluate((e) => { const s = e.closest('.tabs'), r = s.getBoundingClientRect(); return { x: r.left + e.offsetLeft - s.scrollLeft, y: r.top, width: e.offsetWidth, height: r.height }; }); // where it stands, whatever the preview did to it
  // (the move that comes onto another element is its dragenter, and only the next one a dragover: twice to the same place;
  // the preview may have brought another tab there by then, and a drop right after that has to be taken: the strip accepts on dragenter)
  const over = async (l, f) => {
    const b = await rest(l), x = Math.round(b.x + b.width * f), y = Math.round(b.y + b.height / 2);
    await page.mouse.move(x, y); await page.mouse.move(x, y);
    await settle(page);
  };
  const onto = (l) => l.evaluate((e) => e.hasAttribute('data-onto'));
  const name = page.locator('bx-dialog[data-dialog="tab-group"] input[name="name"]');
  const settled = async () => { await settle(page); check(await page.locator('.tabs[data-dragging], .tabs [data-onto], .tabs [data-dragged], .tabs .tabghost').count() === 0 && await page.locator('.tabs .tab').evaluateAll((l) => l.every((e) => !e.style.translate)), 'nothing of the drag is left on the strip'); };

  // ---- 1. the drag, before a drop ----
  check(await strip() === 'Home Release Bugs Metrics Inbox', `the tabs in order (${await strip()})`);
  await page.evaluate(() => { const s = document.querySelector('bx-shell'), r = s.requestUpdate.bind(s); window.__asked = 0; s.requestUpdate = (...a) => { if (/tab-drag/.test(new Error().stack)) window.__asked++; return r(...a); }; });
  await take(tab('ta'));
  const zones = [];
  for (const f of [0.03, 0.1, 0.16, 0.5, 0.84, 0.9, 0.97]) { await over(tab('tc'), f); zones.push(`${f} ${await onto(tab('tc')) ? 'onto' : await seen()}`); }
  check(zones.join('; ') === ['0.03 Release Home Bugs Metrics Inbox', '0.1 Release Home Bugs Metrics Inbox', '0.16 onto', '0.5 onto', '0.84 onto', '0.9 Release Bugs Home Metrics Inbox', '0.97 Release Bugs Home Metrics Inbox'].join('; '),
    `the middle three quarters group, the edges show the order a drop makes (${zones.join('; ')})`);
  check(await page.evaluate(() => window.__asked) === 0, 'the preview asks for no render of the shell');
  await shot(page, 'tabgroups-reorder', { fullPage: false });
  await over(tab('tc'), 0.5);
  await shot(page, 'tabgroups-onto', { fullPage: false });
  await page.mouse.move(800, 600, { steps: 4 });
  await settle(page);
  check(await seen() === 'Home Release Bugs Metrics Inbox', 'away from the strip the tabs stand as they were');
  await page.mouse.up();
  await settled();
  check((await layout()).tabOrder.slice(0, 5).join() === 'ta,tb,tc,td,te', 'let go there, nothing moved');
  await take(tab('ta')); await over(tab('tc'), 0.95);
  const shown = await seen();
  await page.mouse.up();
  await settled();
  check(await strip() === shown && shown === 'Release Bugs Home Metrics Inbox', `a drop makes the order shown (${await strip()})`);

  // ---- 2. onto a tab: a name, then the group ----
  const put1 = async () => { await take(tab('td')); await over(tab('tc'), 0.5); await page.mouse.up(); await name.waitFor(); };
  await put1();
  await page.keyboard.press('Escape');
  await settled();
  check((await groups()).length === 0 && await strip() === shown, 'the name asked for and dismissed: no group, no move');
  await put1();
  check(await name.evaluate((e) => e === e.getRootNode().activeElement && e.placeholder === 'Group 1'), 'the name has the keys at once');
  await shot(page, 'tabgroups-name', { fullPage: false });
  await page.keyboard.type('Operations');
  await page.keyboard.press('Enter');
  await settle(page);
  check(await strip() === 'Release [Operations] Bugs Metrics Home Inbox', `the group stands where the tab dropped on was, unfolded (${await strip()})`);
  const glyphs = await head('Operations').evaluate((e) => ({ icon: e.querySelector('bx-icon').getAttribute('name'), drawn: !!e.querySelector('bx-icon').shadowRoot?.querySelector('path') || !!e.querySelector('bx-icon svg path') }));
  check(glyphs.icon === 'tabs' && glyphs.drawn, `with a glyph of its own (${JSON.stringify(glyphs)})`);
  const line = (l) => l.evaluate((e) => getComputedStyle(e).boxShadow);
  check(await line(head('Operations')) === await line(tab('tc')) && await line(tab('tc')) === await line(tab('td')) && await line(tab('ta')) !== await line(tab('td')) && await line(tab('te')) === 'none', 'one line under the group\'s tab and its tabs, none under the others');
  await reload();
  check(await strip() === 'Release [Operations] Bugs Metrics Home Inbox', 'kept over a reload');
  await shot(page, 'tabgroups-open', { fullPage: false });

  // ---- 3. folding, and moving in, within and out ----
  await head('Operations').click();
  await settle(page);
  check(await strip() === 'Release [Operations] Home Inbox' && await sh(page, (t) => t.activeScreen) === 'ta', 'folded: one tab, the screen shown stays');
  await head('Operations').click();
  await settle(page);
  check(await sh(page, (t) => t.activeScreen) === 'tc' && await tab('tc').getAttribute('aria-selected') === 'true', 'unfolded, it shows a screen of its own');
  await tab('td').click();
  await head('Operations').click();
  await settle(page);
  check(await head('Operations').evaluate((e) => e.classList.contains('on') && e.querySelector('.gs').textContent) === 'Metrics', 'folded over the screen shown, its tab says which');
  await shot(page, 'tabgroups-folded', { fullPage: false });
  await tab('ta').click();
  await head('Operations').click();
  check(await sh(page, (t) => t.activeScreen) === 'td', 'and comes back to the one it showed last');
  await take(tab('te')); await over(tab('tc'), 0.5);
  check(await onto(tab('tc')), 'a tab over one of a group\'s: into it');
  await page.mouse.up(); await settled();
  check(await strip() === 'Release [Operations] Bugs Inbox Metrics Home', `dropped on it, it comes after it, no name asked (${await strip()})`);
  await take(tab('te')); await over(tab('tc'), 0.4);
  check(!(await onto(tab('tc'))) && await seen() === 'Release [Operations] Inbox Bugs Metrics Home', 'among its own there is only an order to change');
  await page.mouse.up(); await settled();
  await take(tab('te')); await over(tab('ta'), 0.05);
  check(await tab('te').getAttribute('data-into') === 'out' && await line(tab('te')) === 'none', 'past its last one a tab loses the group\'s line before it is dropped');
  await page.mouse.up(); await settled();
  check(await strip() === 'Release [Operations] Bugs Metrics Inbox Home' && (await groups())[0].tabs.join() === 'tc,td', `and is out of it (${await strip()})`);
  await take(head('Operations')); await over(tab('ta'), 0.7);
  check(!(await onto(tab('ta'))) && await seen() === 'Release Inbox Home [Operations] Bugs Metrics', 'a group moves whole, and goes beside a tab, never into it');
  await page.mouse.up(); await settled();
  check(await strip() === 'Release Inbox Home [Operations] Bugs Metrics', `as shown (${await strip()})`);
  await take(tab('td')); await over(head('Operations'), 0.05); await page.mouse.up(); await settled();
  await take(tab('tc')); await over(tab('tb'), 0.05); await page.mouse.up(); await settled();
  check(await strip() === 'Bugs Release Inbox Home Metrics' && (await groups()).length === 0, `its last tab dragged out, the group is gone (${await strip()})`);

  // ---- 4. the menus ----
  const menu = async (l, ...words) => { await l.click({ button: 'right' }); for (const w of words) await page.locator('bx-menu .it:visible', { hasText: w }).last().click(); await settle(page); };
  await menu(tab('tb'), 'Tab group', 'New group…');
  await page.keyboard.press('Enter');
  await settle(page);
  check(await strip() === 'Bugs [Group 1] Release Inbox Home Metrics', `from the menu, without a name: the first free one (${await strip()})`);
  await menu(tab('te'), 'Tab group', 'Group 1');
  check(await strip() === 'Bugs [Group 1] Release Inbox Home Metrics' && (await groups())[0].tabs.join() === 'tb,te', 'a tab\'s menu puts it into a group');
  await head('Group 1').dblclick();
  await name.fill('Ship'); await page.keyboard.press('Enter'); await settle(page);
  check((await groups())[0].name === 'Ship' && (await groups())[0].open === false, 'a double click renames it');
  await menu(head('Ship'), 'Inbox');
  check(await sh(page, (t) => t.activeScreen) === 'te', 'its menu goes to a screen of it');
  const emoji = async (words) => { await page.waitForSelector('bx-emoji-picker .c'); await page.keyboard.type(words); await page.waitForFunction(() => document.querySelector('bx-emoji-picker')?.testApi().active); await page.keyboard.press('Enter'); await settle(page); };
  await menu(head('Ship'), 'Icon…');
  const by = await page.locator('bx-emoji-picker .pop').boundingBox(), hb = await boxOf(head('Ship'));
  check(by.y < 80 && by.x >= hb.x - 1 && by.x < hb.x + hb.width + 340, `the picker opens where the menu was (${JSON.stringify(by)})`);
  await emoji('rocket');
  // drawn in the chrome's own font, in the text's colour: not one coloured pixel; a joined one is one drawing, its U+FE0F left out
  const drawn = async (l) => { await page.evaluate(() => document.fonts.ready); await page.mouse.move(800, 600); return page.evaluate(async (b) => { const i = await createImageBitmap(await (await fetch(`data:image/png;base64,${b}`)).blob()), c = new OffscreenCanvas(i.width, i.height).getContext('2d'); c.drawImage(i, 0, 0); const d = c.getImageData(0, 0, i.width, i.height).data; let most = 0, lo = 255, hi = 0; for (let k = 0; k < d.length; k += 4) { const m = Math.max(d[k], d[k + 1], d[k + 2]), n = Math.min(d[k], d[k + 1], d[k + 2]); most = Math.max(most, m - n); lo = Math.min(lo, m); hi = Math.max(hi, m); } return { colour: most, ink: hi - lo, font: [...document.fonts].find((f) => /OpenMoji/.test(f.family))?.status }; }, (await l.screenshot()).toString('base64')); };
  const ink = await drawn(head('Ship').locator('.emo'));
  check(ink.font === 'loaded' && ink.colour < 40 && ink.ink > 60, `an icon is drawn in the text's colour (${JSON.stringify(ink)})`);
  check(await head('Ship').locator('.emo').textContent() === '🚀' && await head('Ship').locator('bx-icon[name="tabs"]').count() === 1 && (await groups())[0].icon === '🚀', 'a group\'s icon stands beside its glyph');
  await head('Ship').click();
  await menu(tab('tb'), 'Icon…'); await emoji('package');
  check(await tab('tb').locator('.emo').textContent() === '📦', 'a tab\'s too');
  await menu(tab('tb'), 'Icon…'); await emoji('heart on fire');
  const joined = await tab('tb').locator('.emo').evaluate((e) => { const r = document.createRange(); r.selectNodeContents(e); return { text: [...e.textContent].map((c) => c.codePointAt(0).toString(16)).join(' '), w: r.getBoundingClientRect().width }; }), fire = await drawn(tab('tb').locator('.emo'));
  check(joined.text === '2764 200d 1f525' && joined.w < 24 && fire.colour < 60 && (await layout()).screens.find((x) => x.id === 'tb').icon === '❤️\u200d🔥', `a joined emoji is one drawing in it, and kept as it was picked (${JSON.stringify({ ...joined, ...fire })})`);
  await menu(tab('tb'), 'Icon…'); await page.locator('bx-emoji-picker .rm').click(); await settle(page);
  check(await tab('tb').locator('.emo').count() === 0, 'and Remove takes it away');
  await menu(head('Ship'), 'Ungroup');
  check(await strip() === 'Bugs Release Inbox Home Metrics' && (await groups()).length === 0, 'Ungroup: its tabs stand where they were');
  await take(tab('te')); await over(tab('tb'), 0.5); await page.mouse.up(); await name.fill('Ship'); await page.keyboard.press('Enter'); await settle(page);

  // ---- 5. the sidebar ----
  const row = (n) => page.locator(`${S} .tabgroup`, { hasText: n }), under = (n) => row(n).locator('xpath=..').locator('.item .nm').allTextContents(), listed = (id) => page.locator(`${S} .item[data-screen="${id}"]`).count();
  await page.locator(`${S} .view[data-view="tiles"]`).click();
  await take(head('Ship'));
  const list = await boxOf(page.locator(`${S} .sec.fill .secb`));
  await page.mouse.move(list.x + 60, list.y + list.height - 30, { steps: 5 }); await page.mouse.move(list.x + 61, list.y + list.height - 30); await settle(page);
  check(await page.locator(`${S} .sec.taking`).count() === 1, 'over the sidebar the list lights up');
  await page.mouse.up(); await settle(page);
  check(await page.locator(`${S} .taking`).count() === 0 && await row('Ship').count() === 1 && (await under('Ship')).join() === 'Release,Inbox', `dropped there it is a bracket around its screens, in Screens (${await under('Ship')})`);
  check(await listed('tb') === 1 && await listed('te') === 1 && await strip() === 'Bugs [Ship] Release Inbox Home Metrics', 'its screens are listed there only; the strip keeps it');
  await shot(page, 'tabgroups-sidebar', { fullPage: false });
  await row('Ship').click();
  await reload();
  check(await row('Ship').getAttribute('aria-expanded') === 'false' && await head('Ship').getAttribute('aria-expanded') === 'true', 'folded in the sidebar, it is still unfolded in the strip, over a reload');
  await row('Ship').click();
  await page.locator(`${S} .item[data-screen="td"]`).dragTo(row('Ship')); await settle(page);
  check((await under('Ship')).join() === 'Release,Inbox,Metrics' && await strip() === 'Bugs [Ship] Release Inbox Metrics Home', 'a screen dropped on it joins it, in the strip too');
  await page.locator(`${S} .item[data-screen="td"]`).dragTo(page.locator(`${S} .item[data-screen="tb"]`)); await settle(page);
  check((await under('Ship')).join() === 'Metrics,Release,Inbox', 'dropped on one of its screens it goes before that');
  await page.locator(`${S} .item[data-screen="td"]`).dragTo(page.locator(`${S} .sec[data-sec="screens"] .secb`), { targetPosition: { x: 80, y: list.height - 40 } }); await settle(page);
  check((await under('Ship')).join() === 'Release,Inbox' && /Inbox Metrics Home$/.test(await strip()), 'let go beside it, it is out, and beside it in the strip');
  await row('Ship').dragTo(page.locator(`${S} .group.folder[data-folder="fd"]`)); await settle(page);
  await menu(page.locator(`${S} .group.folder[data-folder="fd"]`), 'Icon…'); await emoji('books');
  check(await page.locator(`${S} .group.folder[data-folder="fd"] .emo`).textContent() === '📚', 'a folder takes its icon from the same picker');
  const g0 = (await groups())[0];
  check((await layout()).side.folders[0].items.join() === `#tabs:${g0.id}` && await row('Ship').getAttribute('aria-level') === '2', 'it files into a folder');
  await menu(row('Ship'), 'Close');
  check(await strip() === 'Bugs Metrics Home' && (await under('Ship')).join() === 'Release,Inbox', `closed, it stays in the sidebar (${await strip()})`);
  await row('Ship').hover();
  const clear = await row('Ship').evaluate((e) => { const r = (s) => e.querySelector(s).getBoundingClientRect(); return [r('.run').right, r('.all').left, r('.all').right, r('.more:not(.all)').left].map(Math.round); });
  check(clear[0] <= clear[1] && clear[2] <= clear[3], `under the pointer its line ends before its two buttons (${clear})`);
  await row('Ship').locator('.all').click(); await settle(page);
  check((await strip()).includes('[Ship] Release Inbox') && await sh(page, (t) => ['tb', 'te'].includes(t.activeScreen)), `its button brings all of it back, one of them shown (${await strip()})`);
  check(await row('Ship').locator('.all').count() === 0, 'and goes when nothing of it is closed');
  await tab('te').locator('.x').click(); await settle(page);
  check((await under('Ship')).join() === 'Release,Inbox' && !(await strip()).includes('Inbox'), 'a closed tab keeps its place in the group');
  await page.locator(`${S} .item[data-screen="te"]`).click(); await settle(page);
  check((await strip()).includes('[Ship] Release Inbox'), 'and comes back to it');
  // a closed screen dragged from the sidebar into the strip: held open, named, a tab where it is let go
  await tab('td').locator('.x').click(); await settle(page);
  await take(page.locator(`${S} .item[data-screen="td"]`)); await over(tab('ta'), 0.04);
  check(/^Bugs .*\{Metrics\} Home$/.test(await seen()), `a screen from the sidebar has a place held open for it (${await seen()})`);
  check(await page.locator('.tabs').evaluate((e) => { const r = (s) => e.querySelector(s).getBoundingClientRect(), last = Math.max(...[...e.querySelectorAll('.tab[data-tab]')].map((x) => x.getBoundingClientRect().right)); return r('.add').left >= last - 1; }), 'the new-screen button stays behind them');
  await shot(page, 'tabgroups-fromside', { fullPage: false });
  await page.mouse.up(); await settled();
  check(/Metrics Home$/.test(await strip()), `and is a tab there (${await strip()})`);
  await menu(row('Ship'), 'Take out of the sidebar');
  check(await row('Ship').count() === 0 && (await layout()).side.folders[0].items.length === 0 && await listed('tb') === 1 && (await strip()).includes('[Ship]'), 'taken out of the sidebar, its screens are listed as before and the strip keeps it');

  // ---- 6. other kinds of screens; what must not happen; other shells ----
  await sh(page, (t) => t.openMobile('tm'));
  await waitFor(page, (t) => t.mobileOpen === 'tm', null, { label: 'the mobile screen is a tab' });
  await take(tab('tm')); await over(head('Ship'), 0.5); await page.mouse.up(); await settled();
  check(/\[Ship\] Release Inbox Pocket/.test(await strip()) && await sh(page, (t) => t.mobileOpen) === 'tm', `a mobile screen's tab joins a group (${await strip()})`);
  if (org.length) {
    await sh(page, (t, id) => t.openOrgScreen(id), org[0].id); await settle(page);
    await take(tab(org[0].id)); await over(head('Ship'), 0.5); await page.mouse.up(); await settled();
    check((await groups())[0].tabs.includes(org[0].id), 'an organisation\'s too');
    await menu(head('Ship'), 'Ship'.length ? 'Release' : ''); 
  } else check(false, 'the seed has an organisation\'s screen');
  await sh(page, (t) => t.deleteScreen('te')); await settle(page);
  check(!(await groups())[0].tabs.includes('te'), 'a screen deleted is out of its group');
  for (const id of ['tc', 'ta', 'td']) await tab(id).locator('.x').click();
  await settle(page);
  await head('Ship').click({ button: 'right' });
  check(await page.locator('bx-menu .it', { hasText: /^\s*Close/ }).evaluate((e) => e.disabled || e.getAttribute('aria-disabled') === 'true'), 'a group holding the last web tabs can\'t be closed');
  await page.keyboard.press('Escape');
  // a shell from before groups: it keeps side whole, and shows the same tabs in the same order
  const l = await layout(), known = new Set([...l.screens, ...org].map((x) => x.id)), all = l.tabOrder.filter((i) => known.has(i)), order = all.filter((i) => l.side.tabGroups[0].tabs.includes(i));
  check(order.join() === l.side.tabGroups[0].tabs.filter((i) => order.includes(i)).join() && all.indexOf(order.at(-1)) - all.indexOf(order[0]) === order.length - 1, `the tab order has a group's tabs side by side, for a shell that knows no groups (${all})`);
  await api('PUT', '/prefs/layout', { ...l, tabOrder: [...l.tabOrder].reverse() });
  await reload();
  check(/^\[Ship\] Release|\[Ship\] Release/.test(await strip()), `an order such a shell saved leaves the group whole (${await strip()})`);


  // ---- 7. pinned: the icon alone, first ----
  await put();
  await reload();
  const icons = () => page.locator('.tabs .tab:not(.add)').evaluateAll((l) => l.map((e) => (e.classList.contains('pin') ? `(${e.getAttribute('aria-label').replace('tab group ', '')})` : e.dataset.group ? `[${e.querySelector('.gn').textContent}]` : e.querySelector('span:not(.emo)').textContent)).join(' '));
  await menu(tab('td'), 'Pin');
  await menu(tab('tb'), 'Pin');
  check(await icons() === '(Metrics) (Release) Home Bugs Inbox', `pinned, a tab goes to the front, after those that are (${await icons()})`);
  const look = await tab('td').evaluate((e) => ({ w: e.offsetWidth, text: e.textContent.trim(), x: e.querySelectorAll('.x').length, title: e.title }));
  check(look.w === 36 && look.text === 'M' && look.x === 0 && look.title.startsWith('Metrics'), `its icon alone, a letter where it has none; no ×; its name on hover (${JSON.stringify(look)})`);
  await tab('td').click({ button: 'middle' });
  check(await tab('td').count() === 1, 'a middle click doesn\'t close it');
  await menu(tab('td'), 'Icon…'); await emoji('bar chart');
  check(await tab('td').locator('.emo').count() === 1 && await tab('td').locator('.ltr').count() === 0 && (await tab('td').evaluate((e) => e.offsetWidth)) === 36, 'its own icon in the letter\'s place');
  await take(tab('ta')); await over(tab('td'), 0.5);
  check(!(await onto(tab('td'))) && await seen() === await page.locator('.tabs .tab:not(.add)').evaluateAll((l) => l.map((e) => e.querySelector('span')?.textContent).join(' ')), 'a tab dragged over the pinned stays where the others begin');
  await page.mouse.up(); await settled();
  await take(tab('td')); await over(tab('te'), 0.5);
  check(!(await onto(tab('te'))), 'a pinned one over the others: no group');
  await page.mouse.up(); await settled();
  check(await icons() === '(Release) (Metrics) Home Bugs Inbox', `it goes to the pinned ones\' end (${await icons()})`);
  await take(tab('te')); await over(tab('tc'), 0.5); await page.mouse.up(); await name.fill('Mail'); await page.keyboard.press('Enter'); await settle(page);
  await menu(head('Mail'), 'Pin');
  check(await icons() === '(Release) (Metrics) (Mail) Bugs Inbox Home', `a group pins too, unfolded in place (${await icons()})`);
  await page.locator('.tabs .tab.group.pin').click(); await settle(page);
  await reload();
  check(await icons() === '(Release) (Metrics) (Mail) Home' && (await layout()).tabOrder.slice(0, 4).join() === 'tb,td,tc,te', `kept over a reload, the saved order theirs (${await icons()})`);
  await shot(page, 'tabgroups-pinned', { fullPage: false });
  await take(tab('ta')); await over(page.locator('.tabs .tab.group.pin'), 0.5); await page.mouse.up(); await settled();
  check((await groups())[0].tabs.join() === 'tc,te,ta', 'a tab dropped on a pinned group joins it');
  await menu(tab('td'), 'Unpin');
  check(await icons() === '(Release) (Mail) Metrics', `unpinned it is a tab again, first of the others (${await icons()})`);

  await api('PUT', '/prefs/layout', was);
  await closeCtx(ctx, page);
  done();
}
module.exports = { tabGroups };

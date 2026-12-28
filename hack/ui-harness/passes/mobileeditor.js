// hack/ui-harness/passes/mobileeditor.js — the web editor of the xbin app's
// mobile screens (D348): in the shell (the sidebar's Mobile screens group,
// the editor in place of the canvas) and on /xbin/mobile.
//
//   1. + in the sidebar's group makes a mobile screen (in the layout pref:
//      mode mobile, parked, never active), its name and its emoji (from
//      the picker), shown in the group
//   2. tiles added with the shell's picker and from the sidebar; a live card
//      (a tile's native card in its runtime document, &card=) draws and
//      takes a tap; a tile without native code draws the default card
//   3. reorder and resize by pointer (title bar, corner) and by keyboard
//      (Alt/Shift + arrows, Delete, Ctrl+Z), each written to the layout
//   4. the iPad width: 8 columns
//   5. Mobile copy of a web screen: a new mobile screen in its reading
//      order; the web screen unchanged
//   6. a second browser context sees the edits (the layout sync)
//   7. an org mobile screen: shared, view mode, Edit layout (a draft, kept
//      in the mobileDrafts pref, never the layout's drafts.org), Save and
//      update for everyone
//   8. reload keeps everything (?mobile=<id>)
//   9. /xbin/mobile with the shell's files unreachable: lists the screens,
//      edits one; a narrow window
//  10. a tile switched off after it was placed, and one deleted (D351): their
//      cards keep their places and draw no frame, say what became of the
//      tile; no picker offers the switched-off one; enabled, the live card
//      is back where it was — in the shell and on /xbin/mobile
// MOBILE_SHOTS=<dir> also writes the review set there (1440 and 2560 × 1440
// at 1.5×, the theme in the name).
const path = require('path');
const { URL, OUT, fs, sleep, log, THEME, login, closeCtx, settle, sh, waitFor, openShell, usePersonalScreen, sideView, shot, checker } = require('../lib');

const WS = process.env.WS || '';
const ED = 'bx-mobile-screen';
const card = (p) => `${ED} .card[data-path="${p}"]`;
const ed = (page, fn, arg) => sh(page, (t, a) => new Function('e', 'arg', `return (${a.f})(e, arg)`)(t.mobileEditor(), a.arg), { f: fn.toString(), arg: arg ?? null });
const edWait = (page, fn, arg, label, timeout = 10000) => waitFor(page, (t, a) => { const e = t.mobileEditor(); return !!e && new Function('e', 'arg', `return (${a.f})(e, arg)`)(e, a.arg); },
  { f: fn.toString(), arg: arg ?? null }, { timeout, label });
const layoutOf = async (ctx) => (await ctx.request.get(`${URL}/api/xbin/prefs/layout`)).json();
const mobileIn = (l, id) => (l.screens ?? []).find((s) => s.id === id);
const order = (s) => [...(s?.tiles ?? [])].sort((a, b) => (a.mobile?.i ?? 99) - (b.mobile?.i ?? 99)).map((t) => t.path);

// two tiles with native code: a counter card that takes taps, a list card
const TILES = {
  'apps/mcard': {
    title: 'Counter card',
    manifest: { mobile: { card: { span: 2, rows: 3, min: { span: 2, rows: 2 }, max: { span: 4, rows: 5 } } } },
    native: `import { html, render, widget, native } from '/vendor/xb-native.js';
let n = 0;
const paint = () => {
  render(html\`<screen title="Counter card"><section><row title="Taps" detail=\${String(n)}/></section></screen>\`);
  widget(html\`<stack axis=\${native.widgetSize === 'wide' ? 'h' : 'v'} gap="s"><text style="title">\${'Count ' + n}</text>
    <button role="primary" icon="plus" @tap=\${() => { n++; paint(); }}>Add one</button></stack>\`);
};
native.on('widgetsize', paint);
paint();
`,
  },
  'apps/mlist': {
    title: 'Deploys',
    manifest: { mobile: { card: { span: 4, rows: 4 } } },
    native: `import { html, render, widget } from '/vendor/xb-native.js';
render(html\`<screen title="Deploys"><section><row title="web" detail="live"/></section></screen>\`);
widget(html\`<stack axis="v" gap="xs"><row title="web" detail="live" tone="ok"/><row title="api" detail="rolling out"/><row title="nightly" detail="failed" tone="danger"/></stack>\`);
`,
  },
};

async function seedTiles(ctx, check) {
  for (const [p, t] of Object.entries(TILES)) {
    const r = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: p, title: t.title } });
    if (!r.ok() && r.status() !== 409) check(false, `create ${p} (${r.status()} ${await r.text()})`);
    fs.writeFileSync(path.join(WS, p, 'native.js'), t.native);
    fs.writeFileSync(path.join(WS, p, 'xbin.json'), JSON.stringify({ title: t.title, ...t.manifest }, null, 2));
  }
  for (let i = 0; i < 100; i++) {
    const cs = await (await ctx.request.get(`${URL}/api/xbin/components`)).json();
    if (Object.keys(TILES).every((p) => cs.find((c) => c.path === p)?.native && cs.find((c) => c.path === p)?.mobile?.card)) return true;
    await sleep(200);
  }
  return false;
}

// a pointer drag from a to b in steps, as a person does
async function drag(page, a, b) {
  await page.mouse.move(a.x, a.y);
  await page.mouse.down();
  for (let i = 1; i <= 8; i++) await page.mouse.move(a.x + ((b.x - a.x) * i) / 8, a.y + ((b.y - a.y) * i) / 8);
  await settle(page);
}
// two cards' boxes share an area
const overlap = (cards) => cards.some((a, i) => cards.some((b, j) => j > i && a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h));
const centerOf = async (page, sel) => { const b = await page.locator(sel).first().boundingBox(); return { x: b.x + b.width / 2, y: b.y + b.height / 2, b }; };

async function snap(page, name) {
  await shot(page, name, { fullPage: false });
  const dir = process.env.MOBILE_SHOTS;
  if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(`${OUT}/${name}.png`, path.join(dir, `${name}-${THEME}.png`)); }
}

async function mobileEditor(browser) {
  const { check, done } = checker('mobile-editor');
  if (!WS) { check(false, 'WS (the workspace directory) is set by run.sh'); done(); return; }
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const page = A.page;
  check(await seedTiles(A.ctx, check), 'the two native tiles are listed with their native entry and card proposal');
  await openShell(page);
  await usePersonalScreen(page);
  await sh(page, (t) => t.flushSave());
  const original = await layoutOf(A.ctx);
  const homeId = await sh(page, (t) => t.activeScreen);

  // ---- 1. a new mobile screen from the sidebar's group; its name and emoji ----
  await sideView(page, 'mobile');
  check(await page.locator('bx-side .sec[data-sec="mobile"]').count() === 1, 'the sidebar has a Mobile screens view');
  await page.locator('bx-side [data-tools="mobile"] .new').click();
  await waitFor(page, (t) => !!t.mobileOpen && !!t.mobileEditor(), null, { label: 'the new mobile screen opens in the editor' });
  const id = await sh(page, (t) => t.mobileOpen);
  check(await page.locator(`${ED} .name`).evaluate((el) => el === el.getRootNode().activeElement), 'the name field has the keyboard, its text selected for typing');
  await page.keyboard.type('Ops Q9');
  await page.keyboard.press('Enter');
  await page.locator(`${ED} .ident .emoji`).click(); // the emoji picker (the pass emojiPicker is its own)
  await page.waitForSelector('bx-emoji-picker .c', { timeout: 10000 });
  await page.keyboard.type('vertical traffic light');
  await page.waitForSelector('bx-emoji-picker .c.on[aria-label="vertical traffic light"]', { timeout: 5000 });
  await page.keyboard.press('Enter');
  await page.waitForSelector(`${ED} .ident .emoji .emo`, { timeout: 5000 });
  await sh(page, (t) => t.flushSave());
  let l = await layoutOf(A.ctx), m = mobileIn(l, id);
  check(m?.mode === 'mobile' && m.parked === true && m.name === 'Ops Q9' && m.icon === '🚦', `in the layout pref: mode mobile, parked, the name and the emoji (${JSON.stringify(m && { mode: m.mode, parked: m.parked, name: m.name, icon: m.icon })})`);
  check(l.active !== id && (l.screens ?? []).some((s) => s.mode !== 'mobile'), 'never active, never alone');
  check(await page.locator(`bx-side .item.mobile[data-mobile="${id}"] .emo`).textContent() === '🚦', 'the group\'s row shows the emoji');
  check(await page.locator('.tabs .tab[aria-selected="true"]').evaluateAll((l) => l.map((e) => e.dataset.mobile).join()) === id, 'its tab is the one selected while the editor shows (D405)');
  await snap(page, 'mobile-editor-empty');

  // ---- 2. tiles: the shell's picker, the sidebar; a live card, the default card ----
  await page.locator(`${ED} .bar .add`).click();
  await page.waitForSelector('bx-menu[open] input', { timeout: 5000 });
  await page.keyboard.type('Counter card');
  await page.keyboard.press('Enter');
  await edWait(page, (e) => e.cards.some((c) => c.path === 'apps/mcard'), null, 'the picked tile is a card');
  await page.locator(`${ED} .bar .add`).click();
  await page.waitForSelector('bx-menu[open] input', { timeout: 5000 });
  await page.keyboard.type('Deploys');
  await page.keyboard.press('Enter');
  await edWait(page, (e) => e.cards.some((c) => c.path === 'apps/mlist'), null, 'the second picked tile is a card');
  await sideView(page, 'tiles');
  for (const p of ['apps/crawler', 'apps/pinned', 'apps/offline', 'apps/focusy', 'apps/linky', 'apps/reloady']) {
    await page.locator(`bx-side .item[data-path="${p}"]`).first().click();
  }
  await edWait(page, (e) => e.cards.length === 8, null, 'eight cards');
  check(!(await sh(page, (t) => t.openTiles.some((o) => o.path === 'apps/offline'))), 'a sidebar click adds a card, not a window on the web screen');
  await edWait(page, (e) => e.cards.find((c) => c.path === 'apps/mcard')?.state === 'widget' && e.cards.find((c) => c.path === 'apps/mlist')?.state === 'widget', null, 'the live cards draw their widgets', 20000);
  let cards = await ed(page, (e) => e.cards);
  check(!overlap(cards), 'no two cards overlap on the phone');
  check(cards.find((c) => c.path === 'apps/mcard').live && cards.find((c) => c.path === 'apps/mcard').span === 2 && cards.find((c) => c.path === 'apps/mcard').rows === 3,
    'apps/mcard: a live card at its proposed 2 × 3');
  check(cards.find((c) => c.path === 'apps/mlist').span === 4, 'apps/mlist: its proposed span 4');
  check(cards.find((c) => c.path === 'apps/pinned').state === 'default' && await page.locator(`${card('apps/pinned')} .dc`).count() === 1, 'a tile without native code draws the default card');
  check(await page.locator(`${card('apps/mcard')} .tb .tn`).textContent() === 'Counter card', 'the title bar names the tile (its title)');
  const src = await page.locator(`${card('apps/mcard')} iframe`).getAttribute('src');
  check(src.startsWith('/c/apps/mcard/?') && src.endsWith('native=1&preview=1&card=2x3&width=390'),
    `the live card frames the tile's runtime document with &card= (${src.replace(/frame=[^&]+/, 'frame=…')})`);
  check(await page.locator(`${card('apps/mcard')} iframe`).getAttribute('sandbox') !== null, 'in a sandboxed frame');
  const fr = page.frames().find((f) => /\/c\/apps\/mcard\/\?/.test(f.url()) && /card=2x3/.test(f.url()));
  const widgetText = async () => fr.evaluate(() => JSON.stringify(window.xbnPreview?.widgetTree() ?? null));
  check(/Count 0/.test(await widgetText()), 'the card\'s widget tree says Count 0');
  await page.frameLocator(`${card('apps/mcard')} iframe`).locator('button', { hasText: 'Add one' }).click();
  let tapped = true;
  try { await fr.waitForFunction(() => /Count 1/.test(JSON.stringify(window.xbnPreview?.widgetTree() ?? null)), null, { timeout: 5000, polling: 100 }); } catch { tapped = false; }
  check(tapped, 'a tap inside the live card runs the tile\'s handler: Count 1');
  await snap(page, 'mobile-editor-eight');

  // ---- 3. reorder and resize: pointer and keyboard ----
  cards = await ed(page, (e) => e.cards);
  const third = cards[2].path, first = cards[0].path;
  const from = await centerOf(page, `${card(third)} .tb`), to = await centerOf(page, `${card(first)} .tb`);
  await drag(page, from, { x: to.b.x + 10, y: to.y });
  check(await page.locator(`${card(third)}.lift`).count() === 1 && await page.locator(`${ED} .slot`).count() === 1, 'dragging: the card follows the pointer, its landing place outlined');
  await snap(page, 'mobile-editor-dragging');
  await page.mouse.up();
  await edWait(page, (e, p) => e.cards[0].path === p, third, 'the dragged card is first');
  check(/Count 1/.test(await widgetText().catch(() => '')), 'a move doesn\'t reload the live cards: the counter still says Count 1');
  await sh(page, (t) => t.flushSave());
  check(order(mobileIn(await layoutOf(A.ctx), id))[0] === third, 'the new order is in the layout pref (mobile.i)');
  // resize the live counter card by its corner: one column wider, one row taller
  const rs = await centerOf(page, `${card('apps/mcard')} .rs`);
  const colPx = await ed(page, (e) => e.scale) * (87.5 + 8);
  await page.locator(card('apps/mcard')).hover();
  await drag(page, rs, { x: rs.x + colPx * 1.1, y: rs.y + 52 * 1.1 });
  check(await page.locator(`${card('apps/mcard')} .chip`).textContent() === '3 × 4', 'resizing: the size chip snaps to 3 × 4');
  await snap(page, 'mobile-editor-resizing');
  await page.mouse.up();
  await edWait(page, () => true, null, 'resized');
  await sh(page, (t) => t.flushSave());
  let t9 = mobileIn(await layoutOf(A.ctx), id).tiles.find((t) => t.path === 'apps/mcard');
  check(t9.mobile.span === 3 && t9.mobile.rows === 4, `the corner's size is in the layout (${JSON.stringify(t9.mobile)})`);
  // the range holds: no wider than its max of 4, by keyboard
  await page.locator(card('apps/mcard')).focus();
  await page.keyboard.press('Shift+ArrowRight');
  await page.keyboard.press('Shift+ArrowRight');
  await page.keyboard.press('Shift+ArrowDown');
  await edWait(page, (e) => { const c = e.cards.find((x) => x.path === 'apps/mcard'); return c.span === 4 && c.rows === 5; }, null, 'Shift+arrows: wider to its max (4), taller');
  check(true, 'Shift+Right twice stops at the tile\'s max span 4; Shift+Down makes it 5 rows');
  const idx = async (p) => (await ed(page, (e) => e.cards)).findIndex((c) => c.path === p);
  const at0 = await idx('apps/mcard');
  await page.keyboard.press('Alt+ArrowRight');
  await edWait(page, (e, a) => e.cards.findIndex((c) => c.path === 'apps/mcard') === a + 1, at0, 'Alt+Right moves it later');
  check(await page.locator(card('apps/mcard')).evaluate((el) => el === el.getRootNode().activeElement), 'the moved card keeps the keyboard');
  await page.keyboard.press('ArrowRight');
  const next = await ed(page, (e) => e.selected);
  check(next && next !== 'apps/mcard', `Right moves the focus to the next card (${next})`);
  await page.keyboard.press('Delete');
  await edWait(page, (e, p) => !e.cards.some((c) => c.path === p), next, 'Delete removes the card');
  await page.keyboard.press('Control+z');
  await edWait(page, (e, p) => e.cards.some((c) => c.path === p), next, 'Ctrl+Z puts it back');
  await sh(page, (t) => t.flushSave());
  l = await layoutOf(A.ctx); m = mobileIn(l, id);
  check(m.tiles.length === 8 && m.tiles.find((t) => t.path === 'apps/mcard').mobile.span === 4 && m.tiles.every((t, k) => t.mobile.i === k),
    'the keyboard\'s edits are in the layout, mobile.i 0…7 in order');

  // ---- 4. the iPad width ----
  await page.locator(`${ED} .seg button`, { hasText: 'iPad' }).click();
  await edWait(page, (e) => e.width === 'ipad', null, 'iPad');
  const wide = await ed(page, (e) => e.cards);
  check(wide.some((c) => c.col >= 4), 'on an iPad the cards flow into 8 columns');
  check(!overlap(wide), 'and no two cards overlap');
  await edWait(page, (e) => e.cards.filter((c) => c.live).every((c) => c.state === 'widget'), null, 'the live cards draw at the iPad\'s size', 20000);
  await sleep(300); // the cards' move (120 ms)
  await snap(page, 'mobile-editor-ipad');
  await page.locator(`${ED} .seg button`, { hasText: 'Phone' }).click();

  // ---- 5. a web screen's emoji (its tab's Emoji…), then its Mobile copy ----
  const emojiVia = async (tabId, value) => {
    await page.locator(`.tabs .tab[data-screen="${tabId}"]`).click({ button: 'right' });
    await page.waitForSelector('bx-menu[open]', { timeout: 5000 });
    await page.locator('bx-menu[open] .panel.main .it').filter({ hasText: 'Emoji' }).first().click();
    await page.waitForSelector('bx-dialog[open] input[name="icon"]', { timeout: 5000 });
    await page.locator('bx-dialog[open] input[name="icon"]').fill(value);
    await page.locator('bx-dialog[open] button', { hasText: /^Save$/ }).click();
    await settle(page);
  };
  await emojiVia(homeId, 'nope');
  check(await page.locator('bx-dialog[open] .err[role="alert"]').count() === 1, 'Emoji… refuses what isn\'t one emoji, and says so');
  await page.locator('bx-dialog[open] input[name="icon"]').fill('🧰');
  await page.locator('bx-dialog[open] button', { hasText: /^Save$/ }).click();
  await waitFor(page, (t, i) => t.screens.find((x) => x.id === i)?.icon === '🧰', homeId, { label: 'the web screen has its emoji' });
  check(await page.locator(`.tabs .tab[data-screen="${homeId}"] .emo`).textContent() === '🧰', 'the tab shows the web screen\'s emoji');
  await sh(page, (t) => t.flushSave());
  check((await layoutOf(A.ctx)).screens.find((x) => x.id === homeId)?.icon === '🧰', 'and the layout pref has it');
  const devsHQ = (await sh(page, (t) => t.orgScreens.map((o) => ({ id: o.id, org: o.org, name: o.name })))).find((o) => o.name === 'Devs HQ');
  if (devsHQ) {
    await emojiVia(devsHQ.id, '🔧');
    let got = '';
    for (let i = 0; i < 50 && got !== '🔧'; i++) { got = ((await (await A.ctx.request.get(`${URL}/api/xbin/screens`)).json()).org ?? []).find((o) => o.id === devsHQ.id)?.icon ?? ''; if (got !== '🔧') await sleep(200); }
    check(got === '🔧', 'an org screen\'s emoji is set for everyone (meta-only PUT /screens/org)');
    await waitFor(page, (t, i) => t.orgScreens.find((o) => o.id === i)?.icon === '🔧', devsHQ.id, { label: 'the shell reads it' });
    await sideView(page, 'screens');
    check(await page.locator('bx-side .item.screen.org .emo').filter({ hasText: '🔧' }).count() >= 1, 'the sidebar\'s org screen row shows it');
    await A.ctx.request.put(`${URL}/api/xbin/screens/org`, { data: { id: devsHQ.id, org: devsHQ.org, icon: '' } });
  } else check(false, 'the seed has the Devs HQ org screen');
  const homeBefore = JSON.stringify((await layoutOf(A.ctx)).screens.find((x) => x.id === homeId));
  await page.locator(`.tabs .tab[data-screen="${homeId}"]`).click({ button: 'right' });
  await page.waitForSelector('bx-menu[open]', { timeout: 5000 });
  await page.locator('bx-menu[open] .panel.main .it').filter({ hasText: 'Mobile copy' }).first().click();
  await waitFor(page, (t, was) => !!t.mobileOpen && t.mobileOpen !== was, id, { label: 'the copy opens' });
  const copyId = await sh(page, (t) => t.mobileOpen);
  await sh(page, (t) => t.flushSave());
  l = await layoutOf(A.ctx);
  const home = l.screens.find((s) => s.id === homeId), copy = mobileIn(l, copyId);
  check(JSON.stringify(home) === homeBefore, 'the web screen is unchanged by its mobile copy');
  const reading = [...(home.tiles ?? [])].filter((t) => !t.float).sort((a, b) => a.y - b.y || a.x - b.x).map((t) => t.path);
  check(copy?.mode === 'mobile' && copy.name === home.name && copy.icon === '🧰' && JSON.stringify(order(copy)) === JSON.stringify(reading),
    `the copy: a mobile screen, the web screen's name and emoji, its tiles in reading order (${order(copy).join(', ')})`);

  // ---- 6. a second browser context sees the edits ----
  const B = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  await B.page.goto(`${URL}/?mobile=${id}`);
  await B.page.waitForSelector('bx-shell');
  await waitFor(B.page, (t, i) => t?.mobileOpen === i && !!t.mobileEditor(), id, { timeout: 15000, label: 'the second context opens the screen from ?mobile=' });
  const bCards = await ed(B.page, (e) => e.cards.map((c) => `${c.path}:${c.span}x${c.rows}`));
  check(JSON.stringify(bCards) === JSON.stringify(mobileIn(await layoutOf(A.ctx), id).tiles.map((t) => `${t.path}:${t.mobile.span}x${t.mobile.rows}`)),
    `the second context draws the same eight cards (${bCards.join(' ')})`);
  await sh(page, (t, i) => t.openMobile(i), id);
  await edWait(page, (e, i) => e.screenId === i, id, 'back on the first screen');
  await page.locator(card('apps/pinned')).focus();
  await page.keyboard.press('Shift+ArrowRight');
  await sh(page, (t) => t.flushSave());
  let synced = true;
  try { await edWait(B.page, (e) => e.cards.find((c) => c.path === 'apps/pinned')?.span === 3, null, 'the other tab follows', 8000); } catch { synced = false; }
  check(synced, 'an edit in one tab shows in the other (the layout sync)');

  // ---- 7. an org mobile screen: share, view mode, draft, publish ----
  await page.locator(`${ED} .card.sel`).first().evaluate((el) => el.blur()).catch(() => {});
  await ed(page, (e) => e.select(''));
  await settle(page);
  const shareBtn = page.locator(`${ED} .insp button`, { hasText: 'Share with' });
  check(await shareBtn.count() === 1, 'the screen panel offers Share with an org');
  const org = (await shareBtn.textContent()).replace(/^.*Share with\s+/, '').trim();
  await shareBtn.click();
  let orgId = null;
  for (let i = 0; i < 50 && !orgId; i++) {
    const scr = await (await A.ctx.request.get(`${URL}/api/xbin/screens`)).json();
    orgId = (scr.orgMobile ?? []).find((s) => s.name === 'Ops Q9' && s.org === org)?.id ?? null;
    if (!orgId) await sleep(200);
  }
  check(!!orgId, `shared: an org mobile screen in GET /screens orgMobile (${org})`);
  await waitFor(page, (t, i) => t.orgMobile.some((s) => s.id === i), orgId, { label: 'the shell lists it' });
  await sideView(page, 'mobile');
  await page.locator(`bx-side .item.mobile[data-mobile="${orgId}"]`).click();
  await edWait(page, (e, i) => e.screenId === i, orgId, 'the org screen opens');
  check(!(await ed(page, (e) => e.editable)) && await page.locator(`${ED} .bar .add`).count() === 0, 'view mode: not editable, no Add tiles');
  await page.locator(`${ED} .org button`, { hasText: 'Edit layout' }).click();
  await edWait(page, (e) => e.editable, null, 'Edit layout opens a draft');
  const victim = (await ed(page, (e) => e.cards))[0].path;
  await page.locator(card(victim)).focus();
  await page.keyboard.press('Delete');
  await edWait(page, (e, p) => !e.cards.some((c) => c.path === p), victim, 'the draft loses a card');
  await sleep(700);
  let scr = await (await A.ctx.request.get(`${URL}/api/xbin/screens`)).json();
  const before = (scr.orgMobile ?? []).find((s) => s.id === orgId);
  check(before.tiles.some((t) => t.path === victim), 'unpublished: everyone still sees the card');
  const drafts = await (await A.ctx.request.get(`${URL}/api/xbin/prefs/mobileDrafts`)).json().catch(() => null);
  l = await layoutOf(A.ctx);
  check(!!drafts?.org?.[orgId] && !(l.drafts?.org ?? {})[orgId], 'the draft is kept in the mobileDrafts pref, never the layout\'s drafts.org');
  await snap(page, 'mobile-editor-org-draft');
  await page.locator(`${ED} .org button`, { hasText: 'Save and update for everyone' }).click();
  for (let i = 0; i < 50; i++) {
    scr = await (await A.ctx.request.get(`${URL}/api/xbin/screens`)).json();
    if (!(scr.orgMobile ?? []).find((s) => s.id === orgId).tiles.some((t) => t.path === victim)) break;
    await sleep(200);
  }
  const after = (scr.orgMobile ?? []).find((s) => s.id === orgId);
  check(!after.tiles.some((t) => t.path === victim) && after.rev > before.rev, `published: the card is gone for everyone, rev ${before.rev} → ${after.rev}`);
  await edWait(page, (e) => !e.editable, null, 'back to view mode');
  await A.ctx.request.delete(`${URL}/api/xbin/screens/org`, { data: { id: orgId, org } });

  // ---- 8. reload keeps everything ----
  await sh(page, (t, i) => t.openMobile(i), id);
  await edWait(page, (e, i) => e.screenId === i, id, 'the first screen again');
  const kept = await ed(page, (e) => e.cards.map((c) => `${c.path}:${c.span}x${c.rows}`));
  await sh(page, (t) => t.flushSave());
  await page.reload();
  await page.waitForSelector('bx-shell');
  await waitFor(page, (t, i) => t?.mobileOpen === i && !!t.mobileEditor(), id, { timeout: 15000, label: 'after a reload the editor shows the same screen' });
  check(JSON.stringify(await ed(page, (e) => e.cards.map((c) => `${c.path}:${c.span}x${c.rows}`))) === JSON.stringify(kept), 'a reload keeps the order and every size');
  check(await page.locator(`${ED} .name`).inputValue() === 'Ops Q9' && await page.locator(`${ED} .ident .emoji .emo`).textContent() === '🚦', 'and the name and emoji');

  // ---- 9. /xbin/mobile, with every file of the shell unreachable ----
  const C = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  let shellAsked = 0;
  await C.ctx.route('**/c/shell/**', (r) => { shellAsked++; r.abort(); });
  await C.page.goto(`${URL}/xbin/mobile#${id}`);
  await C.page.waitForSelector(`bx-mobile-page ${ED} .card`, { timeout: 15000 });
  check(await C.page.locator(`bx-mobile-page .list .it[data-screen="${id}"] .ic`).textContent() === '🚦', '/xbin/mobile lists the screen with its emoji');
  check(await C.page.locator(`bx-mobile-page ${ED} .card`).count() === 8, '/xbin/mobile draws its eight cards');
  await C.page.locator(`bx-mobile-page ${card('apps/pinned')}`).focus();
  await C.page.keyboard.press('Alt+ArrowLeft');
  await sleep(900);
  const moved = order(mobileIn(await layoutOf(C.ctx), id));
  check(JSON.stringify(moved) !== JSON.stringify(kept.map((k) => k.split(':')[0])), '/xbin/mobile writes the layout pref (read-modify-write)');
  let followed = true;
  try { await waitFor(page, (t, a) => JSON.stringify(t.mobileEditor()?.cards.map((c) => c.path)) === JSON.stringify(a), moved, { timeout: 8000, label: 'the shell follows the page' }); } catch { followed = false; }
  check(followed, 'the open shell follows the page\'s write');
  check(shellAsked === 0, `/xbin/mobile loads nothing of the shell (${shellAsked} requests)`);
  await C.page.locator('bx-mobile-page .list button.new').click();
  await settle(C.page);
  const pageNew = (mobileIn(await (async () => { await sleep(700); return layoutOf(C.ctx); })(), (await C.page.evaluate(() => decodeURIComponent(location.hash.slice(1))))));
  check(pageNew?.mode === 'mobile' && pageNew.parked === true, '/xbin/mobile\'s New screen writes a parked mobile screen');
  // the page's own tile picker: it stays open, a picked tile's row greys out
  const P = `bx-mobile-page ${ED}`;
  await C.page.locator(`${P} .bar .add`).click();
  await C.page.waitForSelector(`${P} .pick input`, { timeout: 5000 });
  check(await C.page.locator(`${P} .pick input`).evaluate((el) => el === el.getRootNode().activeElement), 'the page\'s picker opens with the keys in its find box');
  await C.page.keyboard.type('Deploys');
  await C.page.keyboard.press('Enter');
  await C.page.waitForSelector(`${P} .card[data-path="apps/mlist"]`, { timeout: 5000 });
  check(await C.page.locator(`${P} .pick .it[data-path="apps/mlist"]`).isDisabled(), 'picked: its card is on the screen, the picker stays open with its row "on this screen"');
  await C.page.keyboard.press('Escape');
  await settle(C.page);
  check(await C.page.locator(`${P} .pick`).count() === 0, 'Escape closes the picker');
  // Delete asks, then the screen is gone from the layout pref
  await C.page.locator(`${P} .bar .del`).click();
  await C.page.locator(`${P} .confirm .danger`).click();
  let gone = false;
  for (let i = 0; i < 30 && !gone; i++) { gone = !mobileIn(await layoutOf(C.ctx), pageNew.id); if (!gone) await sleep(200); }
  check(gone, 'Delete, confirmed, takes the screen out of the layout pref');
  await C.page.goto(`${URL}/xbin/mobile#${id}`);
  await C.page.waitForFunction(() => document.querySelector('bx-mobile-page')?.shadowRoot.querySelector('bx-mobile-screen')?.testApi().cards.filter((c) => c.live).every((c) => c.state === 'widget'), null, { timeout: 20000, polling: 100 });
  await snap(C.page, 'mobile-page');
  await C.page.setViewportSize({ width: 390, height: 844 });
  await C.page.goto(`${URL}/xbin/mobile#${id}`);
  await C.page.waitForSelector(`bx-mobile-page ${ED} .card`, { timeout: 15000 });
  await C.page.waitForFunction(() => document.querySelector('bx-mobile-page')?.shadowRoot.querySelector('bx-mobile-screen')?.testApi().cards.filter((c) => c.live).every((c) => c.state === 'widget'), null, { timeout: 20000, polling: 100 });
  await settle(C.page);
  check(await C.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), 'a narrow window: nothing scrolls sideways');
  check(await C.page.evaluate(() => document.querySelector('bx-mobile-page').shadowRoot.querySelector('bx-mobile-screen').testApi().scale) < 1, 'the device is drawn smaller to fit the window');
  await snap(C.page, 'mobile-page-narrow');
  await closeCtx(C.ctx, C.page);

  await offAndGone(browser, A, check);

  // tidy: the layout as it was
  await closeCtx(B.ctx, B.page);
  await A.ctx.request.put(`${URL}/api/xbin/prefs/layout`, { data: original, headers: { 'X-Prefs-Writer': 'harness' } });
  await A.ctx.request.delete(`${URL}/api/xbin/prefs/mobileDrafts`);
  await page.goto(`${URL}/`);
  await openShell(page);
  await closeCtx(A.ctx, page);
  if (process.env.MOBILE_SHOTS) await reviewShots(browser);
  done();
}

// ---- 10. a tile switched off after it was placed, and one deleted (D351) ----
// A live card's tile disabled: the card keeps its place and size and draws switched off, no frame of it; the
// shell's picker and the sidebar's add don't offer it; it still moves and goes (and Undo brings it back); enabled,
// the live card is back in the same place. A tile deleted: its card keeps its place and says when it was deleted
// and until when it can be restored (an admin reads the record). /xbin/mobile draws both the same, at 1440 and
// 390 px, and its own picker doesn't offer the switched-off tile.
async function offAndGone(browser, A, check) {
  const page = A.page, OFF = 'apps/mlist', GONE = `apps/mgone${Date.now().toString(36).slice(-4)}`;
  const lifecycle = (state) => A.ctx.request.post(`${URL}/api/xbin/lifecycle`, { data: { component: OFF, state } });
  const at = (cs, p) => { const c = cs.find((x) => x.path === p); return c && `${c.col},${c.row},${c.span}x${c.rows}`; };
  const mk = await A.ctx.request.post(`${URL}/api/xbin/create`, { data: { path: GONE, owner: 'user:admin', runtime: 'static', title: 'Leaving soon' } });
  check(mk.ok(), `a tile to delete: ${GONE} (${mk.status()})`);
  const id = await sh(page, (t) => t.newMobileScreen());
  await waitFor(page, (t) => !!t.mobileEditor(), null, { label: 'the editor' });
  await page.keyboard.type('Off Q9');
  await page.keyboard.press('Enter');
  for (const p of ['apps/mcard', OFF, 'apps/pinned', GONE]) await sh(page, (t, q) => t.mobileAddTile(q), p);
  await edWait(page, (e, g) => e.cards.length === 4 && e.cards.find((c) => c.path === g)?.state === 'default'
    && e.cards.filter((c) => c.live).every((c) => c.state === 'widget'), GONE, 'four cards, the live ones drawn', 20000);
  const before = await ed(page, (e) => e.cards);

  // switched off after it was placed (its card's documents asked for from now on: none, not even while the
  // lifecycle change's reload event and the shell's read of its tiles cross)
  const asked = [];
  const onReq = (r) => { if (r.resourceType() === 'document' && r.frame() !== page.mainFrame() && r.url().includes('mlist') && r.url().includes('native=1')) asked.push(r.url()); };
  page.on('request', onReq);
  check((await lifecycle('disabled')).ok(), `${OFF} disabled (POST /lifecycle)`);
  await edWait(page, (e, p) => e.cards.find((c) => c.path === p)?.state === 'off', OFF, 'the card draws switched off', 15000);
  await sleep(2500); // (the reload event's work, the shell's afterComponents wait included)
  page.off('request', onReq);
  check(asked.length === 0, `no frame of the switched-off tile is loaded, not even for a moment (${asked.length} documents asked: ${asked.join(' ').replace(/frame=[^&]+/g, 'frame=…').slice(0, 200)})`);
  let cards = await ed(page, (e) => e.cards);
  check(JSON.stringify(cards.map((c) => at(cards, c.path))) === JSON.stringify(before.map((c) => at(before, c.path))),
    `every card keeps its place and size (${cards.map((c) => `${c.path}@${at(cards, c.path)}`).join(' ')})`);
  check(await page.locator(`${card(OFF)} iframe`).count() === 0 && await ed(page, (e, p) => !e.frame(p), OFF), 'no frame of the switched-off tile');
  check(!page.frames().some((f) => f.url().includes(`/c/${OFF}/`)), 'nothing on the page loads its documents');
  const offText = await page.locator(`${card(OFF)} .dc`).innerText();
  check(/^Switched off \(disabled\): an admin enables it again/.test(offText) && cards.find((c) => c.path === OFF).words.includes('Its terminals and agent sessions keep working'),
    `the card says it is switched off, that an admin enables it again and that its terminals and agent sessions keep working (${offText.slice(0, 120)})`);
  check(cards.find((c) => c.path === 'apps/mcard').state === 'widget', 'the other live card is as it was');
  await page.locator(`${ED} .bar .add`).click();
  await page.waitForSelector('bx-menu[open] input', { timeout: 5000 });
  const offered = await page.locator('bx-menu[open] .it').filter({ hasText: 'Deploys' }).count(), listed = await page.locator('bx-menu[open] .it').filter({ hasText: 'Counter card' }).count();
  check(offered === 0 && listed > 0, `the shell's picker doesn't offer the switched-off tile (Deploys: ${offered}; Counter card: ${listed})`);
  await page.keyboard.press('Escape');
  // movable and removable as any card; the sidebar's add doesn't put it back, Undo does
  await ed(page, (e, p) => e.select(p), OFF);
  await page.locator(card(OFF)).focus();
  await page.keyboard.press('Alt+ArrowLeft');
  await edWait(page, (e, p) => e.cards[0].path === p, OFF, 'Alt+Left moves the switched-off card');
  await page.keyboard.press('Alt+ArrowRight');
  await edWait(page, (e, p) => e.cards[1].path === p, OFF, 'and back');
  await sleep(300); // (the cards' move, 120 ms)
  await snap(page, 'mobile-editor-off');
  await page.keyboard.press('Delete');
  await edWait(page, (e, p) => !e.cards.some((c) => c.path === p), OFF, 'Delete removes it');
  await page.keyboard.press('Control+z');
  await edWait(page, (e, p) => e.cards[1]?.path === p, OFF, 'Ctrl+Z puts it back in its place');
  // the sidebar's add (a row the show-hidden toggle shows) on a screen without it: no card, and the line says why
  const other = await sh(page, (t) => t.newMobileScreen());
  await waitFor(page, (t, i) => t.mobileEditor()?.screenId === i, other, { label: 'an empty screen' });
  await sh(page, (t, p) => t.mobileAddTile(p), OFF);
  await settle(page);
  check(await ed(page, (e) => e.cards.length) === 0 && /switched off \(disabled\)/.test(await ed(page, (e) => e.line)),
    `adding a switched-off tile adds no card and says why (${await ed(page, (e) => e.line)})`);
  await sh(page, (t, i) => t.openMobile(i), id);
  await edWait(page, (e, i) => e.screenId === i, id, 'back on the screen');
  // enabled again: the live card, where it was
  check((await lifecycle('enabled')).ok(), `${OFF} enabled again`);
  await edWait(page, (e, p) => e.cards.find((c) => c.path === p)?.state === 'widget', OFF, 'the live card is back', 20000);
  cards = await ed(page, (e) => e.cards);
  check(at(cards, OFF) === at(before, OFF) && await page.locator(`${card(OFF)} iframe`).count() === 1, `enabled: the live card again, in the same place (${at(cards, OFF)})`);

  // deleted: no longer a component, its place kept, the record's dates (an admin's)
  let del = null;
  for (let i = 0; i < 50; i++) { del = await A.ctx.request.post(`${URL}/api/xbin/tiles/delete`, { data: { tile: GONE, confirm: GONE } }); if (del.status() !== 409) break; await sleep(200); }
  check(del.ok(), `${GONE} deleted (POST /tiles/delete: ${del.status()})`);
  await edWait(page, (e, p) => { const c = e.cards.find((x) => x.path === p); return c?.state === 'gone' && c.deleted; }, GONE, 'the card says when it was deleted', 15000);
  cards = await ed(page, (e) => e.cards);
  const goneCard = cards.find((c) => c.path === GONE);
  check(at(cards, GONE) === at(before, GONE) && /^No longer in this workspace: deleted on \w{3} \d{1,2} \w{3} \d{4}; it can be restored until \w{3} \d{1,2} \w{3} \d{4}\.$/.test(goneCard.words),
    `the deleted tile's card keeps its place and says when it was deleted and until when it can be restored (${goneCard.words})`);
  check(await page.locator(`${card(GONE)} iframe`).count() === 0 && await page.locator(`${card(GONE)} .tb bx-icon[name="trash"]`).count() === 1, 'no frame; the title bar wears the deleted mark');
  await ed(page, (e, p) => e.select(p), GONE);
  await settle(page);
  check(await page.locator(`${ED} .insp button`, { hasText: 'Open the tile' }).isDisabled(), 'the inspector offers no Open the tile for it');
  await snap(page, 'mobile-editor-gone');

  // /xbin/mobile draws the same; its own picker doesn't offer a switched-off tile
  check((await lifecycle('disabled')).ok(), `${OFF} disabled again, for the page`);
  for (const [w, h, name] of [[1440, 900, 'mobile-page-off'], [390, 844, 'mobile-page-off-narrow']]) {
    const P = await login(browser, 'admin', 'admin', { viewport: { width: w, height: h } });
    await P.page.goto(`${URL}/xbin/mobile#${id}`);
    const api = (fn, arg) => P.page.evaluate(({ f, a }) => new Function('e', 'a', `return (${f})(e, a)`)(document.querySelector('bx-mobile-page').shadowRoot.querySelector('bx-mobile-screen').testApi(), a), { f: fn.toString(), a: arg ?? null });
    await P.page.waitForFunction(([o, g]) => { const e = document.querySelector('bx-mobile-page')?.shadowRoot.querySelector('bx-mobile-screen')?.testApi(); const s = (p) => e?.cards.find((c) => c.path === p);
      return s(o)?.state === 'off' && s(g)?.state === 'gone' && s(g).deleted && e.cards.filter((c) => c.live).every((c) => c.state === 'widget'); },
    [OFF, GONE], { timeout: 20000, polling: 100 }).catch(() => {});
    const pc = await api((e) => e.cards);
    check(pc.find((c) => c.path === OFF)?.state === 'off' && pc.find((c) => c.path === GONE)?.state === 'gone' && pc.find((c) => c.path === GONE)?.deleted
      && await P.page.locator(`bx-mobile-page ${card(OFF)} iframe`).count() === 0,
      `/xbin/mobile at ${w} px: the switched-off card and the deleted one, no frame of either (${pc.map((c) => `${c.path}:${c.state}`).join(' ')})`);
    if (w === 1440) {
      await P.page.locator(`bx-mobile-page ${ED} .bar .add`).click();
      await P.page.waitForSelector(`bx-mobile-page ${ED} .pick input`, { timeout: 5000 });
      const rows = await api((e) => e.pickerRows().map((r) => r.path));
      check(!rows.includes(OFF) && !rows.includes(GONE) && rows.includes('apps/mcard'), `the page's picker offers neither (${rows.length} rows)`);
      await P.page.keyboard.press('Escape');
      await api((e, p) => e.select(p), OFF);
    } else {
      check(await P.page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), 'a narrow window: nothing scrolls sideways');
    }
    await settle(P.page);
    await snap(P.page, name);
    await closeCtx(P.ctx, P.page);
  }
  check((await lifecycle('enabled')).ok(), `${OFF} enabled (tidy)`);
  await edWait(page, (e, p) => e.cards.find((c) => c.path === p)?.state === 'widget', OFF, 'the live card is back', 20000);
}

// the review set at a 32-inch 4K-like size (2560 × 1440 at 1.5×)
async function reviewShots(browser) {
  log('mobile editor: the 2560 × 1440 review shots');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 2560, height: 1440 }, deviceScaleFactor: 1.5 });
  await openShell(A.page);
  const id = await sh(A.page, (t) => t.newMobileScreen());
  await waitFor(A.page, (t) => !!t.mobileEditor(), null, { label: 'editor' });
  await A.page.keyboard.type('Ops 4K');
  await A.page.keyboard.press('Enter');
  for (const p of ['apps/mcard', 'apps/mlist', 'apps/crawler', 'apps/pinned', 'apps/offline', 'apps/focusy', 'apps/linky', 'apps/reloady']) {
    await sh(A.page, (t, q) => t.mobileAddTile(q), p);
  }
  await waitFor(A.page, (t) => t.mobileEditor()?.cards.filter((c) => c.live).every((c) => c.state === 'widget'), null, { timeout: 20000, label: 'live cards' });
  await snap(A.page, 'mobile-editor-4k');
  await A.page.locator(`${ED} .seg button`, { hasText: 'iPad' }).click();
  await waitFor(A.page, (t) => t.mobileEditor()?.cards.filter((c) => c.live).every((c) => c.state === 'widget'), null, { timeout: 20000, label: 'live cards at the iPad\'s size' });
  await sleep(300);
  await snap(A.page, 'mobile-editor-4k-ipad');
  await A.page.locator(`${ED} .bar .del`).click();
  await A.page.locator(`${ED} .confirm .danger`).click();
  void id;
  await closeCtx(A.ctx, A.page);
}

module.exports = { mobileEditor };

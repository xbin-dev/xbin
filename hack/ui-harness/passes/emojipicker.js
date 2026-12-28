// hack/ui-harness/passes/emojipicker.js — the emoji picker (/vendor/bx-emoji.js), through the button of the mobile
// screen editor that opens it:
//
//   1. its list is asked for by the first open alone; until it is there the pop-up stands with its grey layout and
//      the search takes what is typed; a list that doesn't come says so, and Try again
//   2. open: the search has the keys, a part of the grid is drawn, inside the window
//   3. the arrows walk the grid (the search keeps the focus), the foot names the emoji, Enter picks: saved, shown on
//      the button, the focus back on it
//   4. the search: names, keywords, an emoji itself, nothing found
//   5. the groups' bar, the pointer
//   6. Remove; Escape and a press outside change nothing; a second call dismisses the first; over a dialog, whose
//      Escape it doesn't take
//   7. the recent ones, over a reload, two rows at most
//   8. an org's screen: a save that is refused says why; a person who may not change it has no button
//   9. a phone: the sheet, its targets, a tap
const { URL, log, login, closeCtx, settle, sh, waitFor, openShell, shot, checker } = require('../lib');

const ED = 'bx-mobile-screen', BTN = `${ED} .ident .emoji`, PK = 'bx-emoji-picker';
// fn(api, arg) on the open picker's test surface (null: none is open), as an expression of the page's: /xbin/mobile's
// CSP lets no script build a function from a string
const on = (fn, arg) => `(${fn})(document.querySelector('${PK}')?.testApi() ?? null, ${JSON.stringify(arg ?? null)})`;
const pk = (page, fn, arg) => page.evaluate(on(fn, arg));
const pkWait = async (page, fn, arg, label) => {
  const ok = await page.evaluate(`new Promise((done, no) => { const t0 = performance.now(), look = () => { try { if (${on(fn, arg)}) done(true); else if (performance.now() - t0 > 10000) done(false); else setTimeout(look, 30); } catch (e) { no(e); } }; look(); })`);
  if (!ok) throw new Error(`the picker: ${label}: not within 10 s (${await pk(page, (p) => JSON.stringify(p))})`);
  await settle(page);
};
const openPicker = async (page) => { await page.locator(BTN).click(); await pkWait(page, (p) => !!p?.ready && p.drawn > 0, null, 'opens'); };
const gone = (page) => pkWait(page, (p) => p === null, null, 'closes');
// the pop-up's box inside the window
const boxOf = (page) => page.locator(`${PK} .pop`).evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height, inside: r.x >= 0 && r.y >= 0 && r.right <= innerWidth && r.bottom <= innerHeight }; });

async function emojiPicker(browser) {
  const { check, done } = checker('emoji-picker');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const api = async (m, p, d) => { const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, data: d }); return r.json().catch(() => ({})); };
  const was = await api('GET', '/prefs/layout');
  await api('PUT', '/prefs/layout', { screens: [{ id: 'epw', name: 'Home', tiles: [] }, { id: 'epm', name: 'Pocket', mode: 'mobile', parked: true, tiles: [] }], active: 'epw' });
  const iconOf = async () => { await sh(page, (t) => t.flushSave()); return (await api('GET', '/prefs/layout')).screens.find((s) => s.id === 'epm')?.icon ?? ''; };
  const focused = () => page.locator(BTN).evaluate((e) => e === e.getRootNode().activeElement);
  const onButton = () => page.locator(BTN).evaluate((e) => e.querySelector('.emo')?.textContent ?? e.querySelector('bx-icon')?.getAttribute('name') ?? '');
  const openEditor = async () => { await openShell(page); await sh(page, (t) => t.openMobile('epm')); await page.locator(BTN).waitFor(); await settle(page); };

  // ---- 1. the list: asked for by the first open, awaited, failed ----
  const asked = [];
  page.on('request', (r) => { if (/\/vendor\/emoji-(data|model)\.js/.test(r.url())) asked.push(r.url().replace(/^.*\/vendor\//, '')); });
  await openEditor();
  check(asked.length === 0 && await onButton() === 'device', 'the page asks for no list of emoji; a screen without one wears the phone\'s glyph');
  let how = 'abort', release;
  const held = new Promise((r) => { release = r; });
  await page.route('**/vendor/emoji-data.js*', async (r) => { if (how === 'abort') { await r.abort(); return; } await held; await r.continue(); });
  await page.locator(BTN).click();
  await pkWait(page, (p) => p?.failed, null, 'the list failed');
  check(await page.locator(`${PK} [role="alert"]`).count() === 1, 'a list that doesn\'t come: said, in its place');
  how = 'hold';
  await page.locator(`${PK} .none button`, { hasText: 'Try again' }).click();
  await pkWait(page, (p) => p && !p.failed && !p.ready, null, 'asks again');
  const grey = await page.locator(`${PK} .ph`).count(), size = await boxOf(page);
  check(grey >= 50 && await page.locator(`${PK} .grid`).getAttribute('aria-busy') === 'true', `until it is there: the grey layout (${grey} squares)`);
  await page.locator(`${PK} .q`).click();
  await page.keyboard.type('rocket');
  await shot(page, 'emoji-loading', { fullPage: false });
  release();
  await pkWait(page, (p) => p?.active?.emoji === '🚀', null, 'finds what was typed meanwhile');
  const after = await boxOf(page);
  check(after.w === size.w && after.h === size.h && after.x === size.x && after.y === size.y, 'what was typed while it loaded is searched; the pop-up didn\'t move or grow');
  await page.unroute('**/vendor/emoji-data.js*');
  await page.keyboard.press('Escape');
  await gone(page);
  check(await focused() && await onButton() === 'device', 'Escape: nothing chosen, the focus back on the button');
  const n = asked.length;

  // ---- 2. open ----
  await openPicker(page);
  check(asked.length === n, 'the second open asks for nothing');
  const box = await boxOf(page), under = await page.locator(BTN).evaluate((e) => e.getBoundingClientRect().bottom);
  let st = await pk(page, (p) => ({ focus: p.focus, drawn: p.drawn, groups: p.groups, active: p.active, foot: p.foot, cols: p.cols }));
  const total = st.groups.reduce((a, g) => a + g.count, 0);
  check(box.inside && box.y >= under && box.w <= 360 && box.h <= 400, `the size of a menu, under its button (${JSON.stringify(box)})`);
  check(st.focus === 'search' && st.active === null && st.foot === '', 'the search has the keys, nothing chosen yet');
  check(total > 1800 && st.drawn < 200, `${st.drawn} of ${total} emoji are drawn`);
  check(await page.locator(`${PK} .rm`).count() === 0, 'nothing to remove: no Remove');
  await shot(page, 'emoji-open', { fullPage: false });

  // ---- 3. the keys ----
  await page.keyboard.press('Enter');
  check(await pk(page, (p) => !!p), 'Enter with nothing chosen does nothing');
  const active = () => pk(page, (p) => p.active);
  const drawnAt = () => page.locator(PK).evaluate((el) => { const q = el.shadowRoot.querySelector('.q'), c = el.shadowRoot.getElementById(q.getAttribute('aria-activedescendant')), g = el.shadowRoot.querySelector('.grid').getBoundingClientRect(), r = c?.getBoundingClientRect(); return { label: c?.getAttribute('aria-label') ?? '', seen: !!r && r.top >= g.top && r.bottom <= g.bottom + 0.5 }; });
  await page.keyboard.press('ArrowDown');
  const first = await active();
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('ArrowDown');
  const third = await active();
  check(first?.at === 0 && third?.at === st.cols + 1, `the arrows walk the grid (${first?.emoji} to ${third?.emoji})`);
  let at = await drawnAt();
  check(at.label === third.name && at.seen && await pk(page, (p) => p.foot === p.active.name && p.focus === 'search'), `the foot names it ("${third.name}"), the search keeps the focus and points at it`);
  await page.keyboard.press('End');
  const last = await active();
  await settle(page);
  at = await drawnAt();
  check(last.at === total - 1 && at.seen && at.label === last.name, `End: the last one, scrolled into view and drawn (${last.name})`);
  await page.keyboard.press('PageUp');
  await page.keyboard.press('ArrowUp');
  await settle(page);
  check((await active()).at < last.at && (await drawnAt()).seen, 'Page Up and Up: in view');
  await page.keyboard.press('Home');
  await settle(page);
  check((await active()).at === 0 && (await drawnAt()).seen && await page.locator(`${PK} .grid`).evaluate((e) => e.scrollTop) === 0, 'Home: the first, under its heading');
  await page.keyboard.type('traffic light');
  st = await pk(page, (p) => ({ q: p.query, active: p.active, all: p.results() }));
  check(st.q === 'traffic light' && st.active?.at === 0 && st.all.includes('🚦') && st.all.includes('🚥'), `typing goes on searching: "${st.q}" finds ${st.all.join(' ')}, the first chosen`);
  await page.keyboard.press('ArrowLeft');
  check(await page.locator(`${PK} .q`).evaluate((e) => e.selectionStart) === 'traffic light'.length - 1, 'Left in the words moves the caret');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Home');
  while ((await active()).emoji !== '🚦') await page.keyboard.press('ArrowRight');
  await shot(page, 'emoji-search', { fullPage: false });
  await page.keyboard.press('Enter');
  await gone(page);
  check(await onButton() === '🚦' && await focused(), 'Enter picks it: on the button, which has the focus again');
  check(await iconOf() === '🚦', 'and in the layout pref');
  check(await page.locator(`${ED} .nav .emo`).textContent() === '🚦' && await page.locator('.tabs .tab[data-mobile="epm"] .emo').textContent() === '🚦', 'on the phone\'s own title and the tab too');

  // ---- 4. the search ----
  await openPicker(page);
  const find = async (q) => { await page.locator(`${PK} .q`).fill(q); await settle(page); return pk(page, (p) => p.results(400)); };
  check((await find('fire'))[0] === '🔥' && (await find('tada'))[0] === '🎉' && (await find('Poland')).join() === '🇵🇱', 'an exact name first, a keyword, a flag by its country');
  check((await find('🔧')).join() === '🔧' && await pk(page, (p) => p.foot) === 'wrench', 'an emoji pasted finds itself, named');
  check((await find('qqqq')).length === 0 && /qqqq/.test(await page.locator(`${PK} .none`).textContent()), 'nothing found says so');
  await page.keyboard.press('Enter');
  check(await pk(page, (p) => !!p), 'and Enter picks nothing');
  await find('');

  // ---- 5. the groups' bar and the pointer ----
  await page.locator(`${PK} .cat[data-key="objects"]`).click();
  await pkWait(page, (p) => p.group === 'objects', null, 'shows Objects');
  const top = await page.locator(PK).evaluate((el) => el.shadowRoot.querySelector('.sec[data-key="objects"]').getBoundingClientRect().top - el.shadowRoot.querySelector('.grid').getBoundingClientRect().top);
  check(Math.abs(top) < 1 && await pk(page, (p) => p.foot) === 'Objects', 'a group\'s button scrolls to it; the foot names the group under the pointer');
  const cell = page.locator(`${PK} .sec[data-key="objects"] .c`).nth(3), name = await cell.getAttribute('aria-label');
  await cell.hover();
  await pkWait(page, (p, a) => p.foot === a, name, 'names what is under the pointer');
  check(await pk(page, (p) => p.focus) !== '', `under the pointer: ${name}`);
  await page.locator(`${PK} .grid`).evaluate((e) => { e.scrollTop = e.scrollHeight; });
  await pkWait(page, (p) => p.group === 'flags', null, 'follows the scroll');
  check(await page.locator(`${PK} .sec[data-key="flags"] .c`).count() > 0 && await pk(page, (p) => p.drawn) < 200, 'the bar follows the scroll; still a part of the grid is drawn');
  // round the pop-up with Tab
  await page.locator(`${PK} .q`).focus();
  const stops = [];
  for (let i = 0; i < 3; i++) { await page.keyboard.press('Tab'); stops.push(await pk(page, (p) => p.focus)); }
  check(stops.join() === 'Flags,Remove emoji,search', `Tab goes round: the groups, Remove, the search (${stops.join()})`);
  await page.keyboard.press('Tab');
  await page.keyboard.press('ArrowRight');
  await page.keyboard.press('Enter');
  await pkWait(page, (p) => p.group === 'recent', null, 'the bar by keys');
  check(true, 'the arrows walk the bar, Enter goes to the group');

  // ---- 6. Remove, dismissals ----
  const now = await page.locator(`${PK} .c.now`).evaluateAll((l) => l.map((e) => [e.textContent, e.getAttribute('aria-selected')].join()));
  check(now.length >= 1 && now.every((x) => x === '🚦,true'), 'the emoji it has is marked');
  await page.mouse.click(1500, 900);
  await gone(page);
  check(await onButton() === '🚦' && await focused(), 'a press outside: closed, nothing changed');
  await openPicker(page);
  await page.locator(`${PK} .rm`).click();
  await gone(page);
  check(await onButton() === 'device' && await iconOf() === '' && await focused(), 'Remove emoji: none, saved');
  const two = await page.evaluate(async () => {
    const { pickEmoji } = await import('/vendor/bx-emoji.js');
    const a = pickEmoji({ x: 900, y: 700, value: '🚦', clear: false }), b = pickEmoji({ x: 1590, y: 990, value: '🔥' });
    const first = await a, els = document.querySelectorAll('bx-emoji-picker');
    await els[0].updateComplete;
    window.second = b.then((v) => { window.secondGot = v; });
    return { first, open: els.length };
  });
  await pkWait(page, (p) => !!p?.ready && p.focus === 'search', null, 'the second one');
  check(two.first === null && two.open === 1 && (await boxOf(page)).inside, 'a second call dismisses the first (null); at the window\'s corner it stays inside');
  await page.keyboard.press('Escape');
  await gone(page);
  check(await page.evaluate(() => window.secondGot) === null && await focused(), 'Escape: null, and the focus where it was before both');
  // over a dialog: on top of it, and its Escape is the dialog's again after
  const over = await page.evaluate(async () => {
    await import('/vendor/bx-dialog.js');
    const { pickEmoji } = await import('/vendor/bx-emoji.js'), d = Object.assign(document.createElement('bx-dialog'), { open: true, spec: { title: 'Folder', fields: [{ name: 'name', label: 'Name' }] } });
    window.dialogs = 0;
    d.addEventListener('bx-dialog-resolve', () => { window.dialogs++; d.remove(); });
    document.body.append(d);
    await d.updateComplete;
    pickEmoji({ x: innerWidth / 2 - 100, y: innerHeight / 2 - 100 });
    const el = document.querySelector('bx-emoji-picker');
    await el.updateComplete; await el.updateComplete;
    return document.elementFromPoint(innerWidth / 2, innerHeight / 2)?.localName;
  });
  await pkWait(page, (p) => p?.focus === 'search', null, 'over the dialog');
  await page.keyboard.press('Escape');
  await gone(page);
  check(over === PK && await page.evaluate(() => window.dialogs) === 0, 'over a dialog: on top of it, and Escape closes the picker alone');
  await page.keyboard.press('Escape');
  check(await page.evaluate(() => window.dialogs) === 1, 'the next Escape is the dialog\'s');

  // ---- 7. the recent ones ----
  await sh(page, (t) => t.openMobile('epm'));
  for (const q of ['toolbox', 'package']) { await openPicker(page); await page.keyboard.type(q); await page.keyboard.press('Enter'); await gone(page); }
  await sh(page, (t) => t.flushSave());
  await page.reload();
  await waitFor(page, (t) => !!t && !!t.mobileEditor(), null, { timeout: 15000, label: 'the editor after a reload' });
  await openPicker(page);
  st = await pk(page, (p) => ({ groups: p.groups, first: p.results(3), group: p.group }));
  check(st.groups[0].key === 'recent' && st.first.join() === '📦,🧰,🚦' && st.group === 'recent', `the recent ones first, newest first, over a reload (${st.first.join(' ')})`);
  check(await onButton() === '📦', 'and the screen kept its own');
  await page.keyboard.press('Escape');
  await gone(page);
  await page.evaluate(async () => { const m = await import('/vendor/emoji-model.js'), d = await import('/vendor/emoji-data.js'); for (const it of m.parseGroups(d.GROUPS)[6].items.slice(0, 60)) m.remember(it.e); });
  await openPicker(page);
  st = await pk(page, (p) => ({ n: p.groups[0].count, cols: p.cols }));
  check(st.n === 2 * st.cols, `two rows of them at most (${st.n})`);
  await shot(page, 'emoji-recent', { fullPage: false });
  await page.keyboard.press('Escape');
  await gone(page);
  // what an open costs once the list is here (logged, not a budget: other instances run beside this one)
  log('emoji picker, open to drawn, ms:', JSON.stringify(await page.evaluate(async () => {
    const { pickEmoji } = await import('/vendor/bx-emoji.js'), out = [];
    for (let i = 0; i < 5; i++) {
      const t = performance.now(), p = pickEmoji({ x: 600, y: 300 }), el = document.querySelector('bx-emoji-picker');
      await el.updateComplete; await el.updateComplete;
      el.shadowRoot.querySelector('.pop').getBoundingClientRect();
      out.push(+(performance.now() - t).toFixed(1));
      el.dismiss(); await p;
    }
    return out;
  })));

  // ---- 8. an org's screen: a refused save, a person who may not ----
  const org = (await api('PUT', '/screens/org', { org: 'devs', name: 'Pocket devs', mode: 'mobile', icon: '📦', tiles: [] })).id;
  await api('POST', '/users', { id: 'emo1', name: 'Emo One', role: 'user', password: 'emopass123', orgs: [{ org: 'devs', level: 'read' }] });
  await page.goto(`${URL}/xbin/mobile#${org}`);
  await page.locator(BTN).waitFor();
  await page.route('**/api/xbin/screens/org', (r) => (r.request().method() === 'PUT' ? r.fulfill({ status: 403, json: { error: 'only an admin of devs changes it' } }) : r.fallback()));
  await openPicker(page);
  await page.keyboard.type('rocket');
  await page.keyboard.press('Enter');
  await gone(page);
  await page.locator(`${ED} .bar .err-line`).waitFor();
  const said = await page.locator(`${ED} .bar .err-line`).textContent();
  check(/only an admin of devs/.test(said) && await onButton() === '📦', `a refused save says why, the screen keeps its emoji ("${said}")`);
  await page.unroute('**/api/xbin/screens/org');
  check(await page.locator(`bx-mobile-page .list .it[data-screen="${org}"] .emo`).textContent() === '📦', '/xbin/mobile\'s list draws it with the same class');
  const D = await login(browser, 'emo1', 'emopass123', { viewport: { width: 1600, height: 1000 } });
  await D.page.goto(`${URL}/xbin/mobile#${org}`);
  await D.page.locator(BTN).waitFor();
  check(await D.page.locator(BTN).isDisabled() && await D.page.locator(`${BTN} .emo`).textContent() === '📦', 'a person who may not change the screen sees its emoji and no way to change it');
  await closeCtx(D.ctx, D.page);
  await api('DELETE', '/users/emo1');

  // ---- 9. a phone ----
  const F = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 });
  await F.page.goto(`${URL}/xbin/mobile#epm`);
  await F.page.locator(BTN).waitFor();
  await F.page.locator(BTN).tap();
  await pkWait(F.page, (p) => !!p?.ready && p.drawn > 0, null, 'opens on the phone');
  await F.page.locator(`${PK} .pop`).evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)));
  const sheet = await F.page.locator(PK).evaluate((el) => {
    const r = el.shadowRoot.querySelector('.pop').getBoundingClientRect(), of = (s) => [...el.shadowRoot.querySelectorAll(s)].map((e) => e.getBoundingClientRect());
    return { full: r.left === 0 && r.right === innerWidth && Math.abs(r.bottom - innerHeight) < 1, h: Math.min(...of('.c, .cat, .q, .btn, .shead button').map((b) => b.height)), w: Math.min(...of('.c, .q, .btn, .shead button').map((b) => b.width)), wide: document.documentElement.scrollWidth <= innerWidth, title: el.shadowRoot.querySelector('.shead .t').textContent };
  });
  check(sheet.full && sheet.wide && sheet.title === 'Emoji for Pocket', `a sheet across the phone's foot, titled (${JSON.stringify(sheet)})`);
  check(sheet.h >= 40 && sheet.w >= 40, 'every target 40 px or more');
  check(await pk(F.page, (p) => p.focus) === 'panel', 'its keyboard waits for a tap on the search');
  await shot(F.page, 'emoji-phone', { fullPage: false });
  await F.page.locator(`${PK} .q`).tap();
  await F.page.keyboard.type('fire');
  await shot(F.page, 'emoji-phone-search', { fullPage: false });
  await F.page.locator(`${PK} .c`).first().tap();
  await gone(F.page);
  check(await F.page.locator(`${BTN} .emo`).textContent() === '🔥', 'a tap picks');
  await F.page.locator(BTN).tap();
  await pkWait(F.page, (p) => !!p?.ready, null, 'again');
  await F.page.touchscreen.tap(195, 60);
  await gone(F.page);
  check(await F.page.locator(`${BTN} .emo`).textContent() === '🔥', 'a tap over the sheet closes it');
  await closeCtx(F.ctx, F.page);

  // tidy
  await api('DELETE', '/screens/org', { id: org, org: 'devs' });
  await page.goto(`${URL}/`);
  await waitFor(page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'the shell' });
  await closeCtx(ctx, page);
  const back = await login(browser, 'admin', 'admin');
  await back.ctx.request.fetch(`${URL}/api/xbin/prefs/layout`, { method: 'PUT', data: was });
  await back.ctx.close();
  done();
}

module.exports = { emojiPicker };

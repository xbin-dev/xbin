// hack/ui-harness/passes/importmoved.js — a repository that moved (D297, as
// the review of 2026-12-07 left it: xbind follows a redirect to look, never
// to install unseen, and a record never keeps an address that redirects), on
// the real backend against ../gitremote.js, whose rename() answers a
// repository's old name with a 301 to the same request under the new one, as
// GitHub does. As admin:
//   a. Create a new tile → Import from git, the OLD address of a repository
//      renamed before anyone imported it typed: the card is where it is now,
//      its Repository row saying "<typed> answers at <new> now." in xbind's
//      own specs; the repository gets a commit before Import is pressed: the
//      act is refused (409 moved, the card's commit sent), the dialog looks
//      again by itself and says the repository changed since; Import once
//      more, and the record has the new address;
//   b. a tile imported before the rename, its wait none: the rename and a
//      commit at the new name; Check for updates says where it answers, the
//      Source section's box says the repository moved with one button,
//      Follow it there, the chip asks for a person — and nothing installs;
//      Follow it there: the record's address is the new one, and the commit
//      at the new name installs by itself;
//   c. another tile renamed, then its old name taken by someone else (a
//      fresh repository there): the box says the old address answers by
//      itself again, with Follow <new> and Stay with <old>; Stay: the move
//      is forgotten. A phone (390 px): both boxes and the create dialog's
//      line inside the screen.
// Screenshots r2-moved-* (IMPORT_SHOTS, else out/).
const os = require('os');
const path = require('path');
const { URL, login, privateHosts, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, closeTile, tileFrame, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]';
const SAME = { headers: { 'Sec-Fetch-Site': 'same-origin', 'Sec-Fetch-Mode': 'cors', 'Sec-Fetch-Dest': 'empty' } };
const MANIFEST = (t) => `{\n  "title": "${t}"\n}\n`;
const PAGE = (t, v) => `<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>${t}</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>${t} ${v}</h1>\n</body>\n</html>\n`;
const short = (c) => String(c || '').slice(0, 7);

const openCreate = (page) => sh(page, (t) => {
  const it = t.canvasMenuItems().find((i) => /^Create a new tile/.test(i.label || ''));
  const go = it?.items ? (it.items.find((x) => /me/.test(x.label)) || it.items[0]) : it;
  go?.action?.();
  return !!go;
});
async function importTab(page) {
  await openCreate(page);
  await waitSel(page, `${DLG} [role="tab"]`, { timeout: 15000 });
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
}
// the found card: [label, value, the line under it]
const cardOf = (page) => page.locator(`${IMP} [data-found]`).evaluate((c) => [...c.querySelectorAll('.kv > .k')].map((k) => {
  const v = k.nextElementSibling;
  return [k.textContent.trim(), (v.firstElementChild?.textContent || '').replace(/\s+/g, ' ').trim(), (v.querySelector('[data-sub]')?.textContent || '').replace(/\s+/g, ' ').trim()];
}));
// the Source section's test surface
const src = (page, tile, fn, arg) => fr(page, tile, (f, t, a) => new Function('s', 'arg', `return (${a.fn})(s, arg)`)(f.deploy.panel()?.source(), a.arg), { fn: fn.toString(), arg: arg ?? null });
const view = (page, tile) => src(page, tile, (s) => s?.view || null);
const row = (v, id) => v?.rows.find((r) => r.id === id) || null;
async function until(fn, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(150);
  }
}
// GET /imports?tile= → the tile's item, as xbind answers it
async function itemOf(request, tile) {
  const r = await request.get(`${URL}/api/xbin/imports?${new URLSearchParams({ tile })}`, SAME);
  const b = await r.json().catch(() => null);
  return (b?.items || []).find((i) => i.tile === tile) || null;
}
async function pageText(page, tile, reload = false) {
  const f = await tileFrame(page, tile, { timeout: 20000 });
  if (reload) await f.evaluate(() => location.reload()).catch(() => { });
  return until(async () => { const f2 = await tileFrame(page, tile); return (await f2.locator('h1').innerText({ timeout: 2000 })).trim(); }, 15000);
}
async function openSource(page, tile) {
  await openTile(page, tile);
  await fr(page, tile, (f) => f.open('deployments'));
  await fr(page, tile, (f) => { if (f.pop) f.setPop({ x: 760, y: 56, w: 640, h: 900 }); });
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, tile, { timeout: 20000, label: 'the Source section' });
  await settle(page);
}
const winShot = (page, tile, name) => ishot(page.locator(`bx-frame[src="${tile}"] .pop`).first(), name);
// what of the Source section reaches past a phone's screen
const overflow = (page, tile) => page.evaluate((t) => {
  const walk = (root, out) => { for (const el of root.querySelectorAll('*')) { const r = el.getBoundingClientRect(); if (r.width && r.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot, out); } return out; };
  const s = document.querySelector('bx-shell').testApi().frameFor(t)?.shadowRoot?.querySelector('bx-deployments')?.shadowRoot?.querySelector('bx-import-source');
  return s ? walk(s.shadowRoot, []) : ['no section'];
}, tile);

async function importMoved(browser) {
  const { check, done } = checker(`import-moved-${THEME}`);
  const remote = await gitRemote(path.join(process.env.TMPDIR || os.tmpdir(), `gitremote-moved-${THEME}-${process.pid}`));
  const stamp = Date.now().toString(36);
  let admin = null, phone = null, was = null, saved = null;
  try {
    // a: renamed before anyone imported it
    const cal = remote.repo('acme/cal');
    cal.commit({ 'calendar/xbin.json': MANIFEST('Calendar'), 'calendar/index.html': PAGE('Calendar', '1') }, 'Calendar 1');
    const OLD_CAL = `${cal.url}/calendar`;
    remote.rename('acme/cal', 'acme/cal-new');
    // b: imported, then renamed; c: imported, renamed, and the old name taken
    const board = remote.repo('acme/board');
    const b1 = board.commit({ 'board/xbin.json': MANIFEST('Board'), 'board/index.html': PAGE('Board', '1') }, 'Board 1');
    const notes = remote.repo('acme/notes');
    notes.commit({ 'xbin.json': MANIFEST('Notes'), 'index.html': PAGE('Notes', '1') }, 'Notes 1');

    admin = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    const { ctx, page } = admin;
    was = await privateHosts(ctx.request); // the repositories are on 127.0.0.1
    await openShell(page);
    await usePersonalScreen(page);
    saved = await sh(page, (t) => t.openTiles.map((o) => ({ ...o })));
    await sh(page, (t) => { t.setGeom(() => []); return t.flushSave(); });
    await settle(page);

    // a. the create dialog, the old address typed
    const looked = await (await ctx.request.get(`${URL}/api/xbin/imports/resolve?${new URLSearchParams({ source: OLD_CAL })}`, SAME)).json().catch(() => ({}));
    check(/\/acme\/cal-new\b/.test(looked.source?.url || '') && !!looked.movedFrom && /acme\/cal\b(?!-)/.test(looked.movedFrom),
      `the look-up follows the redirect: source is where it is, movedFrom what was typed (${looked.source?.spec} / ${looked.movedFrom})`);
    await importTab(page);
    const field = page.locator(`${IMP} #src`);
    await field.fill(OLD_CAL);
    await waitSel(page, `${IMP} [data-found]`, { timeout: 60000 });
    let card = await cardOf(page);
    const repoRow = card.find((r) => r[0] === 'Repository');
    check(/\/acme\/cal-new$/.test(repoRow?.[1] || ''), `the card is where the repository is now (${repoRow?.[1]})`);
    check(repoRow?.[2] === `${looked.movedFrom} answers at ${looked.source?.spec} now.`, `under Repository: "<typed> answers at <new> now." (${repoRow?.[2]})`);
    check((card.find((r) => r[0] === 'Version')?.[1] || '').startsWith(short(looked.version?.commit)), 'the version the look-up found');
    check(!/·/.test(await page.locator(`${IMP} [data-found]`).innerText()), 'no middle dot in the card');
    await ishot(page, `r2-moved-create-card-${THEME}`, { fullPage: false });
    const name = await page.locator(`${IMP} #nm`).inputValue();
    const A = `apps/${name}`;
    // the repository changes before Import: refused (the card's commit), looked at again, one line
    const c2 = cal.commit({ 'calendar/index.html': PAGE('Calendar', '2') }, 'Calendar 2');
    await field.press('Enter');
    const changed = await until(async () => {
      if (!(await page.locator(`${IMP} [data-changed]`).count())) return null;
      const v = (await cardOf(page)).find((r) => r[0] === 'Version')?.[1] || '';
      return v.startsWith(short(c2)) ? (await page.locator(`${IMP} [data-changed]`).innerText()).trim() : null;
    }, 60000);
    check(changed === 'The repository changed since you looked: the card shows what it names now. Import it again to import that.',
      `the repository changed since the look-up: the dialog looked again by itself and says so (${changed})`);
    check(!(await sh(page, (t, p) => t.isOpen(p), A)), 'and nothing was imported');
    await ishot(page, `r2-moved-create-changed-${THEME}`, { fullPage: false });
    await page.locator(`${IMP} button[data-act="import"]`).click();
    await waitFor(page, (t, p) => t.isOpen(p), A, { timeout: 90000, label: 'the imported tile on the screen' });
    const ia = await itemOf(ctx.request, A);
    check(/\/acme\/cal-new$/.test(ia?.import?.url || '') && /acme\/cal-new/.test(ia?.import?.spec || '') && ia?.import?.current?.commit === c2,
      `the import records where the repository is, and the commit shown (${ia?.import?.url}, ${ia?.import?.spec}, ${short(ia?.import?.current?.commit)})`);
    await waitFor(page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.view, A, { timeout: 20000, label: 'its Source section' });
    check((await view(page, A))?.kind !== 'moved', 'an import made at the new address has nothing moved about it');
    await fr(page, A, (f) => f.closeTerminal());
    await closeTile(page, A);

    // b. imported before the rename, its wait none
    const B = `apps/moved-board-${stamp}`;
    const madeB = await ctx.request.post(`${URL}/api/xbin/imports`, { data: { source: `${board.url}/board`, path: B } });
    check(madeB.ok(), `${B} imported (${madeB.status()})`);
    const own = await ctx.request.post(`${URL}/api/xbin/imports/settings`, { data: { tile: B, policy: { mode: 'auto', wait: '0s' } } });
    check(own.ok(), `its own setting: by themselves, no wait (${own.status()})`);
    const oldB = (await itemOf(ctx.request, B))?.import || {};
    remote.rename('acme/board', 'acme/board-new');
    const b2 = board.commit({ 'board/index.html': PAGE('Board', '2') }, 'Board 2');
    await openSource(page, B);
    await src(page, B, (s) => s.act('check'));
    const mv = await until(async () => { const v = await view(page, B); return v?.kind === 'moved' ? v : null; }, 30000);
    const itB = await itemOf(ctx.request, B);
    const to = itB?.state?.moved?.to || '';
    check(/acme\/board-new/.test(to) && itB?.state?.moved?.url === board.url && !itB.state.moved.again, `state.moved names where it answers (${JSON.stringify(itB?.state?.moved)})`);
    check(mv?.box?.title === 'The repository moved' && mv.box.text === `${oldB.spec} answers at ${to} now. Updates wait until you follow it there.`,
      `the box says the repository moved, and where (${mv?.box?.title}: ${mv?.box?.text})`);
    check(JSON.stringify(mv?.box?.actions) === JSON.stringify(['Follow it there']), `one button: Follow it there (${mv?.box?.actions})`);
    check((await src(page, B, (s) => s.said)) === `Checked: it answers at ${to} now.`, 'the line after the check');
    check((await fr(page, B, (f) => f.deploy.importChip))?.text === 'Repository moved', 'the chip asks for a person');
    check(!/·/.test(await src(page, B, (s) => s.text())), 'no middle dot in the section');
    await settle(page);
    await winShot(page, B, `r2-moved-source-box-${THEME}`);
    await sleep(3000); // a negative: with its wait none, Board 2 would be installing by now
    const still = await itemOf(ctx.request, B);
    check(still?.import?.current?.commit === b1 && row(await view(page, B), 'version')?.text === short(b1) && (await pageText(page, B)) === 'Board 1',
      `nothing installed from an address that redirects: main runs ${short(still?.import?.current?.commit)}`);
    await page.locator(`bx-frame[src="${B}"] bx-import-source [data-act="followMoved"]`).click();
    const followed = await until(async () => { const it = await itemOf(ctx.request, B); return it?.import?.url === board.url ? it : null; }, 30000);
    check(!!followed && followed.import.spec === to && (followed.import.movedFrom || []).includes(oldB.spec) && !followed.state?.moved,
      `Follow it there: the record's address is the new one, the old one remembered (${followed?.import?.url}, movedFrom ${JSON.stringify(followed?.import?.movedFrom)})`);
    check((await src(page, B, (s) => s.said)) === `Updates come from ${to} now.`, `the line after it (${await src(page, B, (s) => s.said)})`);
    const installed = await until(async () => { const v = await view(page, B); return row(v, 'version')?.text === short(b2) && v.kind === 'upToDate' ? v : null; }, 90000);
    check(!!installed && row(installed, 'repo')?.text.endsWith('/acme/board-new'), `the commit at the new name installs by itself (${row(installed || await view(page, B), 'version')?.text})`);
    const shown = await until(async () => ((await pageText(page, B)) === 'Board 2' ? 'auto' : null), 8000) || ((await pageText(page, B, true)) === 'Board 2' ? 'reload' : null);
    check(!!shown, `the page is the new version's (${shown})`);
    await settle(page);
    await winShot(page, B, `r2-moved-source-followed-${THEME}`);
    await fr(page, B, (f) => f.closeTerminal());
    await closeTile(page, B);

    // c. renamed, then the old name taken by someone else
    const N = `apps/moved-notes-${stamp}`;
    const madeN = await ctx.request.post(`${URL}/api/xbin/imports`, { data: { source: notes.url, path: N } });
    check(madeN.ok(), `${N} imported (${madeN.status()})`);
    const oldN = (await itemOf(ctx.request, N))?.import || {};
    remote.rename('acme/notes', 'acme/notes-new');
    await openSource(page, N);
    await src(page, N, (s) => s.act('check'));
    check(!!(await until(async () => ((await view(page, N))?.kind === 'moved' ? 1 : null), 30000)), 'the second tile: moved');
    phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    await openShell(phone.page);
    await usePersonalScreen(phone.page);
    await sh(phone.page, (t, p) => t.openTile(p), N);
    await waitSel(phone.page, `.card[data-path="${N}"] bx-frame`, { state: 'attached' });
    await fr(phone.page, N, (f) => f.open('deployments'));
    await waitFor(phone.page, (t, s) => t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view?.kind === 'moved', N, { timeout: 20000, label: 'the moved box on a phone' });
    await settle(phone.page);
    const wide1 = await overflow(phone.page, N);
    check(wide1.length === 0, `390 px: the moved box inside the screen (${wide1.slice(0, 4).join(', ')})`);
    await ishot(phone.page, `r2-moved-phone-390-box-${THEME}`, { fullPage: false });

    const other = remote.take('acme/notes');
    other.commit({ 'xbin.json': MANIFEST('Not your notes'), 'index.html': PAGE('Not your notes', '1') }, 'Someone else\'s notes');
    // checks within 30 s of the last share its answer unless an act changed the import since
    // (imports/check.go): a tile manager sets the tile's own wait meanwhile, so the next check asks again
    const waitN = await ctx.request.post(`${URL}/api/xbin/imports/settings`, { data: { tile: N, policy: { mode: 'auto', wait: '72h' } } });
    check(waitN.ok(), `a settings change while it is moved (${waitN.status()})`);
    await src(page, N, (s) => s.act('check'));
    const again = await until(async () => { const v = await view(page, N); return v?.kind === 'moved' && /answers by itself again/.test(v.box?.text || '') ? v : null; }, 30000);
    const itN = await itemOf(ctx.request, N), toN = itN?.state?.moved?.to || '';
    check(itN?.state?.moved?.again === true && /acme\/notes-new/.test(toN), `state.moved.again: the old address answers by itself (${JSON.stringify(itN?.state?.moved)})`);
    check(again?.box?.title === 'Its old address answers again' &&
      new RegExp(`^${oldN.spec.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} redirected to ${toN.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')} since \\d+ \\w+ and now answers by itself again: someone else may hold that name now\\. Look at the repository before updates resume\\.$`).test(again.box.text),
      `the box says the old address answers again, and that someone else may hold it (${again?.box?.title}: ${again?.box?.text})`);
    check(JSON.stringify(again?.box?.actions) === JSON.stringify([`Follow ${toN}`, `Stay with ${oldN.spec}`]), `two buttons: Follow <new>, Stay with <old> (${again?.box?.actions})`);
    check((await itemOf(ctx.request, N))?.import?.current?.commit === oldN.current?.commit, 'nothing installed from the name someone took');
    await settle(page);
    await winShot(page, N, `r2-moved-source-again-${THEME}`);
    await src(phone.page, N, (s) => s.refresh());
    await waitFor(phone.page, (t, s) => /answers by itself again/.test(t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view?.box?.text || ''), N, { timeout: 15000, label: 'the again box on a phone' });
    await settle(phone.page);
    const wide2 = await overflow(phone.page, N);
    check(wide2.length === 0, `390 px: the box and its two buttons inside the screen (${wide2.slice(0, 4).join(', ')})`);
    await ishot(phone.page, `r2-moved-phone-390-again-${THEME}`, { fullPage: false });
    await fr(phone.page, N, (f) => f.closeTerminal());

    // the create dialog's line on a phone (the cal repository still answers its old name with a redirect)
    await importTab(phone.page);
    await phone.page.locator(`${IMP} #src`).fill(OLD_CAL);
    await waitSel(phone.page, `${IMP} [data-found] [data-sub]`, { timeout: 60000 });
    const wide3 = await phone.page.locator(`${IMP} [data-found]`).evaluate((c) => [c, ...c.querySelectorAll('*')].filter((el) => { const r = el.getBoundingClientRect(); return r.width && r.right > innerWidth + 1; }).map((el) => el.tagName + '.' + el.className));
    check(wide3.length === 0, `390 px: the card and its line inside the screen (${wide3.slice(0, 4).join(', ')})`);
    await ishot(phone.page, `r2-moved-phone-390-create-${THEME}`, { fullPage: false });
    await phone.page.keyboard.press('Escape');

    // Stay with the old address: the move forgotten
    await page.locator(`bx-frame[src="${N}"] bx-import-source [data-act="stayMoved"]`).click();
    const stayed = await until(async () => { const it = await itemOf(ctx.request, N); return it && !it.state?.moved ? it : null; }, 30000);
    check(!!stayed && stayed.import.url === oldN.url, `Stay with ${oldN.spec}: the move is forgotten, the record unchanged (${stayed?.import?.url})`);
    const after = await until(async () => { const v = await view(page, N); return v && v.kind !== 'moved' ? v : null; }, 15000);
    check(!!after && (await src(page, N, (s) => s.said)) === `Staying with ${oldN.spec}: updates resume.`, `the box goes, and the line says so (${after?.kind}: ${await src(page, N, (s) => s.said)})`);
    await settle(page);
    await winShot(page, N, `r2-moved-source-stayed-${THEME}`);
    await fr(page, N, (f) => f.closeTerminal());
    await closeTile(page, N);
  } finally {
    if (phone) await closeCtx(phone.ctx, phone.page).catch(() => { });
    if (admin) {
      if (saved) await sh(admin.page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved).catch(() => { });
      if (was !== null) await privateHosts(admin.ctx.request, was).catch(() => { });
      await closeCtx(admin.ctx, admin.page).catch(() => { });
    }
    await remote.close();
  }
  done();
}

module.exports = { importMoved };

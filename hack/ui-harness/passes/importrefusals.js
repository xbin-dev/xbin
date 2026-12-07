// hack/ui-harness/passes/importrefusals.js — what the imports routes refuse
// since D293, as people meet it, on the real backend (a repository served by
// ../gitremote.js on 127.0.0.1, which is this server itself):
//   1. the routes that dial answer only a page's own request: a navigation
//      to GET /imports/resolve, and a cookie request that doesn't say it is
//      same-origin, are refused with their sentence; the Tile Manager's
//      "from git" look-up (GET /git/remote-info from a tile's frame) still
//      answers;
//   2. before an admin allows private hosts, a paste of that repository in
//      Create a new tile → Import from git says why, whole — for a person
//      that is all (desktop and 390 px); a workspace admin also reads where
//      the switch is, with a button that opens the admin console there;
//   3. the admin console opened at workspace → settings → Imported tiles:
//      the switch "Allow imports from private hosts" in view, off; turned on
//      (GET /workspace-settings says so); the same paste finds the tile;
//   4. a person who has asked xbind to look at repositories too often
//      (429): the dialog says xbind's sentence, that it looks again in N s,
//      and then finds the tile by itself, nothing typed;
//   5. an imported tile whose fetches fail (its host lists the version and
//      can't send it): the Source section's Fetching row says why and when
//      xbind tries again, the version waits no matter its policy; the host
//      mended, Update now installs it and the row goes.
// Screenshots sec-*: the refusal for a person, at 390 px, for an admin, the
// console's switch off and on, the 429, the failing fetch.
const os = require('os');
const path = require('path');
const { URL, login, privateHosts, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, closeTile, tileFrame, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]';
const PAGE = (v) => `<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>Tasks</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>Tasks ${v}</h1>\n</body>\n</html>\n`;
const LOOPBACK = /^127\.0\.0\.1 is this server itself\. Imports are fetched from public hosts: a workspace admin can allow private hosts for imports \(the workspace setting imports\.privateHosts\)\.$/;
const ADMIN_LINE = 'You can allow private hosts in the admin console, under workspace → settings → Imported tiles.';

async function until(fn, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(150);
  }
}
const openCreate = (page) => sh(page, (t) => {
  const it = t.canvasMenuItems().find((i) => /^Create a new tile/.test(i.label || ''));
  const go = it?.items ? (it.items.find((x) => /me/.test(x.label)) || it.items[0]) : it;
  go?.action?.();
  return !!go;
});
// the Import from git tab of Create a new tile, its field focused
async function importTab(page) {
  await openCreate(page);
  await waitSel(page, `${DLG} [role="tab"]`, { timeout: 15000 });
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
}
// paste(page, sel, text): the text into the field as a paste puts it (an input event of inputType insertFromPaste)
const paste = (page, sel, text) => page.locator(sel).evaluate((el, t) => {
  el.focus();
  el.value = t;
  el.dispatchEvent(new InputEvent('input', { inputType: 'insertFromPaste', data: t, bubbles: true, composed: true }));
}, text);
// what the dialog says under the field: the refusal's lines, then the lines after them
const saidUnder = (page) => page.locator(IMP).evaluate((el) => {
  const r = el.shadowRoot, t = (s) => (r.querySelector(s)?.textContent || '').replace(/\s+/g, ' ').trim();
  return { error: t('[data-lookup-error]'), retry: t('[data-retry]'), admin: t('[data-admin-line]').replace(/\s*Open the admin console there$/, ''),
    button: !!r.querySelector('[data-act="open-admin"]'), found: !!r.querySelector('[data-found]') };
});
// nothing in the dialog wider than the screen
const wider = (page) => page.evaluate(() => {
  const out = [], walk = (root) => { for (const el of root.querySelectorAll('*')) { const b = el.getBoundingClientRect(); if (b.width && b.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot); } };
  const d = document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-import-tile');
  if (d) walk(d.shadowRoot);
  return out;
});

async function importRefusals(browser) {
  const { check, done } = checker(`import-refusals-${THEME}`);
  const remote = await gitRemote(path.join(process.env.TMPDIR || os.tmpdir(), `gitremote-refusals-${THEME}-${process.pid}`));
  const TILE = `apps/imp-ref-${Date.now().toString(36)}`;
  let admin, person, was = null;
  try {
    const repo = remote.repo('acme/tiles');
    repo.commit({ 'tasks/xbin.json': '{\n  "title": "Tasks"\n}\n', 'tasks/index.html': PAGE('1.0.0') }, 'Tasks 1.0.0');
    repo.tag('tasks-v1.0.0');
    const SOURCE = `${repo.url}/tasks`;
    const RESOLVE = `${URL}/api/xbin/imports/resolve?source=${encodeURIComponent(SOURCE)}`;

    admin = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    was = await privateHosts(admin.ctx.request, false);
    const settings = async () => (await (await admin.ctx.request.get(`${URL}/api/xbin/workspace-settings`)).json()).imports || {};
    check(!('privateHosts' in await settings()), 'GET /workspace-settings shows no privateHosts while it is off');

    // 1. a page's own request, and nothing else
    const nav = await admin.page.goto(RESOLVE);
    const navBody = await nav.json().catch(() => ({}));
    check(nav.status() === 403 && navBody.refusal === 'not-a-page-request' && /^This look-up makes xbind dial a repository, so it answers only this workspace's own pages and tools with a credential of their own: not a link, a typed address or a redirect\./.test(navBody.error || ''),
      `a navigation to the look-up is refused (${nav.status()}: ${navBody.error})`);
    const bare = await admin.ctx.request.get(RESOLVE);
    const bareBody = await bare.json().catch(() => ({}));
    check(bare.status() === 403 && /doesn't say where its requests come from/.test(bareBody.error || ''), `a cookie request that says nothing of where it comes from is refused (${bare.status()}: ${bareBody.error})`);
    check(remote.requests.length === 0, 'nothing reached the repository');
    await openShell(admin.page);
    await usePersonalScreen(admin.page);
    const saved = await sh(admin.page, (t) => t.openTiles.map((o) => ({ ...o })));
    await sh(admin.page, (t) => { t.setGeom(() => []); return t.flushSave(); });
    await settle(admin.page);
    // the Tile Manager's from-git look-up: GET /git/remote-info from a tile's frame (a route kept as it was: no private-host rule)
    await openTile(admin.page, 'tiles/manager');
    const mgr = await tileFrame(admin.page, 'tiles/manager');
    // (the tabs are wired by the page's module script, which runs after its
    // buttons are there: a click before it lands on nothing)
    await mgr.waitForFunction(() => typeof document.querySelector('.tabs button[data-tab="git"]')?.onclick === 'function');
    await mgr.locator('.tabs button[data-tab="git"]').click();
    await mgr.locator('#git-url').fill(repo.url);
    await mgr.locator('#git-check').click();
    const opts = await until(async () => { const o = await mgr.locator('#git-ref option').allTextContents(); return o.length ? o : null; }, 30000);
    check(!!opts && opts[0] === 'main (default branch)' && opts.includes('tasks-v1.0.0'), `the Tile Manager's look-up from its frame answers (${JSON.stringify(opts) || await mgr.locator('#git-info').innerText().catch(() => '')})`);
    await closeTile(admin.page, 'tiles/manager');
    const dialed = remote.requests.length; // the Tile Manager's look-up reached it; nothing after this may

    // 2. a person pastes a repository on this server: why not, whole, and nothing more
    person = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 1000 } });
    await openShell(person.page);
    await usePersonalScreen(person.page);
    await importTab(person.page);
    await paste(person.page, `${IMP} #src`, SOURCE);
    let u = await until(async () => { const x = await saidUnder(person.page); return x.error ? x : null; }, 20000);
    check(LOOPBACK.test(u?.error || ''), `a person reads xbind's sentence, whole (${u?.error})`);
    check(u && !u.admin && !u.button, 'and nothing about a switch: they can\'t turn it on');
    check(await person.page.locator(`${IMP} button[data-act="import"]`).isDisabled(), 'Import is not offered');
    await ishot(person.page, `sec-private-host-person-${THEME}`, { fullPage: false });
    await person.page.keyboard.press('Escape');
    const phone = await login(browser, 'dev1', 'devpass123', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    await openShell(phone.page);
    await usePersonalScreen(phone.page);
    await importTab(phone.page);
    await paste(phone.page, `${IMP} #src`, SOURCE);
    u = await until(async () => { const x = await saidUnder(phone.page); return x.error ? x : null; }, 20000);
    check(LOOPBACK.test(u?.error || ''), 'at 390 px: the whole sentence');
    const wide = await wider(phone.page);
    check(wide.length === 0, `at 390 px nothing of the dialog is wider than the screen (${wide.slice(0, 4).join(', ')})`);
    await ishot(phone.page, `sec-private-host-phone-390-${THEME}`, { fullPage: false });
    await closeCtx(phone.ctx, phone.page);
    check(remote.requests.length === dialed, `nothing reached the repository: refused before anything is dialed (${remote.requests.length - dialed} requests)`);

    // 2b. a workspace admin: the same sentence, where the switch is, and a button to it
    await importTab(admin.page);
    await paste(admin.page, `${IMP} #src`, SOURCE);
    u = await until(async () => { const x = await saidUnder(admin.page); return x.error ? x : null; }, 20000);
    check(LOOPBACK.test(u?.error || ''), `an admin reads the same sentence (${u?.error})`);
    check(u?.admin === ADMIN_LINE && u.button, `…and one line more, where the switch is, with a button to it (${u?.admin})`);
    await ishot(admin.page, `sec-private-host-admin-${THEME}`, { fullPage: false });

    // 3. the button: the admin console at Imported tiles, the switch in view; on
    await admin.page.locator(`${IMP} [data-act="open-admin"]`).click();
    await waitFor(admin.page, (t) => !document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile') && t.isOpen('tiles/admin'), null, { timeout: 15000, label: 'the dialog gone, the admin console open' });
    // the console's window large enough to look at
    await sh(admin.page, (t) => { t.setGeom((tiles) => tiles.map((o) => (o.path === 'tiles/admin' ? { ...o, x: 0, y: 0, w: 960, h: 720 } : o))); });
    await settle(admin.page);
    const con = await tileFrame(admin.page, 'tiles/admin');
    const sw = con.locator('bx-admin-imports [data-private-hosts]');
    await sw.waitFor({ timeout: 20000 });
    check(/#settings\/imports$/.test(con.url()), `the console opened at workspace → settings → Imported tiles (${con.url().replace(/^.*\/c\//, '/c/')})`);
    check(!(await sw.isChecked()), 'the switch: off');
    const placed = await until(async () => (await sw.evaluate((el) => { const b = el.getBoundingClientRect(); return el.getRootNode().activeElement === el && b.top >= 0 && b.bottom <= innerHeight; })) || null, 10000);
    check(!!placed, 'the switch is in view, and has the focus');
    const says = (await con.locator('bx-admin-imports #ph-says').innerText()).trim();
    check(says === 'When on, anyone who may import a tile can reach repositories on this server\'s own network (loopback, 10.x, 192.168.x and the like); it is off by default.', `its sentence (${says})`);
    check((await con.locator('bx-admin-imports label.sw').innerText()).trim() === 'Allow imports from private hosts', 'its label');
    await settle(admin.page);
    await ishot(admin.page, `sec-admin-private-hosts-off-${THEME}`, { fullPage: false });
    await sw.check();
    const on = await until(async () => ((await settings()).privateHosts === true ? 1 : null), 10000);
    check(!!on, 'turned on: GET /workspace-settings says privateHosts true');
    await until(async () => ((await sw.isChecked()) && !(await sw.isDisabled()) ? 1 : null), 10000);
    check(await sw.isChecked(), 'the switch reads on after the console read the settings again');
    await ishot(admin.page, `sec-admin-private-hosts-on-${THEME}`, { fullPage: false });
    await closeTile(admin.page, 'tiles/admin');
    await importTab(admin.page);
    await paste(admin.page, `${IMP} #src`, SOURCE);
    check(!!(await until(async () => ((await saidUnder(admin.page)).found ? 1 : null), 60000)), 'the same paste now finds the tile');
    await admin.page.keyboard.press('Escape');

    // 4. a person who asked too often: xbind's sentence, when it looks again, and then the tile, nothing typed
    await importTab(person.page);
    const hdr = { headers: { 'Sec-Fetch-Site': 'same-origin', 'Sec-Fetch-Mode': 'cors', 'Sec-Fetch-Dest': 'empty' } };
    let limited = null;
    for (let i = 0; i < 30 && !limited; i++) {
      const r = await person.ctx.request.get(RESOLVE, hdr);
      if (r.status() !== 429) continue;
      const b = await r.json();
      if (b.retryAfter >= 2) limited = b;
      else await sleep(b.retryAfter * 1000); // at the edge of a refill: spend that one too
    }
    check(limited?.refusal === 'rate-limited' && /^You have asked xbind to look at repositories 12 times in a row, and it looks at one more every 5 seconds: try again in \d+ s\.$/.test(limited.error),
      `the person's look-ups spent: 429 (${limited?.error})`);
    await paste(person.page, `${IMP} #src`, SOURCE);
    u = await until(async () => { const x = await saidUnder(person.page); return x.error ? x : null; }, 10000);
    check(/^You have asked xbind to look at repositories 12 times in a row/.test(u?.error || '') && /^xbind looks again in \d s\.$/.test(u?.retry || ''), `the dialog says so, and when it looks again (${u?.error} / ${u?.retry})`);
    await ishot(person.page, `sec-rate-limited-${THEME}`, { fullPage: false });
    const back = await until(async () => ((await saidUnder(person.page)).found ? 1 : null), 30000);
    check(!!back, 'then it looks again by itself and finds the tile');
    await person.page.keyboard.press('Escape');
    await closeCtx(person.ctx, person.page);
    person = null;

    // 5. an imported tile whose fetches fail
    const made = await admin.ctx.request.post(`${URL}/api/xbin/imports`, { data: { source: SOURCE, path: TILE } });
    check(made.ok(), `${TILE} imported (${made.status()})`);
    const v2 = repo.commit({ 'tasks/index.html': PAGE('1.1.0') }, 'Tasks 1.1.0');
    repo.tag('tasks-v1.1.0');
    const mend = repo.breakFetch(v2);
    const sel = `bx-frame[src="${TILE}"]`;
    const src = (fn) => fr(admin.page, TILE, (f, t, a) => new Function('s', `return (${a})(s)`)(f.deploy.panel()?.source()), fn.toString());
    const row = (v, id) => v?.rows.find((r) => r.id === id) || null;
    await openTile(admin.page, TILE);
    await fr(admin.page, TILE, (f) => f.open('deployments'));
    await fr(admin.page, TILE, (f) => { if (f.pop) f.setPop({ x: 40, y: 64, w: 900, h: 800 }); });
    await waitFor(admin.page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 20000, label: 'the Source section' });
    await src((s) => s.act('check'));
    const failing = await until(async () => { const v = await src((s) => s.view); return row(v, 'fetch') ? v : null; }, 60000);
    const fetchRow = row(failing, 'fetch');
    check(/^xbind couldn't fetch this repository: .+\.$/.test(fetchRow?.text || '') && !/remote:/.test(fetchRow?.text || ''), `the Fetching row says why, in xbind's words (${fetchRow?.text})`);
    check(/^It tries again in (1 hour|60 minutes|59 minutes)\.$/.test(fetchRow?.sub || ''), `…and when xbind tries again (${fetchRow?.sub})`);
    check(failing?.kind === 'available' && /It installs by itself in (1 hour|60 minutes|59 minutes)\.$/.test(failing.box?.text || ''), `the version waits for that, not "Installing" (${failing?.kind}: ${failing?.box?.text})`);
    check(row(failing, 'version')?.text === 'tasks-v1.0.0', 'main still runs tasks-v1.0.0');
    await settle(admin.page);
    await ishot(admin.page.locator(`${sel} .pop`).first(), `sec-fetch-failing-${THEME}`);
    mend();
    await src((s) => s.act('update'));
    const mended = await until(async () => { const v = await src((s) => s.view); return row(v, 'version')?.text === 'tasks-v1.1.0' && !row(v, 'fetch') ? v : null; }, 90000);
    check(!!mended, 'the host mended, Update now installs it, and the Fetching row is gone');
    await fr(admin.page, TILE, (f) => f.closeTerminal());
    await closeTile(admin.page, TILE);
    await sh(admin.page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved);
  } finally {
    if (person) await closeCtx(person.ctx, person.page).catch(() => { });
    if (admin) {
      await privateHosts(admin.ctx.request, was ?? false).catch(() => { });
      await closeCtx(admin.ctx, admin.page).catch(() => { });
    }
    await remote.close();
  }
  done();
}

module.exports = { importRefusals };

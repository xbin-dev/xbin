// hack/ui-harness/passes/importrefusals.js — what the imports routes refuse
// since D293 and D295, as people meet it, on the real backend (a repository
// served by ../gitremote.js on 127.0.0.1, which is this server itself; no
// host is allowed when the pass starts):
//   1. the routes that dial answer only a page's own request: a navigation
//      to GET /imports/resolve, and a cookie request that doesn't say it is
//      same-origin, are refused with their sentence; the Tile Manager's
//      "from git" look-up (GET /git/remote-info from a tile's frame) of that
//      repository is refused too (D295: the older routes follow the host
//      rule), its sentence whole in the tile, nothing dialed;
//   2. a paste of that repository in Create a new tile → Import from git
//      says why, whole — for a person that is all (desktop and 390 px); a
//      workspace admin also gets one button, Allow imports from 127.0.0.1;
//   3. the button: the host on the workspace's list (GET /workspace-settings
//      says so) and the dialog looks again by itself and finds the tile, one
//      click; the Tile Manager's look-up answers now;
//   3b. the admin console's Imported tiles: the list (127.0.0.1, Remove),
//      the Add field (a name added and taken off again; a host with a port
//      refused with xbind's sentence under the field) and "Allow every
//      private host" under it, off, each with its sentence; at 390 px
//      nothing is wider than the window;
//   3c. http:// to a public-looking name (git.example.invalid, a reserved
//      name nothing resolves: no host is contacted) is refused with the
//      https address to use, and no button, an admin's or anyone's;
//   4. a person who has asked xbind to look at repositories too often
//      (429): the dialog says xbind's sentence, that it looks again in N s,
//      and then finds the tile by itself, nothing typed;
//   5. an imported tile whose fetches fail (its host lists the version and
//      can't send it): the Source section's Fetching row says why and when
//      xbind tries again, the version waits no matter its policy; the host
//      mended, Update now installs it and the row goes.
// Screenshots r2-reach-*: the refusal for a person, at 390 px, for an admin
// with the button, the tile found after it, the Tile Manager's refusal, the
// console's list (and at 390 px), the http refusal, the 429, the failing fetch.
const os = require('os');
const path = require('path');
const { URL, login, privateHosts, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, closeTile, tileFrame, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]';
const PAGE = (v) => `<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>Tasks</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>Tasks ${v}</h1>\n</body>\n</html>\n`;
const LOOPBACK = /^127\.0\.0\.1 is this server itself\. Imports are fetched from public hosts: a workspace admin can allow imports from 127\.0\.0\.1 \(the workspace setting imports\.allowHosts\)\.$/;
const HTTP_NAME = 'http://git.example.invalid/acme/tiles'; // reserved: never resolves, so nothing is contacted (no test resolver in xbind)
const HTTP_SAYS = 'http://git.example.invalid/acme/tiles isn\'t encrypted: anyone on the way to git.example.invalid could swap the code xbind then runs. Use https://git.example.invalid/acme/tiles, or a workspace admin can allow git.example.invalid as it is (the workspace setting imports.allowHosts).';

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
  return { error: t('[data-lookup-error]'), retry: t('[data-retry]'), admin: t('[data-admin-line]'), allow: t('[data-act="allow-host"]'),
    allowHost: r.querySelector('[data-allow-host]')?.getAttribute('data-allow-host') || '', found: !!r.querySelector('[data-found]') };
});
// the hosts imports may reach, as an admin reads them; set (an admin's request) → the list it had
const hostsOf = async (request) => (await (await request.get(`${URL}/api/xbin/workspace-settings`)).json().catch(() => null))?.imports?.allowHosts || [];
async function setHosts(request, list) {
  const was = await hostsOf(request);
  const r = await request.put(`${URL}/api/xbin/workspace-settings`, { data: { imports: { allowHosts: list } } });
  if (!r.ok()) throw new Error(`PUT /workspace-settings imports.allowHosts: ${r.status()} ${await r.text()}`);
  return was;
}
// in the admin console's frame: the elements of its Imported tiles section wider than the window
const widerIn = (frame) => frame.evaluate(() => {
  const out = [], walk = (root) => { for (const el of root.querySelectorAll('*')) { const b = el.getBoundingClientRect(); if (b.width && b.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot); } };
  const find = (root) => { const hit = root.querySelector('bx-admin-imports'); if (hit) return hit; for (const el of root.querySelectorAll('*')) { const f = el.shadowRoot && find(el.shadowRoot); if (f) return f; } return null; };
  const sec = find(document);
  if (sec?.shadowRoot) walk(sec.shadowRoot);
  return { out, width: innerWidth, found: !!sec };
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
  let admin, person, was = null, wasHosts = null;
  try {
    const repo = remote.repo('acme/tiles');
    repo.commit({ 'tasks/xbin.json': '{\n  "title": "Tasks"\n}\n', 'tasks/index.html': PAGE('1.0.0') }, 'Tasks 1.0.0');
    repo.tag('tasks-v1.0.0');
    const SOURCE = `${repo.url}/tasks`;
    const RESOLVE = `${URL}/api/xbin/imports/resolve?source=${encodeURIComponent(SOURCE)}`;

    admin = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    was = await privateHosts(admin.ctx.request, false);
    wasHosts = await setHosts(admin.ctx.request, []);
    const settings = async () => (await (await admin.ctx.request.get(`${URL}/api/xbin/workspace-settings`)).json()).imports || {};
    const none = await settings();
    check(!('privateHosts' in none) && !('allowHosts' in none), `GET /workspace-settings shows neither privateHosts nor allowHosts while no host is allowed (${JSON.stringify(none)})`);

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
    // the Tile Manager's from-git look-up: GET /git/remote-info from a tile's frame — the host rule too (D295)
    await openTile(admin.page, 'tiles/manager');
    const mgr = await tileFrame(admin.page, 'tiles/manager');
    // (the tabs are wired by the page's module script, which runs after its
    // buttons are there: a click before it lands on nothing)
    await mgr.waitForLoadState('load');
    await mgr.waitForFunction(() => typeof document.querySelector('.tabs button[data-tab="git"]')?.onclick === 'function');
    await mgr.locator('.tabs button[data-tab="git"]').click();
    const mgrLook = async () => {
      await mgr.locator('#git-url').fill(repo.url);
      await mgr.locator('#git-check').click();
      return until(async () => {
        const o = await mgr.locator('#git-ref option').allTextContents();
        if (o.length) return { opts: o };
        const e = (await mgr.locator('#git-info .msg.err').innerText().catch(() => '')).trim();
        return e ? { error: e } : null;
      }, 30000);
    };
    const refused = await mgrLook();
    check(LOOPBACK.test(refused?.error || ''), `the Tile Manager's look-up says why, the sentence whole (${refused?.error || JSON.stringify(refused)})`);
    await settle(admin.page);
    await ishot(admin.page, `r2-reach-manager-refused-${THEME}`, { fullPage: false });
    await closeTile(admin.page, 'tiles/manager');
    check(remote.requests.length === 0, `nothing reached the repository (${remote.requests.length} requests)`);
    const dialed = remote.requests.length;

    // 2. a person pastes a repository on this server: why not, whole, and nothing more
    person = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 1000 } });
    await openShell(person.page);
    await usePersonalScreen(person.page);
    await importTab(person.page);
    await paste(person.page, `${IMP} #src`, SOURCE);
    let u = await until(async () => { const x = await saidUnder(person.page); return x.error ? x : null; }, 20000);
    check(LOOPBACK.test(u?.error || ''), `a person reads xbind's sentence, whole (${u?.error})`);
    check(u && !u.admin && !u.allow, `and no button, no line: they can't allow it (${JSON.stringify(u)})`);
    check(await person.page.locator(`${IMP} button[data-act="import"]`).isDisabled(), 'Import is not offered');
    await ishot(person.page, `r2-reach-private-host-person-${THEME}`, { fullPage: false });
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
    await ishot(phone.page, `r2-reach-private-host-phone-390-${THEME}`, { fullPage: false });
    await closeCtx(phone.ctx, phone.page);
    check(remote.requests.length === dialed, `nothing reached the repository: refused before anything is dialed (${remote.requests.length - dialed} requests)`);

    // 2b. a workspace admin: the same sentence, and one button that allows the host
    await importTab(admin.page);
    await paste(admin.page, `${IMP} #src`, SOURCE);
    u = await until(async () => { const x = await saidUnder(admin.page); return x.error ? x : null; }, 20000);
    check(LOOPBACK.test(u?.error || ''), `an admin reads the same sentence (${u?.error})`);
    check(u?.allow === 'Allow imports from 127.0.0.1' && u.allowHost === '127.0.0.1' && !u.admin, `…and one button, Allow imports from 127.0.0.1, nothing else (${JSON.stringify(u)})`);
    await ishot(admin.page, `r2-reach-private-host-admin-${THEME}`, { fullPage: false });

    // 3. the button: the host on the list, and the dialog looks again by itself and finds the tile
    await admin.page.locator(`${IMP} [data-act="allow-host"]`).click();
    const listed = await until(async () => { const h = (await settings()).allowHosts; return h?.includes('127.0.0.1') ? h : null; }, 10000);
    check(JSON.stringify(listed) === '["127.0.0.1"]', `one click: GET /workspace-settings lists 127.0.0.1 (${JSON.stringify(listed)})`);
    check(!(await settings()).privateHosts, '…and nothing else: every private host stays off');
    const foundAfter = await until(async () => ((await saidUnder(admin.page)).found ? 1 : null), 60000);
    check(!!foundAfter, 'the dialog looked again by itself and found the tile: nothing typed, nothing pasted again');
    await ishot(admin.page, `r2-reach-allowed-found-${THEME}`, { fullPage: false });
    await admin.page.keyboard.press('Escape');
    await openTile(admin.page, 'tiles/manager');
    const mgr2 = await tileFrame(admin.page, 'tiles/manager');
    await mgr2.waitForLoadState('load');
    await mgr2.locator('.tabs button[data-tab="git"]').click();
    await mgr2.locator('#git-url').fill(repo.url);
    await mgr2.locator('#git-check').click();
    const opts = await until(async () => { const o = await mgr2.locator('#git-ref option').allTextContents(); return o.length ? o : null; }, 30000);
    check(!!opts && opts[0] === 'main (default branch)' && opts.includes('tasks-v1.0.0'), `the Tile Manager's look-up answers now (${JSON.stringify(opts)})`);
    await closeTile(admin.page, 'tiles/manager');

    // 3b. the admin console's list, Add and Remove, and the switch under it
    const openConsole = async (page, w) => {
      await page.evaluate(() => window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: 'tiles/admin', at: 'settings/imports' } })));
      await waitFor(page, (t) => t.isOpen('tiles/admin'), null, { timeout: 15000, label: 'the admin console open' });
      await sh(page, (t, wd) => { t.setGeom((tiles) => tiles.map((o) => (o.path === 'tiles/admin' ? { ...o, x: 0, y: 0, w: wd, h: 760 } : o))); }, w);
      await settle(page);
      const f = await tileFrame(page, 'tiles/admin');
      await f.locator('bx-admin-imports [data-imports-hosts]').waitFor({ timeout: 20000 });
      return f;
    };
    const con = await openConsole(admin.page, 960);
    const H = (sel) => con.locator(`bx-admin-imports [data-imports-hosts] ${sel}`);
    const rows = async () => (await H('li[data-host] .mono').allTextContents()).map((x) => x.trim());
    const title = (await H('h4').textContent()).trim();
    check(title === 'Private hosts imports may reach', `the list's title (${title})`);
    check(JSON.stringify(await rows()) === '["127.0.0.1"]', `the list: 127.0.0.1, added by the dialog's button (${JSON.stringify(await rows())})`);
    check(await H('li[data-host="127.0.0.1"] [data-act="remove-host"]').isVisible(), '…with Remove');
    const hostSays = (await H('#ah-says').innerText()).trim();
    check(hostSays === 'Anyone who may import a tile can import from the hosts listed here, even when one is this server or inside its network, and over http or git:// too. An address or a range allows repositories typed with an address in it, never a name that resolves there: list a name by its name.', `its sentence (${hostSays})`);
    const sw = H('[data-private-hosts]');
    check((await H('label.sw').innerText()).trim() === 'Allow every private host' && !(await sw.isChecked()), 'under it, "Allow every private host", off');
    const swSays = (await H('#ph-says').innerText()).trim();
    check(swSays === 'When on, anyone who may import a tile can reach repositories on this server\'s own network (loopback, 10.x, 192.168.x and the like); it is off by default.', `its sentence (${swSays})`);
    const dots = await con.locator('bx-admin-imports [data-imports-hosts]').evaluate((el) => (el.textContent || '').includes('·'));
    check(!dots, 'no middle dot in the list\'s card');
    await H('[data-host-field]').fill('git.lan.example');
    await H('[data-act="add-host"]').click();
    const two = await until(async () => { const r = await rows(); return r.length === 2 ? r : null; }, 10000);
    check(JSON.stringify(two) === '["127.0.0.1","git.lan.example"]', `Add: git.lan.example on the list (${JSON.stringify(two)})`);
    check(JSON.stringify((await settings()).allowHosts) === '["127.0.0.1","git.lan.example"]', '…and on the workspace\'s');
    await H('[data-host-field]').fill('git.lan.example:22');
    await H('[data-act="add-host"]').click();
    const bad = await until(async () => (await H('[data-host-error]').innerText().catch(() => '')).trim() || null, 10000);
    check(/^"git\.lan\.example:22" names a port: name the host alone \(git\.lan\.example\); it is allowed on every port$/.test(bad || ''), `a host with a port: xbind's sentence under the field (${bad})`);
    await settle(admin.page);
    await ishot(admin.page, `r2-reach-console-hosts-${THEME}`, { fullPage: false });
    await H('li[data-host="git.lan.example"] [data-act="remove-host"]').click();
    const one = await until(async () => { const r = await rows(); return r.length === 1 ? r : null; }, 10000);
    check(JSON.stringify(one) === '["127.0.0.1"]', `Remove: git.lan.example gone (${JSON.stringify(one)})`);
    await closeTile(admin.page, 'tiles/admin');
    // 390 px wide: the list, its field and the switch inside the window
    const con390 = await openConsole(admin.page, 390);
    await settle(admin.page);
    const wideCon = await widerIn(con390);
    check(wideCon.found && wideCon.width <= 400 && wideCon.out.length === 0, `the console about 390 px wide (${wideCon.width}): nothing of Imported tiles wider than its window (${wideCon.out.slice(0, 4).join(', ')})`);
    await con390.locator('bx-admin-imports [data-imports-hosts]').scrollIntoViewIfNeeded();
    await settle(admin.page);
    await ishot(admin.page, `r2-reach-console-hosts-390-${THEME}`, { fullPage: false });
    await closeTile(admin.page, 'tiles/admin');

    // 3c. http to a public-looking name: refused for the transport, with the https address; no button, even an admin's
    await importTab(admin.page);
    await paste(admin.page, `${IMP} #src`, HTTP_NAME);
    u = await until(async () => { const x = await saidUnder(admin.page); return x.error ? x : null; }, 20000);
    check(u?.error === HTTP_SAYS, `http:// to a host that isn't allowed: why, and the https address to use (${u?.error})`);
    check(u && !u.allow && !u.admin, 'no button for it: an admin allows such a host in the console, not with one click');
    await ishot(admin.page, `r2-reach-http-refused-${THEME}`, { fullPage: false });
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
    await ishot(person.page, `r2-reach-rate-limited-${THEME}`, { fullPage: false });
    const back = await until(async () => ((await saidUnder(person.page)).found ? 1 : null), 30000);
    check(!!back, 'then it looks again by itself and finds the tile');
    await person.page.keyboard.press('Escape');
    await closeCtx(person.ctx, person.page);
    person = null;

    // 5. an imported tile whose fetches fail
    // (its own policy installs at once: the workspace's default waits a day since D294, and a version that waits fetches nothing)
    const made = await admin.ctx.request.post(`${URL}/api/xbin/imports`, { data: { source: SOURCE, path: TILE, policy: { mode: 'auto', wait: '0s' } } });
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
    // when it tries again is the earlier of an hour after the failure and the tile's own daily instant (imports.RetryAt),
    // so the words depend on the time of day: "in 1 hour" for 23 hours of it, fewer minutes in the hour before that
    // instant. The pass reads the instant from xbind and holds the row to it, whatever the hour it runs at.
    const held = await (await admin.ctx.request.get(`${URL}/api/xbin/imports?tile=${encodeURIComponent(TILE)}`)).json().catch(() => null);
    const left = (Date.parse(held?.items?.[0]?.state?.fetch?.next || '') - Date.now()) / 60000;
    const inWords = (m) => (m < 1 ? 'in a moment' : m < 60 ? `in ${m} minute${m === 1 ? '' : 's'}` : 'in 1 hour'); // (import-model.js inTime, under 90 minutes)
    const may = new Set([-1, 0, 1].map((d) => inWords(Math.round(left) + d))); // (the view was drawn a moment before this read)
    const when = (/^It tries again (.+)\.$/.exec(fetchRow?.sub || '') || [])[1] || '';
    check(left > -1 && left <= 60.2 && may.has(when), `…and when xbind tries again: within the hour, the instant its state holds (${fetchRow?.sub}; ${Number.isFinite(left) ? left.toFixed(1) : '?'} min away)`);
    check(failing?.kind === 'available' && !!when && (failing.box?.text || '').endsWith(`It installs by itself ${when}.`), `the version waits for that, not "Installing" (${failing?.kind}: ${failing?.box?.text})`);
    check(row(failing, 'version')?.text === 'tasks-v1.0.0', 'main still runs tasks-v1.0.0');
    await settle(admin.page);
    await ishot(admin.page.locator(`${sel} .pop`).first(), `r2-reach-fetch-failing-${THEME}`);
    mend();
    await src((s) => s.act('update'));
    const mended = await until(async () => { const v = await src((s) => s.view); return row(v, 'version')?.text === 'tasks-v1.1.0' && !row(v, 'fetch') ? v : null; }, 90000);
    check(!!mended, 'the host mended, Update now installs it, and the Fetching row is gone');

    // 6. the host taken off the list: a check fails, and the Source section gives the admin the same one click
    await setHosts(admin.ctx.request, []);
    await src((s) => s.act('check'));
    const off = await until(async () => { const v = await src((s) => s.view); return v?.box?.allow ? v : null; }, 30000);
    check(off?.kind === 'checkFailed' && off.box.allow === '127.0.0.1' && LOOPBACK.test((off.box.text.match(/: (127\.0\.0\.1 is .*)\. Next try/) || [])[1] + '.'),
      `the failed check says why, and the admin gets Allow imports from 127.0.0.1 (${off?.kind}: ${off?.box?.text} / ${off?.box?.allow})`);
    await settle(admin.page);
    await ishot(admin.page.locator(`${sel} .pop`).first(), `r2-reach-source-allow-${THEME}`);
    await admin.page.locator(`${sel} bx-import-source [data-act="allow-host"]`).click();
    const back2 = await until(async () => { const v = await src((s) => s.view); return v && v.kind !== 'checkFailed' ? v : null; }, 30000);
    check(!!back2 && JSON.stringify((await settings()).allowHosts) === '["127.0.0.1"]', `one click: the host on the list again, and the check that followed went through (${back2?.kind})`);
    await fr(admin.page, TILE, (f) => f.closeTerminal());
    await closeTile(admin.page, TILE);
    await sh(admin.page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved);
  } finally {
    if (person) await closeCtx(person.ctx, person.page).catch(() => { });
    if (admin) {
      await privateHosts(admin.ctx.request, was ?? false).catch(() => { });
      if (wasHosts) await setHosts(admin.ctx.request, wasHosts).catch(() => { });
      await closeCtx(admin.ctx, admin.page).catch(() => { });
    }
    await remote.close();
  }
  done();
}

module.exports = { importRefusals };

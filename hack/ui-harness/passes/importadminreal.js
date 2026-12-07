// hack/ui-harness/passes/importadminreal.js — the imported tiles' update
// policy, from the workspace's defaults to one tile's own (D289, D290, ui.md
// §B2, §C) on the real backend, the repository served by ../gitremote.js.
// As admin:
//   1. the admin console's Imported tiles: a fresh workspace's defaults —
//      Install by themselves, a wait of 1 day (D294); Tell tile managers and
//      Check every week saved through /workspace-settings (read back from
//      it); the table lists the tile the pass imported, Up to date (its
//      first version installed at once, whatever the wait);
//   2. the tile's Source section reads them: "A tile manager is told and
//      installs them." — "The workspace's setting.";
//   3. Change… on Updates: Install by themselves, 3 days — "This tile's own
//      setting.", its policy on the import's record;
//   4. a new release, checked: it waits its turn ("An update is available
//      … It installs by itself in 3 days."), Update now offered; the console's
//      table says "Installs in 3 days";
// and the workspace's defaults put back as they were.
const os = require('os');
const path = require('path');
const { URL, login, privateHosts, closeCtx, settle, fr, waitFor, waitSel, gotoTab, openShell, usePersonalScreen, openTile, closeTile, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const SEC = 'bx-admin-imports';
async function until(fn, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(150);
  }
}

async function importAdminReal(browser) {
  const { check, done } = checker(`import-admin-real-${THEME}`);
  const remote = await gitRemote(path.join(process.env.TMPDIR || os.tmpdir(), `gitremote-admin-${THEME}-${process.pid}`));
  const TILE = `apps/imp-adm-${Date.now().toString(36)}`;
  const sel = `bx-frame[src="${TILE}"]`;
  const src = (page, fn, arg) => fr(page, TILE, (f, t, a) => new Function('s', 'arg', `return (${a.fn})(s, arg)`)(f.deploy.panel()?.source(), a.arg), { fn: fn.toString(), arg: arg ?? null });
  const row = (v, id) => v?.rows.find((r) => r.id === id) || null;
  let ctx, page, before = null;
  const api = (method, p, data) => ctx.request.fetch(`${URL}/api/xbin/${p}`, { method, ...(data ? { data } : {}) });
  try {
    const repo = remote.repo('acme/tiles');
    repo.commit({ 'wiki/index.html': '<h1>Wiki</h1>\n', 'wiki/xbin.json': '{\n  "title": "Wiki"\n}\n' }, 'Wiki 1.0.0');
    repo.tag('wiki-v1.0.0');
    ({ ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 1000 } }));
    await privateHosts(ctx.request); // the repository is on 127.0.0.1 (D293)
    before = (await (await api('GET', 'workspace-settings')).json()).imports || null;
    check(!!before, `this xbind's settings carry the imports key (${JSON.stringify(before)})`);
    const made = await api('POST', 'imports', { source: `${repo.url}/wiki`, path: TILE });
    check(made.ok(), `${TILE} imported (${made.status()})`);

    // 1. the console: the defaults saved through /workspace-settings
    await gotoTab(page, 'settings', 'Imported tiles');
    await waitSel(page, `${SEC} [data-imports-defaults]`, { timeout: 15000 });
    const fresh = { mode: await page.locator(`${SEC} input[name="mode"][value="auto"]`).isChecked(), wait: await page.locator(`${SEC} #wait`).inputValue() };
    check(before?.mode === 'auto' && before?.wait === '24h' && fresh.mode && fresh.wait === '24h',
      `a fresh workspace's defaults: by themselves, a day after a version is first seen (${JSON.stringify(before)}; the form ${JSON.stringify(fresh)})`);
    await page.locator(`${SEC} input[name="mode"][value="notify"]`).check();
    const notify = await until(async () => { const s = (await (await api('GET', 'workspace-settings')).json()).imports; return s?.mode === 'notify' ? s : null; }, 10000);
    check(!!notify, `Tell tile managers is saved (${JSON.stringify(notify)})`);
    await waitSel(page, `${SEC} #every:not([disabled])`, { timeout: 5000, state: 'attached' });
    await page.locator(`${SEC} #every`).selectOption('168h');
    const week = await until(async () => { const s = (await (await api('GET', 'workspace-settings')).json()).imports; return s?.every === '168h' ? s : null; }, 10000);
    check(week?.mode === 'notify', `Check every week is saved, the mode kept (${JSON.stringify(week)})`);
    const tr = page.locator(`${SEC} tr[data-import="${TILE}"]`);
    await tr.waitFor({ timeout: 15000 });
    check((await tr.locator('td.st').innerText()).trim() === 'Up to date', `the table lists the tile: Up to date (${(await tr.locator('td.st').innerText()).trim()})`);
    check(!/·/.test(await page.locator(SEC).innerText()), 'no middle dot in the section');
    await settle(page);
    await ishot(page, `real-admin-defaults-${THEME}`, { fullPage: true });

    // 2. the tile's Source section reads the workspace's setting
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await fr(page, TILE, (f) => f.open('deployments'));
    await fr(page, TILE, (f) => { if (f.pop) f.setPop({ x: 40, y: 64, w: 900, h: 760 }); });
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 20000, label: 'the Source section' });
    let v = await src(page, (s) => s.view);
    check(row(v, 'updates')?.text === 'A tile manager is told and installs them.' && row(v, 'updates')?.sub === 'The workspace\'s setting.', `Updates: the workspace's setting (${row(v, 'updates')?.text} / ${row(v, 'updates')?.sub})`);
    await ishot(page.locator(`${sel} .pop`).first(), `real-admin-tile-workspace-setting-${THEME}`);

    // 3. the tile's own setting
    await src(page, (s) => s.act('policy'));
    await settle(page);
    check(/^The workspace's setting: tile managers are told and install them$/.test((await page.locator(`${sel} bx-import-source .form label.r`).first().innerText()).trim()), 'the form\'s first choice names the workspace\'s setting');
    await page.locator(`${sel} bx-import-source input[value="auto"]`).check();
    await settle(page);
    await page.locator(`${sel} bx-import-source #wait`).selectOption('72h');
    await ishot(page.locator(`${sel} .pop`).first(), `real-admin-tile-own-form-${THEME}`);
    await src(page, (s) => s.save());
    v = await until(async () => { const x = await src(page, (s) => s.view); return row(x, 'updates')?.sub === 'This tile\'s own setting.' ? x : null; }, 10000);
    check(row(v, 'updates')?.text === 'Install by themselves, 3 days after a version is first seen.', `Updates: this tile's own (${row(v, 'updates')?.text})`);
    const item = (await (await api('GET', `imports?tile=${encodeURIComponent(TILE)}`)).json()).items?.[0];
    check(item?.import?.policy?.mode === 'auto' && item.import.policy.wait === '72h' && item.effective?.mode === 'auto', `the record's policy, and the one in effect (${JSON.stringify(item?.import?.policy)} / ${JSON.stringify(item?.effective)})`);

    // 4. a release, checked: it waits its turn
    repo.commit({ 'wiki/index.html': '<h1>Wiki 1.1</h1>\n' }, 'Wiki 1.1.0: search');
    repo.tag('wiki-v1.1.0');
    await src(page, (s) => s.act('check'));
    v = await until(async () => { const x = await src(page, (s) => s.view); return x?.kind === 'available' ? x : null; }, 30000);
    check(!!v && v.box?.title === 'An update is available' && /^First seen just now\. It installs by itself in (3 days|72 hours)\.$/.test(v.box.text), `the release waits its turn (${v?.box?.text})`);
    check(JSON.stringify(v?.box?.actions) === JSON.stringify(['Update now', 'What changes']), `Update now and What changes (${v?.box?.actions})`);
    check((await fr(page, TILE, (f) => f.deploy.importChip))?.text === 'Update available', 'the chip: Update available');
    check(row(v, 'version')?.text === 'wiki-v1.0.0', 'main still runs wiki-v1.0.0');
    await ishot(page.locator(`${sel} .pop`).first(), `real-admin-tile-waiting-${THEME}`);
    await fr(page, TILE, (f) => f.closeTerminal());
    await closeTile(page, TILE);
    await gotoTab(page, 'settings', 'Imported tiles');
    const row2 = page.locator(`${SEC} tr[data-import="${TILE}"]`);
    await row2.waitFor({ timeout: 15000 });
    const st = await until(async () => { const t = (await row2.locator('td.st').innerText()).trim(); return /^Installs in/.test(t) ? t : null; }, 10000);
    check(st === 'Installs in 3 days', `the console's table: ${st}`);
    check(JSON.stringify(await row2.locator('td.acts button').allTextContents()) === JSON.stringify(['Check', 'Update now']), 'Check and Update now');
    await ishot(page, `real-admin-table-waiting-${THEME}`, { fullPage: true });
  } finally {
    // the workspace's defaults as they were, for the passes after this one
    if (ctx && before) await api('PUT', 'workspace-settings', { imports: before }).catch(() => { });
    if (ctx) await closeCtx(ctx, page).catch(() => { });
    await remote.close();
  }
  done();
}

module.exports = { importAdminReal };

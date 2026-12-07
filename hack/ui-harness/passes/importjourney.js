// hack/ui-harness/passes/importjourney.js — an imported tile end to end on
// the real backend (D290, ui.md §A, §B2): a git repository served by
// ../gitremote.js (git http-backend on 127.0.0.1), the harness xbind
// dialing it as any host. As admin:
//   1. Create a new tile → Import from git; the folder of a monorepo whose
//      releases are tagged calendar-v1.0.0 pasted: the card (Follows starts
//      on the version tags, their prefix shown, version tags first), the
//      name prefilled;
//   2. Enter: one act from paste to tile — the tile on the screen, its
//      window on the Deploy panel, the Source section (repository, folder,
//      what it follows, the version), the chip; the tile's page is the
//      imported tile's own;
//   3. a new release tagged in the repository; Check for updates finds it,
//      and it waits its day (the workspace's default, D294: "It installs by
//      itself in 1 day"); the tile's own wait set to none: the release
//      installs by itself at once, the Source section and the chip follow
//      from xbind's answers and `imports` events, and the page is the new
//      version's;
//   4. More → Roll back to the version before: its question, main back on
//      it, Updates held (by admin); Resume updates: xbind checks the
//      repository at once by itself and installs the release again (no
//      Check pressed, the tile's own wait none); a Check after it finds
//      nothing newer;
//   5. a phone (390 px): the Source section in the window's sheet.
const os = require('os');
const path = require('path');
const { URL, login, privateHosts, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, closeTile, tileFrame, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]';
const MANIFEST = '{\n  "title": "Calendar"\n}\n';
const PAGE = (v) => `<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>Calendar</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>Calendar ${v}</h1>\n  <p>The week view, released as calendar-v${v}.</p>\n</body>\n</html>\n`;

const openCreate = (page) => sh(page, (t) => {
  const it = t.canvasMenuItems().find((i) => /^Create a new tile/.test(i.label || ''));
  const go = it?.items ? (it.items.find((x) => /me/.test(x.label)) || it.items[0]) : it;
  go?.action?.();
  return !!go;
});
// the Source section's test surface, and the window's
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
// the tile's page, as its frame shows it now (a fresh load when asked)
async function pageText(page, tile, reload = false) {
  const f = await tileFrame(page, tile, { timeout: 20000 });
  if (reload) await f.evaluate(() => location.reload()).catch(() => { });
  return until(async () => { const fr2 = await tileFrame(page, tile); return (await fr2.locator('h1').innerText({ timeout: 2000 })).trim(); }, 15000);
}

// the window beside the tile's page, tall enough for the Source section and its box
const bigWin = async (page, tile) => { await fr(page, tile, (f) => { if (f.pop) f.setPop({ x: 820, y: 56, w: 600, h: 900 }); }); await settle(page); };

async function importJourney(browser) {
  const { check, done } = checker(`import-journey-${THEME}`);
  const remote = await gitRemote(path.join(process.env.TMPDIR || os.tmpdir(), `gitremote-journey-${THEME}-${process.pid}`));
  try {
    const repo = remote.repo('acme/tiles');
    const v1 = repo.commit({ 'README.md': '# Tiles\n', 'calendar/xbin.json': MANIFEST, 'calendar/index.html': PAGE('1.0.0'), 'notes/index.html': '<h1>Notes</h1>\n' }, 'Calendar 1.0.0: the week view');
    repo.tag('calendar-v1.0.0');
    repo.tag('notes-v2.0.0'); // another tile's release in the same repository: no version of the calendar's
    const SOURCE = `${repo.url}/calendar`;

    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    await privateHosts(ctx.request); // the repository is on 127.0.0.1 (D293; the refusal before it is importRefusals')
    await openShell(page);
    await usePersonalScreen(page);
    const saved = await sh(page, (t) => t.openTiles.map((o) => ({ ...o })));
    await sh(page, (t) => { t.setGeom(() => []); return t.flushSave(); });
    await settle(page);

    // 1. the dialog, the paste, the card
    check(await openCreate(page), 'the canvas menu has Create a new tile');
    await waitSel(page, `${DLG} [role="tab"]`, { timeout: 15000 });
    check(true, 'this xbind answers the look-up route: the dialog has its two tabs');
    await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
    await waitSel(page, `${IMP} #src`);
    const field = page.locator(`${IMP} #src`);
    await field.fill(SOURCE);
    await waitSel(page, `${IMP} [data-found]`, { timeout: 60000 });
    const card = await page.locator(`${IMP} [data-found]`).evaluate((c) => ({ title: c.querySelector('.ct').textContent.trim(),
      rows: [...c.querySelectorAll('.kv > .k')].map((k) => [k.textContent.trim(), k.nextElementSibling.textContent.replace(/\s+/g, ' ').trim()]) }));
    const cell = (l) => card.rows.find((r) => r[0] === l)?.[1];
    check(card.title === 'Calendar', `the card's title from the folder's xbin.json (${card.title})`);
    check(cell('Repository') === repo.url && cell('Folder') === 'calendar', `the repository and the folder (${cell('Repository')} / ${cell('Folder')})`);
    check(/^calendar-v1\.0\.0\s*Calendar 1\.0\.0: the week view$/.test(cell('Version') || ''), `the version: its tag and subject (${cell('Version')})`);
    check(cell('Backend') === 'none, pages only' && cell('Asks for') === 'nothing', `a static tile that asks for nothing (${cell('Backend')} / ${cell('Asks for')})`);
    const follow = await page.locator(`${IMP} #follow`).inputValue();
    const options = await page.locator(`${IMP} #follow option`).allTextContents();
    check(follow === 'tags:calendar-', `Follows starts on the version tags of the folder's prefix (${follow})`);
    check(options[0] === 'version tags calendar-v… (newest calendar-v1.0.0)' && options[1] === 'branch main' && !options.some((o) => /notes-v/.test(o)),
      `version tags first, their prefix shown, the branch offered too, another tile's releases not (${options.join(' | ')})`);
    const upd = await page.locator(`${IMP} p.upd`).textContent();
    check(/^Updates install by themselves, one day after a version is first seen\./.test(upd), `the sentence follows the workspace's default: a day's wait (${upd})`);
    const name = await page.locator(`${IMP} #nm`).inputValue();
    const TILE = `apps/${name}`;
    check(/^calendar(-\d+)?$/.test(name), `the name, prefilled (${name})`);
    await ishot(page, `real-create-found-${THEME}`, { fullPage: false });

    // 2. Enter: the import, the tile placed, its window on Deploy
    await field.press('Enter');
    await waitFor(page, (t, p) => t.isOpen(p), TILE, { timeout: 90000, label: 'the imported tile on the screen' });
    check(!(await page.locator(IMP).count()), 'one act from paste to tile: the dialog is gone, the tile is on the screen');
    await waitFor(page, (t, p) => t.frameFor(p)?.testApi()?.layout === 'deployments', TILE, { timeout: 20000, label: 'its window on the Deploy panel' });
    await waitFor(page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 20000, label: 'the Source section' });
    let v = await view(page, TILE);
    check(row(v, 'repo')?.text === repo.url && row(v, 'folder')?.text === 'calendar', `Source: the repository and the folder (${row(v, 'repo')?.text})`);
    check(row(v, 'follows')?.text === 'version tags calendar-v…', `Source: Follows (${row(v, 'follows')?.text})`);
    check(row(v, 'version')?.text === 'calendar-v1.0.0' && row(v, 'version')?.subject === 'Calendar 1.0.0: the week view' && /^Installed just now by admin\.$/.test(row(v, 'version')?.sub || ''),
      `Source: the version, installed by the person who imported it (${JSON.stringify(row(v, 'version'))})`);
    check(row(v, 'updates')?.sub === 'The workspace\'s setting.', `Source: Updates is the workspace's setting (${row(v, 'updates')?.sub})`);
    check(v.box === null && v.note === '', `up to date: no box, and a tile manager reads no "who installs" line (${JSON.stringify(v.box)})`);
    const chip = await fr(page, TILE, (f) => f.deploy.importChip);
    check(chip?.text === 'Imported' && chip.version === 'calendar-v1.0.0', `the chip: Imported calendar-v1.0.0 (${JSON.stringify(chip)})`);
    const list = await fr(page, TILE, (f) => f.deploy.panel().rows.map((r) => [r.name, r.code]));
    check(JSON.stringify(list) === JSON.stringify([['main', 'runs the import']]), `the list: main runs the import (${JSON.stringify(list)})`);
    check((await pageText(page, TILE)) === 'Calendar 1.0.0', 'the tile\'s page is the imported tile\'s own');
    await bigWin(page, TILE);
    await ishot(page, `real-journey-imported-${THEME}`, { fullPage: false });

    // Change… on Follows: what the repository offers now, from the real look-up
    await src(page, TILE, (s) => s.act('follow'));
    await waitFor(page, (t, s) => t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.form?.loading === false, TILE, { timeout: 30000, label: 'the Follows form' });
    const form = await src(page, TILE, (s) => s.form);
    const fopts = await page.locator(`bx-frame[src="${TILE}"] bx-import-source .form select option`).allTextContents();
    check(form.value === 'tags:calendar-' && fopts[0] === 'version tags calendar-v… (newest calendar-v1.0.0)' && fopts.includes('branch main') && !form.error,
      `the Follows form: on the version tags, the branch offered (${form.value}: ${fopts.join(' | ')})`);
    await ishot(page.locator(`bx-frame[src="${TILE}"] .pop`).first(), `real-journey-follows-form-${THEME}`);
    await src(page, TILE, (s) => s.cancel());
    await settle(page);

    // 3. a new release; Check for updates finds it, and it waits its day (D294)
    const v2 = repo.commit({ 'calendar/index.html': PAGE('1.1.0') }, 'Calendar 1.1.0: weeks start on Monday');
    repo.tag('calendar-v1.1.0');
    await src(page, TILE, (s) => s.act('check'));
    const said = await src(page, TILE, (s) => s.said);
    check(said === 'Checked: calendar-v1.1.0 is newer.', `the check finds it and installs nothing yet (${said})`);
    const waits = await until(async () => { const x = await view(page, TILE); return x?.kind === 'available' ? x : null; }, 15000);
    check(!!waits && /^First seen just now\. It installs by itself in 1 day\.$/.test(waits.box?.text || '') && row(waits, 'version')?.text === 'calendar-v1.0.0',
      `the release waits a day, the workspace's default (${waits?.box?.text})`);
    await ishot(page.locator(`bx-frame[src="${TILE}"] .pop`).first(), `real-journey-waits-a-day-${THEME}`);
    // this tile's own wait: none — what waited installs by itself at once
    const own = await ctx.request.post(`${URL}/api/xbin/imports/settings`, { data: { tile: TILE, policy: { mode: 'auto', wait: '0s' } } });
    check(own.ok(), `the tile's own setting: by themselves, no wait (${own.status()})`);
    let sawInstalling = false;
    const installed = await until(async () => {
      const x = await view(page, TILE);
      if (x?.kind === 'installing' && !sawInstalling) { sawInstalling = true; await ishot(page.locator(`bx-frame[src="${TILE}"] .pop`).first(), `real-journey-installing-${THEME}`).catch(() => { }); }
      return row(x, 'version')?.text === 'calendar-v1.1.0' ? x : null;
    }, 90000);
    check(!!installed, `installed by itself: the Source section says calendar-v1.1.0 (${JSON.stringify(installed && row(installed, 'version'))})`);
    const quiet = await until(async () => { const x = await view(page, TILE); return x?.box === null ? x : null; }, 15000);
    check(!!quiet, `and then nothing waits: no box (${JSON.stringify((await view(page, TILE))?.box)})`);
    check(/by xbind\.$/.test(row(installed, 'version')?.sub || ''), `installed by xbind, as the tile's policy does (${row(installed, 'version')?.sub})`);
    check(row(installed, 'updates')?.sub === 'This tile\'s own setting.' && row(installed, 'updates')?.text === 'Install by themselves when the repository changes.',
      `Source: Updates is the tile's own now (${row(installed, 'updates')?.text} / ${row(installed, 'updates')?.sub})`);
    check((await fr(page, TILE, (f) => f.deploy.importChip))?.version === 'calendar-v1.1.0', 'the chip follows');
    const shown = await until(async () => ((await pageText(page, TILE)) === 'Calendar 1.1.0' ? 'auto' : null), 8000) || ((await pageText(page, TILE, true)) === 'Calendar 1.1.0' ? 'reload' : null);
    check(!!shown, `the page is the new version's (${shown === 'auto' ? 'the open page followed' : 'after a reload'})`);
    await ishot(page, `real-journey-updated-${THEME}`, { fullPage: false });

    // 4. roll back to the version before, held; resume
    await src(page, TILE, (s) => s.openMore());
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.menu, TILE, { label: 'More' });
    const menu = await fr(page, TILE, (f) => (f.menu?.items || []).map((i) => i.label));
    check(JSON.stringify(menu) === JSON.stringify(['Roll back to calendar-v1.0.0…', 'Hold updates', 'Stop following this repository…']), `More: ${JSON.stringify(menu)}`);
    await fr(page, TILE, (f) => f.closeMenu());
    src(page, TILE, (s) => s.act('rollback'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.dialog, TILE, { label: 'Roll back: its question' });
    const q = await fr(page, TILE, (f) => f.dialog);
    check(q?.title === 'Roll back to calendar-v1.0.0' && /a version this import ran before, and updates are held there/.test(q?.message || ''), `Roll back asks first (${q?.title})`);
    await ishot(page, `real-journey-rollback-confirm-${THEME}`, { fullPage: false });
    await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    const held = await until(async () => { const x = await view(page, TILE); return x?.kind === 'held' && row(x, 'version')?.text === 'calendar-v1.0.0' ? x : null; }, 90000);
    check(!!held && /^Updates are held at calendar-v1\.0\.0 since \d+ \w+ \(rolled back by admin\)\.$/.test(held.box?.text || ''), `rolled back and held (${held?.box?.text})`);
    check(JSON.stringify(held?.box?.actions) === JSON.stringify(['Resume updates']), `the held box's act (${held?.box?.actions})`);
    check((await fr(page, TILE, (f) => f.deploy.importChip))?.text === 'Updates held', 'the chip: Updates held');
    check((await until(async () => ((await pageText(page, TILE, true)) === 'Calendar 1.0.0' ? 1 : null), 15000)) === 1, 'the page is the version rolled back to');
    await ishot(page, `real-journey-held-${THEME}`, { fullPage: false });
    await src(page, TILE, (s) => s.act('resume'));
    const resumed = await until(async () => { const x = await view(page, TILE); return x && x.kind !== 'held' ? x : null; }, 30000);
    check(!!resumed && !(resumed.more || []).includes('Resume updates'), `Resume updates: no longer held (${resumed?.kind})`);
    const resumedSaid = await src(page, TILE, (s) => s.said);
    check(resumedSaid === 'Updates resumed. xbind is checking the repository now.', `the line after Resume (${resumedSaid})`);
    // a resume checks the repository at once (D289): the newest release installs by itself, nobody presses Check
    const again = await until(async () => { const x = await view(page, TILE); return row(x, 'version')?.text === 'calendar-v1.1.0' && x.kind === 'upToDate' ? x : null; }, 90000);
    check(!!again && /by xbind\.$/.test(row(again, 'version')?.sub || ''), `after resuming, xbind installs the newest release again by itself (${row(again, 'version')?.sub})`);
    check((await fr(page, TILE, (f) => f.deploy.importChip))?.version === 'calendar-v1.1.0', 'the chip follows');
    // a Check right after it: the repository asked again (an act ends the shared answer), nothing newer
    await src(page, TILE, (s) => s.act('check'));
    const upToDate = await src(page, TILE, (s) => s.said);
    check(upToDate === 'Checked: no newer version.', `a Check after it: up to date (${upToDate})`);
    check(v1 !== v2, 'two versions');

    // what another session does reaches this window through the imports events: held, then resumed, nothing reloaded by hand
    const other = await login(browser, 'admin', 'admin');
    const act = (body) => other.ctx.request.post(`${URL}/api/xbin/imports/settings`, { data: { tile: TILE, ...body } });
    check((await act({ hold: true })).ok(), 'another session holds the updates');
    check(!!(await until(async () => ((await view(page, TILE))?.kind === 'held' ? 1 : null), 15000)), 'this window says Updates held by itself (the imports event)');
    check((await fr(page, TILE, (f) => f.deploy.importChip))?.text === 'Updates held', 'and its chip');
    check((await act({ hold: false })).ok(), 'the other session resumes them');
    check(!!(await until(async () => ((await view(page, TILE))?.kind === 'upToDate' ? 1 : null), 15000)), 'this window follows again');
    await closeCtx(other.ctx, other.page);

    await fr(page, TILE, (f) => f.closeTerminal());
    await closeTile(page, TILE);
    await sh(page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved);
    await closeCtx(ctx, page);

    // 5. a phone
    const phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    await openShell(phone.page);
    await usePersonalScreen(phone.page);
    await sh(phone.page, (t, p) => t.openTile(p), TILE);
    await waitSel(phone.page, `.card[data-path="${TILE}"] bx-frame`, { state: 'attached' });
    await fr(phone.page, TILE, (f) => f.open('deployments'));
    await waitFor(phone.page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 20000, label: 'the Source section on a phone' });
    await settle(phone.page);
    const wide = await phone.page.evaluate((tile) => {
      const walk = (root, out) => { for (const el of root.querySelectorAll('*')) { const r = el.getBoundingClientRect(); if (r.width && r.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot, out); } return out; };
      const s = document.querySelector('bx-shell').testApi().frameFor(tile)?.shadowRoot?.querySelector('bx-deployments')?.shadowRoot?.querySelector('bx-import-source');
      return s ? walk(s.shadowRoot, []) : ['no section'];
    }, TILE);
    check(wide.length === 0, `390 px: nothing of the section wider than the screen (${wide.slice(0, 4).join(', ')})`);
    await ishot(phone.page, `real-journey-phone-390-${THEME}`, { fullPage: false });
    await fr(phone.page, TILE, (f) => f.closeTerminal());
    await closeCtx(phone.ctx, phone.page);
  } finally {
    await remote.close();
  }
  done();
}

module.exports = { importJourney };

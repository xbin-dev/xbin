// hack/ui-harness/passes/importedit.js — changing an imported tile here
// (D292, ui.md §B3, §B4) on the real backend, its repository served by
// ../gitremote.js. As admin, on a tile imported through POST /imports:
//   1. Files lists the version main runs; a file opens read-only, the line
//      over the code naming the source and the version, with Create an
//      editable deployment;
//   2. its button: the Deploy panel and the add's question, which says the
//      tile's folder is filled from <source>@<version> first; accepted: dev
//      runs the work tree, the list's action gone, the live reload chip back;
//   3. Files is writable now; a file edited in the editor saves by itself;
//      dev's page shows the change and main's doesn't;
//   4. a commit made in the tile's folder (git, as the tile's terminal
//      would): dev's row and page say "1 commit not in the repository" and
//      name bx import upstream;
//   5. a newer release installed on main: "the import is 1 version ahead",
//      with the two commands to bring it in;
//   6. another imported tile given a deployment without live reload (qa):
//      the live reload chip's Resume live reload on offers qa, enabled, and
//      main disabled with the import lock's sentence (the caller's resume is
//      judged for main; qa answers for itself, D292); resumed onto qa, qa
//      follows a save and main doesn't.
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');
const { URL, fs, login, privateHosts, closeCtx, settle, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, closeTile, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const WS = process.env.WS || '';
const INDEX = (v) => `<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>Planner</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>Planner</h1>\n  <p id="note">From the repository, ${v}.</p>\n</body>\n</html>\n`;
const NOTES = (v) => `# Planner\n\nReleased as planner-${v}.\n`;

async function until(fn, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(150);
  }
}

async function importEdit(browser) {
  const { check, skip, done } = checker(`import-edit-${THEME}`);
  if (!WS) { skip('no $WS: the pass commits in the tile\'s folder'); done(); return; }
  const remote = await gitRemote(path.join(process.env.TMPDIR || os.tmpdir(), `gitremote-edit-${THEME}-${process.pid}`));
  const TILE = `apps/imp-edit-${Date.now().toString(36)}`;
  const sel = `bx-frame[src="${TILE}"]`;
  const pn = (page, fn, arg) => fr(page, TILE, (f, t, a) => new Function('p', 'arg', `return (${a.fn})(p, arg)`)(f.deploy.panel(), a.arg), { fn: fn.toString(), arg: arg ?? null });
  const ed = (page, file) => fr(page, TILE, (f, t, p) => { const e = f.code.editor(p); return { open: e.open, text: e.text, save: e.save, writable: e.writable }; }, file);
  const shotWin = (page, name) => ishot(page.locator(`${sel} .pop`).first(), name);
  const shotWin2 = (page, tile, name) => ishot(page.locator(`bx-frame[src="${tile}"] .pop`).first(), name);
  const git = (...a) => execFileSync('git', ['-C', path.join(WS, TILE), ...a], { env: { ...process.env, GIT_AUTHOR_NAME: 'Harness', GIT_AUTHOR_EMAIL: 'h@example.org', GIT_COMMITTER_NAME: 'Harness', GIT_COMMITTER_EMAIL: 'h@example.org' } }).toString();
  try {
    const repo = remote.repo('acme/tiles');
    repo.commit({ 'planner/xbin.json': '{\n  "title": "Planner"\n}\n', 'planner/index.html': INDEX('v1.0.0'), 'planner/notes.md': NOTES('v1.0.0') }, 'Planner 1.0.0');
    repo.tag('planner-v1.0.0');
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    await privateHosts(ctx.request); // the repository is on 127.0.0.1 (D293)
    const api = (method, p, data) => ctx.request.fetch(`${URL}/api/xbin/${p}`, { method, ...(data ? { data } : {}) });
    const made = await api('POST', 'imports', { source: `${repo.url}/planner`, path: TILE });
    const mb = await made.json().catch(() => ({}));
    check(made.ok(), `${TILE} imported through POST /imports (${made.status()} ${mb.error || ''})`);
    // this pass is about editing, not the wait: its releases install at once (the default waits a day, D294)
    const own = await api('POST', 'imports/settings', { tile: TILE, policy: { mode: 'auto', wait: '0s' } });
    check(own.ok(), `the tile's own policy: at once (${own.status()})`);
    const spec = mb.import?.spec || '';
    const served = async (suffix = '') => { const r = await ctx.request.get(`${URL}/c/${TILE}${suffix}/`); return r.ok() ? r.text() : ''; };
    check(!!(await until(async () => /From the repository, v1\.0\.0/.test(await served()), 60000)), 'main serves the imported version');
    await api('PUT', 'prefs/editor', { autosave: true });

    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await fr(page, TILE, (f) => f.open('code'));
    await fr(page, TILE, (f) => { if (f.pop) f.setPop({ x: 40, y: 64, w: 1180, h: 780 }); });

    // 1. read-only
    await waitSel(page, `${sel} bx-code-tree`, { state: 'attached' });
    await waitFor(page, (t, s) => /notes\.md/.test(t.frameFor(s)?.shadowRoot?.querySelector('bx-code-tree')?.shadowRoot?.textContent || ''), TILE, { timeout: 20000, label: 'Files lists the version main runs' });
    check(true, 'Files lists the version main runs (its folder holds nothing yet)');
    check(fs.readdirSync(path.join(WS, TILE)).filter((f) => f !== '.xbin').length === 0, 'the tile\'s folder is empty');
    await fr(page, TILE, (f) => f.ide.openFile('index.html'));
    await waitSel(page, `${sel} bx-code-view [data-readonly="imported"]`, { timeout: 15000 });
    const line = (await page.locator(`${sel} bx-code-view [data-readonly="imported"] .t`).innerText()).trim();
    check(line === `Read-only: this is ${spec} at planner-v1.0.0.`, `the line over the code: "${line}"`);
    check((await ed(page, 'index.html')).writable === false, 'the editor doesn\'t write');
    await shotWin(page, `real-edit-readonly-${THEME}`);

    // 2. Create an editable deployment: the question says the folder is filled first
    await page.locator(`${sel} bx-code-view [data-readonly] button`).click();
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.dialog, TILE, { timeout: 20000, label: 'the add\'s question' });
    const q = await fr(page, TILE, (f) => f.dialog);
    check(/Add deployment dev/.test(q?.title || ''), `the add's question (${q?.title})`);
    check((q?.message || '').includes(`The tile's folder is filled from ${spec}@planner-v1.0.0 first.`), `it says the folder is filled from the version first (${(q?.message || '').split('\n')[0]})`);
    await ishot(page, `real-edit-fill-confirm-${THEME}`, { fullPage: false });
    await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    await waitFor(page, (t, s) => (t.frameFor(s)?.testApi()?.deploy.panel()?.rows || []).some((r) => r.name === 'dev'), TILE, { timeout: 60000, label: 'dev added' });
    check(fs.readFileSync(path.join(WS, TILE, 'index.html'), 'utf8') === INDEX('v1.0.0') && fs.existsSync(path.join(WS, TILE, '.git')), 'the folder holds the version\'s files, a git repository');
    check(git('log', '--format=%s', '-1').trim() === `Import ${spec}@${repo.head().slice(0, 7)}`, `its commit is the version's import commit (${git('log', '--format=%s', '-1').trim()})`);
    check(!(await pn(page, (p) => p.text())).includes('Create an editable deployment'), 'the list\'s action is gone');
    await waitFor(page, (t, s) => t.frameFor(s)?.testApi()?.deploy.importChip?.hidesLive === false, TILE, { timeout: 15000, label: 'the live reload chip back' });
    check(true, 'the work tree is filled: the live reload chip stands beside the import\'s');

    // 3. the editor writes; dev shows it, main doesn't
    await fr(page, TILE, (f) => f.open('code'));
    await fr(page, TILE, (f) => f.ide.openFile('index.html'));
    const w = await until(async () => { const s = await ed(page, 'index.html'); return s.open && s.writable ? s : null; }, 20000);
    check(!!w, 'index.html opens writable now');
    if (!w) throw new Error('index.html never became writable after the fill');
    check(!(await page.locator(`${sel} bx-code-view [data-readonly]`).count()), 'no read-only line');
    const at = w.text.indexOf('From the repository');
    await fr(page, TILE, (f, t, n) => f.code.editor('index.html').select(n), at);
    await settle(page);
    await page.keyboard.type('Edited here. ');
    const saved = await until(async () => (fs.readFileSync(path.join(WS, TILE, 'index.html'), 'utf8').includes('Edited here. From the repository') ? 1 : null), 10000);
    check(!!saved, 'the edit saved by itself');
    const dev = await until(async () => ((await served('+dev')).includes('Edited here.') ? 1 : null), 30000);
    check(!!dev, 'dev\'s page shows the edit');
    check(!(await served()).includes('Edited here.') && (await served()).includes('From the repository, v1.0.0'), 'main\'s page doesn\'t: it runs the import');
    await shotWin(page, `real-edit-editor-${THEME}`);

    // 4. a commit not in the repository
    git('add', '-A');
    git('commit', '-q', '-m', 'Say the page was edited here');
    await fr(page, TILE, (f) => f.open('deployments'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 15000, label: 'the Deploy panel' });
    await pn(page, (p) => p.select('dev'));
    const ahead = await until(async () => { const s = await pn(page, (p) => p.standing('dev')); return s?.facts.includes('1 commit not in the repository') ? s : null; }, 20000);
    check(!!ahead, `dev's row: 1 commit not in the repository (${JSON.stringify(ahead?.facts)})`);
    check(/One commit here is not in the repository\. Send it as a branch with bx import upstream in the tile's terminal\. Once the repository has it, main gets it with an update\./.test(ahead?.blocks.join(' ') || ''), `its page names bx import upstream (${ahead?.blocks[0]})`);
    check((await page.locator(`${sel} [data-standing]`).first().innerText()).includes('1 commit not in the repository'), 'the side list\'s row says it');
    await page.locator(`${sel} [data-standing-block]`).scrollIntoViewIfNeeded().catch(() => { });
    await shotWin(page, `real-edit-ahead-${THEME}`);

    // 5. a newer release on main: the import is ahead of the files here
    repo.commit({ 'planner/notes.md': NOTES('v1.1.0') }, 'Planner 1.1.0: notes');
    repo.tag('planner-v1.1.0');
    await fr(page, TILE, (f, t) => f.deploy.panel().source().act('check'));
    const up = await until(async () => { const v = await fr(page, TILE, (f) => f.deploy.panel().source().view); return v?.rows.find((r) => r.id === 'version')?.text === 'planner-v1.1.0' ? v : null; }, 90000);
    check(!!up, 'the release installed on main');
    await pn(page, (p) => p.select('dev'));
    const behind = await until(async () => { const s = await pn(page, (p) => p.standing('dev')); return s?.facts.includes('the import is 1 version ahead') ? s : null; }, 20000);
    check(!!behind, `dev's row: the import is 1 version ahead (${JSON.stringify(behind?.facts)})`);
    check(JSON.stringify(behind?.commands) === JSON.stringify(['git fetch xbin-deploy', 'git merge import/main']), `the two commands to bring it in (${JSON.stringify(behind?.commands)})`);
    const added = (await page.locator(`${sel} [data-standing], ${sel} [data-standing-block]`).allInnerTexts()).join(' ');
    check(added && !/·/.test(added), 'no middle dot in what says how the work tree stands');
    await page.locator(`${sel} [data-standing-block]`).scrollIntoViewIfNeeded().catch(() => { });
    await shotWin(page, `real-edit-behind-${THEME}`);
    check(!(await served('+dev')).includes('v1.1.0') && (await served()).includes('Edited here.') === false, 'dev keeps the files here; main runs the release');

    await fr(page, TILE, (f) => f.closeTerminal());
    await closeTile(page, TILE);

    // 6. a deployment added without live reload: Resume live reload onto it, never onto main
    const T2 = `${TILE}-qa`;
    const made2 = await api('POST', 'imports', { source: `${repo.url}/planner`, path: T2 });
    check(made2.ok(), `${T2} imported (${made2.status()})`);
    const add = await api('POST', 'deployments/add', { tile: T2, deployment: 'qa' });
    const ab = await add.json().catch(() => ({}));
    check(add.ok() && !ab.state?.liveReload, `qa added without live reload (${add.status()} ${ab.error || ''} liveReload=${JSON.stringify(ab.state?.liveReload)})`);
    const served2 = async (suffix = '') => { const r = await ctx.request.get(`${URL}/c/${T2}${suffix}/`); return r.ok() ? r.text() : ''; };
    await openTile(page, T2);
    await fr(page, T2, (f) => f.open('deployments'));
    await fr(page, T2, (f) => { if (f.pop) f.setPop({ x: 40, y: 64, w: 1180, h: 780 }); });
    const menu = await until(async () => {
      const items = await fr(page, T2, (f) => f.deploy.chipItems());
      return (items || []).find((it) => it.label === 'Resume live reload on' && (it.items || []).length) || null;
    }, 20000);
    const sub = Object.fromEntries((menu?.items || []).map((it) => [it.label, it]));
    check(sub.qa?.enabled === true && sub.main?.enabled === false && /follows|repository/.test(sub.main?.hint || ''),
      `the chip's Resume live reload on: qa enabled, main disabled with the lock's sentence (${JSON.stringify(menu?.items)})`);
    const head = await until(async () => (await fr(page, T2, (f) => f.deploy.panel()?.header))?.menus?.resume || null, 10000);
    check(head?.enabled === true && JSON.stringify(head.items) === JSON.stringify([['resume/qa', true]]), `the panel's header offers qa alone, enabled (${JSON.stringify(head)})`);
    check(await fr(page, T2, (f) => f.deploy.chipAction('Resume live reload on/qa')), 'Resume live reload on qa is clicked');
    if (await until(async () => ((await fr(page, T2, (f) => !!f.dialog)) ? 1 : null), 5000)) await fr(page, T2, (f) => { f.answerDialog('ok', {}); return true; });
    const on = await until(async () => ((await fr(page, T2, (f) => f.deploy.state))?.liveReload === 'qa' ? 1 : null), 30000);
    check(!!on, 'live reload is on qa');
    fs.writeFileSync(path.join(WS, T2, 'index.html'), INDEX('v1.0.0').replace('From the repository', 'Saved for qa. From the repository'));
    const qaShows = await until(async () => ((await served2('+qa')).includes('Saved for qa.') ? 1 : null), 30000);
    check(!!qaShows, 'qa follows the save');
    check(!(await served2()).includes('Saved for qa.'), 'main doesn\'t: it runs the import');
    await shotWin2(page, T2, `sec-edit-resume-qa-${THEME}`);
    await fr(page, T2, (f) => f.closeTerminal());
    await closeTile(page, T2);
    await closeCtx(ctx, page);

    // a phone: dev's page, how the files stand, nothing wider than the screen
    const phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    await openShell(phone.page);
    await usePersonalScreen(phone.page);
    await openTile(phone.page, TILE);
    await fr(phone.page, TILE, (f) => f.open('deployments'));
    await waitFor(phone.page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 20000, label: 'the panel on a phone' });
    await pn(phone.page, (p) => p.select('dev'));
    await until(async () => ((await pn(phone.page, (p) => p.standing('dev'))) ? 1 : null), 15000);
    await settle(phone.page);
    const blk = phone.page.locator(`${sel} [data-standing-block]`);
    await blk.scrollIntoViewIfNeeded().catch(() => { });
    const bb = await blk.boundingBox();
    check(bb && bb.x >= 0 && bb.x + bb.width <= 391, `390 px: the commands' block inside the screen (${JSON.stringify(bb)})`);
    // the list's row says it too: back from dev's page (on a phone its page has little room under the Source section)
    await phone.page.locator(`${sel} bx-deployments .btn.back`).click().catch(() => { });
    await settle(phone.page);
    check((await phone.page.locator(`${sel} [data-standing]`).first().innerText().catch(() => '')).includes('the import is 1 version ahead'), '390 px: dev\'s row in the list says how its files stand');
    await phone.page.locator(`${sel} [data-standing]`).first().scrollIntoViewIfNeeded().catch(() => { });
    await ishot(phone.page, `real-edit-standing-phone-390-${THEME}`, { fullPage: false });
    await closeCtx(phone.ctx, phone.page);
  } finally {
    await remote.close();
  }
  done();
}

module.exports = { importEdit };

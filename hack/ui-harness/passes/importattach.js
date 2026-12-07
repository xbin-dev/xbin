// hack/ui-harness/passes/importattach.js — an existing tile follows a git
// repository and stops again (D292, ui.md §B5) on the real backend, the
// repository served by ../gitremote.js. As admin, on an ordinary tile the
// pass makes (its files then committed into a monorepo folder, as the
// owner's case in spec §1a: "put its code into some monorepo as a
// subdirectory, then track the latest release"):
//   1. its main paused (pinned to its own files); the Deployments panel's
//      tile-wide page offers Follow a git repository…;
//   2. the dialog: a pasted https address shown the short way (D297); the
//      folder pasted, the card (no Name field), What changes — the
//      repository's version identical to what main runs; Cancel changes
//      nothing;
//   3. a newer release whose files differ: "1 file differs", Show the
//      difference (main against the version); the repository moves on to
//      another release before Follow is clicked: Follow is refused (409
//      moved), nothing followed, the dialog looks again by itself and says
//      so above What changes for the release named now (D293); Follow: the Source section,
//      the chip, main runs the import, the work tree's row says it is not
//      linked to the repository's history yet, with the two commands;
//   4. Stop following: its question; the panel offers Resume live reload on
//      main with the line saying what main keeps running; resumed: an
//      ordinary tile again (no Source section, no chip).
const os = require('os');
const path = require('path');
const { URL, fs, login, privateHosts, closeCtx, settle, fr, waitFor, openShell, usePersonalScreen, openTile, closeTile, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote } = require('../gitremote');

const WS = process.env.WS || '';

async function until(fn, timeout = 30000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(150);
  }
}
// a tile's files as a map, its .git and xbind's own left out
function filesOf(dir, base = dir, out = {}) {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    if (e.name === '.git' || e.name === '.xbin') continue;
    const p = path.join(dir, e.name);
    if (e.isDirectory()) filesOf(p, base, out);
    else if (e.isFile()) out[path.relative(base, p)] = fs.readFileSync(p, 'utf8');
  }
  return out;
}

async function importAttach(browser) {
  const { check, skip, done } = checker(`import-attach-${THEME}`);
  if (!WS) { skip('no $WS: the pass reads the tile\'s files'); done(); return; }
  const remote = await gitRemote(path.join(process.env.TMPDIR || os.tmpdir(), `gitremote-attach-${THEME}-${process.pid}`));
  const TILE = `apps/imp-att-${Date.now().toString(36)}`;
  const sel = `bx-frame[src="${TILE}"]`;
  const pn = (page, fn, arg) => fr(page, TILE, (f, t, a) => new Function('p', 'arg', `return (${a.fn})(p, arg)`)(f.deploy.panel(), a.arg), { fn: fn.toString(), arg: arg ?? null });
  const fl = (page, fn, arg) => pn(page, (p, a) => new Function('d', 'arg', `return (${a.fn})(d, arg)`)(p.follow(), a.arg), { fn: fn.toString(), arg: arg ?? null });
  const shotWin = (page, name) => ishot(page.locator(`${sel} .pop`).first(), name);
  try {
    const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    await privateHosts(ctx.request); // the repository is on 127.0.0.1 (D293)
    const made = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: TILE, title: 'Board' } });
    check(made.ok(), `${TILE} made, an ordinary tile (${made.status()})`);
    const own = filesOf(path.join(WS, TILE));
    check(Object.keys(own).length > 0, `its files (${Object.keys(own).join(', ')})`);
    // its code put into a monorepo as a folder, released
    const repo = remote.repo('acme/tiles');
    repo.commit(Object.fromEntries(Object.entries(own).map(([f, c]) => [`board/${f}`, c])), 'Board: the tile\'s code, moved here');
    repo.tag('board-v1.0.0');
    const SOURCE = `${repo.url}/board`;

    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await fr(page, TILE, (f) => f.open('deployments'));
    await fr(page, TILE, (f) => { if (f.pop) f.setPop({ x: 40, y: 64, w: 1180, h: 800 }); });
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.state, TILE, { timeout: 15000, label: 'the Deployments panel' });

    // 1. main paused on the tile's own files; Follow a git repository… on the tile-wide page
    pn(page, (p) => p.act('pause'));
    await until(async () => ((await fr(page, TILE, (f) => !!f.dialog)) ? 1 : null), 5000);
    if (await fr(page, TILE, (f) => !!f.dialog)) await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    check(!!(await until(async () => { const s = await pn(page, (p) => p.state); return s?.record && s.liveReload === '' ? 1 : null; }, 30000)), 'main is paused, pinned to the tile\'s own files');
    await pn(page, (p) => p.select(''));
    await settle(page);
    const acts = await pn(page, (p) => p.actions().map((a) => a.label));
    check(acts.includes('Follow a git repository…'), `the tile-wide page offers Follow a git repository… (${acts.join(' | ')})`);

    // 2. the dialog; identical
    await pn(page, (p) => p.act('followRepo'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.follow(), TILE, { label: 'the dialog' });
    // D297: a pasted https address shows the short way here too (port 1: nothing answers there)
    await fl(page, (d) => d.paste('https://127.0.0.1:1/acme/x.git//cal'));
    const short = await until(async () => { const s = await fl(page, (d) => d.state); return s.short ? s : null; }, 5000);
    check(short?.text === '127.0.0.1:1/acme/x.git/cal' && short.short === 'Shown the short way: 127.0.0.1:1/acme/x.git/cal',
      `the Follow dialog shows a pasted address the short way (${short?.text} / ${short?.short})`);
    await page.locator(`${sel} bx-import-follow #src`).fill(SOURCE);
    const same = await until(async () => { const s = await fl(page, (d) => d.state); return s.ready ? s : (s.dryError ? s : null); }, 60000);
    check(!!same && same.ready, `found, and xbind said what following changes (${JSON.stringify(same && { look: same.look, err: same.dryError })})`);
    check(same?.follow === 'tags:board-' && same.options[0] === 'version tags board-v… (newest board-v1.0.0)', `Follows: the release tags of the folder (${same?.follow})`);
    check(!(await page.locator(`${sel} bx-import-follow #nm`).count()), 'no Name field: the tile is this one');
    check(same?.same === true && same.changes[1] === 'The repository\'s version is identical to what main runs now.', `What changes: identical (${same?.changes[1]})`);
    check(same?.changes[2] === 'Your files here stay as they are. You change main by getting changes into the repository.', 'the files here stay');
    check(!(await page.locator(`${sel} bx-import-follow [data-act="diff"]`).count()), 'nothing to show the difference of');
    await settle(page);
    await ishot(page, `real-attach-identical-${THEME}`, { fullPage: false });
    await fl(page, (d) => d.close());
    await settle(page);
    check(!(await pn(page, (p) => p.imported)), 'Cancel: nothing changed');

    // 3. a release whose files differ; the difference; Follow
    repo.commit({ 'board/index.html': (own['index.html'] || '<h1>Board</h1>\n').replace(/<\/body>/i, '  <p>Released from the monorepo.</p>\n</body>') }, 'Board 1.1.0: say where it comes from');
    repo.tag('board-v1.1.0');
    await pn(page, (p) => p.act('followRepo'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.follow(), TILE, { label: 'the dialog again' });
    await page.locator(`${sel} bx-import-follow #src`).fill(SOURCE);
    const differ = await until(async () => { const s = await fl(page, (d) => d.state); return s.ready ? s : null; }, 60000);
    check(differ?.same === false && differ.changes[1] === '1 file differs from what main runs now.', `What changes: a file differs (${differ?.changes[1]})`);
    await fl(page, (d) => d.showDiff());
    const diff = await until(async () => { const s = await fl(page, (d) => d.state); return s.diff ? s.diff : null; }, 20000);
    check(diff?.files === 1 && !diff.error, `Show the difference: main against the version (${JSON.stringify(diff)})`);
    check((await page.locator(`${sel} bx-import-follow pre.diff`).innerText()).includes('Released from the monorepo.'), 'the diff shows the line the release adds');
    await settle(page);
    await ishot(page, `real-attach-differs-${THEME}`, { fullPage: false });
    // the repository moves on while the person reads: Follow is refused, the dialog looks again, they follow what they now see
    repo.commit({ 'board/index.html': (own['index.html'] || '<h1>Board</h1>\n').replace(/<\/body>/i, '  <p>Released from the monorepo.</p>\n  <p>Now with columns.</p>\n</body>') }, 'Board 1.2.0: columns');
    repo.tag('board-v1.2.0');
    await fl(page, (d) => d.follow());
    const moved = await until(async () => { const s = await fl(page, (d) => d.state); return s.moved && s.ready && s.version === 'board-v1.2.0' ? s : null; }, 60000);
    check(moved?.moved === 'The repository moved on since you looked: it names board-v1.2.0 now, not board-v1.1.0. What changes below is for board-v1.2.0.',
      `the repository moved on: Follow refused, the dialog looked again by itself and says so (${moved?.moved || JSON.stringify(await fl(page, (d) => d.state))})`);
    check(!(await pn(page, (p) => p.imported)), 'nothing was followed: not a version the person saw');
    check(moved?.changes[1] === '1 file differs from what main runs now.' && !moved.error, `What changes for the version named now (${moved?.changes[1]})`);
    await settle(page);
    await ishot(page, `sec-attach-moved-${THEME}`, { fullPage: false });
    await fl(page, (d) => d.follow());
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 60000, label: 'the Source section' });
    check(!(await pn(page, (p) => p.follow())), 'the dialog is gone');
    const v = await pn(page, (p) => p.source().view);
    check(v.rows.find((r) => r.id === 'version')?.text === 'board-v1.2.0' && v.rows.find((r) => r.id === 'follows')?.text === 'version tags board-v…', `the Source section: board-v1.2.0, the version the person saw last, following the release tags (${JSON.stringify(v.rows.map((r) => r.text))})`);
    const chip = await until(async () => { const c = await fr(page, TILE, (f) => f.deploy.importChip); return c?.text === 'Imported' ? c : null; }, 15000);
    check(chip?.version === 'board-v1.2.0', `the chip appears without a reload (${JSON.stringify(chip)})`);
    const served = await (await ctx.request.get(`${URL}/c/${TILE}/`)).text();
    check(served.includes('Released from the monorepo.'), 'main serves the repository\'s version');
    check(fs.readFileSync(path.join(WS, TILE, 'index.html'), 'utf8') === own['index.html'], 'the files here stay as they were');
    const rows = await pn(page, (p) => p.rows.map((r) => [r.name, r.code]));
    check(rows[0]?.[0] === 'main' && rows[0][1] === 'runs the import', `main runs the import (${JSON.stringify(rows)})`);
    await shotWin(page, `real-attach-following-${THEME}`);

    // the files here, with an editable deployment: not linked to the repository's history yet
    const add = pn(page, (p) => p.act('add'));
    await until(async () => ((await fr(page, TILE, (f) => !!f.dialog)) ? 1 : null), 10000);
    await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    await add;
    await waitFor(page, (t, s) => (t.frameFor(s)?.testApi()?.deploy.panel()?.rows || []).some((r) => r.name === 'dev'), TILE, { timeout: 30000, label: 'dev added' });
    await pn(page, (p) => p.select('dev'));
    const unlinked = await until(async () => { const s = await pn(page, (p) => p.standing('dev')); return s?.facts.includes('not linked to the repository') ? s : null; }, 20000);
    check(!!unlinked && /^Your files here are not linked to the repository's history yet\./.test(unlinked.blocks[0]), `dev's row: not linked yet (${JSON.stringify(unlinked?.facts)})`);
    check(JSON.stringify(unlinked?.commands) === JSON.stringify(['git fetch xbin-deploy', 'git merge --allow-unrelated-histories import/main']), `the two commands that link it (${JSON.stringify(unlinked?.commands)})`);
    await page.locator(`${sel} [data-standing-block]`).scrollIntoViewIfNeeded().catch(() => { });
    await shotWin(page, `real-attach-unlinked-${THEME}`);

    // 4. live reload paused first (it was on dev); Stop following; Resume live reload on main; an ordinary tile again
    const pz = pn(page, (p) => p.act('pause'));
    await until(async () => ((await fr(page, TILE, (f) => !!f.dialog)) ? 1 : null), 5000);
    if (await fr(page, TILE, (f) => !!f.dialog)) await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    await pz;
    check(!!(await until(async () => ((await pn(page, (p) => p.state))?.liveReload === '' ? 1 : null), 20000)), 'live reload paused');
    pn(page, (p) => p.source().act('detach'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.dialog, TILE, { label: 'Stop following: its question' });
    await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    await waitFor(page, (t, s) => !t.frameFor(s)?.testApi()?.deploy.panel()?.imported, TILE, { timeout: 30000, label: 'not imported any more' });
    const line = await until(async () => (await pn(page, (p) => p.detached)) || null, 10000);
    check(line === 'main keeps running board-v1.2.0. Resume live reload to make this an ordinary tile again.', `the line beside Resume live reload (${line})`);
    const head = await pn(page, (p) => p.header);
    const resume = (head?.actions || []).find((a) => /^resume/.test(a));
    check(!!resume, `the header offers Resume live reload (${JSON.stringify(head?.actions)})`);
    check(!(await fr(page, TILE, (f) => f.deploy.importChip)), 'the chip is gone');
    await shotWin(page, `real-attach-stopped-${THEME}`);
    const r = pn(page, (p, id) => p.act(id), resume === 'resume' ? 'resume/main' : resume);
    await until(async () => ((await fr(page, TILE, (f) => !!f.dialog)) ? 1 : null), 5000);
    if (await fr(page, TILE, (f) => !!f.dialog)) {
      const rq = await fr(page, TILE, (f) => f.dialog);
      check(/main/.test(rq?.title || ''), `its question (${rq?.title})`);
      await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
    }
    await r;
    const plain = await until(async () => { const s = await pn(page, (p) => p.state); return s?.liveReload === 'main' ? s : null; }, 30000);
    check(!!plain && !plain.import, 'live reload is on main again: an ordinary tile');
    check(!(await pn(page, (p) => p.source())) && !(await pn(page, (p) => p.detached)), 'no Source section, no line');
    await pn(page, (p) => p.select(''));
    await settle(page);
    check((await pn(page, (p) => p.actions().map((a) => a.label))).includes('Follow a git repository…'), 'and it may follow a repository again');

    await fr(page, TILE, (f) => f.closeTerminal());
    await closeTile(page, TILE);
    await closeCtx(ctx, page);

    // 5. a phone: the dialog inside the screen, its acts in reach
    const phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    await openShell(phone.page);
    await usePersonalScreen(phone.page);
    await openTile(phone.page, TILE);
    await fr(phone.page, TILE, (f) => f.open('deployments'));
    await waitFor(phone.page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.state, TILE, { timeout: 15000, label: 'the panel on a phone' });
    await pn(phone.page, (p) => p.select('')); // tile-wide, as a person taps it
    await settle(phone.page);
    await pn(phone.page, (p) => p.act('followRepo'));
    await waitFor(phone.page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.follow(), TILE, { label: 'the dialog on a phone' });
    await phone.page.locator(`${sel} bx-import-follow #src`).fill(SOURCE);
    check(!!(await until(async () => ((await fl(phone.page, (d) => d.state)).ready ? 1 : null), 60000)), 'found on a phone');
    const box = await phone.page.locator(`${sel} bx-import-follow .box`).boundingBox();
    const btn = await phone.page.locator(`${sel} bx-import-follow [data-act="follow"]`).boundingBox();
    check(box && box.x >= 0 && box.x + box.width <= 390 && btn && btn.y + btn.height <= 844, `390 px: the dialog inside the screen, Follow in reach (${JSON.stringify(box)} ${JSON.stringify(btn)})`);
    await ishot(phone.page, `real-attach-dialog-phone-390-${THEME}`, { fullPage: false });
    await fl(phone.page, (d) => d.close());
    await closeCtx(phone.ctx, phone.page);
  } finally {
    await remote.close();
  }
  done();
}

module.exports = { importAttach };

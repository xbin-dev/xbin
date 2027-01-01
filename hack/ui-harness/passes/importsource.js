// hack/ui-harness/passes/importsource.js — the Source section of an imported
// tile's Deploy panel (D290, ui.md §B), the imports API answered by
// ../import-fake.js on a tile the pass makes (apps/imp-src):
//   1. as a tile manager, every row of ui.md §B2's table — up to date,
//      installing, an update waiting its turn, one waiting for a person
//      (notify), review, failed, held, pinned, a failed check — each the
//      rows, the box and its buttons in words, the status bar chip, and a
//      screenshot of the window (import-source-<state>-manager-<theme>);
//   2. as a person with write access only: the same facts, no button they
//      can't use, Check for updates kept, one line saying who installs;
//   3. the deployments list: main "runs the import", no Deploy or Promote
//      onto it, Create an editable deployment and its line; the window's
//      first tool is Deploy when it opens with nothing to restore;
//   4. the acts: What changes (the fetch, then the panel's diff), Update
//      now (Installing…), Check for updates (the line after), the Updates
//      form (Install by themselves, 3 days: the settings request), the
//      Follows form, More (Roll back…, Hold updates, Stop following… and its
//      confirmation, cancelled), Create an editable deployment (its
//      confirmation, accepted: dev added, the list's action gone);
//   5. a phone (390 px): the section in the window's sheet, nothing wider
//      than the screen;
//   D297: a repository that moved — its box, Follow it there, the chip
//      (desktop); the old address answering again, its two buttons inside
//      the screen (phone). The acts on the real backend: importMoved.
// No xbind serves imports yet: every request the section makes is the
// fake's (fake.calls), the panel's own deployments state included.
const { URL, login, closeCtx, settle, sh, fr, waitFor, openShell, usePersonalScreen, openTile, checker, THEME } = require('../lib');
const { importFake, fixtures, ishot } = require('../import-fake');

const TILE = 'apps/imp-src';
const sel = `bx-frame[src="${TILE}"]`;
const pn = (page, fn, arg) => fr(page, TILE, (f, t, a) => new Function('p', 'arg', `return (${a.fn})(p, arg)`)(f.deploy.panel(), a.arg), { fn: fn.toString(), arg: arg ?? null });
const src = (page, fn, arg) => fr(page, TILE, (f, t, a) => new Function('s', 'arg', `return (${a.fn})(s, arg)`)(f.deploy.panel()?.source(), a.arg), { fn: fn.toString(), arg: arg ?? null });

// the window, wide and tall enough for the section and the list beside it
async function openWindow(page, w = 1100, h = 780) {
  await openTile(page, TILE);
  await fr(page, TILE, (f) => f.open('deployments'));
  // near the top of the screen: a window anchored low on the canvas runs past the viewport's bottom
  await fr(page, TILE, (f, t, a) => { if (f.pop) f.setPop({ x: 40, y: 64, w: a.w, h: a.h }); }, { w, h });
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 15000, label: 'the Source section' });
  await settle(page);
}
async function show(page, fake, item) {
  fake.set(TILE, item);
  await src(page, (s) => s.refresh());
  await settle(page);
}
const shotWin = (page, name) => ishot(page.locator(`${sel} .pop`).first(), name);
// an up-to-date item whose address redirects (state.moved, D297), found three days before the fixtures' now
const MOVED_TO = 'github.com/acme/tiles-renamed/calendar';
function movedItem(F, again) {
  const it = F.STATES.upToDate();
  it.state.moved = { to: MOVED_TO, url: 'https://github.com/acme/tiles-renamed', since: F.at(-3 * 1440), from: it.import.url, ...(again ? { again: true } : {}) };
  return it;
}

async function importSource(browser) {
  const { check, done } = checker('import-source');
  const F = await fixtures();
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
  const fake = await importFake(page);
  const made = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: TILE, title: 'imp-src' } });
  check(made.ok() || made.status() === 409, `the tile exists (${made.status()})`);
  fake.set(TILE, F.STATES.upToDate());
  await openShell(page);
  await usePersonalScreen(page);

  // 3 (first): the window opens on Deploy when there is nothing to restore
  await openTile(page, TILE);
  await fr(page, TILE, (f) => f.open());
  await waitFor(page, (t, s) => t.frameFor(s)?.testApi()?.layout === 'deployments', TILE, { timeout: 15000, label: 'Deploy first' });
  check(true, 'an imported tile\'s window with nothing to restore opens on its Deploy panel');
  await openWindow(page);

  // 1. every state, as a tile manager
  const WANT = {
    upToDate: { box: null, chip: 'Imported' },
    installing: { box: 'Installing 8c1d2aa…', chip: 'Update available' },
    available: { box: 'First seen 5 hours ago. It installs by itself in 19 hours.', buttons: ['Update now', 'What changes'], chip: 'Update available' },
    waiting: { box: 'First seen 5 hours ago. It waits for you.', buttons: ['Update now', 'What changes'], chip: 'Update waiting for you' },
    review: { box: '8c1d2aa asks for another partition mode.', buttons: ['Review and update'], chip: 'Update waiting for you' },
    failed: { box: '8c1d2aa: the backend didn\'t build. main keeps running 3f2a1c9.', buttons: ['Show the log', 'Try again'], chip: 'Update failed' },
    held: { box: /^Updates are held at 3f2a1c9 since \d+ December( \d{4})? \(rolled back by ana\)\.$/, buttons: ['Resume updates'], chip: 'Updates held' },
    pinned: { box: 'Pinned to v1.2.0: it doesn\'t update.', buttons: ['Follow version tags'], chip: 'Imported' },
    checkFailed: { box: /^The last check failed 3 hours ago: couldn't reach github\.com\. Next try in (1 hour|59 minutes|60 minutes)\.$/, chip: 'Imported' },
  };
  // the fixtures' times are relative to their NOW: shift them to this run's clock
  const shift = (it) => JSON.parse(JSON.stringify(it), (k, v) => (typeof v === 'string' && /^\d{4}-\d\d-\d\dT[\d:.]+Z$/.test(v) ? new Date(Date.parse(v) - F.NOW + Date.now()).toISOString() : v));
  for (const [name, want] of Object.entries(WANT)) {
    await show(page, fake, shift(F.STATES[name]()));
    const v = await src(page, (s) => s.view);
    const boxText = v.box?.text ?? null;
    const okBox = want.box === null ? boxText === null : want.box instanceof RegExp ? want.box.test(boxText || '') : boxText === want.box;
    check(okBox, `${name}: the box says ${JSON.stringify(boxText)}`);
    if (want.buttons) check(JSON.stringify(v.box?.actions) === JSON.stringify(want.buttons), `${name}: its buttons ${JSON.stringify(v.box?.actions)}`);
    check(v.note === '', `${name}: a tile manager reads no "who installs" line`);
    const chip = await fr(page, TILE, (f) => f.deploy.importChip);
    check(chip?.text === want.chip && !!chip?.version, `${name}: the chip "${chip?.text}" "${chip?.version}"`);
    check(!/·/.test(await src(page, (s) => s.text())), `${name}: no middle dot in the section`);
    if (name === 'pinned') check(JSON.stringify(v.rows.map((r) => r.label)) === JSON.stringify(['Repository', 'Folder', 'Follows', 'Version', 'Checked']), `pinned: the rows ${v.rows.map((r) => r.label)} (no Updates row: a pin never updates)`);
    await shotWin(page, `import-source-${name}-manager-${THEME}`);
  }

  // D297: a repository that moved: its box and Follow it there, nothing under Repository
  // (on the real backend, with the acts: importMoved)
  await show(page, fake, shift(movedItem(F, false)));
  const mv = await src(page, (s) => s.view);
  check(mv.kind === 'moved' && mv.rows.find((r) => r.id === 'repo')?.sub === '', `moved: nothing under Repository, the box says it (${mv.kind})`);
  check(mv.box?.text === `github.com/acme/tiles/calendar answers at ${MOVED_TO} now. Updates wait until you follow it there.` &&
    JSON.stringify(mv.box?.actions) === JSON.stringify(['Follow it there']), `moved: the box and its one button (${mv.box?.text} / ${mv.box?.actions})`);
  check((await fr(page, TILE, (f) => f.deploy.importChip))?.text === 'Repository moved', 'moved: the chip asks for a person');
  check(!/·/.test(await src(page, (s) => s.text())), 'moved: no middle dot in the section');
  await shotWin(page, `r2-gomod-source-moved-manager-${THEME}`);

  // 2. as a person with write access only
  for (const name of ['available', 'failed', 'held']) {
    await show(page, fake, F.asWriter(shift(F.STATES[name]())));
    const v = await src(page, (s) => s.view);
    check(v.note === 'A tile manager installs updates and changes these settings.', `${name} (writer): the line saying who installs`);
    check(!(v.box?.actions || []).some((a) => /Update now|Try again|Resume|Review/.test(a)), `${name} (writer): no button they can't use (${v.box?.actions})`);
    check(v.rows.filter((r) => r.action).map((r) => r.action).join() === 'Check for updates', `${name} (writer): Check for updates stays, nothing else on the rows`);
    check(v.more.length === 0, `${name} (writer): no More menu`);
    await shotWin(page, `import-source-${name}-writer-${THEME}`);
  }

  // 3. the list: main runs the import, the editable deployment's action
  await show(page, fake, shift(F.STATES.available()));
  await pn(page, (p) => p.select('main'));
  await settle(page);
  const list = await pn(page, (p) => ({ rows: p.rows.map((r) => [r.name, r.code]), actions: p.actions().map((a) => a.id), text: p.text() }));
  check(JSON.stringify(list.rows) === JSON.stringify([['main', 'runs the import']]), `main runs the import (${JSON.stringify(list.rows)})`);
  check(!list.actions.includes('deploy') && !list.actions.includes('promote'), `main has no Deploy or Promote (${list.actions})`);
  check(list.text.includes('Create an editable deployment') && list.text.includes('you can change and run beside main'), 'the list ends with Create an editable deployment and its line');
  await shotWin(page, `import-source-main-runs-the-import-${THEME}`);

  // 4. the acts
  await src(page, (s) => s.act('diff'));
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.diff?.files, TILE, { label: 'What changes: the diff' });
  const diff = await pn(page, (p) => ({ ...p.diff, actions: p.actions().map((a) => a.label) }));
  check(diff.files === 2 && diff.checkpoint === 'c:8c1d2aa', `What changes: the panel's diff to the fetched version (${JSON.stringify(diff)})`);
  check(diff.actions[0] === 'Update to 8c1d2aa', `the diff's own act is the update (${diff.actions})`);
  check(fake.calls.some(([m, p, b]) => p === '/imports/fetch' && b.commit === F.C.next), 'What changes fetched the version first (POST /imports/fetch)');
  await shotWin(page, `import-source-what-changes-${THEME}`);

  await src(page, (s) => s.act('update'));
  await settle(page);
  const upd = fake.calls.filter(([, p]) => p === '/imports/update').pop();
  check(upd && upd[2].to === F.C.next && upd[2].expect === F.C.cur, `Update now sends to and expect (${JSON.stringify(upd?.[2])})`);
  const inst = await src(page, (s) => s.view);
  check(inst.kind === 'installing' && /^Installing 8c1d2aa…$/.test(inst.box?.text || ''), `then the box says Installing (${inst.box?.text})`);
  await shotWin(page, `import-source-update-now-installing-${THEME}`);

  await show(page, fake, shift(F.STATES.upToDate()));
  await src(page, (s) => s.act('check'));
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.said, TILE, { label: 'the line after a check' });
  check((await src(page, (s) => s.said)) === 'Checked: no newer version.', 'Check for updates: the line after it');

  await src(page, (s) => s.act('policy'));
  await settle(page);
  check((await src(page, (s) => s.form?.kind)) === 'policy', 'Change… on Updates opens the form in place');
  await page.locator(`${sel} bx-import-source input[value="auto"]`).check();
  await settle(page);
  await page.locator(`${sel} bx-import-source #wait`).selectOption('72h');
  await shotWin(page, `import-source-updates-form-${THEME}`);
  await src(page, (s) => s.save());
  const pol = fake.calls.filter(([, p]) => p === '/imports/settings').pop();
  check(pol && pol[2].policy?.mode === 'auto' && pol[2].policy?.wait === '72h', `Save sends the policy (${JSON.stringify(pol?.[2])})`);
  const upRow = (await src(page, (s) => s.view)).rows.find((r) => r.id === 'updates');
  check(upRow?.text === 'Install by themselves, 3 days after a version is first seen.' && upRow.sub === 'This tile\'s own setting.', `the row then says so (${upRow?.text} / ${upRow?.sub})`);

  fake.resolve = async () => ({ status: 200, body: F.resolveFolder() });
  await src(page, (s) => s.act('follow'));
  await waitFor(page, (t, s) => t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.form?.loading === false, TILE, { label: 'the Follows form' });
  const opts = await page.locator(`${sel} bx-import-source .form select option`).allTextContents();
  check(opts.includes('branch main') && opts.includes('version tags (newest v1.3.0)') && opts.includes('only v1.2.0 (pinned)'), `Change… on Follows: the repository's choices (${opts.join(' | ')})`);
  await shotWin(page, `import-source-follows-form-${THEME}`);
  await page.keyboard.press('Escape');
  await settle(page);
  check((await src(page, (s) => s.form)) === null, 'Escape closes the form, nothing sent');

  await src(page, (s) => s.openMore());
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.menu, TILE, { label: 'More' }).catch(() => {});
  const menu = await fr(page, TILE, (f) => (f.menu?.items || []).map((i) => i.label));
  check(JSON.stringify(menu) === JSON.stringify(['Roll back to 1e9d0aa…', 'Hold updates', 'Stop following this repository…']), `More: ${JSON.stringify(menu)}`);
  await shotWin(page, `import-source-more-menu-${THEME}`);
  await fr(page, TILE, (f) => f.closeMenu());
  src(page, (s) => s.act('detach'));
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.dialog, TILE, { label: 'Stop following: its confirmation' });
  const dlg = await fr(page, TILE, (f) => f.dialog);
  check(/keeps running 3f2a1c9 and stops updating\. It becomes a tile you edit here\. You can make it follow the repository again later with Follow a git repository in its Deploy panel\.$/.test(dlg?.message || ''), `Stop following asks first (${dlg?.message})`);
  await ishot(page, `import-source-stop-following-confirm-${THEME}`, { fullPage: false });
  await fr(page, TILE, (f) => { f.answerDialog(null, {}); return true; });
  await settle(page);
  check(!fake.calls.some(([, p]) => p === '/imports/detach'), 'cancelled: nothing sent');

  pn(page, (p) => p.createEditable());
  await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi()?.dialog, TILE, { label: 'Create an editable deployment: its confirmation' });
  const add = await fr(page, TILE, (f) => f.dialog);
  check(/Add deployment dev/.test(add?.title || ''), `Create an editable deployment confirms the add (${add?.title})`);
  await ishot(page, `import-source-editable-confirm-${THEME}`, { fullPage: false });
  await fr(page, TILE, (f) => { f.answerDialog('ok', {}); return true; });
  await waitFor(page, (t, s) => (t.frameFor(s)?.testApi()?.deploy.panel()?.rows || []).some((r) => r.name === 'dev'), TILE, { label: 'dev added' });
  const sent = fake.calls.filter(([, p, b]) => p === '/deployments/add' && !b.dryRun).pop();
  check(sent && sent[2].from === 'work-tree' && sent[2].attach === true && sent[2].deployment === 'dev', `the add route: the work tree, live reload attached (${JSON.stringify(sent?.[2])})`);
  check(!(await pn(page, (p) => p.text())).includes('Create an editable deployment'), 'with one, the list\'s action is gone');
  await waitFor(page, (t, s) => t.frameFor(s)?.testApi()?.deploy.importChip?.hidesLive === false, TILE, { label: 'the live reload chip back' });
  check(true, 'the work tree filled: the import item reloads, and the live reload chip is back beside the import\'s');
  await shotWin(page, `import-source-with-editable-${THEME}`);
  await closeCtx(ctx, page);

  // 5. a phone
  const phone = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  const pf = await importFake(phone.page);
  pf.set(TILE, shift(F.STATES.available()));
  await openShell(phone.page);
  await usePersonalScreen(phone.page);
  await openTile(phone.page, TILE);
  await fr(phone.page, TILE, (f) => f.open('deployments'));
  await waitFor(phone.page, (t, s) => !!t.frameFor(s)?.testApi()?.deploy.panel()?.source()?.view, TILE, { timeout: 15000, label: 'the Source section on a phone' });
  await settle(phone.page);
  const wide = await phone.page.evaluate(() => {
    const shell = document.querySelector('bx-shell');
    const walk = (root, out) => { for (const el of root.querySelectorAll('*')) { const r = el.getBoundingClientRect(); if (r.width && r.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot, out); } return out; };
    const frame = shell.testApi().frameFor('apps/imp-src');
    const src = frame?.shadowRoot?.querySelector('bx-deployments')?.shadowRoot?.querySelector('bx-import-source');
    return src ? walk(src.shadowRoot, []) : ['no section'];
  });
  check(wide.length === 0, `390 px: nothing of the section wider than the screen (${wide.slice(0, 4).join(', ')})`);
  await ishot(phone.page, `import-source-available-phone-390-${THEME}`, { fullPage: false });
  // the moved box whose old address answers again: two buttons naming addresses, inside the screen
  pf.set(TILE, shift(movedItem(F, true)));
  await src(phone.page, (s) => s.refresh());
  await settle(phone.page);
  const wideMoved = await phone.page.evaluate(() => {
    const src = document.querySelector('bx-shell').testApi().frameFor('apps/imp-src')?.shadowRoot?.querySelector('bx-deployments')?.shadowRoot?.querySelector('bx-import-source');
    const box = src?.shadowRoot?.querySelector('[data-state="moved"]');
    if (!box) return ['no box'];
    return [box, ...box.querySelectorAll('*')].filter((el) => { const r = el.getBoundingClientRect(); return r.width && r.right > innerWidth + 1; }).map((el) => el.tagName + '.' + el.className);
  });
  check(wideMoved.length === 0, `390 px: the moved box and its two buttons inside the screen (${wideMoved.slice(0, 4).join(', ')})`);
  await ishot(phone.page, `r2-gomod-source-moved-phone-390-${THEME}`, { fullPage: false });
  pf.set(TILE, F.asWriter(shift(F.STATES.failed())));
  await src(phone.page, (s) => s.refresh());
  await settle(phone.page);
  await ishot(phone.page, `import-source-failed-writer-phone-390-${THEME}`, { fullPage: false });
  await closeCtx(phone.ctx, phone.page);
  done();
}

module.exports = { importSource };

// hack/ui-harness/passes/codeedit.js — the tile window's editor (D286), the
// way a person drives it, on a tile the pass makes (apps/codeedit, its
// notes.md and main.go committed):
//   - a file opens in the editor, writable for the admin (terminal level):
//     typing is on disk about a second later, the head says Saved, the
//     tab's word says unsaved meanwhile; Ctrl/Cmd+S saves at once and never
//     reaches the shell's own Ctrl/Cmd+S;
//   - the gutter marks the changed line against HEAD; a click shows what
//     was there and Revert this change puts it back (and on disk);
//   - autosave off (the head's switch, the person's pref): typing waits for
//     Ctrl/Cmd+S; the file changed on disk meanwhile: the save is refused,
//     both texts shown as a diff — Keep mine writes mine, Take theirs shows
//     theirs and writes nothing;
//   - a clean buffer follows a change on disk, the cursor kept on its line;
//   - New file from Files: created empty, opened as a tab, its line new;
//   - a proposal (code-buffers.js propose, staged through the test
//     surface): two chunks, one accepted and one rejected → 'some', only
//     the accepted one on disk; a proposal for a new file opens its tab and
//     Accept all creates it;
//   - the inline edit with a fake provider (Ctrl/Cmd+K): the prompt, the
//     stream, Ctrl/Cmd+Enter accepts; again, Esc rejects; no provider, no
//     command; Ctrl/Cmd+L sends bx-assist-open with the selection;
//   - a reader (infra1, read on the tile): the file read-only, typing
//     changes nothing, the gutter marks all the same;
//   - a phone's width: the editor in the sheet, its head wrapped.
// Needs $WS (the harness workspace). Screenshots code-edit-*-<theme>.png:
// run it in both themes (HARNESS_THEME=light).
const path = require('path');
const { execFileSync } = require('child_process');
const { URL, fs, sleep, login, closeCtx, settle, fr, waitFor, openShell, usePersonalScreen, openTile, closeTile, shotEl, checker, THEME } = require('../lib');

const T = 'apps/codeedit';
const sel = `bx-frame[src="${T}"]`;
const WS = process.env.WS || '';
const PREF = `${URL}/api/xbin/prefs/${encodeURIComponent(`term:${T.replaceAll('/', ':')}`)}`;
const NOTES = Array.from({ length: 24 }, (_, i) => `- note ${i + 1}`).join('\n') + '\n';
const BOX = { x: 260, y: 90, w: 1100, h: 700 }; // the window, on screen (viewport 1600 × 1000), as tileIde's
const MAIN = 'package main\n\nfunc main() {\n\tvalue := compute()\n\tprintln(value)\n}\n\nfunc compute() int { return 41 }\n';

// the editor of a file tab, as the window's test surface reads it
const ed = (page, file) => fr(page, T, (f, t, p) => {
  const e = f.code.editor(p);
  return { open: e.open, text: e.text, save: e.save, writable: e.writable, gone: e.gone, marks: e.marks, chunks: e.chunks, conflict: e.conflict, prompt: e.prompt, cursor: e.cursor, inlineOffered: e.inlineOffered };
}, file);
const edDo = (page, file, what, arg) => fr(page, T, (f, t, a) => { const e = f.code.editor(a.file); return e[a.what](...(a.arg ?? [])); }, { file, what, arg });
const view = (page) => page.locator(`${sel} bx-code-view`).first();
async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(120);
  }
}
const onDisk = (file) => fs.readFileSync(path.join(WS, T, file), 'utf8');
const git = (...a) => execFileSync('git', ['-C', path.join(WS, T), ...a], { env: { ...process.env, GIT_AUTHOR_NAME: 'Harness', GIT_AUTHOR_EMAIL: 'h@example.org', GIT_COMMITTER_NAME: 'Harness', GIT_COMMITTER_EMAIL: 'h@example.org' } });

async function openFile(page, file) {
  await fr(page, T, (f, t, p) => f.ide.openFile(p), file);
  return until(async () => { const s = await ed(page, file); return s.open ? s : null; }, `${file} in the editor`);
}
// the editor's end of its text, with the keyboard there
async function toEnd(page, file) {
  const s = await ed(page, file);
  await edDo(page, file, 'select', [s.text.length]);
  await settle(page);
}

async function codeEdit(browser) {
  const { check, skip, done } = checker(`code-edit-${THEME}`);
  if (!WS) { skip('no $WS: the pass reads and changes the tile’s files on disk'); done(); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const api = (method, p, data) => ctx.request.fetch(`${URL}/api/xbin/${p}`, { method, data });
  try {
    const mk = await api('POST', 'create', { path: T, title: 'codeedit' });
    check(mk.ok() || mk.status() === 409, `the tile exists (${mk.status()})`);
    const dir = path.join(WS, T);
    for (let i = 0; i < 100 && !fs.existsSync(path.join(dir, 'xbin.json')); i++) await sleep(100);
    // the same start on a rerun: what an earlier run made is gone, HEAD holds these two
    for (const d of ['src', 'docs']) fs.rmSync(path.join(dir, d), { recursive: true, force: true });
    fs.writeFileSync(path.join(dir, 'notes.md'), NOTES);
    fs.writeFileSync(path.join(dir, 'main.go'), MAIN);
    git('add', '-A');
    git('commit', '-q', '--allow-empty', '-m', 'notes and main');
    await api('PUT', 'access', { tile: T, kind: 'user', id: 'infra1', level: 'read' });
    await api('PUT', 'prefs/editor', { autosave: true });

    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, T);
    await fr(page, T, (f, t, b) => { f.open('code'); f.setPop(b); }, BOX);
    await page.evaluate(() => {
      window.__shellKeys = 0; window.__assist = [];
      window.addEventListener('keydown', (e) => { if ((e.ctrlKey || e.metaKey) && e.key === 's') window.__shellKeys++; });
      document.addEventListener('bx-assist-open', (e) => window.__assist.push(e.detail));
    });

    // ---- a file, typed into, saved by itself ----
    let s = await openFile(page, 'notes.md');
    check(!!s && s.writable && s.text === NOTES && s.save.rev.length === 64, `notes.md opens in the editor, writable, at its rev (${JSON.stringify(s && { w: s.writable, rev: s.save.rev })})`);
    check(await view(page).evaluate((el) => !!el.shadowRoot.querySelector('.cm-content [class*="tk-"]')), 'the file is highlighted (markdown)');
    await toEnd(page, 'notes.md');
    await page.keyboard.type('- typed by the pass');
    s = await ed(page, 'notes.md');
    check(s.save.state === 'dirty' && s.save.note === 'unsaved', `right after typing: unsaved, the tab says so (${JSON.stringify(s.save)})`);
    const tabNote = await page.locator(`${sel} .ptab[data-ref="f:notes.md"] .note`).textContent().catch(() => '');
    check(tabNote === 'unsaved', `the tab's word: "${tabNote}"`);
    // (the file is on disk before the save's answer is back in the page: the head says Saved a moment after, a long one on a loaded machine)
    const saved = await until(async () => { const e = onDisk('notes.md').endsWith('- typed by the pass') ? await ed(page, 'notes.md') : null; return e && e.save.state === 'saved' ? e : null; }, 'autosave', 8000)
      || await ed(page, 'notes.md');
    check(!!saved && saved.save.state === 'saved' && saved.save.words === 'Saved', `on disk about a second later, the head says Saved (${JSON.stringify(saved?.save)})`);
    // ---- the gutter against HEAD, its look back, Revert ----
    const marks = await until(async () => { const x = await ed(page, 'notes.md'); return x.marks.length ? x.marks : null; }, 'the marks');
    check(!!marks && marks.some((m) => m.line === 25 && m.kind === 'mod'), `the gutter marks the changed last line against HEAD (${JSON.stringify(marks)})`);
    await view(page).locator('.cm-chg-gutter .cm-chg.mod').first().click();
    const peek = await until(() => view(page).evaluate((el) => el.shadowRoot.querySelector('.cm-peek')?.textContent || null), 'the look back');
    check(!!peek && peek.includes('Before') && peek.includes('Revert this change'), `a click on the mark shows what was there, with Revert (${peek})`);
    await shotEl(page, `${sel} .pop`, `code-edit-gutter-${THEME}`);
    await view(page).locator('.cm-peek button[data-act="revert"]').click();
    const reverted = await until(async () => (onDisk('notes.md') === NOTES ? ed(page, 'notes.md') : null), 'the revert written', 8000);
    check(!!reverted && reverted.text === NOTES, 'Revert this change puts HEAD\'s line back, and it is written');
    check(!!(await until(async () => ((await ed(page, 'notes.md')).marks.length === 0 ? true : null), 'no marks')), 'then no line is marked');
    // ---- autosave off (the person's pref): typing waits for Ctrl/Cmd+S, which never reaches the shell ----
    await view(page).locator('.head .auto input').click();
    check(!(await ed(page, 'notes.md')).save.autosave && (await (await api('GET', 'prefs/editor')).json()).autosave === false, 'the head\'s switch turns autosave off, saved as the person\'s pref');
    await toEnd(page, 'notes.md');
    await page.keyboard.type('x');
    await sleep(1600);
    s = await ed(page, 'notes.md');
    check(!onDisk('notes.md').endsWith('x') && s.save.state === 'dirty' && /Ctrl\+S saves/.test(s.save.words), `with autosave off, typing waits (${s.save.words})`);
    await page.keyboard.press('Control+s');
    check(!!(await until(async () => (onDisk('notes.md').endsWith('x') ? true : null), 'Ctrl+S', 8000)), 'Ctrl+S writes it');
    check((await page.evaluate(() => window.__shellKeys)) === 0, 'Ctrl+S in the editor never reaches the shell\'s own binding');

    // ---- a conflict: Keep mine, then Take theirs ----
    await toEnd(page, 'notes.md');
    await page.keyboard.type(' mine');
    const theirs = NOTES.replace('- note 3\n', '- note 3, changed on disk\n');
    fs.writeFileSync(path.join(dir, 'notes.md'), theirs);
    await sleep(700);
    await edDo(page, 'notes.md', 'focus');
    await page.keyboard.press('Control+s');
    const conflict = await until(async () => { const x = await ed(page, 'notes.md'); return x.conflict ? x : null; }, 'the conflict');
    check(!!conflict && conflict.save.state === 'conflict' && conflict.conflict.theirs === theirs && /^-- note 3, changed on disk$/m.test(conflict.conflict.patch) && /^\+x mine$/m.test(conflict.conflict.patch),
      `a save over a newer file is refused and shows both as a diff (${JSON.stringify(conflict && { st: conflict.save.state, patch: conflict.conflict.patch.slice(0, 300) })})`);
    check(onDisk('notes.md') === theirs, 'nothing was overwritten');
    check(await view(page).evaluate((el) => !!el.shadowRoot.querySelector('.conflict button[data-act="keep"]') && !!el.shadowRoot.querySelector('.conflict pre.diff .a')), 'the conflict shows Keep mine, Take theirs and the diff');
    await shotEl(page, `${sel} .pop`, `code-edit-conflict-${THEME}`);
    await view(page).locator('.conflict button[data-act="keep"]').click();
    check(!!(await until(async () => (onDisk('notes.md').endsWith('x mine') ? true : null), 'keep mine')), 'Keep mine writes the person\'s text');
    await toEnd(page, 'notes.md');
    await page.keyboard.type(' again');
    const theirs2 = onDisk('notes.md').replace('- note 1\n', '- note 1 from a terminal\n');
    fs.writeFileSync(path.join(dir, 'notes.md'), theirs2);
    await sleep(700);
    await edDo(page, 'notes.md', 'focus');
    await page.keyboard.press('Control+s');
    await until(async () => ((await ed(page, 'notes.md')).conflict ? true : null), 'the second conflict');
    await view(page).locator('.conflict button[data-act="theirs"]').click();
    s = await until(async () => { const x = await ed(page, 'notes.md'); return x.text === theirs2 && !x.conflict ? x : null; }, 'take theirs');
    check(!!s && ['clean', 'saved'].includes(s.save.state) && onDisk('notes.md') === theirs2, `Take theirs: the disk's text in the editor, nothing written (${JSON.stringify(s?.save)})`);
    await view(page).locator('.head .auto input').click();
    check((await ed(page, 'notes.md')).save.autosave, 'autosave on again');

    // ---- a clean buffer follows the disk, the cursor on its line ----
    await edDo(page, 'notes.md', 'select', [(await ed(page, 'notes.md')).text.indexOf('- note 10')]);
    const before = (await ed(page, 'notes.md')).cursor.cursor.line;
    const moved = 'added on top by a terminal\n' + onDisk('notes.md');
    fs.writeFileSync(path.join(dir, 'notes.md'), moved);
    s = await until(async () => { const x = await ed(page, 'notes.md'); return x.text === moved ? x : null; }, 'the disk followed', 12000);
    check(!!s && s.cursor.cursor.line === before + 1 && ['clean', 'saved'].includes(s.save.state), `a clean buffer takes the disk's text, the cursor stays on its line (${before} → ${s?.cursor.cursor.line})`);

    // ---- New file from Files ----
    await fr(page, T, (f) => { if (f.ide.side !== 'files') f.ide.openTool('files'); });
    const nf = page.locator(`${sel} bx-code-tree button.nf`);
    check(!!(await until(() => nf.isVisible(), 'the New file button')), 'Files offers New file to a person who may write');
    await nf.click();
    await page.locator(`${sel} bx-code-tree .newfile input`).fill('src/new.txt');
    await page.keyboard.press('Enter');
    check(!!(await until(async () => (fs.existsSync(path.join(dir, 'src/new.txt')) ? true : null), 'the new file')), 'Enter creates it (empty, its folder made)');
    s = await until(async () => { const x = await ed(page, 'src/new.txt'); return x.open ? x : null; }, 'its tab');
    const panes = await fr(page, T, (f) => f.ide.panes.flatMap((p) => p.tabs));
    check(!!s && panes.includes('f:src/new.txt') && s.writable, `it opens as a tab (${JSON.stringify(panes)})`);
    s = await until(async () => { const x = await ed(page, 'src/new.txt'); return x.marks.length ? x : null; }, 'its marks');
    check(!!s && s.marks.every((m) => m.kind === 'add'), `an untracked file: every line new (${JSON.stringify(s?.marks)})`);
    await edDo(page, 'src/new.txt', 'focus');
    await page.keyboard.type('hello');
    check(!!(await until(async () => (onDisk('src/new.txt') === 'hello' ? true : null), 'typed into the new file', 8000)), 'what is typed in it is saved');
    await fr(page, T, (f) => { if (f.ide.side) f.ide.openTool(f.ide.side); });

    // ---- a proposal: one chunk accepted, one rejected ----
    const base = onDisk('notes.md');
    const proposed = base.replace('- note 5\n', '- note 5, proposed\n').replace('- note 20\n', '- note 20, proposed\n');
    await fr(page, T, (f, t, a) => f.code.stageProposal('notes.md', a.proposed, 'Tidy the notes'), { proposed });
    s = await until(async () => { const x = await ed(page, 'notes.md'); return x.chunks.length === 2 ? x : null; }, 'the proposal');
    check(!!s && s.text === base, 'a proposal is shown as two chunks; nothing of it is in the text');
    const panel = await view(page).evaluate((el) => el.shadowRoot.querySelector('.cm-pend-panel')?.textContent || '');
    check(/2 proposed changes: Tidy the notes/.test(panel) && /Accept all/.test(panel) && /Reject all/.test(panel), `the bar: how many, Accept all, Reject all (${panel})`);
    check(onDisk('notes.md') === base, 'nothing of a proposal is written before it is accepted');
    const open = await fr(page, T, (f) => f.code.open);
    check(open.some((o) => o.path === 'notes.md' && o.pending), `buffers.open() says it is pending (${JSON.stringify(open)})`);
    await shotEl(page, `${sel} .pop`, `code-edit-proposal-${THEME}`);
    const [c1, c2] = s.chunks;
    await view(page).locator(`.cm-pend[data-chunk="${c1.id}"] button[data-act="accept"]`).click();
    await view(page).locator(`.cm-pend[data-chunk="${c2.id}"] button[data-act="reject"]`).click();
    const result = await until(() => fr(page, T, (f) => f.code.proposalResult('notes.md')), 'the proposal decided');
    check(result?.accepted === 'some', `one accepted, one rejected: {accepted: 'some'} (${JSON.stringify(result)})`);
    check(!!(await until(async () => (onDisk('notes.md').includes('- note 5, proposed') ? true : null), 'the accepted chunk written', 8000)) && !onDisk('notes.md').includes('- note 20, proposed'),
      'the accepted chunk is saved; the rejected one is nowhere');
    // a new file, proposed
    await fr(page, T, (f) => f.code.stageProposal('docs/plan.md', '# Plan\n\nship the editor\n', 'A plan'));
    s = await until(async () => { const x = await ed(page, 'docs/plan.md'); return x.open && x.chunks.length ? x : null; }, 'the new file\'s proposal');
    const tabs = await fr(page, T, (f) => f.ide.panes.flatMap((p) => p.tabs));
    check(!!s && tabs.includes('f:docs/plan.md') && !fs.existsSync(path.join(dir, 'docs/plan.md')), `a proposal for a new file opens its tab, nothing on disk yet (${JSON.stringify(tabs)})`);
    await view(page).locator('.cm-pend-panel button[data-act="accept-all"]').click();
    check(!!(await until(async () => (fs.existsSync(path.join(dir, 'docs/plan.md')) && onDisk('docs/plan.md') === '# Plan\n\nship the editor\n' ? true : null), 'created', 8000)), 'Accept all creates it');
    check((await fr(page, T, (f) => f.code.proposalResult('docs/plan.md')))?.accepted === 'all', 'and the proposal says all');

    // ---- the inline edit, with a fake provider ----
    await openFile(page, 'main.go');
    check((await fr(page, T, (f) => f.code.inline)) === 'real' && (await ed(page, 'main.go')).inlineOffered, 'the window registered the connector\'s inline edit with its first file: Ctrl/Cmd+K is offered (D287)');
    await fr(page, T, (f) => f.code.fakeInline(null));
    check(!(await ed(page, 'main.go')).inlineOffered, 'no inline provider: Ctrl/Cmd+K is not offered');
    await fr(page, T, (f) => f.code.fakeInline(['const answer', ' = 42', '']));
    const m0 = (await ed(page, 'main.go')).text;
    const at = m0.indexOf('return 41');
    await edDo(page, 'main.go', 'select', [at, at + 'return 41'.length]);
    await page.keyboard.press('Control+k');
    check(!!(await until(() => view(page).locator('.cm-inline input').isVisible(), 'the prompt')), 'Ctrl/Cmd+K opens the prompt at the selection');
    await page.keyboard.type('a named constant');
    await page.keyboard.press('Enter');
    s = await until(async () => { const x = await ed(page, 'main.go'); const c = x.chunks.find((k) => k.group === 'i'); return c && !c.streaming ? x : null; }, 'the inline edit streamed');
    const calls = await fr(page, T, (f) => f.code.inlineCalls);
    check(calls.length === 1 && calls[0].selected === 'return 41' && calls[0].instruction === 'a named constant' && calls[0].path === 'main.go' && calls[0].before.endsWith('func compute() int { '),
      `the provider gets the selection, the text around it and the words (${JSON.stringify(calls[0] && { ...calls[0], before: calls[0].before.slice(-30), after: calls[0].after })})`);
    check(!!s && s.chunks.find((k) => k.group === 'i').insert === 'const answer = 42' && s.text === m0, 'its text streams into a pending change; the file is as it was');
    await shotEl(page, `${sel} .pop`, `code-edit-inline-${THEME}`);
    await page.keyboard.press('Control+Enter');
    s = await until(async () => { const x = await ed(page, 'main.go'); return x.text.includes('{ const answer = 42 }') && !x.chunks.length ? x : null; }, 'accepted');
    check(!!s, 'Ctrl/Cmd+Enter accepts it into the text');
    check(!!(await until(async () => (onDisk('main.go').includes('const answer = 42') ? true : null), 'written', 8000)), 'and it is saved');
    const m1 = (await ed(page, 'main.go')).text;
    await edDo(page, 'main.go', 'select', [m1.indexOf('println'), m1.indexOf('println') + 7]);
    await page.keyboard.press('Control+k');
    await until(() => view(page).locator('.cm-inline input').isVisible(), 'the prompt again');
    await page.keyboard.type('log it');
    await page.keyboard.press('Enter');
    await until(async () => { const c = (await ed(page, 'main.go')).chunks.find((k) => k.group === 'i'); return c && !c.streaming ? true : null; }, 'streamed again');
    await page.keyboard.press('Escape');
    s = await until(async () => { const x = await ed(page, 'main.go'); return !x.chunks.length ? x : null; }, 'rejected');
    check(!!s && s.text === m1, 'Esc rejects it: the text as it was');
    // Ctrl/Cmd+L: the selection to the assistant
    await edDo(page, 'main.go', 'select', [m1.indexOf('compute()'), m1.indexOf('compute()') + 9]);
    await page.keyboard.press('Control+l');
    const sent = await page.evaluate(() => window.__assist.slice(-1)[0] || null);
    check(!!sent && sent.component === T && sent.path === 'main.go' && sent.selection.text === 'compute()', `Ctrl/Cmd+L sends bx-assist-open with the selection (${JSON.stringify(sent)})`);
    // the window opens the Assistant beside the editor with the selection as a part (D287; codeAssist drives it): settled before typing on
    check(!!(await until(async () => ((await page.locator(`${sel} bx-assist .part`).count()) > 0 ? true : null), 'the Assistant\'s part')), 'and the window\'s Assistant opens with it as a part of the next message');
    await settle(page);
    await fr(page, T, (f) => f.code.realInline());
    const act = await fr(page, T, (f) => f.code.active);
    check(act?.path === 'main.go' && act.selection.text === 'compute()' && act.cursor.line === 4, `buffers.active(): the focused file, its selection and cursor (${JSON.stringify(act)})`);

    // ---- autocomplete: the language's own, and the words of the other open files ----
    const items = async () => view(page).evaluate((el) => [...el.shadowRoot.querySelectorAll('.cm-tooltip-autocomplete li')].map((li) => li.textContent));
    const m2 = (await ed(page, 'main.go')).text;
    await edDo(page, 'main.go', 'select', [m2.length]);
    await page.keyboard.type('fun');
    const fromGo = await until(async () => { const l = await items(); return l.length ? l : null; }, 'Go\'s completions', 5000);
    check(!!fromGo && fromGo.some((x) => x.startsWith('func')), `Go's own completions (${JSON.stringify(fromGo)})`);
    await page.keyboard.press('Escape');
    await page.keyboard.type(' termi');
    const fromNotes = await until(async () => { const l = await items(); return l.length ? l : null; }, 'other files\' words', 5000);
    check(!!fromNotes && fromNotes.some((x) => x.startsWith('terminal')), `a word of another open file, notes.md (${JSON.stringify(fromNotes)})`);
    // The editor takes Enter for a completion only once its list has been open
    // 75 ms (CodeMirror's interactionDelay: a key meant for the text must not
    // pick an option that has just popped up); before that Enter is a new
    // line. The list is in the page here, for how long is not known: wait out
    // the delay, as a person reading the list does.
    await sleep(200);
    await page.keyboard.press('Enter');
    const m3 = (await ed(page, 'main.go')).text;
    check(m3.endsWith('fun terminal'), `Enter takes it (the file ends ${JSON.stringify(m3.slice(-24))})`);
    await edDo(page, 'main.go', 'select', [m2.length, m3.length]);
    await page.keyboard.press('Backspace');
    check((await ed(page, 'main.go')).text === m2, 'and the pass takes it out again');
    await edDo(page, 'main.go', 'flush');

    // ---- unsaved text is not lost: closing its tab, leaving the page (autosave off) ----
    await view(page).locator('.head .auto input').click();
    await toEnd(page, 'main.go');
    await page.keyboard.type('// before closing the tab\n');
    await sleep(1300);
    check(!onDisk('main.go').includes('before closing the tab'), 'autosave off: not written yet');
    await fr(page, T, (f) => f.ide.close('f:main.go'));
    check(!!(await until(async () => (onDisk('main.go').includes('// before closing the tab') ? true : null), 'written on close', 8000)), 'closing the tab writes what wasn\'t saved');
    await openFile(page, 'main.go');
    await toEnd(page, 'main.go');
    await page.keyboard.type('// before leaving the page\n');
    await sleep(300);
    await page.goto(`${URL}/api/xbin/whoami`);
    check(!!(await until(async () => (onDisk('main.go').includes('// before leaving the page') ? true : null), 'written on leaving', 8000)), 'leaving the page writes what wasn\'t saved (a keepalive request), with no question asked for a small file');
    await openShell(page);
    await page.request.fetch(`${URL}/api/xbin/prefs/editor`, { method: 'PUT', data: { autosave: true } });

    // ---- the phone's width ----
    await closeTile(page, T);
  } finally {
    await page.request.fetch(`${URL}/api/xbin/prefs/editor`, { method: 'PUT', data: { autosave: true } }).catch(() => {});
    await page.request.fetch(PREF, { method: 'DELETE' }).catch(() => {});
    await closeCtx(ctx, page).catch(() => {});
  }

  // ---- a reader: the same file, read-only, the gutter all the same ----
  {
    const R = await login(browser, 'infra1', 'infrapass123', { viewport: { width: 1600, height: 1000 } });
    try {
      const { page } = R;
      await openShell(page);
      await usePersonalScreen(page);
      await openTile(page, T);
      await fr(page, T, (f, t, b) => { f.open('code'); f.setPop(b); }, BOX);
      const s = await openFile(page, 'notes.md');
      check(!!s && !s.writable && s.save.words === 'read-only', `a reader sees the file read-only (${JSON.stringify(s && { w: s.writable, words: s.save.words })})`);
      const text = s?.text;
      await edDo(page, 'notes.md', 'select', [0]);
      await page.keyboard.type('nope');
      await sleep(300);
      check((await ed(page, 'notes.md')).text === text, 'typing changes nothing');
      const rm = await until(async () => { const x = await ed(page, 'notes.md'); return x.marks.length ? x.marks : null; }, 'the reader\'s marks');
      check(!!rm && rm.some((m) => m.kind === 'mod'), `the gutter marks the uncommitted lines for a reader too (${JSON.stringify(rm)})`);
      check(!(await view(page).evaluate((el) => !!el.shadowRoot.querySelector('.head .auto'))), 'no autosave switch for a reader');
      await fr(page, T, (f) => { if (f.ide.side !== 'files') f.ide.openTool('files'); });
      await page.locator(`${sel} bx-code-tree button.row`).first().waitFor({ timeout: 10000 });
      await sleep(800);
      check(!(await page.locator(`${sel} bx-code-tree button.nf`).isVisible()), 'no New file for a reader');
      await shotEl(page, `${sel} .pop`, `code-edit-reader-${THEME}`);
      await page.request.fetch(PREF, { method: 'DELETE' }).catch(() => {});
    } finally { await closeCtx(R.ctx, R.page).catch(() => {}); }
  }

  // ---- the phone: the sheet, the editor in it ----
  {
    const M = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    try {
      const { page } = M;
      await openShell(page);
      await usePersonalScreen(page);
      await openTile(page, T);
      await fr(page, T, (f) => f.open('term'));
      await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi().terminalOpen, T, { label: 'the sheet' });
      const s = await openFile(page, 'main.go');
      check(!!s && s.writable, 'the editor opens at a phone\'s width');
      const fit = await view(page).evaluate((el) => {
        const r = el.getBoundingClientRect(), cm = el.shadowRoot.querySelector('.cm-editor')?.getBoundingClientRect();
        return { w: Math.round(r.width), cm: cm ? Math.round(cm.width) : 0, over: document.documentElement.scrollWidth > innerWidth };
      });
      check(fit.cm > 0 && fit.cm <= fit.w && fit.w <= 390 && !fit.over, `it fits the sheet, no sideways scroll (${JSON.stringify(fit)})`);
      await shotEl(page, `${sel} .pop`, `code-edit-phone-${THEME}`);
      await page.request.fetch(PREF, { method: 'DELETE' }).catch(() => {});
    } finally { await closeCtx(M.ctx, M.page).catch(() => {}); }
  }
  done();
}

module.exports = { codeEdit };

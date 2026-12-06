// hack/ui-harness/passes/codeassist.js — the editor's assistant in the tile
// window (D287), wired: the Assistant tab beside the editor, on the real LLM
// connector whose one upstream is hack/fakeopenai (assist.go scripts the
// turns), on a tile the pass makes (apps/codeassist, main.go committed):
//   1. a file open; the head's Assistant button opens the Assistant split to
//      the right of the editor's pane; the tool strip's Assist focuses it;
//   2. a request: the tool lines (Read main.go, Edit main.go twice), the
//      proposal in the editor as two chunks (nothing on disk), the panel's
//      list "Waiting for you", the file's tab "proposed"; every call named
//      the tile in X-XBin-LLM-Tile;
//   3. the Assistant tab closed and opened again, then New chat: the
//      proposal's row is still there, waiting; then one chunk accepted and
//      one rejected in the editor: the row says "Partly accepted", the
//      accepted text is on disk, the rejected one nowhere;
//   4. Ctrl/Cmd+L adds the selection to the next message;
//   5. Ctrl/Cmd+K with the REAL inline provider (assist/inline.js through the
//      connector): the fenced answer streams in as the replacement,
//      Ctrl/Cmd+Enter accepts it, autosave writes it;
//   6. the connector switched off: a message says so and what an admin
//      changes;
//   7. dev1 — no admin, the people switch at its default (admins): on
//      apps/codeassist, where dev1 has terminal level, a call is admitted
//      through X-XBin-LLM-Tile (the header survives xbind's stripping of
//      inbound X-XBin-*) and answered; on apps/codeassist-ro, where dev1 only
//      reads, the file is read-only and the Assistant says in plain words why
//      it can't serve; with the people switch at everyone, it answers there
//      offered the reading tools only, and says the person can only read;
//   8. a deployment's frame (src apps/codeassist+dev, when this xbind adds
//      one): its code tools read the tile's work tree;
//   9. a phone's width: the Assistant in the sheet.
// Screenshots wired-*-<theme>: run it in both themes. What it set is put
// back at the end (the upstream, the default, the switches).
const path = require('path');
const { execFileSync } = require('child_process');
const { URL, fs, sleep, login, closeCtx, settle, fr, sh, waitFor, openShell, usePersonalScreen, openTile, closeTile, shotEl, checker, THEME } = require('../lib');

const T = 'apps/codeassist', RO = 'apps/codeassist-ro';
const WS = process.env.WS || '';
const FAKE = `http://${process.env.FAKEOPENAI_ADDR || '127.0.0.1:18977'}`;
const UP = 'assist';
const MAIN = 'package main\n\nfunc main() {\n\tprintln("Hello")\n}\n\nfunc bye() {\n\tprintln("Bye")\n}\n';
const BOX = { x: 160, y: 70, w: 1300, h: 760 }; // the window on screen (viewport 1600 × 1000)
const prefOf = (tile) => `${URL}/api/xbin/prefs/${encodeURIComponent(`term:${tile.replaceAll('/', ':')}`)}`;

async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) return null;
    await sleep(120);
  }
}
const sel = (tile) => `bx-frame[src="${tile}"]`;
const ed = (page, tile, file) => fr(page, tile, (f, t, p) => {
  const e = f.code.editor(p);
  return { open: e.open, text: e.text, save: e.save, writable: e.writable, chunks: e.chunks, prompt: e.prompt, inlineOffered: e.inlineOffered };
}, file);
const edDo = (page, tile, file, what, arg) => fr(page, tile, (f, t, a) => { const e = f.code.editor(a.file); return e[a.what](...(a.arg ?? [])); }, { file, what, arg });
const A = (tile) => `${sel(tile)} bx-assist`;
const rows = (page, tile, kind) => page.locator(`${A(tile)} .bxc-row[data-kind="${kind}"]`);
const lastText = async (page, tile, kind) => ((await rows(page, tile, kind).last().textContent({ timeout: 2000 }).catch(() => '')) || '').replace(/\s+/g, ' ').trim();
const fileRow = async (page, tile, file) => {
  const r = page.locator(`${A(tile)} .file[data-file="${file}"]`);
  return { state: await r.getAttribute('data-state', { timeout: 1500 }).catch(() => ''), text: ((await r.textContent({ timeout: 1500 }).catch(() => '')) || '').replace(/\s+/g, ' ').trim() };
};
async function send(page, tile, text) {
  const box = page.locator(`${A(tile)} bx-chat-composer textarea`);
  await box.fill(text);
  await box.press('Enter');
}
const idle = (page, tile, label, timeout = 20000) => until(async () => (await page.locator(`${A(tile)} button.bxc-stop`).count()) === 0
  && (await page.locator(`${A(tile)} bx-chat-composer textarea`).isEnabled()) ? true : null, label, timeout);
const git = (tile, ...a) => execFileSync('git', ['-C', path.join(WS, tile), ...a], { env: { ...process.env, GIT_AUTHOR_NAME: 'Harness', GIT_AUTHOR_EMAIL: 'h@example.org', GIT_COMMITTER_NAME: 'Harness', GIT_COMMITTER_EMAIL: 'h@example.org' } });
const onDisk = (tile, file) => fs.readFileSync(path.join(WS, tile, file), 'utf8');

async function openWindow(page, tile) {
  await openTile(page, tile);
  await fr(page, tile, (f, t, b) => { f.open('code'); f.setPop(b); }, BOX);
}
async function openFile(page, tile, file) {
  await fr(page, tile, (f, t, p) => f.ide.openFile(p), file);
  return until(async () => { const s = await ed(page, tile, file); return s.open ? s : null; }, `${file} in the editor`);
}

async function codeAssist(browser) {
  const { check, skip, done } = checker(`code-assist-${THEME}`);
  if (!WS) { skip('no $WS: the pass reads and changes the tile’s files on disk'); done(); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  const calls = []; // [path, X-XBin-LLM-Tile] of every connector call the page made
  page.on('request', (r) => { if (r.url().includes('/api/xbin/llm/v1/')) calls.push([r.url().replace(/^.*\/llm/, ''), r.headers()['x-xbin-llm-tile'] || '']); });
  const api = (method, p, data) => ctx.request.fetch(`${URL}/api/xbin${p}`, {
    method, headers: { 'Content-Type': 'application/json' }, ...(data === undefined ? {} : { data: JSON.stringify(data) }), failOnStatusCode: false,
  });
  const fakeReqs = async () => (await (await fetch(`${FAKE}/debug/requests`)).json()) || [];
  const before = await (await api('GET', '/llm/config')).json().catch(() => ({}));
  try {
    // the tiles: apps/codeassist (devs: dev1 has terminal level), apps/codeassist-ro (dev1 reads it)
    for (const [tile, owner] of [[T, 'org:devs'], [RO, 'org:infra']]) {
      const mk = await api('POST', '/create', { path: tile, owner, title: tile });
      check(mk.ok() || mk.status() === 409, `${tile} exists (${mk.status()})`);
      for (let i = 0; i < 100 && !fs.existsSync(path.join(WS, tile, 'xbin.json')); i++) await sleep(100);
      fs.writeFileSync(path.join(WS, tile, 'main.go'), MAIN);
      git(tile, 'add', '-A');
      git(tile, 'commit', '-q', '--allow-empty', '-m', 'main');
    }
    await api('PUT', '/access', { tile: RO, kind: 'user', id: 'dev1', level: 'read' });
    await api('PUT', '/prefs/editor', { autosave: true });
    let r = await api('PUT', `/llm/upstreams/${UP}`, { baseURL: `${FAKE}/v1`, key: '' });
    check(r.ok(), `the upstream on the fake (${r.status()})`);
    r = await api('PUT', '/llm/config', { enabled: true, people: 'admins', defaults: { model: `${UP}/fake-chat` } });
    check(r.ok(), `its fake-chat the workspace's default, the people switch at admins (${r.status()})`);
    const seen0 = (await fakeReqs()).length;

    // ---- 1. the file, then the Assistant beside it ----
    await openShell(page);
    await usePersonalScreen(page);
    await openWindow(page, T);
    let s = await openFile(page, T, 'main.go');
    check(!!s && s.writable && s.text === MAIN, 'main.go opens in the editor, writable');
    check((await fr(page, T, (f) => f.code.inline)) === 'real' && s.inlineOffered, 'the window registered the connector\'s inline edit: Ctrl/Cmd+K is offered');
    await page.locator(`${sel(T)} bx-code-view button[data-act="assist"]`).click();
    await page.locator(`${A(T)} select[data-model]`).waitFor({ timeout: 20000 });
    let panes = await fr(page, T, (f) => f.ide.panes);
    check(panes.length === 2 && panes[0].tabs.includes('f:main.go') && panes[1].tabs.join() === 'assist' && panes[1].focus && panes[1].rect.x > 0.5,
      `the head's Assistant button opens it split to the right of the file's pane, focused (${JSON.stringify(panes.map((p) => [p.tabs, p.focus, p.rect.x.toFixed(2)]))})`);
    const pick = await page.locator(`${A(T)} select[data-model]`).evaluate((s) => ({ value: s.value, first: s.options[0]?.textContent.trim() }));
    check(pick.value === 'xbin/default' && pick.first === `Default (${UP}/fake-chat)`, `the workspace's default model preselected (${JSON.stringify(pick)})`);
    await fr(page, T, (f) => f.ide.focusPane(f.ide.panes[0].id));
    await page.locator(`${sel(T)} nav.tools button[aria-label="Assist"]`).click();
    panes = await fr(page, T, (f) => f.ide.panes);
    check(panes.length === 2 && panes[1].focus, `the tool strip's Assist focuses the Assistant already open, no second pane (${panes.length} panes)`);

    // ---- 2. a request: tool lines, the proposal as chunks in the editor, the list ----
    await send(page, T, 'Say hi and see you.');
    await until(async () => /I proposed two changes in main\.go/.test(await lastText(page, T, 'assistant')), 'the answer', 30000);
    await idle(page, T, 'the turn ends');
    const cards = await rows(page, T, 'tool').evaluateAll((rs) => rs.map((x) => ({ tool: x.dataset.tool, state: x.dataset.state, line: x.querySelector('summary')?.textContent.replace(/\s+/g, ' ').trim() })));
    check(cards.length === 3 && cards[0].tool === 'read_file' && /Read main\.go/.test(cards[0].line) && cards.slice(1).every((c) => c.tool === 'edit_file' && c.state === 'done' && /Edit main\.go/.test(c.line)),
      `the tool lines: Read main.go, Edit main.go twice (${JSON.stringify(cards)})`);
    s = await until(async () => { const x = await ed(page, T, 'main.go'); return x.chunks.filter((c) => c.group === 'p').length === 2 ? x : null; }, 'the proposal in the editor');
    check(!!s && s.text === MAIN && onDisk(T, 'main.go') === MAIN, 'the proposal is in the editor as two chunks; nothing of it in the text or on disk');
    let row = await fileRow(page, T, 'main.go');
    check(row.state === 'pending' && /main\.go\s*\+2 −2\s*Waiting for you/.test(row.text), `the panel's list: main.go, both changes, waiting for the person (${JSON.stringify(row)})`);
    check((await page.locator(`${A(T)} bx-chat-composer textarea`).inputValue()) === '', 'the message box is empty once the message went');
    const tabNote = await page.locator(`${sel(T)} .ptab[data-ref="f:main.go"] .note`).textContent().catch(() => '');
    check(tabNote === 'proposed', `the file's tab says "proposed" (${tabNote})`);
    const chats = calls.filter((c) => c[0] === '/v1/chat/completions');
    check(chats.length === 3 && calls.every((c) => c[1] === T), `every connector call named the tile in X-XBin-LLM-Tile (${JSON.stringify(calls)})`);
    const reqs = (await fakeReqs()).slice(seen0);
    check(reqs.length === 3 && reqs.every((q) => q.system.startsWith('You are the coding assistant') && (q.tools || []).length === 4),
      `the fake answered three calls, each offered the four tools (${JSON.stringify(reqs.map((q) => q.tools))})`);
    await shotEl(page, `${sel(T)} .pop`, `wired-proposal-${THEME}`);

    // ---- 3. closed and opened again, New chat: the proposal stays findable; then decided in the editor ----
    await fr(page, T, (f) => f.ide.close('assist'));
    check((await page.locator(`${A(T)}`).count()) === 0, 'the Assistant tab closed');
    await fr(page, T, (f) => f.ide.openAssist());
    await page.locator(`${A(T)} .file[data-file="main.go"]`).waitFor({ timeout: 10000 });
    row = await fileRow(page, T, 'main.go');
    check(row.state === 'pending' && (await rows(page, T, 'tool').count()) === 3, `opened again: the conversation and its waiting proposal, as they were (${JSON.stringify(row)})`);
    // its row opens the file through the window, not a bubbling event a pane never hears
    await fr(page, T, (f) => f.ide.openFile('index.html'));
    panes = await fr(page, T, (f) => f.ide.panes);
    check(panes[0].active === 'f:index.html' && panes[1].active === 'assist', `a list's file opens beside the Assistant in focus, never over it (${JSON.stringify(panes.map((p) => p.active))})`);
    await page.locator(`${A(T)} .file[data-file="main.go"]`).click();
    panes = await fr(page, T, (f) => f.ide.panes);
    check(panes[0].active === 'f:main.go', `the row brings main.go's tab forward (${JSON.stringify(panes.map((p) => p.active))})`);
    await page.locator(`${A(T)} button[data-new]`).click();
    await settle(page);
    row = await fileRow(page, T, 'main.go');
    check((await rows(page, T, 'user').count()) === 0 && row.state === 'pending', `New chat empties the conversation and keeps the row of the proposal still waiting (${JSON.stringify(row)})`);
    const [c1, c2] = (await ed(page, T, 'main.go')).chunks.filter((c) => c.group === 'p');
    const view = page.locator(`${sel(T)} bx-code-view`).first();
    await view.locator(`.cm-pend[data-chunk="${c1.id}"] button[data-act="accept"]`).click();
    await view.locator(`.cm-pend[data-chunk="${c2.id}"] button[data-act="reject"]`).click();
    row = await until(async () => { const x = await fileRow(page, T, 'main.go'); return x.state === 'some' ? x : null; }, 'the row follows the editor');
    check(!!row && /Partly accepted/.test(row.text), `one accepted, one rejected in the editor: the row says so (${JSON.stringify(row)})`);
    const saved = await until(async () => (onDisk(T, 'main.go').includes('println("Hi")') ? onDisk(T, 'main.go') : null), 'the accepted text saved', 8000);
    check(!!saved && !saved.includes('See you') && saved.includes('println("Bye")'), 'the accepted chunk is on disk; the rejected one is nowhere');

    // ---- 4. Ctrl/Cmd+L: the selection goes with the next message ----
    const t1 = (await ed(page, T, 'main.go')).text;
    await edDo(page, T, 'main.go', 'select', [t1.indexOf('func bye'), t1.indexOf('func bye') + 'func bye()'.length]);
    await page.keyboard.press('Control+l');
    const part = await until(async () => { const t = await page.locator(`${A(T)} .part`).first().textContent({ timeout: 500 }); return t ? t.replace(/\s+/g, ' ').trim() : null; }, 'the part');
    check(part === 'main.go line 7', `Ctrl/Cmd+L adds the selection as a part of the next message (${part})`);
    await page.locator(`${A(T)} .part button`).first().click();

    // ---- 5. Ctrl/Cmd+K: the real inline provider through the connector ----
    const t2 = (await ed(page, T, 'main.go')).text;
    const at = t2.indexOf('println("Bye")');
    await edDo(page, T, 'main.go', 'select', [at, at + 'println("Bye")'.length]);
    await page.keyboard.press('Control+k');
    check(!!(await until(() => view.locator('.cm-inline input').isVisible(), 'the prompt')), 'Ctrl/Cmd+K opens the prompt at the selection');
    await page.keyboard.type('upper case');
    await shotEl(page, `${sel(T)} .pop`, `wired-inline-${THEME}`);
    const nChats = calls.length;
    await page.keyboard.press('Enter');
    s = await until(async () => { const x = await ed(page, T, 'main.go'); const c = x.chunks.find((k) => k.group === 'i'); return c && !c.streaming ? x : null; }, 'the inline edit streamed', 20000);
    const ic = s && s.chunks.find((k) => k.group === 'i');
    check(!!ic && ic.insert === 'PRINTLN("BYE")' && !ic.error && s.text === t2, `the model's fenced answer streams in as the replacement, the fence and its sentence taken off (${JSON.stringify(ic)})`);
    check(calls.slice(nChats).some((c) => c[0] === '/v1/chat/completions' && c[1] === T), 'the inline call named the tile too');
    await shotEl(page, `${sel(T)} .pop`, `wired-inline-answer-${THEME}`);
    await page.keyboard.press('Control+Enter');
    check(!!(await until(async () => (onDisk(T, 'main.go').includes('PRINTLN("BYE")') ? true : null), 'written', 8000)), 'Ctrl/Cmd+Enter accepts it, and autosave writes it');

    // ---- 6. the connector switched off ----
    r = await api('PUT', '/llm/config', { enabled: false });
    check(r.ok(), `the connector switched off (${r.status()})`);
    await send(page, T, 'Say hi instead.');
    await until(async () => (await rows(page, T, 'notice').count()) > 0, 'the refusal', 15000);
    await idle(page, T, 'refused');
    const off = await rows(page, T, 'notice').last().evaluate((n) => ({ code: n.dataset.code || '', text: n.textContent.replace(/\s+/g, ' ').trim(), link: n.querySelector('a')?.getAttribute('href') || '' }));
    check(off.code === 'xbin_llm_disabled' && /switched off\.\s*An admin turns it on on the LLM page\./.test(off.text) && off.link === '/xbin/llm', `a message says it is off and what an admin changes (${JSON.stringify(off)})`);
    r = await api('PUT', '/llm/config', { enabled: true });
    await page.locator(`${A(T)} button[data-new]`).click();
    await fr(page, T, (f) => f.ide.close('assist'));
    await closeTile(page, T);
    await sh(page, (t) => t.flushSave());
  } finally {
    await page.request.fetch(prefOf(T), { method: 'DELETE' }).catch(() => {});
    await closeCtx(ctx, page).catch(() => {});
  }

  // ---- 7. dev1: admitted for the tile it has a terminal on; not for the one it reads ----
  {
    const D = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1600, height: 1000 } });
    const dcalls = [];
    D.page.on('request', (q) => { if (q.url().includes('/api/xbin/llm/v1/chat')) dcalls.push(q.headers()['x-xbin-llm-tile'] || ''); });
    D.page.on('pageerror', (e) => errors.push(`dev1: ${e.message}`));
    try {
      const { page } = D;
      await openShell(page);
      await usePersonalScreen(page);
      await openWindow(page, T);
      await openFile(page, T, 'main.go');
      await fr(page, T, (f) => f.ide.openAssist());
      await page.locator(`${A(T)} select[data-model]`).waitFor({ timeout: 20000 });
      const seen = (await fakeReqs()).length;
      await send(page, T, 'Explain main.go, please.');
      const said = await until(async () => { const t = await lastText(page, T, 'assistant'); return /prints a greeting/.test(t) ? t : null; }, 'dev1\'s answer', 30000);
      check(!!said && dcalls.length >= 2 && dcalls.every((h) => h === T), `dev1 — no admin, the people switch at admins — is admitted for ${T}, where it has terminal level, through X-XBin-LLM-Tile (${JSON.stringify(dcalls)})`);
      const got = (await fakeReqs()).slice(seen);
      check(got.length >= 2 && got.every((q) => (q.tools || []).length === 4), `the fake answered dev1's calls, the edit tools offered (${JSON.stringify(got.map((q) => q.tools))})`);
      await idle(page, T, 'dev1 idle');
      await page.locator(`${A(T)} button[data-new]`).click();
      await fr(page, T, (f) => f.ide.close('assist'));
      await closeTile(page, T);

      // the tile dev1 only reads
      await openWindow(page, RO);
      s = await openFile(page, RO, 'main.go');
      check(!!s && !s.writable && !s.inlineOffered && s.save.words === 'read-only', `on ${RO} dev1 reads main.go read-only, no Ctrl/Cmd+K (${JSON.stringify(s && { w: s.writable, words: s.save.words })})`);
      await fr(page, RO, (f) => f.ide.openAssist());
      const blocked = await until(async () => { const b = page.locator(`${A(RO)} .blocked`); return (await b.count()) ? (await b.textContent()).replace(/\s+/g, ' ').trim() : null; }, 'the plain words', 15000);
      check(!!blocked && /The assistant needs terminal access to this tile, and you don’t have it\./.test(blocked) && /An admin can give you terminal access to the tile/.test(blocked),
        `the Assistant says in plain words why it can't serve here, and what an admin changes (${blocked})`);
      check(!(await page.locator(`${A(RO)} [data-readonly]`).count()), 'and nothing about proposals it can\'t make anyway');
      await shotEl(page, `${sel(RO)} .pop`, `wired-readonly-${THEME}`);
      const n0 = dcalls.length;
      await send(page, RO, 'Explain main.go, please.');
      await until(async () => (await rows(page, RO, 'notice').count()) > 0, 'the refusal', 15000);
      const ref = await lastText(page, RO, 'notice');
      check(dcalls.slice(n0).every((h) => h === RO) && /needs terminal access to this tile/.test(ref), `a message there is refused with the same words (${ref})`);
      await idle(page, RO, 'dev1 refused');
      check((await page.locator(`${A(RO)} .blocked`).count()) === 0, 'said once: the transcript says it now, the box above the message box goes');

      // the people switch at everyone: answered there, as a reader
      const AD = await login(browser, 'admin', 'admin');
      try {
        const rr = await AD.ctx.request.fetch(`${URL}/api/xbin/llm/config`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, data: JSON.stringify({ people: 'everyone' }) });
        check(rr.ok(), `the people switch at everyone (${rr.status()})`);
        await page.locator(`${A(RO)} button[data-new]`).click();
        await fr(page, RO, (f) => f.ide.close('assist'));
        await settle(page);
        await fr(page, RO, (f) => f.ide.openAssist());
        await page.locator(`${A(RO)} select[data-model]`).waitFor({ timeout: 20000 });
        const seen2 = (await fakeReqs()).length;
        await send(page, RO, 'Explain main.go, please.');
        const t = await until(async () => { const x = await lastText(page, RO, 'assistant'); return /prints a greeting/.test(x) ? x : null; }, 'the reader\'s answer', 30000);
        const got2 = (await fakeReqs()).slice(seen2);
        check(!!t && got2.length >= 2 && got2.every((q) => JSON.stringify(q.tools) === '["list_files","read_file"]'), `as a reader dev1 gets answers, the model offered the reading tools only (${JSON.stringify(got2.map((q) => q.tools))})`);
        const ro = await page.locator(`${A(RO)} [data-readonly]`).textContent().catch(() => '');
        check(/You can read this tile’s files but not change them/.test(ro), `the panel says the person can only read (${ro.replace(/\s+/g, ' ').trim()})`);
        await idle(page, RO, 'reader idle');
        await shotEl(page, `${sel(RO)} .pop`, `wired-reader-${THEME}`);
        await page.locator(`${A(RO)} button[data-new]`).click();
      } finally {
        await AD.ctx.request.fetch(`${URL}/api/xbin/llm/config`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, data: JSON.stringify({ people: before.people || 'admins' }) }).catch(() => {});
        await closeCtx(AD.ctx, AD.page).catch(() => {});
      }
      await page.request.fetch(prefOf(T), { method: 'DELETE' }).catch(() => {});
      await page.request.fetch(prefOf(RO), { method: 'DELETE' }).catch(() => {});
    } finally { await closeCtx(D.ctx, D.page).catch(() => {}); }
  }

  // ---- 8. a deployment's frame reads the tile's work tree; 9. a phone ----
  {
    const M = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
    try {
      const { page } = M;
      M.page.on('pageerror', (e) => errors.push(`admin: ${e.message}`));
      const add = await M.ctx.request.fetch(`${URL}/api/xbin/deployments/add`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, data: JSON.stringify({ tile: T, deployment: 'dev' }), failOnStatusCode: false });
      if (!add.ok()) skip(`POST /deployments/add answers ${add.status()} here: a deployment's frame can't be shown`);
      else {
        await openShell(page);
        await usePersonalScreen(page);
        // a page's own <bx-frame src="apps/codeassist+dev"> (docs/tile-deployments.md: "In another page")
        await page.evaluate((src) => { const el = document.createElement('bx-frame'); el.setAttribute('src', src); el.id = 'depframe'; el.style.cssText = 'position:fixed;left:0;top:0;width:600px;height:400px'; document.body.append(el); }, `${T}+dev`);
        await page.waitForFunction(() => !!document.getElementById('depframe')?.testApi, null, { timeout: 15000 });
        const tile = await until(() => page.evaluate(() => document.getElementById('depframe').testApi().code.tile), 'the code tools\' tile', 15000);
        check(tile === T, `a deployment's frame (src ${T}+dev): its code tools read the tile, ${T} (${tile})`);
        await page.evaluate(() => { const f = document.getElementById('depframe').testApi(); f.open('code'); });
        const listed = await until(async () => (await page.locator('#depframe bx-code-tree button.row').count()) > 0, 'the tree', 15000);
        check(!!listed, 'its Files list the tile\'s work tree (no 404)');
        await page.evaluate(() => document.getElementById('depframe').testApi().ide.openFile('main.go'));
        const w = await until(() => page.evaluate(() => { const e = document.getElementById('depframe').testApi().code.editor('main.go'); return e.open ? { writable: e.writable, text: e.text } : null; }), 'the file', 15000);
        check(!!w && w.writable && w.text.includes('package main'), 'a file opens from the work tree, editable by whoever may write the tile (the window\'s code stays the tile\'s)');
        await page.evaluate(() => { const f = document.getElementById('depframe').testApi(); f.ide.close('f:main.go'); f.closeTerminal(); document.getElementById('depframe').remove(); });
        await M.ctx.request.fetch(`${URL}/api/xbin/deployments/remove`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, data: JSON.stringify({ tile: T, deployment: 'dev', confirm: 'erase' }), failOnStatusCode: false });
      }
      await M.ctx.request.fetch(prefOf(T), { method: 'DELETE' }).catch(() => {});
    } finally { await closeCtx(M.ctx, M.page).catch(() => {}); }
  }
  {
    const M = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    try {
      const { page } = M;
      await openShell(page);
      await usePersonalScreen(page);
      await openTile(page, T);
      await fr(page, T, (f) => f.open('code'));
      await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi().terminalOpen, T, { label: 'the sheet' });
      await openFile(page, T, 'main.go');
      await fr(page, T, (f) => f.ide.openAssist());
      await page.locator(`${A(T)} select[data-model]`).waitFor({ timeout: 20000 });
      const fit = await page.locator(A(T)).evaluate((el) => { const r = el.getBoundingClientRect(); return { w: Math.round(r.width), over: document.documentElement.scrollWidth > innerWidth }; });
      check(fit.w > 0 && fit.w <= 390 && !fit.over, `the Assistant fits a phone's sheet, no sideways scroll (${JSON.stringify(fit)})`);
      await shotEl(page, `${sel(T)} .pop`, `wired-phone-${THEME}`);
      await page.request.fetch(prefOf(T), { method: 'DELETE' }).catch(() => {});
    } finally { await closeCtx(M.ctx, M.page).catch(() => {}); }
  }

  // what the pass set, put back
  {
    const R = await login(browser, 'admin', 'admin');
    try {
      const put = (p, d, m = 'PUT') => R.ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, headers: { 'Content-Type': 'application/json' }, ...(d ? { data: JSON.stringify(d) } : {}), failOnStatusCode: false });
      await put('/llm/config', { enabled: before.enabled !== false, people: before.people || 'admins', defaults: { model: (before.defaults && before.defaults.model) || '' } });
      await put(`/llm/upstreams/${UP}`, null, 'DELETE');
    } finally { await closeCtx(R.ctx, R.page).catch(() => {}); }
  }
  check(errors.length === 0, `no page errors (${errors.slice(0, 3).join(' | ')})`);
  done();
}

module.exports = { codeAssist };

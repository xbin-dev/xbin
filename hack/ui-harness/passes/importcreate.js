// hack/ui-harness/passes/importcreate.js — Create a new tile's Import from
// git tab (D290, ui.md §A), as dev1 (personal tiles, no create pattern),
// the imports API answered by ../import-fake.js:
//   1. the dialog opens on New blank tile, today's dialog (its field, its
//      intro), with the two tabs under the title; ←/→ move along them with
//      the focus on the tab; a click on Import from git puts the focus in
//      the Repository field;
//   2. a folder of a repository found: the card (title, repository, folder,
//      Follows as a choice, version, backend, asks for), the name, the
//      sentence about updates; the field kept the focus through the
//      look-up; a whole repository's card (no folder, version tags,
//      "none, pages only", a note);
//   3. a newer look-up replaces an older one's answer (the slow one never
//      shows); a Follows change looks the source up again with its ref;
//      D297: a pasted https or git address shows the short way at once
//      (the hint line says so; xbind is asked for the short form), a typed
//      one once typing pauses; a git:// one says it is fetched over https,
//      and Keep git:// puts back what was typed; a repository that moved
//      reads where it answers now under Repository;
//   4. every error of the table, under the field in place of the card —
//      and D293's: a commit the repository doesn't publish, a redirect, a
//      plain-file host, a version too large, a request that isn't a page's
//      own, a private host (a person: no line about the admin's switch),
//      each sentence whole; a 429 says when xbind looks again, and does;
//   5. Enter with a tile found imports: the dialog stays, busy, until the
//      answer; then the tile is on the screen and its window open on the
//      Deploy panel; a taken name's refusal comes back in the dialog;
//   6. Escape closes; an older xbind (the route a plain 404): no tabs, the
//      blank dialog exactly as before;
//   7. a phone (390 px): the found card inside the screen; D293's long
//      sentences wrapped inside it.
const { URL, login, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, closeTile, checker, THEME } = require('../lib');
const { importFake, fixtures, ishot } = require('../import-fake');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]';
// paste(page, sel, text): the text into the field as a paste puts it (an input event of inputType insertFromPaste): asked at once
const paste = (page, sel, text) => page.locator(sel).evaluate((el, t) => {
  el.focus();
  el.value = t;
  el.dispatchEvent(new InputEvent('input', { inputType: 'insertFromPaste', data: t, bubbles: true, composed: true }));
}, text);
// D293's refusals, as the routes word them (docs/protocol/imports.md): [text typed, name, status, body]
const SEC = [
  ['github.com/acme/tiles@3f2a1c9', 'unpublished-commit', 404, { refusal: 'ref', error: 'github.com/acme/tiles doesn\'t publish commit 3f2a1c9: no branch or tag names it, and it isn\'t in the last 1000 commits of main. Pin a tag or a commit of main, or follow the branch it is on.' }],
  ['github.com/acme/moved', 'redirect', 502, { refusal: 'unreachable', error: 'https://github.com/acme/moved answers with a redirect xbind doesn\'t follow: it leads on more than 5 times. The repository has moved, or this isn\'t its git address: type the address it has now.' }],
  ['files.example.org/acme/tiles', 'plain-files', 502, { refusal: 'unreachable', error: 'https://files.example.org/acme/tiles serves its repository as plain files, not through a git server: xbind doesn\'t import from such an address, because nothing there checks what is sent. Import it from an address where a git server answers for it (GitHub, GitLab, Gitea and the like), or ask whoever runs files.example.org to serve it through git.' }],
  ['github.com/acme/huge', 'too-large', 502, { refusal: 'unreachable', error: 'What https://github.com/acme/huge sends for this version is larger than a tile may be (4 GiB): it can\'t be imported.' }],
  ['github.com/acme/no-fetch-metadata', 'not-a-page-request', 403, { refusal: 'not-a-page-request', error: 'This look-up makes xbind dial a repository, so it answers only this workspace\'s own pages and tools with a credential of their own: this browser doesn\'t say where its requests come from (it sends no Sec-Fetch-Site). Use a current browser, or bx import.' }],
  ['git.lan.example/acme/tiles', 'private-host', 502, { refusal: 'unreachable', marker: 'private-host', host: 'git.lan.example', error: 'git.lan.example (10.0.0.4) is inside this server\'s own network. Imports are fetched from public hosts: a workspace admin can allow imports from git.lan.example (the workspace setting imports.allowHosts).' }],
  // D295: http to a host that isn't allowed, with the https address to use
  ['http://git.example.invalid/acme/tiles', 'insecure', 502, { refusal: 'unreachable', marker: 'insecure', host: 'git.example.invalid', error: 'http://git.example.invalid/acme/tiles isn\'t encrypted: anyone on the way to git.example.invalid could swap the code xbind then runs. Use https://git.example.invalid/acme/tiles, or a workspace admin can allow git.example.invalid as it is (the workspace setting imports.allowHosts).' }],
];

// the canvas menu's Create a new tile (▸ me when it has a submenu), from the shell's own item list
const openCreate = (page) => sh(page, (t) => {
  const it = t.canvasMenuItems().find((i) => /^Create a new tile/.test(i.label || ''));
  const go = it?.items ? (it.items.find((x) => /me/.test(x.label)) || it.items[0]) : it;
  go?.action?.();
  return !!go;
});

async function importCreate(browser) {
  const { check, done } = checker('import-create');
  const F = await fixtures();
  const stamp = Date.now().toString(36);
  const fresh = `cal-${stamp}`;
  const answers = {
    'github.com/acme/tiles/calendar': { status: 200, body: F.resolveFolder() },
    'github.com/acme/notes': { status: 200, body: F.resolveRepo() },
    // a typed address that redirects: the answer's source is where it is now, movedFrom what was typed (D297)
    'github.com/acme/renamed': { status: 200, body: F.resolveRepo({ source: { ...F.resolveRepo().source, spec: 'github.com/acme/renamed-2', url: 'https://github.com/acme/renamed-2' }, movedFrom: 'github.com/acme/renamed' }) },
    [`github.com/acme/tiles/${fresh}`]: { status: 200, body: F.resolveFolder({ suggestedPath: `apps/${fresh}`, source: { ...F.resolveFolder().source, spec: `github.com/acme/tiles/${fresh}`, folder: fresh } }) },
    'github.com/acme/slow': { status: 200, body: F.resolveRepo({ tile: { title: 'Slow', runtime: 'static', uses: [] } }), delay: 1500 },
    'github.com/acme/private': { status: 502, body: { error: 'Couldn\'t reach github.com/acme/private: fatal: could not read Username for \'https://github.com\'. A private repository needs this host\'s SSH key added to it.' } },
    'github.com/acme/tiles@v9': { status: 422, body: { error: 'github.com/acme/tiles has no branch or tag "v9".' } },
    'github.com/acme/tiles/nowhere': { status: 422, body: { error: 'github.com/acme/tiles has no folder nowhere on main.' } },
    'github.com/acme/tiles/docs': { status: 200, body: { ...F.resolveFolder(), tile: null, notATile: 'docs in github.com/acme/tiles isn\'t a tile: it has no xbin.json or index.html.' } },
    'github.com/acme/tiles/server': { status: 422, body: { error: 'This tile has a backend, and this host doesn\'t run tiles isolated, so it can\'t be imported here. Its pages alone could be; ask the host\'s admin to start xbind with --isolate.' } },
    'github.com/acme/tiles/needs': { status: 422, body: { error: 'It can\'t be imported: it uses apps/contacts, which doesn\'t exist in this workspace.\nIt can\'t be imported: it uses svc:mail, which doesn\'t exist in this workspace.' } },
    ...Object.fromEntries(SEC.map(([text, , status, body]) => [text, { status, body }])),
  };
  // github.com/acme/busy: a 429 the first time, found once its time has passed
  let asked429 = 0;
  answers['github.com/acme/busy'] = { get status() { return asked429++ ? 200 : 429; }, get body() { return asked429 > 1 ? F.resolveRepo() : { refusal: 'rate-limited', retryAfter: 2, error: 'You have asked xbind to look at repositories 12 times in a row, and it looks at one more every 5 seconds: try again in 2 s.' }; } };
  const { ctx, page } = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 1000 } });
  const fake = await importFake(page, { resolve: async (text, ref) => {
    const a = answers[text];
    if (!a) return { status: 422, body: { error: `${text}: not in this pass's fake` } };
    if (ref && a.body?.source) return { ...a, body: { ...a.body, source: { ...a.body.source, follow: ref === 'latest' ? { kind: 'tags' } : /^v\d/.test(ref) ? { kind: 'pin', name: ref } : { kind: 'branch', name: ref } } } };
    return a;
  } });
  await openShell(page);
  await usePersonalScreen(page);
  const saved = await sh(page, (t) => t.openTiles.map((o) => ({ ...o })));
  await sh(page, (t) => { t.setGeom(() => []); return t.flushSave(); });
  await settle(page);

  // 1. the blank tab, today's dialog, with the tabs
  check(await openCreate(page), 'the canvas menu has Create a new tile');
  await waitSel(page, `${DLG} input[name="name"]`);
  await waitSel(page, `${DLG} [role="tab"]`);
  const tabs = await page.locator(`${DLG} [role="tab"]`).evaluateAll((els) => els.map((e) => [e.textContent.trim(), e.getAttribute('aria-selected')]));
  check(JSON.stringify(tabs) === JSON.stringify([['New blank tile', 'true'], ['Import from git', 'false']]), `the tabs under the title (${JSON.stringify(tabs)})`);
  check(/Creates a static tile/.test(await page.locator(`${DLG} p.msg`).textContent()), 'the blank tab is today\'s dialog: its intro');
  check(await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-dialog').shadowRoot.activeElement?.name === 'name'), 'the focus is in the name field, as before');
  await ishot(page, `import-create-blank-tab-${THEME}`, { fullPage: false });
  await page.locator(`${DLG} [role="tab"][aria-selected="true"]`).focus();
  await page.keyboard.press('ArrowRight');
  await waitSel(page, `${IMP} #src`);
  await page.waitForTimeout(100);
  const focusTab = await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile')?.shadowRoot.activeElement?.textContent?.trim());
  check(focusTab === 'Import from git', `→ chooses Import from git and the focus stays on the tab (${focusTab})`);
  await page.keyboard.press('ArrowLeft');
  await waitSel(page, `${DLG} input[name="name"]`);
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
  const inField = () => page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile')?.shadowRoot.activeElement?.id === 'src');
  check(await inField(), 'a click on Import from git puts the focus in the Repository field');
  await ishot(page, `import-create-import-tab-empty-${THEME}`, { fullPage: false });

  // 2. a folder of a repository; a whole repository
  const field = page.locator(`${IMP} #src`);
  const found = () => waitSel(page, `${IMP} [data-found]`, { timeout: 5000 });
  const card = () => page.locator(`${IMP} [data-found]`).evaluate((c) => ({ title: c.querySelector('.ct').textContent.trim(),
    rows: [...c.querySelectorAll('.kv > .k')].map((k) => [k.textContent.trim(), k.nextElementSibling.textContent.replace(/\s+/g, ' ').trim()]) }));
  await field.fill('github.com/acme/tiles/calendar');
  await found();
  const c1 = await card();
  check(c1.title === 'Calendar', `the card's title from xbin.json (${c1.title})`);
  check(JSON.stringify(c1.rows.map((r) => r[0])) === JSON.stringify(['Repository', 'Folder', 'Follows', 'Version', 'Backend', 'Asks for']), `its rows (${c1.rows.map((r) => r[0])})`);
  check(c1.rows[0][1] === 'github.com/acme/tiles' && c1.rows[1][1] === 'calendar' && c1.rows[4][1] === 'Go' && c1.rows[5][1] === '2 grants. You approve them after the import.', `their words (${JSON.stringify(c1.rows)})`);
  check((await page.locator(`${IMP} #follow`).inputValue()) === 'branch:main', 'Follows: the default branch, preselected');
  check((await page.locator(`${IMP} #nm`).inputValue()) === 'calendar', 'the name, prefilled');
  check(/^Updates install by themselves, one day after a version is first seen\. Change this in the tile's Deploy panel\.$/.test(await page.locator(`${IMP} p.upd`).textContent()), 'the sentence follows the workspace default');
  check(await inField(), 'the field kept the focus through the look-up');
  await ishot(page, `import-create-found-folder-${THEME}`, { fullPage: false });
  await field.fill('github.com/acme/notes');
  await found();
  const c2 = await card();
  check(!c2.rows.some((r) => r[0] === 'Folder') && c2.rows.find((r) => r[0] === 'Backend')?.[1] === 'none, pages only' && c2.rows.find((r) => r[0] === 'Asks for')?.[1] === 'nothing', `a whole repository: no Folder row, pages only, nothing asked (${JSON.stringify(c2.rows)})`);
  check((await page.locator(`${IMP} #follow`).inputValue()) === 'tags', 'Follows: version tags, as the address named none and the answer follows tags');
  await ishot(page, `import-create-found-repo-${THEME}`, { fullPage: false });

  // 3. a newer look-up replaces an older one's answer; Follows looks again with its ref
  await field.fill('github.com/acme/slow');
  await page.waitForTimeout(1000); // the slow one is asked (700 ms after the last key)
  await field.fill('github.com/acme/tiles/calendar');
  await found();
  await page.waitForTimeout(1600); // past the slow one's answer
  check((await card()).title === 'Calendar', 'the newer look-up\'s answer stands; the older one never shows');
  await page.locator(`${IMP} #follow`).selectOption('pin:v1.2.0');
  await page.waitForTimeout(300);
  check(fake.calls.some(([, p, b]) => p === '/imports/resolve' && b.ref === 'v1.2.0'), 'a Follows change looks the source up with its ref');
  await found();
  check(/^It is pinned to v1\.2\.0: it doesn't update\./.test(await page.locator(`${IMP} p.upd`).textContent()), 'pinned: the sentence says it doesn\'t update');
  await page.locator(`${IMP} #follow`).selectOption('branch:main');
  await found();

  // D297: the short way, in the field
  const hint = () => page.locator(`${IMP} #src-hint`).evaluate((p) => p.textContent.replace(/\s+/g, ' ').trim());
  const since = (n) => fake.calls.slice(n).filter(([, p]) => p === '/imports/resolve').map(([, , b]) => b.source);
  let n0 = fake.calls.length;
  await paste(page, `${IMP} #src`, 'https://GitHub.com/acme/tiles.git/calendar');
  await found();
  check((await field.inputValue()) === 'github.com/acme/tiles/calendar', `a pasted https address shows the short way at once (${await field.inputValue()})`);
  check((await hint()) === 'Shown the short way: github.com/acme/tiles/calendar', `the hint line says so (${await hint()})`);
  check(JSON.stringify(since(n0)) === JSON.stringify(['github.com/acme/tiles/calendar']), `xbind is asked for the short form, once, never the long one (${since(n0)})`);
  check(await inField(), 'the field kept the focus');
  check(await page.locator(`${IMP} #src`).evaluate((el) => el.selectionStart === el.value.length), 'the caret at the end, where the paste left it');
  check(!/·/.test(await hint()), 'no middle dot in the line');
  await ishot(page, `r2-gomod-create-short-${THEME}`, { fullPage: false });
  await paste(page, `${IMP} #src`, 'git://github.com/acme/notes.git');
  await found();
  check((await field.inputValue()) === 'github.com/acme/notes' && (await hint()) === 'Shown the short way, fetched over https: github.com/acme/notesKeep git://',
    `a git:// address: fetched over https, said so, and the way back (${await hint()})`);
  await ishot(page, `r2-gomod-create-git-${THEME}`, { fullPage: false });
  n0 = fake.calls.length;
  await page.locator(`${IMP} [data-act="keep-typed"]`).click();
  await page.waitForTimeout(300);
  check((await field.inputValue()) === 'git://github.com/acme/notes.git' && since(n0).includes('git://github.com/acme/notes.git'), `Keep git:// puts back what was typed, and looks that up (${await field.inputValue()}: ${since(n0)})`);
  check(/^A repository, or a folder in one\./.test(await hint()), 'the hint is back');
  await field.fill('');
  await field.pressSequentially('https://github.com/acme/notes/', { delay: 10 });
  check((await field.inputValue()) === 'https://github.com/acme/notes/', 'typing isn\'t rewritten under the fingers');
  await found();
  check((await field.inputValue()) === 'github.com/acme/notes', `once typing pauses, the short way (${await field.inputValue()})`);
  await paste(page, `${IMP} #src`, 'github.com/acme/renamed');
  await found();
  const moved = await page.locator(`${IMP} [data-found] [data-sub]`).evaluateAll((els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
  check(JSON.stringify(moved) === JSON.stringify(['github.com/acme/renamed answers at github.com/acme/renamed-2 now.']) && (await card()).rows[0][0] === 'Repository',
    `a repository that moved: the card is where it answers now, one line under Repository from what was typed (${moved})`);
  await ishot(page, `r2-gomod-create-moved-${THEME}`, { fullPage: false });

  // 4. every error, under the field in place of the card
  const errs = [['calendar', 'not-an-address', /^That isn't a repository address\. Try github\.com\/owner\/repo, or github\.com\/owner\/repo\/folder\.$/],
    ['github.com/acme/private', 'cant-reach', /^Couldn't reach github\.com\/acme\/private: .*A private repository needs this host's SSH key added to it\.$/],
    ['github.com/acme/tiles@v9', 'no-ref', /has no branch or tag "v9"/], ['github.com/acme/tiles/nowhere', 'no-folder', /has no folder nowhere on main/],
    ['github.com/acme/tiles/docs', 'not-a-tile', /isn't a tile: it has no xbin\.json or index\.html/], ['github.com/acme/tiles/server', 'backend-no-isolation', /start xbind with --isolate/],
    ['github.com/acme/tiles/needs', 'uses-missing', /apps\/contacts.*svc:mail/s]];
  // the error a look-up of this text gave (the last one's went as the field changed)
  const errorFor = async (re) => {
    for (let i = 0; i < 50; i++) {
      const el = page.locator(`${IMP} [data-lookup-error]`);
      const t = (await el.count()) ? await el.innerText() : '';
      if (re.test(t)) return t;
      await page.waitForTimeout(100);
    }
    return (await page.locator(`${IMP} [data-lookup-error]`).count()) ? page.locator(`${IMP} [data-lookup-error]`).innerText() : '(none)';
  };
  for (const [text, name, re] of errs) {
    await paste(page, `${IMP} #src`, text);
    const e = await errorFor(re);
    check(re.test(e) && !(await page.locator(`${IMP} [data-found]`).count()), `${name}: "${e.replace(/\n/g, ' | ')}"`);
    if (name === 'uses-missing') check((await page.locator(`${IMP} [data-lookup-error] .l`).count()) === 2, 'one line per target');
    check(await page.locator(`${IMP} button[data-act="import"]`).isDisabled(), `${name}: Import is not offered`);
    await ishot(page, `import-create-error-${name}-${THEME}`, { fullPage: false });
  }
  // D293: the routes' newer refusals, each sentence whole; a person reads nothing about an admin's switch
  const under = () => page.locator(IMP).evaluate((el) => { const r = el.shadowRoot, t = (s) => (r.querySelector(s)?.textContent || '').replace(/\s+/g, ' ').trim();
    return { error: t('[data-lookup-error]'), retry: t('[data-retry]'), admin: t('[data-admin-line]'), allow: !!r.querySelector('[data-allow-host]'), found: !!r.querySelector('[data-found]') }; });
  for (const [text, name, , body] of SEC) {
    await paste(page, `${IMP} #src`, text);
    const e = await errorFor(new RegExp(body.error.slice(0, 40).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
    check(e.replace(/\s+/g, ' ').trim() === body.error, `${name}: the route's sentence, whole ("${e}")`);
    const u = await under();
    check(!u.admin && !u.allow, `${name}: no line and no button about allowing the host for a person`);
    if (name === 'private-host' || name === 'plain-files') await ishot(page, `sec-create-${name}-${THEME}`, { fullPage: false });
  }
  await paste(page, `${IMP} #src`, 'github.com/acme/busy');
  const said429 = await errorFor(/12 times in a row/);
  const retry = (await under()).retry;
  check(/try again in 2 s\.$/.test(said429) && /^xbind looks again in [12] s\.$/.test(retry), `a 429: xbind's sentence, and when it looks again (${said429} / ${retry})`);
  await ishot(page, `sec-create-rate-limited-${THEME}`, { fullPage: false });
  await found();
  check(fake.calls.filter(([, p, b]) => p === '/imports/resolve' && b.source === 'github.com/acme/busy').length === 2, 'then it looked again by itself, once, and found the tile');

  // 5. one act from paste to tile: Enter, busy, the tile placed, its window on Deploy
  fake.createDelay = 2500;
  await paste(page, `${IMP} #src`, `github.com/acme/tiles/${fresh}`);
  await found();
  await field.press('Enter');
  await page.waitForTimeout(1200);
  const busy = await page.locator(`${IMP} button[data-act="import"]`).textContent();
  check(/^Importing… 0:0\d$/.test(busy.trim()) && (await page.locator(IMP).count()) === 1, `the dialog stays, busy (${busy.trim()})`);
  await ishot(page, `import-create-busy-${THEME}`, { fullPage: false });
  await waitFor(page, (t, p) => t.isOpen(p), `apps/${fresh}`, { timeout: 15000, label: 'the imported tile on the screen' });
  check(!(await page.locator(IMP).count()) && !(await page.locator(DLG).count()), 'then the dialog is gone');
  const post = fake.calls.find(([m, p]) => m === 'POST' && p === '/imports');
  check(post && post[2].path === `apps/${fresh}` && post[2].source === `github.com/acme/tiles/${fresh}` && post[2].follow?.kind === 'branch' && post[2].owner === 'user:dev1' && post[2].commit === F.C.cur,
    `POST /imports {source, path, follow, owner, commit: the card's} (${JSON.stringify(post?.[2])})`);
  await waitFor(page, (t, p) => t.frameFor(p)?.testApi()?.layout === 'deployments', `apps/${fresh}`, { timeout: 15000, label: 'its window on the Deploy panel' });
  await waitFor(page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.view, `apps/${fresh}`, { timeout: 15000, label: 'the Source section' });
  await settle(page);
  await ishot(page, `import-create-result-deploy-panel-${THEME}`, { fullPage: false });
  await fr(page, `apps/${fresh}`, (f) => f.closeTerminal());
  await closeTile(page, `apps/${fresh}`);
  fake.createDelay = 0;

  // a taken name: the blank tab's own refusal, in the dialog
  await openCreate(page);
  await waitSel(page, `${DLG} [role="tab"]`);
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
  await page.locator(`${IMP} #src`).fill('github.com/acme/tiles/calendar');
  await waitSel(page, `${IMP} [data-found]`);
  await page.locator(`${IMP} #nm`).fill('dev1-notes');
  await page.locator(`${IMP} button[data-act="import"]`).click();
  await waitSel(page, `${IMP} [data-import-error]`, { timeout: 10000 });
  const taken = await page.locator(`${IMP} [data-import-error]`).innerText();
  check(/already exists/.test(taken), `a taken name: "${taken}"`);
  await ishot(page, `import-create-error-name-taken-${THEME}`, { fullPage: false });

  // 6. Escape closes
  await page.keyboard.press('Escape');
  await settle(page);
  check(!(await page.locator(IMP).count()) && !(await page.locator(DLG).count()), 'Escape closes the dialog');
  await sh(page, (t, tiles) => { t.setGeom(() => tiles); return t.flushSave(); }, saved);
  await closeCtx(ctx, page);

  // an older xbind: the route a plain 404 — the blank dialog exactly as before, no tabs
  const old = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1400, height: 1000 } });
  await old.page.route('**/api/xbin/imports/**', (r) => r.fulfill({ status: 404, contentType: 'text/plain', body: '404 page not found\n' }));
  await openShell(old.page);
  await usePersonalScreen(old.page);
  await openCreate(old.page);
  await waitSel(old.page, `${DLG} input[name="name"]`);
  await old.page.waitForTimeout(500);
  check(!(await old.page.locator(`${DLG} [role="tab"]`).count()), 'an older xbind: no tabs, today\'s dialog');
  await ishot(old.page, `import-create-older-xbind-no-tabs-${THEME}`, { fullPage: false });
  await old.page.keyboard.press('Escape');
  await closeCtx(old.ctx, old.page);

  // 7. a phone
  const phone = await login(browser, 'dev1', 'devpass123', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  await importFake(phone.page, { resolve: async (text) => answers[text] || { status: 422, body: { error: 'no' } } });
  await openShell(phone.page);
  await usePersonalScreen(phone.page);
  await openCreate(phone.page);
  await waitSel(phone.page, `${DLG} [role="tab"]`);
  await phone.page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(phone.page, `${IMP} #src`);
  await phone.page.locator(`${IMP} #src`).fill('github.com/acme/tiles/calendar');
  await waitSel(phone.page, `${IMP} [data-found]`);
  const box = await phone.page.locator(`${IMP} .box`).boundingBox();
  check(box && box.x >= 0 && box.x + box.width <= 390, `390 px: the dialog inside the screen (${JSON.stringify(box)})`);
  await ishot(phone.page, `import-create-found-phone-390-${THEME}`, { fullPage: false });
  // D293's long sentences at 390 px: wrapped inside the screen
  for (const [text, name, , body] of SEC.filter(([, n]) => ['plain-files', 'unpublished-commit', 'not-a-page-request'].includes(n))) {
    await paste(phone.page, `${IMP} #src`, text);
    await phone.page.waitForFunction((want) => document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile')?.shadowRoot.querySelector('[data-lookup-error]')?.textContent.includes(want.slice(0, 30)), body.error, { timeout: 10000 });
    const wide = await phone.page.evaluate(() => {
      const out = [], walk = (root) => { for (const el of root.querySelectorAll('*')) { const b = el.getBoundingClientRect(); if (b.width && b.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot); } };
      walk(document.querySelector('bx-shell').shadowRoot.querySelector('bx-import-tile').shadowRoot);
      return out;
    });
    check(wide.length === 0, `390 px, ${name}: the sentence wraps inside the screen (${wide.slice(0, 3).join(', ')})`);
    if (name === 'plain-files') await ishot(phone.page, `sec-create-${name}-phone-390-${THEME}`, { fullPage: false });
  }
  await phone.page.keyboard.press('Escape');
  await closeCtx(phone.ctx, phone.page);
  done();
}

module.exports = { importCreate };

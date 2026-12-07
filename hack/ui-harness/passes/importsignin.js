// hack/ui-harness/passes/importsignin.js — sign-ins for private repositories
// (D296, ui-2.md), as people meet them, on the real backend: a git server
// of the pass's own over https (../gitremote.js; the gitca build's git
// trusts its certificate) whose repositories ask for Basic auth, and an
// sshd of its own for an ssh repository.
//   1. a person pastes a private https repository in Create a new tile →
//      Import from git: xbind's sentence, the token form open under it (no
//      workspace choice for them), a wrong token → the host's refusal, the
//      form still there, its token field empty and focused; the right one →
//      the card with "Sign-in  Token, as ana" → Enter imports, and the
//      tile's Source section says the same, with Replace… and Remove;
//   2. the secret: each token typed is in exactly ONE request body (POST
//      /imports/signins) and in no address, no header, no other body, no
//      storage, no element's text, attribute or field, no event's detail,
//      no console line — in the page and its frames — nor in xbind's log;
//   3. the Source section: Replace… (a new token, then a check that signs
//      in with it), Remove, a check that then needs one (the row says so,
//      Sign in… opens the form in place), signed in again;
//   4. a workspace admin's choice "every import from <host>/acme" with its
//      line; the import goes through on the workspace's sign-in, and a
//      second repository under it imports with no form at all, for a person;
//   5. the admin console's "Sign-ins for private repositories": the row,
//      Add a sign-in (a token for another host) and Remove;
//   6. ssh (an sshd of the pass's own): Make a key for this tile → the key
//      box, its type line as xbind answered (post-quantum or RSA 4096), the
//      host's key; Look again before the key is added → the host's refusal,
//      the box still there; the key added → found → imported, Show key; the
//      host's key changed → Look at the new key → Trust the new key;
//   7. the vault sealed: the form's place says so, and the Source section's
//      row; unsealed again;
//   8. a phone (390 px): the form and the key box, nothing wider than it.
// Screenshots r2-signin-* (IMPORT_SHOTS, else out/).
const os = require('os');
const path = require('path');
const crypto = require('crypto');
const { URL, fs, login, privateHosts, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, checker, sleep, THEME } = require('../lib');
const { ishot } = require('../import-fake');
const { gitRemote, sshServer } = require('../gitremote');

const DLG = 'bx-dialog[open]', IMP = 'bx-import-tile[open]', FORM = `${IMP} bx-import-signin`;
const PAGE = (t) => `<!doctype html>\n<html lang="en" data-bx-theme="auto">\n<head>\n  <meta charset="utf-8">\n  <title>${t}</title>\n  <link rel="stylesheet" href="/vendor/theme.css">\n</head>\n<body class="bx">\n  <h1>${t}</h1>\n</body>\n</html>\n`;
const files = (folder, title) => ({ [`${folder}/xbin.json`]: `{\n  "title": "${title}"\n}\n`, [`${folder}/index.html`]: PAGE(title) });
const secret = (what) => `xbt_${what}_${crypto.randomBytes(12).toString('hex')}`;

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
async function importTab(page) {
  await openCreate(page);
  await waitSel(page, `${DLG} [role="tab"]`, { timeout: 15000 });
  await page.locator(`${DLG} [role="tab"]`, { hasText: 'Import from git' }).click();
  await waitSel(page, `${IMP} #src`);
}
const paste = (page, sel, text) => page.locator(sel).evaluate((el, t) => {
  el.focus();
  el.value = t;
  el.dispatchEvent(new InputEvent('input', { inputType: 'insertFromPaste', data: t, bubbles: true, composed: true }));
}, text);
// what the dialog shows: the refusal, the form, the card
const dialog = (page) => page.locator(IMP).evaluate((el) => {
  const r = el.shadowRoot, t = (n) => (n?.textContent || '').replace(/\s+/g, ' ').trim();
  const f = r.querySelector('bx-import-signin'), fr2 = f?.shadowRoot;
  const sec = fr2?.querySelector('[data-signin-secret]'), user = fr2?.querySelector('[data-signin-user]');
  return { error: t(r.querySelector('[data-lookup-error]')), found: !!r.querySelector('[data-found]'), busy: !!r.querySelector('.look'),
    form: f ? (fr2.querySelector('[data-signin-form]')?.getAttribute('data-signin-form') || 'none') : '', formText: t(fr2?.querySelector('.si')),
    heading: t(fr2?.querySelector('.h')), scopes: [...(fr2?.querySelectorAll('.scopes label') || [])].map(t), says: t(fr2?.querySelector('[data-workspace-says]')),
    secretType: sec?.type || '', secretAuto: sec?.getAttribute('autocomplete') || '', secretEmpty: sec ? !sec.value : null,
    secretFocused: !!fr2?.activeElement?.matches?.('[data-signin-secret]'), userHint: user?.placeholder || '', button: t(fr2?.querySelector('.btns button')),
    vault: t(fr2?.querySelector('[data-vault]')), signinError: t(fr2?.querySelector('[data-signin-error]')),
    key: fr2?.querySelector('[data-key-box]') ? { pub: t(fr2.querySelector('[data-public-key]')), type: t(fr2.querySelector('[data-key-type]')),
      why: t(fr2.querySelector('[data-key-why]')), hostKeys: [...fr2.querySelectorAll('[data-host-key]')].map(t), lead: t(fr2.querySelector('.lead')) } : null,
    cardSignin: t(r.querySelector('[data-found-signin]')), removeLink: !!r.querySelector('[data-found-signin] [data-act="remove-signin"]') };
});
// the Source section of a tile's window: its test surface
const src = (page, tile, fn, arg) => fr(page, tile, (f, t, a) => new Function('s', 'arg', `return (${a.fn})(s, arg)`)(f.deploy.panel()?.source(), a.arg), { fn: fn.toString(), arg: arg ?? null });
const siRow = (page, tile) => src(page, tile, (s) => s?.signin || null);
const SRC = (tile) => `.card[data-path="${tile}"] bx-import-source`;

// ---- where a secret may not be (2.) ----

// watch(ctx, page): every request the page and its frames send (address,
// headers, body), every console line, and — from the first script of every
// document on — every event's detail, as text
async function watch(ctx, page) {
  const seen = { requests: [], console: [] };
  await ctx.addInitScript(() => {
    const orig = EventTarget.prototype.dispatchEvent;
    window.__bxDetails = [];
    EventTarget.prototype.dispatchEvent = function (e) {
      try { if (e && e.detail != null) { const s = typeof e.detail === 'string' ? e.detail : JSON.stringify(e.detail); if (s) window.__bxDetails.push(s.slice(0, 4000)); } } catch { /* a detail that isn't data */ }
      if (window.__bxDetails.length > 4000) window.__bxDetails.splice(0, 2000);
      return orig.call(this, e);
    };
  });
  page.on('request', (r) => seen.requests.push({ url: r.url(), method: r.method(), headers: r.headers(), body: r.postData() || '' }));
  page.on('console', (m) => seen.console.push(m.text()));
  page.on('response', (r) => { if (r.status() === 403 && process.env.SIGNIN_DEBUG) console.log('[shots] 403', r.request().method(), r.url()); });
  return seen;
}
// inPage(page, needle) → the places of the page and its frames that hold needle
async function inPage(page, needle) {
  const hits = [];
  for (const f of page.frames()) {
    const got = await f.evaluate((n) => {
      const out = [], has = (s) => typeof s === 'string' && s.includes(n);
      try { for (const st of [localStorage, sessionStorage]) for (let i = 0; i < st.length; i++) if (has(st.key(i)) || has(st.getItem(st.key(i)))) out.push('storage'); } catch { /* none */ }
      if (has(document.cookie)) out.push('cookie');
      if (has(location.href)) out.push('address');
      const walk = (root) => {
        for (const el of root.querySelectorAll('*')) {
          for (const a of el.attributes) if (has(a.value)) out.push(`attribute ${el.tagName}.${a.name}`);
          if ((el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') && has(el.value)) out.push(`field ${el.tagName}#${el.id}`);
          if (el.shadowRoot) walk(el.shadowRoot);
        }
        if (has(root.textContent || '')) out.push('text');
      };
      walk(document);
      if ((window.__bxDetails || []).some(has)) out.push('an event\'s detail');
      return out;
    }, needle).catch(() => []);
    hits.push(...got.map((h) => `${f === page.mainFrame() ? 'page' : f.url().replace(/^.*\/c\//, 'frame ')}: ${h}`));
  }
  return [...new Set(hits)];
}
// sentOnce(seen, needle, label): the requests that carry needle — exactly one body, of POST /imports/signins
function sentOnce(check, seen, needle, label) {
  const enc = [needle, encodeURIComponent(needle), Buffer.from(needle).toString('base64')];
  const has = (s) => enc.some((e) => String(s || '').includes(e));
  const bodies = seen.requests.filter((r) => has(r.body));
  check(bodies.length === 1 && bodies[0].method === 'POST' && new globalThis.URL(bodies[0].url).pathname === '/api/xbin/imports/signins',
    `${label}: in exactly one request's body, POST /api/xbin/imports/signins (${bodies.map((r) => `${r.method} ${r.url}`).join(', ') || 'none'})`);
  const urls = seen.requests.filter((r) => has(r.url));
  check(urls.length === 0, `${label}: in no request's address (${urls.length})`);
  const heads = seen.requests.filter((r) => Object.entries(r.headers).some(([k, v]) => has(k) || has(v)));
  check(heads.length === 0, `${label}: in no request's header (${heads.length})`);
  check(!seen.console.some(has), `${label}: in no console line`);
}

async function importSignIn(browser) {
  const { check, skip, done } = checker(`import-signin-${THEME}`);
  const tmp = process.env.TMPDIR || os.tmpdir();
  const remote = await gitRemote(path.join(tmp, `gitremote-signin-${THEME}-${process.pid}`), { https: true });
  const sshDir = path.join(tmp, `sshd-signin-${THEME}-${process.pid}`);
  const HD = process.env.HARNESS_DIR || '';
  const T = { wrong: secret('wrong'), one: secret('one'), two: secret('two'), three: secret('three'), ws: secret('ws'), admin: secret('admin') };
  let admin, person, phone, sshd = null, wasPrivate = null, sealed = false, sshLink = '';
  const tiles = [];
  try {
    // the git server's certificate where the gitca xbind's git reads it (XBIN_HARNESS_GIT_CAINFO)
    if (HD) fs.copyFileSync(remote.ca, path.join(HD, 'gitca.pem'));
    const HOST = `127.0.0.1:${remote.port}`;
    const priv = remote.repo('acme/private'), second = remote.repo('acme/second'), third = remote.repo('acme/third'), other = remote.repo('other/private');
    other.commit(files('memo', 'Memo'), 'Memo 1.0.0');
    other.requireSignIn('ana', T.one);
    priv.commit(files('tasks', 'Tasks'), 'Tasks 1.0.0');
    second.commit(files('notes', 'Notes'), 'Notes 1.0.0');
    third.commit(files('board', 'Board'), 'Board 1.0.0');
    priv.requireSignIn('ana', T.one);
    second.requireSignIn('deploy-bot', T.ws);
    third.requireSignIn('deploy-bot', T.ws);

    admin = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 1000 } });
    wasPrivate = await privateHosts(admin.ctx.request, true); // 127.0.0.1 is this server itself (D295): allowed for the pass
    person = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 1000 } });
    const seen = await watch(person.ctx, person.page);
    await openShell(person.page);
    await usePersonalScreen(person.page);
    await sh(person.page, (t) => { t.setGeom(() => []); return t.flushSave(); });

    // 1. a person: the refusal, and the form open under it
    await importTab(person.page);
    await paste(person.page, `${IMP} #src`, `https://${HOST}/acme/private.git/tasks`);
    let d = await until(async () => { const x = await dialog(person.page); return x.error && x.form ? x : null; }, 60000);
    check(!!d && /can't be read: there is no repository there, or it is private/.test(d.error) && d.error.includes(`a sign-in for ${HOST} made in this workspace opens it`),
      `the look-up says why, xbind's sentence whole (${d?.error})`);
    check(d?.form === 'token', `the token form is open under it, nothing clicked (${d?.form})`);
    check(d?.heading === `Sign in to ${HOST}`, `its heading names the host (${d?.heading})`);
    check(d?.secretType === 'password' && d?.secretAuto === 'new-password', `the token field: a password field, autocomplete new-password (${d?.secretType}, ${d?.secretAuto})`);
    check(d?.userHint === 'any name works with a GitHub or GitLab token', `the user name's hint (${d?.userHint})`);
    check(d && d.scopes.length === 0 && !/every import from/.test(d.formText), `a person who isn't a workspace admin gets no workspace choice (${d?.scopes})`);
    check(/A token that can read the repository is enough: xbin only fetches\./.test(d?.formText || '') && d?.button === 'Sign in and look again', `its line and its one button (${d?.button})`);
    check(!(d?.formText || '').includes('·'), 'no middle dot in the form');
    await ishot(person.page, `r2-signin-form-person-${THEME}`, { fullPage: false });

    // the wrong token: the host's refusal, the form still there, its token field empty and focused
    const F = (sel) => person.page.locator(`${FORM} ${sel}`);
    await F('[data-signin-user]').fill('ana');
    await F('[data-signin-secret]').fill(T.wrong);
    await F('[data-signin-secret]').press('Enter');
    d = await until(async () => { const x = await dialog(person.page); return x.error && /refused/.test(x.error) && x.form ? x : null; }, 60000);
    check(!!d && d.error.startsWith(`${HOST} refused the token sign-in of ana`), `a wrong token: the host's refusal, said (${d?.error})`);
    check(d?.form === 'token' && d.secretEmpty === true, 'the form stays, its token field empty');
    const focused = await until(async () => ((await dialog(person.page)).secretFocused ? 1 : null), 5000);
    check(!!focused, 'the token field has the focus: type the right one');
    check(remote.signIns.some((s) => s.repo === 'acme/private' && s.sent && !s.ok), 'the wrong token reached the host, over https, and was refused there');
    await ishot(person.page, `r2-signin-refused-${THEME}`, { fullPage: false });
    sentOnce(check, seen, T.wrong, 'the wrong token');
    const look = seen.requests.filter((r) => /\/imports\/resolve\?/.test(r.url));
    check(look.some((r) => /[?&]signin=sg_/.test(r.url)), 'the look-up ran again by itself, naming the sign-in by its id');

    // the right token: found, the card's row, Remove
    await F('[data-signin-secret]').fill(T.one);
    await F('[data-signin-secret]').press('Enter');
    d = await until(async () => { const x = await dialog(person.page); return x.found ? x : null; }, 60000);
    check(!!d, 'the right token: the look-up found the tile');
    check(/^Sign-in\s*Token, as ana\s*Remove$/.test(d?.cardSignin || '') && d.removeLink, `the card says which sign-in, with Remove (${d?.cardSignin})`);
    check(remote.signIns.some((s) => s.repo === 'acme/private' && s.ok), 'the host got the token: git signed in over https');
    await ishot(person.page, `r2-signin-found-${THEME}`, { fullPage: false });
    sentOnce(check, seen, T.one, 'the token');
    let where = await inPage(person.page, T.one);
    check(where.length === 0, `the token survives nowhere in the page after the request: storage, text, attributes, fields, events (${where.join('; ')})`);
    where = await inPage(person.page, T.wrong);
    check(where.length === 0, `nor the wrong one (${where.join('; ')})`);

    // Enter imports: the tile's Source section says the sign-in it has
    const name = await person.page.locator(`${IMP} #nm`).inputValue();
    const TILE = `apps/${name}`;
    tiles.push(TILE);
    await person.page.locator(`${IMP} #src`).press('Enter');
    await waitFor(person.page, (t, p) => t.isOpen(p), TILE, { timeout: 90000, label: 'the imported tile on the screen' });
    await waitFor(person.page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.signin, TILE, { timeout: 30000, label: 'the Source section\'s Sign-in row' });
    await fr(person.page, TILE, (f) => { if (f.pop) f.setPop({ x: 700, y: 56, w: 720, h: 900 }); });
    await settle(person.page);
    let r = await siRow(person.page, TILE);
    check(r?.state === 'token' && r.text === 'Token, as ana' && JSON.stringify(r.actions) === '["Replace…","Remove"]', `Source: "Sign-in  Token, as ana" with Replace… and Remove (${JSON.stringify(r)})`);
    const item = async (tile, who = person) => (await (await who.ctx.request.get(`${URL}/api/xbin/imports?tile=${encodeURIComponent(tile)}`)).json()).items?.[0];
    let it = await item(TILE);
    check(it?.signin?.kind === 'token' && it.signin.scope === 'tile' && (it.signin.username === undefined || it.signin.username === 'ana') && !JSON.stringify(it).includes(T.one),
      `GET /imports: the tile's own token sign-in, metadata alone (${JSON.stringify(it?.signin)})`);
    await ishot(person.page, `r2-signin-source-${THEME}`, { fullPage: false });

    // 3. Replace…: a new token, and a check that signs in with it
    priv.requireSignIn('ana', T.two);
    const okBefore = remote.signIns.filter((s) => s.ok).length;
    await person.page.locator(`${SRC(TILE)} [data-act="signin-replace"]`).click();
    const IN = (sel) => person.page.locator(`${SRC(TILE)} bx-import-signin ${sel}`);
    await IN('[data-signin-secret]').waitFor({ timeout: 10000 });
    const btn = (await IN('[data-act="signin"]').innerText()).trim();
    check(btn === 'Sign in and check again', `Replace… opens the form in place (${btn})`);
    await IN('[data-signin-user]').fill('ana');
    await IN('[data-signin-secret]').fill(T.two);
    await IN('[data-signin-secret]').press('Enter');
    const said = await until(async () => { const s = await src(person.page, TILE, (x) => (x.busy ? '' : x.said)); return s && !(await siRow(person.page, TILE))?.form ? s : null; }, 60000);
    check(/^Checked: /.test(said || ''), `the tile's token replaced, then checked (${said})`);
    check(remote.signIns.filter((s) => s.ok).length > okBefore, 'the check signed in with the new token');
    r = await siRow(person.page, TILE);
    check(r?.state === 'token', `the row: the tile's own token again (${r?.state})`);
    sentOnce(check, seen, T.two, 'the new token');
    where = await inPage(person.page, T.two);
    check(where.length === 0, `the new token survives nowhere in the page (${where.join('; ')})`);

    // Remove, then a check that needs one: the row says so, Sign in… in place
    await person.page.locator(`${SRC(TILE)} [data-act="signin-remove"]`).click();
    await until(async () => !(await item(TILE))?.signin, 15000);
    it = await item(TILE);
    check(!it?.signin, 'Remove: the tile has no sign-in now');
    await until(async () => !(await siRow(person.page, TILE)), 10000);
    await src(person.page, TILE, (s) => s.act('check'));
    r = await until(async () => { const x = await siRow(person.page, TILE); return x?.state === 'needed' ? x : null; }, 60000);
    check(!!r && /can't be read/.test(r.text) && JSON.stringify(r.actions) === '["Sign in…"]', `a check that needs a sign-in: the row says why, Sign in… (${JSON.stringify(r)})`);
    const nv = await src(person.page, TILE, (s) => s.view);
    check(nv?.kind === 'checkFailed' && nv.boxShown === false, `…said once: no box below repeating the sentence (${nv?.kind}, box ${nv?.boxShown})`);
    await ishot(person.page, `r2-signin-needed-${THEME}`, { fullPage: false });
    priv.requireSignIn('ana', T.three);
    await person.page.locator(`${SRC(TILE)} [data-act="signin-new"]`).click();
    await IN('[data-signin-secret]').waitFor({ timeout: 10000 });
    await IN('[data-signin-user]').fill('ana');
    await IN('[data-signin-secret]').fill(T.three);
    await IN('[data-signin-secret]').press('Enter');
    r = await until(async () => { const x = await siRow(person.page, TILE); return x?.state === 'token' && !x.form ? x : null; }, 60000);
    check(!!r, `Sign in… in place: the tile signs in again (${JSON.stringify(r)})`);
    it = await item(TILE);
    check(!it?.state?.check?.error, `…and its check went through (${it?.state?.check?.error || 'no error'})`);
    sentOnce(check, seen, T.three, 'the token made in place');
    await person.page.keyboard.press('Escape');

    // 4. an admin's workspace sign-in from the dialog's choice
    const aseen = await watch(admin.ctx, admin.page);
    await openShell(admin.page);
    await usePersonalScreen(admin.page);
    await sh(admin.page, (t) => { t.setGeom(() => []); return t.flushSave(); });
    await importTab(admin.page);
    await paste(admin.page, `${IMP} #src`, `https://${HOST}/acme/second.git/notes`);
    d = await until(async () => { const x = await dialog(admin.page); return x.error && x.form ? x : null; }, 60000);
    check(JSON.stringify(d?.scopes) === JSON.stringify(['this tile', `every import from ${HOST}/acme`]), `a workspace admin: this tile, or every import from ${HOST}/acme (${JSON.stringify(d?.scopes)})`);
    const AF = (sel) => admin.page.locator(`${FORM} ${sel}`);
    await AF('.scopes input[value="workspace"]').check();
    d = await dialog(admin.page);
    check(d.says === `Anyone who may import a tile here can then import from ${HOST}/acme.`, `picked: the line that says who can then import (${d.says})`);
    await AF('[data-signin-user]').fill('deploy-bot');
    await AF('[data-signin-secret]').fill(T.ws);
    await ishot(admin.page, `r2-signin-workspace-choice-${THEME}`, { fullPage: false });
    await AF('[data-signin-secret]').press('Enter');
    d = await until(async () => { const x = await dialog(admin.page); return x.found ? x : null; }, 60000);
    check(!!d && d.cardSignin.replace(/^Sign-in\s*/, '') === `The workspace's for ${HOST}/acme` && !d.removeLink, `found on the workspace's sign-in, said so; no Remove here (${d?.cardSignin})`);
    sentOnce(check, aseen, T.ws, 'the workspace\'s token');
    const nm2 = await admin.page.locator(`${IMP} #nm`).inputValue();
    tiles.push(`apps/${nm2}`);
    await admin.page.locator(`${IMP} #src`).press('Enter');
    await waitFor(admin.page, (t, p) => t.isOpen(p), `apps/${nm2}`, { timeout: 90000, label: 'the admin\'s import on the screen' });
    check(true, 'imported on the workspace\'s sign-in');

    // …and a second repository under it: a person imports it with no form
    await importTab(person.page);
    await paste(person.page, `${IMP} #src`, `https://${HOST}/acme/third.git/board`);
    d = await until(async () => { const x = await dialog(person.page); return x.found || x.error ? x : null; }, 60000);
    check(!!d?.found && !d.form, `a second import under ${HOST}/acme: found at once, no form (${d?.error || 'found'})`);
    const nm3 = await person.page.locator(`${IMP} #nm`).inputValue();
    const BOARD = `apps/${nm3}`;
    tiles.push(BOARD);
    await person.page.locator(`${IMP} #src`).press('Enter');
    await waitFor(person.page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.signin, BOARD, { timeout: 90000, label: 'the board\'s Sign-in row' });
    r = await siRow(person.page, BOARD);
    check(r?.state === 'workspace' && /^The workspace's (for |sign-in)/.test(r.text) && r.actions.length === 0, `its Source section: the workspace's, nothing to click for a person (${JSON.stringify(r)})`);

    // 5. the admin console: the workspace's sign-in; Add a token for another host, Remove it
    await admin.page.evaluate(() => window.dispatchEvent(new CustomEvent('bx-open-tile', { cancelable: true, detail: { tile: 'tiles/admin', at: 'settings/signins' } })));
    await waitFor(admin.page, (t) => t.isOpen('tiles/admin'), null, { timeout: 15000, label: 'the admin console open' });
    await sh(admin.page, (t) => { t.setGeom((ts) => ts.map((o) => (o.path === 'tiles/admin' ? { ...o, x: 0, y: 0, w: 960, h: 820 } : o))); });
    await settle(admin.page);
    const con = admin.page.frames().find((f) => f.url().includes('/c/tiles/admin/')) || await until(async () => admin.page.frames().find((f) => f.url().includes('/c/tiles/admin/')), 15000);
    const C = (sel) => con.locator(`bx-admin-signins ${sel}`);
    await C('[data-imports-signins]').waitFor({ timeout: 20000 });
    const crow = async () => (await C('tr[data-signin] td').allInnerTexts()).map((x) => x.replace(/\s+/g, ' ').trim());
    let cr = await until(async () => { const x = await crow(); return x.length ? x : null; }, 10000);
    check(cr?.[0] === `${HOST}/acme` && cr[1] === 'Token, as deploy-bot' && /^by admin, just now$/.test(cr[2]) && /Remove/.test(cr[3]), `the console: where, kind, who made it and when, Remove (${JSON.stringify(cr)})`);
    const says = (await C('[data-imports-signins] > .sub').first().innerText()).trim();
    check(says === 'Imports from these places sign in with them. Anyone who may import a tile can import from what a sign-in reaches.', `its sentence (${says})`);
    const tilesList = await C('[data-tile-signins]').count();
    if (tilesList) {
      // collapsed: a closed <details> renders its summary alone, so its rows are read from the DOM, then seen once it is opened
      const tl = await C('[data-tile-signins]').evaluate((d) => ({ open: d.open, text: d.textContent }));
      check(!tl.open && /apps\//.test(tl.text), `the tiles' own sign-ins, collapsed below (open ${tl.open})`);
      await C('[data-tile-signins] summary').click();
      check(/apps\//.test(await C('[data-tile-signins] tr[data-tile-signin]').first().innerText()), 'opened: a row names the tile');
    }
    else skip('the tiles\' own sign-ins list: this xbind answers GET /imports/signins?all=1 with the workspace\'s alone (the list is drawn once it names tiles\' own)');
    await C('[data-act="add-signin"]').click();
    await C('[data-signin-where]').fill('git.lan.example/tools');
    await C('bx-import-signin [data-signin-user]').fill('robot');
    await C('bx-import-signin [data-signin-secret]').fill(T.admin);
    await ishot(admin.page, `r2-signin-admin-add-${THEME}`, { fullPage: false });
    await C('bx-import-signin [data-signin-secret]').press('Enter');
    cr = await until(async () => { const rows = await C('tr[data-signin]').allInnerTexts(); return rows.some((x) => /git\.lan\.example\/tools/.test(x)) ? rows : null; }, 15000);
    check(!!cr, `Add a sign-in: git.lan.example/tools on the list (${JSON.stringify(cr)})`);
    sentOnce(check, aseen, T.admin, 'the token added in the console');
    where = await inPage(admin.page, T.admin);
    check(where.length === 0, `…and nowhere in the console's page after (${where.join('; ')})`);
    await ishot(admin.page, `r2-signin-admin-${THEME}`, { fullPage: false });
    await C('tr[data-signin]:has-text("git.lan.example") [data-act="remove-signin"]').click();
    const goneRow = await until(async () => !(await C('tr[data-signin]').allInnerTexts()).some((x) => /git\.lan\.example/.test(x)), 15000);
    check(!!goneRow, 'Remove: off the list');

    // 6. ssh: a key xbind makes
    sshd = await sshServer(sshDir);
    if (sshd.why) {
      skip(`the ssh flow: ${sshd.why}`);
      sshd = null;
    } else {
      const keyed = remote.repo('acme/keyed');
      keyed.commit(files('cards', 'Cards'), 'Cards 1.0.0');
      // the repositories by a path without "@" (a run's directory has one, which a source reads as its ref): a link to them above it
      const segs = remote.root.split('/'), at = segs.findIndex((x) => x.includes('@'));
      sshLink = at < 0 ? remote.root : path.join(segs.slice(0, at).join('/') || '/', `signin-srv-${THEME}-${process.pid}`);
      if (sshLink !== remote.root) { fs.rmSync(sshLink, { force: true }); fs.symlinkSync(remote.root, sshLink); }
      const sshUrl = (name) => `ssh://${sshd.user}@127.0.0.1:${sshd.port}${sshLink}/${name}.git`;
      const SSH = `${sshUrl('acme/keyed')}/cards`; // (.git: where the repository ends)
      const made = [];
      person.page.on('response', async (resp) => {
        if (resp.request().method() === 'POST' && new globalThis.URL(resp.url()).pathname === '/api/xbin/imports/signins') made.push(await resp.json().catch(() => null));
      });
      await importTab(person.page);
      await paste(person.page, `${IMP} #src`, SSH);
      d = await until(async () => { const x = await dialog(person.page); return x.error && x.form ? x : null; }, 60000);
      check(d?.form === 'ssh' && d.button === 'Make a key for this tile', `an ssh address: one button, Make a key for this tile (${d?.form}: ${d?.button}; ${d?.error})`);
      await F('[data-act="make-key"]').click();
      d = await until(async () => { const x = await dialog(person.page); return x.key ? x : null; }, 60000);
      const ans = made.filter(Boolean).pop()?.signin || {};
      const wantType = ans.keyType === 'mldsa44-ed25519' ? 'Post-quantum (ML-DSA-44 with Ed25519)' : ans.keyType === 'rsa4096' ? 'RSA 4096' : '?';
      check(!!d?.key && d.key.pub === ans.publicKey && /^ssh-(mldsa44-ed25519|rsa) /.test(d.key.pub), `the key box: the public key xbind made (${(d?.key?.pub || '').slice(0, 40)}…)`);
      check(d?.key?.type.startsWith(wantType) && (ans.keyType === 'rsa4096' ? d.key.why === `${ans.why.replace(/\.$/, '')}.` || !ans.why : !d.key.why), `its type line as xbind answered: ${ans.keyType} → ${d?.key?.type}`);
      check((d?.key?.hostKeys || []).length > 0 && d.key.hostKeys.every((h) => /^SHA256:\S+ \S/.test(h)), `the host's keys, to compare (${d?.key?.hostKeys})`);
      check(d?.key?.lead === 'Add this key where the repository\'s access is set (a deploy key of the repository, or a key of a user who can read it), then look again.', `where to add it (${d?.key?.lead})`);
      await ishot(person.page, `r2-signin-key-${THEME}`, { fullPage: false });
      await F('[data-act="look-again"]').click();
      d = await until(async () => { const x = await dialog(person.page); return x.error && !x.busy && x.key && /refused|may read/.test(x.error) ? x : null; }, 60000);
      check(!!d, `Look again before the key is added: the host's refusal, the key box still there (${d?.error})`);
      await ishot(person.page, `r2-signin-key-refused-${THEME}`, { fullPage: false });
      sshd.authorize(d?.key?.pub || ans.publicKey);
      await F('[data-act="look-again"]').click();
      d = await until(async () => { const x = await dialog(person.page); return x.found ? x : null; }, 60000);
      check(!!d && d.cardSignin.replace(/^Sign-in\s*/, '').startsWith(`SSH key, ${ans.keyType === 'mldsa44-ed25519' ? 'post-quantum' : 'RSA 4096'}`), `the key added: found, the card says the key (${d?.cardSignin})`);
      const nm4 = await person.page.locator(`${IMP} #nm`).inputValue();
      const CARDS = `apps/${nm4}`;
      tiles.push(CARDS);
      await person.page.locator(`${IMP} #src`).press('Enter');
      await waitFor(person.page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy.panel()?.source()?.signin, CARDS, { timeout: 90000, label: 'the cards\' Sign-in row' });
      await fr(person.page, CARDS, (f) => { if (f.pop) f.setPop({ x: 700, y: 56, w: 720, h: 900 }); });
      r = await siRow(person.page, CARDS);
      check(r?.state === 'key' && JSON.stringify(r.actions) === '["Show key","Remove"]', `Source: the tile's own key, Show key and Remove (${JSON.stringify(r)})`);
      await person.page.locator(`${SRC(CARDS)} [data-act="signin-show"]`).click();
      r = await until(async () => { const x = await siRow(person.page, CARDS); return x?.key ? x : null; }, 10000);
      check(r?.key?.key === ans.publicKey, 'Show key: the same public key');
      await ishot(person.page, `r2-signin-source-key-${THEME}`, { fullPage: false });
      await person.page.locator(`${SRC(CARDS)} [data-act="signin-show"]`).click();
      // the host's key changed
      sshd.newHostKey();
      const back = await sshd.restart();
      check(!back, `the sshd restarted with another host key (${back || 'up'})`);
      await src(person.page, CARDS, (s) => s.act('check'));
      r = await until(async () => { const x = await siRow(person.page, CARDS); return x?.state === 'hostkey' ? x : null; }, 60000);
      check(!!r && /host key/.test(r.text) && JSON.stringify(r.actions) === '["Look at the new key"]', `a host key that changed: the sentence, Look at the new key (${JSON.stringify(r)})`);
      await person.page.locator(`${SRC(CARDS)} [data-act="signin-hostkey"]`).click();
      r = await until(async () => { const x = await siRow(person.page, CARDS); return x?.hostKeys ? x : null; }, 60000);
      check(!!r && r.hostKeys.trusted.length > 0 && r.hostKeys.now.length > 0 && r.hostKeys.trusted[0].fingerprint !== r.hostKeys.now[0].fingerprint, 'the keys it trusts beside the ones the host presents now');
      await ishot(person.page, `r2-signin-hostkey-${THEME}`, { fullPage: false });
      await person.page.locator(`${SRC(CARDS)} [data-act="signin-trust"]`).click();
      r = await until(async () => { const x = await siRow(person.page, CARDS); return x?.state === 'key' && !x.form ? x : null; }, 60000);
      check(!!r, `Trust the new key: checked again, the row is the key's (${JSON.stringify(await siRow(person.page, CARDS))})`);
      await person.page.keyboard.press('Escape');
    }

    // 8. a phone: the form, and the key box, nothing wider than the screen
    phone = await login(browser, 'dev1', 'devpass123', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
    await openShell(phone.page);
    await usePersonalScreen(phone.page);
    await importTab(phone.page);
    await paste(phone.page, `${IMP} #src`, `https://${HOST}/acme/private.git/tasks`);
    d = await until(async () => { const x = await dialog(phone.page); return x.form ? x : null; }, 60000);
    const wide = () => phone.page.evaluate(() => {
      const out = [], walk = (root) => { for (const el of root.querySelectorAll('*')) { const b = el.getBoundingClientRect(); if (b.width && b.right > innerWidth + 1) out.push(el.tagName + '.' + el.className); if (el.shadowRoot) walk(el.shadowRoot); } };
      const dlg = document.querySelector('bx-shell')?.shadowRoot?.querySelector('bx-import-tile');
      if (dlg) walk(dlg.shadowRoot);
      return out;
    });
    let w = await wide();
    check(d?.form === 'token' && w.length === 0, `at 390 px: the form, nothing wider than the screen (${w.slice(0, 4)})`);
    await ishot(phone.page, `r2-signin-form-phone-390-${THEME}`, { fullPage: false });
    if (sshd) {
      await phone.page.keyboard.press('Escape');
      await importTab(phone.page);
      await paste(phone.page, `${IMP} #src`, `ssh://${sshd.user}@127.0.0.1:${sshd.port}${sshLink}/acme/keyed.git/cards`);
      await until(async () => ((await dialog(phone.page)).form === 'ssh' ? 1 : null), 60000);
      // (this pass asks xbind to dial more often than a person does: a 429 is waited out, as a person would)
      for (let i = 0; i < 4; i++) {
        await phone.page.locator(`${FORM} [data-act="make-key"]`).click();
        d = await until(async () => { const x = await dialog(phone.page); return x.key || x.signinError ? x : null; }, 60000);
        const wait = /try again in (\d+) s/.exec(d?.signinError || '');
        if (!wait) break;
        await sleep((+wait[1] + 1) * 1000);
      }
      w = await wide();
      check(!!d?.key && w.length === 0, `at 390 px: the key box wraps the key, nothing wider than the screen (${d?.signinError || w.slice(0, 4)})`);
      await phone.page.locator(`${FORM} [data-public-key]`).scrollIntoViewIfNeeded();
      await ishot(phone.page, `r2-signin-key-phone-390-${THEME}`, { fullPage: false });
    }
    await closeCtx(phone.ctx, phone.page);
    phone = null;

    // 7. the vault sealed: the form's place, the Source section's row
    const seal = await admin.ctx.request.post(`${URL}/api/xbin/vault-seal`, { headers: { 'Sec-Fetch-Site': 'same-origin' } });
    sealed = seal.ok();
    if (!sealed) skip(`the sealed vault: POST /vault-seal answered ${seal.status()}`);
    else {
      await person.page.reload();
      await openShell(person.page);
      // a repository the workspace's sign-in reaches: xbind's sentence, no form, and no look again by itself
      await importTab(person.page);
      await paste(person.page, `${IMP} #src`, `https://${HOST}/acme/private.git/tasks`);
      // (a 429 first, from this pass's many look-ups: the dialog asks again by itself, and that answer is the one)
      d = await until(async () => { const x = await dialog(person.page); return x.error && !/try again in \d+ s/.test(x.error) ? x : null; }, 90000);
      const retry = await person.page.locator(`${IMP} [data-retry]`).count();
      check(!!d && /vault, which is sealed: an admin unseals it/.test(d.error) && !d.form && !retry, `a sign-in the sealed vault holds back: xbind's sentence, no form, no "looks again" (${d?.error})`);
      await person.page.keyboard.press('Escape');
      // one no sign-in reaches: the form's place says who unseals it
      await importTab(person.page);
      await paste(person.page, `${IMP} #src`, `https://${HOST}/other/private.git/memo`);
      d = await until(async () => { const x = await dialog(person.page); return x.vault ? x : null; }, 60000);
      check(d?.vault === 'The workspace vault is sealed: a workspace admin unseals it (bx vault unseal, or the admin console) before a sign-in can be made.' && !d.secretType,
        `the vault sealed: the form's place says who unseals it, no fields (${d?.vault || d?.error})`);
      await ishot(person.page, `r2-signin-vault-sealed-${THEME}`, { fullPage: false });
      await person.page.keyboard.press('Escape');
      await sh(person.page, (t, p) => { if (!t.isOpen(p)) t.openTile(p); }, TILE);
      await waitFor(person.page, (t, p) => !!t.frameFor(p)?.testApi(), TILE, { timeout: 30000, label: 'the tile\'s window' });
      await fr(person.page, TILE, (f) => f.open('deployments'));
      await waitFor(person.page, (t, p) => !!t.frameFor(p)?.testApi()?.deploy?.panel()?.source()?.view, TILE, { timeout: 30000, label: 'the tile\'s Source section' });
      await src(person.page, TILE, (s) => s.act('check'));
      r = await until(async () => { const x = await siRow(person.page, TILE); return x?.state === 'sealed' ? x : null; }, 60000);
      check(r?.text === 'The vault is sealed: updates can\'t sign in until an admin unseals it.' && r.actions.length === 0, `the Source section: the vault's row (${JSON.stringify(r)})`);
      await fr(person.page, TILE, (f) => { if (f.pop) f.setPop({ x: 700, y: 56, w: 720, h: 900 }); });
      await settle(person.page);
      await ishot(person.page, `r2-signin-source-sealed-${THEME}`, { fullPage: false });
      const un = await admin.ctx.request.post(`${URL}/api/xbin/vault-unseal`, { headers: { 'Sec-Fetch-Site': 'same-origin' }, data: { passphrase: 'xbin-dev-insecure-vault' } });
      sealed = !un.ok();
      check(un.ok(), `unsealed again (${un.status()})`);
      await src(person.page, TILE, (s) => s.act('check'));
      r = await until(async () => { const x = await siRow(person.page, TILE); return x?.state === 'token' ? x : null; }, 60000);
      check(!!r, 'unsealed: a check signs in again, the row is the tile\'s token');
    }

    // 2. the secrets in xbind's log, last
    if (HD) {
      let logText = '';
      try { logText = fs.readFileSync(path.join(HD, 'xbind.log'), 'utf8'); } catch { /* none */ }
      const inLog = Object.entries(T).filter(([, v]) => logText.includes(v)).map(([k]) => k);
      check(logText.length > 0 && inLog.length === 0, `no token in xbind's log (${inLog.join(', ') || 'none'})`);
    }
  } finally {
    if (sealed) await admin?.ctx.request.post(`${URL}/api/xbin/vault-unseal`, { headers: { 'Sec-Fetch-Site': 'same-origin' }, data: { passphrase: 'xbin-dev-insecure-vault' } }).catch(() => {});
    if (admin && wasPrivate !== null) await privateHosts(admin.ctx.request, wasPrivate).catch(() => {});
    if (phone) await closeCtx(phone.ctx, phone.page).catch(() => {});
    if (person) await closeCtx(person.ctx, person.page).catch(() => {});
    if (admin) await closeCtx(admin.ctx, admin.page).catch(() => {});
    if (sshd?.stop) await sshd.stop().catch(() => {});
    if (path.isAbsolute(sshDir) && /sshd-signin-/.test(path.basename(sshDir))) fs.rmSync(sshDir, { recursive: true, force: true });
    if (sshLink && /signin-srv-/.test(path.basename(sshLink))) fs.rmSync(sshLink, { force: true }); // (the link alone)
    await remote.close();
  }
  done();
}

module.exports = { importSignIn };

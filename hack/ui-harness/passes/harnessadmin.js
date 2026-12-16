// hack/ui-harness/passes/harnessadmin.js — covers D340: Workspace → Coding
// agents (<bx-harness-admin>, /vendor/harness-admin.js) in the settings
// window, through every state, on the backend's own example answers of
// GET /api/xbin/agent/harnesses (fixtures/harnesses/*.json, written by
// internal/harness TestWriteExamples) served by route interception — the
// harness xbind runs without isolation, so its own store is unavailable:
//   1. unavailable: the reason, plainly; no switch, no Check now, no
//      Update; the Shown switches alone (they are the workspace's bound);
//   2. never checked, and checking (each row's working mark, Check now
//      held); 3. updates available: Update a row, Built in, the versions,
//      one line a coding agent, columns aligned across rows, the nav
//      badge's count; 4. installing: the working mark on that row, every
//      other Update held with why — pressed, it says so and sends nothing;
//   5. a 409 from xbind said under the row it came from; 6. failed: Failed
//      and Try again, the reason under the row, the badge's needs-you mark;
//   7. a registry that couldn't be reached, said under the row; 8. this
//      image runs the latest, sandboxes on an older image don't
//      (updateScope "olderImages", three rows): "Up to date here" and "Update
//      1 older image" on each line, what that means said once for the
//      table; a release in force for older images
//      under a built-in In use, said in words;
//   9. managed with the previous release kept: Updated, the details'
//      releases, Use built-in sends {"release":"builtin"} and says so;
//  10. a coding agent switched off workspace-wide: dimmed, named so, still
//      updatable; the last shown one switched off on the real bound
//      (PUT /agents/policy): allowed, and what it means said; put back;
//  11. the window's filter ("gemini": its row alone) and the keyboard
//      (a row's details by Enter);
//  12. the admin console's tab (workspace → coding agents) and, with
//      /vendor/harness-admin.js answering 404 (an older xbind), its one
//      line; 13. dev1 (no workspace admin): no Workspace group, 403 from
//      the route.
// Screenshots: harness-admin-<state>-<theme>-<w>.png in OUT; with
// CODING_AGENTS_SHOTS=<dir>, the review set there (each state at 2560 × 1440
// compact and comfortable, 1440 × 900, 390 × 844).
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, login, closeCtx, openShell, usePersonalScreen, settle, sleep, sh, shot, checker, log } = require('../lib');

const FIX = path.join(__dirname, '..', 'fixtures', 'harnesses');
const SEC = 'workspace-coding-agents';
const WIN = 'bx-shell bx-settings';
const EL = `${WIN} bx-harness-admin`;
const ROW = (id) => `${EL} tbody[data-harness="${id}"]`;
const fixture = (name) => JSON.parse(fs.readFileSync(path.join(FIX, `${name}.json`), 'utf8'));
const H = (v, id) => v.harnesses.find((h) => h.id === id);

async function until(fn, label, timeout = 10000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(80);
  }
}

// the derived states the examples don't hold
const STATES = {
  unavailable: () => fixture('unavailable'),
  never: () => { const v = fixture('builtin-updates-available'); v.checkedAt = ''; for (const h of v.harnesses) { h.latest = { packages: [], checkedAt: '', error: '' }; h.update = false; } return v; },
  checking: () => { const v = fixture('builtin-updates-available'); for (const h of v.harnesses) h.state = 'checking'; return v; },
  updates: () => fixture('builtin-updates-available'),
  installing: () => fixture('installing'),
  failed: () => fixture('failed'),
  unreached: () => { const v = fixture('failed'); H(v, 'codex').latest.error = 'registry.npmjs.org: dial tcp 104.16.0.35:443: connect: connection refused'; return v; },
  older: () => fixture('older-images'),
  managed: () => fixture('managed-previous-kept'),
};

// the section's element, through the window's testApi
const api = (page, fn, arg) => page.evaluate(([src, a]) => {
  const w = document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings');
  const el = w && w.testApi().element('workspace-coding-agents');
  return new Function('t', 'arg', `return (${src})(t, arg)`)(el && el.testApi(), a);
}, [fn.toString(), arg ?? null]);
const rowText = (page, id) => page.locator(`${ROW(id)} tr.h`).innerText().then((t) => t.replace(/\s+/g, ' ').trim());
const noteOf = (page, id) => page.locator(`${ROW(id)} tr.note`).allInnerTexts().then((ts) => ts.join(' | ').replace(/\s+/g, ' ').trim());

// serve(ctx): GET /agent/harnesses from a view the pass sets; POSTs to the store answered as `post` says (null: xbind's)
function server(ctx) {
  const s = { view: null, posts: [], post: null };
  const ready = ctx.route('**/api/xbin/agent/harnesses**', async (r) => {
    const req = r.request();
    if (req.method() === 'GET' && s.view) {
      if (s.live) { // `shown` as xbind derives it: from the real bound (GET /agents/policy)
        const p = await (await ctx.request.get(`${URL}/api/xbin/agents/policy`)).json().catch(() => null);
        for (const h of s.view.harnesses) h.shown = !p || !Array.isArray(p.harnesses) || p.harnesses.includes(h.id);
      }
      return r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(s.view) });
    }
    if (req.method() === 'POST' && s.post) {
      s.posts.push({ url: req.url(), body: req.postData() });
      const a = s.post(req);
      return r.fulfill({ status: a.status, contentType: 'application/json', body: JSON.stringify(a.body) });
    }
    return r.continue();
  });
  s.set = async (page, name) => {
    s.view = typeof name === 'string' ? STATES[name]() : name;
    await api(page, (t) => t.reload());
    await settle(page);
  };
  s.ready = ready;
  return s;
}

async function openSection(page) {
  await sh(page, (t, id) => t.openSettings(id), SEC);
  await page.locator(`${EL}`).waitFor({ timeout: 15000 });
  await until(() => api(page, (t) => !!t && !!t.view), 'the view read');
  await settle(page);
}

async function states(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const S = server(ctx);
  await S.ready;
  try {
    S.view = STATES.updates();
    await openShell(page);
    await usePersonalScreen(page);
    await openSection(page);
    const navCount = async () => (await sh(page, (t) => t.settingsWindow().sections())).find((x) => x.id === SEC);
    const nb = await until(async () => { const x = await navCount(); return x && x.count ? x : null; }, 'the badge').catch(() => null);
    check(nb && nb.count === 4 && !nb.needs && nb.group === 'workspace', `the navigation's Coding agents (Workspace) counts the 4 updates (${JSON.stringify(nb)})`);

    // ---- 1. unavailable ----
    await S.set(page, 'unavailable');
    const why = await page.locator(`${EL} [data-unavailable]`).innerText().catch(() => '');
    check(/need isolation \(xbind --isolate\)/.test(why) && /Nothing is looked up or installed/.test(why), `unavailable: the reason, plainly (${why.slice(0, 160)})`);
    check(await page.locator(`${EL} [data-auto], ${EL} [data-check], ${EL} [data-update], ${EL} button.x`).count() === 0
      && await page.locator(`${EL} input[data-shown]`).count() === 5
      && JSON.stringify(await page.locator(`${EL} table.ht thead th`).allInnerTexts()) === JSON.stringify(['Shown', 'Coding agent', '']),
    'unavailable: no auto-update, no Check now, no Update, no details: the five Shown switches alone (xbin Agent\'s too)');
    await shot(page, `harness-admin-unavailable-${THEME}-1440`, { fullPage: false });

    // ---- 2. never checked; checking ----
    await S.set(page, 'never');
    check((await page.locator(`${EL} [data-checked]`).innerText()) === 'Never checked'
      && / 2\.1\.280 Built in unknown Not checked yet$/.test(await rowText(page, 'claude')), `never checked: said in the first row and on each line (${await rowText(page, 'claude')})`);
    await S.set(page, 'checking');
    const work = await page.locator(`${EL} tbody .sw.work.bx-working[role=status]`).allInnerTexts();
    check(work.length === 4 && work.every((t) => t.trim() === 'Checking for updates') && await page.locator(`${EL} [data-check]`).isDisabled()
      && (await page.locator(`${EL} [data-check]`).innerText()) === 'Checking', `checking: the working mark on every row, Check now held (${work})`);
    await shot(page, `harness-admin-checking-${THEME}-1440`, { fullPage: false });

    // ---- 3. updates available ----
    await S.set(page, 'updates');
    const ups = await page.locator(`${EL} button[data-update]`).allInnerTexts();
    check(ups.length === 4 && ups.every((t) => t === 'Update'), `updates: an Update on each row (${ups})`);
    check(/^Claude Code 2\.1\.280 Built in 2\.1\.347 Update$/.test(await rowText(page, 'claude')), `a row: the name, In use (the CLI's version) and its chip, Latest, the state (${await rowText(page, 'claude')})`);
    // xbin Agent (D342): first, part of xbin — xbind's version, nothing to update or go back to
    const xIds = await page.locator(`${EL} tbody[data-harness]`).evaluateAll((ts) => ts.map((t) => t.dataset.harness));
    check(xIds[0] === 'xbin' && /^xbin Agent 0\.3\.99 Part of xbin with xbin Updates with xbin$/.test(await rowText(page, 'xbin'))
      && await page.locator(`${ROW('xbin')} button[data-update]`).count() === 0, `xbin Agent's row: first, Part of xbin, Updates with xbin, no Update (${xIds}; ${await rowText(page, 'xbin')})`);
    await page.locator(`${ROW('xbin')} button.x`).click();
    await page.locator(`${ROW('xbin')} [data-part-of]`).waitFor({ timeout: 5000 }).catch(() => {});
    check(/^xbin Agent is part of xbin: it runs xbind's own build/.test(await page.locator(`${ROW('xbin')} [data-part-of]`).innerText().catch(() => '')),
      'its details: one line, part of xbin');
    await shot(page, `harness-admin-xbin-agent-${THEME}-1440`, { fullPage: false });
    await page.locator(`${ROW('xbin')} button.x`).click();
    const geo = await page.evaluate(() => {
      const r = document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-harness-admin').shadowRoot;
      return [...r.querySelectorAll('tbody tr.h')].map((tr) => ({ h: Math.round(tr.getBoundingClientRect().height), x: [...tr.children].map((c) => Math.round(c.getBoundingClientRect().left)) }));
    });
    check(geo.length === 5 && geo.every((g) => g.h <= 48) && geo.every((g) => JSON.stringify(g.x) === JSON.stringify(geo[0].x)),
      `one line a coding agent (≤ 48 px), its cells at the same x on every row (${JSON.stringify(geo)})`);
    await shot(page, `harness-admin-updates-${THEME}-1440`, { fullPage: false });

    // ---- 4. installing: one install at a time ----
    await S.set(page, 'installing');
    S.posts = []; S.post = () => ({ status: 202, body: S.view });
    const inst = await page.locator(`${ROW('claude')} .sw.work.bx-working`).innerText().catch(() => '');
    const held = await page.locator(`${ROW('codex')} button[data-update]`).evaluate((b) => [b.getAttribute('aria-disabled'), b.title]);
    check(inst.trim() === 'Installing 2.1.347' && held[0] === 'true' && held[1] === 'One install runs at a time: Claude Code is being installed.',
      `installing: the working mark with "Installing 2.1.347"; the other Updates held, with why (${inst}; ${held})`);
    await page.locator(`${ROW('codex')} button[data-update]`).click({ force: true }); // (aria-disabled: Playwright would wait for it to be enabled)
    await settle(page);
    check(S.posts.length === 0 && /One install runs at a time: Claude Code is being installed\. Codex can be updated when it is done\./.test(await noteOf(page, 'codex')),
      `a held Update pressed sends nothing and says why, under its row (${S.posts.length}; ${await noteOf(page, 'codex')})`);
    await shot(page, `harness-admin-installing-${THEME}-1440`, { fullPage: false });

    // ---- 5. a 409 from xbind ----
    await S.set(page, 'updates');
    S.posts = []; S.post = () => ({ status: 409, body: { error: 'another coding agent is being installed: one install runs at a time, try again when it is done', docs: '/docs/protocol/harnesses.md' } });
    await page.locator(`${ROW('codex')} button[data-update]`).click();
    await until(async () => (await noteOf(page, 'codex')).includes('another coding agent'), 'the 409 said').catch(() => {});
    check(S.posts.length === 1 && /\/agent\/harnesses\/codex\/update$/.test(S.posts[0].url) && /another coding agent is being installed: one install runs at a time/.test(await noteOf(page, 'codex'))
      && await page.locator(`${ROW('codex')} [data-note="bad"]`).count() === 1, `a 409: xbind's words under that row (${await noteOf(page, 'codex')})`);
    await shot(page, `harness-admin-busy409-${THEME}-1440`, { fullPage: false });

    // ---- 6. failed ----
    S.post = null;
    await S.set(page, 'failed');
    check(/Failed Try again$/.test(await rowText(page, 'gemini')) && /^The update failed, so new sessions keep Gemini CLI 0\.60\.0\. @google\/gemini-cli 0\.73\.0: gemini --version said "0\.72\.0", not 0\.73\.0\.$/.test(await noteOf(page, 'gemini')),
      `failed: Failed and Try again on the row, the reason under it (${await rowText(page, 'gemini')} / ${await noteOf(page, 'gemini')})`);
    await shot(page, `harness-admin-failed-${THEME}-1440`, { fullPage: false });

    // ---- 7. a registry that couldn't be reached ----
    await S.set(page, 'unreached');
    check(/^The last check couldn't read the latest version \(the last known is 0\.177\.4\)\. registry\.npmjs\.org: dial tcp .*connection refused\.$/.test(await noteOf(page, 'codex'))
      && await page.locator(`${ROW('codex')} [data-note="warn"]`).count() === 1, `a registry that couldn't be reached: said under the row (${await noteOf(page, 'codex')})`);
    await shot(page, `harness-admin-unreached-${THEME}-1440`, { fullPage: false });

    // ---- 8. this image runs the latest; sandboxes on older images don't (updateScope "olderImages") ----
    await S.set(page, 'older');
    const olderRows = await page.locator(`${EL} tbody[data-harness]`).evaluateAll((ts) => ts.filter((t) => /Update 1 older image/.test(t.textContent)).map((t) => t.dataset.harness));
    const olderLines = await page.locator(`${EL} [data-older-images]`).allInnerTexts();
    const rowNotes = (await Promise.all(olderRows.map((id) => noteOf(page, id)))).filter(Boolean);
    check(JSON.stringify(olderRows) === '["codex","gemini","opencode"]' && /Up to date here Update 1 older image$/.test(await rowText(page, 'codex')) && !rowNotes.length
      && olderLines.length === 1 && /^Up to date here: the current base image already runs the latest\. Sandboxes still on an older image \(tile sandboxes and terminals not yet moved to the current one\) run that image's own version; Update installs the latest for them\.$/.test(olderLines[0].replace(/\s+/g, ' ').trim()),
    `updateScope "olderImages" on three rows: each says "Up to date here" and "Update 1 older image" on its line alone; what an older image is, said once for the table (${olderRows}; ${olderLines.length} line(s): ${olderLines.join(' | ').slice(0, 160)}; row lines: ${rowNotes.length})`);
    // a release in force for older images while this image runs its own: said, not a contradiction
    await api(page, (t) => t.open('claude'));
    await settle(page);
    const od = await page.locator(`${ROW('claude')} tr.more tbody tr`).evaluateAll((trs) => trs.map((tr) => [tr.dataset.source, tr.classList.contains('cur'), !!tr.querySelector('[data-for-older]')]));
    const kept = await page.locator(`${ROW('claude')} [data-kept]`).innerText();
    check(/^Claude Code 2\.1\.350 Built in 2\.1\.350 Up to date$/.test(await rowText(page, 'claude')) && JSON.stringify(od) === JSON.stringify([['builtin', true, false], ['r1797444300', false, true], ['latest', false, false]])
      && /^This image carries 2\.1\.350 itself, so its new sessions run the built-in one; the active release stays in force for sandboxes on older images/.test(kept),
    `a release kept in force for older images: In use Built in, the release marked "Older images", said in words (${JSON.stringify(od)}; ${kept.slice(0, 120)})`);
    await shot(page, `harness-admin-older-${THEME}-1440`, { fullPage: false });
    await page.locator(`${ROW('claude')} button.x`).click(); // closed again

    // ---- 9. managed, the previous release kept: the details, Use built-in ----
    await S.set(page, 'managed');
    check(/^Claude Code 2\.1\.350 Updated \S.* 2\.1\.350 Up to date$/.test(await rowText(page, 'claude')), `managed: In use 2.1.350 "Updated …", Up to date (${await rowText(page, 'claude')})`);
    const x = page.locator(`${ROW('claude')} button.x`);
    await x.focus();
    await page.keyboard.press('Enter');
    await settle(page);
    const det = await page.locator(`${ROW('claude')} tr.more tbody tr`).evaluateAll((trs) => trs.map((tr) => [tr.dataset.source, tr.querySelector('button[data-use]')?.textContent || '', tr.classList.contains('cur')]));
    check(await x.getAttribute('aria-expanded') === 'true' && JSON.stringify(det) === JSON.stringify([['builtin', 'Use built-in', false], ['r1797440700', '', true], ['r1797343500', 'Use previous', false], ['latest', '', false]]),
      `Enter on the row's details: built in, the release in use, the previous one, the latest; Use built-in and Use previous (${JSON.stringify(det)})`);
    const heads = await page.locator(`${ROW('claude')} tr.more thead th`).allInnerTexts();
    check(heads[1].replace(/\s+/g, ' ') === 'CLI claude-code' && heads[2].replace(/\s+/g, ' ') === 'Adapter claude-agent-acp', `the packages' columns, the CLI first (${heads.map((h) => h.replace(/\s+/g, ' '))})`);
    await shot(page, `harness-admin-managed-details-${THEME}-1440`, { fullPage: false });
    S.posts = [];
    S.post = () => { const v = STATES.managed(); const c = H(v, 'claude'); c.active = { source: 'builtin', release: '', installedAt: '', packages: c.builtin.packages }; c.releases[0].active = false; c.releases[0].previous = true; c.releases[1].previous = false; c.update = true; return { status: 200, body: v }; };
    await page.locator(`${ROW('claude')} button[data-use="builtin"]`).click();
    await until(async () => (await noteOf(page, 'claude')).includes('built-in'), 'Use built-in said').catch(() => {});
    check(S.posts.length === 1 && /\/agent\/harnesses\/claude\/use$/.test(S.posts[0].url) && JSON.parse(S.posts[0].body || '{}').release === 'builtin'
      && /new sessions run the built-in version\. Sessions already running keep theirs\./.test(await noteOf(page, 'claude')),
    `Use built-in: POST …/claude/use {"release":"builtin"}, and it says so (${S.posts.map((p) => p.body)}; ${await noteOf(page, 'claude')})`);
    S.post = null;

    // ---- 10. switched off workspace-wide ----
    await S.set(page, 'failed');
    const off = await page.locator(ROW('opencode')).evaluate((t) => [t.className, t.querySelector('input[data-shown]').checked, t.querySelector('.nm-chip')?.textContent || '']);
    check(off[0].includes('off') && off[1] === false && off[2] === 'Not shown' && await page.locator(`${ROW('opencode')} button[data-update]`).getAttribute('aria-disabled') === 'false',
      `a coding agent switched off workspace-wide: dimmed, "Not shown", still updatable (${off})`);

    // the real bound: Claude alone shown, then switched off — allowed, and what it means said
    const was = await (await ctx.request.get(`${URL}/api/xbin/agents/policy`)).json();
    await ctx.request.put(`${URL}/api/xbin/agents/policy`, { data: { harnesses: ['claude'] } });
    S.live = true;
    await S.set(page, 'updates');
    try {
      await page.locator(`${ROW('claude')} input[data-shown] + .bxs-track`).click();
      const pol = await until(async () => { const p = await (await ctx.request.get(`${URL}/api/xbin/agents/policy`)).json(); return Array.isArray(p.harnesses) && !p.harnesses.length ? p : null; }, 'the bound empty').catch(() => null);
      const banner = await page.locator(`${EL} [data-none-shown]`).innerText().catch(() => '');
      check(!!pol && /^No coding agent is shown: nobody in this workspace is offered one, and new agent sessions are refused until you show one again\./.test(banner),
        `the last shown one switched off: PUT /agents/policy {harnesses: []}, and what it means said (${JSON.stringify(pol && pol.harnesses)}; ${banner})`);
      await shot(page, `harness-admin-none-shown-${THEME}-1440`, { fullPage: false });
      // and on again: the bound back to every one of them? Claude alone — the rest stay off
      await page.locator(`${ROW('claude')} input[data-shown] + .bxs-track`).click();
      const back = await until(async () => { const p = await (await ctx.request.get(`${URL}/api/xbin/agents/policy`)).json(); return JSON.stringify(p.harnesses) === '["claude"]' ? p : null; }, 'claude back').catch(() => null);
      const gone = await until(async () => (await page.locator(`${EL} [data-none-shown]`).count()) === 0, 'the line gone').catch(() => false);
      check(!!back && gone, `…switched on again: Claude alone in the bound, the line gone (${JSON.stringify(back && back.harnesses)})`);
    } finally {
      S.live = false;
      await ctx.request.put(`${URL}/api/xbin/agents/policy`, { data: { harnesses: was.harnesses === 'any' || was.harnesses == null ? null : was.harnesses } });
    }

    // ---- 11. the filter ----
    await S.set(page, 'failed');
    await page.locator(`${WIN} header .find input`).fill('gemini');
    await until(async () => (await page.locator(`${EL} tbody[data-harness]:not([data-bxs-hide])`).count()) === 1, 'the filter').catch(() => {});
    const vis = await page.locator(`${EL} tbody[data-harness]:not([data-bxs-hide])`).evaluateAll((ts) => ts.map((t) => t.dataset.harness));
    check(JSON.stringify(vis) === '["gemini"]', `the filter "gemini": its row alone, with its note (${vis})`);
    await page.locator(`${WIN} header .find input`).fill('');
    await settle(page);

    const text = await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-harness-admin').shadowRoot.textContent);
    check(!text.includes('·'), 'no "·" in the section');
    check(!errs.length, `no page errors (${errs.join(' | ')})`);
  } finally {
    await closeCtx(ctx, page);
  }
}

// ---- 12. the admin console's tab; an xbind without the element ----
async function adminTab(browser, check) {
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const S = server(A.ctx);
  await S.ready;
  S.view = STATES.failed();
  try {
    await A.page.goto(`${URL}/c/tiles/admin/#coding-agents`);
    await A.page.locator('bx-admin-harnesses bx-harness-admin tbody[data-harness="gemini"]').waitFor({ timeout: 20000 });
    await settle(A.page);
    const tab = await A.page.locator('bx-admin .tabs button[aria-selected="true"], bx-admin [aria-selected="true"]').allInnerTexts().catch(() => []);
    check(await A.page.locator('bx-admin-harnesses bx-harness-admin tbody[data-harness]').count() === 5
      && /Failed Try again/.test((await A.page.locator('bx-admin-harnesses bx-harness-admin tbody[data-harness="gemini"] tr.h').innerText()).replace(/\s+/g, ' ')),
    `the admin console's workspace → coding agents tab hosts the same element (${tab.join(' / ')})`);
    await shot(A.page, `harness-admin-console-${THEME}-1440`, { fullPage: false });
    await A.ctx.route('**/vendor/harness-admin.js', (r) => r.fulfill({ status: 404, body: '' }));
    await A.page.reload();
    const line = await A.page.locator('bx-admin-harnesses [data-no-harnesses]').innerText({ timeout: 15000 }).catch(() => '');
    check(line === 'This xbind is older than the coding agents\' versions: update xbind to manage them here.' && await A.page.locator('bx-admin-harnesses').evaluate((e) => e.shadowRoot.querySelectorAll('p').length) === 1,
      `an xbind without /vendor/harness-admin.js: one plain line (${line})`);
    await shot(A.page, `harness-admin-console-old-xbind-${THEME}-1440`, { fullPage: false });
  } finally { await closeCtx(A.ctx, A.page); }
}

// ---- 13. a person who isn't a workspace admin ----
async function notAdmin(browser, check) {
  const D = await login(browser, 'dev1', 'devpass123', { viewport: { width: 1440, height: 900 } });
  try {
    await openShell(D.page);
    await sh(D.page, (t) => t.openSettings('coding-agents'));
    await sleep(300);
    const s = await sh(D.page, (t) => t.settingsWindow().sections());
    const r = await D.ctx.request.get(`${URL}/api/xbin/agent/harnesses`);
    check(!s.some((x) => x.group === 'workspace') && s.some((x) => x.id === 'coding-agents') && r.status() === 403,
      `dev1: no Workspace group (their own Coding agents there), GET /agent/harnesses 403 (${s.map((x) => x.id)}; ${r.status()})`);
  } finally { await closeCtx(D.ctx, D.page); }
}

// ---- CODING_AGENTS_SHOTS=<dir>: the review set ----
async function review(browser, dir) {
  fs.mkdirSync(dir, { recursive: true });
  const sizes = [{ w: 2560, h: 1440, density: 'compact' }, { w: 2560, h: 1440, density: 'comfortable' }, { w: 1440, h: 900 }, { w: 390, h: 844, mobile: true }];
  const open = { managed: ['claude'], failed: ['gemini'], older: ['claude'] };
  for (const sz of sizes) {
    const A = await login(browser, 'admin', 'admin', { viewport: { width: sz.w, height: sz.h }, ...(sz.mobile ? { hasTouch: true, isMobile: true } : {}) });
    const S = server(A.ctx);
    await S.ready;
    try {
      if (sz.density) await A.ctx.request.put(`${URL}/api/xbin/prefs/density`, { data: JSON.stringify(sz.density), headers: { 'Content-Type': 'application/json' } });
      S.view = STATES.updates();
      await openShell(A.page);
      await usePersonalScreen(A.page);
      await openSection(A.page);
      for (const name of Object.keys(STATES)) {
        await S.set(A.page, name);
        await api(A.page, (t, ids) => t.setOpen(ids), open[name] || []);
        await sleep(250);
        await A.page.screenshot({ path: path.join(dir, `admin-${name}-${THEME}-${sz.w}x${sz.h}${sz.density ? `-${sz.density}` : ''}.png`) });
      }
    } finally {
      await A.ctx.request.delete(`${URL}/api/xbin/prefs/density`).catch(() => {});
      await closeCtx(A.ctx, A.page);
    }
  }
  const C = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const S = server(C.ctx);
  await S.ready;
  S.view = STATES.managed();
  try {
    await C.page.goto(`${URL}/c/tiles/admin/#coding-agents`);
    await C.page.locator('bx-admin-harnesses bx-harness-admin tbody[data-harness]').first().waitFor({ timeout: 20000 });
    await sleep(300);
    await C.page.screenshot({ path: path.join(dir, `admin-console-tab-${THEME}-1440x900.png`) });
    await C.ctx.route('**/vendor/harness-admin.js', (r) => r.fulfill({ status: 404, body: '' }));
    await C.page.reload();
    await C.page.locator('bx-admin-harnesses [data-no-harnesses]').waitFor({ timeout: 15000 }).catch(() => {});
    await C.page.screenshot({ path: path.join(dir, `admin-console-tab-older-xbind-${THEME}-1440x900.png`) });
  } finally { await closeCtx(C.ctx, C.page); }
  log(`harnessAdmin: the review set in ${dir}`);
}

async function harnessAdmin(browser) {
  const { check, done } = checker('harness-admin');
  await states(browser, check);
  await adminTab(browser, check);
  await notAdmin(browser, check);
  if (process.env.CODING_AGENTS_SHOTS) await review(browser, process.env.CODING_AGENTS_SHOTS);
  log(`harnessAdmin: screenshots in ${OUT}`);
  done();
}

module.exports = { harnessAdmin };

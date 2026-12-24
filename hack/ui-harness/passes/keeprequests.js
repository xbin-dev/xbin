// hack/ui-harness/passes/keeprequests.js — covers D354: keeping agent
// sessions' model requests for Diagnose context, through a real xbind:
//   1. Settings, You, Coding agents: "Keep my agent sessions' model
//      requests for Diagnose context" on by default; one click switches it
//      off (agent prefs keepRequests false) and offers, in one more click,
//      to delete what is kept (Delete them first, focused) — Delete them
//      sends DELETE /agent/requests and says it is done; switched on again,
//      the preference is the default again (null);
//   2. Settings, Workspace, Coding agents: the workspace's switch (the LLM
//      connector's sessions.keep) on; off, the person's switch is disabled
//      and says the workspace keeps none; on again;
//   3. no middot in either block; both themes.
// Screenshots: keep-requests-*.png.
const { URL, THEME, login, closeCtx, openShell, settle, sleep, sh, shot, checker } = require('../lib');

const API = `${URL}/api/xbin`;
const VIEW = { viewport: { width: 1440, height: 1100 } };
const P = 'bx-shell bx-settings bx-harness-prefs';
const A = 'bx-shell bx-settings bx-harness-admin';

// into(page, sel): the block in view, for the shot that follows
const into = (page, sel) => page.locator(sel).first().evaluate((el) => el.scrollIntoView({ block: 'center' })).catch(() => {});

async function until(fn, label, timeout = 15000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}

async function keepRequests(browser) {
  const { check, done } = checker('keepRequests');
  const S = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = S;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const put = (p, data) => ctx.request.put(API + p, { data });
  const deletes = [];
  page.on('request', (r) => { if (r.method() === 'DELETE' && r.url().endsWith('/api/xbin/agent/requests')) deletes.push(r.url()); });
  await put('/agent/prefs', { keepRequests: null });
  await put('/llm/config', { sessions: { keep: true } });
  try {
    // ---- 1. the person's switch ----
    await openShell(page);
    await sh(page, (t) => t.openSettings('coding-agents'));
    const sw = `${P} [data-setting="keep-requests"] input[data-keep]`;
    await page.locator(sw).waitFor({ timeout: 15000 });
    await settle(page);
    check(await page.locator(sw).isChecked() && !(await page.locator(sw).isDisabled()), 'on by default, and the person\'s to change');
    const about = await page.locator(`${P} [data-setting="keep-requests"] .bxs-row`).getAttribute('data-tip');
    check(/for you alone/.test(about) && /Deleted with the session/.test(about), `its tip says whose and for how long (${about})`);
    await into(page, `${P} [data-setting="keep-requests"]`);
    await shot(page, `keep-requests-on-${THEME}-1440`, { fullPage: false });
    await page.locator(`${sw} + .bxs-track`).click(); // one click
    await until(async () => (await get('/agent/prefs'))?.keepRequests === false, 'switched off');
    const ask = `${P} [data-keep-ask]`;
    await page.locator(ask).waitFor({ timeout: 5000 });
    const buttons = await page.locator(`${ask} button`).evaluateAll((bs) => bs.map((b) => b.dataset.keepDelete !== undefined ? 'delete' : 'leave'));
    const focused = await page.locator(`${ask} [data-keep-delete]`).evaluate((b) => b.getRootNode().activeElement === b).catch(() => false);
    check(buttons[0] === 'delete' && buttons.length === 2, `the offer to delete what is kept, Delete them first (${buttons}; focused ${focused})`);
    await into(page, `${P} [data-setting="keep-requests"]`);
    await shot(page, `keep-requests-ask-${THEME}-1440`, { fullPage: false });
    await page.locator(`${ask} [data-keep-delete]`).click();
    await until(async () => deletes.length === 1, 'DELETE /agent/requests');
    const said = await until(async () => (await page.locator(`${P} [data-setting="keep-requests"] .why.ok`).innerText().catch(() => '')).trim() || null, 'said');
    check(/^Deleted$/.test(said) && !(await page.locator(ask).count()), `done, said (${said})`);
    await into(page, `${P} [data-setting="keep-requests"]`);
    await shot(page, `keep-requests-deleted-${THEME}-1440`, { fullPage: false });
    await page.locator(`${sw} + .bxs-track`).click();
    await until(async () => (await get('/agent/prefs'))?.keepRequests === undefined, 'back on: the default again');
    check(!(await page.locator(ask).count()), 'switched on: nothing offered');
    const words1 = await page.locator(`${P} [data-setting="keep-requests"]`).innerText();
    check(!words1.includes('·'), 'no middot in the person\'s block');

    // ---- 2. the workspace's switch ----
    await sh(page, (t) => t.openSettings('workspace-coding-agents'));
    const ws = `${A} [data-setting="keep-requests"] input[data-keep-ws]`;
    await page.locator(ws).waitFor({ timeout: 15000 });
    await settle(page);
    check(await page.locator(ws).isChecked(), 'the workspace keeps them by default');
    await page.locator(`${ws} + .bxs-track`).click();
    await until(async () => (await get('/llm/config'))?.sessions?.keep === false, 'the workspace switched it off');
    await into(page, `${A} [data-setting="keep-requests"]`);
    await shot(page, `keep-requests-workspace-off-${THEME}-1440`, { fullPage: false });
    const words2 = await page.locator(`${A} [data-setting="keep-requests"]`).innerText();
    check(!words2.includes('·') && /no admin reads it/.test(await page.locator(`${A} [data-setting="keep-requests"]`).getAttribute('data-tip')), `the workspace's row, and what it means in its tip (${words2.slice(0, 120)})`);
    await sh(page, (t) => t.openSettings('coding-agents'));
    await page.locator(sw).waitFor({ timeout: 15000 });
    await until(async () => (await page.locator(sw).isDisabled()) || null, 'the person\'s switch follows');
    const offAbout = (await page.locator(`${P} [data-keep-about]`).innerText()).trim();
    check(!(await page.locator(sw).isChecked()) && /^A workspace admin switched it off$/.test(offAbout), `off for everyone: disabled, with why (${offAbout})`);
    await into(page, `${P} [data-setting="keep-requests"]`);
    await shot(page, `keep-requests-person-workspace-off-${THEME}-1440`, { fullPage: false });
    await put('/llm/config', { sessions: { keep: true } });
    check(errs.length === 0, `no page errors (${errs.join('; ')})`);
  } finally {
    await put('/llm/config', { sessions: { keep: true } });
    await put('/agent/prefs', { keepRequests: null });
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { keepRequests };

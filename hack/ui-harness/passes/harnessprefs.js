// hack/ui-harness/passes/harnessprefs.js — covers D340: You → Coding agents
// (<bx-harness-prefs>, /vendor/harness-prefs.js) on the real API, with the
// scripted coding agent ("Fake agent (tests)": the harness xbind registers
// it, unisolated) — and every launcher honouring "Shown to me":
//   1. the table: a row a coding agent of the catalog, each with its
//      sign-in as a chip, Default (one radio group) and Shown to me; one
//      line each, columns aligned; a coding agent the workspace's bound
//      leaves out (PUT /agents/policy) listed last, dimmed, with why, and
//      nothing to change on it;
//   2. Default: a radio writes `harness`, read back from GET /agent/prefs;
//   3. hiding the default: `hidden` written, the default cleared as xbind
//      does it, the table showing what the PUT answered, and it says so;
//   4. the launchers: the tile window's cards leave it out and fold it
//      under "Hidden by you" (its card still there in the fold, and the
//      way to the setting, which opens the settings window on this
//      section); the + menu's submenu; the Agent tab's coding-agent
//      picker leaves it out and names it on its "Hidden by you" line,
//      whose button still picks it; shown again, offered again;
//   5. the defaults a new session starts with: Mode (no bypass mode
//      offered: Yolo named instead) and Model saved, then a session started
//      from the launcher's card runs in that mode on that model (GET
//      /term/sessions); Clear puts the model back to the agent's own;
//   6. saved sign-ins of one coding agent in its row: a pasted key added
//      through the sign-in card (the row's chip names it), a second one,
//      Make default, Rename, Remove with its confirmation.
// Screenshots: harness-prefs-*.png; CODING_AGENTS_SHOTS=<dir>: the review set.
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, sh, fr, waitFor, shot, checker, log } = require('../lib');

const SEC = 'coding-agents';
const WIN = 'bx-shell bx-settings';
const EL = `${WIN} bx-harness-prefs`;
const ROW = (id) => `${EL} tbody[data-harness="${id}"]`;
const TILE = 'apps/focusy';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const PASTED = 'sk-ant-api03-FAKEFAKE-harness-prefs-key-0001'; // an obvious fake
const enc = encodeURIComponent;

async function until(fn, label, timeout = 10000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(80);
  }
}
const api = (page, fn, arg) => page.evaluate(([src, a]) => {
  const w = document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings');
  const el = w && w.testApi().element('coding-agents');
  return new Function('t', 'arg', `return (${src})(t, arg)`)(el && el.testApi(), a);
}, [fn.toString(), arg ?? null]);

async function harnessPrefs(browser) {
  const { check, done } = checker('harness-prefs');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const put = (p, data) => ctx.request.put(API + p, { data });
  const prefs = () => get('/agent/prefs');
  const wipeSignins = async () => { for (const h of (await get('/agent/signins'))?.harnesses || []) for (const s of h.signins || []) await ctx.request.delete(`${API}/agent/signins/${s.id}`); };
  const endSessions = async () => { for (const s of (await get(`/term/sessions?cwd=${enc(TILE)}`)) || []) await ctx.request.delete(`${API}/term/sessions/${enc(s.id)}`); };
  const pol0 = await get('/agents/policy');
  const tidy = async () => {
    // (every coding agent's entry: this pass and its review set write them; an earlier run's must not hide one here)
    await put('/agent/prefs', { harness: '', lastKind: '', harnesses: Object.fromEntries(['xbin', 'claude', 'codex', 'gemini', 'opencode', 'fake'].map((id) => [id, null])) });
    await put('/agents/policy', { harnesses: null });
    await wipeSignins();
    await endSessions();
  };
  await tidy();
  await put('/agent/signins/policy', { enabled: true, trust: true });
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await page.locator(`${ROW('fake')}`).waitFor({ timeout: 15000 });
    await settle(page);

    // ---- 1. the table ----
    const ids = await page.locator(`${EL} tbody[data-harness]`).evaluateAll((ts) => ts.map((t) => t.dataset.harness));
    const heads = await page.locator(`${EL} table.ht thead th`).allInnerTexts();
    // (no Version column here: no CLI has a version unisolated, and xbin Agent's alone — xbind's — doesn't make one)
    check(JSON.stringify(ids) === JSON.stringify(['xbin', 'claude', 'codex', 'gemini', 'opencode', 'fake']) && JSON.stringify(heads.slice(0, 4)) === JSON.stringify(['Coding agent', 'Sign-in', 'Default', 'Shown to me']),
      `a row a coding agent, in the catalog's order (xbin Agent first, D342); Coding agent, Sign-in, Default, Shown to me (${ids}; ${heads})`);
    const chips = await page.locator(`${EL} [data-signin-chip]`).allInnerTexts();
    // xbin Agent has no sign-in: on this workspace (no model connected) it isn't available, and says so
    check(chips.length === 6 && chips[0] === 'Not available' && chips.slice(1).every((c) => c === 'No saved sign-in'), `each with its sign-in as a chip (${chips})`);
    const xTitle = await page.locator(`${ROW('xbin')} [data-signin-chip]`).getAttribute('data-tip');
    check(/^xbin Agent runs on the workspace's language models, and none is connected: an admin connects one/.test(xTitle || ''), `its chip says why (${xTitle})`);
    // nothing picked: the Default radio shows what xbind starts — xbin Agent unavailable here, so the first offered
    check(await page.locator(`${ROW('claude')} input[data-default-radio]`).isChecked() && await page.locator(`${EL} input[data-default-radio]:checked`).count() === 1,
      'nothing picked: the radio falls on xbind\'s default (Claude Code: xbin Agent can\'t run here)');
    const geo = await page.evaluate(() => {
      const r = document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-harness-prefs').shadowRoot;
      return [...r.querySelectorAll('tbody tr.h')].map((tr) => ({ h: Math.round(tr.getBoundingClientRect().height), x: [...tr.children].map((c) => Math.round(c.getBoundingClientRect().left)) }));
    });
    check(geo.every((g) => g.h <= 48) && geo.every((g) => JSON.stringify(g.x) === JSON.stringify(geo[0].x)), `one line a coding agent, columns aligned (${JSON.stringify(geo)})`);
    await shot(page, `harness-prefs-table-${THEME}-1440`, { fullPage: false });
    // switched off for the workspace: last, dimmed, why, nothing to change
    await put('/agents/policy', { harnesses: ['xbin', 'claude', 'codex', 'gemini', 'opencode'] });
    await api(page, (t) => t.reload());
    await until(async () => (await page.locator(`${ROW('fake')}.off`).count()) === 1, 'fake off').catch(() => {});
    const offRow = await page.locator(ROW('fake')).evaluate((t) => ({ last: !t.nextElementSibling || t.nextElementSibling.localName !== 'tbody', cls: t.className, why: t.querySelector('[data-off]')?.textContent || '', inputs: t.querySelectorAll('input, button').length }));
    check(offRow.last && offRow.cls === 'off' && offRow.why === 'Switched off for this workspace by its admins' && offRow.inputs === 0,
      `switched off for the workspace: listed last, dimmed, why, nothing to change (${JSON.stringify(offRow)})`);
    await shot(page, `harness-prefs-workspace-off-${THEME}-1440`, { fullPage: false });
    await put('/agents/policy', { harnesses: null });
    await api(page, (t) => t.reload());
    await until(async () => (await page.locator(`${ROW('fake')}.off`).count()) === 0, 'fake on').catch(() => {});

    // ---- 2. Default ----
    await page.locator(`${ROW('fake')} input[data-default-radio]`).check();
    const p1 = await until(async () => { const p = await prefs(); return p && p.harness === 'fake' ? p : null; }, 'the default saved').catch(() => null);
    check(!!p1 && await page.locator(`${ROW('fake')} input[data-default-radio]`).isChecked()
      && await page.locator(`${EL} input[data-default-radio]:checked`).count() === 1, `Default: the radio writes harness "fake", one checked (${p1 && p1.harness})`);

    // ---- 3. hiding the default ----
    await page.locator(`${ROW('fake')} input[data-mine] + .bxs-track`).click();
    const p2 = await until(async () => { const p = await prefs(); return p && p.harnesses?.fake?.hidden && await page.locator(`${ROW('fake')} .nm-chip`).count() ? p : null; }, 'hidden saved, and shown here').catch(() => null);
    await settle(page);
    const msg = await page.locator(`${ROW('fake')} tr.note`).innerText().catch(() => '');
    check(!!p2 && !p2.harness && !(await page.locator(`${ROW('fake')} input[data-default-radio]`).isChecked()) && await page.locator(`${ROW('fake')} input[data-default-radio]`).isDisabled()
      && /Fake agent \(tests\) was your default: pick another/.test(msg) && (await page.locator(`${ROW('fake')} .nm-chip`).innerText()) === 'Hidden from you',
    `hiding the default: hidden saved, the default cleared as xbind answered, said so (${JSON.stringify(p2 && { harness: p2.harness, fake: p2.harnesses.fake })}; ${msg})`);
    await shot(page, `harness-prefs-hidden-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.closeSettings());

    // ---- 4. the launchers ----
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await page.locator(`${FRAME} .launcher .lcard[data-provider]`).first().waitFor({ timeout: 15000 });
    await settle(page);
    const cards = await page.locator(`${FRAME} .launcher [data-start-cells] .lcard[data-provider]`).evaluateAll((bs) => bs.map((b) => b.dataset.provider));
    const fold = page.locator(`${FRAME} .launcher details[data-hidden-by-you]`);
    check(!cards.includes('fake') && cards.includes('claude') && await fold.count() === 1 && /Hidden by you\s*1/.test(await fold.locator('summary').innerText()),
      `the tile window's cards leave it out; one "Hidden by you" fold (${cards}; ${await fold.locator('summary').innerText().catch(() => '')})`);
    await fold.locator('summary').click();
    await settle(page);
    check(await fold.locator('.lcard[data-provider="fake"]').isVisible() && await fold.locator('[data-hidden-settings]').isVisible(), 'the fold opens to its card, and the way to the setting');
    await shot(page, `harness-prefs-launcher-hidden-${THEME}-1440`, { fullPage: false });
    const items = await fr(page, TILE, (f) => f.launcherItems());
    const sub = await fr(page, TILE, (f) => f.hiddenItems());
    check(!items.includes('Fake agent (tests)') && items.includes('Hidden by you') && JSON.stringify(sub) === JSON.stringify(['Fake agent (tests)', 'sep', 'Coding agents settings']),
      `the + menu: not among the agents, under Hidden by you with the way to the setting (${JSON.stringify(items)}; ${JSON.stringify(sub)})`);
    // the way to the setting: the settings window, on this section
    await fold.locator('[data-hidden-settings]').click();
    await until(async () => (await sh(page, (t) => t.settingsOpen && t.settingsWindow()?.section)) === SEC, 'the settings window on Coding agents').catch(() => {});
    check(await sh(page, (t) => t.settingsWindow()?.section) === SEC, 'Coding agents settings opens the settings window on this section');
    await sh(page, (t) => t.closeSettings());
    // the Agent tab's chooser
    const n0 = await fr(page, TILE, (f) => f.tabs.length);
    await fr(page, TILE, (f) => f.startKind('agent'));
    await waitFor(page, (t, a) => (t.frameFor(a)?.testApi().agent()?.providerChoices || []).length > 1, TILE, { timeout: 15000, label: 'the Agent tab\'s chooser' });
    const choices = await fr(page, TILE, (f) => f.agent().providerChoices);
    const line = await fr(page, TILE, (f) => f.agent().hiddenByYou);
    check(!choices.includes('fake') && choices.includes('claude') && JSON.stringify(line) === '["fake"]', `the Agent tab: its picker leaves it out, its Hidden by you line names it (${choices}; ${line})`);
    await page.locator(`${FRAME} bx-agent .bx-hidden-line button[data-provider="fake"]`).click();
    await settle(page);
    check(await fr(page, TILE, (f) => f.agent().provider) === 'fake' && (await fr(page, TILE, (f) => f.agent().providerChoices)).includes('fake'),
      'its button still picks it for this tab (the picker then shows it)');
    await shot(page, `harness-prefs-agent-tab-hidden-${THEME}-1440`, { fullPage: false });
    await fr(page, TILE, (f, t, n) => { for (let i = f.tabs.length - 1; i >= n; i--) f.closeTab(i); }, n0);

    // shown again: offered again (the launcher follows the settings window at once)
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await page.locator(`${ROW('fake')} input[data-mine] + .bxs-track`).click();
    await until(async () => { const p = await prefs(); return p && !p.harnesses?.fake?.hidden; }, 'shown again').catch(() => {});
    await sh(page, (t) => t.closeSettings());
    await waitFor(page, (t, a) => (t.frameFor(a)?.testApi().launcherItems() || []).includes('Fake agent (tests)'), TILE, { timeout: 10000, label: 'offered again' }).catch(() => {});
    check((await fr(page, TILE, (f) => f.launcherItems())).includes('Fake agent (tests)') && await fr(page, TILE, (f) => f.hiddenItems()) === null
      && await page.locator(`${FRAME} .launcher details[data-hidden-by-you]`).count() === 0, 'shown again: the launcher offers it again, no fold');

    // ---- 5. the defaults a new session starts with ----
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await api(page, (t) => t.open('fake'));
    const mode = page.locator(`${ROW('fake')} select[data-mode]`);
    const modes = await mode.locator('option').evaluateAll((os) => os.map((o) => o.value));
    const never = await page.locator(`${ROW('fake')} [data-default="mode"] .bxs-about`).innerText();
    check(JSON.stringify(modes) === JSON.stringify(['', 'ask', 'auto']) && /^Not offered as a default: Yolo$/.test(never),
      `Mode: the agent's own default, then its modes; the bypass one named, not offered (${modes}; ${never})`);
    await mode.selectOption('auto');
    await until(async () => (await prefs())?.harnesses?.fake?.mode === 'auto', 'mode saved').catch(() => {});
    const model = page.locator(`${ROW('fake')} input[data-model]`);
    await model.fill('fake-fast');
    await model.press('Enter');
    await model.evaluate((i) => i.dispatchEvent(new Event('change', { bubbles: true })));
    const p3 = await until(async () => { const p = await prefs(); return p?.harnesses?.fake?.model === 'fake-fast' ? p : null; }, 'model saved').catch(() => null);
    check(!!p3 && p3.harnesses.fake.mode === 'auto', `Mode and Model saved (${JSON.stringify(p3 && p3.harnesses.fake)})`);
    await shot(page, `harness-prefs-defaults-${THEME}-1440`, { fullPage: false });
    await sh(page, (t) => t.closeSettings());
    const before = (await get(`/term/sessions?cwd=${enc(TILE)}`)).map((s) => s.id);
    await fr(page, TILE, (f) => f.open('term')); // (closing the window's last tab closed it)
    await page.locator(`${FRAME} .launcher .lcard[data-provider="fake"]`).first().click({ timeout: 15000 });
    const sess = await until(async () => {
      const s = ((await get(`/term/sessions?cwd=${enc(TILE)}`)) || []).find((x) => x.kind === 'agent' && !before.includes(x.id));
      return s && s.model ? s : null;
    }, 'the new session', 30000).catch(() => null);
    const rows = sess ? [] : ((await get(`/term/sessions?cwd=${enc(TILE)}`)) || []).map((x) => ({ id: x.id, provider: x.provider, mode: x.mode, model: x.model, status: x.status }));
    check(!!sess && sess.provider === 'fake' && sess.mode === 'auto' && sess.model === 'fake-fast',
      `a new session from the launcher runs in that mode, on that model (${JSON.stringify(sess ? { provider: sess.provider, mode: sess.mode, model: sess.model } : { before, rows, tabs: await fr(page, TILE, (f) => f.tabs) })})`);
    await endSessions();
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await api(page, (t) => t.open('fake'));
    await page.locator(`${ROW('fake')} button[data-clear="model"]`).click();
    // (the server has it before this page has read its answer: wait for both)
    const p4 = await until(async () => { const p = await prefs(); return p && !p.harnesses?.fake?.model && await page.locator(`${ROW('fake')} input[data-model]`).inputValue() === '' ? p : null; }, 'model cleared').catch(() => null);
    const iv = await page.locator(`${ROW('fake')} input[data-model]`).inputValue();
    check(!!p4 && iv === '', `Clear: back to the agent's own model (${JSON.stringify((await prefs())?.harnesses?.fake)}; the field: "${iv}")`);

    // ---- 6. saved sign-ins ----
    const add = async (name) => {
      await page.locator(`${ROW('fake')} button[data-add]`).click();
      const card = page.locator(`${ROW('fake')} bx-agent-signin.adding`);
      await card.locator('button.paste-instead').click();
      await card.locator('input.secret').fill(PASTED);
      await card.locator('input.name').fill(name);
      await page.keyboard.press('Enter');
      await page.locator(`${ROW('fake')} table.sg th[scope=row]`, { hasText: name }).waitFor({ timeout: 10000 });
    };
    await add('Work');
    await until(async () => (await page.locator(`${ROW('fake')} [data-signin-chip]`).innerText()) === 'Saved: Work', 'the chip').catch(() => {});
    check((await page.locator(`${ROW('fake')} [data-signin-chip]`).innerText()) === 'Saved: Work' && (await get('/agent/signins')).harnesses.find((h) => h.id === 'fake').signins.length === 1,
      `a pasted key added through the sign-in card: listed, the row's chip names it (${await page.locator(`${ROW('fake')} [data-signin-chip]`).innerText()})`);
    await add('Spare');
    const spare = page.locator(`${ROW('fake')} table.sg tr`, { hasText: 'Spare' });
    await spare.locator('button[data-make-default]').click();
    await until(async () => (await get('/agent/signins')).harnesses.find((h) => h.id === 'fake').signins.find((s) => s.name === 'Spare')?.default, 'Spare default').catch(() => {});
    check((await get('/agent/signins')).harnesses.find((h) => h.id === 'fake').signins.find((s) => s.name === 'Spare')?.default === true, 'Make default');
    await page.locator(`${ROW('fake')} table.sg tr`, { hasText: 'Spare' }).locator('button[data-rename]').click();
    await page.locator(`${ROW('fake')} input.rename`).fill('Backup');
    await page.keyboard.press('Enter');
    await page.locator(`${ROW('fake')} table.sg th[scope=row]`, { hasText: 'Backup' }).waitFor({ timeout: 10000 }).catch(() => {});
    check((await get('/agent/signins')).harnesses.find((h) => h.id === 'fake').signins.some((s) => s.name === 'Backup'), 'Rename');
    await shot(page, `harness-prefs-signins-${THEME}-1440`, { fullPage: false });
    await page.locator(`${ROW('fake')} table.sg tr`, { hasText: 'Work' }).locator('button[data-remove]').click();
    const confirm = await page.locator(`${ROW('fake')} [data-remove-yes]`).isVisible();
    await page.locator(`${ROW('fake')} [data-remove-yes]`).click();
    const left = await until(async () => { const s = (await get('/agent/signins')).harnesses.find((h) => h.id === 'fake').signins; return s.length === 1 ? s : null; }, 'removed').catch(() => null);
    check(confirm && !!left && left[0].name === 'Backup', `Remove asks first, then removes (${JSON.stringify(left && left.map((s) => s.name))})`);
    const all = await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-harness-prefs').shadowRoot.textContent);
    check(!all.includes(PASTED) && !all.includes('·'), 'no secret and no "·" in the section');
    check(!errs.length, `no page errors (${errs.join(' | ')})`);
    if (process.env.CODING_AGENTS_SHOTS) await review(browser, process.env.CODING_AGENTS_SHOTS, ctx);
  } finally {
    await tidy().catch(() => {});
    await put('/agents/policy', { harnesses: pol0 && Array.isArray(pol0.harnesses) ? pol0.harnesses : null }).catch(() => {});
    await closeCtx(ctx, page);
  }
  log(`harnessPrefs: screenshots in ${OUT}`);
  done();
}

// ---- CODING_AGENTS_SHOTS=<dir>: the review set — the section (a row open, one hidden, a sign-in saved) and a launcher with a hidden one ----
async function review(browser, dir, adminCtx) {
  fs.mkdirSync(dir, { recursive: true });
  await adminCtx.request.put(`${API}/agent/prefs`, { data: { harness: 'claude', harnesses: { gemini: { hidden: true }, fake: { mode: 'auto', model: 'fake-fast', options: { effort: 'high' } } } } });
  const sizes = [{ w: 2560, h: 1440, density: 'compact' }, { w: 2560, h: 1440, density: 'comfortable' }, { w: 1440, h: 900 }, { w: 390, h: 844, mobile: true }];
  for (const sz of sizes) {
    const A = await login(browser, 'admin', 'admin', { viewport: { width: sz.w, height: sz.h }, ...(sz.mobile ? { hasTouch: true, isMobile: true } : {}) });
    try {
      if (sz.density) await A.ctx.request.put(`${API}/prefs/density`, { data: JSON.stringify(sz.density), headers: { 'Content-Type': 'application/json' } });
      await openShell(A.page);
      await usePersonalScreen(A.page);
      await sh(A.page, (t, id) => t.openSettings(id), SEC);
      await A.page.locator(`${ROW('fake')}`).waitFor({ timeout: 15000 });
      await sleep(300);
      const tag = `${THEME}-${sz.w}x${sz.h}${sz.density ? `-${sz.density}` : ''}`;
      await A.page.screenshot({ path: path.join(dir, `prefs-table-${tag}.png`) });
      await api(A.page, (t) => t.open('fake'));
      await sleep(300);
      await A.page.screenshot({ path: path.join(dir, `prefs-open-${tag}.png`) });
      await sh(A.page, (t) => t.closeSettings());
      if (!sz.density || sz.density === 'compact') {
        await openTile(A.page, TILE);
        await fr(A.page, TILE, (f) => f.open('term'));
        await A.page.locator(`${FRAME} .launcher details[data-hidden-by-you] summary`).click({ timeout: 15000 }).catch(() => {});
        await sleep(300);
        await A.page.screenshot({ path: path.join(dir, `launcher-hidden-${tag}.png`) });
      }
    } finally {
      await A.ctx.request.delete(`${API}/prefs/density`).catch(() => {});
      await closeCtx(A.ctx, A.page);
    }
  }
  log(`harnessPrefs: the review set in ${dir}`);
}

module.exports = { harnessPrefs };

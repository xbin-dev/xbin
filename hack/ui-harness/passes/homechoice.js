// hack/ui-harness/passes/homechoice.js — the question xbin asks before a
// person's first session on a tile that isn't only theirs (D255): which
// home — "Use a fresh home here" (nothing of theirs is visible to the
// tile) or "Trust this tile" (their real home; warned and armed). On
// apps/leads — the Sales org's, which dev1 and sales1 can change — for the
// admin who runs this pass. Needs HARNESS_ISOLATE=1 (no sandboxes: nothing
// is asked, and the pass checks that).
//
// It checks: (a) a new terminal there asks first: the sheet names the tile,
// its owner and who can change it — each fact its own row, each person a
// chip, no "·" anywhere — with the two choices and Cancel; (b) Cancel
// starts nothing (no tab, no session); (c) "Use a fresh home here" (the
// person's click) starts the terminal on a fresh home — the bar says so —
// and the answer is remembered: (d) the second terminal starts without a
// question; (e) the chip's change menu offers "Trust this tile"; (f) after
// a forget the question is back, and "Trust this tile" on the sheet is
// armed (not as it appears, not a script's click, not Enter) and gives the
// real home. Then the sheet and the chip, shot dark and light, desktop and
// 430 px wide (home-choice-<view>-<theme>-<width>.png).
const { URL, OUT, login, closeCtx, fr, waitFor, openShell, usePersonalScreen, openTile, shotEl, checker, log } = require('../lib');

const TILE = 'apps/leads';
const API = `${URL}/api/xbin/agent/signins`;

async function open(browser, opts) {
  const { ctx, page } = await login(browser, 'admin', 'admin', opts);
  const get = async (path = '') => (await ctx.request.get(API + path)).json();
  const sessions = async () => (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=${encodeURIComponent(TILE)}`)).json();
  const clean = async () => {
    await ctx.request.put(`${API}/policy`, { data: { enabled: true, trust: true } });
    for (const s of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
    const v = await get();
    for (const t of v.trusted || []) await ctx.request.delete(`${API}/trust/${t.id}`);
    for (const h of v.homes || []) await ctx.request.delete(`${API}/homes/${h.id}`);
  };
  await clean();
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, TILE, (f) => f.open('term'));
  return { ctx, page, get, sessions, clean };
}

const sheetSel = `bx-frame[src="${TILE}"] bx-home-choice`;
const waitSheet = (page, label) => waitFor(page, (t, tile) => !!t.frameFor(tile)?.testApi().homeChoice, TILE, { timeout: 30000, label });
const waitHome = (page, mode, label) => waitFor(page, (t, x) => t.frameFor(x.tile)?.testApi().ide.status.home?.mode === x.mode, { tile: TILE, mode }, { timeout: 60000, label });

// forgetHomes: drop every fresh home of the caller's — and the tile's, made or only answered for: with it the answer "fresh"
async function forgetHomes(ctx, get) {
  const v = await get();
  for (const h of v.homes || []) await ctx.request.delete(`${API}/homes/${h.id}`);
  const hh = (await get(`/home?tile=${encodeURIComponent(TILE)}`)).home;
  if (hh && hh.fresh) await ctx.request.delete(`${API}/homes/${hh.fresh.id}`);
}

async function homeChoice(browser) {
  const { check, done, skip } = checker('home-choice');
  const isolated = !!process.env.HARNESS_ISOLATE;
  const S = await open(browser, { viewport: { width: 1400, height: 1100 } });
  const { ctx, page, get, sessions } = S;
  const here = async () => (await get(`/home?tile=${encodeURIComponent(TILE)}`)).home;
  if (!isolated) {
    await fr(page, TILE, (f) => { if (!f.tabs.length) f.newTerm(); });
    await waitHome(page, 'own', 'without sandboxes a terminal starts at once');
    check(!(await fr(page, TILE, (f) => f.homeChoice)) && (await here()).mode === 'own', 'without sandboxes nothing is asked');
    skip('the question needs sandboxes: run with HARNESS_ISOLATE=1');
    await S.clean();
    await closeCtx(ctx, page);
    return done();
  }
  await forgetHomes(ctx, get);
  // (a) the question, before the first terminal
  const before = await here();
  check(before.mode === 'fresh' && before.ask === true && !!before.trust, `no answer yet (${JSON.stringify(before)})`);
  await fr(page, TILE, (f) => { f.newTerm(); });
  await waitSheet(page, 'a new terminal asks first');
  const q = await fr(page, TILE, (f) => f.homeChoice);
  const facts = Object.fromEntries(q.facts.map((f) => [f.key, f.chips]));
  check(q.title === 'Which home on this tile?' && facts.tile && facts.tile.includes(TILE) && facts.owner && /org sales/.test(facts.owner[0])
    && facts.editors && facts.editors.some((c) => /^dev1/.test(c)) && facts.editors.some((c) => /^sales1/.test(c)),
  `the sheet's facts, each its own row: ${JSON.stringify(q.facts)}`);
  check(q.fresh.label === 'Use a fresh home here' && q.fresh.line === 'Nothing from your home is visible to this tile. What you set up here stays here.'
    && q.trust.label === 'Trust this tile' && /can read and change your home/.test(q.trust.risk), `the two choices: ${JSON.stringify({ fresh: q.fresh, trust: q.trust })}`);
  const text = await page.locator(sheetSel).evaluate((el) => el.shadowRoot.textContent);
  check(!/·/.test(text), 'no "·" anywhere in the sheet');
  const chips = await page.locator(`${sheetSel} .chip`).count();
  check(chips >= 4, `each fact's values are chips (${chips})`);
  check((await fr(page, TILE, (f) => f.tabs.length)) === 0 && (await sessions()).length === 0, 'nothing started while it asks');
  await shotEl(page, `${sheetSel} .box`, 'home-choice-sheet');

  // (b) Cancel: nothing starts
  await page.locator(`${sheetSel} button[data-choice="cancel"]`).click();
  await waitFor(page, (t, tile) => !t.frameFor(tile)?.testApi().homeChoice, TILE, { timeout: 10000, label: 'cancel closes the sheet' });
  await page.waitForTimeout(500);
  check((await fr(page, TILE, (f) => f.tabs.length)) === 0 && (await sessions()).length === 0 && (await here()).ask === true, 'Cancel starts nothing and answers nothing');

  // (c) a fresh home here
  await fr(page, TILE, (f) => { f.newTerm(); });
  await waitSheet(page, 'asked again');
  await page.locator(`${sheetSel} button[data-choice="fresh"]`).click();
  await waitHome(page, 'fresh', 'the terminal starts on a fresh home');
  const h1 = await here();
  check(h1.mode === 'fresh' && h1.choice === 'fresh' && !h1.ask, `the answer is remembered (${JSON.stringify(h1)})`);
  const r1 = (await sessions()).filter((s) => s.home);
  check(r1.length === 1 && r1[0].home.mode === 'fresh' && r1[0].home.choice === 'fresh' && !r1[0].home.ask, `the session started answered (${JSON.stringify(r1.map((s) => s.home))})`);

  // (d) the second terminal: no question
  await fr(page, TILE, (f) => { f.newTerm(); });
  await waitFor(page, (t, tile) => (t.frameFor(tile)?.testApi().tabs || []).filter((x) => x.id).length >= 2, TILE, { timeout: 60000, label: 'the second terminal starts' });
  check(!(await fr(page, TILE, (f) => f.homeChoice)), 'the second terminal is not asked');
  const rows = (await sessions()).filter((s) => s.home);
  check(rows.length === 2 && rows.every((s) => s.home.mode === 'fresh'), `both on the fresh home (${rows.map((s) => s.home.mode)})`);

  // (e) the chip's change menu — a click on the chip itself (a plain button: nothing it opens is decided by the click)
  await page.locator(`bx-frame[src="${TILE}"] .status button.home`).evaluate((b) => b.click());
  await waitFor(page, (t, tile) => !!t.frameFor(tile)?.testApi().dialog, TILE, { timeout: 15000, label: 'the chip opens its change menu' });
  const dlg = await fr(page, TILE, (f) => f.dialog);
  check(dlg.buttons.some((b) => b.label === 'Trust this tile' && b.armed) && dlg.buttons.some((b) => b.label === "Forget this tile's home"), `the change menu: ${JSON.stringify(dlg.buttons)}`);
  await fr(page, TILE, (f) => f.answerDialog(null));

  // (f) after a forget the question is back; "Trust this tile" is armed
  for (const s of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
  await waitFor(page, (t, tile) => (t.frameFor(tile)?.testApi().tabs || []).every((x) => x.ended || !x.id), TILE, { timeout: 30000, label: 'the terminals end' }).catch(() => {});
  await forgetHomes(ctx, get);
  check((await here()).ask === true, 'forgotten: no answer any more');
  await fr(page, TILE, (f) => { f.newTerm(); }); // (the last tab's end closed the window: the question opens it)
  await waitSheet(page, 'asked after the forget');
  const TRUST = `${sheetSel} button[data-choice="trust"]`;
  const early = await page.locator(TRUST).getAttribute('aria-disabled');
  await page.locator(TRUST).click({ force: true });
  check(early === 'true' && !!(await fr(page, TILE, (f) => f.homeChoice)) && !(await here()).trusted, `"Trust this tile" is not armed as it appears (${early})`);
  await page.locator(`${TRUST}[aria-disabled="false"]`).waitFor({ timeout: 10000 });
  await page.locator(TRUST).evaluate((b) => b.click()); // a script's click
  await page.locator(TRUST).focus();
  await page.keyboard.press('Enter');
  await page.waitForTimeout(300);
  check(!!(await fr(page, TILE, (f) => f.homeChoice)) && !(await here()).trusted, 'a script\'s click and Enter trust nothing: the sheet still asks');
  await page.locator(TRUST).click(); // the person's
  await waitHome(page, 'trusted', 'trusted: the terminal has the real home');
  const h2 = await here();
  check(h2.mode === 'own' && h2.trusted && h2.choice === 'trust', `trusted from the sheet (${JSON.stringify(h2)})`);
  await S.clean();
  await closeCtx(ctx, page);

  // the views, dark and light, desktop and phone width
  for (const theme of ['dark', 'light']) {
    for (const width of [1400, 430]) {
      const V = await open(browser, { viewport: { width, height: width > 500 ? 1000 : 900 }, colorScheme: theme });
      await forgetHomes(V.ctx, V.get);
      // a desktop window of its own size and place (its box is kept per tile: the phone width's would carry over)
      if (width > 500) await fr(V.page, TILE, (f) => f.setPop({ x: 260, y: 120, w: 820, h: 560 }));
      await fr(V.page, TILE, (f) => { f.newTerm(); });
      await waitSheet(V.page, `the sheet, ${theme} ${width}`);
      await V.page.waitForTimeout(700); // armed: the trust button as the person sees it
      await V.page.screenshot({ path: `${OUT}/home-choice-sheet-${theme}-${width}.png` });
      log('wrote', `home-choice-sheet-${theme}-${width}.png`);
      await V.page.locator(`${sheetSel} button[data-choice="fresh"]`).click();
      await waitHome(V.page, 'fresh', `the chip, ${theme} ${width}`);
      await V.page.waitForTimeout(300);
      await shotEl(V.page, `bx-frame[src="${TILE}"] .status`, `home-choice-chip-${theme}-${width}`);
      await fr(V.page, TILE, (f) => { f.aboutHome(); }); // (the chip's click: (e) clicks the real one)
      await waitFor(V.page, (t, tile) => !!t.frameFor(tile)?.testApi().dialog, TILE, { timeout: 15000, label: 'the change menu' });
      await V.page.waitForTimeout(700);
      await V.page.screenshot({ path: `${OUT}/home-choice-menu-${theme}-${width}.png` });
      log('wrote', `home-choice-menu-${theme}-${width}.png`);
      await fr(V.page, TILE, (f) => f.answerDialog(null));
      await V.clean();
      await forgetHomes(V.ctx, V.get);
      await closeCtx(V.ctx, V.page);
    }
  }
  done();
}

module.exports = { homeChoice };

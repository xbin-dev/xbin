// hack/ui-harness/passes/termhome.js — which home a terminal mounts (D255),
// on the window's status bar, and the chip's change menu. A person's home
// is theirs on their own tiles; on a tile whose source isn't only theirs —
// here apps/leads: the Sales org's, which dev1 and sales1 can change — and
// that they have not trusted, a session has a fresh home of its own for
// that tile: nothing of their real home is visible there. (The question
// asked before the first session there is the homeChoice pass's.)
//
// Under HARNESS_ISOLATE=1 (real sandboxes) this checks: (a) answered "a
// fresh home here", a terminal's status bar says "home: fresh here", and
// its row says fresh; (b) the chip opens xbin's dialog, laid out as the
// question is — the tile's facts as labelled rows of chips, then one line
// per fact (what this session sees; that the admin who runs this pass is
// confined like a member until they trust the tile), the warning only on
// the trust action, no "·" — with "Trust this tile" and "Forget this
// tile's home"; the button that trusts is ARMED: not a script's click, not
// Enter, not as it appears — the person's own click a moment later; (c) trusting gives a NEW terminal
// the real home ("home: yours", a button: there is a way back), the open
// one stays on its fresh home; (d) "Use a fresh home here" on the trusted
// one says what it ends, and ends the terminal that had the real home —
// the next one starts on the fresh home without asking; (e) forget
// removes the fresh home and ends the terminals on it. Without sandboxes
// it checks that the bar says "home: yours" and that nothing is protected.
const { URL, login, closeCtx, fr, waitFor, openShell, usePersonalScreen, openTile, shotEl, checker } = require('../lib');

const TILE = 'apps/leads';
const VIEW = { viewport: { width: 1400, height: 1300 } };
const API = `${URL}/api/xbin/agent/signins`;

async function termHome(browser) {
  const { check, done } = checker('term-home');
  const { ctx, page } = await login(browser, 'admin', 'admin', VIEW);
  const get = async (path = '') => (await ctx.request.get(API + path)).json();
  const here = async () => (await get(`/home?tile=${encodeURIComponent(TILE)}`)).home;
  const sessions = async () => (await ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=${encodeURIComponent(TILE)}`)).json();
  const clean = async () => {
    await ctx.request.put(`${API}/policy`, { data: { enabled: true, trust: true } });
    for (const s of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
    const v = await get();
    for (const t of v.trusted || []) await ctx.request.delete(`${API}/trust/${t.id}`);
    for (const h of v.homes || []) await ctx.request.delete(`${API}/homes/${h.id}`);
  };
  await clean();
  const isolated = !!process.env.HARNESS_ISOLATE;
  const rule = await here();
  check(!!rule && rule.mode === (isolated ? 'fresh' : 'own') && (isolated ? !!rule.trust && rule.trust.ownerKind === 'org' && /isn't only yours — it belongs to the org/.test(rule.why) : rule.unsandboxed === true),
    `xbind's word on a session's home on ${TILE} (${JSON.stringify(rule)})`);

  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, TILE, (f) => f.open('term'));
  await fr(page, TILE, (f) => f.setPop({ x: 260, y: 120, w: 820, h: 600 })); // a desktop window (its box is kept per tile: a phone width's would carry over)
  const homeOf = () => fr(page, TILE, (f) => f.ide.status.home);
  const waitHome = (mode, label) => waitFor(page, (t, x) => t.frameFor(x.tile)?.testApi().ide.status.home?.mode === x.mode, { tile: TILE, mode }, { timeout: 60000, label });
  const live = async () => (await sessions()).filter((s) => s.home);

  if (!isolated) {
    await fr(page, TILE, (f) => { if (!f.tabs.length) f.newTerm(); });
    await waitHome('own', 'the status bar says which home the terminal has');
    const h = await homeOf();
    check(h.text === 'home: yours' && /without sandboxes/.test(h.title) && /nothing protects/.test(h.title) && /agent-signins\.md#your-home/.test(h.link),
      `without sandboxes the bar says "home: yours", links the explanation and claims no protection (${JSON.stringify(h)})`);
    check(!(await fr(page, TILE, (f) => f.homeChoice)), 'without sandboxes nothing is asked');
    await clean();
    await closeCtx(ctx, page);
    return done();
  }

  // ---- (a) answered "a fresh home here": the bar, the row ----
  await ctx.request.put(`${API}/home`, { data: { tile: TILE, choice: 'fresh' } });
  await fr(page, TILE, (f) => { if (!f.tabs.length) f.newTerm(); });
  await waitHome('fresh', 'the terminal on an org tile has a fresh home');
  let h = await homeOf();
  check(h.text === 'home: fresh here' && /Nothing from your home is visible to this tile/.test(h.title), `the status bar: ${JSON.stringify(h)}`);
  check(!(await fr(page, TILE, (f) => f.homeChoice)), 'answered: nothing is asked');
  const freshTab = await fr(page, TILE, (f) => f.activeTab);
  const row = (await live())[0];
  check(!!row && row.home.mode === 'fresh' && row.home.choice === 'fresh' && !row.home.ask && !!row.home.trust && /agent-signins\.md/.test(row.home.docs), `the session's row carries its home (${JSON.stringify(row && row.home)})`);
  await shotEl(page, `bx-frame[src="${TILE}"] .status`, 'term-home-fresh-bar');

  // ---- (b) the chip's dialog: the question's layout, its about view ----
  const SHEET = `bx-frame[src="${TILE}"] bx-home-choice`;
  const about = (label) => waitFor(page, (t, tile) => !!t.frameFor(tile)?.testApi().homeAbout, TILE, { timeout: 15000, label });
  await fr(page, TILE, (f) => { f.aboutHome(); });
  await about('the home chip opens its dialog');
  let dlg = await fr(page, TILE, (f) => f.homeAbout);
  const facts = Object.fromEntries(dlg.facts.map((x) => [x.key, x.chips]));
  check(dlg.title === 'Your home on this tile: fresh' && facts.tile && facts.tile.includes(TILE) && facts.owner && /org sales/.test(facts.owner[0]) && (facts.editors || []).some((c) => /^dev1/.test(c)),
    `the dialog: the tile's facts, a labelled row each (${JSON.stringify(dlg.facts)})`);
  check(dlg.lines[0] === 'This session sees a fresh home for this tile: nothing from your home. What you set up here stays here.' && dlg.lines.length <= 3,
    `then one short line per fact (${JSON.stringify(dlg.lines)})`);
  check(row.home.confined === true && dlg.lines.some((l) => /^You're an admin: until you trust this tile, sessions here are confined like a member's/.test(l)), `an admin's session on a fresh home is a member's, and says so (${row.home.confined})`);
  check(!!dlg.trust && dlg.trust.label === 'Trust this tile' && /can read and change your home/.test(dlg.trust.risk) && !dlg.lines.some((l) => /read and change your home/.test(l)) && dlg.forget === "Forget this tile's home" && !dlg.toFresh,
    `the warning is on the trust action alone; Forget is there (${JSON.stringify({ trust: dlg.trust, forget: dlg.forget })})`);
  const sheetText = await page.locator(SHEET).evaluate((el) => el.shadowRoot.textContent);
  check(!/·/.test(sheetText) && !/copy.*over|merge|bring/i.test(sheetText) && (await page.locator(`${SHEET} .chip`).count()) >= 4 && (await page.locator(`${SHEET} .choice.trust [data-choice="trust"]`).count()) === 1,
    'no "·", nothing offered to bring files over, its values chips, the trust action in its warned box');
  check(dlg.basis === row.home.trust.basis, `"Trust this tile" is armed for the question as shown (${dlg.basis})`);
  await shotEl(page, `${SHEET} .box`, 'term-home-dialog');

  // ---- (c) trust: only the person's own click on the armed button ----
  const TRUST = `${SHEET} button[data-choice="trust"]`;
  await fr(page, TILE, (f) => f.answerHomeAbout(null));
  await fr(page, TILE, (f) => { f.aboutHome(); });
  await page.locator(TRUST).waitFor({ timeout: 15000 });
  const early = await page.locator(TRUST).getAttribute('aria-disabled');
  await page.locator(TRUST).click({ force: true }); // a real click, before it is armed
  check(early === 'true' && !!(await fr(page, TILE, (f) => f.homeAbout)) && !(await here()).trusted, `the trust button is not armed as it appears (aria-disabled ${early}): an early click trusts nothing`);
  await page.locator(`${TRUST}[aria-disabled="false"]`).waitFor({ timeout: 10000 });
  await page.locator(TRUST).evaluate((b) => b.click()); // a script's click
  await page.locator(TRUST).focus();
  await page.keyboard.press('Enter');
  await page.waitForTimeout(300);
  dlg = await fr(page, TILE, (f) => f.homeAbout);
  check(!!dlg && /fresh/.test(dlg.title || '') && !(await here()).trusted, 'a script\'s click and Enter on the armed button trust nothing: the dialog is still asking');
  await page.locator(TRUST).click(); // the person's
  await waitFor(page, (t, tile) => { const d = t.frameFor(tile)?.testApi().dialog; return !!d && /New sessions on this tile have your real home/.test(d.message || ''); }, TILE, { timeout: 15000, label: 'trusted: xbin says what happens now' });
  await fr(page, TILE, (f) => f.answerDialog('ok'));
  let v = await here();
  check(v.mode === 'own' && v.trusted && v.choice === 'trust', `trusted: a new session would have the real home (${JSON.stringify(v)})`);
  check((await homeOf()).mode === 'fresh', 'the terminal that started on the fresh home stays on it');
  await fr(page, TILE, (f) => f.newTerm());
  await waitHome('trusted', 'a new terminal on the trusted tile has the real home');
  h = await homeOf();
  check(h.text === 'home: yours' && /You trust this tile/.test(h.title), `the new terminal's bar: ${JSON.stringify(h)}`);
  await shotEl(page, `bx-frame[src="${TILE}"] .status`, 'term-home-trusted-bar');
  let rows = await live();
  check(rows.length === 2 && rows.filter((s) => s.home.mode === 'own' && s.home.trusted).length === 1 && rows.filter((s) => s.home.mode === 'fresh').length === 1, `two terminals: one fresh, one with the real home (${rows.map((s) => s.home.mode)})`);

  // ---- (d) back to a fresh home from the trusted chip: says what it ends, ends it ----
  await fr(page, TILE, (f) => { f.aboutHome(); });
  await about('the trusted chip opens its dialog');
  dlg = await fr(page, TILE, (f) => f.homeAbout);
  check(dlg.title === 'Your home on this tile: yours' && dlg.toFresh && dlg.toFresh.label === 'Use a fresh home here' && !dlg.trust && /^This session sees your real home/.test(dlg.lines[0] || ''),
    `the trusted chip's dialog: ${JSON.stringify({ lines: dlg.lines, toFresh: dlg.toFresh, trust: dlg.trust })}`);
  await shotEl(page, `${SHEET} .box`, 'term-home-trusted-dialog');
  await fr(page, TILE, (f) => f.answerHomeAbout('fresh'));
  await waitFor(page, (t, tile) => { const d = t.frameFor(tile)?.testApi().dialog; return !!d && /Use a fresh home here\?/.test(d.title || ''); }, TILE, { timeout: 15000, label: 'it asks first' });
  let cd = await fr(page, TILE, (f) => f.dialog);
  check(/Your session here with your real home is ended — this one too/.test(cd.message || ''), `it says what it ends: ${cd.message}`);
  await fr(page, TILE, (f) => f.answerDialog('ok'));
  for (let i = 0; i < 100; i++) { rows = await live(); if (rows.length === 1) break; await page.waitForTimeout(100); }
  v = await here();
  check(rows.length === 1 && rows[0].home.mode === 'fresh' && v.mode === 'fresh' && v.choice === 'fresh' && !v.ask, `back to a fresh home: the real-home terminal ended (${rows.map((s) => s.home.mode)}; ${JSON.stringify(v)})`);
  await fr(page, TILE, (f) => f.newTerm());
  await waitFor(page, (t, tile) => (t.frameFor(tile)?.testApi().tabs || []).filter((x) => x.id && !x.ended).length >= 2, TILE, { timeout: 60000, label: 'the next terminal starts without asking' });
  check(!(await fr(page, TILE, (f) => f.homeChoice)), 'answered fresh: the next start asks nothing');

  // ---- (e) forget ----
  await fr(page, TILE, (f, t, i) => f.setActiveTab(i), freshTab);
  await fr(page, TILE, (f) => { f.aboutHome(); });
  await about('the dialog again');
  await fr(page, TILE, (f) => f.answerHomeAbout('forget'));
  await waitFor(page, (t, tile) => { const d = t.frameFor(tile)?.testApi().dialog; return !!d && /Forget this tile's home\?/.test(d.title || ''); }, TILE, { timeout: 15000, label: 'forget asks first' });
  cd = await fr(page, TILE, (f) => f.dialog);
  check(/Your real home is not touched/.test(cd.message), `forget says what it does (${cd.message})`);
  await fr(page, TILE, (f) => f.answerDialog('ok'));
  let gone = null;
  for (let i = 0; i < 100 && !gone; i++) { const x = await get(); if (!(x.homes || []).length) gone = x; else await page.waitForTimeout(200); }
  check(!!gone && (await live()).length === 0, 'forgotten: the fresh home is gone and the terminals on it were ended');

  await clean();
  await closeCtx(ctx, page);
  done();
}

module.exports = { termHome };

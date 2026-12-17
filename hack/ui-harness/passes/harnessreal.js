// hack/ui-harness/passes/harnessreal.js — covers D339/D340 end to end: the
// settings window's Workspace → Coding agents on a real store, nothing
// intercepted — an `xbind --isolate` built with -tags harnessfixture (the
// isoharness profile), whose store knows the fixture harness "fake": an
// install copies its release from $HARNESS_DIR/harness-fixture (written
// here) and checks it in a sandbox with no network; the other four coding
// agents' registries are a closed port on this machine (run.sh), so their
// check fails as a registry that can't be reached does:
//   1. opening the section checks (never checked before): Checking for
//      updates, then the fake's latest 1.2.3 and Update; the four others
//      "couldn't check", the reason under each;
//   2. Update: the working mark — Installing 1.2.3, then Checking 1.2.3
//      (its program takes 3 s to answer --version: the check is seen) —
//      then In use 1.2.3, "Updated today", Up to date;
//   3. You → Coding agents shows the version a session runs: 1.2.3;
//   4. the details: built in (its version unknown: the base doesn't say),
//      the release in use; Use built-in — In use back to Built in, the
//      release kept as the previous one, Use previous offered;
//   5. a version whose check fails (1.2.4, whose program still says
//      1.2.3): Check now finds it, Update, Failed with the reason under the
//      row and Try again; the state put back (built in).
// Screenshots: harness-real-*.png; CODING_AGENTS_SHOTS=<dir> copies them there.
const fs = require('fs');
const path = require('path');
const { URL, OUT, THEME, login, closeCtx, openShell, usePersonalScreen, settle, sleep, sh, shot, checker, log } = require('../lib');

const SEC = 'workspace-coding-agents';
const WIN = 'bx-shell bx-settings';
const EL = `${WIN} bx-harness-admin`;
const ROW = (id) => `${EL} tbody[data-harness="${id}"]`;
const FIX = path.join(process.env.HARNESS_DIR || '/nonexistent', 'harness-fixture');
const FAKEACP = path.join(process.env.REPO || path.join(__dirname, '..', '..', '..'), 'bin/harness/harnessfixture/fakeacp');

async function until(fn, label, timeout = 10000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}

// the fixture's release at version v: bin/fakeacp says "fakeacp <says>" to --version (after 3 s, so the
// release's check is on screen for a while) and is otherwise the scripted agent (a static build)
function fixture(v, says) {
  for (const d of ['release/bin', 'release/libexec']) fs.mkdirSync(path.join(FIX, d), { recursive: true });
  fs.writeFileSync(path.join(FIX, 'version'), `${v}\n`);
  fs.writeFileSync(path.join(FIX, 'release/bin/fakeacp'), `#!/bin/sh\nif [ "$1" = --version ]; then sleep 3; echo "fakeacp ${says}"; exit 0; fi\nd=$(dirname "$0")\nexec "$d/../libexec/fakeacp" "$@"\n`, { mode: 0o755 });
  fs.copyFileSync(FAKEACP, path.join(FIX, 'release/libexec/fakeacp'));
  fs.chmodSync(path.join(FIX, 'release/libexec/fakeacp'), 0o755);
}

const api = (page, sec, fn, arg) => page.evaluate(([s, src, a]) => {
  const w = document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings');
  const el = w && w.testApi().element(s);
  return new Function('t', 'arg', `return (${src})(t, arg)`)(el && el.testApi(), a);
}, [sec, fn.toString(), arg ?? null]);
const row = (page, id) => api(page, SEC, (t, i) => (t && t.rows().find((r) => r.id === i)) || null, id);
const note = (page, id) => page.locator(`${ROW(id)} tr.note`).allInnerTexts().then((ts) => ts.join(' | ').replace(/\s+/g, ' ').trim());

async function harnessReal(browser) {
  const { check, skip, done } = checker('harness-real');
  if (!process.env.XBIN_HARNESS_FIXTURE) { skip('needs the harnessfixture xbind (the isoharness profile: HARNESS_ISOLATE=1 HARNESS_GO_TAGS=harnessfixture)'); return done(); }
  if (!fs.existsSync(FAKEACP)) { skip(`no ${FAKEACP} (all.js builds it with the harnessfixture xbind)`); return done(); }
  fixture('1.2.3', '1.2.3');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const { ctx, page } = A;
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const shots = [];
  const snap = async (name) => { await shot(page, name, { fullPage: false }); shots.push(name); };
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await page.locator(ROW('fake')).waitFor({ timeout: 20000 });

    // ---- 1. opening it checks ----
    const v0 = await api(page, SEC, (t) => t.view);
    check(v0 && v0.available && v0.harnesses.some((h) => h.id === 'fake'), `the real store: available, the fixture harness listed (${v0 && v0.reason})`);
    const ready = await until(async () => { const r = await row(page, 'fake'); return r && r.state.kind === 'update' && r.latest.ver === '1.2.3' ? r : null; }, 'the first check', 60000).catch(() => null);
    check(!!ready, `opening the section checked: the fake's latest 1.2.3, Update (${JSON.stringify(await row(page, 'fake'))})`);
    const claude = await row(page, 'claude');
    const cn = await note(page, 'claude');
    check(claude && claude.state.kind === 'idle' && claude.state.text === 'Couldn\'t check' && /^The last check couldn't read the latest version\. .*(connection refused|connect)/.test(cn),
      `a registry that can't be reached: "Couldn't check", the reason under the row (${claude && claude.state.text}; ${cn.slice(0, 200)})`);
    await snap(`harness-real-checked-${THEME}-1440`);

    // ---- 2. Update ----
    await page.evaluate(() => {
      const el = () => document.querySelector('bx-shell').shadowRoot.querySelector('bx-settings').shadowRoot.querySelector('bx-harness-admin');
      window.__harnessSeen = [];
      window.__harnessRec = setInterval(() => {
        const t = el()?.shadowRoot.querySelector('tbody[data-harness="fake"] tr.h .st')?.textContent.replace(/\s+/g, ' ').trim() || '';
        const s = window.__harnessSeen;
        if (s[s.length - 1] !== t) s.push(t);
      }, 25);
    });
    const t0 = Date.now();
    await page.locator(`${ROW('fake')} button[data-update]`).click();
    const after = await until(async () => { const r = await row(page, 'fake'); return r && r.state.kind === 'ok' && r.inUse.managed ? r : null; }, 'the install', 240000).catch(() => null);
    // (the row's state is read from the element; the words on screen follow at its next render: wait for them before
    // the recorder stops, so "Up to date" is in what was seen — or a failure's words are)
    await until(() => page.evaluate(() => window.__harnessSeen.some((s) => /Up to date|Failed/.test(s))), 'the row drawn in its final words', 10000).catch(() => null);
    const seen = await page.evaluate(() => { clearInterval(window.__harnessRec); return window.__harnessSeen; });
    log(`harnessReal: the install took ${((Date.now() - t0) / 1000).toFixed(1)} s; seen ${JSON.stringify(seen)}`);
    check(seen.includes('Checking 1.2.3') && seen.indexOf('Checking 1.2.3') < seen.indexOf('Up to date') && seen.every((s) => !/Failed/.test(s)),
      `Update: the working mark through the release's check ("Checking 1.2.3"), then Up to date (${JSON.stringify(seen)})`);
    log(`harnessReal: the install's own phase ("Installing 1.2.3") ${seen.includes('Installing 1.2.3') ? 'was' : 'was not'} on screen`);
    check(!!after && after.inUse.ver === '1.2.3' && after.inUse.chip === 'Updated today' && after.latest.ver === '1.2.3',
      `then: In use 1.2.3, "Updated today", Up to date (${JSON.stringify(after && after.inUse)})`);
    await snap(`harness-real-updated-${THEME}-1440`);

    // ---- 3. a person's own section shows the version a session runs ----
    await sh(page, (t) => t.openSettings('coding-agents'));
    await page.locator(`${WIN} bx-harness-prefs tbody[data-harness="fake"]`).waitFor({ timeout: 15000 });
    const pv = await until(async () => { const r = await api(page, 'coding-agents', (t) => t && t.rows().find((x) => x.id === 'fake')); return r && r.version ? r : null; }, 'the version').catch(() => null);
    check(pv && pv.version === '1.2.3' && (await page.locator(`${WIN} bx-harness-prefs table.ht thead th`).allInnerTexts()).includes('Version'),
      `You → Coding agents: a Version column, the fake at 1.2.3 (${pv && pv.version})`);
    await snap(`harness-real-prefs-${THEME}-1440`);
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await page.locator(ROW('fake')).waitFor();

    // ---- 4. the details; Use built-in ----
    await api(page, SEC, (t) => t.open('fake'));
    await settle(page);
    const det = await page.locator(`${ROW('fake')} tr.more tbody tr`).evaluateAll((trs) => trs.map((tr) => [tr.dataset.source, tr.classList.contains('cur'), tr.querySelector('button[data-use]')?.textContent || '', [...tr.querySelectorAll('td')].map((td) => td.textContent.trim())[0]]));
    check(det.length === 3 && det[0][0] === 'builtin' && det[0][2] === 'Use built-in' && det[0][3] === 'unknown' && /^r\d+$/.test(det[1][0]) && det[1][1] && det[1][3] === '1.2.3' && det[2][0] === 'latest',
      `the details: built in (unknown: the base doesn't say), the release in use at 1.2.3, the latest (${JSON.stringify(det)})`);
    await snap(`harness-real-details-${THEME}-1440`);
    const rel = det[1] && det[1][0];
    await page.locator(`${ROW('fake')} button[data-use="builtin"]`).click();
    const back = await until(async () => { const r = await row(page, 'fake'); return r && !r.inUse.managed ? r : null; }, 'built in').catch(() => null);
    await settle(page);
    const prev = await page.locator(`${ROW('fake')} tr.more tbody tr[data-source="${rel}"] button[data-use]`).innerText().catch(() => '');
    check(!!back && back.inUse.chip === 'Built in' && prev === 'Use previous' && /new sessions run the built-in version/.test(await note(page, 'fake')),
      `Use built-in: In use back to Built in, the release kept, Use previous offered (${back && back.inUse.chip}; ${prev})`);
    await snap(`harness-real-builtin-${THEME}-1440`);

    // ---- 5. a version whose check fails ----
    fixture('1.2.4', '1.2.3');
    await page.locator(`${EL} button[data-check]`).click();
    await until(async () => { const r = await row(page, 'fake'); return r && r.latest.ver === '1.2.4' && r.state.kind === 'update' ? r : null; }, 'Check now finds 1.2.4', 60000).catch(() => {});
    await page.locator(`${ROW('fake')} button[data-update]`).click();
    const failed = await until(async () => { const r = await row(page, 'fake'); return r && r.state.kind === 'failed' ? r : null; }, 'the failure', 240000).catch(() => null);
    await settle(page);
    const why = await note(page, 'fake');
    check(!!failed && failed.inUse.chip === 'Built in' && /^The update failed, so new sessions keep the built-in version\. .*1\.2\.4.*--version/.test(why)
      && (await page.locator(`${ROW('fake')} button[data-retry]`).innerText()) === 'Try again',
    `a release whose check fails: Failed and Try again, the reason under the row, built in kept (${why.slice(0, 240)})`);
    await snap(`harness-real-failed-${THEME}-1440`);
    check(!errs.length, `no page errors (${errs.join(' | ')})`);
  } finally {
    await ctx.request.post(`${URL}/api/xbin/agent/harnesses/fake/use`, { data: { release: 'builtin' } }).catch(() => {});
    await closeCtx(ctx, page);
  }
  if (process.env.CODING_AGENTS_SHOTS) {
    fs.mkdirSync(process.env.CODING_AGENTS_SHOTS, { recursive: true });
    for (const n of shots) fs.copyFileSync(path.join(OUT, `${n}.png`), path.join(process.env.CODING_AGENTS_SHOTS, `${n}.png`));
  }
  done();
}

module.exports = { harnessReal };

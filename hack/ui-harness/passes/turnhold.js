// hack/ui-harness/passes/turnhold.js — held while an agent works (D344):
// while the scripted coding agent works on apps/crawler and saves, the tile
// window's status bar shows "Reload held" with the count of changed files
// and Reload now; Reload now builds and reloads the tile (the chip goes,
// the agent still works), and one that fails stays on the tile's card until
// one goes well; the turn's end lets the tile go (no chip). Then
// the setting's row in the settings window's Workspace → Coding agents:
// on by default, its switch writes agentTurnHold, and back.
const { URL, login, closeCtx, settle, sh, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shotEl, checker, showPickers, sleep } = require('../lib');

const TILE = 'apps/crawler';
const VIEW = { viewport: { width: 1400, height: 1300 } };
const POP = `bx-frame[src="${TILE}"] .pop`;
const CHIP = `bx-frame[src="${TILE}"] .status .hold`;
const NOW = `bx-frame[src="${TILE}"] .status button.hold-now`;

async function turnHold(browser) {
  const { check, skip, done } = checker('turn-hold');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const page = A.page;
  const hold = () => fr(page, TILE, (f) => ({ ...f.hold.state, shown: f.hold.shown, busy: f.hold.busy, error: f.hold.error, last: f.hold.last }));
  try {
    for (const s of await (await A.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=apps%2Fcrawler`)).json()) {
      await A.ctx.request.delete(`${URL}/ws/term?session=${encodeURIComponent(s.id)}`);
    }
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await fr(page, TILE, (f) => f.open('term'));
    await showPickers(page, TILE);
    await waitFor(page, (t) => t.frameFor('apps/crawler')?.testApi().hold.state.can, null, { timeout: 15000, polling: 100, label: 'the window read the tile\'s hold' });
    const before = await hold();
    check(!before.held && !before.shown, `before any agent works: not held, no chip (${JSON.stringify(before)})`);

    // ---- the agent works and saves twice: the chip, the count, Reload now ----
    await fr(page, TILE, (f) => f.newAgent());
    await waitSel(page, `bx-frame[src="${TILE}"] bx-agent`, { timeout: 15000 });
    await waitFor(page, (t) => (t.frameFor('apps/crawler')?.testApi().agent()?.provider) !== undefined, null, { timeout: 10000, label: 'providers loaded' });
    await fr(page, TILE, (f) => f.agent().setProvider('fake'));
    await fr(page, TILE, (f) => f.agent().send('fakeacp-steps: printf a > held-a.txt; sleep 0.7 ||| printf b > held-b.txt; sleep 40'));
    await waitFor(page, (t) => (t.frameFor('apps/crawler')?.testApi().agent()?.pending || []).length === 1, null, { timeout: 15000, polling: 100, label: 'the first step asks' });
    const pid = (await fr(page, TILE, (f) => f.agent().pending))[0].pid;
    await fr(page, TILE, (f, t, p) => f.agent().permit(p, 'allow_always'), pid);
    await waitFor(page, (t) => { const h = t.frameFor('apps/crawler')?.testApi().hold; return h && h.shown && h.state.changed === 2; }, null, { timeout: 20000, polling: 100, label: 'the chip with two files' });
    const held = await hold();
    check(held.held && held.changed === 2 && held.sessions === 1, `held with two files while the agent works (${JSON.stringify(held)})`);
    await settle(page);
    const chipText = (await page.locator(CHIP).innerText()).replace(/\s+/g, ' ').trim();
    check(/Reload held/.test(chipText) && /2 files/.test(chipText) && !chipText.includes('·'), `the chip reads "Reload held" and "2 files", no middle dot (${chipText})`);
    check((await page.locator(NOW).innerText()).trim() === 'Reload now', 'Reload now beside it');
    const status = await fr(page, TILE, (f) => f.agent().status);
    check(status === 'running', `the agent still works (${status})`);
    await shotEl(page, POP, 'turn-hold-chip');

    // ---- Reload now: one click builds and reloads; the chip goes, the agent still works ----
    await page.locator(NOW).click();
    await waitFor(page, (t) => { const h = t.frameFor('apps/crawler')?.testApi().hold; return h && !h.busy && h.last; }, null, { timeout: 60000, polling: 100, label: 'Reload now answered' });
    const after = await hold();
    check(after.last && after.last.ok === true && after.last.backend === true && after.last.gen > 0, `Reload now built and started a generation (${JSON.stringify(after.last)})`);
    await waitFor(page, (t) => !t.frameFor('apps/crawler')?.testApi().hold.shown, null, { timeout: 10000, polling: 100, label: 'the chip goes once nothing waits' });
    const cleared = await hold();
    check(cleared.held && cleared.changed === 0 && !cleared.shown, `still held, nothing waits, no chip (${JSON.stringify(cleared)})`);
    check((await fr(page, TILE, (f) => f.agent().status)) === 'running', 'the agent works on');
    await shotEl(page, POP, 'turn-hold-after-reload-now');

    // ---- a build now that fails says so on the card, and the page's reload doesn't take it away ----
    const FILE = `${URL}/api/xbin/code/file?component=${encodeURIComponent(TILE)}&file=${encodeURIComponent('backend/server.js')}`;
    const good = await (await A.ctx.request.get(FILE)).json();
    const save = async (content, base) => {
      const r = await A.ctx.request.put(FILE, { data: { content, base } }); if (!r.ok()) throw new Error(`saving the backend: ${r.status()} ${await r.text()}`);
      await waitFor(page, (t) => { const h = t.frameFor('apps/crawler')?.testApi().hold; return h && h.shown && h.state.changed === 1; }, null, { timeout: 20000, polling: 100, label: 'the save waits' });
      await page.locator(NOW).click();
      return (await r.json()).rev;
    };
    const overlay = page.locator(`bx-frame[src="${TILE}"] .overlay`).first();
    const bad = await save('this is no script\n', good.rev);
    await waitFor(page, (t) => { const h = t.frameFor('apps/crawler')?.testApi().hold; return h && !h.busy && h.last && !h.last.ok; }, null, { timeout: 60000, polling: 100, label: 'Reload now answered that it failed' });
    await waitFor(page, (t) => !t.frameFor('apps/crawler')?.testApi().hold.shown, null, { timeout: 10000, polling: 100, label: 'nothing waits' }); await settle(page);
    check(await overlay.count() === 1 && /build failed/.test(await overlay.innerText()), 'a Reload now that fails stays on the card, with the reason'); await shotEl(page, `bx-frame[src="${TILE}"]`, 'turn-hold-failed-now');
    await save(good.content, bad);
    await waitFor(page, (t) => { const h = t.frameFor('apps/crawler')?.testApi().hold; return h && !h.busy && h.last?.ok; }, null, { timeout: 60000, polling: 100, label: 'Reload now went well' }); await settle(page);
    check(await overlay.count() === 0, 'and goes with one that works');

    // ---- the turn ends: the tile is let go ----
    await fr(page, TILE, (f) => f.agent().cancel());
    await waitFor(page, (t) => { const h = t.frameFor('apps/crawler')?.testApi().hold; return h && !h.state.held; }, null, { timeout: 15000, polling: 100, label: 'the tile let go at the turn\'s end' });
    check(!(await hold()).shown, 'no chip once the turn ended');
    await settle(page);
    check((await page.locator(CHIP).count()) === 0, 'the chip is gone from the bar');
    await shotEl(page, POP, 'turn-hold-released');

    // ---- the setting: Workspace → Coding agents ----
    const SEC = 'workspace-coding-agents';
    const ROW = 'bx-shell bx-settings bx-harness-admin [data-setting="agent-turn-hold"]';
    await sh(page, (t, id) => t.openSettings(id), SEC);
    await page.locator(ROW).waitFor({ timeout: 15000 });
    const sw = page.locator(`${ROW} input[data-turn-hold]`);
    const label = page.locator(`${ROW} label.bxs-switch`); // the input itself takes no pointer (settings-css.js)
    check(await sw.isChecked(), 'the turn hold is on by default');
    await shotEl(page, ROW, 'turn-hold-setting');
    await label.click();
    let ws = null;
    for (let i = 0; i < 50 && (!ws || ws.agentTurnHold !== false); i++) { await sleep(100); ws = await (await A.ctx.request.get(`${URL}/api/xbin/workspace-settings`)).json(); }
    check(ws && ws.agentTurnHold === false, `its switch turned the setting off (${JSON.stringify(ws && ws.agentTurnHold)})`);
    for (let i = 0; i < 50 && await sw.isDisabled(); i++) await sleep(100);
    check(!(await sw.isChecked()), 'the switch shows it off');
    await label.click();
    for (let i = 0; i < 50 && (!ws || ws.agentTurnHold !== true); i++) { await sleep(100); ws = await (await A.ctx.request.get(`${URL}/api/xbin/workspace-settings`)).json(); }
    check(ws && ws.agentTurnHold === true, 'and back on');
  } finally {
    await closeCtx(A.ctx, A.page);
  }
  return done();
}

module.exports = { turnHold };

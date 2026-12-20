// hack/ui-harness/passes/tileruntime.js — the tile window's Runtime tool
// (D388), the way a person reaches it, on a tile the pass makes
// (apps/rtwin):
//   - the tool: Runtime (its gauge glyph) in the strip, right above Logs;
//   - it opens the tile's Runtime as a tab (`runtime`), one a window: the
//     tool again shows the tab where it is;
//   - <bx-tile-runtime> draws its bar (the range, the requests unit) and
//     its parts — on an xbind without the routes (before workers A and B are
//     merged: they answer 404 here) each part says it didn't load, in the
//     words of what xbind answered, with Retry, and Retry asks again; the
//     limits section is there;
//   - a pick of the range is kept in the window pref (`runtime`, beside
//     `ide`), the tab never in the pref's tabs; a reload and the tool again
//     open it on that range;
//   - the tab's ✕ closes it; the phone sheet at 390 px opens it too.
// What the routes answer once they exist (the charts, a real process's
// kill) is asserted against a real xbind after the merge.
// Screenshots tile-runtime-*-<theme>.png.
const { URL, login, closeCtx, settle, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shotEl, checker, THEME } = require('../lib');

const T = 'apps/rtwin';
const sel = `bx-frame[src="${T}"]`;
const PREF = `${URL}/api/xbin/prefs/${encodeURIComponent(`term:${T.replaceAll('/', ':')}`)}`;
const BOX = { x: 220, y: 70, w: 1200, h: 820 };
const ROUTES = ['tiles/runtime?range=1h', 'tiles/runtime/procs?', 'tiles/runtime/peers?range=1h'];

const ide = (page) => fr(page, T, (f) => ({ panes: f.ide.panes, layout: f.layout, rt: f.runtime, pref: f.ide.runtimePref }));
const tabsOf = (st) => st.panes.flatMap((p) => p.tabs);
const toolBtn = (page, label) => page.locator(`${sel} .tools button.tool[aria-label^="${label}"]`);

async function tileRuntime(browser) {
  const { check, done } = checker(`tile-runtime-${THEME}`);
  const { failWords } = await import('../../../web/tile-runtime-words.js');
  const A = await login(browser, 'admin', 'admin', { viewport: { width: 1600, height: 1000 } });
  const api = (method, p, data) => A.ctx.request.fetch(`${URL}/api/xbin/${p}`, { method, data });
  try {
    const mk = await api('POST', 'create', { path: T, title: 'rtwin' });
    check(mk.ok() || mk.status() === 409, `the tile exists (${mk.status()})`);
    await A.ctx.request.delete(PREF);
    // what this xbind answers for the routes, so the words can be checked exactly
    const said = {};
    for (const [part, r] of [['hist', ROUTES[0]], ['procs', ROUTES[1]], ['peers', ROUTES[2]]]) {
      const res = await api('GET', `${r.replace('?', `?tile=${encodeURIComponent(T)}&`)}`);
      let error = '';
      try { error = (await res.json())?.error || ''; } catch { /* not JSON */ }
      said[part] = res.ok() ? null : failWords(part, { status: res.status(), said: error });
    }
    const { page } = A;
    const asked = [];
    page.on('request', (r) => { if (/\/api\/xbin\/tiles\/runtime(\?|$)/.test(r.url())) asked.push(r.url()); });
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, T);
    await fr(page, T, (f, t, b) => { f.open('term'); f.setPop(b); }, BOX);
    await waitSel(page, `${sel} .pane .launcher .lcard`);

    // ---- the tool: right above Logs ----
    const tools = await page.locator(`${sel} .tools button.tool .tl`).allTextContents();
    check(tools.at(-1) === 'Logs' && tools.at(-2) === 'Runtime' && tools.filter((t) => t === 'Runtime').length === 1, `Runtime is in the strip, right above Logs (${tools.join(', ')})`);
    const glyph = await toolBtn(page, 'Runtime').locator('bx-icon').getAttribute('name');
    check(glyph === 'gauge', `its glyph is the gauge (${glyph})`);
    await toolBtn(page, 'Runtime').click();
    await waitSel(page, `${sel} bx-tile-runtime`);
    let st = await ide(page);
    check(tabsOf(st).filter((r) => r === 'runtime').length === 1 && st.layout === 'runtime' && st.panes.some((p) => p.active === 'runtime'), `it opens the Runtime tab (${JSON.stringify(st.panes.map((p) => p.tabs))}, ${st.layout})`);
    const tab = (await page.locator(`${sel} .ptab[data-ref="runtime"] .lbl`).textContent()).trim();
    check(tab === 'Runtime' && await page.locator(`${sel} .ptab[data-ref="runtime"] bx-icon[name="gauge"]`).count() === 1, `the tab says Runtime, with the gauge (${tab})`);
    check(await toolBtn(page, 'Runtime').getAttribute('aria-pressed') === 'true', 'the tool shows it is open');

    // ---- the parts: the bar, and each part's line where xbind has no route ----
    await waitFor(page, (t, s) => { const r = t.frameFor(s)?.testApi().runtime; return !!r && ['hist', 'procs', 'peers'].every((p) => r.parts[p].loaded || r.parts[p].failed); }, T, { timeout: 15000, label: 'the parts answered' });
    st = await ide(page);
    const segs = await page.locator(`${sel} bx-tile-runtime`).evaluate((el) => [...el.shadowRoot.querySelectorAll('.bar .seg')].map((g) => [...g.querySelectorAll('button')].map((b) => b.textContent.trim())));
    check(JSON.stringify(segs) === JSON.stringify([['1h', '24h', '30d'], ['per second', 'per minute', 'per hour']]), `the bar: the range and the requests unit (${JSON.stringify(segs)})`);
    for (const p of ['hist', 'procs', 'peers']) {
      const r = st.rt.parts[p];
      if (said[p] === null) check(r.loaded && !r.failed, `${p}: the route answers here, the part is drawn`);
      else check(r.failed === `${said[p]} Retry`, `${p}: "${r.failed}" (want "${said[p]} Retry")`);
    }
    check(st.rt.denied === false, 'an admin is not refused');
    const limits = await page.locator(`${sel} bx-tile-runtime`).evaluate((el) => !!el.shadowRoot.querySelector('bx-limits[view="section"]'));
    check(limits, 'the limits section is there');
    await shotEl(page, `${sel} .pop`, `tile-runtime-window-${THEME}`);
    if (said.hist !== null) {
      const n = asked.length;
      const answered = page.waitForResponse((r) => /\/api\/xbin\/tiles\/runtime\?/.test(r.url()));
      await fr(page, T, (f) => f.runtime.retry('hist'));
      await answered;
      await settle(page);
      const again = (await ide(page)).rt.parts.hist.failed;
      check(asked.length === n + 1 && /range=1h/.test(asked.at(-1)) && again === `${said.hist} Retry`, `Retry asks again, and says so again (${asked.length - n} more; ${again})`);
    }

    // ---- one a window: the tool again shows it where it is ----
    await toolBtn(page, 'Runtime').click();
    await settle(page);
    st = await ide(page);
    check(tabsOf(st).filter((r) => r === 'runtime').length === 1, 'the tool again: still one Runtime tab');

    // ---- a range picked: kept in the window pref, beside the layout ----
    const saved = page.waitForResponse((r) => r.url() === PREF && r.request().method() === 'PUT' && /"runtime"/.test(r.request().postData() || ''), { timeout: 10000 }).catch(() => null);
    await page.locator(`${sel} bx-tile-runtime`).evaluate((el) => el.shadowRoot.querySelector('.bar .seg button[data-v="24h"]').click());
    await waitFor(page, (t, s) => t.frameFor(s)?.testApi().runtime?.range === '24h', T, { label: 'the range' });
    await saved;
    const pref = await (await A.ctx.request.get(PREF)).json().catch(() => null);
    check(!!pref && JSON.stringify(pref.runtime) === '{"range":"24h"}' && !Object.values(pref.ide?.panes || {}).some((p) => (p.tabs || []).includes('runtime') || p.active === 'runtime'),
      `the pick is the pref's \`runtime\`, the tab is never in its tabs (${JSON.stringify(pref && { runtime: pref.runtime, panes: pref.ide?.panes })})`);
    // a reload: the window held nothing else, so it stays shut (a window with
    // no session and no kept tab never reopens by itself); the pick is restored
    await page.reload();
    await page.waitForSelector('bx-shell', { timeout: 15000 });
    await waitFor(page, (t, s) => JSON.stringify(t?.frameFor(s)?.testApi().ide.runtimePref) === '{"range":"24h"}', T, { timeout: 20000, label: 'the pick restored' });
    await fr(page, T, (f) => f.open('term'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi().terminalOpen, T, { label: 'the window open' });
    st = await ide(page);
    check(!tabsOf(st).includes('runtime') && JSON.stringify(st.pref) === '{"range":"24h"}', `after a reload the tab isn't restored, its pick is (${JSON.stringify(st.pref)}; ${JSON.stringify(st.panes.map((p) => p.tabs))})`);
    await toolBtn(page, 'Runtime').click();
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi().runtime, T, { label: 'the tab again' });
    st = await ide(page);
    check(st.rt.range === '24h', `opened again, it is on the range picked (${st.rt.range})`);

    // ---- the tab's ✕ ----
    await page.locator(`${sel} .ptab[data-ref="runtime"] .tabx`).click();
    await settle(page);
    st = await ide(page);
    check(!tabsOf(st).includes('runtime') && st.rt === null, "the tab's ✕ closes it");
    await phone(browser, check);
  } finally {
    await A.ctx.request.delete(PREF).catch(() => { });
    await closeCtx(A.ctx, A.page).catch(() => { });
  }
  done();
}

// the phone sheet: the tool is a glyph, the tab opens and draws its bar
async function phone(browser, check) {
  const M = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });
  try {
    const { page } = M;
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, T);
    await fr(page, T, (f) => f.open('runtime'));
    await waitFor(page, (t, s) => !!t.frameFor(s)?.testApi().runtime, T, { label: 'the Runtime tab on a phone' });
    const st = await ide(page);
    const w = await page.locator(`${sel} bx-tile-runtime`).evaluate((el) => ({ w: Math.round(el.getBoundingClientRect().width), over: el.scrollWidth - el.clientWidth, bar: !!el.shadowRoot.querySelector('.bar .seg') }));
    check(st.layout === 'runtime' && w.bar && w.w > 0 && w.w <= 390 && w.over <= 0, `on a phone open('runtime') shows the tab inside the sheet, no sideways scroll (${JSON.stringify(w)})`);
    await shotEl(page, `${sel} .pop`, `tile-runtime-phone-${THEME}`);
  } finally {
    await closeCtx(M.ctx, M.page).catch(() => { });
  }
}

module.exports = { tileRuntime };

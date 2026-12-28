// hack/ui-harness/passes/tracetile.js — covers D355 in a tile's window: what
// opens "Diagnose context" on a tile agent session (host H1), the kit stood
// in for (trace-standin.js: it records what it was given). The scripted
// "fake" coding agent; xbind serves no trace routes here (until the capture
// stream's merge) or the scripted agent's are unsupported: either way the
// overlay reads the session's event log, said as "As xbind saw it over ACP".
//   1. the Agent tab's right-click: Rename…, Diagnose context, Add tiles…, End session;
//      Diagnose context draws the overlay's grey layout within 100 ms, hands
//      the kit the session's log, xbind's DbgCtx, no ref; Esc closes it and
//      the focus is back on the tab; the menu by keyboard (Shift+F10);
//   2. Ctrl/⌘+Shift+D in the Agent tab: the same session;
//   3. an agent message's Inspect request (msg:<its id>, else msg:m<seq>; the inspector) and
//      Why? (view why); a subagent call's card (Claude's Task): Diagnose on
//      tool:<id>;
//   4. a past session: Recent sessions' row (its button and its right-click
//      menu) and a transcript's tab: the history's log;
//   5. a sub-agent of xbin Agent (D345, on hack/fakeopenai): its card's
//      Diagnose and its tab's menu open on the child session;
//   6. a shell's tab has no Diagnose context;
//   7. the Agent tab's own entry, in its status row ("Diagnose", named
//      Diagnose context): a past session's (section 4), xbin Agent's live
//      one — its click, Esc back on it, Shift+Tab from the message box to
//      it and Enter.
// Screenshots: trace-tile-*.png (both themes: the plain and light runs), and
// in $TRACE_SHOTS when set (a passing --all run's directory is removed).
const { URL, THEME, login, closeCtx, openShell, usePersonalScreen, openTile, settle, sleep, fr, shotEl, shot, checker, fs, OUT } = require('../lib');
const { standIn, calls } = require('../trace-standin');
const path = require('path');

const TILE = 'apps/crawler';
const FRAME = `bx-frame[src="${TILE}"]`;
const API = `${URL}/api/xbin`;
const VIEW = { viewport: { width: 1400, height: 1300 } };
const enc = encodeURIComponent;

async function until(fn, label, timeout = 20000) {
  const end = Date.now() + timeout;
  for (;;) {
    const v = await fn().catch(() => null);
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out: ${label}`);
    await sleep(100);
  }
}

// a screenshot kept beside the run's (a passing --all run's directory goes)
async function keep(page, sel, name) {
  if (sel) await shotEl(page, sel, name); else await shot(page, name, { fullPage: false });
  const dir = process.env.TRACE_SHOTS;
  if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}.png`), path.join(dir, `${name}.png`)); }
}

// the element that has the focus, through shadow roots: what it is
const focused = (page) => page.evaluate(() => {
  let a = document.activeElement;
  while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
  return a ? { tag: a.tagName.toLowerCase(), cls: a.className || '', ref: a.dataset?.ref || '' } : null;
});

async function traceTile(browser) {
  const { check, skip, done } = checker('trace-tile');
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const { ctx, page } = A;
  await standIn(ctx);
  const errs = [];
  page.on('pageerror', (e) => errs.push(e.message));
  const get = async (p) => (await ctx.request.get(API + p)).json().catch(() => null);
  const put = (p, data) => ctx.request.put(API + p, { data });
  const sessions = async () => (await get(`/term/sessions?cwd=${enc(TILE)}`)) || [];
  const endSessions = async () => { for (const s of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`); };
  const standinCalls = async () => (await calls(page)).calls || [];
  const lastCall = async (n) => until(async () => { const c = await standinCalls(); return c.length >= n && (c[n - 1].head || c[n - 1].headError) ? c[n - 1] : null; }, `the stand-in's call ${n}`);
  const overlay = '[data-bx-trace]';
  const escClose = async () => { await page.keyboard.press('Escape'); await until(async () => (await page.locator(overlay).count()) === 0, 'the overlay closed'); };
  const menuItems = () => fr(page, TILE, (f) => (f.menu ? f.menu.items.map((i) => i.label).filter(Boolean) : null));
  const pick = async (label) => { await page.locator(`${FRAME} bx-menu .it`, { hasText: label }).first().click(); };
  await endSessions();
  try {
    await openShell(page);
    await usePersonalScreen(page);
    await openTile(page, TILE);
    await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })).catch(() => {});
    await fr(page, TILE, (f) => f.open('term'));
    await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 200, y: 40, w: 1120, h: 900 });
    await fr(page, TILE, (f) => f.startKind('agent', 'fake'));
    const sid = await until(() => fr(page, TILE, (f) => f.agent()?.sessionId), 'the session');
    await fr(page, TILE, (f) => f.agent().send('hello debugger'));
    await until(async () => (await fr(page, TILE, (f) => f.agent().blocks)).some((b) => /echo: hello debugger/.test(b.text || '')), 'the echo');
    const tab = `${FRAME} .ptab[data-ref^="s:"]`;

    // ---- 1. the Agent tab's menu, the overlay, Esc ----
    await page.locator(tab).first().click({ button: 'right' });
    const items = await until(menuItems, 'the tab\'s menu');
    check(JSON.stringify(items) === JSON.stringify(['Rename…', 'Diagnose context', 'Add tiles…', 'End session']), `the Agent tab's menu: Rename…, Diagnose context, Add tiles…, End session (${items})`);
    const hint = await page.locator(`${FRAME} bx-menu .it`, { hasText: 'Diagnose context' }).first().innerText();
    check(/Ctrl\+Shift\+D|⌘⇧D/.test(hint), `it names its shortcut (${hint.replace(/\s+/g, ' ')})`);
    await settle(page);
    await keep(page, `${FRAME} .pop`, `trace-tile-menu-${THEME}`);
    await page.evaluate(() => {
      const t = (globalThis.__tt = {});
      addEventListener('click', () => { t.click = performance.now(); }, true);
      new MutationObserver(() => { if (!t.shown && document.querySelector('[data-bx-trace] .grey')) t.shown = performance.now(); }).observe(document.body, { childList: true });
    });
    await pick('Diagnose context');
    await page.locator(overlay).waitFor({ timeout: 5000 });
    const tt = await page.evaluate(() => globalThis.__tt);
    check(tt.shown && tt.click && tt.shown - tt.click < 100, `the grey layout is on screen within 100 ms of the click (${tt.shown && tt.click ? Math.round(tt.shown - tt.click) : '?'} ms)`);
    const c1 = await lastCall(1);
    const log1 = (await calls(page)).log;
    check(c1.host.id === 'xbind' && c1.host.role === 'owner' && ['close', 'copy', 'link', 'openInHost'].every((k) => c1.host.fns.includes(k)), `xbind's DbgCtx: its id, role, close, copy, link, openInHost (${JSON.stringify(c1.host)})`);
    check(!!log1 && log1.meta.id === sid && log1.meta.kind === 'session' && log1.events > 0, `the kit got the session's event log (${JSON.stringify(log1)})`);
    check(c1.head && c1.head.source === 'acp' && c1.head.id === sid && c1.at === '' && c1.view === '', `the source answers that session's head; nothing selected first (${JSON.stringify({ head: c1.head, at: c1.at, view: c1.view })})`);
    const chip = (await page.locator(`${overlay} [data-truth]`).innerText()).trim();
    check(chip === 'As xbind saw it over ACP', `the overlay says how true it is (${chip})`);
    const newtab = await page.locator(`${overlay} [data-newtab]`).getAttribute('href');
    check(newtab === `/xbin/trace#s=${sid}`, `"Open in a new tab" links /xbin/trace (${newtab})`);
    await settle(page);
    await keep(page, null, `trace-tile-overlay-${THEME}`);
    await escClose();
    const f1 = await focused(page);
    check(f1 && /ptab/.test(f1.cls), `Esc: the focus is back on the tab (${JSON.stringify(f1)})`);
    // the keyboard's way to the menu
    await page.keyboard.press('Shift+F10');
    const kitems = await until(menuItems, 'the menu by keyboard').catch(() => null);
    check(!!kitems && kitems.includes('Diagnose context'), `Shift+F10 on the tab opens its menu (${kitems})`);
    await page.keyboard.press('Escape');
    await until(async () => !(await menuItems()), 'the menu closed');

    // ---- 1b. /xbin/trace, xbind's page: a deep link, its grey layout while the debugger loads ----
    {
      const p2 = await ctx.newPage();
      let release;
      const held = new Promise((r) => { release = r; });
      await p2.route(/\/vendor\/trace\/hosts\/xbind\.js$/, async (r) => { await held; await r.continue(); });
      await p2.goto(`${URL}/xbin/trace#s=${sid}&call=3&view=graph`);
      await p2.locator('[data-bx-trace] .grey').waitFor({ timeout: 5000 });
      const grey = await p2.evaluate(() => ({ page: document.querySelector('[data-bx-trace]').hasAttribute('data-page'), close: !!document.querySelector('[data-bx-trace] [data-close]'), say: document.querySelector('[data-bx-trace] .grey .say')?.textContent }));
      check(grey.page && !grey.close && /Opening the context debugger/.test(grey.say || ''), `/xbin/trace: the page, no close control, its grey layout while the debugger loads (${JSON.stringify(grey)})`);
      await keep(p2, null, `trace-tile-page-loading-${THEME}`);
      release();
      const pc = await until(async () => { const c = (await calls(p2)).calls || []; return c[0] && c[0].head ? c[0] : null; }, 'the page\'s stand-in call');
      check(pc.at === 'call:3' && pc.view === 'graph' && pc.head.id === sid, `/xbin/trace#s=…&call=3&view=graph: that call first, that view (${pc.at} ${pc.view})`);
      await p2.close();
    }

    // ---- 2. Ctrl/⌘+Shift+D in the Agent tab ----
    await page.locator(`${FRAME} bx-chat-composer textarea`).first().click();
    await page.keyboard.press('Control+Shift+D');
    await page.locator(overlay).waitFor({ timeout: 5000 });
    const c2 = await lastCall(2);
    check(c2.head && c2.head.id === sid && c2.at === '', `Ctrl+Shift+D: the debugger on the conversation in view (${JSON.stringify(c2.head)})`);
    await escClose();
    const f2 = await focused(page);
    check(f2 && f2.tag === 'textarea', `…and the focus goes back to the message box (${JSON.stringify(f2)})`);

    // ---- 3. a message's Inspect request and Why?; a subagent call's Diagnose ----
    const msg = page.locator(`${FRAME} .bxc-row[data-kind="assistant"]`).last();
    const k = await msg.getAttribute('data-k');
    // the ref the tab hands the debugger is the one its sources name the message by (open.js msgRef): the agent's
    // own message id when it sent one, else m<the seq of the event that began it> — the block's key
    const mid = await fr(page, TILE, (f, t, key) => (f.agent().blocks.find((x) => x.kind === 'msg' && String(x.k) === String(key)) || {}).mid || '', k);
    const ref = `msg:${mid || `m${k}`}`;
    await msg.hover();
    await settle(page);
    const acts = await msg.locator('.bxc-acts .bxc-act').evaluateAll((bs) => bs.map((b) => b.getAttribute('aria-label')));
    check(JSON.stringify(acts) === JSON.stringify(['Copy as Markdown', 'Inspect request', 'Why?']), `an agent message's actions: Copy as Markdown, Inspect request, Why? (${acts})`);
    const userActs = await page.locator(`${FRAME} .bxc-row[data-kind="user"] .bxc-acts .bxc-act`).first().evaluateAll((bs) => bs.map((b) => b.getAttribute('aria-label')));
    check(JSON.stringify(userActs) === JSON.stringify(['Copy as Markdown']), `a person's message: its Copy alone (${userActs})`);
    await keep(page, `${FRAME} .pop`, `trace-tile-message-acts-${THEME}`);
    await msg.locator('[data-diagnose="request"]').click();
    const c3 = await lastCall(3);
    check(c3.at === ref && c3.view === 'inspector', `Inspect request: the message selected, the request inspector (${c3.at} ${c3.view})`);
    await escClose();
    await msg.hover();
    await msg.locator('[data-diagnose="why"]').click();
    const c4 = await lastCall(4);
    check(c4.at === ref && c4.view === 'why', `Why?: the message, the view that asks why (${c4.at} ${c4.view})`);
    await escClose();
    await fr(page, TILE, (f) => f.agent().send('subagent look around'));
    const task = await until(async () => (await fr(page, TILE, (f) => f.agent().blocks)).find((b) => b.kind === 'tool' && b.children && b.status === 'completed'), 'the Task card');
    const card = page.locator(`${FRAME} .bxc-tool.bxc-sub`).last();
    await card.scrollIntoViewIfNeeded();
    await card.locator('[data-diagnose="context"]').click();
    const c5 = await lastCall(5);
    check(c5.at === `tool:${task.id}` && c5.head && c5.head.id === sid, `a subagent call's Diagnose: this session, its call selected (${c5.at})`);
    await escClose();
    await keep(page, `${FRAME} .pop`, `trace-tile-task-card-${THEME}`);

    // ---- 6. a shell's tab has none ----
    await fr(page, TILE, (f) => f.startKind('shell'));
    await until(async () => (await fr(page, TILE, (f) => f.tabs.filter((t) => t.kind === 'shell' && t.id).length)) > 0, 'the shell');
    await page.locator(`${FRAME} .ptab`, { hasText: /^\s*1\b|bash|shell/i }).last().click({ button: 'right' }).catch(async () => {
      await page.locator(`${FRAME} .ptab[data-ref^="s:"]`).last().click({ button: 'right' });
    });
    const shellItems = await until(menuItems, 'the shell tab\'s menu');
    check(!shellItems.includes('Diagnose context') && shellItems.includes('Rename…'), `a shell's tab: no Diagnose context (${shellItems})`);
    await page.keyboard.press('Escape');

    // ---- 4. a past session ----
    for (const s of await sessions()) await ctx.request.delete(`${URL}/ws/term?session=${enc(s.id)}`);
    await until(async () => (await get(`/agent/history?cwd=${enc(TILE)}`) || []).some((r) => r.id === sid), 'its history');
    await until(async () => (await fr(page, TILE, (f) => f.tabs.every((t) => t.ended || t.kind !== 'agent'))), 'the tabs say their sessions ended');
    await fr(page, TILE, (f) => { for (let n = f.tabs.length; n > 0; n--) f.closeTab(0); }); // the last tab closes the window
    await sleep(300);
    await fr(page, TILE, (f) => f.open('term'));
    await until(async () => (await fr(page, TILE, (f, t, id) => f.history.some((r) => r.id === id), sid)), 'Recent sessions').catch(() => {});
    const row = page.locator(`${FRAME} .lrow`).first();
    await row.waitFor({ timeout: 15000 });
    await row.click({ button: 'right' });
    const ritems = await until(menuItems, 'the row\'s menu');
    check(ritems[0] === 'Open the transcript' && ritems.at(-1) === 'Diagnose context', `a recent session's menu: Open the transcript … Diagnose context (${ritems})`);
    await keep(page, `${FRAME} .pop`, `trace-tile-recent-menu-${THEME}`);
    await pick('Diagnose context');
    const c6 = await lastCall(6);
    const log6 = (await calls(page)).log;
    check(log6.meta.kind === 'history' && log6.meta.id === sid && c6.head.kind === 'history', `the row: the past session's log (${JSON.stringify(log6.meta)})`);
    await escClose();
    await row.locator('[data-diagnose]').click();
    const c7 = await lastCall(7);
    check(c7.head.kind === 'history' && c7.head.id === sid, 'the row\'s own button: the same');
    await escClose();
    await row.locator('.lopen').click();
    await until(async () => (await fr(page, TILE, (f, t, id) => f.tabs.some((x) => x.history === id), sid)), 'the transcript\'s tab');
    await page.locator(`${FRAME} .ptab[data-ref^="s:"]`).last().click({ button: 'right' });
    const hitems = await until(menuItems, 'the transcript tab\'s menu');
    check(hitems.includes('Diagnose context') && hitems.at(-1) === 'Close' && !hitems.includes('End session'), `a transcript's tab: Diagnose context, and Close — no End session (${hitems})`);
    await pick('Diagnose context');
    const c8 = await lastCall(8);
    check(c8.head.kind === 'history', 'a transcript\'s tab: the history');
    await escClose();
    // its status row says it too: a past session's Diagnose
    const dh = await until(() => fr(page, TILE, (f) => f.agent()?.diagnose), 'the transcript\'s status row Diagnose');
    check(dh.text === 'Diagnose', `a transcript's status row: Diagnose (${JSON.stringify(dh)})`);
    await fr(page, TILE, (f) => f.agent().openDiagnose());
    const c9h = await lastCall(9);
    check(c9h.head.kind === 'history' && c9h.head.id === sid, `…on the past session (${JSON.stringify(c9h.head)})`);
    await escClose();

    // ---- 5. a sub-agent of xbin Agent (D345) ----
    const fake = process.env.FAKEOPENAI_ADDR;
    if (!fake) skip('no FAKEOPENAI_ADDR (run.sh sets it): no sub-agent of xbin Agent to open');
    else {
      await put('/llm/upstreams/tracetile', { baseURL: `http://${fake}/v1`, key: 'sk-fake-TRACETILE-pass-0000' });
      await put('/llm/config', { defaults: { model: 'tracetile/fake-chat' } });
      await put('/agent/prefs', { subagents: { on: true, harness: 'fake' } });
      await fr(page, TILE, (f) => f.startKind('agent', 'xbin'));
      const pid = await until(async () => (await fr(page, TILE, (f) => (f.agent()?.provider === 'xbin' ? f.agent()?.sessionId : null))), 'xbin Agent\'s session');
      await until(async () => (await sessions()).some((s) => s.id === pid && s.status === 'idle'), 'it idles');
      await fr(page, TILE, (f) => f.agent().send('mcp agent_spawn {"task":"paras 2","label":"Child","wait":false}'));
      const sub = await until(async () => { const b = (await fr(page, TILE, (f) => f.agent().blocks)).find((x) => x.sub && x.sub.title === 'Child'); return b && b.sub.ref ? b.sub : null; }, 'the sub-agent\'s card', 40000);
      const sc = page.locator(`${FRAME} .bxc-agent[data-ref="${sub.ref}"]`).first();
      await sc.scrollIntoViewIfNeeded();
      await settle(page);
      await keep(page, `${FRAME} .pop`, `trace-tile-subagent-card-${THEME}`);
      await sc.locator('[data-diagnose="context"]').click();
      const c9 = await lastCall(10);
      const log9 = (await calls(page)).log;
      check(log9.meta.id === sub.ref, `a sub-agent's card: its own session (${log9.meta.id} for ${sub.ref})`);
      check(c9.host.id === 'xbind', 'the same host');
      await escClose();
      const childTab = await until(async () => {
        const refs = await page.locator(`${FRAME} .ptab.sub`).count();
        return refs ? page.locator(`${FRAME} .ptab.sub`).first() : null;
      }, 'the sub-agent\'s tab');
      await childTab.click({ button: 'right' });
      const citems = await until(menuItems, 'the sub-agent tab\'s menu');
      check(citems.includes('Diagnose context'), `a sub-agent's tab: Diagnose context (${citems})`);
      await pick('Diagnose context');
      await lastCall(11);
      const log10 = (await calls(page)).log;
      check(log10.meta.id === sub.ref, `…on the child's session (${log10.meta.id})`);
      await escClose();

      // ---- 7. xbin Agent's own Agent tab: Diagnose in plain sight, in its status row, by mouse and keyboard ----
      await fr(page, TILE, (f, t, id) => f.setActiveTab(f.tabs.findIndex((x) => x.id === id)), pid);
      const dx = await until(() => fr(page, TILE, (f) => f.agent()?.diagnose), 'xbin Agent\'s status row Diagnose');
      check(dx.text === 'Diagnose' && dx.label === 'Diagnose context', `xbin Agent's tab: "Diagnose" in its status row, named Diagnose context (${JSON.stringify(dx)})`);
      const btn = page.locator(`${FRAME} bx-agent .status button[data-diagnose]:visible`).first();
      await keep(page, `${FRAME} .pop`, `trace-tile-status-diagnose-${THEME}`);
      await btn.click();
      const c12 = await lastCall(12);
      check(c12.head && c12.head.id === pid && (await calls(page)).log.meta.kind === 'session', `its click: the debugger on xbin Agent's live session (${JSON.stringify(c12.head)})`);
      await escClose();
      const fb = await focused(page);
      check(fb && /diagnose/.test(fb.cls), `Esc: the focus is back on Diagnose (${JSON.stringify(fb)})`);
      // by keyboard: from the message box, back through the row, Enter
      await page.locator(`${FRAME} bx-chat-composer textarea:visible`).first().focus(); // (the window's other tabs are there, hidden)
      let reached = false;
      for (let i = 0; i < 40 && !reached; i++) {
        await page.keyboard.press('Shift+Tab');
        const fo = await focused(page);
        reached = !!fo && /diagnose/.test(fo.cls);
      }
      check(reached, 'Shift+Tab from the message box reaches Diagnose');
      if (reached) {
        await page.keyboard.press('Enter');
        const c13 = await lastCall(13);
        check(c13.head && c13.head.id === pid, `Enter on it opens the same (${JSON.stringify(c13.head)})`);
        await escClose();
      }
    }
    check(errs.length === 0, `no page errors (${errs.join(' | ')})`);
  } finally {
    await endSessions();
    await ctx.request.delete(`${API}/llm/upstreams/tracetile`).catch(() => {});
    await put('/agent/prefs', { subagents: null }).catch(() => {});
    await closeCtx(ctx, page);
  }
  return done();
}

module.exports = { traceTile };

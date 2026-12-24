// hack/ui-harness/passes/noticedismiss.js — "Don't show this again" on
// xbin's informational lines in the tile Agent tab (the chat kit's
// ChatCtx.noticeDismiss, web/agent-notices.js), through a real xbind and
// the scripted agent (XBIN_AGENT_FAKE) on a tile of the admin's own, where
// the saved sign-in the pass adds is used: the session's start says
// "Using your saved sign-in ‹name›." as a notice xbind marks `info`.
//   (a) the line has a ×, unseen until the pointer is on the line, over
//       none of its text, never selectable, the text unmoved when it shows;
//       its words: "Don't show this again", and a title saying what it does;
//   (b) the keyboard reaches it (shown on its focus) and Enter hides the
//       line: its row stays, keyed and empty, the row after it takes its
//       place, the focus goes back to the message box; the person's
//       `dismissed` pref holds the words;
//   (c) a second browser of the same person hears of it and hides the
//       line without a reload;
//   (d) a new session that says the same words never shows it;
//   (e) a line that is not information alone — the session ended when
//       saved sign-ins were switched off — has no ×; the kit draws none on
//       a line whose tone is 'bad' or that is a button, whatever the host
//       says;
//   (f) the settings window's Notifications counts it ("1 agent notice")
//       and Show dismissed brings it back, in both browsers;
//   (g) a touch screen: the × is there without a hover.
// Run in both themes (HARNESS_THEME=light). Screenshots out/noticedismiss-*
// (hover, focus, hidden, settings, touch) — copied to $NOTICE_SHOTS when set.
const { URL, OUT, fs, login, closeCtx, settle, sh, fr, waitFor, openShell, usePersonalScreen, openTile, closeTile, shotEl, checker, THEME } = require('../lib');

const TILE = 'apps/notice-own'; // the admin's own tile, made here: a saved sign-in is used there by default
const VIEW = { viewport: { width: 1400, height: 1100 } };
const POP = `bx-frame[src="${TILE}"] .pop`;
const AG = `bx-frame[src="${TILE}"] bx-agent`;
const NAME = 'Notice probe';
const LINE = `Using your saved sign-in ${NAME}.`;
const SECRET = 'sk-ant-api03-FAKEFAKE-harness-notice-key-0001'; // an obvious fake
const API = `${URL}/api/xbin`;
const keep = (name) => { const dir = process.env.NOTICE_SHOTS; if (dir) { fs.mkdirSync(dir, { recursive: true }); fs.copyFileSync(`${OUT}/${name}.png`, `${dir}/${name}.png`); } };

// the notice rows of the Agent tab in view (its shadow root): their words, their height, their ×
const rows = (page) => page.locator(AG).evaluateAll((els) => {
  const a = els.find((e) => e.getClientRects().length) || els[0];
  const sc = a.renderRoot.querySelector('.scroll');
  return [...a.renderRoot.querySelectorAll('.bxc-row[data-kind="notice"]')].map((r) => {
    const x = r.querySelector('.bxc-act'), q = r.getBoundingClientRect(), text = r.querySelector('.bxc-notice > span:not(.bxc-acts)');
    const next = r.nextElementSibling;
    const n = r.querySelector('.bxc-notice');
    return { k: r.dataset.k, text: r.textContent.trim(), h: Math.round(q.height), lh: n ? Math.round(parseFloat(getComputedStyle(n).lineHeight)) : 0, top: Math.round(q.top - sc.getBoundingClientRect().top + sc.scrollTop),
      nextTop: next ? Math.round(next.getBoundingClientRect().top - sc.getBoundingClientRect().top + sc.scrollTop) : null,
      x: x ? { opacity: getComputedStyle(x).opacity, label: x.getAttribute('aria-label'), title: x.dataset.tip, icon: x.firstElementChild?.getAttribute('name'),
        select: getComputedStyle(x.parentElement).userSelect,
        over: (() => { if (!text) return false; const b = x.getBoundingClientRect(), rg = document.createRange(); rg.selectNodeContents(text);
          return [...rg.getClientRects()].some((t) => t.width > 0 && t.left < b.right && t.right > b.left && t.top < b.bottom && t.bottom > b.top); })() } : null,
      textBox: text ? (() => { const b = text.getBoundingClientRect(); return [b.left - q.left, b.top - q.top, b.width, b.height].map(Math.round).join(); })() : '' };
  });
});
const lineRow = async (page, words = LINE) => (await rows(page)).find((r) => r.text.includes(words)) || null;
// waits in the page (lib waitFor takes a function's source): the Agent tab in view of the tile's window, and its notice rows
const VIS = "[...(t.frameFor(a.tile)?.renderRoot?.querySelectorAll('bx-agent') || [])].find((e) => e.getClientRects().length)";
const NROWS = `(() => { const g = ${VIS}; return g ? [...g.renderRoot.querySelectorAll('.bxc-row[data-kind="notice"]')] : []; })()`;
// the row keyed k is drawn empty (hidden); some row says words, drawn
const hiddenRow = `(t, a) => ${NROWS}.some((r) => r.dataset.k === a.k && r.getBoundingClientRect().height === 0 && !r.textContent.trim())`;
const shownRow = `(t, a) => ${NROWS}.some((r) => r.textContent.includes(a.line) && r.getBoundingClientRect().height > 0)`;

// the session tab of this window whose id is id, in view
async function showSession(page, id) {
  await waitFor(page, (t, a) => t.frameFor(a.tile)?.testApi().tabs.some((x) => x.id === a.id), { tile: TILE, id }, { timeout: 15000, label: 'the session is listed' });
  await fr(page, TILE, (f, t, id) => f.setActiveTab(f.tabs.findIndex((x) => x.id === id)), id);
  await settle(page);
}

async function openWindow(page) {
  await openShell(page);
  await usePersonalScreen(page);
  await openTile(page, TILE);
  await page.locator(`.card[data-path="${TILE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
  await fr(page, TILE, (f) => f.open('term'));
  await fr(page, TILE, (f, t, b) => f.setPop(b), { x: 120, y: 60, w: 860, h: 620 });
  await settle(page);
}

// a new agent session on the tile, started on the scripted agent: its id once its notice is in
async function startSession(page) {
  const before = await fr(page, TILE, (f) => f.tabs.length);
  await fr(page, TILE, (f) => { f.startKind('agent', 'fake'); });
  await waitFor(page, (t, a) => { const api = t.frameFor(a.tile)?.testApi(); const ag = api && api.tabs.length > a.n && api.agent(api.tabs.length - 1); return !!ag && !!ag.sessionId && ag.blocks.some((b) => b.kind === 'notice' && b.text === a.line); },
    { tile: TILE, n: before, line: LINE }, { timeout: 20000, label: 'the session starts and says its sign-in' });
  return fr(page, TILE, (f) => f.agent(f.tabs.length - 1).sessionId);
}

async function noticeDismiss(browser) {
  const { check, skip, done } = checker(`noticedismiss-${THEME}`);
  const tag = THEME;
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1'); return done(); }
  const A = await login(browser, 'admin', 'admin', VIEW);
  const req = A.ctx.request;
  const stored = async () => { const r = await req.get(`${API}/prefs/dismissed`); return r.status() === 200 ? r.json() : null; };
  const endAll = async () => { for (const s of await (await req.get(`${API}/term/sessions?cwd=${encodeURIComponent(TILE)}`)).json()) await req.delete(`${API}/term/sessions/${encodeURIComponent(s.id)}`); };
  const mine = async () => (((await (await req.get(`${API}/agent/signins`)).json()).harnesses || []).find((h) => h.id === 'fake')?.signins || []);
  await req.put(`${API}/agent/signins/policy`, { data: { enabled: true, trust: true } });
  await req.delete(`${API}/prefs/dismissed`);
  const registered = async () => { const h = ((await (await req.get(`${API}/agent/signins?tile=${encodeURIComponent(TILE)}`)).json()).harnesses || []).find((x) => x.id === 'fake'); return !!h?.here?.inject; };
  if (!(await registered())) {
    const made = await req.post(`${API}/create`, { data: { path: TILE, owner: 'user:admin', runtime: 'static', title: 'Notice probe' } });
    check(made.ok() || made.status() === 409, `the admin's own tile ${TILE} is made (${made.status()})`);
  }
  for (const s of await mine()) await req.delete(`${API}/agent/signins/${s.id}`);
  const added = await req.post(`${API}/agent/signins`, { data: { harness: 'fake', secret: SECRET, name: NAME, default: true } });
  check(added.ok(), `a saved sign-in "${NAME}" for the scripted agent (${added.status()})`);
  for (let n = 0; n < 150 && !(await registered()); n++) await A.page.waitForTimeout(100);
  await endAll();
  let B = null, T = null;
  try {
    // ---- (a) the line and its × ----
    await openWindow(A.page);
    const first = await startSession(A.page);
    // a turn under the line: the row after it (the scripted agent answers "echo: <it>")
    await fr(A.page, TILE, (f) => f.agent().send('hello'));
    await waitFor(A.page, (t, a) => { const g = t.frameFor(a.tile)?.testApi().agent(); return !!g && g.status === 'idle' && g.blocks.some((b) => b.kind === 'msg' && b.role === 'agent' && /^echo: hello/.test(b.text || '')); },
      { tile: TILE }, { timeout: 20000, label: 'the scripted agent answered' });
    const info = await fr(A.page, TILE, (f, t, line) => f.agent().blocks.filter((b) => b.kind === 'notice').map((b) => [b.text, b.info]), LINE);
    check(info.some(([t, i]) => t === LINE && i === true), `xbind marks the sign-in line as information alone (${JSON.stringify(info)})`);
    await A.page.mouse.move(2, 2);
    await settle(A.page);
    let r = await lineRow(A.page);
    check(r && r.x && r.x.opacity === '0' && r.x.label === "Don't show this again" && r.x.icon === 'xmark' && r.x.select === 'none' && /^Hidden in every session, on all your devices\./.test(r.x.title),
      `the line has its ×, unseen until the pointer comes, never selectable, a tip that says what it does (${JSON.stringify(r)})`);
    check(r && r.x && r.lh > 0 && r.h === r.lh, `…and the line is no taller for its ×: one line of text high (${r?.h} px, the line height ${r?.lh} px)`);
    const textBefore = r && r.textBox;
    await A.page.locator(`${AG} .bxc-row[data-k="${r?.k}"] .bxc-notice > span:not(.bxc-acts)`).hover();
    r = await lineRow(A.page);
    check(r && r.x && r.x.opacity === '1' && !r.x.over && r.textBox === textBefore, `…shown with the pointer on the line, over none of its words, which didn't move (${JSON.stringify(r)})`);
    await shotEl(A.page, POP, `noticedismiss-hover-${tag}`); keep(`noticedismiss-hover-${tag}`);

    // ---- (c, set up) the same person in a second browser, the same session in view ----
    B = await login(browser, 'admin', 'admin', VIEW);
    await openWindow(B.page);
    await showSession(B.page, first);
    await waitFor(B.page, (t, a) => !!t.frameFor(a.tile)?.testApi().agent()?.blocks.some((b) => b.kind === 'notice' && b.text === a.line), { tile: TILE, line: LINE }, { timeout: 15000, label: 'the second browser has the line' });
    const rb = await lineRow(B.page);
    check(rb && rb.h > 0 && rb.x, `the second browser shows the line with its × (${JSON.stringify(rb)})`);

    // ---- (b) the keyboard: from the message box back to the ×, shown on its focus; Enter hides the line ----
    await A.page.mouse.move(2, 2);
    await A.page.locator(`${AG} bx-chat-composer textarea`).click();
    let focus = null;
    for (let i = 0; i < 30 && !(focus && focus.on); i++) {
      await A.page.keyboard.press('Shift+Tab');
      focus = await A.page.evaluate(() => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
        return a ? { on: a.matches('.bxc-act') && !!a.closest('.bxc-row[data-kind="notice"]'), opacity: getComputedStyle(a).opacity, label: a.getAttribute('aria-label'), text: a.closest('.bxc-row')?.textContent.trim() || '' } : null; });
    }
    check(focus && focus.on && focus.opacity === '1' && focus.label === "Don't show this again" && focus.text.includes(LINE), `the keyboard reaches the line's ×, shown on its focus (${JSON.stringify(focus)})`);
    await shotEl(A.page, POP, `noticedismiss-focus-${tag}`); keep(`noticedismiss-focus-${tag}`);
    const was = await lineRow(A.page);
    const scrolled = await A.page.locator(AG).evaluate((a) => a.renderRoot.querySelector('.scroll').scrollTop);
    await A.page.keyboard.press('Enter');
    await waitFor(A.page, hiddenRow, { tile: TILE, k: was?.k }, { timeout: 5000, label: 'the line is hidden' }).catch(() => {});
    const gone = (await rows(A.page)).find((x) => x.k === was?.k);
    check(gone && gone.h === 0 && !gone.text && !gone.x, `Enter hides the line: its row stays, keyed and empty (${JSON.stringify(gone)})`);
    check(was && was.nextTop != null && gone && gone.nextTop === gone.top && gone.nextTop < was.nextTop, `…the row after it takes its place, no gap left where it was (the next row ${was?.nextTop} → ${gone?.nextTop}, the empty row at ${gone?.top})`);
    const sc2 = await A.page.locator(AG).evaluate((a) => a.renderRoot.querySelector('.scroll').scrollTop);
    check(gone && gone.h === 0 && sc2 === scrolled, `…the transcript doesn't jump (scrollTop ${scrolled} → ${sc2})`);
    const back = await A.page.evaluate(() => { let a = document.activeElement; while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement; return a ? a.tagName.toLowerCase() + (a.closest('bx-chat-composer') ? ' in the composer' : '') : null; });
    check(back === 'textarea in the composer', `…and the focus goes back to the message box (${back})`);
    const blocks = await fr(A.page, TILE, (f) => f.agent().blocks.filter((b) => b.kind === 'notice').map((b) => b.text));
    check(gone && gone.h === 0 && blocks.includes(LINE), 'the fold still holds the line: only its drawing is hidden');
    const d = await stored();
    check(!!d?.notices?.[LINE], `the person's "dismissed" pref holds the line's words (${JSON.stringify(d?.notices || null)})`);
    await shotEl(A.page, POP, `noticedismiss-hidden-${tag}`); keep(`noticedismiss-hidden-${tag}`);

    // ---- (c) the second browser hears of it, no reload ----
    const heard = await waitFor(B.page, hiddenRow, { tile: TILE, k: rb?.k }, { timeout: 10000, label: 'the second browser hides it' }).then(() => true, () => false);
    check(heard, 'a second browser of the same person hides the line without a reload');

    // ---- (d) a new session saying the same words: never shown ----
    const second = await startSession(A.page);
    const rs = await lineRow(A.page);
    const hidden2 = (await rows(A.page)).filter((x) => x.h === 0 && !x.text);
    check(second !== first && !rs && hidden2.length >= 1, `a new session that says the same words doesn't show it (${JSON.stringify(await rows(A.page))})`);

    // ---- (e) a line that is not information alone has no × ----
    await req.put(`${API}/agent/signins/policy`, { data: { enabled: false, trust: true } });
    await waitFor(A.page, (t, a) => !!t.frameFor(a.tile)?.testApi().agent()?.blocks.some((b) => b.kind === 'notice' && /switched off/.test(b.text || '')), { tile: TILE }, { timeout: 15000, label: 'the session ends, saying why' }).catch(() => {});
    const ended = (await rows(A.page)).find((x) => /switched off/.test(x.text));
    const endedInfo = await fr(A.page, TILE, (f) => f.agent().blocks.filter((b) => b.kind === 'notice' && /switched off/.test(b.text || '')).map((b) => b.info));
    check(ended && ended.h > 0 && !ended.x && endedInfo.join() === 'false', `the line that says why the session ended is not marked and has no × (${JSON.stringify({ ended, endedInfo })})`);
    await req.put(`${API}/agent/signins/policy`, { data: { enabled: true, trust: true } });
    const kit = await A.page.evaluate(async () => {
      const { render, html } = await import('/vendor/lit-all.min.js');
      const { noticeView } = await import('/vendor/chat/views.js');
      const { block } = await import('/vendor/chat/blocks.js');
      const host = document.createElement('div'); document.body.append(host);
      const asked = [];
      const ctx = { noticeDismiss: (b) => { asked.push(b.k); return { dismiss() {} }; }, act() {} };
      const out = {};
      for (const b of [block('notice', 'bad', { text: 'Something went wrong', tone: 'bad', info: true }), block('notice', 'btn', { text: 'Open it', action: { label: 'Open it' }, info: true }), block('notice', 'plain', { text: 'All is well', info: true })]) {
        render(html`${noticeView(b, ctx)}`, host);
        out[b.k] = host.querySelectorAll('.bxc-act').length;
      }
      host.remove();
      return { out, asked };
    });
    check(kit.out.bad === 0 && kit.out.btn === 0 && kit.out.plain === 1 && kit.asked.join() === 'plain', `the kit never offers a × on a line whose tone is 'bad' or that is a button (${JSON.stringify(kit)})`);

    // ---- (f) Settings → Notifications: counted, and brought back ----
    await sh(A.page, (t) => t.openSettings('notifications'));
    await A.page.locator('bx-shell bx-settings [data-restore-all]').waitFor({ timeout: 10000 }).catch(() => {});
    const row = await A.page.locator('bx-shell bx-settings [data-restore-all]').innerText().catch(() => '');
    const chip = await A.page.locator('bx-shell bx-settings .bxs-chip[data-kind="notices"]').innerText().catch(() => '');
    check(row.trim() === 'Show dismissed (1)' && chip.trim() === '1 agent notice', `the settings window counts it: "${chip.trim()}", "${row.trim()}"`);
    await shotEl(A.page, 'bx-shell bx-settings .win', `noticedismiss-settings-${tag}`); keep(`noticedismiss-settings-${tag}`);
    const hiddenBefore = !(await lineRow(A.page)) && !(await lineRow(B.page));
    await A.page.locator('bx-shell bx-settings [data-restore-all]').click().catch(() => {});
    await sh(A.page, (t) => t.closeSettings());
    const shownAgain = await waitFor(A.page, shownRow, { tile: TILE, line: LINE }, { timeout: 10000, label: 'the line is back' }).then(() => true, () => false);
    const backB = await waitFor(B.page, shownRow, { tile: TILE, line: LINE }, { timeout: 10000, label: 'the line is back in the second browser' }).then(() => true, () => false);
    const d2 = await stored();
    check(hiddenBefore && shownAgain && backB && !Object.keys(d2?.notices || {}).length, `Show dismissed brings the line back, in both browsers (${JSON.stringify({ hiddenBefore, shownAgain, backB, notices: d2?.notices || null })})`);
    await fr(B.page, TILE, (f) => f.closeTerminal());
    await closeTile(B.page, TILE);
    await closeCtx(B.ctx, B.page); B = null;

    // ---- (g) a touch screen: the × without a hover (a session of its own: switching sign-ins off ended the others) ----
    T = await login(browser, 'admin', 'admin', { ...VIEW, hasTouch: true });
    await openWindow(T.page);
    await startSession(T.page);
    const rt = await lineRow(T.page);
    check(rt && rt.x && rt.x.opacity === '1' && !rt.x.over, `on a touch screen the × is there without a hover, over none of the words (${JSON.stringify(rt)})`);
    await shotEl(T.page, POP, `noticedismiss-touch-${tag}`); keep(`noticedismiss-touch-${tag}`);
    await fr(T.page, TILE, (f) => f.closeTerminal());
    await closeTile(T.page, TILE);
    await closeCtx(T.ctx, T.page); T = null;
  } finally {
    if (B) await closeCtx(B.ctx, B.page).catch(() => {});
    if (T) await closeCtx(T.ctx, T.page).catch(() => {});
    await fr(A.page, TILE, (f) => f.closeTerminal()).catch(() => {}); // (the window's open state is saved: the next login would find it over the canvas)
    await closeTile(A.page, TILE).catch(() => {});
    await endAll().catch(() => {});
    for (const s of await mine().catch(() => [])) await req.delete(`${API}/agent/signins/${s.id}`).catch(() => {});
    await req.put(`${API}/agent/signins/policy`, { data: { enabled: true, trust: true } }).catch(() => {});
    await req.delete(`${API}/prefs/dismissed`).catch(() => {});
    await closeCtx(A.ctx, A.page);
  }
  done();
}

module.exports = { noticeDismiss };

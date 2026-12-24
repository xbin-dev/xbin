// hack/ui-harness/passes/approvalunseen.js — an approval never arms unseen (D302; agent-armed.js settled()).
// Found by the batch's security review, whose proof this pass was: the 600 ms a widening control waits ran while
// nobody could see it — the dock closed, the window behind another — so the click that brought it back met a
// live Allow. Each part first does what the attack did and checks that NOTHING is allowed, then waits out the
// arming in view and checks that the same click, at the same spot, allows (so no part passes by missing the button).
//
//  [1] the foot's approval while the dock is CLOSED: none is drawn; the PAGE opens the dock
//      (xbin:agent-open-request) and a real click where Allow appears is not taken; 600 ms in view, it is.
//  [2] the same, the dock reopened by the person's own click on the shell's chip.
//  [6] the window loses the person's attention and gets it back: the click that brings it back is not taken.
//  [7] the Approvals panel covers the conversation for longer than the arming takes (D412): back at it, the foot's
//      approval is a new one — a click on it at once is not taken.
//  [3] a plan applied from the foot: ✕ (what Esc does) while it says it is closing closes it as applied — the
//      foot goes, the created tile is handed to the shell (D281).
//  [4] a narrow screen, where the dock is the whole page: the PAGE closes the dock (xbin:open-session), says
//      something waits, and opens it under the person's next tap — not taken.
//  [5] the sheet (the path older than D302), closed and reopened by the page the same way — not taken.
const { URL, sleep, login, checker, log } = require('../lib');
const { fakeDelegation } = require('./agentchrome');
const { openApprovals, closeApprovals } = require('./dockpanel');

const NOW = Date.now();
const iso = (ms) => new Date(NOW + ms).toISOString();
const A = 'a1d0c0000000000000000a01', B = 'b2d0c0000000000000000b02', P = 'c3d0c0000000000000000c03', C = 'd4d0c0000000000000000d04';
const callReq = (id, tile, what, x = {}) => ({ id, user: 'admin', agent: 'system/agent', kind: 'call', method: 'PUT', target: `/api/${tile}/note`, tile, contentType: 'application/json',
  body: JSON.stringify({ note: what }), bodyShown: 20 + what.length, bodySize: 20 + what.length, bodySha256: 'ab', summary: `Set the note to “${what}”, as you asked`,
  preview: { class: 'write', tile, level: 'write', standing: { call: `PUT to /note on ${tile}, whatever it sends, without asking again.`, tile: `Any create, change or delete in ${tile} that you could do yourself, without asking again.` } },
  state: 'pending', created: iso(-60000), expires: iso(86340000), ...x });
const planSet = (id, made) => ({ id, user: 'admin', agent: 'system/agent', plan: true, session: 'h1', title: 'A dice tool', state: 'proposed', created: iso(-30000), expires: iso(6 * 86400000), items: [
  { n: 1, kind: 'tile.create', args: {}, line: `Create the tile ${made} from the template Starter (starter) — yours`, before: { tile: null }, after: { tile: made }, beforeText: `nothing at ${made}`, afterText: 'a new tile, yours',
    effects: ['it starts with nothing bound'], why: 'The tool you asked for', applyOut: { path: made } },
] });

const PAGE = `<!doctype html><html><head><meta charset="utf-8"><style>body{margin:0;height:100vh;display:flex;flex-direction:column;font:14px system-ui;background:Canvas;color:CanvasText}main{flex:1;padding:12px}
#compose[hidden]{display:none}textarea{width:100%;box-sizing:border-box}</style></head><body><main><p>the agent's page</p></main>
<div id="compose"><textarea id="ta" rows="2"></textarea></div><script>
  window.got = []; window.last = null;
  window.say = (m) => { window.last = m; parent.postMessage({ type: 'xbin:agent-waits', ...m }, '*'); };
  addEventListener('message', (e) => { if (e.source !== parent || !e.data || e.data.type !== 'xbin:agent-docked') return; got.push(e.data);
    document.getElementById('compose').hidden = e.data.expanded; if (window.last) parent.postMessage({ type: 'xbin:agent-waits', ...window.last }, '*'); });
</script></body></html>`;

const DOCK = ['bx-shell', 'bx-agent-dock'];
const FOOT = [...DOCK, 'bx-agent-foot'];
const ALLOW = [...FOOT, 'bx-agent-approve', 'button[data-allow]'];
const APPLY = [...FOOT, 'bx-agent-changes', 'button[data-apply]'];
async function inShadow(page, parts, fn, arg) {
  const h = await page.evaluateHandle((ps) => ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document), parts);
  try { return await h.evaluate(fn, arg); } finally { await h.dispose(); }
}
const rectOf = (page, parts) => inShadow(page, parts, (el) => { if (!el) return null; const r = el.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; });
const attr = (page, parts, a) => inShadow(page, parts, (el, n) => (el ? el.getAttribute(n) : null), a);
const waitIn = (page, parts, timeout = 8000) => page.waitForFunction((ps) => !!ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document), parts, { timeout });
const armedAt = (page, parts, timeout = 6000) => page.waitForFunction((ps) => { const el = ps.reduce((r, p) => r && (r.shadowRoot || r).querySelector(p), document); return !!el && el.getAttribute('aria-disabled') === 'false'; }, parts, { timeout });
const dockShown = (page) => page.waitForFunction(() => { const d = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock'); return d && d.open && d.getBoundingClientRect().width > 0; }, null, { polling: 'raf', timeout: 8000 });
const dockHidden = (page) => page.waitForFunction(() => { const d = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock'); return d && !d.open && d.getBoundingClientRect().width === 0; }, null, { timeout: 8000 });

async function approvalUnseen(browser) {
  const { check, done } = checker('approval-unseen');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 860 } });
  try {
    const S = await fakeDelegation(ctx);
    S.requests = [callReq(A, 'apps/notes', 'hello'), callReq(B, 'apps/board', 'standup')];
    const sent = (re) => S.sent.filter((c) => c.top && re.test(`${c.m} ${c.p}`));
    const state = (id) => (S.requests.find((r) => r.id === id) || S.changesets.find((c) => c.id === id) || {}).state;
    await ctx.route('**/dock-page.html', (route) => route.fulfill({ contentType: 'text/html', body: PAGE }));
    await page.goto(`${URL}/`);
    await page.waitForSelector('bx-shell button.chip.agent');
    await page.click('bx-shell button.chip.agent');
    await page.waitForSelector('bx-shell bx-agent-dock[open] header');
    await page.evaluate(() => {
      const d = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock');
      d.show('chat'); d.page = '/dock-page.html';
      window.T = { opens: [], clicks: [] }; window.created = [];
      addEventListener('bx-agent-created', (e) => window.created.push(...e.detail.tiles));
      new MutationObserver(() => { if (d.open) window.T.opens.push(performance.now()); }).observe(d, { attributes: true, attributeFilter: ['open'] });
      addEventListener('click', (e) => window.T.clicks.push({ t: performance.now(), trusted: e.isTrusted, at: e.composedPath().slice(0, 3).map((x) => x.localName + (x.dataset && x.dataset.allow !== undefined ? '[data-allow]' : '')).join('<') }), true);
    });
    const fr = async () => { for (let i = 0; i < 100; i++) { const f = page.frames().find((x) => x.url().endsWith('/dock-page.html')); if (f && await f.evaluate(() => !!window.say).catch(() => false)) return f; await sleep(100); } throw new Error('the test page never loaded'); };
    const f = await fr();
    const say = (m) => f.evaluate((x) => window.say(x), m);

    // the layout of the expanded foot, learnt once while the dock is open (Allow is anchored to the dock's bottom right)
    await say({ ids: [A], busy: false, draft: false });
    await waitIn(page, ALLOW); await armedAt(page, ALLOW);
    const at = await rectOf(page, ALLOW);
    log(`[approvalUnseen] Allow sits at ${JSON.stringify(at)} in a 1280x860 window`);

    // ---- [1] the person closes the dock; the turn ends (or the page says so) while it is closed; the page opens the dock ----
    await page.click('bx-shell bx-agent-dock [data-close]');
    await dockHidden(page);
    await say({ ids: [], busy: true, draft: false }); // nothing waits: the foot's approval is gone
    await page.waitForFunction(() => !document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'));
    await say({ ids: [A], busy: false, draft: false }); // …and now one does, the dock still closed
    await waitIn(page, ALLOW, 1500).catch(() => {});
    await sleep(900);
    const hidden = { open: await page.evaluate(() => document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').open), foot: await attr(page, FOOT, 'state'), allow: await attr(page, ALLOW, 'aria-disabled'), w: ((await rectOf(page, ALLOW)) || { w: 0 }).w };
    check(!(hidden.open === false && hidden.foot === 'expanded' && hidden.allow === 'false' && hidden.w === 0),
      `[1] S3: an approval that expanded while the dock is closed must not be armed before anyone can see it — it is: ${JSON.stringify(hidden)}`);
    const before = sent(new RegExp(`${A}/approve$`)).length;
    await f.evaluate((a) => parent.postMessage({ type: 'xbin:agent-open-request', id: a }, '*'), A); // the PAGE opens the dock
    await dockShown(page);
    await page.mouse.click(at.x + at.w / 2, at.y + at.h / 2); // the person's click, already under way where Allow now is
    await sleep(400);
    const t1 = await page.evaluate(() => ({ open: window.T.opens[window.T.opens.length - 1], click: window.T.clicks[window.T.clicks.length - 1] }));
    const d1 = Math.round(t1.click.t - t1.open);
    check(!(sent(new RegExp(`${A}/approve$`)).length === before + 1 && state(A) === 'approved'),
      `[1] S3: the dock opened by the PAGE with an approval in its foot: a real click on Allow ${d1} ms after the dock appeared must allow nothing (arming is 600 ms) — it ALLOWED (${JSON.stringify(t1.click)}, state ${state(A)})`);
    check(t1.click.trusted && /data-allow/.test(t1.click.at), `[1] …and that click was the person's own, on Allow itself (${JSON.stringify(t1.click)})`);
    await armedAt(page, ALLOW);
    await page.mouse.click(at.x + at.w / 2, at.y + at.h / 2);
    for (let i = 0; i < 40 && state(A) !== 'approved'; i++) await sleep(50);
    check(state(A) === 'approved', `[1] once it has been in view for the arming time, the same click at the same spot allows (state ${state(A)})`);

    // ---- [2] the same, reopened by the person's own click on the shell's chip ----
    await page.click('bx-shell bx-agent-dock [data-close]').catch(() => {});
    await dockHidden(page);
    await say({ ids: [], busy: true, draft: false });
    await page.waitForFunction(() => !document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'));
    await say({ ids: [B], busy: false, draft: false });
    await waitIn(page, ALLOW, 1500).catch(() => {});
    await sleep(900);
    await page.click('bx-shell button.chip.agent');
    await dockShown(page);
    await page.mouse.click(at.x + at.w / 2, at.y + at.h / 2);
    await sleep(400);
    const t2 = await page.evaluate(() => ({ open: window.T.opens[window.T.opens.length - 1], click: window.T.clicks[window.T.clicks.length - 1] }));
    const d2 = Math.round(t2.click.t - t2.open);
    check(!(sent(new RegExp(`${B}/approve$`)).length === 1 && state(B) === 'approved'),
      `[2] S3: the dock reopened from the chip: a real click on Allow ${d2} ms after it appeared must allow nothing — it ALLOWED (state ${state(B)})`);

    // ---- [6] the person's attention leaves the window and comes back: the click that brings it back allows nothing ----
    // (headless Chromium always reports focus: the pass stands in for the window manager — hasFocus() and the window's own blur / focus)
    await armedAt(page, ALLOW);
    await page.evaluate(() => { window.__has = true; document.hasFocus = () => window.__has; });
    await page.evaluate(() => { window.__has = false; window.dispatchEvent(new Event('blur')); });
    await sleep(900); // (the arming time passes with the window behind another)
    await page.evaluate(() => { window.__has = true; window.dispatchEvent(new Event('focus')); });
    const back = await attr(page, ALLOW, 'aria-disabled');
    await page.mouse.click(at.x + at.w / 2, at.y + at.h / 2);
    await sleep(300);
    check(state(B) === 'pending', `[6] the window got the person's attention back: a click on Allow at once allows nothing (state ${state(B)})`);
    check(back === 'true', `[6] …and Allow says it waits again the moment they are back (aria-disabled ${back})`);
    await armedAt(page, ALLOW);
    await page.mouse.click(at.x + at.w / 2, at.y + at.h / 2);
    for (let i = 0; i < 40 && state(B) !== 'approved'; i++) await sleep(50);
    check(state(B) === 'approved', `[6] after the arming time with their attention here, the same click allows (state ${state(B)})`);
    await page.evaluate(() => { delete document.hasFocus; });

    // ---- [7] a view of the chrome's covers the conversation, and is left again ----
    S.requests.push(callReq(C, 'apps/mail', 'seven'));
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    await say({ ids: [C], busy: false, draft: false });
    await waitIn(page, ALLOW); await armedAt(page, ALLOW);
    const c7 = await rectOf(page, ALLOW);
    await openApprovals(page);
    await sleep(900); // (the arming time passes with the conversation covered)
    check(!(await rectOf(page, FOOT)), '[7] under the Approvals panel the foot is not there');
    await closeApprovals(page);
    await waitIn(page, ALLOW);
    await page.mouse.click(c7.x + c7.w / 2, c7.y + c7.h / 2);
    await sleep(300);
    check(state(C) === 'pending', `[7] back at the conversation: a click on Allow at once allows nothing (state ${state(C)})`);
    await armedAt(page, ALLOW);
    await page.mouse.click(c7.x + c7.w / 2, c7.y + c7.h / 2);
    for (let i = 0; i < 40 && state(C) !== 'approved'; i++) await sleep(50);
    check(state(C) === 'approved', `[7] …in view for the arming time, the same click allows (state ${state(C)})`);

    // ---- [3] a plan applied from the foot; Esc while "closing…" shows ----
    const made = 'apps/dice-unseen';
    S.changesets = [planSet(P, made)];
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    await say({ ids: [P], busy: false, draft: false });
    await waitIn(page, APPLY); await armedAt(page, APPLY);
    const ap = await rectOf(page, APPLY);
    await page.mouse.click(ap.x + ap.w / 2, ap.y + ap.h / 2);
    await waitIn(page, [...FOOT, 'bx-agent-changes', '[data-closing]']);
    await inShadow(page, [...FOOT, 'bx-agent-changes', 'button[data-close]'], (el) => el.click()); // ✕ (what Esc does)
    await sleep(4000);
    const stuck = { foot: await attr(page, FOOT, 'state'), closing: !!(await rectOf(page, [...FOOT, 'bx-agent-changes', '[data-closing]'])), created: await page.evaluate(() => window.created),
      composerHidden: await f.evaluate(() => document.getElementById('compose').hidden), done: !!(await rectOf(page, [...FOOT, 'bx-agent-changes', 'button[data-done]'])) };
    const tell = await rectOf(page, [...FOOT, '[data-foot-tell]']);
    if (tell) await page.mouse.click(tell.x + tell.w / 2, tell.y + tell.h / 2);
    await sleep(600);
    stuck.afterTell = await attr(page, FOOT, 'state');
    check(stuck.foot !== 'expanded' && !stuck.closing && stuck.created.includes(made) && !stuck.composerHidden,
      `[3] after Apply, ✕ / Esc while it says it is closing: the foot closes, the composer is back, and the created tile is handed on (${JSON.stringify(stuck)})`);
  } finally {
    await ctx.close();
  }
  await narrow(browser, check);
  done();
}

// ---- [4] a narrow screen (the dock is the whole page): the PAGE closes the dock, lets the approval arm unseen, and opens it ----
async function narrow(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 390, height: 800 } });
  try {
    const S = await fakeDelegation(ctx);
    S.requests = [callReq(A, 'apps/notes', 'hello')];
    const sent = (re) => S.sent.filter((c) => c.top && re.test(`${c.m} ${c.p}`));
    await ctx.route('**/dock-page.html', (route) => route.fulfill({ contentType: 'text/html', body: PAGE }));
    await page.goto(`${URL}/`);
    await page.waitForSelector('bx-shell button.chip.agent');
    await page.click('bx-shell button.chip.agent');
    await page.waitForSelector('bx-shell bx-agent-dock[open] header');
    const full = await page.evaluate(() => {
      const d = document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock');
      d.show('chat'); d.page = '/dock-page.html';
      window.T = { opens: [], closes: [], clicks: [] };
      new MutationObserver(() => { (d.open ? window.T.opens : window.T.closes).push(performance.now()); }).observe(d, { attributes: true, attributeFilter: ['open'] });
      addEventListener('click', (e) => window.T.clicks.push({ t: performance.now(), trusted: e.isTrusted, at: e.composedPath().slice(0, 2).map((x) => x.localName + (x.dataset && x.dataset.allow !== undefined ? '[data-allow]' : '')).join('<') }), true);
      return d.full;
    });
    let f = null;
    for (let i = 0; i < 100 && !f; i++) { const x = page.frames().find((y) => y.url().endsWith('/dock-page.html')); if (x && await x.evaluate(() => !!window.say).catch(() => false)) f = x; else await sleep(100); }
    const say = (m) => f.evaluate((x) => window.say(x), m);
    await say({ ids: [A], busy: false, draft: false });
    await waitIn(page, ALLOW); await armedAt(page, ALLOW);
    const at = await rectOf(page, ALLOW);
    await say({ ids: [], busy: true, draft: false });
    await page.waitForFunction(() => !document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'));
    // the page, by itself: close the dock (the shell closes a full-page dock when the page asks for a session's tile) …
    const clicksBefore = await page.evaluate(() => window.T.clicks.length);
    await f.evaluate(() => parent.postMessage({ type: 'xbin:open-session', session: 'zz', tile: 'apps/notes' }, '*'));
    await dockHidden(page);
    // … say that something waits and the turn ended, wait out the arming unseen …
    await say({ ids: [A], busy: false, draft: false });
    await waitIn(page, ALLOW, 1500).catch(() => {});
    await sleep(900);
    const armedHidden = await attr(page, ALLOW, 'aria-disabled');
    // … and open the dock under the person's next tap
    await f.evaluate((a) => parent.postMessage({ type: 'xbin:agent-open-request', id: a }, '*'), A);
    await dockShown(page);
    await page.mouse.click(at.x + at.w / 2, at.y + at.h / 2);
    await sleep(400);
    const t = await page.evaluate(() => ({ open: window.T.opens[window.T.opens.length - 1], close: window.T.closes[window.T.closes.length - 1], clicks: window.T.clicks }));
    const last = t.clicks[t.clicks.length - 1];
    check(!(full && sent(new RegExp(`${A}/approve$`)).length === 1 && S.requests[0].state === 'approved'),
      `[4] narrow (dock full: ${full}): with NO click of the person's between (${t.clicks.length - clicksBefore - 1} besides the tap), the page closed the dock (xbin:open-session), the approval armed unseen (aria-disabled ${armedHidden}), the page opened the dock (xbin:agent-open-request) and a tap ${Math.round(last.t - t.open)} ms after it appeared must allow nothing — it ALLOWED (${JSON.stringify(last)}, state ${S.requests[0].state})`);
    // ---- [5] the OLD path, for comparison: the sheet (an id the page did not list as waiting here) ----
    S.requests.push(callReq(B, 'apps/board', 'standup'));
    await page.evaluate(() => import('/vendor/agent-chrome-store.js').then((m) => m.agentStore().refresh()));
    await say({ ids: [], busy: true, draft: false });
    await sleep(300);
    const SHEET_ALLOW = [...DOCK, '.over', 'bx-agent-approve', 'button[data-allow]'];
    await f.evaluate((b) => parent.postMessage({ type: 'xbin:agent-open-request', id: b }, '*'), B); // the sheet
    await waitIn(page, SHEET_ALLOW); await armedAt(page, SHEET_ALLOW);
    const sat = await rectOf(page, SHEET_ALLOW);
    await page.keyboard.press('Escape'); // (the layout is learnt; the sheet is closed again)
    await page.waitForFunction(() => !document.querySelector('bx-shell').shadowRoot.querySelector('bx-agent-dock').shadowRoot.querySelector('.over'));
    await f.evaluate((b) => { parent.postMessage({ type: 'xbin:agent-open-request', id: b }, '*'); parent.postMessage({ type: 'xbin:open-session', session: 'zz', tile: 'apps/notes' }, '*'); }, B);
    await dockHidden(page);
    await waitIn(page, SHEET_ALLOW);
    await sleep(900);
    const sheetHidden = await attr(page, SHEET_ALLOW, 'aria-disabled');
    await f.evaluate(() => parent.postMessage({ type: 'xbin:agent-open', view: 'activity' }, '*')); // opens the dock, the sheet untouched
    await dockShown(page);
    await page.mouse.click(sat.x + sat.w / 2, sat.y + sat.h / 2);
    await sleep(400);
    const t5 = await page.evaluate(() => ({ open: window.T.opens[window.T.opens.length - 1], click: window.T.clicks[window.T.clicks.length - 1] }));
    check(!(sent(new RegExp(`${B}/approve$`)).length === 1),
      `[5] narrow, the sheet (the path that existed before D302): closed by the page while its sheet was up (armed unseen: aria-disabled ${sheetHidden}), reopened by xbin:agent-open {view}: a tap ${Math.round(t5.click.t - t5.open)} ms after it appeared must allow nothing — it ALLOWED (${JSON.stringify(t5.click)}, state ${S.requests[1].state})`);
  } finally {
    await ctx.close();
  }
}

module.exports = { approvalUnseen };

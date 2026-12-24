// hack/ui-harness/passes/wsagentpage.js — the workspace agent's own page
// (builtin-templates/agent/ws/page.js; docs/workspace-agent.md §The agent's
// page) inside xbin's dock, against the REAL sealed component xbin/wsagent:
// one backend per person, the scripted model (hack/fakeopenai's "ws:"
// script, the message itself carries the tool calls), nothing intercepted.
//
// It needs sandboxes — the agent is a partition per person — so it SKIPs
// without HARNESS_ISOLATE=1, said so:
//   HARNESS_ISOLATE=1 hack/ui-harness/run.sh --keep wsAgentPage
// The first open compiles the agent's backend from the checkout (a --dev
// xbind): the pass waits for the page, however long that is.
//
// It asserts, as the admin at /xbin/agent: the session switcher (Main
// first, never archived; New session…); a new session's empty state and
// starters (a starter fills the message box, sends nothing); the scope chip
// and its panel (xbind's connection line, the totals, the tree with the
// tiles' names from xbind itself, the model; a tile left out and applied);
// a scripted turn — the plan, tool cards, a refusal of a tile outside the
// scope, a request card in place of the call that filed it, then its
// outcome once the person allowed it in xbin's sheet; the notebook (the
// agent's page, the person's own: add, edit, delete); the page's paused
// banner (where the page stays in view: in the dock xbin's paused state
// replaces it); and archiving. Screenshots: out/wsagent-page-*.png, dark and
// light, at 1280 and at 430 px. A notification's link to a conversation
// (/xbin/agent#c=<id>, D347) shows it in the dock's page; one that is gone
// opens the switcher saying so.
//
// And (earlierCards) a long conversation opened anew, as the owner met it:
// in a session of its own two plans proposed in one turn and decided by the
// person — one applied in full, one in part (its second tile made by hand
// meanwhile, so that line fails) —, then turns enough that the session holds
// more than the page's first 50 messages after them; the page reloaded: no
// decided card at the bottom (in the tail, or in the newest turn), none
// drawn while "load earlier" is offered; loaded earlier, each at the end of
// the turn that filed it; Dismiss on the partly applied one (one click, its
// failure mark gone, the record kept), and after another reload still
// dismissed. Then (D322) the page's own /compact: the session compacted while
// the page is open, the earlier turns stay on it — the first request among
// them —, dimmed; the line says what it means and folds the summary the agent
// works from. Screenshots out/wsagent-cards-*.png and wsagent-keepturns-*.png,
// dark and light (copied to $WS_CARDS_SHOTS when set).
//
// The helpers at the end are shared with the agentChrome pass's real-holder
// section.
const path = require('path');
const { URL, OUT, fs, login, shot, checker, log, sleep } = require('../lib');

const AGENT = 'xbin/wsagent';
const NOTE = 'apps/wsnote'; // a note with a backend, in no org: what the scripted agent reads and changes
const WS = process.env.WS || '';
const FAKE = process.env.FAKEOPENAI_ADDR || '';
const MODEL = 'fake/fake-chat';
const DOCK = 'bx-agent-dock';
const SHEET = `${DOCK} bx-agent-approve`;
const TA = 'bx-chat-composer textarea';

// the note tile's backend: one note, and who wrote it (the person, and their agent when the call is its)
const NOTE_GO = `// The UI harness's note tile (hack/ui-harness/passes/wsagentpage.js): one note, and who wrote it.
package main

import (
	"fmt"
	"io"
	"net/http"
	"sync"

	xbin "github.com/xbin-dev/xbin/sdk"
)

func main() {
	var mu sync.Mutex
	note, by, writes := "first", "nobody", 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /note", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(w, "note=%s writes=%d last write by %s", note, writes, by)
	})
	mux.HandleFunc("PUT /note", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c := xbin.Caller(r)
		mu.Lock()
		defer mu.Unlock()
		note, by = string(b), fmt.Sprintf("user=%s agent=%s", c.User, c.Agent)
		writes++
		fmt.Fprintf(w, "written by %s", by)
	})
	xbin.Serve(mux)
}
`;

// ---- shared with agentChrome's real-holder section ------------------------------------------

async function until(fn, label, timeout = 15000, every = 200) {
  const deadline = Date.now() + timeout;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > deadline) throw new Error(`timed out: ${label}`);
    await sleep(every);
  }
}

/** caller(ctx): the person's own session over HTTP — call(method, path, body) → {status, data, text}; path under /api/xbin unless it starts /api/. */
function caller(ctx) {
  return async (method, p, data) => {
    const r = await ctx.request.fetch(`${URL}${p.startsWith('/api/') ? p : `/api/xbin${p}`}`, { method, ...(data !== undefined ? { data } : {}), failOnStatusCode: false, timeout: 300000 });
    const text = await r.text();
    let json = null;
    try { json = JSON.parse(text); } catch { /* not JSON */ }
    return { status: r.status(), data: json, text };
  };
}

/** why the real holder can't be driven here ('' when it can). */
function noHolder() {
  if (!process.env.HARNESS_ISOLATE) return 'no sandboxes (HARNESS_ISOLATE=1): a person\'s workspace agent is a partition of xbin/wsagent';
  if (!FAKE) return 'no FAKEOPENAI_ADDR: the scripted model the agent runs on';
  if (!WS) return 'no WS: the note tile is written into the workspace';
  return '';
}

/** connectModel(call): the LLM connector's one upstream is hack/fakeopenai, the default model its fake-chat (an admin's call). */
async function connectModel(call) {
  const llm = (await call('GET', '/llm')).data || {};
  if (llm.configured && llm.defaults && llm.defaults.model === MODEL) return;
  const a = await call('PUT', '/llm/upstreams/fake', { baseURL: `http://${FAKE}/v1`, key: 'sk-fake-UIHARNESS-0000' });
  const b = await call('PUT', '/llm/config', { defaults: { model: MODEL } });
  if (a.status !== 200 || b.status !== 200) throw new Error(`connecting the scripted model: ${a.status} ${a.text.slice(0, 200)} / ${b.status} ${b.text.slice(0, 200)}`);
}

/** agentOn(call): workspace agents on, the admin has one, not paused — by the API (the agentChrome pass does it by the chrome's own buttons, on a fresh workspace). → the state. */
/** shipped(call): the component this xbind ships as the agent — the workspace switch's own read says it to an admin, given an agent
 *  or not (the state's `agent` is there only for a person who was given one: administering it isn't having one). '' when none. */
async function shipped(call) {
  const ws = (await call('GET', '/delegate/workspace')).data || {};
  return ws.agent || ((await call('GET', '/delegate/state')).data || {}).agent || '';
}

/** snapshot(call, tile): what an admin may change of a system component (AGENT by default) — its own access entries and, when it
 *  is the agent this xbind ships, the workspace switch, whether everyone was given one, and the admin's pause. For putBack. */
async function snapshot(call, tile = AGENT) {
  const acc = (await call('GET', `/access?tile=${encodeURIComponent(tile)}`)).data || {};
  const snap = { tile, entries: (acc.entries || []).filter((e) => e.source === 'exact').map(({ kind, id, level }) => ({ kind, id, level })) };
  const ws = (await call('GET', '/delegate/workspace')).data || {};
  if (ws.agent !== tile) return snap;
  const st = (await call('GET', '/delegate/state')).data || {};
  return { ...snap, agent: true, enabled: !!ws.enabled, everyone: !!(ws.who && ws.who.everyone), paused: !!st.paused };
}

/** putBack(call, want): make the component's state what snapshot read (or what want says, e.g. nobody given it). → what failed. */
async function putBack(call, want) {
  const bad = [];
  const put = async (p, body) => { const r = await call('PUT', p, body); if (r.status >= 300) bad.push(`PUT ${p} ${JSON.stringify(body)}: ${r.status} ${r.text.slice(0, 160)}`); };
  const now = await snapshot(call, want.tile);
  if (want.agent && now.paused !== want.paused) await put('/delegate/state', { paused: want.paused });
  const key = (e) => `${e.kind}:${e.id}`;
  const wanted = new Map(want.entries.map((e) => [key(e), e]));
  for (const e of now.entries) if (!wanted.has(key(e))) await put('/access', { tile: want.tile, kind: e.kind, id: e.id, level: '' });
  for (const e of want.entries) if ((now.entries.find((n) => key(n) === key(e)) || {}).level !== e.level) await put('/access', { tile: want.tile, kind: e.kind, id: e.id, level: e.level });
  if (want.agent && now.everyone !== want.everyone) await put('/delegate/workspace', { who: want.everyone ? 'everyone' : 'chosen' });
  if (want.agent && now.enabled !== want.enabled) await put('/delegate/workspace', { enabled: want.enabled });
  const after = await snapshot(call, want.tile);
  const same = (a) => JSON.stringify({ ...a, entries: [...a.entries].sort((x, y) => key(x).localeCompare(key(y))) });
  if (same(after) !== same(want)) bad.push(`now ${same(after)}, want ${same(want)}`);
  return bad;
}

/** putBackChecked(browser, found, check): putBack in an admin session of its own (the pass's may be closed), checked. */
async function putBackChecked(browser, found, check) {
  const K = await login(browser, 'admin', 'admin');
  try {
    const bad = await putBack(caller(K.ctx), found);
    check(bad.length === 0, `${found.tile}: what the pass changed is put back as it found it (${bad.join(' | ') || JSON.stringify(found)})`);
  } finally { await K.ctx.close(); }
}

async function agentOn(call) {
  let st = (await call('GET', '/delegate/state')).data || {};
  if (!st.workspace) await call('PUT', '/delegate/workspace', { enabled: true });
  st = (await call('GET', '/delegate/state')).data || {};
  if (st.access === false || (st.who && !st.who.chosen)) await call('PUT', '/delegate/workspace', { who: 'me' });
  if (st.paused) await call('PUT', '/delegate/state', { paused: false });
  return (await call('GET', '/delegate/state')).data || {};
}

/** noteTile(call): apps/wsnote is there and answers (made once: a Go tile, compiled in its sandbox). → its GET /note. */
async function noteTile(call) {
  const read = async () => { const r = await call('GET', `/api/${NOTE}/note`); return r.status === 200 && /^note=/.test(r.text) ? r.text : ''; };
  let now = await read();
  if (now) return now;
  const dir = path.join(WS, NOTE);
  if (!fs.existsSync(dir)) {
    const r = await call('POST', '/create', { path: NOTE, runtime: 'go', title: 'Agent note' });
    if (r.status !== 200) throw new Error(`creating ${NOTE}: ${r.status} ${r.text.slice(0, 200)}`);
  }
  fs.mkdirSync(path.join(dir, 'backend'), { recursive: true });
  fs.writeFileSync(path.join(dir, 'backend', 'main.go'), NOTE_GO);
  now = await until(read, `${NOTE} answers GET /note (its backend compiles in its sandbox)`, 240000, 1000);
  return now;
}

/** settle what earlier runs left waiting, so counts start at none: the person denies and rejects (their own session). */
async function nothingWaits(call) {
  for (const r of ((await call('GET', '/delegate/requests')).data || {}).requests || []) if (r.state === 'pending') await call('POST', `/delegate/requests/${r.id}/deny`, {});
  for (const c of ((await call('GET', '/delegate/changesets')).data || {}).changesets || []) if (c.state === 'proposed') await call('POST', `/delegate/changesets/${c.id}/reject`, {});
  await until(async () => { const s = (await call('GET', '/delegate/state')).data || {}; return !s.pendingRequests && !s.openChangeSets; }, 'nothing waits for the person');
}

/**
 * agentFrame(page, dock): the Frame of the agent's own page in the dock's
 * iframe, booted (a session in view). The first one compiles the backend:
 * the wait is long, and polled.
 */
async function agentFrame(page, dock = DOCK, timeout = 600000) {
  const el = await page.waitForSelector(`${dock} iframe`, { state: 'attached', timeout: 60000 });
  const f = await el.contentFrame();
  await f.waitForFunction(() => !!(globalThis.wsAgentPage && globalThis.wsAgentPage.testApi().sel != null), null, { timeout, polling: 250 });
  await f.waitForSelector('.wsp-main[aria-busy="false"]', { timeout: 60000 });
  return f;
}

const api = (f) => f.evaluate(() => globalThis.wsAgentPage.testApi());
const text = (f, sel) => f.textContent(sel).then((t) => (t || '').replace(/\s+/g, ' ').trim());
const doneKeys = (f) => f.$$eval('.wsp-main .bxc-row[data-kind="assistant"]', (els) => els.filter((e) => /^\s*Done: /.test(e.textContent)).map((e) => e.dataset.k));

/** say(f, script): type a message into the page's own box and send it; → the scripted model's "Done: …" answer once the turn ended. */
/** PENDING: how the scripted model answers a tool result that says a request waits for the person (hack/fakeopenai wsPendingWords). */
const PENDING = /That needs your approval\. Nothing has run yet\./;

async function say(f, message, timeout = 90000) {
  await aside(f);
  const before = await doneKeys(f);
  await f.fill(TA, message);
  await f.press(TA, 'Enter');
  const h = await f.waitForFunction((seen) => { const e = [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].find((x) => /^\s*Done: /.test(x.textContent) && !seen.includes(x.dataset.k));
    return e ? e.textContent.replace(/\s+/g, ' ').trim() : null; }, before, { timeout, polling: 100 });
  return h.jsonValue();
}

/**
 * aside(f): where xbin's chrome shows an approval in the composer's place (D302: the dock's foot), the person sets it
 * aside to decide later — its "Close — decide later", what Esc does — one after the other until the page's own box is
 * back. Nothing is decided and what waits keeps waiting. Not "Or tell your agent what to do instead…": a message sent
 * after that withdraws what waited (D335; approvalDock drives it). Nothing when the box is there.
 *
 * An item leaves the foot by itself whenever it is decided or withdrawn elsewhere, so its close is clicked in the page
 * in the same task that finds the foot still showing it (footStep) — never a click aimed at what the foot showed a
 * step earlier: that one waited 30 s for a close that was not coming (approvalsUx, 2026-12-18: a plan the pass had
 * rejected a moment before), or would land on the next one's. o.read(id): a test's seam between the read and the
 * click (approvalDock [real] forces that order with it).
 */
async function aside(f, o = {}) {
  const page = f.page();
  for (let i = 0; i < 16 && await f.$('.wsp-compose[hidden]'); i++) {
    const id = await page.evaluate(footStep, {});
    if (!id) break; // (nothing in the input's place any more: the box is on its way back)
    if (o.read) await o.read(id);
    // its close, clicked only while the foot shows it — 'gone': it left by itself; polled while it loads (no close yet)
    const did = await (await page.waitForFunction(footStep, { id, close: true }, { timeout: 30000, polling: 50 })).jsonValue();
    if (did === 'closed') await page.waitForFunction(footStep, { id, left: true }, { timeout: 10000, polling: 50 });
  }
  await f.waitForSelector('.wsp-compose:not([hidden])', { timeout: 10000 });
}
/**
 * footStep(a), in the page, one task: the id the dock's foot shows in the input's place ('' none), through every
 * shadow root. a.close: that id still shown — its approval's close clicked ('closed'), or false while it loads; else
 * 'gone'. a.left: true once the foot no longer shows a.id.
 */
function footStep(a) {
  const deep = (root) => { const hit = root.querySelector('bx-agent-foot'); if (hit) return hit; for (const el of root.querySelectorAll('*')) if (el.shadowRoot) { const x = deep(el.shadowRoot); if (x) return x; } return null; };
  const ft = deep(document);
  const id = ft && ft.getAttribute('state') === 'expanded' && ft.item ? String(ft.item.id) : '';
  if (a.left) return id !== a.id;
  if (!a.close) return id;
  if (id !== a.id) return 'gone';
  const ap = ft.shadowRoot && ft.shadowRoot.querySelector(`[data-foot-expanded][data-id="${CSS.escape(id)}"] > :is(bx-agent-approve, bx-agent-changes)`);
  const x = ap && ap.shadowRoot && ap.shadowRoot.querySelector('[data-close]');
  if (!x) return false;
  x.click();
  return 'closed';
}

/** armed(page, sel…): wait until a chrome button takes a click (aria-disabled false) — through the shadow roots named, and any
 *  between them: the approval is the dock's own sheet, or in the dock's foot where the input is (D302: bx-agent-foot). */
const armed = (page, parts) => page.waitForFunction((s) => {
  const deep = (root, sel) => { const hit = root.querySelector(sel); if (hit) return hit; for (const el of root.querySelectorAll('*')) if (el.shadowRoot) { const x = deep(el.shadowRoot, sel); if (x) return x; } return null; };
  const el = s.reduce((r, p) => r && deep(r.shadowRoot || r, p), document); return el && el.getAttribute('aria-disabled') === 'false'; }, parts, { timeout: 8000 });

/** pickMain(f): the session in view is Main (the switcher's first row). */
async function pickMain(f) {
  await f.click('.wsp-sess');
  await f.waitForSelector('.wsp-sessions .wsp-srow');
  await f.click('.wsp-sessions .wsp-slist .wsp-srow:first-child .wsp-sbtn');
  await f.waitForFunction(() => { const t = globalThis.wsAgentPage.testApi(); return t.pop === '' && t.sel === t.sessions[0]; });
  await f.waitForSelector('.wsp-main[aria-busy="false"]');
}

/** openTerminal(page, tile): a terminal of the page's person on tile, as a tab opens one (/ws/term) — the socket closed
 *  once its session frame came: the session stays open. → its id. */
async function openTerminal(page, tile) {
  return page.evaluate(async (t) => {
    const ws = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/ws/term?cwd=${encodeURIComponent(t)}`);
    try {
      return await new Promise((res, rej) => {
        const timer = setTimeout(() => rej(new Error('no session frame from /ws/term')), 60000);
        ws.onmessage = (e) => { if (typeof e.data !== 'string') return; try { const m = JSON.parse(e.data); if (m.op === 'session' && m.id) { clearTimeout(timer); res(m.id); } } catch { /* not JSON */ } };
        ws.onerror = () => { clearTimeout(timer); rej(new Error('/ws/term refused the socket')); };
      });
    } finally { ws.close(); }
  }, tile);
}

/**
 * sessionsAndEnd: D321 against the real holder — a terminal the person opened is in the agent's listing as theirs,
 * with the count against their limit; the agent can't end it on its own: session_end files ONE request, which xbin's
 * sheet draws as a line per session, ticked; Allow ends exactly that terminal (gone from xbind's directory, the count
 * one less), and the request's card says so. (A tile agent the agent started can't run in this instance — the scripted
 * coding agent is a host path a tile's sandbox can't reach, as agentTab — so ending its own is the Go tests'.)
 */
async function sessionsAndEnd({ check, page, f, call, wsCall, sid }) {
  const tid = await openTerminal(page, NOTE);
  const mine = async () => ((await call('GET', '/term/sessions')).data || []).map((x) => x.id);
  check((await mine()).includes(tid), `a terminal of the person's on ${NOTE} is open (${tid})`);
  const toolText = async (name) => {
    const msgs = ((await wsCall('GET', `/runs/${sid}/view`)).data || {}).messages || [];
    const m = msgs.filter((x) => x.role === 'tool' && x.name === name).pop();
    return m ? String(m.content || '') : '';
  };
  const listed = await say(f, 'What is open?\nws: sessions {}');
  const list0 = await toolText('sessions');
  const n0 = Number((/^(\d+) of (\d+) sessions open/.exec(list0) || [])[1] || -1);
  check(/^Done: \d+ of 32 sessions open for your person/.test(listed) && n0 >= 1, `the agent's listing says how many are open against the limit (${listed.slice(0, 120)})`);
  const row = list0.split('\n').find((l) => l.includes(tid)) || '';
  check(row.startsWith(`- ${tid}: terminal, your person's own`) && row.includes('last input or output') && !/working|idle/.test(row),
    `…and names the person's terminal as theirs, its last input or output, never what is in it nor whether it works (${row.slice(0, 160)})`);
  const ended = await say(f, `End my terminal.\nws: session_end {"sessions":["${tid}"],"why":"An old terminal of yours holds a slot."}`);
  check(/one request asks them/.test(ended) && (await mine()).includes(tid), `session_end of the person's terminal files one request and ends nothing (${ended.slice(0, 160)})`);
  const reqs = ((await call('GET', '/delegate/requests')).data || {}).requests || [];
  const req = reqs.find((r) => r.kind === 'end');
  check(!!req && req.state === 'pending' && JSON.stringify(((req.preview || {}).end || {}).sessions || []).includes(tid), `xbind keeps it as an end of that terminal, pending (${req && req.id})`);
  await f.waitForSelector(`.wsc-req[data-ref="${req.id}"][data-state="pending"] [data-marker]`, { timeout: 30000 });
  await f.click(`.wsc-req[data-ref="${req.id}"][data-state="pending"] [data-marker]`);
  await page.waitForSelector(`${SHEET} [role="dialog"][data-kind="end"]`);
  const sheet = await page.evaluate(() => { // (through the shadow roots: the sheet is the dock's own, or in its foot where the input is — D302)
    const deep = (root, sel) => { const hit = root.querySelector(sel); if (hit) return hit; for (const el of root.querySelectorAll('*')) if (el.shadowRoot) { const x = deep(el.shadowRoot, sel); if (x) return x; } return null; };
    const host = deep(document, 'bx-agent-approve'); const r = host.shadowRoot || host; const d = r.querySelector('[role="dialog"]');
    return { text: d.textContent.replace(/\s+/g, ' ').trim(), rows: [...r.querySelectorAll('[data-end]')].map((l) => [l.dataset.end, l.querySelector('input').checked]),
      allow: (r.querySelector('button[data-allow]') || {}).textContent }; });
  check(sheet.rows.length === 1 && sheet.rows[0][0] === tid && sheet.rows[0][1] === true && /Your agent wants to end one of your sessions/.test(sheet.text) && /Terminal/.test(sheet.text) && sheet.text.includes(NOTE)
    && /An old terminal of yours holds a slot/.test(sheet.text) && (sheet.allow || '').trim() === 'End 1 session', `xbin's sheet: a line per session, ticked, the agent's words quoted, Allow says what it ends (${JSON.stringify(sheet.rows)}; ${sheet.text.slice(0, 160)})`);
  await shot(page, 'wsagent-page-end-sessions', { fullPage: false });
  await armed(page, ['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
  await page.click(`${SHEET} button[data-allow]`);
  await f.waitForSelector(`.wsc-req[data-ref="${req.id}"][data-state="used"]`, { timeout: 30000 });
  await until(async () => !(await mine()).includes(tid), 'the terminal leaves xbind\'s directory', 30000);
  check(!(await mine()).includes(tid), 'approved: the terminal is gone from xbind\'s directory');
  const after = (((await wsCall('GET', `/ws/sessions/${sid}/cards`)).data || {}).requests || []).find((r) => r.ref === req.id) || {};
  check(after.state === 'used' && /ended: /.test(after.outcome || '') && (after.outcome || '').includes(tid), `the request's card: what the person's approval ended (${(after.outcome || '').slice(0, 160)})`);
  await say(f, 'And now?\nws: sessions {}');
  const n1 = Number((/^(\d+) of (\d+) sessions open/.exec(await toolText('sessions')) || [])[1] || -1);
  check(n1 === n0 - 1, `the count against the limit is one less (${n0} → ${n1})`);
}

// ---- the pass -----------------------------------------------------------------------------------

async function wsAgentPage(browser) {
  const { check, skip, done } = checker('wsagent-page');
  const why = noHolder();
  if (why) { skip(`the workspace agent's page against the real holder: ${why}`); done(); return; }
  const stamp = Date.now().toString(36);
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const call = caller(ctx);
  const ships = await shipped(call);
  if (ships !== AGENT) { skip(`the workspace agent's page: this xbind ships no ${AGENT} (GET /delegate/workspace says agent ${JSON.stringify(ships)})`); await ctx.close(); done(); return; }
  const found = await snapshot(call); // put back at the end, however the pass ends: no pass depends on another's leftovers
  try {
    await drive(browser, { check, ctx, page, call, stamp });
    await earlierCards(browser, { check, stamp });
  } finally {
    await putBackChecked(browser, found, check);
  }
  done();
}

async function drive(browser, { check, ctx, page, call, stamp }) {
  await connectModel(call);
  await agentOn(call);
  await nothingWaits(call);
  const note0 = await noteTile(call);
  log(`wsAgentPage: ${NOTE} says ${note0}`);

  await page.goto(`${URL}/xbin/agent`);
  await page.waitForSelector(`${DOCK} header`);
  const t0 = Date.now();
  let f = await agentFrame(page);
  log(`wsAgentPage: the agent's page was up ${Math.round((Date.now() - t0) / 1000)} s after the dock`);
  const wsCall = (m, p, d) => call(m, `/api/${AGENT}${p}`, d);

  // ---- the session switcher: Main first, never archived; a new session ----
  await pickMain(f);
  const sessions0 = ((await wsCall('GET', '/ws/sessions')).data || {}).sessions || [];
  check(sessions0.length > 0 && sessions0[0].main === true && (await text(f, '.wsp-sess .nm')) === sessions0[0].name, `the session in view is Main, the backend's first (${await text(f, '.wsp-sess .nm')})`);
  // a tip's Learn more in the agent's page: the dock opens the docs page in a tab, for the person's click in its frame (D414)
  await f.evaluate(() => { const b = document.body.appendChild(document.createElement('button')); b.id = 'docs-probe'; b.style.cssText = 'position:fixed;top:200px;left:0;z-index:999'; b.textContent = 'docs'; b.onclick = () => window.xbin.openDocs('/docs/workspace-agent.md#scope'); });
  const opened = page.context().waitForEvent('page', { timeout: 10000 }).catch(() => null);
  await f.click('#docs-probe');
  const docsTab = await opened;
  check(!!docsTab && new globalThis.URL(docsTab.url()).pathname === '/docs/workspace-agent.md', `xbin.openDocs from the agent's page: the docs page in a tab of its own (${docsTab && docsTab.url()})`);
  await docsTab?.close(); await f.evaluate(() => document.getElementById('docs-probe').remove());
  await f.click('.wsp-sess');
  await f.waitForSelector('.wsp-sessions .wsp-srow');
  const rows = await f.$$eval('.wsp-sessions .wsp-slist:not(.wsp-older .wsp-slist) .wsp-srow', (els) => els.map((e) => [e.dataset.session, e.getAttribute('aria-selected'), e.textContent.replace(/\s+/g, ' ').trim()]));
  check(rows.length >= 1 && rows[0][0] === String(sessions0[0].id) && rows[0][1] === 'true' && /fake-chat/.test(rows[0][2]),
    `the switcher lists Main first, with its scope and model (${rows[0] && rows[0][2]})`);
  const archiveMain = await f.$eval('.wsp-sessions .wsp-sacts button:nth-of-type(3)', (b) => [b.textContent.trim(), b.disabled, b.dataset.tip || ""]);
  check(archiveMain[0] === 'Archive' && archiveMain[1] === true && /Main is always here/.test(archiveMain[2]), `Main can't be archived (${JSON.stringify(archiveMain)})`);
  await shot(page, 'wsagent-page-sessions', { fullPage: false });
  await f.click('.wsp-sessions .wsp-sacts button:first-child'); // New session…
  await f.waitForFunction((n) => { const t = globalThis.wsAgentPage.testApi(); return t.sessions.length === n + 1 && t.sel === t.sessions[t.sessions.length - 1] && t.pop === ''; }, sessions0.length);
  await f.waitForSelector('.wsp-empty h2');
  const sid = (await api(f)).sel;
  check((await text(f, '.wsp-sess .nm')) === 'New session' && sid !== sessions0[0].id, `New session… starts one and shows it (${await text(f, '.wsp-sess .nm')})`);
  // a notification's link to a conversation (xbin/agent#c=<id>, D347): /xbin/agent hands it to the dock, which tells
  // this page — it shows that conversation; one that is gone opens the switcher saying so; then back to the new one
  const toConv = async (id) => { await page.evaluate((x) => { location.hash = `#c=${x}`; }, id); };
  await toConv(sessions0[0].id);
  const onMain = await f.waitForFunction((m) => globalThis.wsAgentPage.testApi().sel === m, sessions0[0].id, { timeout: 15000, polling: 100 }).then(() => true, () => false);
  check(onMain, `a notification's link to Main (#c=${sessions0[0].id}): the page in the dock shows it (${(await api(f)).sel})`);
  await toConv('999999999');
  const gone = await f.waitForFunction(() => { const t = globalThis.wsAgentPage.testApi(); return t.pop === 'sessions' && /gone/.test(t.sessionsErr || ''); }, null, { timeout: 15000, polling: 100 }).then(() => true, () => false);
  check(gone && (await api(f)).sel === sessions0[0].id, `…one that is gone: the switcher says so, the page stays (${JSON.stringify(await api(f)).slice(0, 160)})`);
  await f.press('body', 'Escape');
  await toConv(sid);
  await f.waitForFunction((x) => { const t = globalThis.wsAgentPage.testApi(); return t.sel === x && t.pop === ''; }, sid, { timeout: 15000, polling: 100 });
  await f.waitForSelector('.wsp-empty h2');

  // ---- the empty state and its starters ----
  const empty = (await wsCall('GET', `/ws/empty?session=${sid}`)).data || {};
  const es = await f.evaluate(() => ({ h: document.querySelector('.wsp-empty h2').textContent, lists: document.querySelectorAll('.wsp-empty .wsp-cols').length,
    starters: [...document.querySelectorAll('.wsp-starter')].map((b) => [b.dataset.kind, b.textContent.replace(/\s+/g, ' ').trim()]), hint: !!document.querySelector('.wsp-hint') }));
  check(es.h === empty.heading && !es.lists && !es.hint, `the empty state: the backend's heading, and nothing that explains (${JSON.stringify(es)})`);
  // what it can and can't do: the dock's ⋯ asks the page for it (D412)
  await page.click(`${DOCK} [data-menu]`);
  await page.click(`${DOCK} .menu [data-view="can"]`);
  await f.waitForSelector('.wsp-whatcan .can li');
  const cc = await f.evaluate(() => [document.querySelectorAll('.wsp-whatcan .can li').length, document.querySelectorAll('.wsp-whatcan .cant li').length]);
  check(cc[0] === (empty.can || []).length && cc[0] >= 3 && cc[1] === (empty.cant || []).length && cc[1] >= 2, `⋯ → What can it do?: the backend's two lists (${cc.join(' / ')})`);
  await f.click('.wsp-whatcan button[aria-label="close"]');
  check(es.starters.length === (empty.starters || []).length && es.starters.length >= 1 && es.starters.every((s, i) => s[0] === empty.starters[i].kind && s[1].includes(empty.starters[i].text.slice(0, 20))),
    `…and starters from the person's own tiles (${es.starters.map((s) => s[0]).join(', ')})`);
  check((await f.getAttribute(TA, 'placeholder')) === empty.placeholder, `the message box asks for an outcome (${await f.getAttribute(TA, 'placeholder')})`);
  await shot(page, 'wsagent-page-empty', { fullPage: false });
  await f.click('.wsp-starter');
  await f.waitForFunction((sel) => document.querySelector(sel).value !== '', TA);
  await sleep(300); // (a negative: a starter must not send)
  const filled = await f.$eval(TA, (t) => t.value);
  const view0 = (await wsCall('GET', `/runs/${sid}/view`)).data || {};
  check(filled === empty.starters[0].text && (await f.$$('.wsp-main .bxc-user')).length === 0 && !JSON.stringify(view0.messages || []).includes(filled.slice(0, 24)), `a starter fills the message box and sends nothing (${filled.slice(0, 60)})`);
  await f.fill(TA, '');

  // ---- the scope, the model, the context: three controls (D412), a pop-over each ----
  const conn = (await wsCall('GET', `/ws/sessions/${sid}/connection`)).data || {};
  const counts = (conn.connection || {}).counts || {};
  const use = (k) => f.$eval(`[data-use="${k}"]`, (e) => ({ label: e.getAttribute('aria-label'), text: e.textContent.replace(/\s+/g, ' ').trim(), title: e.dataset.tipTitle, tip: e.dataset.tip, mark: !!e.querySelector('[data-mark]') })).catch(() => ({}));
  const uS = await use('scope'), uM = await use('model'), uC = await use('context');
  check(uS.label === `Scope: ${counts.tiles} tiles in ${counts.orgs} orgs connected` && uS.text === String(counts.tiles) && !uS.mark && uM.text === 'fake-chat' && uM.title === MODEL,
    `the scope: how many tiles; the model: its short name, the whole reference in its tip (${JSON.stringify([uS, uM])})`);
  // D332, D414: the context, in use of the budget, a gauge from the backend's numbers; the window and its source on demand
  const b = conn.budget || {};
  check(b.windowFrom === 'listed' && b.window === 128000 && b.tokens === 76800 && b.inUse > 0 && /^[\d.]+k \/ 77k$/.test(uC.tip || '') && uC.label === `Context: ${uC.tip}` && !uC.mark, `the context: a gauge, its figures in the tip (${JSON.stringify(b)}; ${JSON.stringify(uC)})`);
  await f.click('[data-use="context"]');
  await f.waitForSelector('.wsp-context [role="meter"]');
  const ctxRows = await f.$$eval('.wsp-context dt', (d) => d.map((x) => `${x.textContent.trim()} ${x.nextElementSibling.textContent.trim()}`));
  check(ctxRows.includes('Window 128k') && ctxRows.some((x) => /^Instructions and tools [\d.]+k$/.test(x)) && (await f.$eval('.wsp-context [data-row="window"] + dd', (d) => d.dataset.tip)) === 'As its provider lists it.', `…its pop-over: values, where the window is from in a tip (${ctxRows.join(' | ')})`);
  await f.click('.wsp-context .wsp-pop-h button');
  await f.click('[data-use="scope"]');
  await f.waitForSelector('.wsp-scope .wsp-tree .wsp-org');
  const filters = await f.$$eval('.wsp-scope [data-filter]', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()));
  check(filters.join(' | ') === `All ${counts.tiles + (counts.notConnected || 0)} | Connected ${counts.tiles} | Not connected ${counts.notConnected || 0}`, `the scope's pop-over: the filters carry the counts (${filters.join(' | ')})`);
  const orgs = await f.$$eval('.wsp-scope .wsp-org', (els) => els.map((e) => e.dataset.org));
  check(JSON.stringify(orgs.slice().sort()) === JSON.stringify(((conn.connection || {}).orgs || []).map((o) => o.id).sort()) && orgs.includes('workspace'), `…the orgs, and the tiles in none (${orgs.join(', ')})`);
  check(await f.$eval('.wsp-scope .wsp-pop-f button.primary', (b) => b.disabled) && /blocked one stays blocked/.test(await f.getAttribute('.wsp-scope .wsp-pop-h b', 'data-tip')), 'Apply waits for a change; that scope is no permission is its title\'s tip');
  // the tiles' names are xbind's own answer to this page's frame: unfold "not in an org", leave one tile out
  await f.click('.wsp-org[data-org="workspace"] .wsp-ti.org b');
  await f.waitForSelector(`.wsp-org[data-org="workspace"] .wsp-ti.tile[data-tile="${NOTE}"]`);
  const HIDE = 'apps/welcome';
  const tiles = await f.$$eval('.wsp-org[data-org="workspace"] .wsp-ti.tile', (els) => els.map((e) => [e.dataset.tile, e.getAttribute('aria-checked'), e.getAttribute('aria-label')]));
  check(tiles.some((t) => t[0] === NOTE && t[1] === 'true' && /connected/.test(t[2])) && tiles.some((t) => t[0] === HIDE), `the tree names the tiles (from xbind's full view): ${NOTE} connected (${tiles.length} tiles in no org)`);
  await shot(page, 'wsagent-page-scope', { fullPage: false });
  await f.click(`.wsp-ti.tile[data-tile="${HIDE}"]`);
  await f.waitForFunction(() => !document.querySelector('.wsp-scope .wsp-pop-f button.primary').disabled);
  await f.click('.wsp-scope .wsp-pop-f button.primary');
  await f.waitForFunction(() => globalThis.wsAgentPage.testApi().pop === '');
  await f.waitForFunction((n) => (document.querySelector('[data-use="scope"]').getAttribute('aria-label') || '').includes(`${n} tiles`), counts.tiles - 1);
  const s1 = (((await wsCall('GET', '/ws/sessions')).data || {}).sessions || []).find((s) => s.id === sid) || {};
  check(s1.connection && s1.connection.counts.tiles === counts.tiles - 1 && s1.connection.counts.hidden === 1 && /1 not connected/.test(await f.getAttribute('[data-use="scope"]', 'aria-label')) && !!(await f.$('[data-use="scope"] [data-mark]')),
    `a tile left out and applied: the session's scope at xbind, its control, and a mark on it (${await f.getAttribute('[data-use="scope"]', 'aria-label')})`);
  // the model: the list (the session's own), nothing to switch to on this connector
  await f.click('[data-use="model"]');
  await f.waitForSelector('.wsp-models .wsp-model');
  const models = await f.$$eval('.wsp-models .wsp-model', (els) => els.map((e) => [e.dataset.model, e.textContent.replace(/\s+/g, ' ').trim()]));
  check(models.some((m) => m[0] === MODEL && /current/.test(m[1])) && await f.$eval('.wsp-models .wsp-pop-f button.primary', (b) => b.disabled), `the model's pop-over lists the models, the session's marked current (${JSON.stringify(models)})`);
  await f.click('.wsp-models .wsp-pop-f button:not(.primary)'); // Cancel closes it
  await f.waitForFunction(() => globalThis.wsAgentPage.testApi().pop === '');

  // ---- a scripted turn: the plan, tool cards, a refusal, a request in place of its call ----
  const body = `by the page ${stamp}`;
  const turn = await say(f, 'Read the note, then set it.\nws: plan {"steps":[{"text":"Read the note","kind":"reads"},{"text":"Set the note","kind":"asks"}]} ;; workspace_map'
    + ` ;; tile_call {"tile":"${NOTE}","method":"GET","path":"/note"} ;; tile_call {"tile":"${HIDE}","method":"GET","path":"/"}`
    + ` ;; tile_call {"tile":"${NOTE}","method":"PUT","path":"/note","body":"\\"${body}\\"","why":"set the note for the page"}`);
  await f.waitForSelector('.wsc-req[data-state="pending"]');
  const cards = (await wsCall('GET', `/ws/sessions/${sid}/cards`)).data || {};
  const reqs = ((await call('GET', '/delegate/requests')).data || {}).requests || [];
  log(`wsAgentPage: the turn's answer: ${turn.slice(0, 300)}`);
  log(`wsAgentPage: rows: ${JSON.stringify(await f.$$eval('.wsp-main .bxc-row', (els) => els.map((e) => `${e.dataset.kind}:${(e.firstElementChild && (e.firstElementChild.className || e.firstElementChild.localName)) || ''}:${(e.querySelector('.bxc-title') || {}).textContent || ''}`)))}`);
  check(/^Done: /.test(turn) && /GET \/note → 200/.test(turn) && PENDING.test(turn), `the scripted model ran its tools and answered (${turn.slice(0, 140)})`);
  const tools = await f.$$eval('.wsp-main details.bxc-tool', (els) => els.map((e) => `${e.querySelector('.bxc-title').textContent.trim()}:${e.dataset.state}`));
  check(tools.join(' ') === 'workspace_map:done tile_call:done tile_call:error', `tool cards for what it looked at, and for the call xbin refused (${tools.join(', ')})`);
  const planText = await text(f, '.wsp-main .bxc-plan');
  check((cards.plan || []).length === 2 && /Read the note/.test(planText) && /Set the note/.test(planText) && (await f.$$('.wsp-main .bxc-plan')).length === 1 && !tools.some((t) => /^plan:/.test(t)),
    `the plan in place of its call, from the session's cards (${planText.slice(0, 100)})`);
  const refusal = await f.$$eval('.wsc-refusal', (els) => els.map((e) => [e.dataset.refusal, e.textContent.replace(/\s+/g, ' ').trim()]));
  check((cards.refusals || []).some((r) => r.kind === 'hidden' && r.tile === HIDE) && refusal.some((r) => r[0] === 'hidden' && /Not connected in this session/.test(r[1]) && /Open scope/.test(r[1])),
    `a call to the tile left out is xbin's refusal, drawn with the way forward (${JSON.stringify(refusal).slice(0, 160)})`);
  const pend = await f.$$eval('.wsc-req', (els) => els.map((e) => ({ ...e.dataset, row: e.closest('.bxc-row') ? e.closest('.bxc-row').dataset.kind : '', text: e.textContent.replace(/\s+/g, ' ').trim() })));
  // D302: at the end of the turn that filed it — its last row, the agent's own summary ("Done: …") — the filing call drawing nothing
  const atEnd = await f.$eval('.wsc-req[data-state="pending"]', (c) => { const said = [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].filter((r) => /^\s*Done: /.test(r.textContent)).pop();
    return !!said && !!(said.compareDocumentPosition(c) & Node.DOCUMENT_POSITION_FOLLOWING) && !c.closest('.wsp-tail'); }).catch(() => false);
  check(reqs.length === 1 && pend.length === 1 && pend[0].state === 'pending' && pend[0].ref === reqs[0].id && pend[0].kind === 'call' && atEnd
    && /Waiting for your approval/.test(pend[0].text) && pend[0].text.includes('PUT /note') && pend[0].text.includes(NOTE) && /expires in 2[34] h/.test(pend[0].text) && !/Review…|Allow/.test(pend[0].text)
    && (await f.$$('.wsc-req[data-state="pending"] button')).length === 1 && !!(await f.$('.wsc-req[data-state="pending"] [data-marker]')),
  `a request card at the end of the turn that filed it, after the agent's summary (D302): xbind's id, what, when it expires, and one control — the marker that shows it (D250) (${pend[0] && pend[0].text.slice(0, 120)})`);
  check(/A request waits for your approval/.test((await api(f)).said), `the page says so once, politely (${(await api(f)).said})`);
  check(!(await text(f, '.wsc-req')).includes(body), 'the card shows the call, not what it sends: that is xbin\'s to show');
  await shot(page, 'wsagent-page-turn', { fullPage: false });

  // ---- allowed in xbin's sheet: the card becomes what came of it ----
  await f.click('.wsc-req[data-state="pending"] [data-marker]');
  await page.waitForSelector(`${SHEET} [role="dialog"]`);
  const sheet = await page.textContent(`${SHEET} [role="dialog"]`).then((t) => t.replace(/\s+/g, ' '));
  check(sheet.includes(`PUT /api/${NOTE}/note`) && sheet.includes(body) && /set the note for the page/.test(sheet), `Review… opens xbin's sheet by the request's id: the call, what it sends, the agent's words (${sheet.slice(0, 160)})`);
  await armed(page, ['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
  await page.click(`${SHEET} button[data-allow]`);
  await f.waitForSelector('.wsc-req[data-state="used"]', { timeout: 30000 });
  const used = await text(f, '.wsc-req[data-state="used"]');
  const after = ((await wsCall('GET', `/ws/sessions/${sid}/cards`)).data || {}).requests || [];
  log(`wsAgentPage: the request after the decision: ${JSON.stringify(after[0])}`);
  check(/^Allowed once by you/.test(used) && used.includes(`PUT /api/${NOTE}/note`) && !/Review…/.test(used), `allowed: the card says who allowed it and what ran (${used.slice(0, 160)})`);
  check(after.length === 1 && after[0].state === 'used' && after[0].by === 'person' && after[0].grant === 'once' && after[0].resultStatus === 200 && !!after[0].result && used.includes('200'),
    `…with the tile's answer, as the backend's fields say (${after[0] && after[0].result}; card: ${used.slice(-80)})`);
  const note1 = (await call('GET', `/api/${NOTE}/note`)).text;
  check(note1.includes(`note="${body}"`) && note1.includes(`user=admin agent=${AGENT}`), `the tile's note changed, written by the person's agent (${note1})`);
  await f.waitForFunction(() => /Updates from xbin and your tile agents/.test(document.querySelector('.wsp-main').textContent), null, { timeout: 30000 });
  check(true, 'the outcome reaches the conversation as an update from xbin, not as the person\'s message');
  await shot(page, 'wsagent-page-outcome', { fullPage: false });

  // ---- the person's open sessions (D321): listed with their count; a terminal of theirs ends only on their approval ----
  await sessionsAndEnd({ check, page, f, call, wsCall, sid });

  // ---- the notebook: the agent's page, the person's own ----
  await say(f, `ws: notebook_write {"slug":"note-tile-${stamp}","title":"The note tile","body":"## What it is\\n\\nIt holds **one** note.","summary":"what ${NOTE} is for"}`);
  await page.click(`${DOCK} [data-menu]`); // (the dock's ⋯ asks the page for it, D412)
  await page.click(`${DOCK} .menu [data-view="notebook"]`);
  await f.waitForSelector(`.wsp-nb .wsp-pg[data-slug="note-tile-${stamp}"]`);
  const pages0 = ((await wsCall('GET', `/ws/notebook?session=${sid}`)).data || {}).pages || [];
  const pg = await text(f, `.wsp-pg[data-slug="note-tile-${stamp}"]`);
  const mine0 = pages0.find((p) => p.slug === `note-tile-${stamp}`) || {};
  check((await api(f)).view === 'notebook' && (await f.$$('.wsp-pg')).length === pages0.length && /The note tile/.test(pg) && pg.includes(`what ${NOTE} is for`) && /by the workspace agent/.test(pg)
    && (mine0.orgs || []).length > 0 && pg.endsWith(mine0.orgs.join(', ')), `the notebook lists what the agent wrote, marked with the orgs whose data its session held (${pg.slice(0, 140)}; ${pages0.length} pages)`);
  await f.click(`.wsp-pg[data-slug="note-tile-${stamp}"] button`);
  await f.waitForSelector('.wsp-pbody h2');
  check(/^What it is\s*It holds one note\.$/.test(await text(f, '.wsp-pbody')) && !!(await f.$('.wsp-pbody strong')) && /To clear a mark, delete the page/.test(await f.getAttribute('.wsp-marks [data-tip]', 'data-tip')) && !/Clear org marks/.test(await text(f, '.wsp-nb')), `a page reads as Markdown (${await text(f, '.wsp-pbody')})`);
  await f.click('.wsp-nb-h button[aria-label="back to the notebook"]');
  await f.waitForSelector('.wsp-nb .wsp-pages');
  await f.click('.wsp-nb-h button:has-text("Add a note")');
  await f.waitForSelector('.wsp-edit input');
  await f.fill('.wsp-edit input', `Mine ${stamp}`);
  await f.fill('.wsp-edit textarea', 'Ask before you rename anything.');
  await f.click('.wsp-edit button.primary');
  await f.waitForSelector('.wsp-pbody');
  const mine = `mine-${stamp}`;
  const p1 = (await wsCall('GET', `/ws/notebook/${mine}`)).data || {};
  check((await text(f, '.wsp-pbody')) === 'Ask before you rename anything.' && p1.page && p1.page.version === 1 && p1.page.body === 'Ask before you rename anything.', `Add a note: the person's own page, saved (${mine} v${p1.page && p1.page.version})`);
  await f.click('.wsp-nb-h button:has-text("Edit")');
  await f.fill('.wsp-edit textarea', 'Ask before you rename or delete anything.');
  await f.click('.wsp-edit button.primary');
  await f.waitForFunction(() => /or delete/.test((document.querySelector('.wsp-pbody') || {}).textContent || ''));
  const p2 = (await wsCall('GET', `/ws/notebook/${mine}`)).data || {};
  check(p2.page && p2.page.version === 2, `Edit saves a new version (v${p2.page && p2.page.version})`);
  await shot(page, 'wsagent-page-notebook-page', { fullPage: false });
  await f.click('.wsp-nb-h button.danger');
  await f.waitForSelector('.wsp-confirm[role="alertdialog"]');
  check(/The agent forgets it; its history is kept/.test(await text(f, '.wsp-confirm')), 'Delete asks first, and says what it means');
  await f.click('.wsp-confirm button.danger');
  await f.waitForSelector('.wsp-nb .wsp-pages');
  await f.waitForFunction((slug) => !document.querySelector(`.wsp-pg[data-slug="${slug}"]`), mine);
  const pages1 = ((await wsCall('GET', `/ws/notebook?session=${sid}`)).data || {}).pages || [];
  check(!pages1.some((p) => p.slug === mine) && pages1.some((p) => p.slug === `note-tile-${stamp}`), 'deleted: the page is gone from the notebook, the agent\'s stays');
  await shot(page, 'wsagent-page-notebook', { fullPage: false });
  await f.click('.wsp-nb-h button[aria-label="back to the conversation"]');
  await f.waitForFunction(() => globalThis.wsAgentPage.testApi().view === 'chat');

  // ---- paused: in the dock xbin's own state replaces the page; the page's banner shows where the page stays in view ----
  const alone = await ctx.newPage();
  await alone.goto(`${URL}/c/${AGENT}/`);
  await alone.waitForFunction(() => !!(globalThis.wsAgentPage && globalThis.wsAgentPage.testApi().sel != null), null, { timeout: 60000 });
  check((await alone.$$('.wsp-banner')).length === 0 && !(await alone.$eval(TA, (t) => t.disabled)), 'the page on its own (the person\'s tab): no banner, the box takes a message');
  await call('PUT', '/delegate/state', { paused: true }); // (by the API: the dock has no Pause, D412)
  await page.waitForSelector(`${DOCK} bx-agent-setup [data-state="paused"]`);
  check(!(await page.$(`${DOCK} iframe`)), 'paused: in the dock xbin\'s paused state stands in place of the page');
  await alone.waitForSelector('.wsp-banner[data-state="paused"]', { timeout: 15000 });
  const wsState = (await wsCall('GET', '/ws/state')).data || {};
  const banner = await alone.textContent('.wsp-banner[data-state="paused"]').then((t) => t.replace(/\s+/g, ' ').trim());
  check(/^Paused by you at \d\d:\d\d\./.test(banner) && await alone.$eval(TA, (t) => t.disabled) && (await alone.getAttribute(TA, 'placeholder')) === 'Resume to send a message',
    `the page's own paused banner, without a reload; the box takes nothing (${banner.slice(0, 80)})`);
  check(!wsState.delegation && /paused/.test(wsState.delegationError || ''), `(the backend itself is refused its state while paused — ${JSON.stringify(wsState.delegationError || '').slice(0, 80)} — so the page reads xbind's)`);
  await shot(alone, 'wsagent-page-paused', { fullPage: false });
  await page.click(`${DOCK} bx-agent-setup [data-resume]`);
  await alone.waitForFunction(() => !document.querySelector('.wsp-banner[data-state="paused"]'), null, { timeout: 15000 });
  check(!(await alone.$eval(TA, (t) => t.disabled)), 'Resume (xbin\'s button): the banner goes and the box takes a message again');
  await alone.close();
  f = await agentFrame(page);
  check((await api(f)).sel === sid, 'the dock shows the page again, on the session it last showed');

  // ---- light and dark, 1280 and 430: the same session, its panels ----
  await ctx.close();
  for (const [scheme, width] of [['light', 1280], ['dark', 430], ['light', 430]]) {
    const tag = `${scheme === 'light' ? '-light' : ''}${width < 640 ? '-430' : ''}`;
    const V = await login(browser, 'admin', 'admin', { viewport: { width, height: 900 }, colorScheme: scheme });
    await V.page.goto(`${URL}/xbin/agent`);
    const vf = await agentFrame(V.page);
    await vf.waitForSelector('.wsc-req[data-state="used"]');
    const look = await vf.evaluate(() => ({ scheme: getComputedStyle(document.documentElement).getPropertyValue('--bx-scheme').trim(), wide: document.documentElement.scrollWidth - document.documentElement.clientWidth,
      uses: [...document.querySelectorAll('.wsp-use')].filter((b) => b.getBoundingClientRect().width > 0).map((b) => b.dataset.use).join(), label: document.querySelector('[data-use="model"]').getAttribute('aria-label'), h: document.querySelector('.wsp-strip').getBoundingClientRect().height, name: document.querySelector('.wsp-sess .nm').textContent, w: innerWidth }));
    check(look.scheme === scheme && look.wide <= 1 && (await vf.evaluate(() => globalThis.wsAgentPage.testApi().sel)) === sid, `[${scheme} ${width}] the page follows the person's theme and fits its frame (--bx-scheme ${look.scheme}, ${look.w} px, overflow ${look.wide})`);
    check(look.uses === 'scope,model,context' && look.label === 'Model: fake-chat' && look.h === 36, `[${scheme} ${width}] the scope, the model and the context stay in the one row (${JSON.stringify([look.uses, look.label, look.h])})`);
    await shot(V.page, `wsagent-page-turn${tag}`, { fullPage: false });
    await vf.click('[data-use="scope"]');
    await vf.waitForSelector('.wsp-scope .wsp-tree .wsp-org');
    const box = await vf.$eval('.wsp-scope', (e) => { const r = e.getBoundingClientRect(); return [Math.round(r.left), Math.round(r.right), innerWidth]; });
    check(box[0] >= 0 && box[1] <= box[2] + 1, `[${scheme} ${width}] the scope panel fits the page (${box.join(', ')})`);
    await shot(V.page, `wsagent-page-scope${tag}`, { fullPage: false });
    await vf.click('.wsp-scope .wsp-pop-h button'); // close
    await vf.waitForFunction(() => globalThis.wsAgentPage.testApi().pop === '');
    await vf.click('.wsp-sess');
    await vf.waitForSelector('.wsp-sessions .wsp-srow');
    await shot(V.page, `wsagent-page-sessions${tag}`, { fullPage: false });
    if (scheme === 'light' && width < 640) {
      // the last look also tidies up: the pass's session is archived (it folds under Older), Main is shown again
      await vf.click('.wsp-sessions .wsp-sacts button:nth-of-type(3)');
      await vf.waitForFunction(() => { const t = globalThis.wsAgentPage.testApi(); return t.sel === t.sessions[0]; }, null, { timeout: 15000 });
      const left = (((await caller(V.ctx)('GET', `/api/${AGENT}/ws/sessions`)).data || {}).sessions || []).find((s) => s.id === sid) || {};
      await vf.click('.wsp-sess');
      await vf.waitForSelector('.wsp-sessions .wsp-older');
      check(left.archivedAt > 0 && /^Older \(\d+\)$/.test((await vf.textContent('.wsp-sessions .wsp-older summary')).trim()) && (await vf.textContent('.wsp-sess .nm')).trim() === sessions0[0].name,
        `Archive folds a session under Older and shows Main again (${(await vf.textContent('.wsp-sessions .wsp-older summary')).trim()})`);
    }
    await V.ctx.close();
  }
}

// ---- a long conversation opened anew: decided cards stay in their turn; Dismiss --------------------------------

// where each plan card of refs is on the page: drawn or not, in the tail, after the newest turn began (the last person's
// row), inside a row; its failure mark, its Dismiss, dismissed
const cardsAt = (f, refs) => f.evaluate((rs) => {
  const rows = [...document.querySelectorAll('.wsp-main .bxc-row')];
  const lastUser = rows.filter((r) => r.dataset.kind === 'user' && !/Updates from xbin/.test(r.textContent)).pop();
  return rs.map((ref) => {
    const c = document.querySelector(`.wsc-req[data-ref="${ref}"]`);
    if (!c) return { ref, drawn: false };
    return { ref, drawn: true, state: c.dataset.state, tail: !!c.closest('.wsp-tail'), head: !!c.closest('.wsp-head'), inRow: !!c.closest('.bxc-row'),
      newest: !!(lastUser && (lastUser.compareDocumentPosition(c) & Node.DOCUMENT_POSITION_FOLLOWING)),
      fail: c.classList.contains('wsc-open-fail'), dismiss: !!c.querySelector('[data-dismiss]'), dismissed: c.hasAttribute('data-dismissed'),
      meta: ((c.querySelector('.wsc-dismissed') || {}).textContent || '').replace(/\s+/g, ' ').trim() };
  });
}, refs);

/** loadEarlier(f, until): "load earlier" until the page shows what until() waits for, or there is nothing earlier. */
async function loadEarlier(f, until) {
  for (let i = 0; i < 12 && !(await until()); i++) {
    // (found and pressed at once: the page reads earlier messages by itself too, and the button goes with the last of them)
    if (!await f.evaluate(() => { const b = document.querySelector('.wsp-earlier button'); b?.click(); return !!b; })) break;
    await sleep(600);
  }
  return until();
}

// the screenshots kept for the owner's review: dark and light, copied to $WS_CARDS_SHOTS when set
async function keepShots(page, f, sel, name) {
  for (const scheme of ['dark', 'light']) {
    await page.emulateMedia({ colorScheme: scheme });
    await sleep(200);
    await f.$eval(sel, (e) => e.scrollIntoView({ block: 'center' })).catch(() => {});
    await shot(page, `${name}-${scheme}`, { fullPage: false });
    if (process.env.WS_CARDS_SHOTS) { fs.mkdirSync(process.env.WS_CARDS_SHOTS, { recursive: true }); fs.copyFileSync(path.join(OUT, `${name}-${scheme}.png`), path.join(process.env.WS_CARDS_SHOTS, `${name}-${scheme}.png`)); }
  }
  await page.emulateMedia({ colorScheme: null });
}

async function earlierCards(browser, { check, stamp }) {
  const K = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  const { page } = K;
  const call = caller(K.ctx);
  const wsCall = (m, p, d) => call(m, `/api/${AGENT}${p}`, d);
  try {
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    let f = await agentFrame(page);
    // a session of its own (the page's New session…, from Main: a new session copies the scope of the one in view, and
    // the page may open on drive()'s, whose scope leaves tiles out — a tile made by a plan then lies outside it): its
    // plans, nobody else's
    await pickMain(f);
    const n0 = (await api(f)).sessions.length;
    await f.click('.wsp-sess');
    await f.waitForSelector('.wsp-sessions .wsp-srow');
    await f.click('.wsp-sessions .wsp-sacts button:first-child');
    await f.waitForFunction((n) => { const t = globalThis.wsAgentPage.testApi(); return t.sessions.length === n + 1 && t.sel === t.sessions[t.sessions.length - 1] && t.pop === ''; }, n0);
    const sid = (await api(f)).sel;

    // two plans in one turn: one tile; two tiles, the second made by hand before the person applies — that line fails
    const [A, B, C] = ['a', 'b', 'c'].map((x) => `apps/cards${x}-${stamp}`);
    const plan = (title, tiles) => JSON.stringify({ title, changes: tiles.map((t) => ({ kind: 'tile.create', args: { template: 'starter', name: t }, why: `the tile ${t}` })) });
    await say(f, `Make the bookkeeping tiles.\nws: plan_propose ${plan(`Cards ${stamp} one`, [A])} ;; plan_propose ${plan(`Cards ${stamp} two`, [B, C])}`, 120000);
    const reqs = () => wsCall('GET', `/ws/sessions/${sid}/cards`).then((r) => ((r.data || {}).requests || []).filter((q) => q.kind === 'changeset'));
    let seen = [];
    const filed = await until(async () => { const q = (seen = await reqs()); return q.length === 2 && q.every((x) => x.state === 'proposed') ? q : null; }, 'the two plans are proposed', 30000)
      .catch(async (e) => {
        const v = (await wsCall('GET', `/runs/${sid}/view?limit=20`)).data || {};
        log(`wsAgentPage: the plans on the cards: ${JSON.stringify(seen.map((x) => ({ id: x.id, ref: x.ref, state: x.state, title: x.title })))}; the turn: ${JSON.stringify((v.messages || []).map((m) => `${m.role}:${String(m.content || '').slice(0, 400)}`))}`);
        throw e;
      });
    const [one, two] = filed.slice().sort((x, y) => x.id - y.id);
    const made = await call('POST', '/create', { path: C, title: `Cards ${stamp} C` });
    check(made.status === 200, `${C} made by hand before the plan is applied (${made.status} ${made.text.slice(0, 120)})`);
    const ap1 = await call('POST', `/delegate/changesets/${one.ref}/approve`, { items: [1] });
    const ap2 = await call('POST', `/delegate/changesets/${two.ref}/approve`, { items: [1, 2] });
    log(`wsAgentPage: applied ${one.ref}: ${ap1.status} ${ap1.text.slice(0, 200)}; ${two.ref}: ${ap2.status} ${ap2.text.slice(0, 300)}`);
    const decided = await until(async () => {
      const q = await reqs();
      const a = q.find((x) => x.id === one.id), b = q.find((x) => x.id === two.id);
      return a && b && (a.lines || []).length === 1 && (b.lines || []).length === 2 && !['proposed', 'applying'].includes(a.state) && !['proposed', 'applying'].includes(b.state) ? { a, b } : null;
    }, 'the plans are decided on their cards', 60000);
    const lines = (q) => q.lines.map((l) => l.result).join(' ');
    check(lines(decided.a) === 'applied' && /^applied (failed|stale)$/.test(lines(decided.b)), `decided: ${one.ref} in full (${decided.a.state}: ${lines(decided.a)}), ${two.ref} in part (${decided.b.state}: ${lines(decided.b)})`);
    // each line's parts for its row (D337), from this xbind's own record: the path and template it was made from, the
    // template's title as xbind lists it
    const l0 = decided.a.lines[0] || {};
    check((l0.args || {}).path === A && (l0.args || {}).template === 'starter' && typeof l0.templateName === 'string' && l0.templateName.length > 0 && !('brief' in (l0.args || {})),
      `a decided line keeps its row's parts from xbind's record (${JSON.stringify({ args: l0.args, templateName: l0.templateName })})`);
    // xbin's word of the decision is a turn of its own: let it end
    await f.waitForFunction(() => /Updates from xbin and your tile agents/.test(document.querySelector('.wsp-main').textContent), null, { timeout: 60000 });
    await f.waitForFunction(() => !document.querySelector('bx-chat-composer[busy]'), null, { timeout: 60000 });

    // then enough that the newest 50 messages hold none of that: five turns of a long note and five reads each
    const note = Array.from({ length: 24 }, (_, i) => `Line ${i + 1} of what I see: the invoices, the ZUS view, the purchases and the yearly totals look the way I expect.`).join('\n');
    for (let i = 1; i <= 5; i++) await say(f, `Status check ${i}.\n${note}\nws: ${Array(5).fill('tile_agents').join(' ;; ')}`, 120000);
    const newest = (await wsCall('GET', `/runs/${sid}/view?limit=50`)).data || {};
    check(newest.hasOlder && !JSON.stringify(newest.messages || []).includes('plan_propose') && !JSON.stringify(newest.messages || []).includes('Make the bookkeeping tiles'),
      `the session's newest 50 messages hold none of the plans' turn (${(newest.messages || []).length} messages, hasOlder ${newest.hasOlder})`);

    // opened anew: no decided card at the bottom; none drawn while "load earlier" is offered
    const refs = [one.ref, two.ref];
    await page.reload();
    await page.waitForSelector(`${DOCK} header`);
    f = await agentFrame(page);
    check((await api(f)).sel === sid, 'reloaded, the page shows the session it last showed');
    await f.waitForFunction(() => [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].some((x) => /^\s*Done: /.test(x.textContent)), null, { timeout: 30000 });
    await sleep(1500); // (settled: a short view reads the earlier page by itself; this one is several screens tall)
    const after = await cardsAt(f, refs);
    log(`wsAgentPage: after the reload: ${JSON.stringify(after)}; earlier offered: ${!!(await f.$('.wsp-earlier button'))}`);
    check(after.every((c) => !c.drawn || (!c.tail && !c.newest)), `reloaded: no decided plan's card at the bottom — in the tail or in the newest turn, under the agent's latest answer (${JSON.stringify(after)})`);
    check(!!(await f.$('.wsp-earlier button')) && after.every((c) => !c.drawn), `…while "load earlier" is offered, a card whose turn is on the earlier page isn't drawn at all (${JSON.stringify(after.map((c) => c.drawn))})`);
    await shot(page, 'wsagent-cards-reloaded', { fullPage: false });

    // loaded earlier: each at the end of the turn that filed it
    const both = async () => (await cardsAt(f, refs)).every((c) => c.drawn);
    await loadEarlier(f, both);
    const placed = await f.evaluate((rs) => {
      const rows = [...document.querySelectorAll('.wsp-main .bxc-row')];
      const asked = rows.find((r) => r.dataset.kind === 'user' && /Make the bookkeeping tiles/.test(r.textContent));
      const next = rows.find((r) => r.dataset.kind === 'user' && /Status check 1\./.test(r.textContent));
      const fol = (a, b) => !!(a && b && (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING));
      return rs.map((ref) => { const c = document.querySelector(`.wsc-req[data-ref="${ref}"]`); return { ref, inRow: !!(c && c.closest('.bxc-row')), afterAsk: fol(asked, c), beforeNext: fol(c, next), tail: !!(c && c.closest('.wsp-tail, .wsp-head')) }; });
    }, refs);
    check(placed.every((c) => c.inRow && c.afterAsk && c.beforeNext && !c.tail), `load earlier: each plan's card in the turn that filed it — after the person's request, before their next message (${JSON.stringify(placed)})`);
    // …its lines a table of elements (D337): the tile, the template's name, the status at one x
    const prow = await f.evaluate((ref) => [...document.querySelectorAll(`.wsc-req[data-ref="${ref}"] [data-lines] li[data-n]`)].map((li) => ({ shape: li.dataset.shape,
      tile: li.querySelector('.wsc-ptile')?.textContent.trim(), tpl: li.querySelector('.wsc-ptpl')?.textContent.trim(), st: li.querySelector('.wsc-pst')?.textContent.trim(),
      x: Math.round(li.querySelector('.wsc-pst')?.getBoundingClientRect().left || -1) })), two.ref);
    check(prow.length === 2 && prow.every((r) => r.shape === 'parts' && r.tpl) && prow[0].tile === B && prow[1].tile === C && prow[0].st === 'Applied' && /^(Failed|Not applied)$/.test(prow[1].st) && prow[0].x === prow[1].x,
      `the decided plan's lines as rows: the tile, the template, the status at one x (${JSON.stringify(prow)})`);

    // Dismiss: one click; the failure mark goes, the record stays — on the backend, so another reload keeps it
    const before = (await cardsAt(f, [two.ref]))[0];
    check(before.fail && before.dismiss && !(await cardsAt(f, [one.ref]))[0].dismiss, `the partly applied plan's card: the failure mark and Dismiss; the one applied in full has none (${JSON.stringify(before)})`);
    const xstate = async () => ((await call('GET', `/delegate/changesets/${two.ref}`)).data || {}).state || '';
    const x0 = await xstate();
    await keepShots(page, f, `.wsc-req[data-ref="${two.ref}"]`, 'wsagent-cards-partial');
    await f.click(`.wsc-req[data-ref="${two.ref}"] [data-dismiss]`);
    await f.waitForSelector(`.wsc-req[data-ref="${two.ref}"][data-dismissed]`, { timeout: 15000 });
    const quiet = (await cardsAt(f, [two.ref]))[0];
    const row = ((await reqs()).find((x) => x.id === two.id)) || {};
    check(!quiet.fail && !quiet.dismiss && /^Dismissed \d\d:\d\d$/.test(quiet.meta) && row.dismissedMs > 0 && row.state === decided.b.state,
      `Dismiss: the card is its quiet record with "Dismissed" and the time; the backend keeps dismissedMs, the request's state as it was (${JSON.stringify(quiet)}; ${row.dismissedMs})`);
    await keepShots(page, f, `.wsc-req[data-ref="${two.ref}"]`, 'wsagent-cards-dismissed');
    await page.reload();
    f = await agentFrame(page);
    await f.waitForFunction(() => [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].some((x) => /^\s*Done: /.test(x.textContent)), null, { timeout: 30000 });
    await loadEarlier(f, async () => (await cardsAt(f, [two.ref]))[0].drawn);
    const kept = (await cardsAt(f, [two.ref]))[0];
    check(kept.drawn && kept.dismissed && !kept.fail, `…reloaded, it is still dismissed (${JSON.stringify(kept)})`);
    // what xbind keeps of the plan is as it was: a dismiss is the template's alone
    const x1 = await xstate();
    check(!!x0 && x1 === x0, `xbind's change set is as it was (${x0} → ${x1})`);

    // D322: compacted while the page is open (its own /compact — a forced compaction keeps the newest 6 messages): the
    // earlier turns stay on the page, dimmed, the person's first request among them; the line folds the summary
    const firstAsk = () => f.evaluate(() => { const r = [...document.querySelectorAll('.wsp-main .bxc-row')].find((x) => x.dataset.kind === 'user' && /Make the bookkeeping tiles/.test(x.textContent));
      return r ? (r.classList.contains('wsp-sum') ? 'dim' : 'plain') : null; });
    await loadEarlier(f, async () => (await firstAsk()) !== null);
    check((await firstAsk()) === 'plain', `before the compaction the first request is drawn as ever (${await firstAsk()})`);
    await aside(f);
    await f.waitForFunction(() => { const c = document.querySelector('bx-chat-composer'); return c && !c.sending && !c.busy; }, null, { timeout: 60000 });
    // (as test/ws-commands.mjs runs one: the line typed, the slash menu closed, Enter — the exact command runs on the page)
    await f.fill(TA, '/compact');
    await f.focus(TA);
    await f.press(TA, 'Escape');
    await f.press(TA, 'Enter');
    const dimmed = await until(async () => ((await firstAsk()) === 'dim' && (await f.$('.wsp-compacted .wsp-sumb')) ? 'dim' : null), 'the earlier turns dimmed after /compact', 90000).catch(() => '');
    const rows = await f.$$eval('.wsp-main .bxc-row', (rs) => [rs.length, rs.filter((r) => r.classList.contains('wsp-sum')).length]);
    check(dimmed === 'dim' && rows[1] > 0 && rows[1] < rows[0], `after the page's /compact the earlier turns are still on the page, dimmed — the first request among them; the newest not (${await firstAsk()}; ${rows[1]} of ${rows[0]} rows dimmed)`);
    const compLine = await text(f, '.wsp-compacted .wsp-cl > span').catch(() => '');
    check(compLine === 'Earlier turns were summarised because you asked', `…the line says why (D332) (${compLine})`);
    if (await f.$('.wsp-compacted .wsp-sumb')) await f.click('.wsp-compacted .wsp-sumb');
    const sumText = await f.waitForSelector('.wsp-summary', { timeout: 10000 }).then(() => text(f, '.wsp-summary')).catch(() => '');
    check(/SUMMARY: \d+ transcript line/.test(sumText), `…and Show the summary shows what the agent works from (${sumText.slice(0, 120)})`);
    await keepShots(page, f, '.wsp-compacted', 'wsagent-keepturns');
    // tidy: the pass's session archived, its tiles left (a tile is its person's to delete)
    await wsCall('PATCH', `/ws/sessions/${sid}`, { archived: true });
  } finally {
    await K.ctx.close();
  }
}

module.exports = { snapshot, putBack, putBackChecked, shipped, wsAgentPage, PENDING, AGENT, NOTE, DOCK, SHEET, TA, until, caller, noHolder, connectModel, agentOn, noteTile, nothingWaits, agentFrame, say, aside, armed, pickMain };

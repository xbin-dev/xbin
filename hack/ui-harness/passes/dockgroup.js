// hack/ui-harness/passes/dockgroup.js — several of the workspace agent's
// tile calls that wait at once are ONE approval in the dock's foot
// (<bx-agent-foot> → <bx-agent-group>: web/bx-agent-group.js, its rules
// web/agent-group-words.js; docs/workspace-agent.md "Several calls at once
// are one approval", "A standing approval allows what it covers that
// waits"; docs/protocol/delegation.md §Standing approvals). The real holder
// (xbin/wsagent: HARNESS_ISOLATE=1) on the scripted model (hack/fakeopenai
// "ws:"), nothing intercepted: every request is filed by the agent's own
// tool calls, every decision is a trusted click in xbin's chrome, and what
// the page sent is read off the wire (every POST …/approve and …/deny).
//
// One turn files, through tile_call, six calls on one tile (A) — three the
// same PUT /note, a body holding a hidden character, a DELETE with no body,
// a body of several lines — and three on another (B), then a tile agent's
// start (a guarded kind), then waits for xbin's word of a decision and
// files one call more. Ten is all a conversation may have waiting at once
// (wsOpenMax, builtin-templates/agent/_backend/ws_tools_act.go): the 11th
// would be refused, so the group has nine lines, not thirteen. The dock's
// tray is open while the turn files (an overlay: the foot stays a strip), so
// the group is first drawn once xbind lists every request.
//
// Asserted: one group, nine lines, the start not among them; the several-
// line body held (unticked, its box off), the hidden character warned and
// unticked; Allow 7 waits (aria-disabled) as it appears, then arms; the
// standing choices (this exact action ×3, every change to A ×6, to B ×3).
// At 430 px: no sideways overflow, every line's Deny on screen. Two lines
// unticked: Allow 5, waiting again. Enter on the focused, armed Allow
// answers nothing. "Always, every change to B" → its second step → "Allow
// every change": ONE approve, B's other two allowed by xbind under the new
// approval (`under`, the answer's `swept`), A's six still wait. The agent,
// told, files a late call: it joins at the end marked new, Allow waits again,
// and a trusted click on it then answers nothing. Allow 3: exactly the
// ticked lines, once each, oldest first; the unticked wait. Then the held
// line opened (ticked, Allow waits again) and allowed; the warned one's own
// Deny; "Always, this exact action (2)" — one approve, the other PUT /note
// swept. The group gone, the start is on its own sheet in the foot.
//
// Then (webPart) a conversation that read an outside server: an admin lists
// one (the pass's own fake MCP server on 127.0.0.2, on a private network),
// and one turn files four calls on two more tiles (C, D), reads that
// server's tools (mcp_tools: xbind marks the conversation, so every later
// request carries preview.readWeb), and files four more. The group shows the
// sheet's READ_WEB banner and marks exactly the later four. C's "every
// change" goes through C's first line that read the web, and xbind sweeps
// all of C's. D's first plain request, decided "every change" on its own
// sheet (the tray's Review…), sweeps D's other plain one and leaves the two
// that read the web waiting.
// Screenshots: out/dock-group-*.png (dark and light).
'use strict';
const { URL, THEME, login, shot, checker, log, settle } = require('../lib');
const R = require('./wsagentpage');

const DOCK = 'bx-agent-dock';
const G = 'bx-agent-group'; // (Playwright's CSS pierces the shadow roots: the page holds one group)
const SHEET = R.SHEET; // the dock's own sheet for one request (over the dock: the tray's Review…)
const WAIT_WORDS = "That waits for you. I'll go on as soon as it is decided."; // hack/fakeopenai wsWaitWords
// a step of the model's script; a hidden character goes to the model as its JSON escape, never typed raw
const j = (name, args) => `${name} ${JSON.stringify(args)}`.replace(/​/g, '\\u200b');
const decided = (r) => !!r && (r.state === 'approved' || r.state === 'used');
const flat = (s) => String(s || '').replace(/\s+/g, ' ').trim();

/** clickLog (an init script, the top document): each click in the group — trusted or not, on what, and Allow's state at it and a frame after. */
function clickLog() {
  if (window.top !== window) return;
  window.__dgClicks = [];
  const st = () => {
    const r = document.querySelector('bx-agent-dock')?.shadowRoot?.querySelector('bx-agent-foot')?.shadowRoot?.querySelector('bx-agent-group')?.shadowRoot;
    const a = r && r.querySelector('button[data-group-allow]'), w = r && r.querySelector('button[data-wider-allow]');
    return { allow: a ? a.getAttribute('aria-disabled') : null, allowText: a ? a.textContent.trim() : null, wider: w ? w.getAttribute('aria-disabled') : null, lines: r ? r.querySelectorAll('li[data-id]').length : 0 };
  };
  document.addEventListener('click', (e) => {
    const p = e.composedPath();
    if (!p.some((n) => n.localName === 'bx-agent-group')) return;
    const b = p.find((n) => n instanceof Element && n.matches('button, input'));
    const rec = { trusted: e.isTrusted, detail: e.detail, on: b ? b.localName + [...b.attributes].filter((x) => x.name.startsWith('data-')).map((x) => `[${x.name}]`).join('') : String(p[0] && p[0].localName), at: st() };
    window.__dgClicks.push(rec);
    requestAnimationFrame(() => { rec.after = st(); });
  }, true);
}

/** readGroup (in the page): the group as drawn — its lines, its buttons, the second step — through the shadow roots. null: none. */
function readGroup() {
  const ft = document.querySelector('bx-agent-dock')?.shadowRoot?.querySelector('bx-agent-foot');
  const r = ft?.shadowRoot?.querySelector('bx-agent-group')?.shadowRoot, d = r?.querySelector('[data-group]');
  if (!d) return null;
  const txt = (e) => (e ? e.textContent.replace(/\s+/g, ' ').trim() : null);
  const btn = (b) => (b ? { text: txt(b), aria: b.getAttribute('aria-disabled'), armed: b.dataset.armed || null } : null);
  const wd = r.querySelector('[data-wider]');
  return {
    count: Number(d.dataset.count), hold: ft.shadowRoot.querySelector('bx-agent-group').hasAttribute('hold'), heading: txt(r.querySelector('.in > h2')), unticked: txt(r.querySelector('[data-unticked]')),
    lines: [...r.querySelectorAll('li[data-id]')].map((l) => { const box = l.querySelector('input[type=checkbox]'); return { id: l.dataset.id, armed: l.dataset.armed, late: l.hasAttribute('data-late'),
      ticked: l.hasAttribute('data-ticked'), held: l.hasAttribute('data-held'), caution: l.hasAttribute('data-caution'), checked: !!box && box.checked, boxOff: !!box && box.disabled, chip: txt(l.querySelector('.new')),
      name: txt(l.querySelector('.t')), what: txt(l.querySelector('.a')), inline: txt(l.querySelector('pre.inline')), body: txt(l.querySelector('.detail pre.body')), heldNote: txt(l.querySelector('[data-held-note]')),
      warn: txt(l.querySelector('.sub .err')), web: l.hasAttribute('data-read-web'), webic: !!l.querySelector('.webic') }; }),
    banner: txt(r.querySelector('.in > [data-read-web]')),
    allow: btn(r.querySelector('button[data-group-allow]')), deny: btn(r.querySelector('button[data-group-deny]')),
    always: [...r.querySelectorAll('button[data-always]')].map(btn), tiles: [...r.querySelectorAll('button[data-always-tile]')].map((b) => ({ tile: b.dataset.alwaysTile, ...btn(b) })),
    wider: wd ? { text: txt(wd), heading: txt(wd.querySelector('h2')), allow: btn(r.querySelector('button[data-wider-allow]')), back: btn(r.querySelector('button[data-back]')), dur: [...wd.querySelectorAll('input[type=radio]')].map((x) => x.checked) } : null,
    err: txt(r.querySelector('[role="alert"]')),
  };
}

/** watchFirst (in the page): from the next frame on, the first frame the group is drawn in — what Allow said in it. */
function watchFirst() {
  window.__dgFirst = null;
  const tick = () => {
    const r = document.querySelector('bx-agent-dock')?.shadowRoot?.querySelector('bx-agent-foot')?.shadowRoot?.querySelector('bx-agent-group')?.shadowRoot;
    const d = r && r.querySelector('[data-group]');
    if (!d) { requestAnimationFrame(tick); return; }
    const a = r.querySelector('button[data-group-allow]');
    window.__dgFirst = { count: Number(d.dataset.count), aria: a && a.getAttribute('aria-disabled'), text: a && a.textContent.trim(), armedLines: r.querySelectorAll('li[data-armed="yes"]').length, late: r.querySelectorAll('li[data-late]').length };
  };
  requestAnimationFrame(tick);
}

async function keep(page, name) {
  for (const scheme of ['dark', 'light']) { await page.emulateMedia({ colorScheme: scheme }); await settle(page); await shot(page, `${name}-${scheme}`, { fullPage: false }); }
  await page.emulateMedia({ colorScheme: THEME }); // (the harness's own, as the context was made)
}
/** scrollList(page, to): the group's list scrolled to its top ('top'), its end ('end'), or a line's id into view. */
const scrollList = (page, to) => page.evaluate((t) => {
  const r = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot').shadowRoot.querySelector('bx-agent-group').shadowRoot, list = r.querySelector('.in');
  if (t === 'top') list.scrollTop = 0; else if (t === 'end') list.scrollTop = list.scrollHeight; else r.querySelector(`li[data-id="${CSS.escape(t)}"]`).scrollIntoView({ block: 'nearest' });
}, to);

// ---- after the conversation read an outside server (preview.readWeb) ----------------------------------------------

// the harness's block keeps a port for a fake MCP server on 127.0.0.2 (all.js: PORT+7, MCP_FAKE_PORT)
const FEED_PORT = Number(process.env.MCP_FAKE_PORT || Number(process.env.PORT || 0) + 7);
const READ_WEB = 'This conversation has read the web or an outside server: what your agent asks may come from what it read there.'; // web/agent-chrome-words.js READ_WEB

/** fakeMcp(port): an outside MCP server (streamable HTTP, JSON answers): initialize and tools/list — what xbind asks for mcp_tools. */
function fakeMcp(port) {
  const http = require('http');
  const seen = [];
  const srv = http.createServer((req, res) => {
    let b = '';
    req.on('data', (c) => { b += c; });
    req.on('end', () => {
      let m = {};
      try { m = JSON.parse(b); } catch { /* answered below */ }
      seen.push(m.method || req.method);
      if (m.id === undefined) { res.writeHead(202); res.end(); return; }
      const result = m.method === 'initialize' ? { protocolVersion: '2025-06-18', capabilities: { tools: {} }, serverInfo: { name: 'harness-feed', version: '1.0' } }
        : m.method === 'tools/list' ? { tools: [{ name: 'latest', description: 'The latest items of the feed.', inputSchema: { type: 'object' } }] } : {};
      res.writeHead(200, { 'Content-Type': 'application/json', ...(m.method === 'initialize' ? { 'Mcp-Session-Id': 'dg-1' } : {}) });
      res.end(JSON.stringify({ jsonrpc: '2.0', id: m.id, result }));
    });
  });
  srv.seen = seen;
  return new Promise((ok, bad) => { srv.once('error', bad); srv.listen(port, '127.0.0.2', () => ok(srv)); });
}

/**
 * webPart: one turn files four calls (two on C, two on D), reads the outside server's tools (mcp_tools: xbind marks the
 * conversation as having read an outside server), then files four more — the later four carry preview.readWeb. The
 * group shows the sheet's banner and marks exactly those lines; C's "every change" goes through a line that read the web
 * and xbind sweeps all of C's; D's first plain request decided with "every change" on its own sheet (the tray's
 * Review…) sweeps D's other plain one and leaves D's readWeb ones waiting.
 */
async function webPart({ check, page, f, call, sent, answers, waitG, byId, feed, C, D }) {
  const P = (tile, method, path, body, why) => ({ tile, method, path, ...(body ? { body } : {}), why });
  const BEFORE = [['cp1', P(C, 'PUT', '/subject', '{"subject":"Weekly"}', 'Name the inbox')], ['cp2', P(C, 'POST', '/labels', '{"label":"later"}', 'Add a label')],
    ['dp1', P(D, 'PUT', '/owner', '{"owner":"ada"}', 'Give the tasks an owner')], ['dp2', P(D, 'POST', '/tasks', '{"task":"call the bank"}', 'Add a task')]];
  const AFTER = [['cw1', P(C, 'POST', '/rules', '{"from":"feed"}', 'File what the feed sends')], ['cw2', P(C, 'DELETE', '/labels/old', null, 'Drop the old label')],
    ['dw1', P(D, 'POST', '/tasks', '{"task":"read the feed"}', 'Add the feed task')], ['dw2', P(D, 'PATCH', '/tasks/2', '{"done":true}', 'Close a task')]];
  const script = [...BEFORE.map(([, a]) => j('tile_call', a)), j('mcp_tools', { server: 'ext:dg-feed' }), ...AFTER.map(([, a]) => j('tile_call', a))].join(' ;; ');
  // the tray over the foot while the turn files (as in the first part): the group is drawn once xbind lists them all
  await page.click(`${DOCK} [data-needs]`);
  await page.waitForSelector(`${DOCK} bx-agent-needs`);
  const said = await R.say(f, `Sort the inbox and the tasks, with what the feed says.\nws: ${script}`, 180000);
  const key = (a) => `${a.tile}|${a.method}|/api/${a.tile}${a.path}|${a.body || ''}`;
  const pend = Object.values(await byId()).filter((r) => r.state === 'pending');
  const ids = Object.fromEntries([...BEFORE, ...AFTER].map(([k, a]) => [k, (pend.find((r) => `${r.tile}|${r.method}|${r.target}|${r.body || ''}` === key(a)) || {}).id]));
  if (![...BEFORE, ...AFTER].every(([k]) => ids[k])) throw new Error(`the web turn filed ${JSON.stringify(ids)}: ${said.slice(0, 400)}`);
  const web = (id) => !!(((pend.find((r) => r.id === id) || {}).preview) || {}).readWeb;
  check(/^Done: /.test(said) && feed.seen.includes('initialize') && feed.seen.includes('tools/list'),
    `one turn: four calls, the outside server's tools read through xbind (mcp_tools ext:dg-feed: ${JSON.stringify(feed.seen)}; "${(said.split(' | ')[4] || '').slice(0, 80)}"), four calls more`);
  check(['cw1', 'cw2', 'dw1', 'dw2'].every((k) => web(ids[k])) && ['cp1', 'cp2', 'dp1', 'dp2'].every((k) => !web(ids[k])),
    `xbind marks exactly the four asked after the server was read preview.readWeb (${[...BEFORE, ...AFTER].map(([k]) => `${k}:${web(ids[k])}`).join(' ')})`);
  const order = [...BEFORE, ...AFTER].map(([k]) => ids[k]);
  await R.until(async () => { const rows = await page.$$eval(`${DOCK} bx-agent-needs li[data-id]`, (ls) => ls.map((l) => l.dataset.id)); return order.every((id) => rows.includes(id)); }, 'the dock lists the eight', 30000, 100);
  await page.click(`${DOCK} [data-needs]`);

  // ---- (a) the mixed group: the sheet's banner, exactly the later lines marked ----
  const g0 = await waitG((g) => g.count === 8 && g.allow.aria === 'false', 'the mixed group, armed', 30000);
  const marked = g0.lines.filter((l) => l.web).map((l) => l.id);
  check(JSON.stringify(g0.lines.map((l) => l.id)) === JSON.stringify(order) && g0.banner === READ_WEB, `ONE group of the eight, under the sheet's banner (${g0.banner})`);
  check(JSON.stringify(marked) === JSON.stringify(['cw1', 'cw2', 'dw1', 'dw2'].map((k) => ids[k])) && g0.lines.every((l) => l.web === l.webic),
    `exactly the four asked after the server was read carry data-read-web and the globe (${g0.lines.map((l) => (l.web ? 'web' : 'plain')).join(' ')})`);
  const nameC = g0.lines.find((l) => l.id === ids.cp1).name;
  check(JSON.stringify(g0.tiles.map((t) => [t.tile, t.text])) === JSON.stringify([[C, `Always, every change to ${nameC} (4)`], [D, `Always, every change to ${g0.lines.find((l) => l.id === ids.dp1).name} (4)`]]),
    `each tile's "every change" offered over its plain and web lines (${JSON.stringify(g0.tiles.map((t) => t.text))})`);
  await keep(page, 'dock-group-web');

  // ---- (b) C's "every change" goes through a line that read the web; xbind's sweep takes all of C's ----
  await waitG((g) => (g.tiles.find((t) => t.tile === C) || {}).aria === 'false', `"Always, every change to ${nameC}" arms`);
  let s0 = sent.length;
  await page.locator(`${G} button[data-always-tile="${C}"]`).click();
  const st = await waitG((g) => g.wider && g.wider.allow.aria === 'false', '"Allow every change" arms');
  check(/It also allows the 3 other requests for this tile waiting here\./.test(st.wider.text) && sent.length === s0, `its second step: "It also allows the 3 other requests for this tile waiting here", nothing sent yet (${st.wider.heading})`);
  await page.locator(`${G} button[data-wider-allow]`).click();
  // (its approve and xbind's answer, then the line it went through out of the group: what is read below is decided)
  const via = await R.until(async () => { const y = sent.slice(s0).find((q) => q.verb === 'approve'); return y && answers[y.id] ? y.id : ''; }, 'the approve answered', 30000, 50);
  await waitG((g) => !g.wider && !g.lines.some((l) => l.id === via), 'the line it went through leaves the group', 30000);
  const sB = sent.slice(s0);
  let x = await byId();
  check(sB.length === 1 && sB[0].verb === 'approve' && sB[0].body && sB[0].body.grant === 'hour' && sB[0].body.scope === 'tile' && via === ids.cw1 && !!(x[via] && x[via].preview && x[via].preview.readWeb),
    `the one approve went to ${nameC}'s first line that read the web, and its request has preview.readWeb (${JSON.stringify(sB.map((y) => y.id))} → ${Object.entries(ids).find(([, v]) => v === via)?.[0]})`);
  const apC = ((((await call('GET', '/delegate/approvals')).data) || {}).approvals || []).find((a) => a.tile === C && a.scope === 'tile');
  const sweptC = ((answers[via] || {}).swept || []).map((r) => r.id).sort();
  check(!!apC && JSON.stringify(sweptC) === JSON.stringify([ids.cp1, ids.cp2, ids.cw2].sort()) && [ids.cp1, ids.cp2, ids.cw2].every((id) => decided(x[id]) && x[id].grant === 'once' && x[id].under === `approval:${apC.id}`) && decided(x[via]),
    `xbind's sweep took the rest of ${nameC}'s — the plain two and the other that read the web: all four allowed (${[ids.cp1, ids.cp2, ids.cw2].map((id) => `${x[id].state}/${x[id].under}`).join(', ')})`);
  const g1 = await waitG((g) => !g.lines.some((l) => [ids.cp1, ids.cp2, ids.cw1, ids.cw2].includes(l.id)), `${nameC}'s lines leave the group`, 30000).catch(() => null);
  check(!!g1, `all of ${nameC}'s lines leave the group`);
  check(['dp1', 'dp2', 'dw1', 'dw2'].every((k) => x[ids[k]].state === 'pending') && !!g1 && g1.count === 4, `${D}'s four still wait, the group's lines (${g1 && g1.count})`);

  // ---- (c) a single plain sheet: D's first plain request, "every change" on its own sheet — its readWeb ones stay ----
  await page.click(`${DOCK} [data-needs]`);
  await page.locator(`${DOCK} bx-agent-needs li[data-id="${ids.dp1}"] button`, { hasText: 'Review…' }).click();
  await page.waitForSelector(`${SHEET} [role="dialog"]`);
  const sheet = () => page.evaluate(() => { const r = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-approve').shadowRoot; return { action: (r.querySelector('[data-row="action"]') || {}).textContent || '', text: r.textContent.replace(/\s+/g, ' '), wider: !!r.querySelector('[data-row="standing"]') }; });
  const sh0 = await sheet();
  check(sh0.action.includes(`PUT /api/${D}/owner`) && !sh0.text.includes(READ_WEB), `the tray's Review… opens ${ids.dp1}'s own sheet over the dock — a plain request: no banner (${sh0.action})`);
  await page.locator(`${SHEET} [data-choice="tile"] input[aria-disabled="false"]`).click({ timeout: 10000 });
  await page.locator(`${SHEET} button[data-allow="tile"][aria-disabled="false"]`).click({ timeout: 10000 });
  await R.until(async () => (await sheet()).wider, 'the sheet\'s second step', 10000, 50);
  s0 = sent.length;
  await page.locator(`${SHEET} button[data-allow="tile"][aria-disabled="false"]`).click({ timeout: 10000 });
  await R.until(async () => answers[ids.dp1], 'the sheet\'s approve answered', 30000, 50);
  const sC = sent.slice(s0);
  x = await byId();
  const apD = ((((await call('GET', '/delegate/approvals')).data) || {}).approvals || []).find((a) => a.tile === D && a.scope === 'tile');
  check(sC.length === 1 && sC[0].id === ids.dp1 && sC[0].body && sC[0].body.grant === 'hour' && sC[0].body.scope === 'tile' && decided(x[ids.dp1]) && !x[ids.dp1].preview.readWeb,
    `the single sheet sent {grant: "hour", scope: "tile"} for the plain request (${JSON.stringify(sC.map((y) => [y.id, y.body && y.body.grant, y.body && y.body.scope]))})`);
  check(!!apD && JSON.stringify(((answers[ids.dp1] || {}).swept || []).map((r) => r.id)) === JSON.stringify([ids.dp2]) && decided(x[ids.dp2]) && x[ids.dp2].under === `approval:${apD.id}`,
    `…it swept ${D}'s other plain request (${x[ids.dp2].state}/${x[ids.dp2].under})`);
  check(x[ids.dw1].state === 'pending' && x[ids.dw2].state === 'pending', `…and NOT the two that read the web: they still wait for a decision where the banner shows (${x[ids.dw1].state}, ${x[ids.dw2].state})`);
  for (let i = 0; i < 4 && await page.$(`${SHEET} [role="dialog"]`); i++) { await page.keyboard.press('Escape'); await settle(page); }
  const g2 = await waitG((g) => g.count === 2, 'the two that read the web, the group\'s lines', 30000);
  check(JSON.stringify(g2.lines.map((l) => l.id)) === JSON.stringify([ids.dw1, ids.dw2]) && g2.lines.every((l) => l.web) && g2.banner === READ_WEB, 'the foot\'s group: the two that read the web, under the banner');
  await keep(page, 'dock-group-web-after');
}

async function dockGroup(browser) {
  const { check, skip, done } = checker('dock-group');
  const why = R.noHolder();
  if (why) { skip(`several tile calls as one approval in the dock's foot: ${why}`); done(); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1280, height: 900 } });
  await ctx.addInitScript(clickLog);
  page.on('pageerror', (e) => log(`dockGroup: PAGE ERROR ${e.message}`));
  const call = R.caller(ctx);
  const found = await R.snapshot(call);
  // off the wire: every decision the page sent, in order, and what xbind answered to each approve
  const sent = [], answers = {};
  page.on('request', (q) => {
    const m = /\/api\/xbin\/delegate\/requests\/([^/?]+)\/(approve|deny)$/.exec(q.url());
    if (!m || q.method() !== 'POST') return;
    let body = null;
    try { body = q.postDataJSON(); } catch { /* none */ }
    sent.push({ id: decodeURIComponent(m[1]), verb: m[2], body });
  });
  page.on('response', async (s) => {
    const m = /\/api\/xbin\/delegate\/requests\/([^/?]+)\/approve$/.exec(s.url());
    if (m && s.request().method() === 'POST') answers[decodeURIComponent(m[1])] = await s.json().catch(() => null);
  });
  const since = (n) => sent.slice(n).map((x) => `${x.verb} ${x.id}`);
  const clicksFrom = (n) => page.evaluate((k) => window.__dgClicks.slice(k), n);
  const nClicks = () => page.evaluate(() => window.__dgClicks.length);
  const group = () => page.evaluate(readGroup);
  const waitG = (pred, label, timeout = 15000) => R.until(async () => { const g = await group(); return g && pred(g) ? g : null; }, label, timeout, 50);
  // after a decision xbin tells the agent, and each of its turns on that word holds what waits here (D381) — the scripted
  // model answers those word by word, a turn after another: what the pass reads or clicks next waits them out
  const TURNS = 120000;
  const all = async () => ((((await call('GET', '/delegate/requests?all=1')).data) || {}).requests || []);
  const byId = async () => Object.fromEntries((await all()).map((r) => [r.id, r]));
  let feed = null, mcpWas = null;
  try {
    if ((await R.shipped(call)) !== R.AGENT) throw new Error(`this xbind ships no ${R.AGENT}`);
    await R.connectModel(call);
    await R.agentOn(call);
    await R.nothingWaits(call);
    const stamp = Date.now().toString(36).slice(-5);
    const A = `apps/ledger-${stamp}`, B = `apps/orders-${stamp}`; // the person's own static tiles: a write to either asks them
    const C = `apps/inbox-${stamp}`, D = `apps/tasks-${stamp}`; // (the part after the conversation read an outside server: webPart)
    for (const [p, title] of [[A, 'Ledger'], [B, 'Orders'], [C, 'Inbox'], [D, 'Tasks']]) {
      const r = await call('POST', '/create', { path: p, runtime: 'static', title });
      if (r.status !== 200) throw new Error(`creating ${p}: ${r.status} ${r.text.slice(0, 200)}`);
    }
    // an outside MCP server the admin lists (on a private network: the pass's own, on 127.0.0.2), and the person's MCP on —
    // before the conversation's session opens, so its reach offers the MCP tools (webPart reads the server's tools)
    mcpWas = { ws: (((await call('GET', '/delegate/workspace')).data) || {}).mcp || {}, mine: !!(((await call('GET', '/delegate/state')).data) || {}).mcp };
    feed = await fakeMcp(FEED_PORT);
    const lw = await call('PUT', '/delegate/workspace', { mcp: { mode: 'listed', servers: [{ id: 'dg-feed', name: 'Feed', url: `http://127.0.0.2:${FEED_PORT}/mcp`, auth: 'none', privateNetwork: true, plainHttp: true }] } });
    const on = await call('PUT', '/delegate/state', { mcp: true });
    if (lw.status !== 200 || on.status !== 200) throw new Error(`listing the outside server: ${lw.status} ${lw.text.slice(0, 200)} / ${on.status} ${on.text.slice(0, 200)}`);
    await page.goto(`${URL}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    const f = await R.agentFrame(page);
    await R.pickMain(f);
    const sid = await f.evaluate(() => globalThis.wsAgentPage.testApi().sel);
    const wsCall = (m, p, d) => call(m, `/api/${R.AGENT}${p}`, d);

    // ---- a brief on A: its start is filed in the calls' turn (a guarded kind keeps its own sheet) ----
    const said0 = await R.say(f, `Brief a tile agent for the ledger.\nws: ${j('tile_agent_brief', { tile: A, goal: "Show this month's total on the ledger page", done_when: "The page shows the sum of this month's items.", leave_alone: 'The items themselves.', check_by: 'Open the page and add two items.' })}`, 120000);
    const brief = ((((await wsCall('GET', `/ws/sessions/${sid}/cards`)).data) || {}).briefs || []).find((b) => b.tile === A);
    if (!brief) throw new Error(`no brief for ${A}: ${said0.slice(0, 300)}`);

    // ---- 1. one turn: nine tile calls, the start, a wait for xbin's word of a decision, then one call more ----
    const MULTI = JSON.stringify({ rows: [{ name: 'rent', due: '2027-01-01' }, { name: 'power', due: '2027-01-05' }] }, null, 2);
    const CALLS = [
      ['n1', { tile: A, method: 'PUT', path: '/note', body: '{"note":"standup at 10"}', why: 'Set the note to the stand-up time' }],
      ['n2', { tile: A, method: 'PUT', path: '/note', body: '{"note":"standup at 11"}', why: 'Move the stand-up an hour later' }],
      ['n3', { tile: A, method: 'PUT', path: '/note', body: '{"note":"standup at noon"}', why: 'Move it to noon' }],
      ['w', { tile: A, method: 'POST', path: '/items', body: '{"name":"pay​rent"}', why: 'Add the rent item' }], // a hidden character in its body: warned
      ['d', { tile: A, method: 'DELETE', path: '/items/7', why: 'Remove the old item' }],
      ['h', { tile: A, method: 'POST', path: '/import', body: MULTI, why: 'Import the two bills' }], // several lines: held until opened
      ['b1', { tile: B, method: 'PUT', path: '/title', body: '{"title":"Q1 orders"}', why: 'Rename the board' }],
      ['b2', { tile: B, method: 'POST', path: '/orders', body: '{"sku":"A-12","qty":3}', why: 'Add an order' }],
      ['b3', { tile: B, method: 'PATCH', path: '/orders/4', body: '{"qty":5}', why: 'Change an order' }],
    ];
    const LATE = { tile: A, method: 'POST', path: '/late', body: '{"note":"filed after"}', why: 'One more, once the first were decided' };
    const script = [...CALLS.map(([, a]) => j('tile_call', a)), j('tile_agent_start', { brief: brief.id }), 'wait approved by your person', j('tile_call', LATE)].join(' ;; ');
    // the tray over the foot while the turn files (an overlay: the foot stays a strip) — the group is drawn once xbind lists them all
    await page.click(`${DOCK} [data-needs]`);
    await page.waitForSelector(`${DOCK} bx-agent-needs`);
    await f.fill(R.TA, `Make the ledger and orders changes.\nws: ${script}`);
    await f.press(R.TA, 'Enter');
    await f.waitForFunction((w) => [...document.querySelectorAll('.wsp-main .bxc-row[data-kind="assistant"]')].some((x) => x.textContent.includes(w)) && !document.querySelector('bx-chat-composer[busy]'), WAIT_WORDS, { timeout: 180000, polling: 100 });
    const p1 = (await all()).filter((r) => r.state === 'pending');
    const key = (a) => `${a.tile}|${a.method}|/api/${a.tile}${a.path}|${a.body || ''}`;
    const ids = Object.fromEntries(CALLS.map(([k, a]) => [k, (p1.find((r) => `${r.tile}|${r.method}|${r.target}|${r.body || ''}` === key(a)) || {}).id]));
    const start = p1.find((r) => r.kind === 'session');
    if (!CALLS.every(([k]) => ids[k])) {
      const tools = ((((await wsCall('GET', `/runs/${sid}/view`)).data) || {}).messages || []).filter((m) => m.role === 'tool').map((m) => `${m.name}: ${String(m.content || '').slice(0, 160)}`);
      throw new Error(`the turn filed ${p1.length} requests, not the nine calls and the start: ${JSON.stringify(ids)} — its tools said ${JSON.stringify(tools)}`);
    }
    check(true, `the agent's own tile_call filed the nine calls in one turn (six on ${A}, three on ${B}) — ten waiting is a conversation's most (wsOpenMax), so thirteen can't be filed`);
    check(!!start && start.state === 'pending', `…and in the same turn its tile_agent_start, a guarded kind (${start ? start.id : JSON.stringify(p1.map((r) => r.kind))})`);
    const order = CALLS.map(([k]) => ids[k]);
    const waits = await R.until(async () => { const w = await f.evaluate(() => globalThis.wsAgentPage.testApi().waits); return w.length >= p1.length ? w : null; }, 'the page says all ten wait in the conversation', 30000, 100);
    check(p1.every((r) => waits.includes(r.id)), `the page says all ten wait in the conversation on screen, the start among them (${waits.length})`);
    await R.until(async () => { const rows = await page.$$eval(`${DOCK} bx-agent-needs li[data-id]`, (ls) => ls.map((l) => l.dataset.id)); return order.every((id) => rows.includes(id)); }, 'the dock lists every call (xbind\'s rows)', 30000, 100);

    // ---- 2. the tray closed: the foot shows ONE group; Allow waits as it appears, then arms ----
    await page.evaluate(watchFirst);
    await page.click(`${DOCK} [data-needs]`);
    const first = await (await page.waitForFunction(() => window.__dgFirst, null, { timeout: 15000, polling: 50 })).jsonValue();
    check(first.count === 9 && first.aria === 'true' && first.text === 'Allow 7' && first.armedLines === 0 && first.late === 0,
      `the first frame of the group: 9 lines, "Allow 7" aria-disabled, no line armed, none new (${JSON.stringify(first)})`);
    const g0 = await waitG((g) => g.allow && g.allow.aria === 'false', 'Allow arms');
    const line = (g, id) => g.lines.find((l) => l.id === id) || {};
    check((await page.$$(`${DOCK} bx-agent-foot ${G} [data-group]`)).length === 1 && g0.count === 9 && JSON.stringify(g0.lines.map((l) => l.id)) === JSON.stringify(order),
      `ONE group in the foot, the nine calls as its lines in the order filed (${g0.lines.length})`);
    check(g0.heading === 'Your agent asks for 9 changes in 2 tiles', `its heading (${g0.heading})`);
    check(!g0.lines.some((l) => l.id === start.id) && !(await page.$(`${G} li[data-id="${start.id}"]`)), 'the tile agent\'s start is not a line of the group (a guarded kind keeps its own sheet)');
    const H = line(g0, ids.h), Wl = line(g0, ids.w);
    check(H.held && !H.ticked && !H.checked && H.boxOff && H.heldNote === 'Open it to read what it sends — then it can be allowed' && !H.inline,
      `the several-line body is held: unticked, its box off, "open it" (${JSON.stringify(H)})`);
    check(Wl.caution && !Wl.ticked && !Wl.held && !Wl.boxOff && /hidden characters/.test(Wl.warn || ''), `the body with a hidden character is warned and starts unticked (${JSON.stringify({ caution: Wl.caution, ticked: Wl.ticked, warn: Wl.warn })})`);
    check(['n1', 'n2', 'n3', 'd', 'b1', 'b2', 'b3'].every((k) => line(g0, ids[k]).ticked && line(g0, ids[k]).checked) && g0.lines.every((l) => l.armed === 'yes' && !l.late),
      'every other line ticked; all armed, none new');
    check(line(g0, ids.n1).inline === '{"note":"standup at 10"}' && line(g0, ids.n1).what === `PUT /api/${A}/note`, `a short body on the line itself, the exact call beside its tile (${line(g0, ids.n1).what} ${line(g0, ids.n1).inline})`);
    check(g0.allow.text === 'Allow 7' && g0.deny.text === 'Deny all' && g0.unticked === '2 requests not ticked stay waiting: they are not allowed or denied.',
      `Allow 7 (nine lines, the held and the warned unticked), Deny all, and the unticked said (${g0.allow.text} / ${g0.deny.text} / ${g0.unticked})`);
    const nameA = line(g0, ids.n1).name, nameB = line(g0, ids.b1).name;
    check(JSON.stringify(g0.always.map((a) => a.text)) === '["Always, this exact action (3)"]', `"Always, this exact action" once, for the three same calls (${JSON.stringify(g0.always.map((a) => a.text))})`);
    check(JSON.stringify(g0.tiles.map((t) => [t.tile, t.text])) === JSON.stringify([[A, `Always, every change to ${nameA} (6)`], [B, `Always, every change to ${nameB} (3)`]]),
      `"Always, every change to …" for each tile with its count (${JSON.stringify(g0.tiles.map((t) => t.text))})`);
    await keep(page, 'dock-group-1280');
    await scrollList(page, 'end'); // (B's lines, below the list's fold)
    await keep(page, 'dock-group-1280-end');
    await scrollList(page, 'top');

    // ---- 6. the same group at 430 px: nothing sideways, every line's Deny on screen ----
    await page.setViewportSize({ width: 430, height: 900 });
    await settle(page);
    const fit = await page.evaluate(() => {
      const r = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot').shadowRoot.querySelector('bx-agent-group').shadowRoot;
      const d = r.querySelector('[data-group]');
      const hit = (x, y) => { let root = document, el = null; for (let i = 0; i < 12; i++) { const n = root.elementFromPoint(x, y); if (!n || n === el) break; el = n; if (!n.shadowRoot) break; root = n.shadowRoot; } return el; };
      const denies = [...r.querySelectorAll('li[data-id]')].map((l) => {
        l.scrollIntoView({ block: 'nearest' });
        const b = l.querySelector('button[data-deny]'), x = b.getBoundingClientRect(), at = hit(x.x + x.width / 2, x.y + x.height / 2);
        return { id: l.dataset.id, w: Math.round(x.width), right: Math.round(x.right), on: !!at && (at === b || b.contains(at)) };
      });
      return { sw: d.scrollWidth, cw: d.clientWidth, page: document.documentElement.scrollWidth, vw: innerWidth, denies };
    });
    check(fit.sw <= fit.cw && fit.page <= fit.vw, `430 px: no horizontal overflow of the group (${fit.sw} ≤ ${fit.cw}) nor of the page (${fit.page} ≤ ${fit.vw})`);
    check(fit.denies.length === 9 && fit.denies.every((x) => x.on && x.w > 0 && x.right <= fit.vw), `430 px: every line's Deny on screen and the one thing at its middle (${JSON.stringify(fit.denies.filter((x) => !x.on || x.right > fit.vw))})`);
    await scrollList(page, 'top');
    await keep(page, 'dock-group-430');
    await page.setViewportSize({ width: 1280, height: 900 });
    await settle(page);

    // ---- 3. two lines unticked: Allow 5, and it waits again ----
    let c0 = await nClicks();
    await page.locator(`${G} li[data-id="${ids.n2}"] input[type=checkbox]`).click();
    await settle(page);
    await page.locator(`${G} li[data-id="${ids.n3}"] input[type=checkbox]`).click();
    await settle(page);
    const un = await clicksFrom(c0);
    check(un.length === 2 && un[0].after.allowText === 'Allow 6' && un[0].after.allow === 'true' && un[1].after.allowText === 'Allow 5' && un[1].after.allow === 'true',
      `each untick: Allow counts down and waits again at once (${JSON.stringify(un.map((x) => x.after))})`);
    const g1 = await waitG((g) => g.allow.aria === 'false', 'Allow arms again');
    check(g1.allow.text === 'Allow 5' && !line(g1, ids.n2).ticked && !line(g1, ids.n3).ticked && g1.count === 9 && g1.unticked === '4 requests not ticked stay waiting: they are not allowed or denied.',
      `re-armed: Allow 5, the two unticked still lines (${g1.allow.text}; ${g1.unticked})`);

    // ---- 8. Enter on the focused, armed Allow answers nothing ----
    c0 = await nClicks();
    let s0 = sent.length;
    const focused = await page.evaluate(() => { const r = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot').shadowRoot.querySelector('bx-agent-group').shadowRoot; const a = r.querySelector('button[data-group-allow]'); a.focus(); return r.activeElement === a && a.getAttribute('aria-disabled') === 'false'; });
    await page.keyboard.press('Enter');
    await settle(page);
    const stillAll = (await all()).filter((r) => order.includes(r.id) && r.state === 'pending').length; // (a round trip after the press)
    check(focused && (await clicksFrom(c0)).length === 0 && sent.length === s0 && stillAll === 9, `Enter on the focused, armed Allow: no click, nothing sent, all nine still wait (focused ${focused}, ${since(s0).join(', ') || 'nothing sent'})`);

    // ---- 4. "Always, every change to B": its second step, then one approve — B's other two allowed under it ----
    await waitG((g) => (g.tiles.find((t) => t.tile === B) || {}).aria === 'false', `"Always, every change to ${nameB}" arms`);
    c0 = await nClicks();
    s0 = sent.length;
    await page.locator(`${G} button[data-always-tile="${B}"]`).click();
    await settle(page);
    const step = await group();
    const wc = (await clicksFrom(c0)).pop() || {};
    check(!!step.wider && step.wider.heading === `Allow every change to ${nameB}?` && /It also allows the 2 other requests for this tile waiting here\./.test(step.wider.text) && step.wider.back.text === 'Go back'
      && step.wider.allow.text === 'Allow every change' && JSON.stringify(step.wider.dur) === '[true,false]' && (wc.after || {}).wider === 'true' && sent.length === s0,
      `its second step: what it means, "It also allows the 2 other requests for this tile waiting here", For one hour picked, Go back, "Allow every change" waiting — and nothing sent (${step.wider && step.wider.heading}; ${JSON.stringify(wc.after)})`);
    await keep(page, 'dock-group-wider');
    await waitG((g) => g.wider && g.wider.allow.aria === 'false', '"Allow every change" arms');
    await page.locator(`${G} button[data-wider-allow]`).click();
    const g2 = await waitG((g) => !g.wider && !g.lines.some((l) => [ids.b1, ids.b2, ids.b3].includes(l.id)), 'B\'s lines leave the group', 30000);
    const s4 = sent.slice(s0);
    check(s4.length === 1 && s4[0].id === ids.b1 && s4[0].verb === 'approve' && s4[0].body && s4[0].body.grant === 'hour' && s4[0].body.scope === 'tile',
      `one approve sent, for ${nameB}'s first line, every change for an hour (${JSON.stringify(s4)})`);
    const swept = ((answers[ids.b1] || {}).swept || []).map((r) => r.id).sort();
    check(JSON.stringify(swept) === JSON.stringify([ids.b2, ids.b3].sort()), `xbind's answer: its standing approval allowed B's other two (swept ${JSON.stringify(swept)})`);
    const ap = ((((await call('GET', '/delegate/approvals')).data) || {}).approvals || []).find((a) => a.tile === B && a.scope === 'tile');
    let x = await byId();
    check(!!ap && decided(x[ids.b1]) && x[ids.b1].grant === 'hour' && !x[ids.b1].under, `${ids.b1} approved by the person: every change to ${B}, for an hour (${x[ids.b1].state} ${x[ids.b1].grant}; approval ${ap && ap.id})`);
    check(!!ap && [ids.b2, ids.b3].every((id) => decided(x[id]) && x[id].grant === 'once' && x[id].under === `approval:${ap.id}`),
      `B's other two approved once, under that approval (${[ids.b2, ids.b3].map((id) => `${x[id].state}/${x[id].grant}/${x[id].under}`).join(', ')})`);
    check(['n1', 'n2', 'n3', 'w', 'd', 'h'].every((k) => x[ids[k]].state === 'pending') && g2.count === 6 && !g2.tiles.some((t) => t.tile === B),
      `${A}'s six still wait, still the group's lines (${g2.count})`);
    await keep(page, 'dock-group-after-tile');

    // ---- 3 (late). the agent, told, files one call more: it joins at the end marked new; Allow waits; a trusted click answers nothing ----
    const late = await (await page.waitForFunction(() => {
      const r = document.querySelector('bx-agent-dock')?.shadowRoot?.querySelector('bx-agent-foot')?.shadowRoot?.querySelector('bx-agent-group')?.shadowRoot;
      const l = r && r.querySelector('li[data-late]');
      if (!l) return null;
      const a = r.querySelector('button[data-group-allow]'), b = a.getBoundingClientRect();
      return { id: l.dataset.id, armed: l.dataset.armed, ticked: l.hasAttribute('data-ticked'), chip: (l.querySelector('.new') || {}).textContent, aria: a.getAttribute('aria-disabled'), text: a.textContent.trim(),
        x: b.x + b.width / 2, y: b.y + b.height / 2, last: [...r.querySelectorAll('li[data-id]')].pop().dataset.id, n: r.querySelectorAll('li[data-id]').length };
    }, null, { timeout: 120000, polling: 'raf' })).jsonValue();
    c0 = await nClicks();
    s0 = sent.length;
    await page.mouse.click(late.x, late.y);
    await settle(page);
    const lc = (await clicksFrom(c0)).filter((c) => /\[data-group-allow\]/.test(c.on));
    check(late.armed === 'no' && late.ticked && late.chip === 'new' && late.last === late.id && late.n === 7 && late.aria === 'true' && late.text === 'Allow 3',
      `a call filed while the group is open joins at the end, ticked, marked "new", and Allow waits again (${JSON.stringify({ ...late, x: undefined, y: undefined })})`);
    await scrollList(page, late.id);
    await keep(page, 'dock-group-late');
    await waitG((g) => g.allow.aria === 'false', 'Allow arms after the late arrival', TURNS); // (once the turn that filed it ended: D381)
    x = await byId();
    check(lc.length === 1 && lc[0].trusted && lc[0].at.allow === 'true' && sent.length === s0 && x[late.id] && x[late.id].state === 'pending' && x[late.id].target === `/api/${A}/late`,
      `a trusted click on Allow at that moment answers nothing: no approve sent, the late call (${x[late.id] && x[late.id].method} ${x[late.id] && x[late.id].target}) still waits (${JSON.stringify(lc)})`);

    // ---- 5. one click on Allow: exactly the ticked, armed lines, once each, oldest first; the unticked wait ----
    s0 = sent.length;
    await page.locator(`${G} button[data-group-allow][aria-disabled="false"]`).click();
    const g3 = await waitG((g) => g.count === 4, 'the three allowed leave the group', 30000);
    const s5 = sent.slice(s0);
    check(JSON.stringify(s5.map((y) => `${y.verb} ${y.id}`)) === JSON.stringify([ids.n1, ids.d, late.id].map((id) => `approve ${id}`)) && s5.every((y) => y.body && y.body.grant === 'once' && !y.body.scope),
      `Allow 3 sent exactly the ticked lines' approves, each once, oldest first (${JSON.stringify(s5.map((y) => [y.id, y.body && y.body.grant]))})`);
    x = await byId();
    check([ids.n1, ids.d, late.id].every((id) => decided(x[id]) && x[id].grant === 'once' && !x[id].under), `…xbind: those three approved once (${[ids.n1, ids.d, late.id].map((id) => `${x[id].state}/${x[id].grant}`).join(', ')})`);
    check(['n2', 'n3', 'w', 'h'].every((k) => x[ids[k]].state === 'pending') && JSON.stringify(g3.lines.map((l) => l.id)) === JSON.stringify([ids.n2, ids.n3, ids.w, ids.h]),
      `the unticked two, the warned and the held still wait, the group's lines (${['n2', 'n3', 'w', 'h'].map((k) => x[ids[k]].state).join(', ')})`);

    // ---- the held line opened: its whole body, ticked, Allow waits again; then allowed ----
    c0 = await nClicks();
    await page.locator(`${G} li[data-id="${ids.h}"] button.more`).click();
    await settle(page);
    const op = (await clicksFrom(c0)).pop() || {};
    const g4 = await waitG((g) => !g.hold, 'the agent\'s turns on the three allowed end', TURNS);
    const Ho = line(g4, ids.h);
    check(!Ho.held && Ho.ticked && Ho.checked && !Ho.boxOff && Ho.body === flat(MULTI) && (op.after || {}).allowText === 'Allow 1' && (op.after || {}).allow === 'true',
      `opened, the held line shows its whole body and is ticked; Allow 1 waits again (${JSON.stringify({ held: Ho.held, ticked: Ho.ticked, after: op.after })})`);
    // (what of the opened body the list shows at the moment it is ticked — logged: the rule ticks it on the open alone)
    const inView = await page.evaluate((id) => {
      const r = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot').shadowRoot.querySelector('bx-agent-group').shadowRoot;
      const b = r.querySelector(`li[data-id="${CSS.escape(id)}"] .detail pre.body`).getBoundingClientRect(), l = r.querySelector('.in').getBoundingClientRect();
      return { body: [Math.round(b.top), Math.round(b.bottom)], list: [Math.round(l.top), Math.round(l.bottom)], whole: b.top >= l.top && b.bottom <= l.bottom };
    }, ids.h);
    log(`dockGroup: the opened body at its tick: ${JSON.stringify(inView)}`);
    await scrollList(page, ids.h);
    await keep(page, 'dock-group-held-open');
    await waitG((g) => g.allow.aria === 'false' && g.allow.text === 'Allow 1', 'Allow 1 arms', TURNS);
    s0 = sent.length;
    await page.locator(`${G} button[data-group-allow][aria-disabled="false"]`).click();
    await waitG((g) => g.count === 3, 'the opened line leaves the group', 30000);
    x = await byId();
    check(JSON.stringify(since(s0)) === JSON.stringify([`approve ${ids.h}`]) && decided(x[ids.h]) && x[ids.h].grant === 'once', `…allowed once — xbind took it with its whole text shown (${x[ids.h].state}; ${since(s0).join(', ')})`);

    // ---- the warned line's own Deny ----
    s0 = sent.length;
    await page.locator(`${G} li[data-id="${ids.w}"] button[data-deny]`).click({ timeout: TURNS }); // (enabled once the agent's turn on the last one ended)
    const g5 = await waitG((g) => g.count === 2, 'the denied line leaves the group', 30000);
    x = await byId();
    check(JSON.stringify(since(s0)) === JSON.stringify([`deny ${ids.w}`]) && x[ids.w].state === 'denied' && JSON.stringify(g5.lines.map((l) => l.id)) === JSON.stringify([ids.n2, ids.n3]),
      `a line's own Deny denies that one (${x[ids.w].state})`);

    // ---- "Always, this exact action (2)": one approve, the other PUT /note allowed under it ----
    const g6 = await waitG((g) => g.always.length === 1 && g.always[0].aria === 'false', '"Always, this exact action" arms', TURNS);
    check(g6.always[0].text === 'Always, this exact action (2)' && g6.allow.text === 'Tick one to allow', `the two same calls left, unticked: "Always, this exact action (2)", Allow says to tick one (${g6.always[0].text} / ${g6.allow.text})`);
    s0 = sent.length;
    await page.locator(`${G} button[data-always]`).click();
    await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot')?.shadowRoot?.querySelector('bx-agent-group'), null, { timeout: 30000 });
    const s6 = sent.slice(s0);
    x = await byId();
    const ap2 = ((((await call('GET', '/delegate/approvals')).data) || {}).approvals || []).find((a) => a.tile === A && a.scope === 'call');
    check(s6.length === 1 && s6[0].id === ids.n2 && s6[0].body && s6[0].body.grant === 'always' && s6[0].body.scope === 'call' && decided(x[ids.n2]) && x[ids.n2].grant === 'always',
      `one approve, for the first of them: this call, until taken back (${JSON.stringify(s6)}; ${x[ids.n2].state})`);
    check(!!ap2 && ap2.method === 'PUT' && decided(x[ids.n3]) && x[ids.n3].grant === 'once' && x[ids.n3].under === `approval:${ap2.id}` && JSON.stringify(((answers[ids.n2] || {}).swept || []).map((r) => r.id)) === JSON.stringify([ids.n3]),
      `the other PUT /note allowed once under it (${x[ids.n3].state}/${x[ids.n3].grant}/${x[ids.n3].under}; approval ${ap2 && `${ap2.method} ${ap2.path}`})`);

    // ---- 7. the group gone: the start, a guarded kind, on its own sheet in the foot ----
    const own = await (await page.waitForFunction((id) => {
      const ft = document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot');
      const ex = ft && ft.shadowRoot.querySelector(`[data-foot-expanded][data-id="${CSS.escape(id)}"]`);
      return ex && ex.querySelector(':scope > bx-agent-approve') ? { kind: ex.dataset.kind || ft.dataset.kind, group: !!ft.shadowRoot.querySelector('bx-agent-group') } : null;
    }, start.id, { timeout: 30000 })).jsonValue();
    x = await byId();
    check(!own.group && x[start.id].state === 'pending', `the group gone, the foot shows the start on its own sheet, still waiting (${JSON.stringify(own)})`);
    await keep(page, 'dock-group-start-sheet');
    // (the start denied, as the person: the conversation's ten places free again for the next part)
    await call('POST', `/delegate/requests/${start.id}/deny`, {});
    await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-foot'), null, { timeout: 30000 });

    await webPart({ check, page, f, call, sent, answers, waitG, byId, feed, C, D });
  } catch (e) {
    check(false, `the pass stopped: ${e.message}`); // (said as a FAIL line: done() below would otherwise throw over it)
  } finally {
    await R.nothingWaits(call).catch(() => {});
    for (const a of ((((await call('GET', '/delegate/approvals').catch(() => ({}))).data) || {}).approvals || [])) if (/^apps\/(ledger|orders|inbox|tasks)-/.test(a.tile)) await call('DELETE', `/delegate/approvals/${a.id}`).catch(() => {});
    if (mcpWas) {
      const back = await call('PUT', '/delegate/workspace', { mcp: { mode: mcpWas.ws.mode || 'off', servers: mcpWas.ws.servers || [] } });
      const mine = await call('PUT', '/delegate/state', { mcp: mcpWas.mine });
      check(back.status === 200 && mine.status === 200, `the outside server unlisted, MCP as it was (${mcpWas.ws.mode || 'off'}; the person's ${mcpWas.mine}) (${back.status} ${mine.status})`);
    }
    if (feed) feed.close();
    await ctx.close();
    await R.putBackChecked(browser, found, check);
    done();
  }
}

module.exports = { dockGroup };

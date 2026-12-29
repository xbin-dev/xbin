// hack/ui-harness/passes/wsseveral.js — the workspace agent starts one tile
// agent on several tiles (D441; docs/protocol/delegation.md §A start on
// several tiles), against a production-mode xbind of its own (journey.js
// boot: --isolate, the release's build of the workspace agent, the scripted
// model and the scripted coding agent).
//
// "One order number everywhere": its brief names six tiles, each with why.
// The approval shows a row for each — who else can change it, that another
// agent works there now — and Allow waits until every row was on screen.
// One is taken out, the rest is allowed: ONE approval. The tile agent runs in
// real sandboxes, writes in the five it has and is told which it hasn't,
// asks nobody anything, and the workspace agent reports. "Also invoices":
// the same session goes on, on six, by one approval that shows what is added.
//
// Screenshots (out/ws-several-*.png) of the card, the list of what waits, the
// sheet and its end, at 1440 and 390, dark and light. Needs HARNESS_ISOLATE=1,
// make sealed.
'use strict';
const path = require('path');
const { fs, checker, log, shot, sleep } = require('../lib');
const J0 = require('./journey');
const R = require('./wsagentpage');
const { toggleApprovals } = require('./dockpanel');

const DOCK = 'bx-agent-dock';
const SHEET = `${DOCK} bx-agent-approve`;
const pass = () => require('crypto').randomBytes(12).toString('base64url'); // (made per run, never logged)
const PERSON = { id: 'ada', name: 'Ada Admin', password: pass() };
const ORDERS = 'apps/orders', INVOICES = 'apps/invoices', SHOP = 'apps/shop', STOCK = 'apps/stock', RETURNS = 'apps/returns', ITEMS = 'lib/items', REPORTS = 'apps/quarterly-revenue-reconciliation';
const ALL = [ORDERS, INVOICES, REPORTS, SHOP, STOCK, RETURNS, ITEMS];
const NEEDS = [
  { tile: ORDERS, why: 'it makes the number and stores it' },
  { tile: SHOP, why: 'it calls the orders API and shows the number to a customer' },
  { tile: STOCK, why: 'it books what an order takes, by its number' },
  { tile: RETURNS, why: 'a return names the order it belongs to' },
  { tile: REPORTS, why: 'its table is grouped by the number, and its export writes it as a number' },
  { tile: ITEMS, why: 'the type that holds the number, which the others use' },
];
const FIRST = [ORDERS, REPORTS, RETURNS, SHOP, STOCK, ITEMS]; // the first where it starts, then sorted
const write = (tiles, word) => tiles.map((t) => `printf '<h1>${word}</h1>\\n' > ../../${t}/index.html`).join(' && ');
const BRIEF = { tiles: NEEDS, goal: `Make the order number a string everywhere, so that "0042" stays "0042".\nfakeacp-steps: ${write(FIRST.filter((t) => t !== RETURNS), 'one')} ||| (printf x > ../returns/index.html) 2>/dev/null && echo wrote returns || echo left returns alone`,
  done_when: 'An order made in the shop as 0042 shows as 0042 in every tile that names it.', leave_alone: 'The layout of the pages, and any order that is there already.',
  check_by: 'Make an order in the shop and read its number in each of the tiles.' };
const ALSO = { tiles: [...NEEDS.filter((n) => n.tile !== RETURNS), { tile: INVOICES, why: 'it prints the number on every invoice' }],
  goal: `Print the order number as a string on the invoices too.\nfakeacp-steps: ${write([INVOICES], 'two')} && echo invoices done`, done_when: 'An invoice shows 0042.', leave_alone: 'The amounts.', check_by: 'Open an invoice.' };
const ws = (words, steps) => `${words}\nws: ${steps.join(' ;; ')}`;
const j = (name, args) => `${name} ${JSON.stringify(args)}`;
const until = async (fn, ms = 60000, every = 200) => { const end = Date.now() + ms; for (;;) { const v = await fn(); if (v || Date.now() > end) return v; await sleep(every); } };
const textOf = (h) => h.evaluate((el) => { const deep = (n) => { let t = ''; for (const c of (n.shadowRoot || n).childNodes) t += c.nodeType === 3 ? c.textContent : c.nodeType === 1 && c.localName !== 'style' ? ' ' + deep(c) : ''; return t; }; return deep(el).replace(/\s+/g, ' ').trim(); });

async function login(browser, X, who, opts = {}) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1, ...opts });
  const page = await ctx.newPage();
  page.on('pageerror', (e) => log(`wsSeveral: PAGE ERROR ${e.message}`));
  await page.goto(`${X.url}/login`);
  await page.fill('input[name=username]', who.id);
  await page.fill('input[name=password]', who.password);
  await Promise.all([page.waitForNavigation(), page.click('button')]);
  return { ctx, page };
}
const caller = (ctx, X) => async (method, p, data) => {
  const r = await ctx.request.fetch(`${X.url}${p.startsWith('/api/') ? p : `/api/xbin${p}`}`, { method, ...(data !== undefined ? { data } : {}), failOnStatusCode: false, timeout: 120000 });
  const text = await r.text(); let json = null;
  try { json = JSON.parse(text); } catch { /* not JSON */ }
  return { status: r.status(), data: json, text };
};
const LOOKS = [['dark', 1440], ['light', 1440], ['dark', 390], ['light', 390]];
const tag = (scheme, width) => `-${scheme}-${width}`;

// the sheet's rows as they stand
const rowsOf = (P) => P.$$eval(`${SHEET} [data-tiles] [data-tile]`, (ls) => ls.map((l) => ({ tile: l.dataset.tile, name: l.querySelector('b').textContent, on: l.querySelector('input').checked, locked: l.querySelector('input').disabled,
  why: l.querySelector('[data-see="why"]').textContent, facts: [...l.querySelectorAll('.chip')].map((c) => c.textContent.trim()) })));
const heading = (P) => P.$eval(`${SHEET} h2`, (h) => h.textContent.trim());
const allow = (P) => P.$eval(`${SHEET} button[data-allow]`, (b) => ({ label: b.textContent.trim(), on: b.getAttribute('aria-disabled') === 'false' }));
const unread = (P) => P.$eval(`${SHEET} [data-unread]`, (e) => e.textContent.trim()).catch(() => '');
const toEnd = (P) => P.$eval(`${SHEET} .in`, async (el) => { for (let y = 0; y <= el.scrollHeight; y += Math.max(40, el.clientHeight / 2)) { el.scrollTop = y; await new Promise((r) => { requestAnimationFrame(() => requestAnimationFrame(r)); }); } }); // (as a person reads: a part after the other)

// the plan's review, from the list of what waits (the dock shows it by itself once its turn ended)
async function openPlan(P) {
  const R0 = `${DOCK} bx-agent-changes [data-tiles]`;
  if (!(await P.waitForSelector(R0, { timeout: 4000 }).catch(() => null))) {
    await toggleApprovals(P);
    await P.locator(`${DOCK} bx-agent-needs li[data-kind="changeset"] button`, { hasText: 'Review' }).click();
    await P.waitForSelector(R0);
  }
}

async function wsSeveral(browser) {
  const { check, skip, done } = checker('ws-several');
  const why = J0.noJourney();
  if (why) { skip(`a tile agent on several tiles, started by the workspace agent (D441): ${why}`); done(); return; }
  const X = await J0.boot('several', { fake: { tile: ORDERS, args: ['--no-default-mode'] } });
  const contexts = [];
  const read = (t) => { try { return fs.readFileSync(path.join(X.ws, t, 'index.html'), 'utf8'); } catch { return ''; } };
  try {
    const { ctx, page } = await J0.openPage(browser, 'wsSeveral');
    contexts.push(ctx);
    await page.setViewportSize({ width: 1440, height: 900 });
    const J = J0.journey('several', () => page);
    await J0.firstLogin(J, page, X);
    await J0.firstRunSheet(J, page, PERSON);
    const call = caller(ctx, X);
    for (const t of ALL) { const made = await call('POST', '/create', { path: t, runtime: 'static', owner: 'user:ada', title: t.split('/').pop() }); if (made.status !== 200) throw new Error(`create ${t}: ${made.status} ${made.text}`); }
    for (const [id, tiles] of [['bob', [SHOP, STOCK]], ['carol', [STOCK]], ['dan', [STOCK]]]) {
      const u = await call('POST', '/users', { id, role: 'user', password: pass(), tiles: Object.fromEntries(tiles.map((t) => [t, 'terminal'])) });
      if (u.status >= 300) throw new Error(`user ${id}: ${u.status} ${u.text}`);
    }
    // another agent works on two of them now: the person's own, a session on both
    const other = await call('POST', '/term/sessions', { cwd: ORDERS, tiles: [ORDERS, ITEMS], kind: 'agent', provider: 'fake', home: 'fresh', mode: 'yolo' });
    check(other.status < 300, `the person's own session on two of them (${other.status} ${other.text.slice(0, 160)})`);
    const oid = (other.data || {}).id;
    await until(async () => ((await call('GET', `/term/sessions/${oid}`)).data || {}).status === 'idle', 60000);
    const pr = await call('POST', `/term/sessions/${oid}/prompt`, { text: 'fakeacp-steps: until [ -e /tmp/never ]; do sleep 0.2; done' });
    check(pr.status < 300, `it works (${pr.status} ${pr.text.slice(0, 120)})`);

    await page.goto(`${X.url}/xbin/agent`);
    await page.waitForSelector(`${DOCK} header`);
    const f = await R.agentFrame(page);
    const sid = await f.evaluate(() => globalThis.wsAgentPage.testApi().sel);
    const cards = async () => (await call('GET', `/api/${R.AGENT}/ws/sessions/${sid}/cards`)).data || {};
    const waiting = async () => (((await call('GET', '/delegate/requests')).data || {}).requests || []).filter((r) => r.state === 'pending');

    // ---- one brief on six tiles, one approval ----
    const t1 = await R.say(f, ws('order numbers are strings now, in every tile that has them', [j('tile_agent_brief', BRIEF)]), 120000);
    log(`wsSeveral: the brief's turn: ${t1.slice(0, 260)}`);
    const brief = ((await cards()).briefs || [])[0];
    check(!!brief && (brief.tiles || []).length === 6, `one brief on six tiles (${JSON.stringify(brief && brief.tiles)})`);
    const t2 = await R.say(f, ws('go ahead', [j('tile_agent_start', { brief: brief.id })]), 120000);
    log(`wsSeveral: the start's turn: ${t2.slice(0, 300)}`);
    const reqs = await waiting(), start = reqs[0];
    check(reqs.length === 1 && start.kind === 'session' && (start.tiles || []).join() === FIRST.join(), `one request on the six (${JSON.stringify(reqs.map((r) => [r.kind, r.tiles]))})`);

    for (const [scheme, width] of LOOKS) {
      const V = await login(browser, X, PERSON, { viewport: { width, height: 900 }, colorScheme: scheme });
      contexts.push(V.ctx);
      const P = V.page, L = `${width} px, ${scheme}`;
      await P.goto(`${X.url}/xbin/agent`);
      const vf = await R.agentFrame(P);
      await vf.waitForSelector('.wsc-brief', { timeout: 60000 });
      await vf.evaluate(() => document.querySelector('.wsc-brief').scrollIntoView({ block: 'start' }));
      await sleep(300);
      await shot(P, `ws-several-card${tag(scheme, width)}`, { fullPage: false });
      await toggleApprovals(P);
      await P.waitForSelector(`${DOCK} bx-agent-needs li[data-id="${start.id}"]`);
      await sleep(300);
      await shot(P, `ws-several-waits${tag(scheme, width)}`, { fullPage: false });
      if (scheme === 'dark') {
        const row = await P.$eval(`${DOCK} bx-agent-needs li[data-id="${start.id}"]`, (l) => ({ t: l.innerText.replace(/\s+/g, ' ').trim(), acts: [...l.querySelectorAll('.acts button')].map((b) => b.textContent.trim()) }));
        check(/Start an agent on 6 tiles/.test(row.t) && row.acts.includes('Review…') && row.acts.includes('Deny') && !row.acts.some((a) => /^(Start|Allow)/.test(a)), `${L}: a row of what waits, by its number, opened to be allowed (${JSON.stringify(row)})`);
      }
      await toggleApprovals(P);
      await vf.click('.wsc-brief [data-marker="approval"]');
      await P.waitForSelector(`${SHEET} [data-tiles]`);
      await sleep(750);
      await shot(P, `ws-several-sheet${tag(scheme, width)}`, { fullPage: false });
      const first = await allow(P), said = await unread(P), seenAll = first.on;
      await toEnd(P); await sleep(200);
      await shot(P, `ws-several-sheet-end${tag(scheme, width)}`, { fullPage: false });
      const wide = await P.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1);
      const over = await P.$eval(`${SHEET} .in`, (el) => el.scrollWidth - el.clientWidth);
      check(wide && over <= 1, `${L}: nothing past an edge (${over})`);
      if (width === 390 && scheme === 'dark') check(!seenAll && said === 'Scroll to the last tile to allow it' && (await allow(P)).on, `${L}: Allow waits until every row was on screen (${JSON.stringify({ first, said, after: await allow(P) })})`);
      if (width === 1440 && scheme === 'dark') {
        const rows = await rowsOf(P);
        check(await heading(P) === 'Start an agent on 6 tiles?', `the sheet's question (${await heading(P)})`);
        check(rows.map((r) => r.tile).join() === FIRST.join() && rows.every((r) => r.on) && rows.filter((r) => r.locked).map((r) => r.tile).join() === ORDERS, `a row for each, all ticked, only the first fixed (${JSON.stringify(rows.map((r) => [r.tile, r.on, r.locked]))})`);
        check(rows.every((r) => r.why === `“${NEEDS.find((n) => n.tile === r.tile).why}”`), `why each is needed, quoted: the agent's words (${JSON.stringify(rows.map((r) => r.why))})`);
        const facts = Object.fromEntries(rows.map((r) => [r.tile, r.facts]));
        check(facts[SHOP].join() === 'bob can change it' && /^bob and 2 more can change it$/.test(facts[STOCK].join()) && !facts[RETURNS].length, `who else can change it (${JSON.stringify(facts)})`);
        check(facts[ORDERS].includes('an agent works there now') && facts[ITEMS].join() === 'an agent works there now', 'and where another agent works now');
        const home = await P.$eval(`${SHEET} [data-row="home"]`, (e) => e.innerText.replace(/\s+/g, ' '));
        check(/Trust these 2 tiles/.test(home) && /^bob shop stock carol stock dan stock Use a fresh home/.test(home.trim()), `one home question: each person once, with what they can change (${home.slice(0, 200)})`);
        check(!(await P.$(`${SHEET} [data-show-all-home]`)) && await P.$eval(`${SHEET} [data-home-choice="trust"]`, (e) => !e.disabled), 'everyone is on screen: trusting is not held back');
        const said = await P.$eval(`${SHEET} dl`, (dl) => { const t = [...dl.querySelectorAll('dt')].find((x) => x.textContent === 'Network'); return t && t.nextElementSibling.textContent.trim(); });
        check(said === 'Internet', `the network its session gets (${said})`);
        check((await P.$$(`${SHEET} [data-remember]`)).length === 0 && !(await textOf(await P.$(SHEET))).includes('·'), 'no Remember for a set of tiles, no "·"');
      }
      await P.keyboard.press('Escape');
      await V.ctx.close(); contexts.pop();
    }

    // ---- the person takes one out, and allows the rest ----
    await page.goto(`${X.url}/xbin/agent`);
    const pf = await R.agentFrame(page);
    await pf.waitForSelector('.wsc-brief [data-marker="approval"]', { timeout: 60000 });
    await pf.click('.wsc-brief [data-marker="approval"]');
    await page.waitForSelector(`${SHEET} [data-tiles]`);
    await page.selectOption(`${SHEET} [data-select="harness"]`, 'fake');
    const drew = page.waitForResponse((r) => r.url().includes(`/delegate/requests/${start.id}?tiles=`));
    await page.click(`${SHEET} [data-tile="${RETURNS}"] input`);
    check((await drew).status() === 200, 'the start is drawn again without it');
    await until(async () => (await heading(page)) === 'Start an agent on 5 tiles?' && !!(await page.$(`${SHEET} [data-left-out]`)), 5000, 50);
    const left = await page.$eval(`${SHEET} [data-left-out]`, (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');
    check(/Ada Admin left apps\/returns out of this session/.test(left) || /ada left apps\/returns out of this session/.test(left), `what its brief then ends with (${left})`);
    check(await page.$eval(`${SHEET} [data-select="harness"]`, (e) => e.value) === 'fake', 'the coding agent picked before stays picked');
    // put away and opened again: it stays out
    await page.keyboard.press('Escape');
    await page.waitForSelector(SHEET, { state: 'detached' }).catch(() => {});
    await pf.click('.wsc-brief [data-marker="approval"]');
    await page.waitForSelector(`${SHEET} [data-tiles]`);
    await until(async () => (await heading(page)) === 'Start an agent on 5 tiles?' && !!(await page.$(`${SHEET} [data-left-out]`)), 5000, 50);
    check(await heading(page) === 'Start an agent on 5 tiles?' && (await rowsOf(page)).filter((r) => !r.on).map((r) => r.tile).join() === RETURNS, `opened again it is still out (${await heading(page)})`);
    await page.selectOption(`${SHEET} [data-select="harness"]`, 'fake');
    await toEnd(page);
    await until(async () => (await allow(page)).on, 5000, 50);
    await page.$eval(`${SHEET} .in`, (el) => { el.scrollTop = 0; });
    await shot(page, 'ws-several-unticked', { fullPage: false });
    const label = (await allow(page)).label;
    await page.click(`${SHEET} button[data-allow]`);
    const used = await until(async () => { const r = (await call('GET', `/delegate/requests/${start.id}`)).data; return r && ['used', 'failed'].includes(r.state) ? r : null; }, 120000);
    check(used && used.state === 'used' && used.tiles.join() === FIRST.filter((t) => t !== RETURNS).join(), `"${label}": it opened on the five left (${used && used.state} ${JSON.stringify(used && used.tiles)} ${used && used.failure ? used.failure.why : ''})`);

    // ---- it runs to its end by itself ----
    const mine = async () => (((await call('GET', '/term/sessions?origin=agent&compact=1')).data) || []).filter((s) => (s.tiles || []).length > 1);
    const asked = [];
    const idle = await until(async () => { const s = (await mine())[0]; if (s && s.pending) asked.push(s.pending); return s && s.status === 'idle' && s.turn >= 1 ? s : null; }, 120000);
    check(!!idle && idle.tiles.length === 5 && !asked.length, `one tile agent on five tiles, its turn over, nobody asked anything (${JSON.stringify(idle || (await mine()))})`);
    check(FIRST.filter((t) => t !== RETURNS).every((t) => read(t).includes('<h1>one</h1>')) && !read(RETURNS).includes('<h1>one</h1>') && read(RETURNS) !== 'x', 'it wrote in the five, and could not in the sixth');
    const net1 = ((await call('GET', `/term/sessions/${idle.id}`)).data || {}).session || {};
    check(net1.net === 'internet', `it has the network its approval said (${net1.net}, ${net1.label})`);
    const log1 = JSON.stringify((await call('GET', `/term/sessions/${idle.id}/events?since=0`)).data || {});
    check(/left apps\/returns out of this session/.test(log1) && /left returns alone/.test(log1), 'it was told which was left out');
    check(!(await waiting()).length, 'nothing waits for the person');

    // ---- the workspace agent reports ----
    const t3 = await R.say(pf, ws('how did it go?', [j('tile_agent_result', { agent: '#1' })]), 120000);
    log(`wsSeveral: the report's turn: ${t3.slice(0, 700)}`);
    const agent = ((await cards()).agents || [])[0];
    check(agent && (agent.tiles || []).length === 5, `the conversation's tile agent, on its five tiles (${JSON.stringify(agent && agent.tiles)})`);
    const told = await until(async () => (((await call('GET', `/api/${R.AGENT}/runs/${sid}/view?limit=40`)).data || {}).messages || []).map((m) => String(m.content || '')).filter((c) => c.includes('Each tile, by xbin'))[0], 20000);
    log(`wsSeveral: what its result says:\n${told}`);
    check(!!told && FIRST.filter((t) => t !== RETURNS).every((t) => new RegExp(`^- ${t}: 1 file \\(\\+1 −20\\), ${[ORDERS, ITEMS].includes(t) ? 'not live: another agent session works in it, and it goes live when that one stops' : 'live'}$`, 'm').test(told)) && !told.includes(RETURNS + ':'),
      'its result says what changed, a line a tile, each line of text once, and which are live: the two that the other session works in are not, and why');

    // ---- "also invoices": the same session, one approval that shows what is added ----
    const t4 = await R.say(pf, ws('also the invoices', [j('tile_agent_brief', ALSO)]), 120000);
    log(`wsSeveral: also's brief: ${t4.slice(0, 260)}`);
    const also = ((await cards()).briefs || []).find((b) => b.id !== brief.id);
    const t5 = await R.say(pf, ws('yes', [j('tile_agent_start', { brief: also && also.id })]), 120000);
    log(`wsSeveral: also's start: ${t5.slice(0, 260)}`);
    const more = (await waiting())[0], cont = ((more || {}).preview || {}).session?.continue;
    check(cont && cont.session === idle.id && (cont.adds || []).join() === INVOICES, `it would go on in that session, on one tile more (${JSON.stringify(cont)})`);
    for (const [scheme, width] of LOOKS) {
      const V = await login(browser, X, PERSON, { viewport: { width, height: 900 }, colorScheme: scheme });
      contexts.push(V.ctx);
      await V.page.goto(`${X.url}/xbin/agent`);
      const vf = await R.agentFrame(V.page);
      await until(async () => (await vf.$$('.wsc-brief [data-marker="approval"]')).length === 1, 60000);
      await vf.click('.wsc-brief [data-marker="approval"]');
      await V.page.waitForSelector(`${SHEET} [data-tiles]`);
      await sleep(750);
      await shot(V.page, `ws-several-also${tag(scheme, width)}`, { fullPage: false });
      await V.page.keyboard.press('Escape');
      await V.ctx.close(); contexts.pop();
    }
    await page.goto(`${X.url}/xbin/agent`);
    const pf2 = await R.agentFrame(page);
    await until(async () => (await pf2.$$('.wsc-brief [data-marker="approval"]')).length === 1, 60000);
    await pf2.click('.wsc-brief [data-marker="approval"]');
    await page.waitForSelector(`${SHEET} [data-tiles]`);
    const added = await rowsOf(page);
    check(await heading(page) === 'Give this agent 1 more tile?' && added[0].tile === INVOICES && !added[0].locked && added[0].facts[0] === 'new to it' && added.slice(1).every((r) => r.locked && r.on), `what is added comes first, what it has stays (${await heading(page)} ${JSON.stringify(added.map((r) => [r.tile, r.locked, r.facts]))})`);
    check(!(await page.$(`${SHEET} [data-row="home"]`)), 'it is on a fresh home and stays there: no question which');
    await toEnd(page);
    await until(async () => (await allow(page)).on, 5000, 50);
    await page.click(`${SHEET} button[data-allow]`);
    const used2 = await until(async () => { const r = (await call('GET', `/delegate/requests/${more.id}`)).data; return r && ['used', 'failed'].includes(r.state) ? r : null; }, 120000);
    check(used2 && used2.state === 'used', `one approval (${used2 && used2.state} ${used2 && used2.failure ? used2.failure.why : ''})`);
    const six = await until(async () => { const s = (await mine()).filter((x) => x.tiles.includes(INVOICES))[0]; return s && s.status === 'idle' && read(INVOICES).includes('<h1>two</h1>') ? s : null; }, 120000);
    check(!!six && six.tiles.length === 6 && (await mine()).length === 1, `the one session is on six now, and wrote in the sixth (${JSON.stringify(await mine())})`);
    const agents = (await cards()).agents || [];
    check(agents.length === 1 && agents[0].tiles.length === 6, `and the conversation has one tile agent, not two (${JSON.stringify(agents.map((a) => a.tiles))})`);
    await sleep(500);
    await shot(page, 'ws-several-after', { fullPage: false });

    // ---- a plan's line: a tile it makes and two that are there, one agent on all three ----
    const PLAN = { title: 'Labels for orders', changes: [
      { kind: 'tile.create', args: { template: 'starter', name: 'Labels' }, why: 'The labels are a tile of their own' },
      { kind: 'agent.start', why: 'One change in all three', args: { harness: 'fake', goal: `Print a label for an order.\nfakeacp-steps: ${write([SHOP], 'three')} && echo labels done`, done_when: 'A label shows 0042.', leave_alone: 'The rest.', check_by: 'Print one.',
        tiles: [{ tile: ORDERS, why: 'it knows the address' }, { tile: SHOP, why: 'it gets the button' }, { tile: 'Labels', why: 'it draws the label' }] } }] };
    const t6 = await R.say(pf2, ws('and labels', [j('plan_propose', PLAN)]), 120000);
    log(`wsSeveral: the plan's turn: ${t6.slice(0, 500)}`);
    const cs = await until(async () => (((await call('GET', '/delegate/changesets')).data || {}).changesets || []).find((c) => c.state === 'proposed'), 60000);
    const REVIEW = `${DOCK} bx-agent-changes`;
    for (const [scheme, width] of LOOKS) {
      const V = await login(browser, X, PERSON, { viewport: { width, height: 900 }, colorScheme: scheme });
      contexts.push(V.ctx);
      const P = V.page;
      await P.goto(`${X.url}/xbin/agent`);
      await R.agentFrame(P);
      await openPlan(P);
      await sleep(750);
      const apply = () => P.$eval(`${REVIEW} button[data-apply]`, (b) => b.getAttribute('aria-disabled') === 'false');
      const early = await apply(), said = await P.$eval(`${REVIEW} [data-unread]`, (e) => e.textContent).catch(() => '');
      await shot(P, `ws-several-plan${tag(scheme, width)}`, { fullPage: false });
      await P.$eval(`${REVIEW} .in`, async (el) => { for (let y = 0; y <= el.scrollHeight; y += Math.max(40, el.clientHeight / 2)) { el.scrollTop = y; await new Promise((r) => { requestAnimationFrame(() => requestAnimationFrame(r)); }); } });
      await sleep(200);
      if (width === 390 && scheme === 'dark') check(!early && said === 'Scroll to the last tile to apply it' && await apply(), `Apply waits until each of its tiles was on screen (${JSON.stringify({ early, said, after: await apply() })})`);
      if (width === 1440 && scheme === 'dark') {
        const rs = await P.$$eval(`${REVIEW} [data-tiles] [data-tile]`, (ls) => ls.map((l) => [l.dataset.tile, l.querySelector('[data-see="why"]').textContent, [...l.querySelectorAll('.chip')].map((c) => c.textContent.trim()).join()]));
        check(rs.length === 3 && rs[0][0] === ORDERS && rs.some((r) => r[1] === '“it draws the label”' && /made by this plan/.test(r[2])) && rs.some((r) => r[0] === SHOP && /bob can change it/.test(r[2])), `its line shows each tile (${JSON.stringify(rs)})`);
      }
      await V.ctx.close(); contexts.pop();
    }
    await openPlan(page);
    await page.$eval(`${REVIEW} .in`, async (el) => { for (let y = 0; y <= el.scrollHeight; y += Math.max(40, el.clientHeight / 2)) { el.scrollTop = y; await new Promise((r) => { requestAnimationFrame(() => requestAnimationFrame(r)); }); } });
    await until(async () => page.$eval(`${REVIEW} button[data-apply]`, (b) => b.getAttribute('aria-disabled') === 'false'), 5000, 50);
    await page.click(`${REVIEW} button[data-apply]`);
    const three = await until(async () => (await mine()).find((x) => x.tiles.length === 3 && x.status === 'idle' && read(SHOP).includes('<h1>three</h1>')), 120000);
    check(!!three, `applied: one agent on the three, which wrote (${JSON.stringify((await call('GET', `/delegate/changesets/${cs && cs.id}`)).data?.items?.map((i) => [i.kind, i.result, i.error]))})`);
    await call('DELETE', `/term/sessions/${oid}`);
  } catch (e) {
    check(false, `wsSeveral threw: ${e.stack || e}`);
  } finally {
    for (const c of contexts) await c.close().catch(() => {});
    await X.stop();
  }
  done();
}

module.exports = { wsSeveral };

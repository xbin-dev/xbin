// hack/ui-harness/passes/severaltiles.js — a session on several tiles in the
// tile window (D441; web/several.js, frame-several.js, bx-tile-picker.js,
// bx-session-tiles.js):
//
//   severalTiles[screen]  what is drawn, measured, over answers made up here:
//      the start screen with its chips, the list of 300 tiles, the session's
//      head and its list, the rows of another tile's session — from a wide
//      pane to the smallest window and a phone: nothing past an edge, one line
//      of chips, the keyboard alone from the button to a start; and the Agent
//      tab itself in the smallest windows, on one tile and on six: its parts
//      over nothing, the message sent, a request answered, a held one seen
//   severalTiles[real]    a family of three tiles on this xbind with the
//      scripted agent: started from the list, it writes in all of them; the
//      strip, the row and the + menu in the others' windows lead to its tab;
//      its changes by tile; a tile added; a shell; a past one resumed from
//      another tile's window; a second person sees nothing of any of it
//   severalTiles[home]    in real sandboxes (HARNESS_ISOLATE=1): the question
//      which home, once for the tiles others can change, and a shell that
//      writes in each of its tiles and nowhere else; a tile added to it
const { URL, OUT, THEME, login, closeCtx, settle, sleep, fr, waitFor, waitSel, openShell, usePersonalScreen, openTile, shot, checker } = require('../lib');
const { answerAfter } = require('../termread');

const enc = encodeURIComponent;
const PART = process.env.HARNESS_PART || '';
// what has the keyboard, by the shadow roots on the way to it
const keyboardAt = (page) => page.evaluate(() => { const at = []; for (let e = document.activeElement; e; e = e.shadowRoot?.activeElement) at.push(e.localName); return at.slice(-2).join(' '); });
const LINE = 'bx-agent textarea';

// ---- made-up answers -----------------------------------------------------------------------

const TILE = 'apps/crawler';
const P = (id, name, use, extra = {}) => ({ id, name, login: '', modes: [], llm: use ? { use, connector: true } : undefined, ...extra });
const PROVS = [P('xbin', 'xbin Agent', 'connector', { default: true }), P('claude', 'Claude Code', 'own'), P('codex', 'Codex', 'own-first'), P('gemini', 'Gemini CLI', 'signin'), P('opencode', 'OpenCode', 'connector')];
const NO = "your account doesn't have terminal access to this tile";
function view(n) {
  const R = (tile, x = {}) => ({ tile, name: tile.split('/').pop(), can: true, ...x });
  const t = [R(TILE, { others: ['bob'] }), R('apps/shop', { calls: true, near: true, others: ['bob', 'carol', 'dan'] }), R('apps/stock', { calls: true, calledBy: true, near: true }), R('apps/invoices', { calls: true, near: true, others: ['carol'], trusted: true }),
    R('apps/returns', { calls: true, near: true, can: false, why: NO }), R('lib/items', { calledBy: true, others: ['magdalena.kowalczyk'] }), R('apps/quarterly-revenue-reconciliation-dashboard', { near: true, name: 'Quarterly revenue reconciliation' }),
    R('ops/warehouse-replenishment-planner'), R('finance/customer-loyalty-points-and-gift-cards', { others: ['ann'] }), R('lab/fraud-signals', { calledBy: true }), R('crm/refunds-desk-of-the-eastern-region', { calledBy: true, others: ['bob', 'ann'] }), R('lab/a-name-that-no-list-of-this-width-could-ever-show-from-end-to-end')];
  for (let i = t.length; i < n; i++) t.push(R(`${['crm', 'ops', 'finance', 'lab'][i % 4]}/${['leads', 'runbook', 'ledger', 'probe', 'planner', 'digest', 'mailer'][i % 7]}-${i}`, i % 9 === 0 ? { can: false, why: 'the tile is disabled' } : i % 5 === 0 ? { others: ['ann'] } : {}));
  return { tiles: t, last: [TILE, 'apps/shop', 'apps/stock', 'lib/items'] };
}
const SIX = [TILE, 'apps/invoices', 'apps/quarterly-revenue-reconciliation-dashboard', 'apps/shop', 'apps/stock', 'lib/items'];
const GUESTS = [{ id: 'g1', cwd: 'apps/shop', kind: 'agent', provider: 'claude', name: 'One order number everywhere in the family of tiles that read it', tiles: ['apps/shop', TILE, 'apps/stock', 'lib/items'], status: 'running', turn: 2 },
  { id: 'g2', cwd: 'apps/shop', kind: 'agent', provider: 'codex', name: '', tiles: ['apps/shop', TILE], status: 'waiting_permission', pending: 1, turn: 2 }, { id: 'g3', cwd: 'apps/shop', kind: 'shell', name: '', tiles: ['apps/shop', TILE] }];
const PAST = [{ id: 'h1', name: '', preview: 'Rename the field', provider: 'claude', turns: 21, ended: new Date(Date.now() - 3e6).toISOString(), loadable: true, cwd: TILE, tiles: SIX.slice(0, 3) },
  { id: 'h2', name: '', preview: 'why is /items slow', provider: 'codex', turns: 1, ended: new Date(Date.now() - 9e6).toISOString(), loadable: true, cwd: TILE }];
const C = (tile, path, add, del, status = 'modified') => ({ tile, path, status, add, del });
const PATCH = (p) => `diff --git a/${p} b/${p}\n--- a/${p}\n+++ b/${p}\n@@ -1,2 +1,2 @@\n package main\n-old\n+new\n`;
const say = (role, text, id) => ['message.delta', { role, messageId: id, content: { type: 'text', text } }];
const LOG = [
  ['tool.call', { id: 't1', title: 'Read /ws/lib/items/API.md', kind: 'read', status: 'completed', locations: [{ path: '/ws/lib/items/API.md' }], rawInput: { file_path: '/ws/lib/items/API.md' } }],
  ['tool.call', { id: 't2', title: 'cd ../stock && go test ./...', label: 'Test the stock', kind: 'execute', status: 'completed', rawInput: { command: 'cd ../stock && go test ./...' }, exitCode: 0 }],
  ['tool.call', { id: 't3', title: 'gofmt -w /ws/apps/shop /ws/apps/stock', kind: 'execute', status: 'completed', rawInput: { command: 'gofmt -w /ws/apps/shop /ws/apps/stock' }, exitCode: 0 }],
  ['files.changed', { toolCallId: 't3', changes: [C('apps/shop', 'main.go', 2, 1), C('apps/stock', 'main.go', 1, 1)], patch: { format: 'git_patch', text: '', truncated: true } }],
  say('assistant', 'Every tile reads the number as a string now.', 'a1'),
  ['turn.end', { turn: 1, stopReason: 'end_turn' }],
  ['files.changed', { turn: 1, changes: [C(TILE, 'main.go', 12, 3), C('apps/shop', 'main.go', 2, 1), C('apps/shop', 'api_test.go', 31, 0, 'added'), C('lib/items', 'items/quarterly/reconciliation/very_long_module_name.py', 1240, 1118)], patch: { format: 'git_patch', text: '', truncated: true } }],
];
const OPTS = [{ optionId: 'y', name: 'Allow', kind: 'allow_once' }, { optionId: 'n', name: 'Reject', kind: 'reject_once' }];
const ASKS = [
  ['permission.request', { pid: 'p1', toolCall: { id: 't8', title: 'Edit /ws/apps/shop/main.go', kind: 'edit', rawInput: { file_path: '/ws/apps/shop/main.go' } }, options: OPTS, rule: { kind: 'edit', title: '', scoped: true } }],
  ['permission.request', { pid: 'p2', toolCall: { id: 't9', title: 'make release', kind: 'execute', rawInput: { command: 'make release' } }, options: OPTS, rule: { kind: 'execute', title: 'make release', scoped: true } }],
];
const page1 = (log, status) => { const events = log.map(([type, data], i) => ({ seq: i + 1, type, data, ts: 1 })); return { events, first: 1, last: events.length, next: null, hasOlder: false, truncated: false, state: { status: { status } } }; };

const say2 = (text) => ['message.delta', { role: 'agent', messageId: 'b1', text }];
async function fixtures(page) {
  const fx = { view: view(300), sessions: [], hist: [], log: LOG, status: 'idle', asked: [], diffs: [], restarts: [], next: [] };
  const get = (glob, fn) => page.route(glob, async (r) => { const v = r.request().method() === 'GET' ? await fn(new globalThis.URL(r.request().url()).searchParams, r) : undefined; return v === undefined ? r.fallback() : r.fulfill(v); });
  await get('**/api/xbin/term/sessions/tiles?**', (q) => { fx.asked.push(q.get('cwd')); return fx.view ? { json: fx.view } : { status: 500, json: { error: 'the tiles can’t be read' } }; });
  await get('**/api/xbin/agent/providers?**', () => ({ json: PROVS }));
  await get('**/api/xbin/agent/history?**', (q) => (q.get('cwd') === TILE ? { json: fx.hist } : undefined));
  await get('**/api/xbin/term/sessions?**', (q) => (q.get('cwd') === TILE ? { json: fx.sessions } : undefined));
  await get('**/api/xbin/term/sessions/s1/events?**', (q) => ({ json: q.has('since') ? { events: fx.next.filter((e) => e.seq > Number(q.get('since'))), last: fx.log.length + fx.next.length } : page1(fx.log, fx.status) }));
  await get('**/api/xbin/term/sessions/s1/diff?**', (q) => { fx.diffs.push(`${q.get('tile')}:${q.get('path')}`); return { body: PATCH(q.get('path')) }; });
  await get('**/api/xbin/tile-build?**', (q) => { const t = q.get('tile'), other = t === 'apps/invoices'; return { json: { tile: t, held: other, changed: other ? 2 : 0, sessions: other ? 1 : 0, liveReload: t === 'apps/stock' ? '' : 'main' } }; });
  await get('**/api/xbin/components', async (q, r) => ({ json: [...await (await r.fetch()).json(), { path: 'apps/shop', backend: { state: 'failed' } }] }));
  await get('**/ws/term/env?**', () => ({ json: { exists: true, vm: { available: false, reason: 'x' } } }));
  // as xbind: a restart that waits for the turn is the session's, said in its log and taken back there; one that happens is another session, whose row says of which
  const say = (type, data) => fx.next.push({ seq: fx.log.length + fx.next.length + 1, type, data, ts: 2 });
  fx.reopen = (tiles) => { fx.sessions = [{ ...fx.sessions[0], id: 's2', status: 'idle', tiles, was: ['s1'] }]; say('restart', { to: 's2' }); return fx.sessions[0]; };
  await page.route('**/api/xbin/term/sessions/s1/restart**', (r) => {
    if (r.request().method() === 'DELETE') { say('restart', {}); return r.fulfill({ json: { ok: true } }); }
    const b = r.request().postDataJSON(); fx.restarts.push(b);
    if (b.when === 'idle' && fx.status === 'running') { say('restart', { waits: { at: 1, tiles: b.tiles } }); return r.fulfill({ status: 202, json: { session: fx.sessions[0], waits: true } }); }
    return r.fulfill({ json: { session: fx.reopen(b.tiles), resumed: true } });
  });
  await get('**/api/xbin/term/sessions/s2', () => ({ json: { session: fx.sessions[0] } }));
  await get('**/api/xbin/term/sessions/s2/events?**', (q) => ({ json: q.has('since') ? { events: [] } : page1([say2('another session’s log')], 'idle') }));
  return fx;
}

// what stands past the edge of what holds it, in an element drawn over the page (its own box, and what is in it)
const past = (el) => {
  const all = (root) => [...root.querySelectorAll('*')].flatMap((e) => [e, ...(e.shadowRoot && e.localName !== 'bx-icon' ? all(e.shadowRoot) : [])]);
  const r = el.getBoundingClientRect(), out = [];
  if (r.left < -0.5 || r.top < -0.5 || r.right > innerWidth + 0.5 || r.bottom > innerHeight + 0.5) out.push(`it is at ${[r.left, r.top, r.right, r.bottom].map(Math.round)} of ${innerWidth}x${innerHeight}`);
  for (const e of all(el)) {
    if (e.closest('svg') || !e.checkVisibility({ visibilityProperty: true })) continue;
    const b = e.getBoundingClientRect();
    if (b.width && (b.left < r.left - 0.5 || b.right > r.right + 0.5) && getComputedStyle(e.parentElement || e).textOverflow !== 'ellipsis') out.push(`${e.localName}.${e.className}: ${Math.round(b.left - r.left)}-${Math.round(b.right - r.left)} of ${Math.round(r.width)}`);
  }
  return out.slice(0, 4);
};

const SIZES = [[1424, 700, 'wide'], [784, 500, 'default'], [380, 220, 'smallest'], [374, 800, 'phone']];

async function screen(browser, check) {
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1440, height: 900 } });
  const errs = []; page.on('pageerror', (e) => errs.push(e.message));
  const fx = await fixtures(page);
  const FR = '#probe bx-frame';
  const mount = () => page.evaluate((tile) => {
    document.querySelector('#probe')?.remove();
    const d = Object.assign(document.createElement('div'), { id: 'probe' }); d.style.cssText = 'position:fixed;left:8px;top:8px;width:784px;height:500px;z-index:99999';
    const f = document.createElement('bx-frame'); f.setAttribute('docked', ''); f.setAttribute('no-edit', ''); f.setAttribute('src', tile);
    d.append(f); document.body.append(d); return f.updateComplete.then(() => { f.open('term'); return true; });
  }, TILE);
  const size = async (w, h) => {
    await page.setViewportSize(w < 600 && h > 400 ? { width: 390, height: 844 } : { width: 1440, height: 900 });
    await page.evaluate(({ w, h }) => { const d = document.querySelector('#probe'); d.style.width = `${w}px`; d.style.height = `${h}px`; }, { w, h });
    await settle(page); await settle(page);
  };
  const T = (fn, a) => page.evaluate(`((t, a) => (${fn})(t, a))(document.querySelector('${FR}').testApi(), ${JSON.stringify(a ?? null)})`);
  const loaded = () => page.waitForFunction((q) => document.querySelector(q).testApi().several.picker?.loaded, FR);
  const pic = (n) => page.screenshot({ path: `${OUT}/several-${n}-${THEME}.png` });
  const text = (q) => page.locator(`${FR} ${q}`).first().innerText();
  try {
    await openShell(page); await usePersonalScreen(page);

    // ---- the start screen ----
    fx.sessions = GUESTS; fx.hist = PAST;
    await mount(); await waitSel(page, `${FR} .launcher .lcard[data-provider="xbin"]`); await waitSel(page, `${FR} [data-guests] .lrow`); await waitSel(page, `${FR} .lrecent .lnm`);
    const can = fx.view.tiles.filter((r) => r.can && r.tile !== TILE).map((r) => r.tile);
    check(await page.locator(`${FR} [data-add-tiles]`).count() === 1 && !(await page.locator(`${FR} bx-tile-chips`).count()), 'Add tiles beside the heading; no chips before one is ticked');
    for (const n of [0, 5, 49]) {
      await T('(t, a) => t.several.set(a)', can.slice(0, n));
      for (const [w, h, name] of SIZES) {
        await size(w, h);
        const m = await page.locator(`${FR} .launcher`).evaluate((L) => {
          const c = L.querySelector('bx-tile-chips'), box = c?.getBoundingClientRect(), chips = c ? [...c.renderRoot.querySelectorAll('.c:not([hidden])')] : [], more = c?.renderRoot.querySelector('.more:not([hidden])'), hd = L.querySelector('.lhead');
          const ends = [...chips, ...(more ? [more] : [])].map((e) => e.getBoundingClientRect());
          return { sideways: L.scrollWidth > L.clientWidth, h: box?.height ?? 0, lines: new Set(ends.map((b) => Math.round(b.top))).size, over: ends.some((b) => b.right > box.right + 0.5), shown: chips.length, more: more ? Number(more.textContent.replace('+', '')) : 0,
            head: hd.innerText.replace(/\s+/g, ' ').trim(), cut: hd.scrollWidth > hd.clientWidth + 1, rows: [...L.querySelectorAll('[data-guests] .lrow')].map((r) => ({ w: r.scrollWidth - r.clientWidth, name: r.querySelector('.lname').getBoundingClientRect().width })) };
        });
        const say = n ? `${/^Start a session/.test(m.head) ? 'Start a session' : 'Start'} in crawler and ${n} more` : 'Start a session in crawler';
        check(!m.sideways && m.head === say && !m.cut && (!n || (m.lines === 1 && !m.over && m.shown + m.more === n && m.shown > 0)) && m.rows.length === 3 && m.rows.every((r) => r.w <= 1 && r.name > 40),
          `${name} pane, ${n} more tiles: the heading whole, one line of chips, every one of them or how many more, the rows in reach (${JSON.stringify(m)})`);
        await pic(`start-${n}-${name}`);
      }
    }
    await size(784, 500);
    const rows = await page.locator(`${FR} [data-guests] .lrow`).evaluateAll((l) => l.map((r) => ({ t: r.innerText.replace(/\s+/g, ' ').trim(), mark: r.className })));
    check(rows[0].t === 'One order number everywhere in the family of tiles that read it Claude Code 4 tiles working Open' && /bx-working agent/.test(rows[0].mark) && rows[1].t === 'shop and 1 more Codex 2 tiles needs you Open' && /bx-needs-you/.test(rows[1].mark) && rows[2].t === 'shop and 1 more Bash 2 tiles running Open',
      `Running: the other tiles' sessions that work here, each with what it is, its tiles and its state (${JSON.stringify(rows)})`);
    check((await text('.lrecent:not([data-guests]) .lrow')).replace(/\s+/g, ' ').startsWith('Rename the field 3 tiles'), 'a past session on several says how many');
    const lines = await page.locator(`${FR} .lrecent:not([data-guests]) .lrow`).evaluateAll((l) => l.map((e) => { const top = (q) => { const r = document.createRange(), w = document.createTreeWalker(e.querySelector(q), NodeFilter.SHOW_TEXT); while (w.nextNode()) if (w.currentNode.data.trim()) { r.selectNodeContents(w.currentNode); return r.getBoundingClientRect().top; } return 0; }; return Math.round((top('.lname') - top('.lresume')) * 100) / 100; }));
    check(new Set(lines).size === 1, `its title stands to Resume as every row's does (${lines})`);
    const items = await T('(t) => t.launcherItems()');
    check(items[0] === 'On 50 tiles' && items.includes('Several tiles…') && items.indexOf('Running') > 0 && items.filter((x) => x === 'shop and 1 more').length === 2, `the + menu: what it starts on, Several tiles, the running ones (${items})`);

    // ---- the list ----
    await T('(t, a) => t.several.set(a)', ['apps/shop', 'lib/items']);
    for (const [w, h, name] of SIZES) {
      await size(w, h);
      await page.locator(`${FR} .launcher [data-add-tiles]`).click(); await loaded(); await settle(page); await settle(page);
      const p = page.locator(`${FR} bx-tile-picker .panel`), bad = await p.evaluate(past);
      const m = await p.evaluate((e) => ({ rows: e.querySelectorAll('.row').length, list: e.querySelector('.list').clientHeight, focus: e.getRootNode().activeElement?.className, uneven: new Set([...e.querySelectorAll('.row')].map((r) => Math.round(r.getBoundingClientRect().height))).size }));
      check(!bad.length && m.rows === fx.view.tiles.length - 1 && m.list >= 56 && m.focus === 'q' && m.uneven === 1, `the list from a ${name} pane: on the screen, every tile a row of one height, the keyboard in the search (${JSON.stringify({ ...m, bad })})`);
      await pic(`list-${name}`);
      await page.keyboard.press('Escape'); await settle(page);
      check(await page.locator(`${FR} bx-tile-picker`).count() === 0 && await T('(t) => t.several.tiles.length') === 3, 'Escape shuts it, the ticks stay');
    }
    // a name is cut only where its row has nothing left to give it: no empty column, nothing free, its path gone
    for (const [W, H] of [[1440, 900], [1024, 768], [390, 844]]) {
      await size(W < 600 ? 374 : 784, 500); await page.setViewportSize({ width: W, height: H }); await settle(page);
      await page.locator(`${FR} .launcher [data-add-tiles]`).click(); await loaded(); await settle(page); await settle(page);
      const m = await page.locator(`${FR} bx-tile-picker .list`).evaluate((L) => [...L.querySelectorAll('.row')].map((r) => {
        const b = r.querySelector('.nm b'), low = b.getBoundingClientRect().bottom, w = (q) => { const e = r.querySelector(q), x = e?.checkVisibility() ? e.getBoundingClientRect() : null; return x && x.top < low ? x : null; }, end = r.getBoundingClientRect().right - 8;
        const said = ['.nm b', '.nm .dir', '.rel:not(:empty)', '.who:not(:empty)'].map(w).filter((x) => x?.width), empty = ['.rel:empty', '.who:empty'].map(w).reduce((n, x) => n + (x?.width || 0), 0);
        return { t: r.dataset.tile, cut: b.scrollWidth > b.clientWidth, spare: Math.round((w('.nm .dir')?.width || 0) + empty + end - Math.max(...said.map((x) => x.right))), rel: w('.rel:not(:empty)')?.left, path: w('.nm .dir')?.width ?? null, n: w('.who .n') && r.querySelector('.who .n').textContent, who: w('.who .w') && r.querySelector('.who .w').textContent };
      }));
      const wasted = m.filter((x) => x.cut && x.spare > 1), LONGEST = 'lab/a-name-that-no-list-of-this-width-could-ever-show-from-end-to-end', of = (t) => m.find((x) => x.t === t), rels = ['apps/shop', 'apps/stock', 'apps/invoices', 'lib/items', 'lab/fraud-signals'].map((t) => Math.round(of(t).rel));
      check(!wasted.length && !of('ops/warehouse-replenishment-planner').cut && (W < 600 || (new Set(rels).size === 1 && m.filter((x) => x.cut).map((x) => x.t).join() === LONGEST)), `the list at ${W}: a name is whole while its row has room, the columns stand where it leaves them theirs (${JSON.stringify({ wasted, cut: m.filter((x) => x.cut).map((x) => x.t), rels })})`);
      check(m.every((x) => x.path === null || x.path >= 48), `…a path is there or gone, never a letter of it (${m.filter((x) => x.path !== null && x.path < 48).map((x) => `${x.t}: ${x.path}`)})`);
      check(W < 600 ? of('apps/shop').n === '3' && of('lib/items').n === '1' && !of('apps/shop').who && !of('apps/stock').n : of('apps/shop').who === 'bob +2' && !of('apps/shop').n, `…and says that others edit a tile, ${W < 600 ? 'and how many' : 'and who'} (${JSON.stringify(of('apps/shop'))})`);
      await pic(`names-${W}`); await page.keyboard.press('Escape'); await settle(page);
    }
    await size(784, 500);

    // ---- a chip's name is cut only where more of them stand on the line for it ----
    const LONG = 'apps/quarterly-revenue-reconciliation-dashboard', chips = () => page.locator(`${FR} bx-tile-chips`).evaluate((e) => [...e.renderRoot.querySelectorAll('.c:not([hidden]) .w')].map((w) => w.scrollWidth > w.clientWidth));
    await T('(t, a) => t.several.set(a)', [LONG, 'apps/shop']); await settle(page); await settle(page); const few = await chips();
    await T('(t, a) => t.several.set(a)', [LONG, ...SIX.slice(1).filter((t) => t !== LONG), ...can.slice(-6)]); await settle(page); await settle(page); const many = await chips();
    check(few.join() === 'false,false' && many.filter(Boolean).length === 1, `the chips: whole names while all of them fit (${JSON.stringify({ few, many })})`);

    // ---- the keyboard alone: the button, a search, a tick, the press for the callers, a start ----
    await T('(t) => t.several.set([])'); await page.locator(`${FR} [data-add-tiles]`).focus(); await page.keyboard.press('Enter'); await loaded(); await settle(page);
    const list = () => T('(t) => t.several.picker.rows');
    const first = await list();
    check(first[0].tile === 'apps/shop' && first[0].rel === 'calls it' && first[0].who === 'bob +2' && first[1].rel === 'both ways', `neighbours first, what each is to this tile and who else edits it (${JSON.stringify(first.slice(0, 2))})`);
    await page.keyboard.type('stoc'); await settle(page);
    check((await list()).map((r) => r.tile).join() === 'apps/stock', 'the search');
    await page.keyboard.press('Enter'); await settle(page);
    check((await T('(t) => t.several.tiles'))?.join() === `${TILE},apps/stock`, 'Enter ticks the first that matches');
    await page.keyboard.type('returns'); await settle(page); await page.keyboard.press('Enter'); await settle(page);
    const no = (await list())[0];
    check(no.tile === 'apps/returns' && !no.on && no.why === 'no terminal access' && (await page.locator(`${FR} bx-tile-picker .row`).first().getAttribute('title')).includes(NO), `what was typed is replaced; a tile that can't be had stays out, with its word (${JSON.stringify(no)})`);
    await page.keyboard.press('Control+a'); await page.keyboard.press('Backspace'); await page.keyboard.press('ArrowDown'); await page.keyboard.press('Enter'); await settle(page);
    check((await T('(t) => t.several.tiles')).join() === `${TILE},apps/shop,apps/stock`, 'an arrow, and Enter on that row');
    const presses = await T('(t) => t.several.picker.presses');
    check(presses.map((p) => `${p.label} ${p.n}`).join() === 'Last time 3,Calls it 3,It calls 4,Same folder 4', `one press each (${JSON.stringify(presses)})`);
    await page.keyboard.press('Tab'); await page.keyboard.press('Tab'); await page.keyboard.press('Enter'); await settle(page); // ×, Last time
    check((await T('(t) => t.several.tiles')).join() === `${TILE},apps/shop,apps/stock,lib/items` && await page.locator(`${FR} [data-press="last"]`).getAttribute('aria-pressed') === 'true', 'Tab to Last time, and pressed');
    let body = null;
    await page.route('**/api/xbin/term/sessions', (r) => { if (r.request().method() !== 'POST') return r.fallback(); body = r.request().postDataJSON(); return r.fulfill({ status: 403, json: { error: 'apps/shop: no', tile: 'apps/shop' } }); });
    await page.keyboard.press('Control+Enter'); await settle(page);
    const at = await page.evaluate(() => { let e = document.activeElement; while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement; return e?.dataset?.cell || e?.className; });
    check(/^(shell|agent:)/.test(at), `Ctrl+Enter is done, the keyboard is on a start (${at})`);
    await page.keyboard.press('End'); await page.keyboard.press('Enter');
    await page.waitForFunction((q) => document.querySelector(q).testApi().tabs.length > 0, FR); for (let i = 0; i < 50 && !body; i++) await sleep(50);
    check(body?.tiles?.join() === `${TILE},apps/shop,apps/stock,lib/items` && body.cwd === TILE && body.provider === 'opencode', `a start is on all of them (${JSON.stringify(body)})`);
    check(await T('(t) => t.several.tiles') === null, 'the next one is on this tile again');
    await page.waitForFunction((q) => /apps\/shop: no/.test(document.querySelector(q).shadowRoot.querySelector('bx-agent')?.shadowRoot.textContent || ''), FR);
    await page.unroute('**/api/xbin/term/sessions'); await T('(t) => t.closeTab(0)');

    // ---- couldn't be listed ----
    await T('(t) => t.open("term")'); await settle(page); const was = fx.view; fx.view = null;
    await waitSel(page, `${FR} .launcher [data-add-tiles]`); await page.locator(`${FR} .launcher [data-add-tiles]`).click(); await waitSel(page, `${FR} bx-tile-picker [data-again]`);
    fx.view = was; await page.locator(`${FR} bx-tile-picker [data-again]`).click(); await loaded();
    check((await list()).length === was.tiles.length - 1, 'a list that failed says so, and Try again lists them'); await page.keyboard.press('Escape');

    // ---- the session's head and its list ----
    fx.sessions = [{ id: 's1', cwd: TILE, kind: 'agent', provider: 'claude', name: '', tiles: SIX, status: 'idle', turn: 1, net: 'internet', home: { mode: 'own' } }]; fx.hist = [];
    await mount(); const CH = `${FR} bx-agent bx-session-tiles`; await waitSel(page, `${CH} .chip`); await waitSel(page, `${FR} bx-agent .bxc-changes`);
    check((await text('.ptab .lbl')).trim() === 'crawler and 5 more' && (await text('bx-agent bx-session-tiles .chip')).trim() === '6 tiles', 'called by its tiles until it has a name; one chip in its head');
    for (const [w, h, name] of SIZES) {
      await size(w, h); await page.locator(`${CH} .chip`).click(); await page.waitForFunction((q) => document.querySelector(q).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('bx-session-tiles').testApi().rows.some((r) => r.state === 'other'), FR); await settle(page);
      const bad = await page.locator(`${CH} .panel`).evaluate(past);
      check(!bad.length, `its list from a ${name} window: on the screen, nothing past its edges (${bad})`);
      const cols = await page.locator(`${CH} .panel`).evaluate((p) => [...p.querySelectorAll('.row')].map((r) => {
        const b = (q) => r.querySelector(q)?.getBoundingClientRect(), nm = r.querySelector('.nm');
        return { tile: r.dataset.tile.split('/').pop(), state: Math.round(b('.st').left), cut: nm.scrollWidth > nm.clientWidth, lines: !!r.querySelector('.df')?.textContent.trim(), room: Math.round(r.getBoundingClientRect().right - b('.nm').right - b('.st').width) };
      }));
      check(new Set(cols.map((c) => c.state)).size === 1, `${name}: every row's state stands in one column (${cols.map((c) => c.state)})`);
      check(!cols.some((c) => c.cut && !c.lines && c.room > 20), `${name}: no name is cut beside figures that aren't there (${JSON.stringify(cols.filter((c) => c.cut))})`);
      await pic(`tiles-${name}`);
      if (name === 'default') {
        const r = await page.locator(CH).evaluate((e) => e.testApi().rows);
        check(JSON.stringify(r.map((x) => [x.tile, x.state, x.lines])) === JSON.stringify([[TILE, 'live', '+12−3'], ['apps/invoices', 'other', ''], [SIX[2], 'live', ''], ['apps/shop', 'failed', '+33−1'], ['apps/stock', 'paused', ''], ['lib/items', 'live', '+1240−1118']]), `each tile's lines of the last turn and its state (${JSON.stringify(r)})`);
        await page.locator(`${CH} .row[data-tile="apps/shop"] .df`).click(); await settle(page); await page.locator(`${CH} .files .bxc-frow summary`).first().click(); await waitSel(page, `${CH} .files .bxc-diff`);
        check(fx.diffs.at(-1) === 'apps/shop:main.go', `a press on its figures: the files, and a file's own diff of that tile (${fx.diffs})`); await pic('tiles-diff');
      }
      await page.keyboard.press('Escape'); await settle(page);
    }
    await size(784, 500);
    const places = await page.locator(`${FR} bx-agent .bxc-tool`).evaluateAll((l) => l.map((e) => e.querySelector('.bxc-place')?.textContent || ''));
    check(places.join() === 'items,stock,2 tiles', `a call's card names the tile it is about (${places})`);
    const sum = page.locator(`${FR} bx-agent .bxc-changes summary`).first();
    check((await sum.innerText()).replace(/\s+/g, ' ').trim() === 'This turn changed 4 files in 3 tiles +1285 −1122', `the turn's summary (${await sum.innerText()})`);
    await sum.click(); await waitSel(page, `${FR} bx-agent .bxc-ftile`);
    check((await page.locator(`${FR} bx-agent .bxc-ftn`).allInnerTexts()).join() === `${TILE},apps/shop,lib/items`, 'its files under their tiles'); await pic('changes');
    fx.log = [...LOG, ...ASKS]; fx.status = 'waiting_permission'; await mount(); await waitSel(page, `${FR} bx-agent .bxc-pgroup`);
    check((await page.locator(`${FR} bx-agent .bxc-pgline .bxc-place`).allInnerTexts()).join() === 'shop,6 tiles' && (await text('bx-agent .bxc-pgwhere')).trim() === 'crawler and 5 more', 'requests: each names its tile, or how many a command may reach'); await pic('asks');

    // ---- a tile added while a turn runs ----
    fx.log = LOG; fx.status = 'running'; await mount(); await waitSel(page, `${CH} .chip`);
    const tabMenu = () => page.locator(`${FR} .ptab`).first().click({ button: 'right' });
    await tabMenu(); await page.locator(`${FR} bx-menu .it`, { hasText: 'Add tiles' }).click(); await page.waitForFunction((q) => document.querySelector(q).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('bx-session-tiles').testApi().picker?.loaded, FR); await settle(page);
    check(await page.locator(`${CH} bx-tile-picker [data-go]`).isDisabled(), 'its tab\'s menu has it too: nothing to do before a tick');
    await page.keyboard.type('leads-14'); await page.keyboard.press('Enter'); await settle(page); await pic('add-running');
    check((await page.locator(`${CH} bx-tile-picker .end`).innerText()).replace(/\s+/g, ' ').trim() === '7 tiles when the turn ends Clear Restart on 7 tiles', 'the button says its act, and what it waits for');
    await page.keyboard.press('Control+Enter'); await settle(page);
    const waits = `${CH} [data-tiles-pending]`, agentKey = () => T('(t) => t.tabs.map((x) => `${x.id} ${x.ended ? "ended" : "live"} ${(x.tiles || []).length}`).join()');
    await waitSel(page, waits, { timeout: 10000 }); // (the tab asks for what it missed every 2 s while a turn runs)
    check(/^Restarts on 7 tiles when this turn ends/.test((await text('bx-agent [data-tiles-pending]')).trim()) && fx.restarts.length === 1 && fx.restarts[0].when === 'idle', 'xbind keeps it for the turn’s end, and the head says so'); await pic('add-pending');
    await page.locator(`${waits} .link`).first().click(); await page.waitForFunction((q) => !document.querySelector(q).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('bx-session-tiles').testApi().pending, FR);
    check(true, 'and Cancel takes it back, there'); fx.restarts.length = 0;
    // another browser asked for it: drawn the same, and "now" asks first
    fx.next.push({ seq: LOG.length + fx.next.length + 1, type: 'restart', data: { waits: { at: 1, tiles: [...SIX, 'finance/leads-14'], signin: { use: 'si_1', name: 'Work' } } }, ts: 2 });
    await waitSel(page, waits, { timeout: 10000 });
    check(/^Restarts on 7 tiles with Work when this turn ends/.test((await text('bx-agent [data-tiles-pending]')).trim()) && !(await page.locator(`${FR} bx-agent bx-agent-switch [data-switch-pending]`).count()), 'one asked for elsewhere, with a sign-in: one line says both');
    await page.locator(`${waits} .link`).last().click(); await page.waitForFunction((q) => /Stop the turn and restart on 7 tiles/.test(JSON.stringify(document.querySelector(q).testApi().dialog || '')), FR); await T('(t) => t.answerDialog(null)'); await settle(page);
    check(!fx.restarts.length, 'Restart now asks before it stops the turn');
    // the turn ends: xbind opens it again, and the tab goes on with what is typed in its box
    await page.locator(`${FR} bx-agent textarea`).fill('half a sentence'); await page.keyboard.press('End'); const before = await page.evaluate((q) => { const a = document.querySelector(q).shadowRoot.querySelector('bx-agent'); a.mark = 1; return a.dataset.key; }, FR);
    fx.next.push({ seq: LOG.length + fx.next.length + 1, type: 'turn.end', data: { turn: 2, stopReason: 'end_turn' }, ts: 2 }, { seq: LOG.length + fx.next.length + 2, type: 'status', data: { status: 'idle' }, ts: 2 }, { seq: LOG.length + fx.next.length + 3, type: 'status', data: { status: 'exited' }, ts: 2 }); fx.reopen([...SIX, 'finance/leads-14']);
    await page.waitForFunction((q) => /another session’s log/.test(document.querySelector(q).shadowRoot.querySelector('bx-agent').shadowRoot.textContent), FR, { timeout: 15000 });
    const went = await page.evaluate((q) => { const f = document.querySelector(q), a = f.shadowRoot.querySelector('bx-agent'); return { key: a.dataset.key, mark: a.mark, box: a.renderRoot.querySelector('bx-chat-composer').renderRoot.querySelector('textarea').value, at: a.renderRoot.activeElement?.localName, tiles: a.tiles.length }; }, FR);
    check(await agentKey() === 's2 live 7' && went.key === before && went.mark === 1 && went.box === 'half a sentence' && went.at === 'textarea' && went.tiles === 7, `the turn ended: its tab goes on as the new session, the words in its box and the keyboard with it (${JSON.stringify([await agentKey(), went])})`);
    fx.next = []; fx.restarts.length = 0; await page.locator(`${FR} bx-agent textarea`).fill('');
    fx.sessions = [{ ...fx.sessions[0], id: 's1', tiles: SIX, was: undefined }]; fx.status = 'idle'; await mount(); await waitSel(page, `${CH} .chip`); await page.locator(`${CH} .chip`).click(); await page.locator(`${CH} [data-add-tiles]`).click(); await page.waitForFunction((q) => document.querySelector(q).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('bx-session-tiles').testApi().picker?.loaded, FR);
    await settle(page); await page.keyboard.type('leads-14'); await page.keyboard.press('Enter'); await page.keyboard.press('Control+Enter'); for (let i = 0; i < 60 && !fx.restarts.length; i++) await sleep(50);
    check(fx.restarts.length === 1 && fx.restarts[0].tiles.length === 7 && fx.restarts[0].tiles[0] === TILE && fx.restarts[0].tiles.includes('finance/leads-14'), `no turn: it restarts at once on what is ticked (${JSON.stringify(fx.restarts[0]?.tiles)})`);
    await page.waitForFunction((q) => (document.querySelector(q).testApi().tabs[0]?.tiles || []).length === 7, FR); await settle(page);
    check(await keyboardAt(page) !== LINE, `its message line didn't have the keyboard, and hasn't now (${await keyboardAt(page)})`);
    // once more, from the message line; and from there after a press on the conversation
    for (const [what, first] of [['had', null], ['had it, before a press on the conversation,', `${FR} bx-agent .scroll`]]) {
      fx.next = []; fx.restarts.length = 0; fx.sessions = [{ ...fx.sessions[0], id: 's1', tiles: SIX, was: undefined }]; await mount(); await waitSel(page, `${CH} .chip`);
      await page.locator(`${FR} bx-agent textarea`).click(); if (first) await page.locator(first).click({ position: { x: 5, y: 5 } });
      await page.locator(`${CH} .chip`).click(); await page.locator(`${CH} [data-add-tiles]`).click(); await page.waitForFunction((q) => document.querySelector(q).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('bx-session-tiles').testApi().picker?.loaded, FR);
      await settle(page); await page.keyboard.type('leads-14'); await page.keyboard.press('Enter'); await page.locator(`${CH} bx-tile-picker [data-go]`).click();
      await page.waitForFunction((q) => (document.querySelector(q).testApi().tabs[0]?.tiles || []).length === 7, FR); await settle(page);
      check((await keyboardAt(page) === LINE) === !first, `its message line ${what} the keyboard: ${first ? 'it stays away' : 'it is there again'} (${await keyboardAt(page)})`);
    }
    const words = await page.evaluate((q) => { const f = document.querySelector(q); return JSON.stringify([...f.shadowRoot.querySelectorAll('*')].map((e) => e.title || '')) + f.shadowRoot.textContent; }, FR);
    check(!/·/.test(words), 'no "·" anywhere');
    check(!errs.length, `no page error (${errs.slice(0, 2)})`);
  } finally { await closeCtx(ctx, page); }
}

// ---- the Agent tab in the smallest windows ---------------------------------------------------------

// A tile's window as it floats over a screen, beside the workspace agent's dock, on a session of one tile and of six.
async function small(browser, check) {
  const { fakeDelegation } = require('./agentchrome');
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1200, height: 700 } });
  const errs = []; page.on('pageerror', (e) => errs.push(e.message));
  const fx = await fixtures(page); await fakeDelegation(ctx);
  const sent = []; await page.route('**/api/xbin/term/sessions/s1/**', (r) => { if (r.request().method() !== 'POST') return r.fallback(); sent.push([r.request().url().split('/s1/')[1], r.request().postDataJSON()]); return r.fulfill({ json: {} }); });
  const FR = `bx-frame[src="${TILE}"]`, AG = `${FR} bx-agent`;
  // where everything stands, and what a press at a thing's middle meets
  const measure = () => fr(page, TILE, (f, t, tile) => {
    const R = t.frameFor(tile).shadowRoot, a = R.querySelector('bx-agent'), A = a.shadowRoot, $ = (q) => A.querySelector(q), r = (e) => e.getBoundingClientRect();
    const pane = r(a), bar = r(R.querySelector('.status')), foot = r($('.foot')), conv = $('.scroll'), line = r($('.bxc-compose')), pop = r(R.querySelector('.pop'));
    const top = (x, y) => { let e = document.elementFromPoint(x, y); while (e?.shadowRoot?.elementFromPoint(x, y) && e.shadowRoot.elementFromPoint(x, y) !== e) e = e.shadowRoot.elementFromPoint(x, y); return e; };
    const hit = (e) => { const b = r(e), at = top((b.left + b.right) / 2, (b.top + b.bottom) / 2); return at === e || e.contains(at) || !!at?.getRootNode().host && e.contains(at.getRootNode().host); };
    const bad = [];
    if (foot.bottom > pane.bottom + 0.5 || pane.bottom > bar.top + 0.5) bad.push(`the foot ends at ${foot.bottom}, the pane at ${pane.bottom}, the status bar starts at ${bar.top}`);
    if (line.top < foot.top - 0.5 || line.bottom > foot.bottom + 0.5) bad.push('the message line is cut');
    if (Math.abs(r(conv).bottom - foot.top) > 0.5) bad.push('the foot is over the conversation');
    for (const [n, e] of [['the conversation', conv], ['the foot', $('.foot')], ['the pane', a]]) if (e.scrollWidth > e.clientWidth) bad.push(`${n} scrolls sideways`);
    for (const e of [$('.bxc-send'), $('.bxc-compose textarea'), $('.bxc-attach'), $('.bxc-stop'), ...R.querySelectorAll('.status button, .status select')]) if (e && r(e).width && !hit(e)) bad.push(`something is over ${e.className || e.localName}`);
    const nm = R.querySelector('.status .who .lbl'), ends = [...A.querySelectorAll('.status .tail > *')].map(r).filter((b) => b.height).map((b) => Math.round((b.top + b.bottom) / 2));
    if (nm.scrollWidth > nm.clientWidth) bad.push(`the session's name is cut on the bar: ${nm.textContent}`);
    if (ends.length && Math.max(...ends) - Math.min(...ends) > 1) bad.push(`Sign-ins and Diagnose are on two lines (${ends})`);
    return { pop: `${pop.width}x${pop.height}`, conv: Math.round(conv.clientHeight), box: Math.round(r($('.bxc-compose textarea')).width), bad };
  }, TILE);
  // whether a part of the foot, or of the conversation, can be seen whole
  const seen = (q, inside) => fr(page, TILE, (f, t, [tile, q, inside]) => {
    const A = t.frameFor(tile).shadowRoot.querySelector('bx-agent').shadowRoot, e = A.querySelector(q)?.getBoundingClientRect(), b = A.querySelector(inside).getBoundingClientRect(), end = inside === '.foot' ? A.querySelector('.bxc-compose').getBoundingClientRect().top : b.bottom;
    return !!e && e.height > 0 && e.top >= b.top - 1 && e.bottom <= end + 5; // (its line's ground starts in the gap)
  }, [TILE, q, inside]);
  const S = (tiles, status) => [{ id: 's1', cwd: TILE, kind: 'agent', provider: 'claude', name: '', ...(tiles > 1 ? { tiles: SIX } : {}), status, turn: 1, net: 'internet', home: { mode: 'own' } }];
  const size = async (w, h) => { await fr(page, TILE, (f, t, [w, h]) => f.setPop({ x: 260, y: 120, w, h }), [w, h]); await settle(page); await settle(page); };
  const states = [['one tile', 1, 'idle', LOG], ['six tiles', 6, 'idle', LOG], ['a request', 6, 'waiting_permission', [...LOG, ...ASKS]], ['a turn', 6, 'running', LOG]];
  try {
    for (const [what, tiles, status, log] of states) {
      fx.sessions = S(tiles, status); fx.log = log; fx.status = status; fx.next = [];
      await openShell(page); await usePersonalScreen(page); await openTile(page, TILE);
      await fr(page, TILE, (f) => { f.open('term'); }); await waitSel(page, `${AG} .bxc-send`); await waitSel(page, `${AG} .bxc-pickers select`);
      if (what === 'one tile') { await page.click('bx-shell button.chip.agent'); await page.waitForSelector('bx-shell bx-agent-dock[open] header'); }
      for (const [w, h] of [[420, 300], [380, 260], [380, 220]]) {
        await size(w, h); const m = await measure();
        check(m.pop === `${w}x${h}` && !m.bad.length && m.conv >= 48 && m.box >= 120, `${what} in a ${w}x${h} window: the conversation, the message line and Send in reach, nothing over anything (${JSON.stringify(m)})`);
        await page.screenshot({ path: `${OUT}/several-small-${what.replace(/ /g, '-')}-${w}x${h}-${THEME}.png` });
      }
      // the smallest: used
      if (what === 'one tile') {
        await page.locator(`${AG} .bxc-pickers select`).focus(); await settle(page);
        check(await seen('.bxc-pickers select', '.foot'), 'the mode, past the fold: the keyboard goes there and it shows');
        await page.locator(`${AG} .bxc-compose textarea`).click(); await page.keyboard.type('one'); await page.keyboard.press('Shift+Enter'); await page.keyboard.type('two'); await settle(page);
        const m = await measure(); check(!m.bad.length && m.conv >= 48, `two lines written: still nothing over anything (${JSON.stringify(m)})`);
        await page.locator(`${AG} .bxc-send`).click(); for (let i = 0; i < 60 && !sent.length; i++) await sleep(50);
        check(sent.some(([, b]) => b.text === 'one\ntwo'), `Send sends it (${JSON.stringify(sent)})`); sent.length = 0;
        await page.waitForFunction((t) => !document.querySelector('bx-shell').testApi().frameFor(t).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('.bxc-compose textarea').value, TILE);
      }
      if (what === 'a request') {
        await page.locator(`${AG} .bxc-pgroup .bxc-btns button`, { hasText: 'Deny' }).first().click(); for (let i = 0; i < 60 && !sent.length; i++) await sleep(50);
        check(sent.length > 0, `a request is answered there (${JSON.stringify(sent)})`); sent.length = 0;
      }
      if (what === 'a turn') {
        check(await seen('.status', '.foot') || await seen('.status .dot', '.foot'), 'the session\'s state shows');
        fx.next = [{ seq: log.length + 1, type: 'queue', data: { items: [{ id: 'q1', text: 'and then run the tests' }] }, ts: 2 }];
        await waitSel(page, `${AG} .bxc-qchip`, { timeout: 20000 }); await settle(page); await settle(page);
        const m = await measure(); check(await seen('.bxc-qchip', '.foot') && !m.bad.length, `a message held for the turn's end shows as it comes (${JSON.stringify(m)})`);
        await page.screenshot({ path: `${OUT}/several-small-held-${THEME}.png` });
        fx.next.push({ seq: log.length + 2, type: 'queue', data: { items: [] }, ts: 2 });
        await page.waitForFunction((t) => !document.querySelector('bx-shell').testApi().frameFor(t).shadowRoot.querySelector('bx-agent').shadowRoot.querySelector('.bxc-qchip'), TILE, { timeout: 20000 }); await settle(page);
        check(await seen('.status .dot', '.foot'), 'once it is gone the state shows again');
      }
      await fr(page, TILE, (f) => { f.closeTerminal(); });
    }
    check(!errs.length, `no page error (${errs.slice(0, 2)})`);
  } finally { await closeCtx(ctx, page); }
}

// ---- a real family -----------------------------------------------------------------------------

const F = ['fam/orders', 'fam/shop', 'fam/stock'], [ORDERS, SHOP, STOCK] = F, EXTRA = 'apps/pinned';

async function real(browser, check, skip) {
  if (process.env.HARNESS_ISOLATE === '1') { skip('the scripted agent (XBIN_AGENT_FAKE, a host path) can\'t start inside a tile\'s sandbox under HARNESS_ISOLATE=1: run it unisolated'); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1700, height: 1000 } });
  const errs = []; page.on('pageerror', (e) => errs.push(e.message));
  const api = async (m, p, data) => { const r = await ctx.request.fetch(`${URL}/api/xbin${p}`, { method: m, ...(data ? { data } : {}) }); return { ok: r.ok(), status: r.status(), body: await r.json().catch(() => null) }; };
  const until = async (fn, label, ms = 20000) => { const t = Date.now(); for (;;) { const v = await fn(); if (v) return v; if (Date.now() - t > ms) throw new Error(`waited for ${label}`); await sleep(80); } };
  const rows = async (tile, more = '&several=1') => (await api('GET', `/term/sessions?cwd=${enc(tile)}${more}`)).body || [];
  const src = async (tile, path) => (await api('GET', `/code/file?component=${enc(tile)}&file=${enc(path)}`)).body?.content ?? '';
  const pop = (tile) => `bx-frame[src="${tile}"] .pop`;
  let two = null;
  try {
    for (const t of F) { const r = await api('POST', '/create', { path: t, owner: 'org:devs', title: t.split('/')[1] }); if (!r.ok) throw new Error(`create ${t}: ${r.status} ${JSON.stringify(r.body)}`); }
    // the second person: may open terminals on all of them, as a member of their org
    await api('POST', '/users', { id: 'fam2', name: 'Fam Two', role: 'user', password: 'devpass123', tiles: { ...Object.fromEntries(F.map((t) => [t, 'terminal'])), 'apps/leads': 'read' } });
    two = await login(browser, 'fam2', 'devpass123', { viewport: { width: 1200, height: 800 } });
    const twoRows = async () => (await Promise.all(F.map(async (t) => (await (await two.ctx.request.get(`${URL}/api/xbin/term/sessions?cwd=${enc(t)}&several=1`)).json())))).flat();
    const heard = await two.page.evaluate(() => { window.heard = []; const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws/events`); ws.onmessage = (m) => { const e = JSON.parse(m.data); if (e.type === 'term' || e.type === 'session') window.heard.push(e.type); }; return new Promise((ok) => { ws.onopen = () => ok(true); }); });
    check(heard === true, 'a second person who may open terminals on all three is signed in and listens');

    // the page's events, which a check holds back for a moment (each on its own socket: a tile's document has one too)
    const ev = { hold: false, q: [], let() { ev.hold = false; for (const send of ev.q.splice(0)) send(); } };
    await page.routeWebSocket(/\/ws\/events/, (ws) => { const srv = ws.connectToServer(); srv.onMessage((m) => { if (ev.hold) ev.q.push(() => ws.send(m)); else ws.send(m); }); });
    await openShell(page); await usePersonalScreen(page);
    for (const t of F) await openTile(page, t);
    await fr(page, ORDERS, (f) => { f.open('term'); });
    await waitSel(page, `${pop(ORDERS)} .launcher .lcard[data-provider="fake"]`);

    // ---- started from the list ----
    await page.locator(`${pop(ORDERS)} .launcher [data-add-tiles]`).click();
    await waitFor(page, (t, o) => t.frameFor(o).testApi().several.picker?.loaded, ORDERS, { label: 'xbind lists the tiles' });
    const list = await fr(page, ORDERS, (f) => ({ rows: f.several.picker.rows, presses: f.several.picker.presses }));
    check([SHOP, STOCK].every((t) => list.rows.some((r) => r.tile === t && r.can)) && !list.rows.some((r) => r.tile === ORDERS) && list.presses.some((p) => p.key === 'near' && p.n === 2), `xbind's list: its folder first, never itself (${JSON.stringify(list.presses)} ${JSON.stringify(list.rows.slice(0, 3))})`);
    await page.locator(`${pop(ORDERS)} bx-tile-picker [data-press="near"]`).click(); await page.locator(`${pop(ORDERS)} bx-tile-picker [data-go]`).click(); await settle(page);
    check((await page.locator(`${pop(ORDERS)} .launcher .lhead`).innerText()).trim() === 'Start a session in orders and 2 more', 'one press and Done: the heading says all three');
    await waitSel(page, `${pop(ORDERS)} .launcher .lcard[data-provider="fake"]`); await page.locator(`${pop(ORDERS)} .launcher .lcard[data-provider="fake"]`).click();
    const row = await until(async () => (await rows(ORDERS)).find((r) => r.kind === 'agent' && (r.tiles || []).length === 3), 'a session on three tiles');
    check(row.cwd === ORDERS && row.tiles.join() === F.join(), `it is on all three, its first where it started (${JSON.stringify(row.tiles)})`);
    await waitFor(page, (t, a) => t.frameFor(a.o).testApi().tabs.some((x) => x.id === a.id && x.tiles?.length === 3), { o: ORDERS, id: row.id }, { label: 'its tab' });
    await waitFor(page, (t, o) => t.frameFor(o).testApi().agent()?.status === 'idle', ORDERS, { timeout: 20000, label: 'the agent is there' });
    check(await page.evaluate(() => { let e = document.activeElement; while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement; return !!e?.matches('bx-chat-composer textarea'); }), 'started with the mouse: the keyboard is on its message line');

    // ---- it writes in all of them; what the others' windows say while it does ----
    await fr(page, ORDERS, (f) => f.agent().send('fakeacp-steps: printf one > note.txt; printf two > ../shop/note.txt; printf three > ../stock/note.txt ||| until [ -e go ]; do sleep 0.1; done; rm go'));
    await waitFor(page, (t, o) => (t.frameFor(o).testApi().agent()?.pending || []).length === 1, ORDERS, { timeout: 20000, label: 'it asks' });
    const ask = page.locator(`${pop(ORDERS)} bx-agent .bxc-perm .bxc-place`);
    check((await ask.first().innerText()).trim() === '3 tiles', `the request says how many tiles its command is about (${await ask.first().innerText()})`);
    const pid = (await fr(page, ORDERS, (f) => f.agent().pending))[0].pid;
    await fr(page, ORDERS, (f, t, p) => f.agent().permit(p, 'allow_always'), pid);
    await waitFor(page, (t, s) => { const n = t.frameFor(s)?.testApi().agentNote; return n?.shown && n.state === 'working'; }, SHOP, { timeout: 20000, label: 'the strip on the shop' });
    const note = await fr(page, SHOP, (f) => f.agentNote);
    check(note.words === 'works here and on 2 more tiles' && note.session === row.id, `the strip on another of its tiles (${JSON.stringify(note)})`);
    await shot(page, `several-strips-${THEME}`);
    await until(async () => (await src(STOCK, 'note.txt')) === 'three', 'what it wrote in the third tile');
    check((await src(ORDERS, 'note.txt')) === 'one' && (await src(SHOP, 'note.txt')) === 'two', 'it wrote in all of them');
    await fr(page, SHOP, (f) => { f.open('term'); });
    await waitFor(page, (t, s) => t.frameFor(s).testApi().several.guests.length === 1, SHOP, { label: 'its row in the shop\'s window' });
    const g = (await fr(page, SHOP, (f) => f.several.guests))[0];
    check(g.id === row.id && g.tiles === '3 tiles' && g.state === 'working' && !(await fr(page, SHOP, (f) => f.tabs)).length, `there it is a row, no tab (${JSON.stringify(g)})`);
    const held = await until(async () => { const h = await fr(page, SHOP, (f) => f.hold.state); return h.held && h.changed ? h : null; }, 'the shop\'s hold');
    check((await page.locator(`${pop(SHOP)} .status .hold`).getAttribute('title')).includes('works on this tile and on 2 more'), `saves held: the tooltip says where else it works (${JSON.stringify(held)})`);
    await shot(page, `several-row-${THEME}`);
    await page.locator(`${pop(SHOP)} .ptabs .ib[aria-label="new session"]`).click(); await settle(page);
    check(await page.locator(`${pop(SHOP)} bx-menu .it`, { hasText: '3 tiles' }).count() === 1, 'and in the + menu'); await page.keyboard.press('Escape');
    await fr(page, ORDERS, (f) => f.closeTerminal()); await settle(page);
    await page.locator(`${pop(SHOP)} [data-guests] .lresume`).click();
    await waitFor(page, (t, a) => { const f = t.frameFor(a.o).testApi(); return f.terminalOpen && f.tabs[f.activeTab]?.id === a.id; }, { o: ORDERS, id: row.id }, { label: 'a press goes to its tab, in its own window' });
    await fr(page, SHOP, (f) => f.closeTerminal()); await settle(page);
    check((await rows(ORDERS)).some((r) => r.id === row.id), 'closing the other window ends nothing');
    check(!(await twoRows()).length, 'the second person\'s lists have none of it');

    // ---- the turn's end: what changed, by tile ----
    const go = await api('PUT', `/code/file?component=${enc(ORDERS)}&file=go`, { content: 'go\n', base: '' }); if (!go.ok) throw new Error(`PUT go: ${go.status} ${JSON.stringify(go.body)}`);
    await waitSel(page, `${pop(ORDERS)} bx-agent .bxc-changes`, { timeout: 20000 });
    const sum = page.locator(`${pop(ORDERS)} bx-agent .bxc-changes summary`).first();
    check(/^This turn changed 3 files in 3 tiles \+3/.test((await sum.innerText()).replace(/\s+/g, ' ')), `the turn's summary (${(await sum.innerText()).replace(/\s+/g, ' ')})`);
    await sum.click(); await settle(page); await page.locator(`${pop(ORDERS)} bx-agent .bxc-ftile[data-tile="${SHOP}"] + .bxc-flist summary`).click();
    await waitSel(page, `${pop(ORDERS)} bx-agent .bxc-ftile[data-tile="${SHOP}"] + .bxc-flist .bxc-diff`);
    check(/two/.test(await page.locator(`${pop(ORDERS)} bx-agent .bxc-ftile[data-tile="${SHOP}"] + .bxc-flist .bxc-diff`).innerText()), 'a file\'s diff is its own tile\'s'); await shot(page, `several-changes-${THEME}`);
    const CH = `${pop(ORDERS)} bx-agent bx-session-tiles`;
    await page.locator(`${CH} .chip`).click(); await settle(page);
    const tl = await page.locator(CH).evaluate((e) => e.testApi().rows);
    check(tl.map((r) => r.tile).join() === F.join() && tl.every((r) => r.lines === '+1−0'), `its list: each tile and its lines (${JSON.stringify(tl)})`);
    await page.locator(`${CH} .row[data-tile="${STOCK}"] .t`).click();
    await waitFor(page, (t, s) => t.frameFor(s)?.testApi().terminalOpen, STOCK, { label: 'a press opens that tile\'s window' }); await fr(page, STOCK, (f) => f.closeTerminal());

    // ---- a tile more; another browser of the same person shows the session meanwhile ----
    const away = await login(browser, 'admin', 'admin', { viewport: { width: 1200, height: 800 } });
    await openShell(away.page); await usePersonalScreen(away.page); await openTile(away.page, ORDERS); await fr(away.page, ORDERS, (f, t, id) => f.open({ session: id }), row.id);
    await waitFor(away.page, (t, a) => t.frameFor(a.o).testApi().agent()?.sessionId === a.id && t.frameFor(a.o).testApi().agent().status === 'idle', { o: ORDERS, id: row.id }, { label: 'the session in the other browser' });
    const awayTab = await fr(away.page, ORDERS, (f) => f.tabs.map((x) => x.key).join());
    await fr(page, ORDERS, (f) => { f.open('term'); }); await page.locator(`${CH} .chip`).click(); await page.locator(`${CH} [data-add-tiles]`).click();
    await until(() => page.locator(CH).evaluate((e) => !!e.testApi().picker?.loaded), 'the list'); await settle(page);
    await page.locator(CH).evaluate((e, t) => e.testApi().picker.tick(t), EXTRA); await page.locator(`${CH} bx-tile-picker [data-go]`).click();
    const old = row.id, more = await until(async () => (await rows(ORDERS)).find((r) => r.kind === 'agent' && (r.tiles || []).length === 4), 'the session on four tiles');
    check(more.tiles.join() === [ORDERS, EXTRA, SHOP, STOCK].join(), `it was opened again with one more (${JSON.stringify(more.tiles)})`);
    await waitFor(page, (t, a) => { const x = t.frameFor(a.o).testApi().tabs.filter((s) => !s.ended); return x.length === 1 && x[0].id === a.id && x[0].tiles.length === 4; }, { o: ORDERS, id: more.id }, { timeout: 20000, label: 'one tab, the new session\'s' });
    await waitFor(page, (t, o) => t.frameFor(o).testApi().agent()?.status === 'idle', ORDERS, { timeout: 20000, label: 'it is back' });

    await waitFor(away.page, (t, a) => { const f = t.frameFor(a.o).testApi(); return f.agent()?.sessionId === a.id && f.agent().status === 'idle' && f.agent().blocks.some((b) => /resumed fake-1/.test(b.text || '')); }, { o: ORDERS, id: more.id }, { timeout: 20000, label: 'the other browser goes on with it' });
    const then = await fr(away.page, ORDERS, (f) => f.tabs);
    check(then.length === 1 && then[0].key === awayTab && !then[0].ended && then[0].id === more.id, `there it is the tab it was, no ended one beside it (${JSON.stringify(then.map((x) => [x.id, x.ended]))})`);
    await closeCtx(away.ctx, away.page);
    const said = () => fr(page, ORDERS, (f) => f.agent().blocks.map((b) => b.text || '').join('\n'));
    await until(async () => /resumed fake-1/.test(await said()), 'its conversation, replayed (the scripted agent\'s own words for one)');
    await fr(page, ORDERS, (f) => f.agent().send('todo')); // (one that says nothing after a restart leaves no past session of its own)
    await until(async () => /todo done/.test(await said()) && (await fr(page, ORDERS, (f) => f.agent().status)) === 'idle', 'a turn on four tiles');

    // ---- the one it was opened again from, read: it says where its conversation is, and leads there ----
    await page.locator(`${pop(ORDERS)} bx-agent`).evaluate((a, id) => a.dispatchEvent(new CustomEvent('bx-agent-open', { bubbles: true, detail: { id, past: true } })), old);
    const FOOT = `${pop(ORDERS)} bx-agent[history="${old}"] .foot`; await waitSel(page, `${FOOT} [data-went-on]`, { timeout: 10000 }); await settle(page);
    const foot = (await page.locator(`${FOOT} .status`).allInnerTexts()).join(' ').replace(/\s+/g, ' ');
    check(/This conversation went on in a later session Open that session/.test(foot) && !/process ended|Resume/.test(foot) && !(await page.locator(`${FOOT} .err`).count()), `a past session that was opened again says so, and nothing in red (${foot})`);
    await shot(page, `several-went-on-${THEME}`); await page.locator(`${FOOT} [data-went-on]`).click();
    await waitFor(page, (t, a) => { const f = t.frameFor(a.o).testApi(); return f.tabs[f.activeTab]?.id === a.id; }, { o: ORDERS, id: more.id }, { label: 'the press goes to it' });
    await fr(page, ORDERS, (f) => f.closeTab(f.tabs.findIndex((x) => x.history)));

    // ---- shown while xbind's word of it brings another listing: the one it asked is overtaken, and says nothing ----
    ev.hold = true;
    const late = (await api('POST', '/term/sessions', { cwd: ORDERS, kind: 'agent', provider: 'fake', tiles: [ORDERS, SHOP] })).body;
    let n = 0, second, third; const asked2 = new Promise((r) => { second = r; }), asked3 = new Promise((r) => { third = r; });
    const LISTS = (u) => u.pathname === '/api/xbin/term/sessions' && u.search === `?cwd=${enc(ORDERS)}&several=1`;
    await page.route(LISTS, async (r) => {
      const k = ++n; // the first answers once the second is asked, the second once a third is (or the answer is there)
      if (k === 1) { ev.let(); await asked2; } else if (k === 2) { second(); await asked3; } else third();
      return r.fallback();
    });
    const shown = await page.evaluate(([o, id]) => document.querySelector('bx-shell').testApi().frameFor(o).open({ session: id }), [ORDERS, late.id]); third();
    const at = await fr(page, ORDERS, (f) => f.tabs[f.activeTab]?.id);
    check(shown === true && at === late.id && n >= 3, `a session that has just begun is shown, whichever listing says it (${JSON.stringify({ shown, n })})`);
    await page.unroute(LISTS); await api('DELETE', `/term/sessions/${enc(late.id)}`);

    // ---- past: in every one of its tiles, resumed with them from another's window ----
    await api('DELETE', `/term/sessions/${enc(more.id)}`);
    const past = await until(async () => ((await api('GET', `/agent/history?cwd=${enc(SHOP)}&several=1`)).body || []).find((r) => r.id === more.id), 'the past session, asked of another of its tiles');
    check(past.tiles.join() === more.tiles.join(), 'a past session is listed for each of its tiles');
    await fr(page, SHOP, (f) => { f.open('term'); }); await waitSel(page, `${pop(SHOP)} .lrecent .lnm`);
    if (past.loadable && !past.resumeGone) {
      await page.locator(`${pop(SHOP)} .lrow:has(.lnm) .lresume`).first().click();
      const again = await until(async () => (await rows(SHOP)).find((r) => r.kind === 'agent' && r.id !== more.id && (r.tiles || []).length === 4), 'resumed with its tiles');
      check(again.cwd === ORDERS, 'resumed from another tile\'s window: its tab is where it was');
      await waitFor(page, (t, a) => { const f = t.frameFor(a.o).testApi(); return f.terminalOpen && f.tabs[f.activeTab]?.id === a.id; }, { o: ORDERS, id: again.id }, { label: 'shown there' });
      await api('DELETE', `/term/sessions/${enc(again.id)}`);
    } else check(false, `it can be resumed (${JSON.stringify(past)})`);
    await fr(page, SHOP, (f) => f.closeTerminal());

    // ---- a shell ----
    await waitFor(page, (t, o) => t.frameFor(o).testApi().tabs.every((x) => x.ended), ORDERS, { label: 'no live tab' });
    await fr(page, ORDERS, (f) => { f.open('term'); while (f.tabs.length) f.closeTab(0); f.open('term'); });
    await waitSel(page, `${pop(ORDERS)} .launcher [data-add-tiles]`); await page.locator(`${pop(ORDERS)} .launcher [data-add-tiles]`).click();
    await waitFor(page, (t, o) => t.frameFor(o).testApi().several.picker?.loaded, ORDERS, { label: 'the list' });
    const last = (await fr(page, ORDERS, (f) => f.several.picker.presses)).find((p) => p.key === 'last');
    check(last?.n === 3, `Last time has them (${JSON.stringify(last)})`);
    await page.locator(`${pop(ORDERS)} bx-tile-picker [data-press="last"]`).click(); await page.locator(`${pop(ORDERS)} bx-tile-picker [data-go]`).click(); await settle(page);
    await page.locator(`${pop(ORDERS)} .launcher .lcard[data-cell="shell"]`).click();
    const sh = await until(async () => (await rows(ORDERS)).find((r) => (r.kind || 'shell') === 'shell' && (r.tiles || []).length === 4), 'a shell on four tiles');
    await waitSel(page, `${pop(ORDERS)} .status bx-session-tiles .chip`);
    check((await page.locator(`${pop(ORDERS)} .status bx-session-tiles .chip`).innerText()).trim() === '4 tiles' && (await page.locator(`${pop(ORDERS)} .ptab .lbl`).first().innerText()) === 'orders and 3 more', 'a shell: the chip on the status bar, called by its tiles'); await shot(page, `several-shell-${THEME}`);
    await api('DELETE', `/term/sessions/${enc(sh.id)}`);

    // ---- the second person ----
    await two.page.goto(`${URL}/`); await waitFor(two.page, (t) => !!t && t.screens.length > 0, null, { timeout: 15000, label: 'their shell' });
    check(!(await twoRows()).length && !(await two.page.evaluate(() => (window.heard || []).length)), 'the second person saw nothing of any of it: no row, no event');

    // ---- a tile it may not have: the shell says which, though a socket is told nothing ----
    await usePersonalScreen(two.page); await openTile(two.page, SHOP); await two.page.locator(`.card[data-path="${SHOP}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' })); await fr(two.page, SHOP, (f) => { f.open('term'); }); await waitSel(two.page, `${pop(SHOP)} .launcher .lcard`);
    await two.page.locator(`${pop(SHOP)} .launcher [data-add-tiles]`).click(); await waitFor(two.page, (t, s) => t.frameFor(s).testApi().several.picker?.loaded, SHOP, { label: 'their list' });
    const leads = (await fr(two.page, SHOP, (f) => f.several.picker.rows)).find((r) => r.tile === 'apps/leads');
    check(leads?.can === false && leads.why === 'no terminal access' && !(await fr(two.page, SHOP, (f) => f.several.picker.rows)).some((r) => r.tile === 'apps/racks'), `their list: a tile they only read stands grey, one they can't read isn't there (${JSON.stringify(leads)})`);
    await two.page.keyboard.press('Escape'); await fr(two.page, SHOP, (f) => { f.several.set(['apps/leads']); }); await settle(two.page); await two.page.locator(`${pop(SHOP)} .launcher .lcard[data-cell="shell"]`).click();
    await until(() => two.page.locator(`${pop(SHOP)} bx-terminal`).last().evaluate((el) => { const t = el.testApi(); return [0, 1, 2, 3].map((i) => t.screenLine(i) || '').join(' ').includes('not started: apps/leads'); }).catch(() => false), 'the shell says which tile it can\'t have');
    check(true, 'a shell that was refused names the tile'); check(!(await twoRows()).length, 'and nothing was opened');
    check(!errs.length, `no page error (${errs.slice(0, 2)})`);
  } finally {
    for (const t of F) for (const r of await rows(t).catch(() => [])) await api('DELETE', `/term/sessions/${enc(r.id)}`).catch(() => {});
    if (two) await closeCtx(two.ctx, two.page);
    await closeCtx(ctx, page);
  }
}

// ---- in real sandboxes ---------------------------------------------------------------------------

async function home(browser, check, skip) {
  if (process.env.HARNESS_ISOLATE !== '1') { skip('the question which home, and what a sandbox lets a shell write, need sandboxes: run with HARNESS_ISOLATE=1'); return; }
  const { ctx, page } = await login(browser, 'admin', 'admin', { viewport: { width: 1500, height: 1100 } });
  const LEADS = 'apps/leads', PINNED = 'apps/pinned', MINE = 'apps/several-mine', G = `${URL}/api/xbin/agent/signins`;
  const json = async (u) => (await ctx.request.get(u)).json().catch(() => null);
  const rows = async () => (await json(`${URL}/api/xbin/term/sessions?cwd=${enc(MINE)}`)) || [];
  const clean = async () => {
    for (const s of await rows()) await ctx.request.delete(`${URL}/api/xbin/term/sessions/${enc(s.id)}`);
    for (const t of [LEADS, PINNED, MINE]) { const h = (await json(`${G}/home?tile=${enc(t)}`))?.home; if (h?.fresh) await ctx.request.delete(`${G}/homes/${h.fresh.id}`); }
    for (const t of (await json(G))?.trusted || []) await ctx.request.delete(`${G}/trust/${t.id}`);
  };
  const S = `bx-frame[src="${MINE}"] bx-home-choice`, asked = (label) => waitFor(page, (t, o) => !!t.frameFor(o)?.testApi().homeChoice, MINE, { timeout: 30000, label });
  const screen = () => page.locator(`bx-frame[src="${MINE}"] bx-terminal`).last().evaluate((el) => { const t = el.testApi(), out = []; for (let i = 0; i < 40; i++) out.push(t.screenLine(i) || ''); return out; });
  // a command typed into the shell, and what it says between ‹ and › (typed split: only its answer holds the mark whole)
  const ask = async (cmd, mark) => {
    await fr(page, MINE, (f) => f.focusTerminal()); await page.keyboard.type(`clear; echo "${mark.slice(0, 2)}""${mark.slice(2)}=[$( { ${cmd}; } 2>&1 | tr '\\n' ' ')]"\n`);
    for (let i = 0; i < 300; i++) { const a = answerAfter(await screen(), `${mark}=[`); if (a !== null) return a.trim(); await sleep(100); }
    throw new Error(`no answer to ${cmd}: ${(await screen()).join(' ⏎ ').trim()}`);
  };
  try {
    const made = await ctx.request.post(`${URL}/api/xbin/create`, { data: { path: MINE, owner: 'user:admin', title: 'mine' } }); if (!made.ok()) throw new Error(`create: ${made.status()} ${await made.text()}`);
    await clean(); await openShell(page); await usePersonalScreen(page); await openTile(page, MINE);
    await page.locator(`.card[data-path="${MINE}"]`).evaluate((el) => el.scrollIntoView({ block: 'start' }));
    await fr(page, MINE, (f) => { f.open('term'); }); await waitSel(page, `bx-frame[src="${MINE}"] .launcher .lcard`);
    const start = async (tiles) => { await fr(page, MINE, (f, t, a) => f.several.set(a), tiles); await settle(page); await page.locator(`bx-frame[src="${MINE}"] .launcher .lcard[data-cell="shell"]`).first().click(); };

    // ---- Cancel starts nothing; the question names who can change each of them, and is asked once ----
    await start([LEADS, PINNED]); await asked('one question for all of them');
    const q = await fr(page, MINE, (f) => f.homeChoice), names = q.facts.map((f) => f.label);
    check(q.title === 'Which home on these tiles?' && names.join() === 'leads,pinned' && q.facts[0].chips.some((c) => /^org sales/.test(c)) && /^Someone else can change the code of 2 of them/.test(q.intro), `it names the tiles others can change, never the person's own (${JSON.stringify(q.facts)})`);
    const past1 = await page.locator(`${S} .box`).evaluate(past); check(!past1.length, `the sheet: nothing past its edges (${past1})`);
    await page.screenshot({ path: `${OUT}/several-home-${THEME}.png` });
    await page.locator(`${S} button[data-choice="cancel"]`).click(); await settle(page); await sleep(300);
    check(!(await rows()).length && !(await fr(page, MINE, (f) => f.tabs)).length && (await fr(page, MINE, (f) => f.several.tiles))?.length === 3, 'Cancel starts nothing, and the ticks are still there');

    // ---- a fresh home: one answer for each; the shell writes in each of its tiles and nowhere else ----
    await page.locator(`bx-frame[src="${MINE}"] .launcher .lcard[data-cell="shell"]`).first().click(); await asked('asked again'); await page.locator(`${S} button[data-choice="fresh"]`).click();
    let row = null; for (let i = 0; i < 600 && !row; i++) { row = (await rows()).find((r) => (r.tiles || []).length === 3); if (!row) await sleep(100); }
    check(row?.home?.mode === 'fresh' && row.tiles.join() === [MINE, LEADS, PINNED].join(), `it runs on a fresh home, on all three (${JSON.stringify({ home: row?.home?.mode, tiles: row?.tiles })})`);
    for (const t of [LEADS, PINNED]) { const h = (await json(`${G}/home?tile=${enc(t)}`)).home; check(h.choice === 'fresh' && !h.ask, `${t}: the answer is remembered`); }
    await waitFor(page, (t, o) => { const f = t.frameFor(o).testApi(); return !!f.tabs[f.activeTab]?.id; }, MINE, { timeout: 60000, label: 'the shell' });
    const wrote = await ask('for t in . ../leads ../pinned ../crawler; do touch $t/several.txt 2>/dev/null && echo yes || echo no; done; echo $XBIN_TILES | tr , "\\n" | grep -c apps/', 'WROTE');
    check(wrote === 'yes yes yes no 3', `it writes in each of its tiles and not in another (${wrote})`);

    // ---- a tile more: the window asks, as for any of a shell's settings, and it is a new shell ----
    const B = `bx-frame[src="${MINE}"] .status bx-session-tiles`;
    await page.locator(`${B} .chip`).click(); await page.locator(`${B} [data-add-tiles]`).click();
    for (let i = 0; i < 100 && !(await page.locator(B).evaluate((e) => !!e.testApi().picker?.loaded)); i++) await sleep(50);
    await page.locator(B).evaluate((e) => e.testApi().picker.tick('apps/offline')); await settle(page); await page.locator(`${B} bx-tile-picker [data-go]`).click();
    await waitFor(page, (t, o) => { const f = t.frameFor(o).testApi(); return !!f.homeChoice || !!f.dialog; }, MINE, { timeout: 20000, label: 'what a restart asks' });
    if (await fr(page, MINE, (f) => !!f.homeChoice)) await page.locator(`${S} button[data-choice="fresh"]`).click();
    await waitFor(page, (t, o) => !!t.frameFor(o).testApi().dialog, MINE, { timeout: 20000, label: 'the window asks before it ends the shell' });
    check(/^Restart this terminal on 4 tiles\?$/.test((await fr(page, MINE, (f) => f.dialog)).title), 'it says what the restart is for'); await fr(page, MINE, (f) => f.answerDialog('ok'));
    let four = null; for (let i = 0; i < 600 && !four; i++) { four = (await rows()).find((r) => (r.tiles || []).length === 4); if (!four) await sleep(100); }
    check(four && four.id !== row.id && !(await rows()).some((r) => r.id === row.id), `a shell on four, the one before is over (${JSON.stringify(four?.tiles)})`);

    // ---- its home chip: every tile that keeps the person's home out, and one press that trusts them all ----
    await waitFor(page, (t, a) => { const f = t.frameFor(a.o).testApi(); return f.tabs[f.activeTab]?.id === a.id; }, { o: MINE, id: four.id }, { timeout: 60000, label: 'the shell on four' });
    await page.locator(`bx-frame[src="${MINE}"] .status button.home`).click(); await waitFor(page, (t, o) => !!t.frameFor(o).testApi().homeAbout, MINE, { timeout: 20000, label: 'the home chip\'s sheet' });
    const about = await fr(page, MINE, (f) => f.homeAbout), kept = four.tiles.filter((t) => t !== MINE), chipTip = await page.locator(`bx-frame[src="${MINE}"] .status button.home`).getAttribute('title');
    check(about.title === 'Your home on these tiles: fresh' && about.intro === 'Others can change 3 of the 4 tiles' && about.facts.map((x) => x.label).join() === 'leads,offline,pinned' && about.facts[0].chips.some((c) => /^org sales/.test(c)) && about.trust?.label === 'Trust these 3 tiles' && /visible to these tiles/.test(chipTip), `the home chip lists the tiles that keep the home out, as the question did (${JSON.stringify({ about, chipTip })})`);
    const past2 = await page.locator(`${S} .box`).evaluate(past); check(!past2.length, `its sheet: nothing past its edges (${past2})`); await page.screenshot({ path: `${OUT}/several-home-chip-${THEME}.png` });
    await page.locator(`${S} button[data-choice="trust"][aria-disabled="false"]`).click(); await waitFor(page, (t, o) => !!t.frameFor(o).testApi().dialog, MINE, { timeout: 20000, label: 'its answer' });
    const answer = await fr(page, MINE, (f) => f.dialog); await fr(page, MINE, (f) => f.answerDialog('ok'));
    const trusted = await Promise.all(kept.map(async (t) => (await json(`${G}/home?tile=${enc(t)}`)).home.trusted));
    check(trusted.every(Boolean) && answer.message === 'Trusted. New sessions on these 4 tiles have your real home; open ones keep theirs', `one press trusts each of them, and the answer speaks of these tiles (${JSON.stringify({ trusted, said: answer.message })})`);
    await ctx.request.delete(`${URL}/api/xbin/term/sessions/${enc(four.id)}`); await waitFor(page, (t, o) => t.frameFor(o).testApi().tabs.every((x) => x.ended), MINE, { label: 'the shell is over' });
    await fr(page, MINE, (f) => { f.open('term'); while (f.tabs.length) f.closeTab(0); f.open('term'); }); await waitSel(page, `bx-frame[src="${MINE}"] .launcher .lcard`); await start(kept);
    let own = null; for (let i = 0; i < 600 && !own; i++) { own = (await rows()).find((r) => (r.tiles || []).length === 4); if (own || await fr(page, MINE, (f) => !!f.homeChoice)) break; await sleep(100); }
    check(own?.home?.mode === 'own', `the next start on them asks nothing and has the person's own home (${JSON.stringify(own?.home)})`);
  } finally { await clean().catch(() => {}); await closeCtx(ctx, page); }
}

async function severalTiles(browser) {
  const { check, skip, done } = checker(`several-tiles${PART ? `-${PART}` : ''}-${THEME}`);
  if (!PART || PART === 'screen') { await screen(browser, check); await small(browser, check); }
  if (!PART || PART === 'real') await real(browser, check, skip);
  if (!PART || PART === 'home') await home(browser, check, skip);
  return done();
}

module.exports = { severalTiles };

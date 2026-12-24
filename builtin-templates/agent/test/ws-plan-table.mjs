// ws-plan-table.mjs — a decided plan's lines on the workspace agent's page
// as one aligned table of elements (D337; ws/plan-rows.js planRows,
// ws/plan-table.js) against the stubbed backend (test/ws-stub.mjs). What it
// pins:
//
//   - each line a row of elements in one grid for the whole list: its
//     number, the action's glyph, what it is about, the details as elements
//     of their own, and the status in its own column — tile.create (the path,
//     the template's glyph and name, whose), agent.start (the path, the
//     coding agent, its model and mode, whether it asks), binding.set and
//     binding.remove (the tile, its slot, an arrow, the provider, the role),
//     from the parts the backend kept of xbind's record;
//   - a line whose parts aren't there (an older record, a kind the card
//     doesn't draw, an import) shows xbind's sentence in the details column;
//     no line is dropped;
//   - every status — applied, failed, not applied, skipped, left out, sent
//     to an admin, lapsed, cancelled, waiting, needs an admin — as a glyph
//     and a short word in its tone, xbind's why on a second line under the
//     details;
//   - the status cells share one x, nothing overflows the card at 432 px,
//     a status never wraps; at 666 px each of the owner's lines is one row
//     high;
//   - no "·", no page errors — light and dark.
//
//   node test/ws-plan-table.mjs        (needs playwright + a chromium build)
//   SHOTS=<dir> node test/ws-plan-table.mjs   also saves both cards at 443 and 666 px, light and dark
import { launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, msg, call, now } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const MIN = 60e3;

// the owner's plan (2026-12-15): five tiles from Starter, a tile agent in each
const TILES = ['faktury', 'vat', 'pit', 'zus', 'kalendarz'].map((t) => `apps/${t}`);
const created = (n, path, o = {}) => ({ n, kind: 'tile.create', line: `Create the tile ${path} from the template Starter (starter) — yours`, result: 'applied',
  args: { template: 'starter', path }, templateName: 'Starter', ...o });
const started = (n, tile, o = {}) => ({ n, kind: 'agent.start', line: `Start a tile agent in ${tile} — OpenCode, in its own default mode, which acts without asking`, result: 'applied',
  args: { tile }, start: { provider: 'opencode', providerName: 'OpenCode', mode: '', asks: false }, ...o });
const OWNERS = [...TILES.map((t, i) => created(i + 1, t)), ...TILES.map((t, i) => started(i + 6, t))];

// every kind and status the card draws, and the lines it draws as xbind's sentence
const LONG = 'apps/a-really-long-directory-name/with-several-levels/of-nesting-for-the-narrow-dock';
const EVERY = [
  created(1, 'sales/crm', { args: { template: 'starter', path: 'sales/crm', owner: 'org:sales' }, line: 'Create the tile sales/crm from the template Starter (starter) — owned by the org sales' }),
  started(2, 'sales/crm', { start: { provider: 'codex', providerName: 'Codex', mode: 'read-only', asks: true, model: 'gpt-5.5' },
    line: 'Start a tile agent in sales/crm — Codex, in its mode "read-only", which asks before it edits or runs anything' }),
  { n: 3, kind: 'binding.set', line: 'Bind apps/bot\'s crm to sales/crm', result: 'waiting', waits: 'apps/bot to declare its crm slot', role: 'reader', untilMs: now + 600 * MIN,
    args: { component: 'apps/bot', slot: 'crm', provider: 'sales/crm' } },
  { n: 4, kind: 'binding.set', line: 'Bind apps/assistant\'s dice to apps/dice', result: 'waiting', waits: 'apps/dice to provide mcp', role: 'reader',
    held: 'apps/dice declares something other than what was approved: it is not bound until it declares exactly that.', args: { component: 'apps/assistant', slot: 'dice', provider: 'apps/dice' } },
  { n: 5, kind: 'binding.set', line: 'Bind apps/bot\'s llm to xbin:llm', result: 'applied', picked: true, args: { component: 'apps/bot', slot: 'llm', provider: 'xbin:llm' } },
  { n: 6, kind: 'binding.remove', line: 'Unbind apps/bot\'s old from apps/legacy', result: 'applied', args: { component: 'apps/bot', slot: 'old', provider: 'apps/legacy' } },
  { n: 7, kind: 'grant.add', line: 'Let apps/bot use finance/ledger as reader', needsAdmin: true, args: { from: 'apps/bot', target: 'finance/ledger', role: 'reader' } },
  created(8, 'apps/books2', { result: 'failed', error: 'a tile is at apps/books2 already' }),
  started(9, 'apps/books2', { result: 'skipped' }),
  { n: 10, kind: 'limits.set', line: 'Raise apps/bot\'s memory limit to 2 GiB', result: 'rejected', args: { tile: 'apps/bot', kind: 'memory', value: 2147483648 } },
  { n: 11, kind: 'binding.set', line: 'Bind apps/bot\'s crm2 to sales/crm', result: 'lapsed', error: 'apps/bot didn\'t declare its crm2 slot within 24 hours', role: 'reader',
    args: { component: 'apps/bot', slot: 'crm2', provider: 'sales/crm' } },
  { n: 12, kind: 'binding.set', line: 'Bind apps/bot\'s web to apps/site, at the public hostname shop.example.com', result: 'stale', error: 'it changed after you saw it',
    args: { component: 'apps/bot', slot: 'web', provider: 'apps/site', host: 'shop.example.com' } },
  { n: 13, kind: 'binding.set', line: 'Bind apps/bot\'s crm3 to sales/crm', result: 'cancelled', error: 'cancelled by you', args: { component: 'apps/bot', slot: 'crm3', provider: 'sales/crm' } },
  { n: 14, kind: 'tile.create', line: 'Create the tile apps/old from the template Starter (starter) — yours', result: 'applied' }, // an older record: no parts
  { n: 15, kind: 'mystery.kind', line: 'Do something this page has no row for', result: 'asked' },
  { n: 16, kind: 'tile.import', line: 'Create the tile apps/calendar from github.com/acme/tiles/calendar, pinned to v1.2.0 — yours', result: 'applied', args: { source: 'github.com/acme/tiles/calendar@v1.2.0' } },
  created(17, LONG),
  { n: 18, kind: 'agent.start', line: 'Start a tile agent in apps/blocked', blocked: true, args: { tile: 'apps/blocked' } }, // blocked: no start of xbind's
];
const PLAN = (id, title, state, result, lines, o = {}) => ({ id, kind: 'changeset', ref: `cs-${id}`, callId: `pp${id}`, plan: true, title, state, result, createdMs: now - 40 * MIN, decidedMs: now - 30 * MIN, lines, ...o });
const CARDS = {
  plan: [], briefs: [], refusals: [],
  requests: [
    PLAN(1, 'a plan of 10 change(s): Polish sole-proprietorship accounting as separate tiles', 'applied', '10 of 10 changes applied', OWNERS),
    PLAN(2, 'a plan of 18 change(s): Every kind of line', 'partial', '7 of 14 changes applied', EVERY),
  ],
  agents: TILES.map((tile, i) => ({ id: 20 + i, session: `ts-${i}`, tile, harness: 'OpenCode', asks: false, request: 1, callId: 'pp1', status: 'running', waits: false,
    last: 'I will set up the tile’s manifest and persist resources, then build the backend and UI.', startedMs: now - 29 * MIN })),
};
const CONVERSATION = {
  messages: [
    msg(1, 'user', 'Set up my accounting as separate tiles.'),
    msg(2, 'assistant', '', { toolCalls: [call('pp1', 'plan_propose', { title: 'Polish sole-proprietorship accounting as separate tiles' })] }),
    msg(3, 'tool', 'Proposed as one plan; nothing is applied.', { toolCallId: 'pp1', name: 'plan_propose' }),
    msg(4, 'assistant', 'The plan is waiting in xbin for your review.'),
    msg(5, 'user', 'And show me every kind of line.'),
    msg(6, 'assistant', '', { toolCalls: [call('pp2', 'plan_propose', { title: 'Every kind of line' })] }),
    msg(7, 'tool', 'Proposed as one plan; nothing is applied.', { toolCallId: 'pp2', name: 'plan_propose' }),
    msg(8, 'assistant', 'That one waits too.'),
  ],
  steps: [],
};
const seed = () => ({ sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY,
  views: { 1: { ...fresh(CONVERSATION), run: { status: 'idle' } } }, cards: { 1: fresh(CARDS) } });

// a card's table as the page drew it: each row's cells, elements and boxes
const table = (page, id) => page.$eval(`.wsc-req[data-req="${id}"]`, (card) => {
  const box = (e) => { const r = e.getBoundingClientRect(); return { x: Math.round(r.left), r: Math.round(r.right), y: Math.round(r.top), h: Math.round(r.height) }; };
  const tab = card.querySelector('[data-lines]');
  const lh = tab ? parseFloat(getComputedStyle(tab).lineHeight) || 16 : 16;
  const rows = [...card.querySelectorAll('[data-lines] li[data-n]')].map((li) => {
    const st = li.querySelector('.wsc-pst');
    return {
      n: li.dataset.n, result: li.dataset.result, kind: li.dataset.kind, shape: li.dataset.shape,
      num: li.querySelector('.wsc-pn')?.textContent.trim() || '',
      act: li.querySelector('.wsc-pact bx-icon')?.getAttribute('name') || '', actLabel: li.querySelector('.wsc-pact')?.getAttribute('data-tip') || '',
      tile: li.querySelector('.wsc-ptile')?.textContent.trim() || '', tileTitle: li.querySelector('.wsc-ptile')?.getAttribute('data-tip') || '',
      tpl: li.querySelector('.wsc-ptpl')?.textContent.trim() || '', tplIcon: li.querySelector('.wsc-ptpl bx-icon')?.getAttribute('name') || '',
      chips: [...li.querySelectorAll('.wsc-pwhat .wsc-chip')].map((c) => `${c.dataset.part}:${c.textContent.trim()}`),
      slot: li.querySelector('.wsc-pslot')?.textContent.trim() || '', arrow: !!li.querySelector('.wsc-parrow'),
      provs: [...li.querySelectorAll('.wsc-pprov')].map((p) => p.textContent.trim()),
      text: li.querySelector('.wsc-ptext')?.textContent.trim() || '',
      subs: [...li.querySelectorAll('.wsc-psub')].map((s) => s.textContent.trim()),
      st: st ? { word: st.textContent.trim(), glyph: st.querySelector('bx-icon')?.getAttribute('name') || '', tone: [...st.classList].find((c) => /^wsc-(ok|warn|bad)$/.test(c)) || '', color: getComputedStyle(st).color, ...box(st) }
        : { word: '', glyph: '', tone: '', color: '', x: -1, r: -1, y: -1, h: 999 },
      row: box(li), parts: [...li.querySelectorAll('*')].map(box),
      whatX: Math.round(li.querySelector('.wsc-pwhat > *')?.getBoundingClientRect().left ?? -1),
      // the right edge of what the row is about: never over its status
      textR: Math.max(0, ...[...li.querySelectorAll('.wsc-ptile, .wsc-pmain *, .wsc-ptext, .wsc-psub')].map((e) => e.getBoundingClientRect()).filter((r) => r.width > 0).map((r) => Math.round(r.right))),
    };
  });
  return { rows, card: box(card), lh, overflow: tab ? tab.scrollWidth - tab.clientWidth : -1, main: document.querySelector('.wsp-main').scrollWidth - document.querySelector('.wsp-main').clientWidth,
    text: tab ? tab.textContent : '' };
}).catch((e) => ({ err: String(e) }));
const color = (page, v) => page.evaluate((name) => { const d = document.createElement('div'); d.style.color = `var(${name})`; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; }, v);
const shot = async (page, name, id) => {
  if (!process.env.SHOTS) return;
  const el = (await page.$(`.bxc-host:has(> .wsc-req[data-req="${id}"]), .bxc-host:has(.wsc-req[data-req="${id}"])`)) || (await page.$(`.wsc-req[data-req="${id}"]`));
  if (!el) return;
  await el.scrollIntoViewIfNeeded();
  await el.screenshot({ path: `${process.env.SHOTS}/${name}.png` });
};

for (const scheme of ['light', 'dark']) {
  for (const width of [443, 666]) {
    const { ctx, page, errors } = await openWs(browser, seed(), { scheme, width, height: 1400 });
    await page.waitForSelector('.wsc-req[data-req="2"]', { timeout: 5000 }).catch(() => {});
    await shot(page, `plan-owner-${width}-${scheme}`, 1);
    await shot(page, `plan-every-${width}-${scheme}`, 2);
    const at = `${scheme} ${width}px`;
    const A = await table(page, 1), B = await table(page, 2);
    ok(`${at}: both cards drew a table, a row a line — none dropped`, A.rows && B.rows && A.rows.length === 10 && B.rows.length === EVERY.length, JSON.stringify(A.err || B.err || [A.rows?.length, B.rows?.length]));
    if (!A.rows || !B.rows) { await ctx.close(); continue; }
    const r1 = A.rows[0], r6 = A.rows[5];
    ok(`${at}: tile.create — its number, the plus, the path, the template's glyph and name, whose, Applied`, r1.num === '1' && r1.shape === 'parts' && r1.act === 'plus' && r1.tile === 'apps/faktury' &&
      r1.tpl === 'Starter' && r1.tplIcon === 'copy' && JSON.stringify(r1.chips) === '["owner:yours"]' && r1.st.word === 'Applied' && r1.st.glyph === 'check' && r1.st.tone === 'wsc-ok', JSON.stringify(r1));
    ok(`${at}: agent.start — the tile agent's glyph, the path, the coding agent, acts without asking, Applied`, r6.num === '6' && r6.act === 'grid' && r6.tile === 'apps/faktury' &&
      JSON.stringify(r6.chips) === '["harness:OpenCode","asks:acts without asking"]' && r6.st.word === 'Applied' && !r6.text, JSON.stringify(r6));
    const by = Object.fromEntries(B.rows.map((r) => [r.n, r]));
    ok(`${at}: tile.create in an org — the org's id as whose`, JSON.stringify(by[1].chips) === '["owner:org sales"]' && by[1].tpl === 'Starter', JSON.stringify(by[1]));
    ok(`${at}: agent.start with a model and a named mode that asks`, JSON.stringify(by[2].chips) === '["harness:Codex","model:model gpt-5.5","mode:mode read-only","asks:asks before acting"]', JSON.stringify(by[2].chips));
    ok(`${at}: binding.set that waits — link, tile, slot, arrow, provider, role; Waiting, and what it waits for under it`, by[3].act === 'link' && by[3].tile === 'apps/bot' && by[3].slot === 'crm' && by[3].arrow &&
      JSON.stringify(by[3].provs) === '["sales/crm"]' && JSON.stringify(by[3].chips) === '["role:reader"]' && by[3].st.word === 'Waiting' && by[3].st.tone === 'wsc-warn' &&
      by[3].subs.includes('waits for apps/bot to declare its crm slot'), JSON.stringify(by[3]));
    ok(`${at}: …one held: xbind's words for it under the row`, by[4].st.word === 'Waiting' && by[4].subs.some((s) => s.startsWith('apps/dice declares something other')), JSON.stringify(by[4].subs));
    ok(`${at}: a binding the person changed: said under it`, by[5].st.word === 'Applied' && JSON.stringify(by[5].provs) === '["xbin:llm"]' && by[5].subs.includes('changed by your person'), JSON.stringify(by[5]));
    ok(`${at}: binding.remove — its own word`, by[6].act === 'link' && by[6].chips.includes('unbind:unbind') && JSON.stringify(by[6].provs) === '["apps/legacy"]', JSON.stringify(by[6]));
    ok(`${at}: a grant (no row of parts): xbind's sentence in the details column, Needs an admin`, by[7].shape === 'sentence' && by[7].text === EVERY[6].line && by[7].act === 'key' && by[7].st.word === 'Needs an admin' && by[7].st.tone === 'wsc-warn', JSON.stringify(by[7]));
    ok(`${at}: Failed, xbind's reason under the row`, by[8].st.word === 'Failed' && by[8].st.tone === 'wsc-bad' && by[8].subs.includes('a tile is at apps/books2 already'), JSON.stringify(by[8]));
    ok(`${at}: Skipped, Left out, Lapsed, Not applied, Cancelled, Sent to an admin`, by[9].st.word === 'Skipped' && by[10].st.word === 'Left out' && by[11].st.word === 'Lapsed' && by[11].subs.includes('never applied') &&
      by[12].st.word === 'Not applied' && by[12].subs.includes('it changed after you saw it') && by[13].st.word === 'Cancelled' && by[15].st.word === 'Sent to an admin',
    JSON.stringify([9, 10, 11, 12, 13, 15].map((n) => [by[n].st.word, by[n].subs])));
    ok(`${at}: a binding with a route, an older record, an unknown kind, an import: xbind's sentence, never guessed parts`,
      [12, 14, 15, 16].every((n) => by[n].shape === 'sentence' && by[n].text === EVERY[n - 1].line && !by[n].tile && !by[n].chips.length), JSON.stringify([12, 14, 15, 16].map((n) => by[n])));
    ok(`${at}: a blocked start: its tile, no coding agent guessed, Can't be applied`, by[18].shape === 'parts' && by[18].tile === 'apps/blocked' && !by[18].chips.length && by[18].st.word === 'Can’t be applied', JSON.stringify(by[18]));
    ok(`${at}: a long path keeps its full text in a tip`, by[17].tile === LONG && by[17].tileTitle === LONG, JSON.stringify(by[17]));
    // one grid for the whole list: every status at one x, inside the card; nothing overflows; a status is one line
    for (const [name, T] of [['the owner\'s plan', A], ['every kind', B]]) {
      const xs = new Set(T.rows.map((r) => r.st.x));
      ok(`${at}: ${name} — the status cells share one x`, xs.size === 1, JSON.stringify([...xs]));
      const out = T.rows.flatMap((r) => r.parts.filter((p) => p.h > 0 && (p.x < T.card.x - 1 || p.r > T.card.r + 1)).map(() => r.n));
      ok(`${at}: ${name} — nothing overflows the card, no horizontal scroll`, !out.length && T.overflow <= 0 && T.main <= 0, JSON.stringify({ out, o: T.overflow, m: T.main }));
      ok(`${at}: ${name} — the tile, its details and the lines under them stay left of the status`, T.rows.every((r) => r.textR <= r.st.x), JSON.stringify(T.rows.filter((r) => r.textR > r.st.x).map((r) => [r.n, r.textR, r.st.x])));
      ok(`${at}: ${name} — a status never wraps`, T.rows.every((r) => r.st.h < T.lh * 1.6), JSON.stringify(T.rows.map((r) => [r.n, r.st.h, T.lh])));
      ok(`${at}: ${name} — no "·"`, !T.text.includes('·'), T.text);
    }
    if (width === 666) {
      ok(`${at}: the owner's lines are one row high each`, A.rows.every((r) => r.row.h < A.lh * 1.9), JSON.stringify(A.rows.map((r) => [r.n, r.row.h, A.lh])));
      ok(`${at}: wide, the tile is a column of its own — every template's name and coding agent starts at one x`, new Set(A.rows.map((r) => r.whatX)).size === 1 && A.rows[0].whatX > 0,
        JSON.stringify(A.rows.map((r) => r.whatX)));
    }
    const okc = await color(page, '--bx-ok');
    ok(`${at}: Applied in the ok tone`, r1.st.color === okc, `${r1.st.color} vs ${okc}`);
    ok(`${at}: no page errors`, errors.length === 0, errors.join(' | '));
    await ctx.close();
  }
}

// a phone-narrow dock (432 px, its narrowest): still a table, every status at one x
{
  const { ctx, page, errors } = await openWs(browser, seed(), { scheme: 'dark', width: 432, height: 1400 });
  await page.waitForSelector('.wsc-req[data-req="2"]', { timeout: 5000 }).catch(() => {});
  const B = await table(page, 2);
  ok('432 px: every status at one x, nothing overflows', B.rows && new Set(B.rows.map((r) => r.st.x)).size === 1 && B.overflow <= 0 && B.main <= 0, JSON.stringify(B.err || { o: B.overflow, m: B.main }));
  ok('432 px: the status column sits right of the details, never under them', B.rows && B.rows.every((r) => r.st.y - r.row.y < B.lh), JSON.stringify(B.rows?.map((r) => [r.n, r.st.y - r.row.y])));
  ok('no page errors (432 px)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done('ws-plan-table');

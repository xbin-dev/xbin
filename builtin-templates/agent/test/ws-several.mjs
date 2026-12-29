// ws-several.mjs — a tile agent on several tiles on the workspace agent's
// page (D441; ws/panels.js agentsView, ws/cards.js) against the stubbed
// backend (test/ws-stub.mjs): it is called by what it is to do, which is
// long, beside how many tiles it is on and its coding agent. What it pins, at
// 1440 and 390, light and dark:
//
//   - in the list of tile agents and on its card the title has most of the
//     row, two lines of it at least in the list: the chips are below or after
//     it, never on it, and don't squeeze it to a word;
//   - its icon stays beside the title's first line;
//   - one on one tile keeps its one row in the list: icon, tile, coding agent;
//   - no page errors.
//
//   node test/ws-several.mjs        (needs playwright + a chromium build)
//   SHOTS=<dir> node test/ws-several.mjs   also saves the list and the card
import { launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, msg, call, now } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const GOAL = 'One spelling of a customer name everywhere, also in the reports of last year, and in the letters that go out with them';
const agent = (o) => ({ harness: 'xbin', asks: false, status: 'running', waits: false, turn: 1, startedMs: now - 40e3, ...o });
const AGENTS = [
  agent({ id: 1, session: 't1', tile: 'sales/orders', request: 1, callId: 's1' }),
  agent({ id: 2, session: 't2', tile: 'sales/orders', tiles: ['sales/orders', 'sales/invoices', 'people/calendar'], briefLine: GOAL, request: 2, callId: 's2' }),
];
const seed = { sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 2, requests: 0 })), full: FULL, empty: EMPTY,
  views: { 1: { run: { status: 'idle' }, steps: [], messages: [
    msg(1, 'user', 'One spelling of a customer name everywhere.'),
    msg(2, 'assistant', '', { toolCalls: [call('s1', 'tile_agent_start', { brief: 1 }), call('s2', 'tile_agent_start', { brief: 2 })] }),
    msg(3, 'tool', 'Started.', { toolCallId: 's1', name: 'tile_agent_start' }), msg(4, 'tool', 'Started.', { toolCallId: 's2', name: 'tile_agent_start' }),
    msg(5, 'assistant', 'Two tile agents work on it.')] } },
  cards: { 1: { plan: [], briefs: [], refusals: [], requests: [], agents: AGENTS } } };

// where a row's parts are: the title's box and lines, the icon's, the chips'
const parts = (root) => root.evaluate((e) => {
  const b = e.querySelector('.wsc-ttl b') || e.querySelector('.wsc-name b'), r = b.getBoundingClientRect(), ic = b.previousElementSibling, i = (ic.getBoundingClientRect().width ? ic : ic.firstElementChild).getBoundingClientRect(), box = e.getBoundingClientRect();
  const over = (x) => x.left < r.right - 1 && x.right > r.left + 1 && x.top < r.bottom - 1 && x.bottom > r.top + 1;
  const chips = [...e.querySelectorAll('.wsc-chip')].map((c) => c.getBoundingClientRect());
  return { text: b.textContent, share: r.width / box.width, lines: Math.round(r.height / parseFloat(getComputedStyle(b).lineHeight)), icon: Math.round(i.top - r.top), left: Math.round(r.left - i.right),
    chips: chips.length, onIt: chips.filter(over).length, out: chips.filter((c) => c.right > box.right + 1).length, height: Math.round(box.height) };
});
for (const scheme of ['dark', 'light']) for (const width of [1440, 390]) {
  const { ctx, page, errors } = await openWs(browser, fresh(seed), { width, height: 900, scheme });
  const at = `${width} ${scheme}`, shot = (n) => (process.env.SHOTS ? page.screenshot({ path: `${process.env.SHOTS}/ws-several-${n}-${width}-${scheme}.png` }) : null);
  await page.waitForSelector('.wsc-agent[data-agent="2"]');
  await page.locator('.wsc-agent[data-agent="2"]').scrollIntoViewIfNeeded();
  await shot('card');
  const card = await parts(page.locator('.wsc-agent[data-agent="2"]'));
  ok(`${at}: its card: all of the title, most of the row, no chip on it, the icon at its first line`, card.text === GOAL && card.share > 0.5 && card.chips === 2 && !card.onIt && !card.out && card.icon >= 0 && card.icon < 12 && card.left < 16, JSON.stringify(card));
  await page.click('.wsp-agents-b');
  await page.waitForSelector('.wsp-arow[data-agent="2"]');
  await shot('list');
  const row = await parts(page.locator('.wsp-arow[data-agent="2"]')), one = await parts(page.locator('.wsp-arow[data-agent="1"]'));
  ok(`${at}: in the list: the title across the row, on two lines, the chips below`, row.text === GOAL && row.share > 0.75 && row.lines === 2 && row.chips === 2 && !row.onIt && !row.out && row.icon >= 0 && row.icon < 12, JSON.stringify(row));
  ok(`${at}: one on one tile: its row as it was`, one.text === 'Orders' && one.lines === 1 && one.chips === 1 && one.height < row.height, JSON.stringify(one));
  ok(`${at}: no page errors`, !errors.length, errors.join(' | '));
  await ctx.close();
}
await browser.close();
done('ws-several');

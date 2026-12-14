// ws-failures.mjs — a tile agent's failures on the workspace agent's page
// (D334; ws/words.js failureLines, failureMark, updateMarks; ws/cards.js;
// ws/page.js updatesView) against the stubbed backend (test/ws-stub.mjs).
// What it pins:
//
//   - the tile agent's card keeps its state and lists, under it, a failure
//     that stands or was resolved within a day: when, the error as it was,
//     and the mark as an element of its own — "Resolved", the time and how
//     in the ok tone, "Not resolved" in the bad tone;
//   - a card whose state is "failed" draws no second line for that failure;
//     a row from before the records draws none;
//   - the update that told the conversation of the failure carries the same
//     mark on its folded line and on the line about that tile agent; an
//     update without a record reads as before;
//   - no "·" in any of it, and no page errors — light and dark.
//
//   node test/ws-failures.mjs        (needs playwright + a chromium build)
//   SHOTS=<dir> node test/ws-failures.mjs   also saves the card and the update, light and dark
import { launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, msg, call, now } from './ws-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const MIN = 60e3;
const ERR = 'rpc -32603: Internal error: this demo’s request budget (300) is used up';
const UP = '[workspace updates — xbin and tile agents reporting, not your person]\n';
const failedLine = (n, tile) => `tile agent #${n} in ${tile} (OpenCode) failed: «${ERR}». Its session is still open.`;

const CONVERSATION = {
  messages: [
    msg(1, 'user', 'Add a CSV export to Orders, Invoices and the calendar.'),
    msg(2, 'assistant', '', { toolCalls: [call('s1', 'tile_agent_start', { brief: 1 }), call('s2', 'tile_agent_start', { brief: 2 }), call('s3', 'tile_agent_start', { brief: 3 })] }),
    msg(3, 'tool', 'Pending — request 1.', { toolCallId: 's1', name: 'tile_agent_start' }),
    msg(4, 'tool', 'Pending — request 2.', { toolCallId: 's2', name: 'tile_agent_start' }),
    msg(5, 'tool', 'Pending — request 3.', { toolCallId: 's3', name: 'tile_agent_start' }),
    msg(6, 'assistant', 'Three tile agents are asked for.'),
    msg(7, 'user', UP + failedLine(9, 'sales/orders') + '\n' + failedLine(10, 'sales/invoices')),
    msg(8, 'assistant', '', { toolCalls: [call('n1', 'tile_agent_nudge', { agent: '#9', preset: 'resume' })] }),
    msg(9, 'tool', 'Sent tile agent #9 in sales/orders on with xbin’s resume words.', { toolCallId: 'n1', name: 'tile_agent_nudge' }),
    msg(10, 'assistant', 'Orders’ agent hit a request budget; I sent it on. Invoices’ agent needs you to raise the budget.'),
    msg(11, 'user', UP + 'tile agent #12 in people/calendar (Claude Code) ended its turn.'),
    msg(12, 'assistant', 'The calendar is done.'),
  ],
  steps: [],
};
const F = (id, o = {}) => ({ id, agent: 0, turn: 1, atMs: now - 20 * MIN, error: ERR, ...o });
const CARDS = {
  plan: [], briefs: [], refusals: [],
  requests: [1, 2, 3].map((n) => ({ id: n, kind: 'session', ref: `rq-${n}`, callId: `s${n}`, tile: ['sales/orders', 'sales/invoices', 'people/calendar'][n - 1], title: 'start a tile agent', state: 'used', by: 'person', grant: 'once', createdMs: now - 30 * MIN, decidedMs: now - 29 * MIN })),
  agents: [
    // failed, sent on with xbin's words, its next turn ended well: idle, the failure resolved by the preset
    { id: 9, session: 'ts-9', tile: 'sales/orders', harness: 'opencode', asks: false, request: 1, callId: 's1', status: 'idle', waits: false, last: 'Done: the export works.', turn: 2, startedMs: now - 28 * MIN,
      failures: [F(91, { agent: 9, msgId: 7, resolvedMs: now - 5 * MIN, resolvedBy: 'preset', preset: 'resume' })] },
    // failed and still failed: the card says it — no second line for the same failure
    { id: 10, session: 'ts-10', tile: 'sales/invoices', harness: 'opencode', asks: false, request: 2, callId: 's2', status: 'failed', waits: false, last: ERR, turn: 1, startedMs: now - 28 * MIN,
      failures: [F(101, { agent: 10, msgId: 7 })] },
    // a row from before the records: no failures at all
    { id: 12, session: 'ts-12', tile: 'people/calendar', harness: 'claude', asks: false, request: 3, callId: 's3', status: 'idle', waits: false, last: 'Done.', turn: 1, startedMs: now - 28 * MIN },
  ],
};
// the same, an hour on: Invoices' session ended without another good turn — its failure stands, said on the card
const ENDED = fresh(CARDS);
ENDED.agents[1] = { ...ENDED.agents[1], status: 'ended', last: ERR };

const seed = (cards) => ({ sessions: fresh(SESSIONS).slice(0, 1).map((s) => ({ ...s, status: 'idle', agents: 0, requests: 0 })), full: FULL, empty: EMPTY,
  views: { 1: { ...fresh(CONVERSATION), run: { status: 'idle' } } }, cards: { 1: fresh(cards) } });
const card = (page, id) => page.$eval(`.wsc-agent[data-agent="${id}"]`, (e) => ({
  st: e.querySelector('.wsc-st')?.textContent.trim() || '',
  fails: [...e.querySelectorAll('.wsc-fails li')].map((l) => ({
    when: l.querySelector('.wsc-when')?.textContent.trim(), error: l.querySelector('.wsc-ferr')?.textContent.trim(),
    mark: l.querySelector('.wsc-mark')?.dataset.mark, word: l.querySelector('.wsc-mark b')?.textContent.trim(),
    parts: [...l.querySelectorAll('.wsc-mark > span')].map((s) => s.textContent.trim()),
    color: getComputedStyle(l.querySelector('.wsc-mark b')).color, text: l.textContent })),
})).catch(() => null);
const color = (page, v) => page.evaluate((name) => { const d = document.createElement('div'); d.style.color = `var(${name})`; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; }, v);

for (const scheme of ['light', 'dark']) {
  const { ctx, page, errors } = await openWs(browser, seed(CARDS), { scheme, width: 520 });
  const ok9 = await card(page, 9);
  const okColor = await color(page, '--bx-ok'), badColor = await color(page, '--bx-danger');
  ok(`${scheme}: a resolved failure under its card's state, each part an element of its own`, ok9 && ok9.st.includes('finished') && ok9.fails.length === 1 &&
    ok9.fails[0].error === ERR && /^\d\d:\d\d$/.test(ok9.fails[0].when) && ok9.fails[0].mark === 'resolved' && ok9.fails[0].word === 'Resolved' &&
    /^\d\d:\d\d$/.test(ok9.fails[0].parts[0] || '') && ok9.fails[0].parts[1] === 'sent on by your agent with xbin’s words', JSON.stringify(ok9));
  ok(`${scheme}: …"Resolved" in the ok tone`, ok9 && ok9.fails[0].color === okColor, `${ok9 && ok9.fails[0].color} vs ${okColor}`);
  const f10 = await card(page, 10);
  ok(`${scheme}: a card whose state is failed draws no second line for it`, f10 && f10.st.includes('failed') && f10.fails.length === 0, JSON.stringify(f10));
  const c12 = await card(page, 12);
  ok(`${scheme}: a row from before the records draws none`, c12 && c12.fails.length === 0 && !(await page.$('.wsc-agent[data-agent="12"] .wsc-fails')), JSON.stringify(c12));
  // the update that told of both failures: its folded line wears the mark of the one that stands first
  const upd = await page.$eval('.wsp-upd', (d) => ({ marks: d.dataset.failureMarks, mark: d.querySelector('summary .wsc-mark')?.dataset.mark, word: d.querySelector('summary .wsc-mark b')?.textContent.trim(), open: d.open })).catch(() => null);
  ok(`${scheme}: the update that told of the failures carries a mark on its folded line (one that stands first)`, upd && upd.marks === '2' && upd.mark === 'open' && upd.word === 'Not resolved' && !upd.open, JSON.stringify(upd));
  ok(`${scheme}: …an update without a record reads as before`, (await page.$$('.wsp-upd')).length === 1 && (await page.$$('details.bxc-nfold')).length >= 2);
  await page.click('.wsp-upd summary');
  await page.waitForTimeout(150);
  const lines = await page.$$eval('.wsp-upd .wsp-uline', (ls) => ls.map((l) => ({ t: l.textContent, mark: l.querySelector('.wsc-mark')?.dataset.mark || '', how: [...l.querySelectorAll('.wsc-mark > span')].map((s) => s.textContent).join('|') })));
  ok(`${scheme}: …opened, the line about each tile agent wears its own mark`, lines.length === 2 && lines[0].t.startsWith('tile agent #9') && lines[0].mark === 'resolved' && lines[0].how.endsWith('sent on by your agent with xbin’s words') &&
    lines[1].t.startsWith('tile agent #10') && lines[1].mark === 'open', JSON.stringify(lines));
  const bad = await page.$eval('.wsp-upd summary .wsc-mark b', (b) => getComputedStyle(b).color).catch(() => '');
  ok(`${scheme}: …"Not resolved" in the bad tone`, bad === badColor, `${bad} vs ${badColor}`);
  const all = await page.$eval('.wsp-main', (m) => [...m.querySelectorAll('.wsc-fails, .wsp-upd')].map((e) => e.textContent).join(' '));
  ok(`${scheme}: no "·" in the failures' lines and marks`, !all.includes('·'), all);
  if (process.env.SHOTS) {
    await page.$eval('.wsc-agent[data-agent="9"]', (e) => e.scrollIntoView({ block: 'center' }));
    await page.screenshot({ path: `${process.env.SHOTS}/web-${scheme}-card-and-update.png` });
  }
  ok(`${scheme}: no page errors`, errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// an hour on: the session that failed ended without another good turn — its failure stands, said on the card
{
  const { ctx, page, errors } = await openWs(browser, seed(ENDED), { scheme: 'dark', width: 520 });
  const c10 = await card(page, 10);
  ok('a failure whose session ended without a good turn: "Not resolved" under the card\'s state', c10 && c10.fails.length === 1 && c10.fails[0].mark === 'open' && c10.fails[0].word === 'Not resolved' &&
    c10.fails[0].parts.length === 0, JSON.stringify(c10));
  if (process.env.SHOTS) {
    await page.$eval('.wsc-agent[data-agent="10"]', (e) => e.scrollIntoView({ block: 'center' }));
    await page.screenshot({ path: `${process.env.SHOTS}/web-dark-not-resolved.png` });
  }
  ok('no page errors (ended)', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done();

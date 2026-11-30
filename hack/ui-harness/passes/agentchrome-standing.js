// hack/ui-harness/passes/agentchrome-standing.js — the agentChrome pass's
// checks of xbin's standing lines under a brief (D270), on its faked
// delegation (agentchrome.js fakeDelegation). Where xbind marks them at a
// brief's end (briefStanding {at, len}) the chrome draws the text above
// them as the brief and the lines as ONE element under it, closed: a row
// measures only that text — a short brief offers Start with the lines
// closed, its Start says all of the brief was on screen (the whole length,
// as xbind requires); opening the element shows exactly the lines; a long
// text above them still needs Show all; a text that merely looks like them
// (no mark) stays in the box, measured as written. The sheet: its box the
// text above them, the element closed, Allow the whole length. A plan's
// start line: the same. Screenshots: out/agent-chrome-standing-*.png.
'use strict';
const { shotEl, shot } = require('../lib');
const { afterDecision } = require('./agentchrome-settle');

const DOCK = 'bx-agent-dock', TRAY = `${DOCK} bx-agent-needs`, DLG = 'bx-agent-changes';
const row = (id) => `${TRAY} li[data-id="${id}"]`;
const bytes = (s) => Buffer.byteLength(s);
// the fake's copy of xbin.BriefStanding (sdk/delegate.go): the chrome holds none — it draws what xbind marked
const BLOCK = "xbin's standing lines, the same in every brief:\n" +
  "- Keep test and fixture data out of this tile's live data: work on a copy, or on a deployment of the tile (/docs/tile-deployments.md).\n" +
  "- Don't restart the live backend unless the task needs it; when you did, say so in your report.\n" +
  '- End your last message with one line that sums up what you did and what is left.';
const mark = (above) => ({ at: bytes(above), len: bytes(`\n\n${BLOCK}`) }); // (what xbind says: internal/server briefStandingOf)
const HARNESSES = [{ id: 'claude', name: 'Claude Code', defaultMode: 'auto', modelsKnown: false, net: 'none', signIn: 'connector',
  modes: [{ id: 'default', name: 'Default', asks: true }, { id: 'auto', name: 'Auto', asks: false }], models: [{ id: '' }, { id: 'sonnet', from: 'connector' }] }];
// nine lines of the agent's — fourteen with the lines under them: past a row's twelve as one text
const ABOVE = ["This is a piece of work in this tile, handed to you by admin's workspace agent on their behalf.", '', 'Goal: export the crawl as CSV — ✓ every column.',
  'Done when: the export test passes.', 'Leave alone: the schema.', 'Check by: run the export test.', '', 'Work inside this tile only.',
  'If you need a decision or a permission, ask.'].join('\n');
const WITH = `${ABOVE}\n\n${BLOCK}`;
const LONG = Array.from({ length: 14 }, (_, k) => `Step ${k + 1}: walk the crawl's export once more.`).join('\n');

const start = (iso, id, prompt, s) => ({ id, user: 'admin', agent: 'system/agent', kind: 'session', method: 'POST', state: 'pending', target: '/api/xbin/term/sessions', tile: 'apps/crawler',
  created: iso(-80000), expires: iso(86000000), summary: 'the agent\'s own words', body: JSON.stringify({ cwd: 'apps/crawler', kind: 'agent', prompt }), bodyShown: true, bodySize: bytes(prompt) + 40,
  preview: { class: 'session', tile: 'apps/crawler', session: { tile: 'apps/crawler', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, model: 'sonnet', net: 'none', api: true,
    signIn: 'connector', prompt, choices: { harnesses: HARNESSES }, from: { harness: 'default', model: 'default', mode: 'default' }, ...s } } });

async function standingChecks({ page, S, check, refresh, sentTo, armed, text, width, tag, iso, SHEET }) {
  const L = `[${width}]`;
  const open = async () => { if (!(await page.$(TRAY))) await page.click(`${DOCK} [data-needs]`); await page.waitForSelector(`${TRAY} .hd`); };
  const close = async () => { if (await page.$(TRAY)) await page.click(`${DOCK} [data-needs]`); };
  const settle = () => page.waitForTimeout(700); // (armed CHOICES.armMs after they show)
  const sent = (id) => (sentTo(new RegExp(`/${id}/approve$`))[0] || {}).body;
  const element = (sel) => page.$eval(`${sel} [data-brief-standing]`, (d) => ({ open: d.open, label: d.querySelector('summary').textContent.trim(),
    lines: d.querySelector('[data-standing-lines]').textContent, shown: d.querySelector('[data-standing-lines]').checkVisibility() })).catch(() => null);
  const by = { briefBy: 'agent+xbin' };
  S.requests = [start(iso, 'ka', WITH, { ...by, briefStanding: mark(ABOVE) }), start(iso, 'kb', `${LONG}\n\n${BLOCK}`, { ...by, briefStanding: mark(LONG) }),
    start(iso, 'kc', WITH, { briefBy: 'agent' }), start(iso, 'kd', WITH, { ...by, briefStanding: mark(ABOVE) })];
  await refresh();
  await open();
  await page.waitForSelector(`${row('kd')} [data-brief-standing]`);
  await settle();

  // a short brief: the text above the lines whole on its row, the lines one closed element under it, Start
  const box = await page.$eval(`${row('ka')} [data-inline-text]`, (e) => ({ whole: e.dataset.whole, fits: e.dataset.fits, text: e.textContent }));
  const el = await element(row('ka'));
  check(box.whole === 'yes' && box.fits === 'yes' && box.text === ABOVE && !!(await page.$(`${row('ka')} button[data-send]`)) && !(await page.$(`${row('ka')} [data-inline-all]`)),
    `${L} a brief whose text above xbin's standing lines fits: whole on its row and Start, the lines not in its box (${JSON.stringify({ whole: box.whole, fits: box.fits })})`);
  check(!!el && !el.open && el.label === "xbin's standing lines" && !el.shown, `${L} …and the lines one element under it, closed (${JSON.stringify(el && { open: el.open, label: el.label })})`);
  await shotEl(page, row('ka'), `agent-chrome-standing-row${tag}`);
  // opened: exactly the lines xbind marked
  await page.click(`${row('ka')} [data-brief-standing] summary`);
  const opened = await element(row('ka'));
  check(!!opened && opened.open && opened.shown && opened.lines === BLOCK, `${L} opened, it shows exactly xbin's standing lines (${JSON.stringify(opened && opened.lines.slice(0, 60))})`);
  await shotEl(page, row('ka'), `agent-chrome-standing-row-open${tag}`);
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), `${L} no horizontal scroll with the lines open`);
  await page.click(`${row('ka')} [data-brief-standing] summary`);

  // a long text above the lines: Show all first, as ever — its length the text's
  const note = await page.$eval(`${row('kb')} [data-inline-note]`, (e) => e.textContent.trim()).catch(() => '');
  check(!(await page.$(`${row('kb')} button[data-send]`)) && !!(await page.$(`${row('kb')} button.primary[data-inline-all]`)) && /^14 lines, [\d,]+ characters: show all of it to send it$/.test(note) && !!(await element(row('kb'))),
    `${L} a long text above the lines still needs Show all (${note})`);
  // the same words with no mark of xbind's: the agent's text, in the box, measured as written
  const forged = await page.$eval(`${row('kc')} [data-inline-text]`, (e) => ({ whole: e.dataset.whole, text: e.textContent }));
  check(!(await element(row('kc'))) && forged.whole === 'no' && forged.text.includes(ABOVE.split('\n')[0]) && !!(await page.$(`${row('kc')} [data-inline-all]`)),
    `${L} a brief xbind marked nothing in is one text: no element, Show all (${forged.whole})`);
  await page.click(`${row('kc')} button[data-inline-all]`);
  await page.waitForSelector(`${row('kc')} [data-inline-text][data-whole="yes"]`);
  check((await page.$eval(`${row('kc')} [data-inline-text]`, (e) => e.textContent)).includes("xbin's standing lines, the same in every brief:"), `${L} …whose look-alike lines are in its box`);

  // Start from the row: all of the brief on screen — the whole length, as xbind allows
  await settle();
  await page.click(`${row('ka')} button[data-send]`);
  await page.waitForFunction(() => !document.querySelector('bx-agent-dock').shadowRoot.querySelector('bx-agent-needs')?.shadowRoot.querySelector('li[data-id="ka"]'), null, { timeout: 5000 }).catch(() => {});
  const ka = sent('ka');
  check(!!ka && ka.seen && ka.seen.textLen === bytes(WITH) && ka.knows.includes('seen-text'), `${L} Start says all of the brief was on screen (${JSON.stringify(ka && ka.seen)}; the brief: ${bytes(WITH)} bytes)`);

  // the sheet: the box the text above the lines, the lines closed under it, Allow the whole length
  await open();
  await page.click(`${row('kd')} button[data-act]`);
  await page.waitForSelector(`${SHEET} [role="dialog"] [data-row="brief"]`);
  const sb = await page.$eval(`${SHEET} [data-row="brief"]`, (e) => e.textContent);
  const se = await element(`${SHEET} [role="dialog"]`);
  check(sb === ABOVE && !!se && !se.open && se.label === "xbin's standing lines" && /ending with xbin's standing lines/.test(await text(`${SHEET} [data-row="brief-by"]`)),
    `${L} the sheet: the text above the lines in its box, the lines one closed element, the label xbind's (${JSON.stringify(se && { open: se.open })})`);
  await page.$eval(`${SHEET} [data-row="brief"]`, (e) => e.scrollIntoView({ block: 'center' }));
  await shot(page, `agent-chrome-standing-sheet${tag}`, { fullPage: false });
  await page.click(`${SHEET} [data-brief-standing] summary`);
  const so = await element(`${SHEET} [role="dialog"]`);
  check(!!so && so.open && so.lines === BLOCK, `${L} …opened on the sheet, exactly the lines`);
  await page.$eval(`${SHEET} [data-brief-standing]`, (e) => e.scrollIntoView({ block: 'center' }));
  await shot(page, `agent-chrome-standing-sheet-open${tag}`, { fullPage: false });
  await armed(['bx-agent-dock', 'bx-agent-approve', 'button[data-allow]']);
  await page.click(`${SHEET} button[data-allow]`);
  await afterDecision(page, S, 'kd');
  const kd = sent('kd');
  check(!!kd && kd.seen && kd.seen.textLen === bytes(WITH), `${L} the sheet's Start says all of the brief was on screen (${JSON.stringify(kd && kd.seen)})`);

  // a plan's start line: the same
  const line = { tile: 'apps/crawler', provider: 'claude', providerName: 'Claude Code', mode: 'auto', asks: false, net: 'none', api: true, prompt: WITH, ...by, briefStanding: mark(ABOVE) };
  S.changesets.push({ id: 'pls', user: 'admin', agent: 'system/agent', plan: true, title: 'Export', state: 'proposed', created: iso(-70000), expires: iso(6 * 86400000),
    items: [{ n: 1, kind: 'agent.start', args: {}, line: 'Start a tile agent in apps/crawler — Claude Code, in its mode "auto", which acts without asking', start: line, why: 'the export' }] });
  await refresh();
  await page.evaluate(() => { document.querySelector('bx-agent-dock').review('changeset', 'pls'); });
  await page.waitForSelector(`${DLG} .item[data-n="1"] [data-start] [data-brief-standing]`);
  const pb = await page.$eval(`${DLG} .item[data-n="1"] [data-row="brief"]`, (e) => e.textContent);
  const pe = await element(`${DLG} .item[data-n="1"] [data-start]`);
  check(pb === ABOVE && !!pe && !pe.open && pe.lines === BLOCK, `${L} a plan's start line: the text above the lines in its box, the lines one closed element`);
  await shotEl(page, `${DLG} .item[data-n="1"]`, `agent-chrome-standing-plan${tag}`);
  await page.keyboard.press('Escape');
  await page.waitForFunction(() => !document.querySelector('bx-agent-changes'));
  await close();
  S.requests = []; S.changesets = S.changesets.filter((c) => c.id !== 'pls'); await refresh();
}

module.exports = { standingChecks };

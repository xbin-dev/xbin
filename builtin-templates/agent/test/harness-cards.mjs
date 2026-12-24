// harness-cards.mjs — a coding harness's transcript on the web
// (harness-cards.js, D147 §8 U3) over the fixtures
// (test/harness-fixtures.mjs, STUB's §4 routes): a card per ACP family and
// what each shows opened, an edit's per-file patches unfolding, a command's
// output (ANSI stripped, its tail with "show all", the exit code), a call's
// status while it runs, fails or waits, a Claude Task's steps folding inside
// it, the orphan mark, the 📋 plan pin and the usage badge following the
// `harness` stream event — and the patch highlighted by /vendor/bx-code.js
// when the page can import it (plain without).
//
//   node test/harness-cards.mjs        (needs playwright + a chromium build)
import { readFileSync, existsSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { harnessSeed } from './harness-fixtures.mjs';

const { ok, done } = checker();
const browser = await launch();
const errors = [];

async function open(seed, extra) {
  const ctx = await browser.newContext();
  await serveTile(ctx);
  if (extra) await extra(ctx);
  await ctx.addInitScript(STUB, seed);
  const page = await ctx.newPage();
  page.on('pageerror', (e) => errors.push(e.message));
  // a 404 is said by the response (the highlighter's, where it isn't served, is the fallback's cue)
  page.on('console', (m) => { if (m.type() === 'error' && !/^Failed to load resource/.test(m.text())) errors.push(m.text()); });
  page.on('response', (r) => { if (r.status() >= 400 && !r.url().endsWith('/vendor/bx-code.js')) errors.push(`${r.status()} ${r.url()}`); });
  return page;
}
const seed = harnessSeed();
const page = await open(seed);
const card = (id) => `#timeline [data-k="ch1:${id}"]`;
const text = (sel) => page.textContent(sel).then((t) => (t || '').trim());
// the facts an element shows side by side, each its own element (facts.js)
const factsIn = (sel) => page.$$eval(`${sel} .fact`, (els) => els.map((e) => e.textContent.trim())).then((x) => JSON.stringify(x));
const has = (sel) => page.$(sel).then(Boolean);
// click, then wait for the page to show it (the chat paints on the next frame)
const flip = async (target, sel) => {
  const was = await has(sel);
  await page.click(target);
  await page.waitForFunction(([q, w]) => !!document.querySelector(q) !== w, [sel, was]);
};
// a call's card is the chat kit's (/vendor/chat/cards.js): its line is the <summary> of the row's <details>
const toggle = (id) => flip(`${card(id)} > details > summary`, `${card(id)}.on`);

await page.goto(`${ORIGIN}/#c=21`);
await page.waitForSelector('.hcard[data-tool="acp:execute"]');

// --- every family --------------------------------------------------------------------------------
const kinds = await page.$$eval('#timeline > .hcard', (els) => els.map((e) => e.dataset.tool.replace(/^acp:/, '')));
ok('a card per call, every ACP kind', ['read', 'search', 'think', 'edit', 'delete', 'move', 'fetch', 'execute', 'switch_mode', 'other']
  .every((k) => kinds.includes(k)) && kinds.length === 11, kinds.join());
ok('done calls carry no status chip, only what they came to', (await page.$$('#timeline > .hcard summary .bxc-st')).length === 0
  && (await text(`${card('toolu_10')} .bxc-oc`)) === 'exit 1' && await has(`${card('toolu_10')} .bxc-oc.bxc-bad`));

// execute: the command, the output ANSI-stripped, the exit code
await toggle('toolu_10');
ok('execute: the command, copyable', (await text(`${card('toolu_10')} pre.bxc-cmd`)) === 'go test ./... -run TestClientRetry -count=20'
  && await has(`${card('toolu_10')} button.bxc-copy`));
const out = await text(`${card('toolu_10')} pre.bxc-out`);
ok('execute: its output, ANSI stripped', out.startsWith('--- FAIL: TestClientRetry') && !out.includes('\x1b') && !out.includes('[31m'), JSON.stringify(out));
ok('execute: exit 1 as bad news', (await text(`${card('toolu_10')} .bxc-exit.bxc-bad`)) === 'exit 1');
ok('execute: the adapter\'s tool', (await text(`${card('toolu_10')} .bxc-meta`)).startsWith('Bash') && (await page.getAttribute(card('toolu_10'), 'data-tool')) === 'acp:execute');

// edit: +/− on its line, its patch once the card is open
ok('edit: +5 −1 on its line, the patch not drawn until the card opens', (await text(`${card('toolu_06')} .bxc-oc`)) === '+5 −1' && !(await has(`${card('toolu_06')} .bxc-diff`)));
await toggle('toolu_06');
ok('edit: its file\'s patch, drawn plain without the highlighter', await has(`${card('toolu_06')} .bxc-diff:not(.hljs)`)
  && (await text(`${card('toolu_06')} .bxc-diff .fh`)).includes('/work/api/client.go')
  && (await page.$$(`${card('toolu_06')} .bxc-diff .d`)).length === 5 && (await page.$$(`${card('toolu_06')} .bxc-diff .a`)).length === 1
  && (await page.$$(`${card('toolu_06')} .bxc-diff .h`)).length === 1, await page.innerHTML(`${card('toolu_06')} .bxc-body`));
await toggle('toolu_06');
ok('edit: …and folds again', !(await has(`${card('toolu_06')} .bxc-diff`)));

// delete, read, search, move, fetch, switch_mode, other
await toggle('toolu_07');
ok('delete: the file, deleted, no patch to show', /^\S+\s+the file was deleted$/.test(await text(`${card('toolu_07')} .bxc-nopatch`)), await page.innerHTML(`${card('toolu_07')} .bxc-body`));
await toggle('toolu_01');
ok('read: where, and what it read', (await text(`${card('toolu_01')} .bxc-places`)) === '/work/api/client_test.go:1'
  && (await text(`${card('toolu_01')} .bxc-body`)).includes('func TestClientRetry') && (await text(`${card('toolu_01')} .bxc-oc`)) === '5 lines');
await toggle('toolu_02');
ok('search: its matches', (await page.$$(`${card('toolu_02')} .bxc-places span`)).length === 2 && (await text(`${card('toolu_02')} .bxc-oc`)) === '2 matches');
await toggle('toolu_08');
ok('move: both paths', (await text(`${card('toolu_08')} .bxc-places`)).includes('/work/api/internal/util.go'));
await toggle('toolu_09');
ok('fetch: the address, a link that opens apart', (await page.getAttribute(`${card('toolu_09')} .bxc-places a`, 'rel')) === 'noopener noreferrer'
  && (await page.getAttribute(`${card('toolu_09')} .bxc-places a`, 'href')) === 'https://pkg.go.dev/net/http#Client.Do');
await toggle('toolu_13');
ok('other: what it answered; no raw input to unfold when its arguments say nothing more', (await text(`${card('toolu_13')} .bxc-body`)).includes('todos updated')
  && (await text(`${card('toolu_13')} .bxc-meta`)) === 'TodoWrite' && !(await has(`${card('toolu_13')} details.bxc-raw`)));

// the Task: its steps inside it, folding with it
ok('a Task says how many steps it took', (await text(`${card('toolu_03')} > details > summary .bxc-steps`)) === '2 steps');
ok('…folded, its steps are not drawn', !(await has('#timeline [data-k="ch1:toolu_04"]')));
await toggle('toolu_03');
await page.waitForSelector(`${card('toolu_03')} .bxc-children [data-k="ch1:toolu_04"]`);
ok('…open: its steps and its text inside it, as cards', await has(`${card('toolu_03')} .bxc-children .hcard[data-k="ch1:toolu_05"]`)
  && await has(`${card('toolu_03')} .bxc-children .msg.assistant`) && (await text(`${card('toolu_03')} details.bxc-raw`)).includes('List the callers of Client.Do'));
ok('…and its answer', (await text(`${card('toolu_03')} .bxc-answer`)) === 'Do is called from sync.go and fetch.go.');
await flip(`${card('toolu_03')} .bxc-children [data-k="ch1:toolu_05"] summary`, `${card('toolu_03')} [data-k="ch1:toolu_05"].on`);
ok('a nested step opens inside it', await has(`${card('toolu_03')} [data-k="ch1:toolu_05"] .bxc-body`));
await toggle('toolu_03');
ok('…and folds with it', !(await has('#timeline [data-k="ch1:toolu_04"]')) && !(await has('#timeline [data-k="ch1:toolu_05"]')));

// --- live: running, streaming, failing; a long output; an orphan -------------------------------------
const push = (ev) => page.evaluate((e) => window.__push(e), ev);
const now = Math.floor(Date.now() / 1000);
const asst = (id, callId, args, extra = {}) => ({ type: 'message', run: 21, root: 21, data: { id, runId: 21, seq: id, role: 'assistant', content: '', created: now,
  toolCalls: [{ id: callId, type: 'function', function: { name: 'acp:execute', arguments: JSON.stringify(args) } }], ...extra } });
const tool = (id, callId, content, acp) => ({ type: 'message', run: 21, root: 21, data: { id, runId: 21, seq: id, role: 'tool', toolCallId: callId, name: 'acp:execute', content, created: now, acp } });
await push(asst(40, 'h1:toolu_20', { command: 'make test', summary: 'Run make test' }));
await push(tool(41, 'h1:toolu_20', '(running…)', { kind: 'execute', title: 'make test', status: 'in_progress', output: 'ok  pkg/a\n' }));
await page.waitForSelector(card('toolu_20'));
ok('running: its mark and its chip', await has(`${card('toolu_20')} .bxc-spin`) && (await text(`${card('toolu_20')} .bxc-st.bxc-run`)) === 'running');
await toggle('toolu_20');
ok('running: the output so far', (await text(`${card('toolu_20')} pre.bxc-out`)) === 'ok  pkg/a');
await push(tool(41, 'h1:toolu_20', '(running…)', { kind: 'execute', title: 'make test', status: 'in_progress', output: 'ok  pkg/a\nok  pkg/b\n' }));
await page.waitForFunction(() => document.querySelector('[data-k="ch1:toolu_20"] pre.bxc-out')?.textContent.includes('pkg/b'));
ok('running: the output streams into the open card', true);
await push(tool(41, 'h1:toolu_20', 'error: exit status 2', { kind: 'execute', title: 'make test', status: 'failed', exitCode: 2, output: 'ok  pkg/a\nFAIL pkg/c\n' }));
await page.waitForSelector(`${card('toolu_20')}.error`);
ok('failed: its chip, the exit code, no mark', (await text(`${card('toolu_20')} .bxc-st.bxc-bad`)) === 'failed' && (await text(`${card('toolu_20')} .bxc-exit.bxc-bad`)) === 'exit 2'
  && !(await has(`${card('toolu_20')} .bxc-spin`)));
await push(asst(42, 'h1:toolu_21', { command: 'cat big.log', summary: 'Show the log' }));
await push(tool(43, 'h1:toolu_21', 'error: exit status 1', { kind: 'execute', status: 'failed', exitCode: 1, output: 'x'.repeat(25000) + 'THE END', outputTruncated: 4096 }));
await page.waitForSelector(`${card('toolu_21')} .bxc-body > pre.bxc-out`);
ok('a failed call opens by itself', await has(`${card('toolu_21')}.on`));
const tail = await text(`${card('toolu_21')} .bxc-body > pre.bxc-out`);
ok('a long output: its last 20 000 characters, and what was not kept', tail.length === 20000 && tail.endsWith('THE END')
  && (await text(`${card('toolu_21')} .bxc-body`)).includes('4 096 bytes before this were not kept'), tail.length);
ok('…the rest behind "show all"', await page.$eval(`${card('toolu_21')} details.bxc-outx`, (d) => !d.open && /5007 earlier characters — show all/.test(d.querySelector('summary').textContent)));
await page.click(`${card('toolu_21')} details.bxc-outx > summary`);
ok('…"show all" shows all of it', await page.$eval(`${card('toolu_21')} details.bxc-outx`, (d) => d.open && d.querySelector('pre').textContent.length === 25007));
await push({ type: 'message', run: 21, root: 21, data: { id: 44, runId: 21, seq: 44, role: 'assistant', content: '', created: now, acp: { parent: 'h1:toolu_99' },
  toolCalls: [{ id: 'h1:toolu_22', type: 'function', function: { name: 'acp:read', arguments: '{"file_path":"/work/api/x.go"}' } }] } });
// (the order forced: the call drawn before its result — on a slow machine its result landed a render later, and the
// mark, read from the result alone, wasn't there yet: the card first drawn flat with no ↳, a running call's for as long
// as it ran)
await page.waitForSelector(card('toolu_22'));
ok('an orphan, its call still without a result, is flat, marked ↳', (await text(`${card('toolu_22')} .bxc-title`)).startsWith('↳ Read /work/api/x.go'), await text(`${card('toolu_22')} .bxc-title`));
await push({ type: 'message', run: 21, root: 21, data: { id: 45, runId: 21, seq: 45, role: 'tool', toolCallId: 'h1:toolu_22', name: 'acp:read', content: 'package api', created: now,
  acp: { kind: 'read', status: 'completed', parent: 'h1:toolu_99' } } });
await page.waitForFunction((q) => document.querySelector(q)?.textContent.trim() === '1 line', `${card('toolu_22')} .bxc-oc`); // (its result drawn)
ok('an orphan (its subagent\'s call paged out) is flat, marked ↳', (await text(`${card('toolu_22')} .bxc-title`)).startsWith('↳ Read /work/api/x.go'));
// a code block in a thought or a Task's prompt scrolls inside its card, not the chat (#1)
const wideCode = 'Look at this:\n```go\nreturn ' + 'aVeryLongIdentifierWithoutSpaces'.repeat(12) + '\n```';
for (const [id, callId, acp] of [[46, 'h1:toolu_23', {}], [48, 'h1:toolu_24', { subagent: true }]]) {
  await push({ type: 'message', run: 21, root: 21, data: { id, runId: 21, seq: id, role: 'assistant', content: '', created: now,
    toolCalls: [{ id: callId, type: 'function', function: { name: 'acp:think', arguments: JSON.stringify({ description: 'Think it over', prompt: wideCode }) } }] } });
  await push({ type: 'message', run: 21, root: 21, data: { id: id + 1, runId: 21, seq: id + 1, role: 'tool', toolCallId: callId, name: 'acp:think', content: 'done',
    created: now, acp: { kind: 'think', status: 'completed', ...acp } } });
}
await page.waitForSelector(card('toolu_24'));
await toggle('toolu_23');
await toggle('toolu_24');
const sideways = await page.evaluate(() => {
  const tl = document.getElementById('timeline');
  return { tl: tl.scrollWidth - tl.clientWidth, note: !!tl.querySelector('[data-k="ch1:toolu_23"] .bxc-task'), task: !!tl.querySelector('[data-k="ch1:toolu_24"] details.bxc-raw') };
});
ok('a wide code line in a thought or a Task prompt does not widen the chat', sideways.note && sideways.task && sideways.tl === 0, JSON.stringify(sideways));

// --- the head: usage, changes; the plan pin -------------------------------------------------------------
const tip = (sel) => page.getAttribute(sel, 'data-tip');
await page.waitForSelector('#top .husage .bxc-ring');
ok('usage: the context as a gauge, the cost beside it', (await page.getAttribute('#top .husage .bxc-ring', 'aria-valuetext')) === 'Context: 52k / 200k' && (await text('#top .husage')) === '$0.41', await text('#top .husage'));
ok('…its tip has the figures and what the conversation changed', (await tip('#top .husage')) === 'Context 52k / 200k. 13 tool calls, 4 files +5 −15, $0.41.', await tip('#top .husage'));
ok('the plan pin, folded: its progress and where it is', (await factsIn('#top .planpin .tasktoggle')) === JSON.stringify(['Plan', '3/3'])
  && (await text('#top .planpin .taskline')) === 'all done');
await flip('#top .planpin .tasktoggle', '#top .planpin.open');
ok('…unfolded: its entries with their status', (await page.$$('#top .planpin .planlist li.completed')).length === 3);
const h21 = seed.runs.find((r) => r.id === 21).harness;
await push({ type: 'harness', run: 21, root: 21, data: { ...h21, state: 'working', usage: { used: 184000, size: 200000 },
  plan: { entries: [{ content: 'Find why the test fails', status: 'completed' }, { content: 'Add jitter', status: 'completed' },
    { content: 'Run the tests 50 times', status: 'in_progress', priority: 'high' }, { content: 'Write it up', status: 'pending' }] } } });
await page.waitForFunction(() => document.querySelector('#top .planpin .tasktoggle')?.textContent.includes('2/4'));
ok('the harness event: the plan follows', (await page.$$('#top .planpin .planlist li')).length === 4
  && (await text('#top .planpin li.in_progress .pt')) === 'Run the tests 50 times' && (await tip('#top .planpin li.in_progress .pg')) === 'in progress'
  && await has('#top .planpin li.in_progress .pp'));
ok('…and the usage (a full context warns)', await has('#top .husage.bad .bxc-ring.bad') && (await tip('#top .husage')).startsWith('Context 184k / 200k.'), await tip('#top .husage'));
await flip('#top .planpin .tasktoggle', '#top .planpin.open');
ok('…folded: now: the entry in progress', (await text('#top .planpin .taskline')) === 'now: Run the tests 50 times');

// a park: its call waits for you
await page.evaluate(() => { location.hash = '#c=22'; });
await page.waitForSelector('[data-k="ch2:toolu_02"]');
ok('a parked call needs your approval', (await text('[data-k="ch2:toolu_02"] .bxc-st.bxc-warn')) === 'needs approval');
ok('no plan, no usage: no plan, no gauge in the head', !(await has('#top .planpin')) && !(await has('#top .husage .bxc-ring')));
// the built-in agent's conversation: none of it
await page.evaluate(() => { location.hash = '#c=25'; });
await page.waitForSelector('.acard');
ok('the built-in agent\'s conversation: no harness chips', !(await has('#top .husage')) && !(await has('.hcard')));

// --- the highlighter: /vendor/bx-code.js's diffHTML when the page can import it --------------------------
const web = process.env.BX_WEB || join(dirname(fileURLToPath(import.meta.url)), '..', '..', '..', 'web');
// the page's import map names lit in a workspace (xbin.json importMap); here the module says it itself.
// xbind's /vendor/ modules the highlighter imports (the kit, lit and marked stay the STUB's).
const lit = (src) => src.replace(/from 'lit'/g, "from '/vendor/lit-all.min.js'");
const STUBBED = ['lit-all.min.js', 'marked.esm.js', 'bx-kit.js', 'scroll-window.js'];
const served = (ctx) => ctx.route('**/vendor/*.js', (r) => {
  const f = new URL(r.request().url()).pathname.replace(/^\/vendor\//, '');
  if (STUBBED.includes(f)) return r.fallback();
  const p = [join(web, f), join(web, 'vendor', f)].find((x) => existsSync(x));
  return p ? r.fulfill({ contentType: 'text/javascript', body: lit(readFileSync(p, 'utf8')) }) : r.fulfill({ status: 404, body: '' });
});
const page2 = await open(harnessSeed(), served);
await page2.goto(`${ORIGIN}/#c=21`);
await page2.click('#timeline [data-k="ch1:toolu_06"] > details > summary');
await page2.waitForSelector('[data-k="ch1:toolu_06"] .bxc-diff.hljs', { timeout: 5000 }).catch(() => {});
ok('with xbind\'s code viewer: the patch highlighted', await page2.$('[data-k="ch1:toolu_06"] .bxc-diff.hljs .d')
  && (await page2.$$('[data-k="ch1:toolu_06"] .bxc-diff.hljs [class^="hljs-"]')).length > 0);

ok('no page errors', errors.length === 0, errors.join(' | '));
await browser.close();
done('harness-cards');

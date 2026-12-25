// workflow-card.mjs — a workflow in the chat (D411): the card of the call that
// started it, on the template's page and on a workspace agent's, over the
// stubbed backends (the views: workflow-fixtures.mjs). What it pins:
//
//   - the card stands where the `workflow` call is, read once by its run
//     (GET /runs/{id}/workflow), and follows the stream's `workflow` events
//     without reading again; an answer it lacks is read when it is looked at;
//   - Stop asks the workflow's run to cancel with everything below it, and a
//     viewer is offered none;
//   - an agent opens its answer, its steps (its run's view, read then and not
//     before), and its conversation;
//   - an agent that waits for an approval has it under its row, answered on
//     its own run;
//   - a workflow's own run is its card, open, and takes no message;
//   - eight subagents started at once are a line each, and none of their
//     views is read for that; a fork says it is one;
//   - on an xbind before the kit's revision 13 the call is the call it is,
//     and nothing is read;
//   - the settings: the new limits and switches, saved as the backend names
//     them;
//   - the dock: the same card, its Stop, its agents' answers and steps; a
//     research run is a subagent's card.
//
//   node test/workflow-card.mjs        (needs playwright + a chromium build)
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { CHAT_DIR } from './kit.mjs';
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { openWs, fresh, SESSIONS, FULL, EMPTY, msg, call } from './ws-stub.mjs';
import { fixtures } from './workflow-fixtures.mjs';

const { ok, done } = checker();
const F = fixtures();
const sec = Math.floor(Date.now() / 1000);
const until = async (f, ms = 5000) => { for (const t0 = Date.now(); Date.now() - t0 < ms;) { if (await f()) return true; await new Promise((r) => setTimeout(r, 30)); } return false; };
const calls = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url)), [method, re.source]);
// (a value laid out in a card sits in a shadow root of its own: its words too)
const words = (page, sel) => page.$eval(sel, (e) => {
  const all = (n) => (n.nodeType === 3 ? n.data : n.nodeType !== 1 || n.localName === 'style' || n.classList.contains('bxc-wf-vh') ? '' : ` ${[...(n.shadowRoot || n).childNodes].map(all).join('')} `);
  return all(e).replace(/\s+/g, ' ').trim();
}).catch(() => '');

const user = (id, text) => ({ id, runId: 1, seq: id, role: 'user', content: text, created: sec - 900 + id });
const says = (id, text, toolCalls) => ({ id, runId: 1, seq: id, role: 'assistant', content: text, created: sec - 900 + id, ...(toolCalls ? { toolCalls } : {}) });
const result = (id, callId, name, content) => ({ id, runId: 1, seq: id, role: 'tool', content, toolCallId: callId, name, created: sec - 900 + id });
const link = (id, childId, callId, more = {}) => ({ id, parentId: 1, childId, toolCallId: callId, mode: 'bg', state: 'running', label: '', result: '', created: sec - 800, child: { id: childId, parentId: 1, rootId: 1, status: 'awaiting', engine: '' }, ...more });

// a conversation that started one workflow (run 12), its agents' runs 104… with views of their own
const root = { id: 1, title: 'Review my change', status: 'running', parentId: 0, rootId: 1, engine: '' };
const wfRun = { id: 12, title: 'review', status: 'awaiting', parentId: 1, rootId: 1, depth: 1, engine: 'workflow' };
const view = () => ({ run: root, access: 'owner', messages: [user(1, 'Review my change, thoroughly.'), says(2, 'I will review it file by file.', [call('w1', 'workflow', { script: F.small.script, args: { files: ['main.go'] } })]), result(3, 'w1', 'workflow', 'workflow #12 started: review')],
  links: [link(1, 12, 'w1', { label: 'review', child: wfRun })], linkCount: 1 });
const agentView = { run: { id: 104, title: 'The timeout is never cleared', status: 'running', parentId: 12, rootId: 1, depth: 2 }, messages: [user(1, 'Try to refute: the timeout is never cleared'), says(2, '', [call('b1', 'bash', { command: 'go test ./internal/proxy' })]), result(3, 'b1', 'bash', '(running…)')] };

const browser = await launch();
async function open(seed, hash = '#c=1', { flows = { 12: F.small.detail }, noKit13 = false, viewport = { width: 1280, height: 900 } } = {}) {
  const ctx = await browser.newContext({ viewport });
  await serveTile(ctx);
  if (noKit13) {
    // an xbind before the kit's revision 13: no workflow modules, and views that know none
    for (const f of ['workflow.js', 'workflow-model.js']) await ctx.route(`**/vendor/chat/${f}`, (r) => r.fulfill({ status: 404, body: '' }));
    for (const f of ['cards.js', 'views.js']) {
      await ctx.route(`**/vendor/chat/${f}`, (r) => r.fulfill({ contentType: 'text/javascript', body: readFileSync(join(CHAT_DIR, f), 'utf8')
        .replace(/^import \{[^}]*\} from '\/vendor\/chat\/workflow(-model)?\.js';$/gm, '') + '\nfunction viewOf() { return null; } function workflowView() {} function wfRev() { return 0; } function tokenWords() { return ""; }\n' }));
    }
  }
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript((flows) => {
    window.__flows = flows;
    window.__route('GET', /\/runs\/(\d+)\/workflow$/, (m) => (window.__flows[m[1]] ? window.__json(window.__flows[m[1]]) : window.__json({ error: 'not a workflow' }, 404)));
    window.__route('POST', /\/runs\/(\d+)\/cancel$/, () => window.__json({ cancelled: [] }));
  }, flows);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(`${ORIGIN}/${hash}`);
  await page.waitForSelector('#timeline [data-k]');
  await page.waitForFunction(() => window.__streams() > 0);
  return { ctx, page, errors, push: (ev) => page.evaluate((e) => window.__push(e), ev) };
}
const CARD = '#timeline .bxc-wf';

// ---- the card, the stream, Stop, an agent -------------------------------------------------------
{
  const { ctx, page, errors, push } = await open({ runs: [root], views: { 1: view(), 104: agentView } });
  ok('the call that started a workflow is its card', await until(() => page.$(CARD)) && (await page.$$('#timeline [data-tool="workflow"]')).length === 1);
  const head = await words(page, `${CARD} > summary`);
  ok('…its line: name, state and time, how far, what failed, what waits, what it spent', /review #12/.test(head) && /running \d+:\d\d/.test(head) && head.includes('2 of 6 agents') && head.includes('1 failed') && head.includes('1 waiting for you') && head.includes('197k tokens') && !head.includes('large'), head);
  ok('…read once', (await calls(page, 'GET', /\/runs\/12\/workflow$/)).length === 1);
  ok('…its agents\' own runs are not read for it', (await calls(page, 'GET', /\/runs\/10\d\/view/)).length === 0);
  ok('…the live line on it, and "waiting for you" on the agent that does', await page.$eval(CARD, (e) => e.classList.contains('bx-working')) && (await page.$$eval(`${CARD} .bxc-wf-ag.bx-needs-you`, (els) => els.length)) === 1);

  // the stream: a view without answers over the detail held
  const next = fresh(F.small.view);
  Object.assign(next.phases[1].agents[0], { state: 'done', ended: sec, steps: 11, tokens: 40000 });
  await push({ type: 'workflow', run: 12, root: 1, data: { run: 12, view: next } });
  ok('a workflow event moves the card', await until(async () => (await words(page, `${CARD} > summary`)).includes('3 of 6 agents')));
  ok('…without reading it again', (await calls(page, 'GET', /\/runs\/12\/workflow$/)).length === 1);
  // the conversation rests while the workflow goes on: the line under the chat says how far that is
  await push({ type: 'run', run: 1, root: 1, data: { ...root, status: 'idle' } });
  ok('the conversation at rest: the line under it names the workflow that runs', await until(async () => (await words(page, '#timeline .activity')) === 'Workflow review: 3 of 6 agents, 1 failed, 1 waiting for you'), await words(page, '#timeline .activity'));
  // an agent of the first phase: its answer is in the detail read
  await page.click(`${CARD} .bxc-wf-ph[data-phase="0"] .bxc-wf-m >> nth=1`);
  ok('an agent\'s cell opens it: what it answered, held since the detail', await until(async () => (await words(page, `${CARD} .bxc-wf-ap`)).includes('A path with an encoded slash reaches the wrong handler')), await words(page, `${CARD} .bxc-wf-ap`));
  ok('…still nothing read', (await calls(page, 'GET', /\/runs\/12\/workflow$/)).length === 1);
  // one that answered since: its answer is read when it is looked at
  await page.evaluate((d) => { window.__flows[12] = d; }, (() => { const d = fresh(F.small.detail); Object.assign(d.phases[1].agents[0], { state: 'done', ended: sec, answer: 'It holds: `proxy.go:212`.' }); return d; })());
  const row = `${CARD} .bxc-wf-ag[data-agent="r104"]`;
  await page.click(`${row} .bxc-wf-b`);
  ok('one that answered since is read when it is opened', await until(async () => (await words(page, `${CARD} .bxc-wf-ap[data-panel="r104"]`)).includes('It holds: `proxy.go:212`.')), await words(page, `${CARD} .bxc-wf-ap[data-panel="r104"]`));
  ok('…once', (await calls(page, 'GET', /\/runs\/12\/workflow$/)).length === 2);
  await page.click(`${CARD} .bxc-wf-ap[data-panel="r104"] [data-wf-steps]`);
  ok('its steps, from its own run, once asked for', await until(async () => (await words(page, `${CARD} .bxc-wf-ap[data-panel="r104"] .bxc-children`)).includes('go test ./internal/proxy')) && (await calls(page, 'GET', /\/runs\/104\/view/)).length === 1);

  // an agent that waits for an approval: under its row, answered on its own run
  await push({ type: 'run', run: 105, root: 1, data: { id: 105, parentId: 12, rootId: 1, title: 'A second start', status: 'waiting_input', pendingState: { kind: 'approval', park: 'p7', toolCalls: [call('x1', 'bash', { command: 'go test -race' })] } } });
  ok('an approval one of them waits on stands under its row', await until(() => page.$(`${CARD} .bxc-wf-tail .bxc-perm`)));
  await page.click(`${CARD} .bxc-wf-tail .bxc-perm button.bxc-primary, ${CARD} .bxc-wf-tail .bxc-perm button >> nth=0`);
  ok('…answered on that agent\'s run', await until(async () => (await calls(page, 'POST', /\/runs\/105\/approve$/)).length === 1) && JSON.parse((await calls(page, 'POST', /\/runs\/105\/approve$/))[0].body).park === 'p7');

  // Stop
  await page.click(`${CARD} .bxc-wf-stop`);
  ok('Stop cancels the workflow\'s run and all below it', await until(async () => (await calls(page, 'POST', /\/runs\/12\/cancel$/)).length === 1) && (await calls(page, 'POST', /\/runs\/12\/cancel$/))[0].body === JSON.stringify({ scope: 'subtree', reason: 'stopped from the tile' }));
  ok('…and says it is stopping', (await words(page, `${CARD} .bxc-wf-stop`)) === 'Stopping…' && await page.$eval(`${CARD} .bxc-wf-stop`, (b) => b.disabled));
  const fin = fresh(F.done.view); fin.id = 12;
  await push({ type: 'workflow', run: 12, root: 1, data: { run: 12, view: { ...fin, state: 'canceled', result: '' } } });
  ok('over, it has no Stop and no live line', await until(async () => !(await page.$(`${CARD} .bxc-wf-stop`))) && !(await page.$eval(CARD, (e) => e.classList.contains('bx-working'))));
  ok('…and the line under the chat is gone', await until(async () => !(await page.$('#timeline .activity'))));
  ok('…and stays open for a reader who opened something in it', await page.$eval(CARD, (e) => e.open));

  // an agent's conversation
  await page.click(`${CARD} .bxc-wf-ap[data-panel="r104"] .bxc-wf-open`);
  ok('open shows that agent\'s conversation', await until(() => page.evaluate(() => location.hash === '#c=104')));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- done: one line and what it came to; the script; a workflow's own page; a viewer ------------------
{
  const v = view(); v.run = { ...root, status: 'idle' }; v.links[0] = { ...v.links[0], state: 'done', child: { ...wfRun, status: 'done' } };
  const seed = { runs: [root], views: { 1: v, 12: { run: { ...wfRun, status: 'done' }, chain: [{ id: 1, title: 'Review my change' }], messages: [] } } };
  const detail = { ...F.done.detail, id: 12 };
  const { ctx, page, errors } = await open(seed, '#c=1', { flows: { 12: detail } });
  await page.waitForSelector(CARD);
  ok('done: folded to its line and what it came to', !(await page.$eval(CARD, (e) => e.open)) && (await words(page, `${CARD} .bxc-wf-gist`)) === 'result holds: 2, refuted: 1, notReviewed: 1', await words(page, CARD));
  await page.click(`${CARD} > summary`);
  ok('opened: the result laid out, the phases a row each', await until(async () => (await words(page, `${CARD} [data-wf-result]`)).includes('A path with an encoded slash reaches the wrong handler (router.go:140)')) && (await page.$$(`${CARD} .bxc-wf-ag`)).length === 0 && (await page.$$(`${CARD} .bxc-wf-ph`)).length === 2);
  await page.click(`${CARD} .bxc-raw > summary`);
  ok('…its script, its arguments', await until(async () => { const t = await words(page, `${CARD} .bxc-raw`); return t.includes("phase('Check')") && t.includes('store/migrate.go'); }));
  // (a pointer's focus paints nothing: a paint between its down and its up may move the cell from under it)
  const cell = await page.$(`${CARD} .bxc-wf-ph[data-phase="1"] .bxc-wf-m`), at = await cell.boundingBox();
  await page.evaluate(() => { window.__rows = 0; new MutationObserver((ms) => { window.__rows += ms.length; }).observe(document.querySelector('#timeline .bxc-wf-grid'), { subtree: true, childList: true, attributes: true }); });
  await page.mouse.move(at.x + 4, at.y + 4);
  await page.mouse.down();
  await page.waitForTimeout(60);
  const drawn = await page.evaluate(() => window.__rows);
  await page.mouse.up();
  ok('a pointer pressed on a cell draws nothing until it is up; then its agent is open', drawn === 0 && await until(async () => (await words(page, `${CARD} .bxc-wf-ap`)).includes('3 of 20 runs leave the timer')), `${drawn} changes; ${await words(page, `${CARD} .bxc-wf-ap`)}`);
  await page.evaluate(() => { location.hash = '#c=12'; });
  ok('a workflow\'s own page is its card, open', await until(async () => (await page.$$('#timeline .bxc-row')).length === 1 && await page.$eval(CARD, (e) => e.open && !!e.querySelector('.bxc-wf-ph'))));
  ok('…which takes no message', await page.$eval('#msg', (t) => t.disabled && /takes no messages/.test(t.placeholder)));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();

  const w = view(); w.access = 'viewer';
  const o = await open({ runs: [root], views: { 1: w } });
  await o.page.waitForSelector(CARD);
  ok('a viewer watches it and is offered no Stop', !(await o.page.$(`${CARD} .bxc-wf-stop`)));
  await o.ctx.close();
}

// ---- eight subagents at once --------------------------------------------------------------------
{
  const n = 8, ids = [...Array(n).keys()];
  const v = { run: root, access: 'owner', messages: [user(1, 'Look at all of it.'), says(2, '', ids.map((i) => call('s' + i, 'subagent_spawn', { task: `Part ${i}`, label: `Part ${i}`, ...(i === 1 ? { fork: true } : {}) }))), ...ids.map((i) => result(3 + i, 's' + i, 'subagent_spawn', `(waiting for subagent #${20 + i}…)`))],
    links: ids.map((i) => link(i + 1, 20 + i, 's' + i, { mode: 'fg', label: `Part ${i}`, child: { id: 20 + i, parentId: 1, rootId: 1, status: 'running', engine: '', llmCalls: 3 + i, promptTokens: 90000, completionTokens: 1200, cachedTokens: 80000 } })) };
  const { ctx, page, errors } = await open({ runs: [root], views: { 1: v } }, '#c=1', { flows: {} });
  await page.waitForSelector('#timeline .acard');
  const cards = await page.$$eval('#timeline .acard', (els) => els.map((e) => ({ open: e.querySelector('details').open, on: e.classList.contains('on'), h: e.getBoundingClientRect().height, t: e.innerText.replace(/\s+/g, ' ') })));
  ok('eight subagents at once: a line each', cards.length === n && cards.every((c) => !c.open && !c.on && c.h < 48), JSON.stringify(cards.map((c) => [c.open, c.h])));
  ok('…their views are not read for it', (await calls(page, 'GET', /\/runs\/2\d\/view/)).length === 0);
  ok('…steps, what it spent, that it is a fork', cards[1].t.includes('fork') && !cards[0].t.includes('fork') && cards[0].t.includes('3 steps') && cards[0].t.includes('11k tokens'), cards[1].t);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

// ---- an older xbind; the settings ---------------------------------------------------------------------
{
  const { ctx, page, errors } = await open({ runs: [root], views: { 1: view() } }, '#c=1', { noKit13: true });
  await page.waitForSelector('#timeline [data-tool="workflow"]');
  await page.waitForTimeout(200);
  ok('an xbind before the card: the call, by its script\'s name', (await words(page, '#timeline [data-tool="workflow"]')).startsWith('Run workflow review') && !(await page.$(CARD)), await words(page, '#timeline [data-tool="workflow"]'));
  ok('…and nothing is read for it', (await calls(page, 'GET', /\/workflow$/)).length === 0);
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await page.evaluate(() => {
    window.__cfg = { subagents: true, features: {}, maxActiveRuns: 0 };
    window.__route('GET', /\/config$/, () => window.__json(window.__cfg));
    window.__route('PATCH', /\/config$/, (m, o) => {
      const b = JSON.parse(o.body);
      window.__cfg = { ...window.__cfg, ...b, features: { ...window.__cfg.features, ...(b.features || {}) } };
      return window.__json(window.__cfg);
    });
    window.__route('GET', /\/features$/, () => window.__json({ keys: ['workflow', 'forks', 'scripts', 'newer'], features: { workflow: true, forks: true, scripts: true, newer: false } }));
  });
  await page.click('#gear');
  await page.click('#setdlg nav [data-page="limits"]');
  await page.waitForSelector('#sf-maxWorkflowAgents');
  const ph = await page.$$eval('#sf-maxActiveRuns, #sf-maxActiveRunsPerUser, #sf-maxWorkflowAgents, #sf-maxWorkflowParallel, #sf-workflowWarnTokens, #sf-maxWorkflowTokens', (els) => els.map((e) => e.placeholder));
  ok('Limits: their defaults', ph.join(' ') === '8 6 200 8 3,000,000 no limit', ph.join(' '));
  await page.fill('#sf-maxWorkflowAgents', '50');
  await page.keyboard.press('Tab');
  ok('…saved by the names the backend reads', await until(() => page.evaluate(() => window.__cfg.maxWorkflowAgents === 50 && !('maxWorkflowTokens' in window.__cfg))));
  await page.click('#setdlg nav [data-page="features"]');
  await page.waitForSelector('#sf-features-scripts');
  const names = await page.$$eval('#setdlg [data-key^="features."]', (els) => els.map((e) => `${e.dataset.key.slice(9)}=${e.textContent.trim()}`));
  ok('Features: each says what it is; the old key `workflow` is subagents in the background', names.join() === 'workflow=In the background,forks=Forks,scripts=Workflows,newer=newer', names.join());
  await page.click('#sf-features-scripts');
  ok('…switched by its key', await until(() => page.evaluate(() => window.__cfg.features.scripts === false)));
  await ctx.close();
}

// ---- the dock ---------------------------------------------------------------------------------------------
{
  const wf = { ...link(1, 12, 'w1', { label: 'review', child: wfRun }) };
  const reader = { id: 40, parentId: 1, rootId: 1, status: 'done', engine: '', llmCalls: 6 };
  const conv = { messages: [msg(1, 'user', 'Which of my tiles keep customer data, and is any of it readable by everyone?'),
    msg(2, 'assistant', 'I will look at each tile.', { toolCalls: [call('w1', 'workflow', { script: F.small.script }), call('r1', 'research', { tile: 'sales/orders', question: 'Where does Orders keep customer names?', label: 'Orders' })] }),
    msg(3, 'tool', 'workflow #12 started: review', { toolCallId: 'w1', name: 'workflow' }), msg(4, 'tool', 'In orders.db, table customers.', { toolCallId: 'r1', name: 'research' })],
  links: [wf, link(2, 40, 'r1', { state: 'done', label: 'Orders', result: 'In orders.db, table customers.', child: reader })], run: { status: 'running' } };
  const seed = { sessions: fresh(SESSIONS).slice(0, 1), full: FULL, empty: EMPTY, views: { 1: conv, 40: { run: reader, messages: [msg(1, 'user', 'Where does Orders keep customer names?'), msg(2, 'assistant', 'In orders.db.')] }, 104: { ...agentView, run: { ...agentView.run } } } };
  const { ctx, page, errors } = await openWs(browser, seed, { width: 400 });
  // (the stub answers what it knows; the workflow's routes are this script's)
  await page.evaluate((d) => {
    const had = window.xbin.fetch;
    window.xbin.fetch = async (u, o = {}) => {
      const m = /\/runs\/(\d+)\/(workflow|cancel)$/.exec(String(u));
      if (!m || (m[2] === 'workflow' && !window.__late)) return had(u, o);
      window.__calls.push({ method: o.method || 'GET', url: String(u), body: o.body });
      return new Response(JSON.stringify(m[2] === 'workflow' ? d : { cancelled: [] }), { headers: { 'Content-Type': 'application/json' } });
    };
  }, F.small.detail);
  await page.evaluate((v) => window.__push({ type: 'workflow', run: 12, root: 1, data: { run: 12, view: v } }), F.small.view);
  ok('the dock: the workflow\'s card where the call is', await until(() => page.$('.wsp-main .bxc-wf')));
  const at = await words(page, '.wsp-main .bxc-wf > summary');
  ok('…its line, whole at a dock\'s width', at.includes('2 of 6 agents') && at.includes('197k tokens') && await page.$eval('.wsp-main .bxc-wf', (e) => e.scrollWidth <= e.clientWidth + 1), at);
  await page.click('.wsp-main .bxc-wf-ph[data-phase="0"] .bxc-wf-m >> nth=0');
  ok('…an answer that could not be read says why, with a Retry', await until(async () => (await words(page, '.wsp-main .bxc-wf-ap')).includes('Couldn\'t read its answer: not found')), await words(page, '.wsp-main .bxc-wf-ap'));
  await page.evaluate(() => { window.__late = true; });
  await page.click('.wsp-main .bxc-wf-ap .bxc-err button');
  ok('…read again, it is there', await until(async () => (await words(page, '.wsp-main .bxc-wf-ap')).includes('The timeout is never cleared when the caller goes away')), await words(page, '.wsp-main .bxc-wf-ap'));
  await page.click('.wsp-main .bxc-wf-ag[data-agent="r104"] .bxc-wf-b');
  await page.click('.wsp-main .bxc-wf-ap[data-panel="r104"] [data-wf-steps]');
  ok('…its steps', await until(async () => (await words(page, '.wsp-main .bxc-wf-ap[data-panel="r104"] .bxc-children')).includes('go test ./internal/proxy')));
  ok('…no way to a conversation of its own: the dock shows sessions alone', !(await page.$('.wsp-main .bxc-wf-open')));
  await page.click('.wsp-main .bxc-wf-stop');
  ok('…Stop', await until(async () => (await calls(page, 'POST', /\/runs\/12\/cancel$/)).length === 1));
  const research = '.wsp-main .bxc-agent[data-ref="40"]';
  ok('research is a subagent\'s card', !!(await page.$(research)) && (await words(page, `${research} > summary`)).includes('Orders'), await words(page, research));
  await page.click(`${research} > summary`);
  ok('…opened: what it was asked, its steps, what it answered', await until(async () => { const t = await words(page, research); return t.includes('Where does Orders keep customer names?') && t.includes('In orders.db, table customers.') && t.includes('In orders.db.'); }), await words(page, research));
  ok('no page errors', errors.length === 0, errors.join(' | '));
  await ctx.close();
}

await browser.close();
done('workflow card');

// project-settle.mjs — a project's board and what follows a task's turn
// (D272, API-projects.md §Projects and tasks, "Settling a task") over projSeed() with
// tasks in each new state: "to settle" under Working while the coordinator
// decides (a chip of its own, never Needs you), blocked on a task (Working)
// or on you (Needs you) with what it waits on as a chip, a done answer task
// with its line of what it delivered, a task handed to you with what it
// needs; your own Done and Back to work; New task's "It delivers". With
// SHOTS_DIR set it also leaves screenshots of the board there.
//
//   node test/project-settle.mjs        (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { PROJ_STUB, projSeed, task } from './projects-stub.mjs';

const { ok, done } = checker();
const { needRows } = await import('../model/project-needs.js');

// GET /projects/{pid}/needs' rows for a task handed to you or blocked on you: red, with what it needs
const nr = needRows([
  { reason: 'handed', subRun: 0, run: { id: 105, title: 'Pick the API shape' }, project: { id: 7, n: 5 }, text: 'REST or RPC?', since: Date.now() - 60e3 },
  { reason: 'blocked', subRun: 0, run: { id: 106, title: 'Deploy the preview' }, project: { id: 7, n: 6 }, text: 'the API key', since: Date.now() - 120e3 },
]);
ok('Waiting for you: handed to you and blocked on you, red, in words', nr.length === 2 && nr.every((r) => r.tone === 'bad')
  && nr.find((r) => r.n === 5).words === 'was handed to you' && nr.find((r) => r.n === 6).words === 'is blocked on you' && nr[0].text && nr[0].run, JSON.stringify(nr));
const browser = await launch();
const SHOTS = process.env.SHOTS_DIR || '';

const tasks = [
  task(7, 1, { title: 'Investigate the flaky login test', column: 'working', state: 'to-settle', waitingFor: 'coordinator', runStatus: 'idle', deliver: 'answer',
    settle: { state: 'coord', note: 'its turn ended with its answer ready (it delivers an answer, no pull request)', by: 'platform' } }),
  task(7, 2, { title: 'Wire the API client', column: 'working', state: 'blocked-on', waitingFor: 'task', runStatus: 'idle', deliver: 'pr',
    blocked: { on: 'task', task: 3, why: 'it needs the endpoint #3 adds', by: 'coordinator' } }),
  task(7, 3, { title: 'Add the endpoint', column: 'working', state: 'working', deliver: 'pr' }),
  task(7, 4, { title: 'Clone, build and run the tests', column: 'done', state: 'done', phase: 'done', runStatus: 'idle', deliver: 'answer',
    settle: { state: 'done', note: 'make test passed: 412 tests in 3m10s; the recipe is in the wiki', by: 'coordinator' } }),
  task(7, 5, { title: 'Pick the API shape', column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'idle', deliver: 'answer',
    settle: { state: 'you', note: 'REST or RPC? It compared both; the choice is yours', by: 'coordinator' } }),
  task(7, 6, { title: 'Deploy the preview', column: 'needs-you', state: 'blocked-on', waitingFor: 'you', runStatus: 'idle', deliver: 'pr',
    blocked: { on: 'person', why: 'it needs the preview host\'s API key', by: 'coordinator' } }),
];
const seed = projSeed({ tasks: { 7: tasks, 8: [] } });
seed.runs = [{ id: 1, title: 'a chat', status: 'idle', parentId: 0, rootId: 1, activityMs: Date.now() },
  ...tasks.map((t) => ({ id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7, activityMs: Date.now() }))];
seed.views = Object.fromEntries(tasks.map((t) => [t.run, { run: { id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7 },
  project: { id: 7, name: 'Web', n: t.n, role: 'task' }, projectTask: t }]));

async function open(width = 1280) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 } });
  await serveTile(ctx);
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript(PROJ_STUB, seed);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()); });
  page.on('dialog', (d) => d.accept());
  await page.goto(`${ORIGIN}/#proj=7`);
  await page.waitForSelector('.pboard .ptask[data-n="1"]');
  return { page, errors };
}
const calls = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url))
  .map((c) => ({ url: c.url, body: c.body ? JSON.parse(c.body) : null })), [method, re]);
const waitCall = (page, method, re) => page.waitForFunction(([m, s]) => window.__calls.some((c) => c.method === m && new RegExp(s).test(c.url)), [method, re], { timeout: 5000 })
  .then(() => true, () => false);
const text = (page, sel) => page.$eval(sel, (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');

const { page, errors } = await open();
const cols = await page.$$eval('.pboard .pcol', (els) => els.map((e) => `${e.dataset.col}:${[...e.querySelectorAll('.ptask')].map((t) => t.dataset.n).join(',')}`));
ok('to settle and blocked on a task are Working; handed to you and blocked on you are Needs you; the done answer task Done',
  JSON.stringify(cols) === '["queued:","working:3,2,1","needs-you:6,5","pr:","done:4"]', JSON.stringify(cols));
if (SHOTS) await page.screenshot({ path: `${SHOTS}/board-settle.png`, fullPage: true });

// to settle: its own chip, its state never joined to what it waits for
ok('"to settle": a chip of its own while the coordinator decides', (await text(page, '.ptask[data-n="1"] .psettle')) === 'to settle'
  && /the coordinator decides/.test(await page.getAttribute('.ptask[data-n="1"] .psettle', 'data-tip')));
ok('…its state says its turn ended, with no "·"', (await text(page, '.ptask[data-n="1"] .ptst')) === 'its turn ended');
ok('…it delivers an answer: said', (await text(page, '.ptask[data-n="1"] .ptm')).includes('answer'));
// blocked
ok('blocked on #3: its state, and what it waits on a chip of its own (why in its tip)', (await text(page, '.ptask[data-n="2"] .ptst')) === 'blocked'
  && (await text(page, '.ptask[data-n="2"] .pblocked')) === 'on #3' && (await page.getAttribute('.ptask[data-n="2"] .pblocked', 'data-tip')) === 'Blocked on #3: it needs the endpoint #3 adds');
ok('blocked on you: in Needs you, its chip "on you"', (await text(page, '.ptask[data-n="6"] .pblocked')) === 'on you'
  && /API key/.test(await page.getAttribute('.ptask[data-n="6"] .pblocked', 'data-tip')));
// handed to you, done
ok('handed to you: what it needs, a line of its own', (await text(page, '.ptask[data-n="5"] .ptr.ptneeds')) === 'REST or RPC? It compared both; the choice is yours');
ok('the done answer task: its line of what it delivered', (await text(page, '.ptask[data-n="4"] .ptr')) === 'make test passed: 412 tests in 3m10s; the recipe is in the wiki');
ok('no new "·" on the cards', !(await page.$$eval('.ptask[data-n="1"] .psettle, .ptask .pblocked, .ptask .ptr', (els) => els.some((e) => e.textContent.includes('·')))));
// your own settling: Done from a rest, Back to work on a done one — never on a working task
ok('Done on the resting ones, Back to work on the done one, neither on a working task',
  !!(await page.$('.ptask[data-n="1"] [data-act="done"]')) && !!(await page.$('.ptask[data-n="2"] [data-act="done"]')) && !!(await page.$('.ptask[data-n="5"] [data-act="done"]'))
  && !!(await page.$('.ptask[data-n="4"] [data-act="open"]')) && !(await page.$('.ptask[data-n="3"] .pta')) && !(await page.$('.ptask[data-n="4"] [data-act="done"]')));
await page.click('.ptask[data-n="1"] [data-act="done"]');
ok('Done posts the settle', await waitCall(page, 'POST', '/runs/101/task/settle$'));
ok('…as done', JSON.stringify((await calls(page, 'POST', '/runs/101/task/settle$'))[0].body) === '{"state":"done"}');
ok('…and it moves to Done, its card not opened', await page.waitForSelector('.pcol[data-col="done"] .ptask[data-n="1"]', { timeout: 5000 }).then(() => true, () => false)
  && await page.evaluate(() => !/#c=101/.test(location.hash)));
if (SHOTS) await page.screenshot({ path: `${SHOTS}/board-settled.png`, fullPage: true });
await page.click('.ptask[data-n="4"] [data-act="open"]');
ok('Back to work posts open', await waitCall(page, 'POST', '/runs/104/task/settle$')
  && JSON.stringify((await calls(page, 'POST', '/runs/104/task/settle$'))[0].body) === '{"state":"open"}');
ok('…and opens its conversation, where your message starts its next turn', await page.waitForFunction(() => /#c=104/.test(location.hash), null, { timeout: 5000 })
  .then(() => true, () => false), await page.evaluate(() => location.hash));

// New task: what it delivers
await page.goto(`${ORIGIN}/#proj=7`);
await page.waitForSelector('#ptask-new');
await page.click('#ptask-new');
await page.waitForSelector('#ptask-form');
ok('New task: "It delivers", a pull request by default', (await page.$eval('#ptask-form select[data-f="deliver"]', (s) => s.value)) === 'pr');
await page.fill('#ptask-form textarea', 'Find why the login test flakes');
await page.selectOption('#ptask-form select[data-f="deliver"]', 'answer');
await page.click('#ptask-create');
ok('…its answer, sent as deliver', await waitCall(page, 'POST', '/projects/7/tasks$')
  && (await calls(page, 'POST', '/projects/7/tasks$'))[0].body.deliver === 'answer', JSON.stringify(await calls(page, 'POST', '/projects/7/tasks$')));

// a phone
const { page: ph, errors: e2 } = await open(390);
ok('a phone: the chips wrap, no horizontal scroll', await ph.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
if (SHOTS) await ph.screenshot({ path: `${SHOTS}/board-settle-phone.png`, fullPage: true });

ok('no page errors', errors.length === 0 && e2.length === 0, [...errors, ...e2].join(' | '));
await browser.close();
done('project settle');

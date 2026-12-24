// project-settle-bar.mjs — a task's settling outside its board (D272,
// API-projects.md §Projects and tasks, "Settling a task"): Needs you at home
// lists a task handed to you or blocked on you in its coordinator's (or the
// platform's) words and opens it; a task's own conversation says in its top
// bar how it is settled — "to settle", "blocked on #3", "done" with its line
// of what it delivered, "handed to you" with what it needs, "yours" for a
// rest that is yours unasked — each an element of its own, no "·", with your
// Done and Back to work there; and Back to work on a done task whose
// workspace was cleaned up is New task from it: its project's New task,
// filled in with the follow-up, its answer attached. With SHOTS_DIR set it
// also leaves screenshots of the top bars there.
//
//   node test/project-settle-bar.mjs        (needs playwright + a chromium build)
import { ORIGIN, STUB, serveTile, launch, checker } from './backend.mjs';
import { PROJ_STUB, projSeed, task } from './projects-stub.mjs';

const { ok, done } = checker();
const browser = await launch();
const SHOTS = process.env.SHOTS_DIR || '';

const tasks = [
  task(7, 1, { title: 'Investigate the flaky login test', column: 'working', state: 'to-settle', waitingFor: 'coordinator', runStatus: 'idle', deliver: 'answer',
    settle: { state: 'coord', note: 'its turn ended with its answer ready (it delivers an answer, no pull request)', by: 'platform' } }),
  task(7, 2, { title: 'Wire the API client', column: 'working', state: 'blocked-on', waitingFor: 'task', runStatus: 'idle',
    blocked: { on: 'task', task: 3, why: 'it needs the endpoint #3 adds', by: 'coordinator' } }),
  task(7, 4, { title: 'Clone, build and run the tests', column: 'done', state: 'done', phase: 'done', runStatus: 'idle', deliver: 'answer',
    settle: { state: 'done', note: 'make test passed: 412 tests in 3m10s', by: 'coordinator' } }),
  task(7, 5, { title: 'Pick the API shape', column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'idle', deliver: 'answer',
    settle: { state: 'you', note: 'REST or RPC? It compared both; the choice is yours', by: 'coordinator' } }),
  task(7, 6, { title: 'Deploy the preview', column: 'needs-you', state: 'blocked-on', waitingFor: 'you', runStatus: 'idle',
    blocked: { on: 'person', why: 'it needs the preview host\'s API key', by: 'coordinator' } }),
  task(7, 7, { title: 'Tidy the README', column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'idle',
    settle: { state: 'person', note: 'its turn ended with its answer ready — no coordinator settles it: yours', by: 'platform' } }),
  task(7, 9, { title: 'Find the slow query', column: 'done', state: 'done', phase: 'done', runStatus: 'idle', deliver: 'answer', ws: 'cleaned',
    settle: { state: 'done', note: 'the orders index is missing', by: 'coordinator' }, last: 'EXPLAIN shows a seq scan on orders; add an index on (customer_id).' }),
];
const seed = projSeed({ tasks: { 7: tasks, 8: [] } });
seed.runs = [{ id: 1, title: 'a chat', status: 'idle', parentId: 0, rootId: 1, activityMs: Date.now() },
  ...tasks.map((t) => ({ id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7, activityMs: Date.now() }))];
seed.views = Object.fromEntries(tasks.map((t) => [t.run, { run: { id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7 },
  project: { id: 7, name: 'Web', n: t.n, role: 'task' }, projectTask: t }]));
// GET /needs: the asks among them (a task that is merely yours, #7, is none)
const item = (t, reason, text, by, extra = {}) => ({ reason, subRun: 0, run: { id: t.run, title: t.title, origin: 'project' }, project: { id: 7, name: 'Web', n: t.n },
  text, by, since: Date.now() - 60e3, ...extra });
seed.needs = [
  item(tasks[3], 'handed', 'REST or RPC? It compared both; the choice is yours', 'coordinator'),
  item(tasks[4], 'blocked', 'it needs the preview host\'s API key', 'coordinator'),
  item({ run: 108, title: 'Bump the deps', n: 8 }, 'handed', 'the coordinator didn\'t settle it within 30 minutes: its turn ended with its answer ready — read it and settle it (Done, or write to it)', 'platform'),
];
seed.runs.push({ id: 108, title: 'Bump the deps', status: 'idle', parentId: 0, rootId: 108, origin: 'project', originId: 7, activityMs: Date.now() });

async function open(hash, width = 1280) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 } });
  await serveTile(ctx);
  await ctx.addInitScript(STUB, seed);
  await ctx.addInitScript(PROJ_STUB, seed);
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('console', (m) => { if (m.type() === 'error' && !/409/.test(m.text())) errors.push(m.text()); });
  page.on('dialog', (d) => d.accept());
  await page.goto(`${ORIGIN}/${hash}`);
  return { page, errors };
}
const calls = (page, method, re) => page.evaluate(([m, s]) => window.__calls.filter((c) => c.method === m && new RegExp(s).test(c.url))
  .map((c) => ({ url: c.url, body: c.body ? JSON.parse(c.body) : null })), [method, re]);
const waitCall = (page, method, re) => page.waitForFunction(([m, s]) => window.__calls.some((c) => c.method === m && new RegExp(s).test(c.url)), [method, re], { timeout: 5000 })
  .then(() => true, () => false);
const text = (page, sel) => page.$eval(sel, (e) => e.textContent.replace(/\s+/g, ' ').trim()).catch(() => '');
const chips = (page) => page.$$eval('#ptchips .pchip', (els) => els.map((e) => `${e.dataset.kind}:${e.textContent.replace(/\s+/g, ' ').trim()}`));
const errs = [];

// --- Needs you at home -------------------------------------------------------------------------
{
  const { page, errors } = await open('');
  await page.waitForSelector('.home .need');
  const rows = await page.$$eval('.home .need', (els) => els.map((e) => `${e.dataset.reason}:${e.dataset.r}:${e.querySelector('.when').textContent.trim()}`));
  ok('Needs you lists a task handed to you, in its coordinator\'s words', rows.includes('handed:105:handed to you: REST or RPC? It compared both; the choice is yours'), JSON.stringify(rows));
  ok('…one blocked on you, saying why', rows.includes('blocked:106:blocked on you: it needs the preview host\'s API key'), JSON.stringify(rows));
  ok('…one the platform handed over, in the platform\'s words', rows.some((r) => r.startsWith('handed:108:the coordinator didn\'t settle it within 30 minutes')), JSON.stringify(rows));
  ok('…and a task that is merely yours is no row', !rows.some((r) => r.includes(':107:')));
  await page.click('.home .need[data-r="105"]');
  ok('a row opens the task', await page.waitForFunction(() => /#c=105/.test(location.hash), null, { timeout: 5000 }).then(() => true, () => false));
  errs.push(...errors);
}

// --- a task's own top bar ------------------------------------------------------------------------
async function bar(n) {
  const { page, errors } = await open(`#c=${100 + n}`);
  await page.waitForSelector('#ptchips .pchip[data-kind="branch"]');
  errs.push(...errors);
  return page;
}
{
  const p1 = await bar(1);
  ok('to settle: a chip of its own', (await chips(p1)).includes('settle:to settle') && /the coordinator decides/.test(await p1.getAttribute('#ptchips .pchip[data-kind="settle"]', 'data-tip')));
  ok('…with your Done there', !!(await p1.$('#ptask-done')) && !(await p1.$('#ptask-open')));
  if (SHOTS) await p1.screenshot({ path: `${SHOTS}/bar-to-settle.png` });
  await p1.click('#ptask-done');
  ok('Done posts the settle as done', await waitCall(p1, 'POST', '/runs/101/task/settle$') && JSON.stringify((await calls(p1, 'POST', '/runs/101/task/settle$'))[0].body) === '{"state":"done"}');
  ok('…and the bar says done, with its line', await p1.waitForSelector('#ptchips .pchip[data-kind="done"]', { timeout: 5000 }).then(() => true, () => false)
    && !(await p1.$('#ptchips .pchip[data-kind="settle"]')));

  const p2 = await bar(2);
  ok('blocked on #3: said whole, why in its tip', (await chips(p2)).includes('blocked:blocked on #3')
    && (await p2.getAttribute('#ptchips .pchip[data-kind="blocked"]', 'data-tip')) === 'Blocked on #3: it needs the endpoint #3 adds');

  const p4 = await bar(4);
  ok('done: its chip, and the one line of what it delivered an element of its own', (await chips(p4)).includes('done:done')
    && (await text(p4, '#ptask-line[data-kind="result"]')) === 'make test passed: 412 tests in 3m10s');
  ok('…Back to work there, no Done', !!(await p4.$('#ptask-open')) && !(await p4.$('#ptask-done')));
  if (SHOTS) await p4.screenshot({ path: `${SHOTS}/bar-done.png` });
  await p4.click('#ptask-open');
  ok('Back to work posts open', await waitCall(p4, 'POST', '/runs/104/task/settle$') && JSON.stringify((await calls(p4, 'POST', '/runs/104/task/settle$'))[0].body) === '{"state":"open"}');
  ok('…and the bar says it is yours now', await p4.waitForSelector('#ptchips .pchip[data-kind="yours"]', { timeout: 5000 }).then(() => true, () => false));

  const p5 = await bar(5);
  ok('handed to you: its chip, what it needs a line of its own, your Done', (await chips(p5)).includes('handed:handed to you')
    && (await text(p5, '#ptask-line[data-kind="needs"]')) === 'REST or RPC? It compared both; the choice is yours' && !!(await p5.$('#ptask-done')));

  const p6 = await bar(6);
  ok('blocked on you', (await chips(p6)).includes('blocked:blocked on you') && /API key/.test(await p6.getAttribute('#ptchips .pchip[data-kind="blocked"]', 'data-tip')));

  const p7 = await bar(7);
  ok('a rest that is yours unasked: "yours", saying what is left to do', (await chips(p7)).includes('yours:yours')
    && /write to it, or mark it done/.test(await p7.getAttribute('#ptchips .pchip[data-kind="yours"]', 'data-tip')));

  for (const [n, pg] of [[1, p1], [2, p2], [4, p4], [5, p5], [6, p6], [7, p7]]) {
    ok(`#${n}: no "·" in the settling's elements`, !(await pg.$$eval('#ptchips .pchip:not([data-kind="branch"]), #ptask-line', (els) => els.some((e) => e.textContent.includes('·')))));
  }

  // its workspace cleaned up: New task from it, its answer attached
  const p9 = await bar(9);
  ok('a done task whose workspace is gone: New task from it, no Back to work', !!(await p9.$('#ptask-followup')) && !(await p9.$('#ptask-open')));
  await p9.click('#ptask-followup');
  ok('…asks the backend, which names the follow-up', await waitCall(p9, 'POST', '/runs/109/task/settle$'));
  ok('…its project opens with New task filled in', await p9.waitForSelector('#ptask-form', { timeout: 5000 }).then(() => true, () => false)
    && await p9.evaluate(() => /#proj=7/.test(location.hash)));
  const form = await p9.evaluate(() => ({ title: document.querySelector('#ptask-form input[aria-label="Title"]').value,
    text: document.querySelector('#ptask-form textarea').value, deliver: document.querySelector('#ptask-form select[data-f="deliver"]').value }));
  ok('…the follow-up\'s title, its answer and what it delivered attached, the same deliverable', form.title === 'Follow-up: Find the slow query'
    && form.text.includes('EXPLAIN shows a seq scan on orders') && form.text.includes('the orders index is missing') && form.deliver === 'answer', JSON.stringify(form));
  ok('…said what it is', /follow-up task/.test(await text(p9, '.pflash')));
  if (SHOTS) await p9.screenshot({ path: `${SHOTS}/followup-form.png`, fullPage: true });
  await p9.goto(`${ORIGIN}/#proj=7`);
  await p9.waitForSelector('.ptask[data-n="9"]');
  ok('the board\'s card too: New task from it, no Back to work', !!(await p9.$('.ptask[data-n="9"] [data-act="followup"]')) && !(await p9.$('.ptask[data-n="9"] [data-act="open"]')));
  ok('the board says a rest that is yours unasked "yours", not "needs you"', (await text(p9, '.ptask[data-n="7"] .ptst')) === 'yours');
}

// a phone: the bar fits
{
  const { page, errors } = await open('#c=105', 390);
  await page.waitForSelector('#ptchips .pchip[data-kind="handed"]');
  ok('a phone: no horizontal scroll with the settling in the bar', await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/bar-handed-phone.png` });
  errs.push(...errors);
}

ok('no page errors', errs.length === 0, errs.join(' | '));
await browser.close();
done('project settle bar');

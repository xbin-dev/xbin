// projects-full.mjs — a project as it is after some weeks of work, for the
// app's pictures (native-projects-shots.mjs) and its tree tests: what needs
// its person, pull requests in each state, tasks under way and in line, a
// long done part, a feed over days, a wiki, a change of several files, checks
// as they run. projects-stub.mjs has the smallest one that covers the routes;
// this one is a full screen. Everything hangs on `now` (ms), so that a
// picture is the same each time.
//
//   fullSeed(now, extra) → a seed of native-projects-stub.mjs; its answers of
//   the routes no other stub has are seed.routes
import { projSeed, repo, task as mkTask } from './projects-stub.mjs';
import { ev, overviewSeed, coordMsgs } from './projects-more-stub.mjs';

const MIN = 60e3, H = 3600e3, D = 86400e3;
export const LONG = 'Move the checkout\'s address form to the new validation rules and keep the old error texts';

const job = (id, name, st, now, o = {}) => ({ id, name, status: st === 'run' ? 'in_progress' : st === 'wait' ? 'queued' : 'completed', conclusion: st === 'ok' ? 'success' : st === 'bad' ? 'failure' : '',
  url: `https://github.com/acme/web/actions/runs/7001/job/${id}`, startedAt: st === 'wait' ? 0 : now - 4 * MIN, completedAt: ['ok', 'bad'].includes(st) ? now - 4 * MIN + (o.took || 70e3) : 0, runner: 'ubuntu-24.04', check: id, steps: o.steps || [] });
const step = (n, name, st, now, took = 4e3) => ({ n, name, status: st === 'run' ? 'in_progress' : st === 'wait' ? 'queued' : 'completed', conclusion: st === 'ok' ? 'success' : st === 'bad' ? 'failure' : '',
  startedAt: st === 'wait' ? 0 : now - 3 * MIN, completedAt: ['ok', 'bad'].includes(st) ? now - 3 * MIN + took : 0 });

/** ciOf(root, now, how, pr): a task's CI (GET /runs/{id}/ci): run | ok | bad. */
export function ciOf(root, now, how = 'run', pr = 58) {
  const bad = how === 'bad', ok = how === 'ok';
  const jobs = [job('1', 'lint', 'ok', now, { took: 21e3 }), job('2', 'unit tests (node 22)', ok ? 'ok' : bad ? 'bad' : 'run', now, { took: 131e3, steps: [
    step(1, 'Set up job', 'ok', now), step(2, 'npm ci', 'ok', now, 31e3), step(3, 'npm test -- --coverage', ok ? 'ok' : bad ? 'bad' : 'run', now, 92e3), step(4, 'Upload the coverage report', ok ? 'ok' : 'wait', now)] }),
  job('3', 'browser tests (webkit)', ok ? 'ok' : bad ? 'ok' : 'run', now, { took: 204e3, steps: [step(1, 'Set up job', 'ok', now), step(2, 'npx playwright test --project=webkit', ok || bad ? 'ok' : 'run', now, 180e3)] }),
  job('4', 'build', ok || bad ? 'ok' : 'wait', now, { took: 48e3 }), job('5', 'size limit', ok || bad ? 'ok' : 'wait', now, { took: 9e3 })];
  const done = jobs.filter((j) => j.status === 'completed').length, failed = jobs.filter((j) => j.conclusion === 'failure').length;
  const state = failed ? 'failure' : done === jobs.length ? 'success' : 'pending';
  const checks = [...jobs.map((j) => ({ id: j.id, name: j.name, status: j.status, conclusion: j.conclusion, annotations: j.conclusion === 'failure' ? 2 : 0, job: j.id })),
    { id: '60', name: 'codecov/patch', app: 'codecov', status: ok || bad ? 'completed' : 'queued', conclusion: ok || bad ? 'success' : '', url: 'https://github.com/acme/web/runs/60', title: '91% of the change is tested', annotations: 0, job: '' }];
  return { root, live: true, canWatch: true, canRerun: true,
    summary: { state, jobs: { total: 5, done, failed, running: jobs.filter((j) => j.status === 'in_progress').length, queued: jobs.filter((j) => j.status === 'queued').length }, current: state === 'pending' ? 'unit tests (node 22) › npm test' : '', startedAt: now - 4 * MIN, updatedAt: now - 10e3 },
    watches: [{ id: 4, source: 'task', run: root, scm: 'apps/scm-github', host: 'github.com', repo: 'acme/web', ref: 'xbin/k3x9qa/9-cart', pr, sha: '9fceb02d0ae598e95dc970b74767f19372d61af8', state, since: now - 5 * MIN, updatedMs: now - 10e3, fetchedMs: now - 10e3, outcome: '',
      urls: { pr: `https://github.com/acme/web/pull/${pr}`, branch: 'https://github.com/acme/web/tree/xbin/k3x9qa/9-cart' },
      checks: { sha: '9fceb02', state, counts: {}, workflowRuns: [{ id: '7001', name: 'CI', event: 'pull_request', status: state === 'pending' ? 'in_progress' : 'completed', conclusion: state === 'pending' ? '' : failed ? 'failure' : 'success',
        url: 'https://github.com/acme/web/actions/runs/7001', startedAt: now - 4 * MIN, updatedAt: now - 10e3, attempt: 1, jobs }], checks, statuses: [] } }] };
}

// the log and the notes of the job that failed
const LOG = [...Array.from({ length: 30 }, (_, i) => ` ✓ src/cart/${['total', 'voucher', 'line', 'store'][i % 4]}.test.ts (${3 + i} tests) ${12 + i * 3}ms`), '', ' FAIL  src/checkout/total.test.tsx > the total can be read on the dark page',
  'AssertionError: expected rgb(255, 255, 255) to have a contrast of 4.5 with rgb(196, 196, 196), got 1.7', '    at src/checkout/total.test.tsx:41:22', '', ' Tests  2 failed | 309 passed (311)', '##[error]Process completed with exit code 1.'].join('\n');
const NOTES = [{ path: 'src/checkout/total.test.tsx', startLine: 41, endLine: 41, level: 'failure', title: '', message: 'expected rgb(255, 255, 255) to have a contrast of 4.5 with rgb(196, 196, 196), got 1.7' }];
export const PATCH = `diff --git a/src/cart/total.ts b/src/cart/total.ts
index 3f1c2aa..8b0d1ce 100644
--- a/src/cart/total.ts
+++ b/src/cart/total.ts
@@ -12,9 +12,14 @@ export interface Line {
   quantity: number;
 }
 
-export function total(lines: Line[], discount = 0) {
-  return lines.reduce((sum, l) => sum + l.price * l.quantity, 0) - discount;
+/** What the person pays: in cents, never below nothing. */
+export function total(lines: Line[], discount = 0): number {
+  const gross = lines.reduce((sum, l) => sum + Math.round(l.price * 100) * l.quantity, 0);
+  return Math.max(0, gross - Math.round(discount * 100));
 }
 
 export function count(lines: Line[]) {
   return lines.reduce((n, l) => n + l.quantity, 0);
@@ -48,7 +53,7 @@ function applyVoucher(cart: Cart, code: string) {
   const voucher = vouchers.get(code.trim().toUpperCase());
   if (!voucher) return { ...cart, error: 'This voucher does not exist' };
-  if (voucher.until < Date.now()) return { ...cart, error: 'This voucher has ended' };
+  if (voucher.until < now()) return { ...cart, error: \`This voucher ended on \${formatDay(voucher.until, cart.locale)}, before this order was started\` };
   return { ...cart, voucher, error: '' };
 }
`;
export const CHANGES = { count: 6, add: 143, del: 38, repos: [{ slug: 'web', repo: 'acme/web', base: 'main', branch: 'xbin/k3x9qa/9-cart', files: [
  { path: 'src/cart/total.ts', status: 'modified', add: 7, del: 3 }, { path: 'src/cart/total.test.ts', status: 'added', add: 88, del: 0 },
  { path: 'src/checkout/steps/address/AddressFormValidationMessages.tsx', status: 'modified', add: 31, del: 22 }, { path: 'src/money.ts', from: 'src/util/money.ts', status: 'renamed', add: 4, del: 4 },
  { path: 'docs/cart.md', status: 'modified', add: 13, del: 9 }, { path: 'assets/voucher.png', status: 'added', add: 0, del: 0, binary: true }] }] };

export const WIKI_INDEX = `# Start here

What we know of this shop's code. Start with [[architecture]]; to run it, [[build-and-test]].

- **Money** is in cents everywhere: [[money]]
- The release goes out on Tuesdays: [[release]]
- Known flaky tests: [[flaky-tests]]

| Command | Takes |
|---|---|
| \`npm ci\` | 31 s |
| \`npm test\` | 1 min 32 s |

The address form has two sets of rules until task 14 is merged; read [[architecture]] before you change either.

## All of it

- [[architecture]]
- [[build-and-test]]
`;
const page = (slug, title, now, o = {}) => ({ slug, title, version: 4, size: 2100, updatedBy: 'task #6', updatedMs: now - 5 * H, reads: 21, ...o });

export function fullSeed(now, extra = {}) {
  const base = projSeed();
  const by = 'alice';
  const T = (n, title, o = {}) => mkTask(7, n, { title, updatedMs: now - (o.ago || 0), createdMs: now - (o.ago || 0) - 2 * H, createdBy: by, ...o });
  const pr = (number, o = {}) => [{ repo: 'acme/web', number, url: `https://github.com/acme/web/pull/${number}`, state: 'open', draft: false, headSha: 'abc', checks: 'none', ...o }];
  const done = ['Keep the cart between two visits', 'Read the shipping rates from the API', 'Bump the build to node 22', 'Say why a voucher was refused', 'Faster product pages', 'Drop the old analytics script', 'Fix the broken image on /about', 'Clone, build and run the tests'];
  const tasks = [
    T(19, 'Which address provider', { column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'waiting_input', ago: 4 * MIN }),
    T(17, 'Clean up the staging database', { column: 'needs-you', state: 'needs-you', waitingFor: 'you', runStatus: 'waiting_input', engine: 'harness', harness: 'claude', ago: 11 * MIN }),
    T(12, 'Report on the slow search', { column: 'needs-you', state: 'needs-you', runStatus: 'idle', deliver: 'answer', settle: { state: 'you', note: 'It found two causes. Decide which one to fix first', by: 'coordinator', sinceMs: now - 50 * MIN }, ago: 50 * MIN,
      last: 'Two things make the search slow: the index has no prefix…' }),
    T(9, 'Prices in cents, everywhere', { column: 'pr', state: 'ci-passed', phase: 'pr', runStatus: 'idle', engine: 'harness', harness: 'claude', prs: pr(58), ci: { state: 'success', jobs: { total: 5, done: 5, failed: 0 } }, change: { files: 6, add: 143, del: 38 }, ago: 26 * MIN,
      last: 'Prices are whole cents from the API to the page. The rounding fault in the voucher is gone, and `total` has tests for it.' }),
    T(14, LONG, { column: 'pr', state: 'ci', phase: 'pr', runStatus: 'idle', prs: pr(61), ci: { state: 'pending', jobs: { total: 5, done: 1, failed: 0 }, current: 'unit tests (node 22) › npm test' }, change: { files: 14, add: 402, del: 377 }, ago: 3 * MIN, last: 'The form uses the new rules; the old error texts are kept word for word.' }),
    T(11, 'Dark mode for the checkout', { column: 'pr', state: 'ci-failed', phase: 'pr', runStatus: 'idle', prs: pr(60), ci: { state: 'failure', jobs: { total: 5, done: 5, failed: 1 } }, change: { files: 9, add: 211, del: 40 }, ago: 2 * H, last: 'Colours come from the tokens now.' }),
    T(20, 'Retry a payment that timed out', { engine: 'harness', harness: 'codex', now: 'npm test -- payment', ago: 20e3 }),
    T(18, 'Sign in with a passkey', { size: 'big', now: 'reading src/auth/session.ts', ago: 90e3 }),
    T(16, 'Turn the flaky upload test into a sure one', { state: 'preparing', ws: 'preparing', runStatus: 'idle', step: 'running web\'s setup', ago: 2 * MIN }),
    T(21, 'Show the delivery day on the product page', { column: 'queued', state: 'queued', waitingFor: 'slot', ws: 'ready', runStatus: 'idle', place: 1, ago: 40 * MIN }),
    T(22, 'Translate the receipts', { column: 'queued', state: 'queued', waitingFor: 'slot', ws: 'pending', runStatus: 'idle', place: 2, ago: 38 * MIN }),
    T(23, 'Count what is in stock across warehouses', { column: 'queued', state: 'queued', waitingFor: 'slot', ws: 'pending', runStatus: 'idle', place: 3, ago: 31 * MIN }),
    ...done.map((title, i) => T(8 - i, title, { column: 'done', state: i % 3 ? 'merged' : 'done', phase: i % 3 ? 'merged' : 'done', runStatus: 'idle', ws: 'cleaned', settle: i % 3 ? undefined : { state: 'done', note: 'Answered in the task', by: 'platform' },
      prs: i % 3 ? pr(40 - i, { state: 'merged' }) : [], change: { files: 2 + i, add: 30 + 11 * i, del: 4 * i }, last: 'Done as asked.', ago: (i + 1) * 19 * H })),
  ];
  const web = { ...base.projects[0], name: 'Storefront', slug: 'storefront', repos: [repo('web'), repo('api')], updatedMs: now - 20e3, createdMs: now - 40 * D, workspace: { state: 'ready' } };
  const mk = (id, name, o = {}) => ({ ...web, id, uid: `u${id}`, name, slug: name.toLowerCase(), repos: [repo(name.toLowerCase())], ...o });
  const last = (id, n, title, kind, text, ago) => ({ id, n, title, kind, text, ms: now - ago, created: now - ago });
  const projects = [{ ...web, last: last(41, 14, LONG, 'pr.opened', 'opened PR #61 on acme/web', 3 * MIN) },
    mk(11, 'Docs site', { last: last(12, 4, 'Search in the docs', 'pr.ready', '', 2 * H), updatedMs: now - 2 * H }), mk(12, 'Warehouse API', { last: last(30, 9, 'Count the pallets', 'merged', 'merged PR #18', 26 * H), updatedMs: now - 26 * H }),
    mk(13, 'iPhone app', { last: last(8, 2, 'Widgets', 'task.state', '', 3 * D), updatedMs: now - 3 * D, kind: 'membership', teamRef: 9 }), mk(14, 'Old shop', { state: 'archived', updatedMs: now - 90 * D })];
  const view = (t) => ({ access: 'owner', run: { id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7, task: { first: { seq: 1, text: `do ${t.title}`, from: 'alice', at: (now - 3 * H) / 1000 }, count: 1 }, pendingState: {} },
    project: { id: 7, name: 'Storefront', n: t.n, role: 'task' }, projectTask: t, messages: [{ id: 1, runId: t.run, seq: 1, role: 'user', content: t.title, created: (now - 3 * H) / 1000, sender: 'alice' }, { id: 2, runId: t.run, seq: 2, role: 'assistant', content: t.last || 'On it.', created: (now - H) / 1000 }] });
  const E = (id, kind, n, body, ago, more = {}) => ({ ...ev(id, 7, kind, n, body, more), created: now - ago });
  const events = { 7: [
    E(31, 'merged', 8, { text: 'merged PR #40 on acme/web', url: 'https://github.com/acme/web/pull/40' }, 27 * H), E(32, 'task.created', 9, { text: 'Prices in cents, everywhere', by: 'alice' }, 26 * H),
    E(33, 'comment', 11, { text: 'The contrast of the total is still too low on the dark page', by: 'bob', url: 'https://github.com/acme/web/pull/60' }, 5 * H), E(34, 'ci.failed', 11, { text: 'unit tests (node 22) failed: 2 of 311', url: 'https://github.com/acme/web/actions/runs/7' }, 2 * H, { wake: true }),
    E(35, 'task.created', 21, { text: 'Show the delivery day on the product page', by: 'coordinator' }, 40 * MIN), E(36, 'issue', 0, { text: 'acme/web#88: Voucher says it ended a day early' }, 35 * MIN, { wake: true }),
    E(37, 'pr.ready', 9, { text: 'PR #58: all 5 checks passed', url: 'https://github.com/acme/web/pull/58' }, 26 * MIN), E(38, 'task.state', 17, { text: 'waits for an approval' }, 11 * MIN), E(39, 'task.state', 19, { text: 'asks which address provider to use' }, 4 * MIN),
    E(41, 'pr.opened', 14, { text: 'opened PR #61 on acme/web', url: 'https://github.com/acme/web/pull/61' }, 3 * MIN)] };
  const need = (n, reason, text, ago, o = {}) => { const t = tasks.find((x) => x.n === n); return { run: { id: t.run, title: t.title, status: 'waiting_input', activityMs: now - ago, ...(o.ps ? { pendingState: o.ps } : {}) }, reason, subRun: t.run, project: { id: 7, name: 'Storefront', n }, text, since: now - ago, ...o }; };
  const needs = [need(19, 'question', 'Loqate finds every address in the EU for 4 cents a look-up; the free one misses new houses. Which one?', 4 * MIN), need(17, 'action', 'psql staging -c "delete from carts where updated_at < now() - interval \'90 days\'"', 11 * MIN, { harness: { provider: 'claude', name: 'Claude Code' }, ps: { kind: 'approval', park: 'p1', harness: { provider: 'claude', tool: { command: 'psql staging -c "delete from carts where updated_at < now() - interval \'90 days\'"' }, options: [{ optionId: 'yes', kind: 'allow_once', name: 'Allow once' }, { optionId: 'no', kind: 'reject_once', name: 'Deny' }] } } }),
    need(12, 'handed', 'It found two causes. Decide which one to fix first', 50 * MIN, { by: 'coordinator' })];
  const real = Date.now;
  Date.now = () => now;
  let ov;
  try { ov = overviewSeed(7, 'day'); } finally { Date.now = real; }
  const wiki = [page('index', 'Start here', now, { version: 9 }), page('architecture', 'Architecture', now, { size: 8200, reads: 64 }), page('build-and-test', 'Build and test', now, { updatedBy: 'task #1', updatedMs: now - 3 * D }), page('money', 'Money', now, { updatedBy: 'alice', updatedMs: now - 26 * MIN }),
    page('release', 'Release', now, { updatedMs: now - 9 * D }), page('flaky-tests', 'Flaky tests', now, { updatedMs: now - 20 * H })];
  const wp = (slug, title, body, o = {}) => ({ ...page(slug, title, now, o), body, sources: [] });
  const wpr = (...a) => ({ page: wp(...a) });
  const runOf = (n) => tasks.find((t) => t.n === n).run;
  const views = Object.fromEntries(tasks.map((t) => [t.run, view(t)]));
  for (const n of needs) { // what each waits for is in its conversation too
    const v = views[n.run.id];
    if (n.pendingState || n.ps) v.run = { ...v.run, pendingState: n.pendingState || n.ps };
    else v.messages = v.messages.map((m, i, a) => (i === a.length - 1 && m.role === 'assistant' ? { ...m, content: n.text } : m));
  }
  return { ...base, runs: [base.runs[0], ...tasks.map((t) => ({ id: t.run, title: t.title, status: t.runStatus, parentId: 0, rootId: t.run, origin: 'project', originId: 7, activityMs: t.updatedMs }))],
    views, projects, tasks: { 7: tasks, 11: [mkTask(11, 1, { run: 401, column: 'pr', state: 'ci-passed', prs: pr(3) })], 12: [mkTask(12, 1, { run: 402 }), mkTask(12, 2, { run: 403 })], 13: [], 14: [] },
    events, needs, overview: { 7: ov }, coordinator: { 7: { status: 'idle', messages: coordMsgs(900, [['user', 'Get the cart ready for the sale on Monday.'], ['assistant', 'Three tasks are left for the sale: the vouchers, the address form and the delivery day. The first two are up as pull requests.']]) } },
    status: { ...base.status, 7: { ...base.status[7], slots: { used: 3, max: 3 } } }, prRoute: true,
    routes: [['GET', '/projects/7/needs$', { items: needs }], ['GET', '/projects/7/wiki(\\?.*)?$', { pages: wiki, stats: { pages: 6, bytes: 21400, reads: 181, readers: 40, revisions: 31, dreams: 9, dreamTokens: 410000 } }],
      ['GET', '/projects/7/wiki/index(\\?.*)?$', wpr('index', 'Start here', WIKI_INDEX, { version: 9 })], ['GET', '/projects/7/wiki/architecture(\\?.*)?$', wpr('architecture', 'Architecture', '# Architecture\n\nThe page is drawn on the server. See [[money]].')],
      ['GET', `/runs/${runOf(9)}/ci(\\?.*)?$`, ciOf(runOf(9), now, 'ok', 58)], ['GET', `/runs/${runOf(14)}/ci(\\?.*)?$`, ciOf(runOf(14), now, 'run', 61)], ['GET', `/runs/${runOf(11)}/ci(\\?.*)?$`, ciOf(runOf(11), now, 'bad', 60)],
      ['GET', '/ci/jobs/2/log', { text: LOG, bytes: LOG.length, from: 0, complete: true, truncated: true, url: '' }], ['GET', '/ci/checks/2/annotations', { items: NOTES, next: '' }],
      ['GET', '/runs/\\d+/task/changes$', CHANGES], ['GET', '/runs/\\d+/task/changes/web\\?', { path: 'src/cart/total.ts', status: 'modified', patch: PATCH }],
      ['GET', '/runs/\\d+/asks$', { asks: [{ id: 1, seq: 1, text: 'Prices come from the API as decimals and are added up as floats. Make them whole cents everywhere, from the API to the page.\n\nThe voucher\'s discount is rounded the wrong way today: a test for that first.', from: 'alice', at: (now - 26 * H) / 1000, live: true }] }],
      ['POST', '/projects/7/tasks/order$', { items: [22, 21, 23] }], ['POST', '/runs/\\d+/message$', { queued: false }]],
    ...extra };
}

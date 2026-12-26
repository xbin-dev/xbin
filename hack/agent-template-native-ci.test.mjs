// hack/agent-template-native-ci.test.mjs — CI in the conversation in the
// native view (builtin-templates/agent/native/ci.js; API.md §CI in the
// conversation), run through hack/xbn/node.mjs over kidsSeed()'s #25 with
// CI (test/ci-stub.mjs ciRoutes): the Coding agents toolbar button carrying
// CI's badge, its row on that screen, the Checks screen behind it (what
// failed first, what runs with its step, what passed; Watch CI for…), the
// coding agent card's CI words, a job (its steps; a running one's "ready when
// it finishes" and Open live log; a finished one's log as code, searched), a
// check's notes, outcome cards, Watch CI for…, and a project task's CI words
// (ext.card). The list itself, pure: agent-template-project-rows.test.mjs. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { BEFORE as PHONE } from './agent-template-native-caps.mjs'; // an app from before a turn folds (D425): what it draws stays; today's is agent-template-native-turns.test.mjs
import { installHooks } from './xbn/hooks.mjs';

const TPL = new URL('../builtin-templates/agent/', import.meta.url);
const { kidsSeed, NOW } = await import(new URL('test/harness-fixtures.mjs', TPL));
const { ciRoutes, ciView } = await import(new URL('test/ci-stub.mjs', TPL));

function ciSeed(opts = {}) {
  const s = kidsSeed();
  const v = ciView(25, { run: 26, ...opts });
  s.views[25].ci = { summary: v.summary, canWatch: true };
  s.routes = [...(s.routes || []), ...ciRoutes(25, { run: 26, ...opts })];
  return s;
}

async function run(steps, seed = ciSeed()) {
  const r = await runNative({ caps: PHONE, entry: new URL('native.js', TPL).pathname,
    data: { now: NOW, self: 'apps/agent', setup: new URL('test/native-stub.mjs', TPL).pathname, seed, calls: { open: null } },
    steps, state: { hash: 'c=25' } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v))
    && (q.has == null || JSON.stringify(n.p || {}).includes(q.has));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const topScreen = (tree) => { const nav = find(tree, { t: 'nav' }); return nav.c[nav.c.length - 1]; };
const BOARD = { t: 'screen', p: { title: 'Coding agents' } };
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const CI_ROW = { tap: { t: 'row', in: { t: 'section', p: { title: 'CI' } } } };
const CHECKS = { t: 'screen', p: { title: 'Checks' } };
const barBtn = { t: 'button', has: 'waiting for you, CI failed' };

test('native CI: the toolbar badge, the Coding agents screen\'s CI section, the child\'s CI words', async () => {
  const r = await run([
    { wait: 50 },
    { snapshot: 'chat' },
    { tap: barBtn }, { wait: 50 },
    { snapshot: 'board' },
    CI_ROW, { wait: 50 }, { snapshot: 'checks' },
  ]);
  const chat = r.snapshots.chat.root;
  const bar = find(chat, barBtn);
  assert.match(bar.p.label, /^Coding agents \d+, 2 waiting for you, CI failed: codecov\/patch$/, 'CI\'s badge on the Coding agents button');
  assert.equal(called(r, 'GET', /\/runs\/25\/ci$/).length >= 1, true, 'read once when the conversation opens');
  const kid = find(chat, { t: 'toolcard', p: { title: 'Split the router' } });
  assert.ok(find(kid, { t: 'text', has: 'CI failed: CI failed on feature' }), 'the coding agent that pushed: its CI words');
  assert.equal(find(find(chat, { t: 'toolcard', p: { title: 'Write the changelog' } }), { t: 'text', has: 'CI failed' }), null, 'the others: none');
  const b = find(r.snapshots.board.root, BOARD);
  assert.deepEqual(all(b, { t: 'section' }).map((s) => s.p.title).at(-1), 'CI', 'after the coding agents');
  assert.deepEqual(all(find(b, { t: 'section', p: { title: 'CI' } }), { t: 'row' }).map((x) => [x.p.title, x.p.tone, x.p.live]), [['Failed: codecov/patch', 'danger', 'work']], 'one row, still going');
  const c = find(r.snapshots.checks.root, CHECKS);
  const rows = all(c, { t: 'row' }).map((x) => [x.p.title, x.p.subtitle || '', x.p.icon || '', x.p.tone || '', x.p.live || '']);
  assert.deepEqual(rows, [['acme/web#42', 'feature, pushed here', 'branch', '', ''], ['codecov/patch', '62% of diff hit (target 80%)', 'error', 'danger', ''], ['test (ubuntu)', 'go test ./..., step 2 of 3', 'clock', 'accent', 'work'],
    ['build', 'Waits for a runner', 'circle', 'muted', ''], ['lint', '', 'check-circle', 'ok', ''], ['ci/jenkins', 'Build #12 passed', 'check-circle', 'ok', '']], 'a state: the row\'s icon and tone (D184)');
  assert.deepEqual(all(find(c, { t: 'row', p: { title: 'acme/web#42' } }), { t: 'button' }).map((x) => x.p.label), ['Open PR #42', 'Open the branch', 'Stop watching']);
  assert.equal(find(c, { t: 'button', p: { label: 'Run the failed ones again' } }), null, 'a run still going: not again');
  assert.ok(find(c, { t: 'button', p: { label: 'Watch CI for…' } }));
  assert.equal(called(r, 'GET', /\/runs\/25\/ci\?fresh=1$/).length, 1, 'the screen shown: a fresh read (live)');
});

test('native CI: back to the list stops the live reads the Coding agents screen started', async () => {
  const r = await run([
    { wait: 50 },
    { tap: barBtn }, { wait: 50 },
    { wait: 16000 },
    { snapshot: 'live' },
    { event: [{ t: 'nav' }, 'pop', { depth: 1 }] }, { wait: 50 },
    { snapshot: 'home' },
    { wait: 61000 },
  ]);
  const fresh = () => called(r, 'GET', /\/runs\/25\/ci\?fresh=1$/).length;
  assert.ok(fresh() >= 2, `live while the screen is shown: ${fresh()}`);
  assert.equal(find(r.snapshots.home, BOARD), null, 'on the list');
  assert.ok(fresh() <= 3, `no fresh reads in a minute on the list (every 15 s, they'd be 6 or more): ${fresh()}`);
});

test('native CI: following a log stops when a read fails, as on the web', async () => {
  const LOG = '/runs/25/ci/jobs/88001/log\\?';
  const r = await run([
    { call: ['route', 'GET', LOG, { text: 'step 1\n', bytes: 7, from: 0, complete: false, truncated: false, url: '' }] },
    { wait: 50 }, { tap: barBtn }, { wait: 50 }, CI_ROW, { wait: 50 },
    { tap: { t: 'row', p: { title: 'test (ubuntu)' }, in: CHECKS } }, { wait: 50 },
    { tap: { t: 'button', p: { label: 'Follow' } } },
    { call: ['route', 'GET', LOG, { error: 'upstream down' }, 502] },
    { wait: 30000 },
    { snapshot: 'after' },
  ]);
  const follows = called(r, 'GET', /\/ci\/jobs\/88001\/log\?.*since=/).length;
  assert.equal(follows, 1, `one failed read, then no more: ${follows}`);
  assert.ok(find(topScreen(r.snapshots.after.root), { t: 'button', p: { label: 'Follow' } }), 'Follow is off again');
});

test('native CI: a running job (logs once it ends), then a finished one\'s log searched; annotations', async () => {
  const r = await run([
    { wait: 50 }, { tap: barBtn }, { wait: 50 }, CI_ROW, { wait: 50 },
    { tap: { t: 'row', p: { title: 'test (ubuntu)' }, in: CHECKS } }, { wait: 50 },
    { snapshot: 'job' },
    { tap: { t: 'row', p: { title: 'Open live log' } } }, { wait: 20 },
  ]);
  const job = topScreen(r.snapshots.job.root);
  assert.equal(job.p.title, 'test (ubuntu)');
  assert.deepEqual(all(find(job, { t: 'section', p: { title: 'Steps' } }), { t: 'row' }).map((x) => [x.p.title, x.p.icon || '']),
    [['go test ./...', 'clock'], ['upload', 'circle']], 'what is done is folded below');
  assert.equal(find(job, { t: 'section', p: { title: 'Done' } }).p.badge, '1');
  assert.ok(find(job, { t: 'text', p: { text: 'The log is ready when the job finishes.' } }));
  const opened = r.messages.filter((m) => m.op === 'call' && m.what === 'open').map((m) => m.args.url);
  assert.deepEqual(opened, ['https://github.com/acme/web/actions/runs/7001/job/88001'], 'Open live log: the app opens it');

  const done = await run([
    { wait: 50 }, { tap: barBtn }, { wait: 50 }, CI_ROW, { wait: 50 },
    { tap: { t: 'row', p: { title: 'test (ubuntu)' }, in: CHECKS } }, { wait: 50 },
    { snapshot: 'log' },
    { event: [{ t: 'section', p: { title: 'The end of the log' } }, 'more', {}] }, { wait: 20 }, { snapshot: 'whole' },
    { event: [{ t: 'screen', p: { title: 'test (ubuntu)' } }, 'search', { value: 'TestLogin' }] }, { wait: 20 },
    { snapshot: 'search' },
  ], ciSeed({ failed: true }));
  const lg = topScreen(done.snapshots.log.root);
  const code = find(find(lg, { t: 'section', p: { title: 'The end of the log' } }), { t: 'code' });
  assert.match(code.p.text, /--- FAIL: TestLogin/);
  assert.equal(code.p.text.split('\n').length, 40, 'its end: why it failed stands there');
  assert.equal(find(find(topScreen(done.snapshots.whole.root), { t: 'section', p: { title: 'Log' } }), { t: 'code' }).p.text.includes('ghs_A'), false, 'all of it, the token masked');
  assert.equal(find(lg, { t: 'button', p: { label: 'Follow' } }), null, 'a finished job: no Follow');
  const m = find(topScreen(done.snapshots.search.root), { t: 'section', p: { title: 'Matches', badge: '1' } });
  assert.match(find(m, { t: 'code' }).p.text, /^\d+: --- FAIL: TestLogin/);

  const notes = await run([
    { wait: 50 }, { tap: barBtn }, { wait: 50 },
    CI_ROW, { wait: 50 }, { tap: { t: 'row', p: { title: 'codecov/patch' }, in: CHECKS } }, { wait: 50 },
    { snapshot: 'notes' },
  ]);
  const ns = topScreen(notes.snapshots.notes.root);
  assert.equal(ns.p.title, 'codecov/patch');
  assert.deepEqual(all(ns, { t: 'row' }).map((x) => [x.p.title, x.p.subtitle, x.p.text, x.p.tone]), [['uncovered', 'auth/login.go:12', 'these lines are not covered', 'danger'], ['<img src=x onerror=alert(1)>', 'auth/session.go:3', undefined, 'warn']], 'verbatim text');
});

test('native CI: an outcome card (Open logs, Dismiss), Re-run failed, Watch CI for…', async () => {
  const r = await run([
    { wait: 50 },
    { snapshot: 'chat' },
    { tap: { t: 'button', p: { label: 'Dismiss' } } }, { wait: 50 },
    { snapshot: 'dismissed' },
    { tap: barBtn }, { wait: 50 },
    CI_ROW, { wait: 50 },
    { tap: { t: 'button', p: { label: 'Run the failed ones again' }, in: CHECKS } }, { wait: 50 },
    { tap: { t: 'button', p: { label: 'Watch CI for…' }, in: CHECKS } }, { wait: 20 },
    { input: [{ t: 'field', p: { label: 'Repo' } }, 'acme/web'] },
    { input: [{ t: 'field', p: { label: 'Branch or PR' } }, 'main'] }, { wait: 10 },
    { tap: { t: 'button', p: { label: 'Watch' } } }, { wait: 50 },
  ], ciSeed({ failed: true }));
  const card = find(r.snapshots.chat.root, { t: 'message', p: { role: 'system' } });
  assert.equal(card.p.text, 'CI failed on feature: test (ubuntu) › go test ./...');
  assert.deepEqual(all(card, { t: 'button' }).map((x) => x.p.label), ['Open logs', 'Dismiss']);
  assert.equal(find(r.snapshots.dismissed.root, { t: 'message', p: { role: 'system', text: card.p.text } }), null, 'dismissed');
  assert.equal(called(r, 'PUT', /\/prefs\/ci-dismissed$/).length, 1, 'kept in your prefs');
  assert.deepEqual(called(r, 'POST', /\/runs\/25\/ci\/rerun$/).map((c) => JSON.parse(c.body)), [{ watch: 4, runId: '7001', failedOnly: true }]);
  assert.deepEqual(called(r, 'POST', /\/runs\/25\/ci\/watch$/).map((c) => JSON.parse(c.body)), [{ repo: 'acme/web', ref: 'main' }]);
});

test('native CI: the project board\'s CI words (ext.card)', async () => {
  installHooks();
  const { ext } = await import(new URL('native/ext.js', TPL));
  await import(new URL('native/ci.js', TPL));
  assert.deepEqual(ext.card({ n: 1, ci: { state: 'failure', jobs: { total: 5, failed: 1 } } }), ['CI failed']);
  assert.deepEqual(ext.card({ n: 2, ci: { state: 'success', jobs: { total: 2 } } }), ['CI passed']);
  assert.equal(ext.card({ n: 3 }), null, 'no CI: no words');
});

// hack/agent-template-native-project-inbox.test.mjs — Projects in the app as
// a person uses them in a day (API-projects.md §Projects in the UI, "In the
// app"): the list with what waits and what is new; one project's tasks —
// answered, merged, sent back, settled, put in another order from their rows
// —, its feed, wiki and people; a task's own screen with its checks, its
// change file by file and its conversation; a new task, tasks from issues, a
// new project in three taps. Rendered in node over a full project
// (builtin-templates/agent/test/projects-full.mjs). What the rows say, pure:
// agent-template-project-rows.test.mjs. Settings, team projects, the
// conversation's cards: agent-template-native-projects.test.mjs. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE, BEFORE, FULL } from './agent-template-native-caps.mjs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const { projSeed, partitionSeed, task } = await import('../builtin-templates/agent/test/projects-stub.mjs');
const { moreSeed, teamSeed, ev, coordMsgs } = await import('../builtin-templates/agent/test/projects-more-stub.mjs');
const { fullSeed, LONG } = await import('../builtin-templates/agent/test/projects-full.mjs');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12), B = 2 ** 40;

const STORE = { t: 'screen', p: { title: 'Storefront' } };
async function run(seed, steps = [], hash = 'proj=7', caps = PHONE, state = hash ? { hash } : null) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-projects-stub.mjs', seed }, steps: [{ wait: 100 }, ...steps], state });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  r.asked = r.messages.filter((m) => m.op === 'call' || m.op === 'toast' || m.fn);
  return r;
}
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const top = (tree) => { const n = find(tree, { t: 'nav' }); return n.c[n.c.length - 1]; };
const titles = (tree) => find(tree, { t: 'nav' }).c.map((s) => s.p.title);
const row = (title) => ({ t: 'row', p: { title } });
const btn = (label, extra = {}) => ({ t: 'button', p: { label }, ...extra });
const inRow = (label, title) => btn(label, { in: row(title) });
const chip = (value) => ({ event: [{ t: 'picker', p: { style: 'chips' } }, 'change', { value }] });
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const bodies = (r, method, re) => called(r, method, re).map((c) => JSON.parse(c.body));
const parts = (screen) => all(screen, { t: 'section' }).filter((s) => (s.p || {}).title).map((s) => [s.p.title, s.p.badge]);
const lines = (screen, part) => all(find(screen, { t: 'section', p: { title: part } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]);
const labels = (n) => all(n, { t: 'button', in: { t: 'actions' } }).map((b) => b.p.label);
const ADDRESS = 'Which address provider', DB = 'Clean up the staging database', CENTS = 'Prices in cents, everywhere', DARK = 'Dark mode for the checkout', REPORT = 'Report on the slow search';

test('the list: what waits across projects first, answered there; a project says what waits, runs and last happened; a dot for news', async () => {
  const r = await run({ ...fullSeed(NOW), prefs: { 'project-seen': { 7: 41, 11: 11 } } }, [
    { snapshot: 'list' },
    { tap: inRow('Approve', DB) }, { wait: 60 },
    { event: [{ t: 'section', p: { title: 'Archived' } }, 'toggle', { collapsed: false }] }, { snapshot: 'archived' },
    { tap: row('Storefront') }, { wait: 60 }, { snapshot: 'open' },
  ], 'proj');
  const s = top(r.snapshots.list);
  assert.deepEqual(parts(s), [['Needs you', '3'], ['Projects', undefined], ['Team projects', undefined], ['Archived', undefined]]);
  const db = find(s, row(DB));
  assert.deepEqual([db.p.live, db.p.chips[0].text], ['needs', 'Storefront']);
  assert.match(db.p.subtitle, /^Run a command\n\$ psql staging -c "delete from carts/, 'all of what would run');
  assert.deepEqual(all(find(s, { t: 'section', p: { title: 'Projects' } }), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle, x.p.text, x.p.live, !!x.p.unread]), [
    ['Storefront', '3 need you, 3 working', `${LONG.slice(0, 79)}…: pull request opened`, 'needs', false], ['Docs site', 'Nothing at work', 'Search in the docs: checks passed', undefined, true], ['Warehouse API', '2 working', 'Count the pallets: merged', 'work', false]]);
  assert.equal(all(s, row('Old shop')).length, 0, 'the archived ones are folded');
  assert.equal(all(top(r.snapshots.archived), row('Old shop')).length, 1);
  assert.deepEqual(bodies(r, 'POST', /\/runs\/117\/approve$/).map((b) => [b.option, b.park]), [['yes', 'p1']], 'approved from the row, the ask it answers named');
  assert.deepEqual(titles(r.snapshots.open), ['Projects', 'Storefront']);
});

test('no projects yet: one button that makes one', async () => {
  const r = await run({ ...fullSeed(NOW), projects: [], needs: [] }, [{ snapshot: 's' }, { tap: btn('New project') }, { wait: 60 }, { snapshot: 'new' }], 'proj');
  assert.ok(find(top(r.snapshots.s), btn('New project', { in: { t: 'empty' } })));
  assert.equal(find(top(r.snapshots.s), { t: 'toolbar' }), null, 'said once');
  assert.equal(top(r.snapshots.new).p.title, 'New project');
});

test('a project: its tasks by what one does next, each with how it stands; done ones folded; a task opens where its next step is', async () => {
  const r = await run(fullSeed(NOW), [
    { snapshot: 'board' },
    { event: [{ t: 'section', p: { title: 'Done' } }, 'toggle', { collapsed: false }] }, { snapshot: 'done' },
    { tap: { ...row(ADDRESS), in: STORE } }, { wait: 80 }, { snapshot: 'chat' },
    { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 60 },
    { tap: row(CENTS) }, { wait: 80 }, { snapshot: 'task' },
  ]);
  const s = top(r.snapshots.board);
  assert.deepEqual([s.p.title, s.p.subtitle], ['Storefront', '3 of 3 at work']);
  assert.deepEqual(parts(s), [['Needs you', '3'], ['Pull requests', '3'], ['Working', '3'], ['Next', '3'], ['Done', '8']]);
  assert.deepEqual(lines(s, 'Needs you'), [[ADDRESS, '#19 Asks you'], [DB, '#17 Needs your approval'], [REPORT, '#12 Handed to you']], 'the newest first, as in the list of projects');
  assert.deepEqual(lines(s, 'Pull requests'), [[CENTS, '#9 Ready to merge, +143 −38 in 6 files'], [DARK, '#11 Checks failed, 1 of 5, +211 −40 in 9 files'], [LONG, '#14 Checks running, 1 of 5, +402 −377 in 14 files']]);
  assert.deepEqual(lines(s, 'Working').map((x) => x[1]), ['#20 Working', '#18 Working', '#16 Running web\'s setup']);
  assert.deepEqual(lines(s, 'Next').map((x) => x[1]), ['#21 1st in line', '#22 2nd in line', '#23 3rd in line']);
  assert.deepEqual(lines(s, 'Done'), [], 'folded');
  assert.equal(lines(top(r.snapshots.done), 'Done').length, 8);
  const co = find(s, row('Coordinator'));
  assert.match(co.p.subtitle, /^Three tasks are left for the sale/, 'the last thing it said');
  assert.equal(find(s, { t: 'composer' }).p.placeholder, 'Ask the coordinator');
  assert.deepEqual(titles(r.snapshots.chat), ['Projects', 'Storefront', ADDRESS], 'a question: its conversation, over the project');
  assert.deepEqual(titles(r.snapshots.task), ['Projects', 'Storefront', '#9'], 'a pull request: its own screen');
});

test('a tap on any task of the list opens something: what waits and what works its conversation, the rest its own screen', async () => {
  for (const [title, to] of [[ADDRESS, ADDRESS], [DB, DB], [REPORT, REPORT], ['Retry a payment that timed out', 'Retry a payment that timed out'], ['Turn the flaky upload test into a sure one', 'Turn the flaky upload test into a sure one'], [DARK, '#11'], ['Translate the receipts', '#22']]) {
    const r = await run(fullSeed(NOW), [{ tap: { ...row(title), in: STORE } }, { wait: 80 }, { snapshot: 's' }]); // (the same rows stand in the list of projects, under this screen)
    assert.deepEqual(titles(r.snapshots.s), ['Projects', 'Storefront', to]);
  }
});

test('from a row: an approval answered, a task settled with a way back, sent back in words, put first in line, stopped after a question', async () => {
  const r = await run(fullSeed(NOW), [
    { snapshot: 'board' },
    { tap: inRow('Deny', DB) }, { wait: 60 },
    { tap: inRow('Done', REPORT) }, { wait: 80 }, { snapshot: 'settled' },
    { tap: inRow('Send back', DARK) }, { wait: 20 }, { snapshot: 'write' },
    { tap: btn('Fix the failing checks.') }, { wait: 20 }, { tap: btn('Send') }, { wait: 60 }, { snapshot: 'sent' },
    { tap: inRow('First', 'Translate the receipts') }, { wait: 60 },
  ]);
  assert.deepEqual(labels(find(top(r.snapshots.board), row(CENTS))), ['Merge on GitHub', 'Send back', 'Stop', 'Details', 'Change', 'Conversation']);
  assert.equal(find(top(r.snapshots.board), inRow('Stop', CENTS)).p.confirm.destructive, true);
  assert.deepEqual(bodies(r, 'POST', /\/runs\/117\/approve$/).map((b) => b.approve), [false]);
  assert.deepEqual(bodies(r, 'POST', /\/runs\/112\/task\/settle$/), [{ state: 'done' }]);
  assert.ok(lines(top(r.snapshots.settled), 'Needs you').every((x) => x[0] !== REPORT), 'gone from what waits');
  const sheet = find(top(r.snapshots.write), { t: 'sheet', p: { title: 'To #11' } });
  assert.ok(find(sheet, { t: 'field' }).p.focus, 'the caret is in it');
  assert.equal(find(sheet, btn('Send')).p.disabled, true, 'nothing to send yet');
  assert.equal(bodies(r, 'POST', /\/runs\/111\/message$/)[0].text, 'Fix the failing checks.');
  assert.equal(find(top(r.snapshots.sent), { t: 'sheet', p: { title: 'To #11' } }), null);
  assert.deepEqual(bodies(r, 'POST', /\/projects\/7\/tasks\/order$/), [{ n: 22, before: 21 }]);
});

test('the line is dragged into another order; a row dropped elsewhere goes back', async () => {
  const seen = await run(fullSeed(NOW), [{ snapshot: 'board' }]);
  const wire = (title) => find(top(seen.snapshots.board), row(title)).k; // the app names rows by their wire keys
  const drop = (a, b) => ({ event: [{ t: 'list', p: { reorder: true } }, 'move', { key: wire(a), before: wire(b) }] });
  const r = await run(fullSeed(NOW), [drop('Count what is in stock across warehouses', 'Show the delivery day on the product page'), { wait: 40 }, { snapshot: 'moved' }, drop(LONG, CENTS), { wait: 40 }, { snapshot: 'back' }]);
  assert.deepEqual(bodies(r, 'POST', /\/tasks\/order$/), [{ n: 23, before: 21 }], 'a pull request has no place in the line');
  assert.deepEqual(lines(top(r.snapshots.moved), 'Next').map((x) => x[1]), ['#22 1st in line', '#21 2nd in line', '#23 3rd in line'], 'as the backend says the line is then');
  assert.deepEqual(lines(top(r.snapshots.back), 'Pull requests')[0][0], CENTS);
});

test('a task: what was asked, its checks as they run, its files, its conversation, the facts; Merge filled only when it can be', async () => {
  const r = await run(fullSeed(NOW), [
    { tap: row(CENTS) }, { wait: 120 }, { snapshot: 'ready' },
    { tap: { t: 'row', p: { title: '6 passed' } } }, { snapshot: 'passed' },
    { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 40 }, { tap: row(LONG) }, { wait: 120 }, { snapshot: 'running' },
    { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 40 }, { tap: row(DARK) }, { wait: 120 }, { snapshot: 'failed' }, { tap: btn('Run the failed ones again') }, { wait: 40 },
  ]);
  const s = top(r.snapshots.ready), foot = find(s, { t: 'toolbar', p: { place: 'bottom' } });
  assert.deepEqual([s.p.title, s.p.subtitle, find(s, { t: 'text' }).p.text], ['#9', 'Storefront', CENTS]);
  assert.deepEqual(all(foot, { t: 'button' }).map((b) => [b.p.label, b.p.style]), [['Send back', undefined], ['Merge on GitHub', 'filled']]);
  assert.deepEqual(parts(s), [['Asked', undefined], ['Checks', 'passed'], ['Change', '+143 −38 in 6 files'], ['Conversation', undefined], ['Facts', undefined]]);
  assert.match(find(find(s, { t: 'section', p: { title: 'Asked' } }), { t: 'text' }).p.text, /^Prices come from the API as decimals/);
  assert.deepEqual(lines(s, 'Checks'), [['6 passed', undefined]], 'green is one line');
  assert.equal(lines(top(r.snapshots.passed), 'Checks').length, 7);
  assert.deepEqual(lines(s, 'Change')[3], ['money.ts', 'renamed, src']);
  assert.ok(find(s, { t: 'row', p: { title: 'acme/web#58' } }), 'its pull request, a tap to it');
  const run2 = top(r.snapshots.running);
  assert.deepEqual(all(find(run2, { t: 'toolbar', p: { place: 'bottom' } }), { t: 'button' }).map((b) => b.p.label), ['Send back'], 'no Merge while its checks run');
  assert.deepEqual(lines(run2, 'Checks').slice(0, 2), [['unit tests (node 22)', 'npm test -- --coverage, step 3 of 4'], ['browser tests (webkit)', 'npx playwright test --project=webkit, step 2 of 2']]);
  assert.equal(find(run2, row('unit tests (node 22)')).p.live, 'work');
  const bad = top(r.snapshots.failed);
  assert.deepEqual(all(find(bad, { t: 'toolbar', p: { place: 'bottom' } }), { t: 'button' }).map((b) => [b.p.label, b.p.style]), [['Send back', 'filled']], 'failed: sending it back is the step');
  assert.equal(find(bad, btn('Run the failed ones again')).p.confirm.label, 'Run again');
  assert.deepEqual(bodies(r, 'POST', /\/runs\/111\/ci\/rerun$/), [{ watch: 4, runId: '7001', failedOnly: true }]);
});

test('a change is read file by file: a page each, its hunks numbered, the next at a swipe; a sleeping sandbox is woken only when asked', async () => {
  const r = await run(fullSeed(NOW), [
    { tap: row(CENTS) }, { wait: 120 }, { tap: row('total.ts') }, { wait: 80 }, { snapshot: 'page' },
    { event: [{ t: 'pager' }, 'change', { key: 'web:src/cart/total.test.ts' }] }, { wait: 40 }, { snapshot: 'next' },
    { tap: btn('All files') }, { snapshot: 'files' }, { tap: btn('Merge on GitHub', { in: { t: 'screen', p: { title: 'Change' } } }) },
  ]);
  const p = top(r.snapshots.page), d = all(p, { t: 'diff' });
  assert.deepEqual([p.p.title, p.p.subtitle, find(p, { t: 'text', p: { text: '1 of 6' } }) !== null], ['total.ts', 'src/cart', true]);
  assert.deepEqual([d[0].p.from, d[0].p.to, d[0].p.wrap, d[0].p.style], [12, 12, true, 'plain']);
  assert.ok(!/@@|^diff /m.test(d[0].p.patch), 'git\'s own lines are not on the page');
  assert.equal(top(r.snapshots.next).p.title, 'total.test.ts');
  assert.deepEqual([top(r.snapshots.files).p.title, all(top(r.snapshots.files), { t: 'row' }).length], ['Change', 6]);
  assert.equal(called(r, 'GET', /\/task\/changes\/web\?path=src%2Fcart%2Ftotal\.ts/).length, 1, 'a file\'s patch is read when its page shows');
  const asleep = fullSeed(NOW);
  asleep.routes = [['GET', '/runs/\\d+/task/changes\\?start=1$', { count: 0, repos: [] }], ['GET', '/runs/\\d+/task/changes$', { error: 'the task\'s sandbox is stopped', refusal: 'asleep' }, 409], ...asleep.routes.filter((x) => !/task\/changes\$/.test(x[1]))];
  const z = await run(asleep, [{ tap: row(CENTS) }, { wait: 120 }, { snapshot: 'asleep' }, { tap: btn('Show the change') }, { wait: 60 }, { snapshot: 'woken' }]);
  assert.equal(called(z, 'GET', /changes\?start=1$/).length, 1);
  assert.ok(find(top(z.snapshots.woken), { t: 'text', p: { text: 'Nothing changed yet' } }));
  const old = fullSeed(NOW);
  old.routes = [['GET', '/task/changes$', '404 page not found', 404], ...old.routes.filter((x) => !/task\/changes/.test(x[1]))];
  const o = await run(old, [{ tap: row(CENTS) }, { wait: 120 }, { snapshot: 's' }]);
  assert.ok(find(top(o.snapshots.s), row('The change on GitHub')), 'an older backend: where it can be read');
});

test('the feed: by day, what came since one last looked marked, and read by looking', async () => {
  const r = await run({ ...fullSeed(NOW), prefs: { 'project-seen': { 7: 37 } } }, [{ snapshot: 'tasks' }, chip('feed'), { wait: 60 }, { snapshot: 'feed' }, { wait: 1500 },
    { call: ['push', { type: 'project', run: 0, root: 0, data: { id: 7, change: 'event', n: 0 } }] }, { wait: 400 }, chip('tasks'), { wait: 20 }, { snapshot: 'after' }, chip('feed'), { tap: row(DARK) }, { wait: 60 }, { snapshot: 'task' }]);
  const badge = (tree) => find(top(tree), { t: 'picker', p: { style: 'chips' } }).p.options.find((o) => o.value === 'feed').badge;
  assert.equal(badge(r.snapshots.tasks), 'new');
  assert.equal(badge(r.snapshots.after), undefined);
  const f = top(r.snapshots.feed), rows = all(f, { t: 'row' });
  assert.deepEqual(rows.slice(0, 4).map((x) => [x.p.title, x.p.subtitle, !!x.p.unread]), [[LONG, '#14 Opened PR #61 on acme/web', true], [ADDRESS, '#19 Asks which address provider to use', true], [DB, '#17 Waits for an approval', true], [CENTS, '#9 Checks passed', false]]);
  assert.ok(all(f, { t: 'separator' }).length >= 2, 'a line before each day');
  assert.deepEqual(bodies(r, 'PUT', /\/prefs\/project-seen$/).at(-1)[7], 41);
  assert.deepEqual(called(r, 'GET', /\/projects\/7\/events\?/).map((c) => new URL(c.url, 'http://x').searchParams.get('since')), ['0', '41'], 'an event reads what is newer');
  assert.equal(top(r.snapshots.task).p.title, '#11');
});

test('the feed: text from the platform is text, links https alone; not read while the tasks show; more than five pages wait for a tap', async () => {
  const r = await run(moreSeed(), [chip('feed'), { wait: 60 }, { snapshot: 'feed' }]);
  const f = top(r.snapshots.feed), ci = all(f, { t: 'row' }).find((x) => x.p.subtitle === '#1 CI failed');
  assert.match(ci.p.text, /^test \(ubuntu\) failed <img src=x onerror="window.__pwned=1"> \*\*bold\*\*/);
  assert.equal(find(ci, btn('Open on GitHub')), null, 'a javascript: link is none');
  assert.ok(find(all(f, { t: 'row' }).find((x) => x.p.subtitle === '#1 Acme/web#42 opened'), btn('Open on GitHub')));
  assert.ok(!JSON.stringify(f).includes('‮'));
  const seed = moreSeed();
  seed.events = { 7: Array.from({ length: 1200 }, (_, i) => ev(i + 1, 7, 'note', 0, { text: `event ${i + 1}` })) };
  const m = await run(seed, [{ call: ['push', { type: 'project', run: 0, root: 0, data: { id: 7, change: 'event', n: 0 } }] }, { wait: 400 }, { snapshot: 'tasks' }, chip('feed'), { wait: 80 }, { tap: row('Read newer') }, { wait: 60 }, { snapshot: 'newer' }]);
  assert.deepEqual(called(m, 'GET', /\/projects\/7\/events\?/).map((c) => new URL(c.url, 'http://x').searchParams.get('since')), ['0', '200', '400', '600', '800', '1000']);
  assert.equal(all(top(m.snapshots.newer), { t: 'row' })[0].p.subtitle, 'Event 1200');
});

test('the wiki: pages to read, a link opens the page it names, a search', async () => {
  const s = fullSeed(NOW);
  s.routes.push(['GET', '/projects/7/wiki\\?q=cents$', { pages: [], hits: [{ slug: 'money', title: 'Money', version: 2, snippet: 'whole cents, never floats' }] }]);
  const r = await run(s, [chip('wiki'), { wait: 60 }, { snapshot: 'list' }, { event: [{ t: 'screen', p: { title: 'Storefront' } }, 'search', { value: 'cents' }] }, { wait: 400 }, { snapshot: 'hits' },
    { event: [{ t: 'screen', p: { title: 'Storefront' } }, 'search', { value: '' }] }, { wait: 400 }, { tap: row('Start here') }, { wait: 60 }, { snapshot: 'page' },
    { event: [{ t: 'markdown' }, 'link', { href: 'https://wiki.invalid/architecture' }] }, { wait: 60 }, { snapshot: 'linked' }]);
  assert.deepEqual(all(top(r.snapshots.list), { t: 'row' }).map((x) => x.p.title), ['Start here', 'Architecture', 'Build and test', 'Money', 'Release', 'Flaky tests']);
  assert.deepEqual(all(top(r.snapshots.hits), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]), [['Money', 'whole cents, never floats']]);
  const page = top(r.snapshots.page), md = find(page, { t: 'markdown' });
  assert.equal(page.p.title, 'Start here');
  assert.equal(md.p.selectable, true);
  assert.ok(!JSON.stringify(md).includes('[[a'), 'its links are links');
  assert.deepEqual(titles(r.snapshots.linked), ['Projects', 'Storefront', 'Start here', 'Architecture']);
});

test('the people: who takes part, added and removed with a way back; not there where a project can\'t be shared', async () => {
  const r = await run(projSeed(), [chip('team'), { wait: 60 }, { snapshot: 'team' }, { input: [{ t: 'field', p: { label: 'Name' } }, 'carol'] }, { wait: 20 }, { tap: btn('Add') }, { wait: 60 }, { tap: inRow('Remove', 'bob') }, { wait: 60 }, { snapshot: 'after' }]);
  assert.deepEqual(all(top(r.snapshots.team), { t: 'row' }).map((x) => [x.p.title, x.p.subtitle]), [['alice', 'Owner'], ['bob', 'Makes and steers tasks']]);
  assert.deepEqual(bodies(r, 'POST', /\/projects\/7\/members$/), [{ user: 'carol', role: 'participant' }]);
  assert.equal(called(r, 'DELETE', /\/projects\/7\/members\/bob$/).length, 1);
  assert.equal(find(top(r.snapshots.team), inRow('Remove', 'bob')).p.confirm, undefined, 'it can be taken back: not asked');
  const mine = await run({ ...partitionSeed(), partition: 'user:alice' }, [{ snapshot: 's' }], `proj=${B + 7}`);
  assert.deepEqual(find(top(mine.snapshots.s), { t: 'picker', p: { style: 'chips' } }).p.options.map((o) => o.label), ['Tasks', 'Feed', 'Wiki']);
});

test('a new task: words and Create; what it is preset to are menus; an unfinished one is not lost to a swipe', async () => {
  const r = await run(projSeed(), [
    { tap: btn('New task') }, { wait: 20 }, { snapshot: 'form' },
    { input: [{ t: 'field', p: { placeholder: 'What to do' } }, 'fix the flaky test'] }, { wait: 20 }, { snapshot: 'typed' },
    { event: [{ t: 'picker', p: { label: 'Where' } }, 'change', { value: 'big' }] }, { event: [{ t: 'picker', p: { label: 'It delivers' } }, 'change', { value: 'answer' }] },
    { event: [{ t: 'toggle', p: { label: 'acme/api' } }, 'change', { value: false }] }, { wait: 20 }, { snapshot: 'chosen' },
    { tap: btn('Create') }, { wait: 60 }, { snapshot: 'made' },
  ]);
  const form = find(top(r.snapshots.form), { t: 'sheet', p: { title: 'New task' } });
  assert.equal(form.p.detents, 'fit');
  assert.ok(find(form, { t: 'field' }).p.focus);
  assert.equal(find(form, btn('Create')).p.disabled, true);
  assert.deepEqual(all(form, { t: 'menu' }).map((m) => m.p.label), ['Built-in agent', 'A pull request', 'Shared sandbox', 'All repos']);
  assert.equal(find(top(r.snapshots.typed), { t: 'sheet', p: { title: 'New task' } }).p.hold, true);
  assert.deepEqual(all(find(top(r.snapshots.chosen), { t: 'sheet' }), { t: 'menu' }).map((m) => m.p.label), ['Built-in agent', 'An answer', 'Own sandbox', 'web']);
  assert.deepEqual(bodies(r, 'POST', /\/projects\/7\/tasks$/), [{ text: 'fix the flaky test', size: 'big', deliver: 'answer', repos: ['web'] }]);
  assert.equal(find(top(r.snapshots.made), { t: 'sheet', p: { title: 'New task' } }), null);
  assert.equal(top(r.snapshots.made).p.title, 'Web', 'where one was');
});

test('tasks from issues: picked, twenty at most, what they say plain; a refused one keeps the screen', async () => {
  const pick = (keys) => ({ event: [{ t: 'list', p: { selecting: true } }, 'select', { keys }] });
  const r = await run(projSeed(), [{ tap: btn('Tasks from issues') }, { wait: 60 }, { snapshot: 'issues' }, pick(['acme/web#11', 'acme/web#12', 'acme/web#13']), pick(['acme/web#11', 'acme/web#13']), { wait: 20 }, { snapshot: 'picked' }, { tap: btn('Make 2 tasks') }, { wait: 60 }, { snapshot: 'made' }]);
  const s = top(r.snapshots.issues), i = find(s, row('Login loops on Safari'));
  assert.deepEqual([i.p.subtitle, i.p.chips], ['#11', [{ text: 'bug' }]]);
  assert.match(i.p.text, /<img src=x onerror="window.__pwned=1"> \*\*bold\*\*/, 'as it came');
  assert.equal(find(s, { t: 'button', p: { role: 'primary' } }).p.disabled, true);
  assert.deepEqual([top(r.snapshots.picked).p.title, find(top(r.snapshots.picked), { t: 'list' }).p.selected.map((k) => k.slice(-11))], ['2 chosen', ['acme/web#11', 'acme/web#13']]);
  assert.deepEqual(bodies(r, 'POST', /\/tasks\/batch$/), [{ issues: [{ repo: 'acme/web', number: 11 }, { repo: 'acme/web', number: 13 }] }]);
  assert.match(find(top(r.snapshots.made), { t: 'notice', p: { tone: 'warn' } }).p.text, /acme\/web#13: that issue is locked/);
});

const MGR = { sbxManagers: [{ provider: 'apps/coding-sandbox', title: 'Coding sandboxes', ok: true, egress: ['none', 'internet'], images: [{ id: 'base', default: true }], sizes: [{ id: 's', default: true }, { id: 'l' }] }] };
test('a new project: a repo, then Create — everything else has a value; what else it is, one tap away', async () => {
  const pick = (keys) => ({ event: [{ t: 'list', p: { selecting: true } }, 'select', { keys }] });
  const r = await run(projSeed(MGR), [
    { tap: btn('New project') }, { wait: 80 }, { snapshot: 'new' },
    { event: [{ t: 'screen', p: { title: 'New project' } }, 'search', { value: 'we' }] }, { wait: 400 }, { snapshot: 'found' },
    pick(['acme/web']), { wait: 20 }, { snapshot: 'chosen' }, { tap: btn('Create') }, { wait: 80 }, { snapshot: 'made' },
  ], 'proj');
  const n = top(r.snapshots.new);
  assert.equal(find(n, btn('Create')).p.disabled, true, 'a repo first');
  assert.equal(find(n, row('acme/attic')).p.disabled, true, 'an archived one can\'t be worked in');
  assert.deepEqual(called(r, 'GET', /\/projects\/scm\/repos\?/).map((c) => new URL(c.url, 'http://x').searchParams.get('q')), [null, 'we'], 'searched once, after the last letter');
  const c = top(r.snapshots.chosen);
  assert.ok(find(c, { t: 'field', p: { label: 'Name', value: 'web' } }), 'named after it');
  assert.equal(find(c, { t: 'row', p: { icon: 'sliders' } }).p.title, 'A new sandbox (s), 3 tasks at once, starts with a build');
  const [body] = bodies(r, 'POST', /\/projects$/);
  assert.deepEqual([body.name, body.repos, body.sandbox.new, body.starter, body.policy.maxTasks], ['web', [{ repo: 'acme/web' }], { provider: 'apps/coding-sandbox', image: 'base', size: 's', egress: 'internet' }, { build: true, wiki: true }, 3]);
  assert.deepEqual(titles(r.snapshots.made), ['Projects', 'web']);
  // changed: the sandbox's size, more at once, a setup script, no starter
  const more = { t: 'screen', p: { title: 'Project' } };
  const x = await run(projSeed(MGR), [{ tap: btn('New project') }, { wait: 80 }, pick(['acme/web']), { wait: 20 }, { tap: { t: 'row', p: { icon: 'sliders' } } }, { wait: 20 }, { snapshot: 'more' },
    { event: [{ t: 'picker', p: { label: 'Size' }, in: more }, 'change', { value: 'l' }] }, { event: [{ t: 'stepper', in: more }, 'change', { value: 5 }] }, { input: [{ t: 'field', p: { placeholder: 'npm ci' } }, 'npm ci'] },
    { event: [{ t: 'toggle', p: { label: 'Clone, build and run the tests' } }, 'change', { value: false }] }, { event: [{ t: 'toggle', p: { label: 'Write the project wiki' } }, 'change', { value: false }] },
    { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 20 }, { tap: btn('Create') }, { wait: 80 }], 'proj');
  const [b2] = bodies(x, 'POST', /\/projects$/);
  assert.deepEqual([b2.sandbox.new.size, b2.policy.maxTasks, b2.repos, b2.starter], ['l', 5, [{ repo: 'acme/web', setup: 'npm ci' }], undefined]);
});

test('a team project\'s definition from one\'s own space: no sandbox and no starter to choose', async () => {
  const pick = { event: [{ t: 'list', p: { selecting: true } }, 'select', { keys: ['acme/web'] }] };
  const r = await run({ ...partitionSeed(), partition: 'user:alice' }, [{ tap: btn('New project') }, { wait: 80 }, pick, { wait: 20 }, { tap: { t: 'row', p: { icon: 'sliders' } } }, { wait: 20 },
    { event: { k: { t: 'picker', p: { style: 'segmented', value: 'mine' } }, type: 'change', payload: { value: 'team' } } }, { wait: 20 }, { snapshot: 'team' }], 'proj');
  assert.deepEqual(parts(top(r.snapshots.team)).map((x) => x[0]), ['How it works', 'Setup of acme/web']);
});

test('the coordinator: a message from the box at the foot, its row says what it does; none is made by looking', async () => {
  const said = coordMsgs(900, [['user', 'make tasks for the open bugs'], ['assistant', 'Made **3 tasks**: #9, #10 and #11.']]);
  const r = await run({ ...moreSeed(), coordinator: { 7: { status: 'running', messages: said } } }, [{ snapshot: 'busy' },
    { input: [{ t: 'composer' }, 'what failed?'] }, { event: [{ t: 'composer' }, 'send', { value: 'what failed?' }] }, { wait: 60 }, { snapshot: 'sent' },
    { call: ['push', { type: 'run', run: 900, root: 900, data: { id: 900, status: 'idle', parentId: 0, rootId: 900, origin: 'project', originId: 7 } }] }, { wait: 1100 }, { snapshot: 'idle' },
    { tap: row('Coordinator') }, { wait: 60 }, { snapshot: 'chat' }]);
  const co = (snap) => { const x = find(top(snap), row('Coordinator')); return [x.p.subtitle, x.p.text, x.p.live]; };
  assert.deepEqual(co(r.snapshots.busy), ['Working', 'Made 3 tasks: #9, #10 and #11.', 'agent']);
  assert.equal(find(top(r.snapshots.sent), { t: 'composer' }).p.value, '', 'sent: the box is empty again');
  assert.deepEqual(co(r.snapshots.idle), ['Made 3 tasks: #9, #10 and #11.', undefined, undefined]);
  assert.deepEqual(bodies(r, 'POST', /\/projects\/7\/coordinator$/), [{ text: 'what failed?' }, {}]);
  assert.match(top(r.snapshots.chat).p.subtitle, /Web's coordinator/);
  const none = await run(projSeed(), [{ snapshot: 's' }]);
  assert.equal(called(none, 'POST', /\/coordinator$/).length, 0);
  assert.equal(find(top(none.snapshots.s), row('Coordinator')).p.subtitle, undefined, 'nothing said yet, nothing explained');
});

test('a task\'s conversation: how it stands over it, the way to its own screen, Merge; its project behind the ⋯', async () => {
  const r = await run(fullSeed(NOW), [{ snapshot: 'ready' }, { event: [{ t: 'screen', p: { title: CENTS } }, 'title', {}] }, { wait: 20 }, { snapshot: 'details' }, { event: [{ t: 'sheet', p: { title: 'Details' } }, 'dismiss', {}] },
    { tap: { t: 'row', p: { title: 'Ready to merge' } } }, { wait: 80 }, { snapshot: 'task' }], 'c=109');
  const chat = top(r.snapshots.ready), line = find(chat, row('Ready to merge'));
  assert.match(chat.p.subtitle, /(^|, )Storefront #9(,|$)/);
  assert.deepEqual([line.p.tone, all(line, { t: 'button', in: { t: 'stack' } }).map((b) => b.p.label)], ['ok', ['Merge on GitHub', '+143 −38 in 6 files', 'Checks passed']]);
  const more = find(r.snapshots.details, { t: 'sheet', p: { title: 'Details' } });
  assert.ok(find(more, btn('Project Storefront')) && find(more, btn('Task details')));
  assert.equal(top(r.snapshots.task).p.title, '#9');
  const w = await run({ ...projSeed(), prRoute: true }, [{ wait: 40 }, { snapshot: 'w' }], 'c=102');
  assert.equal(find(top(w.snapshots.w), row('Working')), null, 'a task that only works: nothing the conversation doesn\'t say');
});

test('a done task whose workspace is gone goes on as a new one, its answer attached', async () => {
  const gone = task(7, 4, { title: 'Pick the API', column: 'done', state: 'done', phase: 'done', ws: 'cleaned', runStatus: 'idle', last: 'REST.', settle: { state: 'done', note: 'chose REST', by: 'coordinator' } });
  const open = { ...gone, n: 5, run: 105, title: 'Count it', ws: 'ready' };
  const r = await run(projSeed({ tasks: { 7: [gone, open], 8: [] } }), [{ event: [{ t: 'section', p: { title: 'Done' } }, 'toggle', { collapsed: false }] },
    { tap: inRow('New task from it', 'Pick the API') }, { wait: 60 }, { snapshot: 'form' }, { event: [{ t: 'sheet', p: { title: 'New task' } }, 'dismiss', {}] }, { wait: 20 },
    { tap: inRow('Back to work', 'Count it') }, { wait: 80 }, { snapshot: 'open' }]);
  const form = find(top(r.snapshots.form), { t: 'sheet', p: { title: 'New task' } });
  assert.equal(find(form, { t: 'field', p: { label: 'Title' } }).p.value, 'Follow-up: Pick the API');
  assert.match(find(form, { t: 'field', p: { kind: 'multiline' } }).p.value, /REST\.$/);
  assert.deepEqual(bodies(r, 'POST', /\/runs\/105\/task\/settle$/), [{ state: 'open' }]);
  assert.ok(find(top(r.snapshots.open), { t: 'sheet', p: { title: 'To #5' } }), 'opened again: what it should do is asked at once');
});

test('one\'s half of a team project re-reads its definition as it opens: the team\'s changes are first, to review', async () => {
  const seed = { ...teamSeed(), partition: 'user:alice' };
  const found = seed.pending[B + 20];
  seed.projects = seed.projects.map((p) => (p.id === B + 20 ? { ...p, defPending: '' } : p));
  seed.pending = { [B + 20]: { hash: '', accepted: found.accepted, pending: null } };
  seed.syncOnRead = { [B + 20]: found };
  const r = await run(seed, [{ snapshot: 'page' }], `proj=${B + 20}`);
  assert.equal(called(r, 'GET', new RegExp(`/memberships/${B + 20}/pending$`)).length, 1, 'read once as it opens');
  assert.equal(all(top(r.snapshots.page), { t: 'row' })[0].p.title, 'The team changed the project');
});

test('loading is grey rows in the place of rows; a read that failed says why and can be tried again', async () => {
  const r = await run(fullSeed(NOW), [{ call: ['hold', '/projects/7(/tasks.*)?$'] }, { tap: row('Storefront') }, { wait: 40 }, { snapshot: 'loading' }], 'proj');
  assert.ok(all(top(r.snapshots.loading), { t: 'skeleton', p: { kind: 'row' } }).length > 4);
  assert.equal(find(top(r.snapshots.loading), { t: 'progress' }), null);
  const f = await run(fullSeed(NOW), [{ call: ['route', 'GET', '/projects/7(/tasks.*)?$', { error: 'the agent is restarting' }, 503] }, { tap: row('Storefront') }, { wait: 60 }, { snapshot: 'failed' }], 'proj');
  assert.deepEqual(all(top(f.snapshots.failed), { t: 'notice' }).map((n) => [n.p.text, !!find(n, btn('Try again'))]), [['the agent is restarting', true]], 'said once');
  assert.equal(find(top(f.snapshots.failed), { t: 'empty' }), null, 'nothing read is not "no tasks"');
});

test('an app from before these controls draws the same screens with what it has', async () => {
  for (const [hash, steps] of [['proj', []], ['proj=7', []], ['proj=7', [{ tap: row(CENTS) }, { wait: 100 }]]]) await run(fullSeed(NOW), [...steps, { snapshot: 's' }], hash, BEFORE);
  await run(fullSeed(NOW), [{ snapshot: 's' }], 'proj=7', FULL);
});

test('a restart comes back to the page of a task\'s change it was on, back through the task and its project', async () => {
  const first = await run(fullSeed(NOW), [{ tap: row(CENTS) }, { wait: 60 }, { tap: row('total.ts') }, { wait: 60 }, { event: [{ t: 'pager' }, 'change', { key: 'web:src/money.ts' }] }, { wait: 60 }, { snapshot: 'was' }]);
  const kept = first.messages.filter((m) => m.op === 'state').at(-1).state;
  const again = await run(fullSeed(NOW), [{ wait: 100 }, { snapshot: 'is' }, { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }, { wait: 40 }, { snapshot: 'back' }], '', PHONE, kept);
  assert.deepEqual([top(first.snapshots.was).p.title, top(again.snapshots.is).p.title], ['money.ts', 'money.ts']);
  assert.equal(find(top(again.snapshots.is), { t: 'pager' }).p.selected, find(top(first.snapshots.was), { t: 'pager' }).p.selected);
  assert.equal(top(again.snapshots.back).p.title, '#9', 'the task it was opened from');
});

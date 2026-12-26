// hack/agent-template-native-projects.test.mjs — what a project has besides its
// day's work, in the agent template's native view (API-projects.md §Projects
// in the UI): the settings (status, the policy saved at its version, delete;
// Recreate sandbox: agent-template-native-resandbox.test.mjs), a task's
// conversation (the prep and sign-in cards, Retry), "Make this a project…",
// team projects (the team board, its seed, Work on this, the team's
// changes), what an app from before the four places keeps (Projects atop the
// conversations, D209) — and the model's words both views share
// (model/project-feed.js, project-team.js, project-upgrade.js). The day's
// work — the list, a project's tasks, a task, its change, the feed — is
// agent-template-native-project-inbox.test.mjs. Rendered in node with
// hack/xbn/node.mjs over the browser tests' stubs
// (test/native-projects-stub.mjs). Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE, BEFORE, place } from './agent-template-native-caps.mjs'; // the phone stack (rev-1 split): the tests walk its nav
import { installHooks } from './xbn/hooks.mjs';

installHooks(); // /vendor/<name> as xbind serves it: the kit the template's models import (web/<name>)
const { projSeed, partitionSeed, task } = await import('../builtin-templates/agent/test/projects-stub.mjs');
const { moreSeed, teamSeed, ev, coordMsgs, overviewSeed } = await import('../builtin-templates/agent/test/projects-more-stub.mjs');
const { feedWords, plain, httpsUrl, projectFeed, coordTail, coordState } = await import('../builtin-templates/agent/model/project-feed.js');
const { boardWords, boardColumns, securityDiff, projectTeam } = await import('../builtin-templates/agent/model/project-team.js');
const { upgradeOffer, candidateWords } = await import('../builtin-templates/agent/model/project-upgrade.js');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);
const B = 2 ** 40;

async function run(seed, steps = [], hash = '', caps = PHONE) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-projects-stub.mjs', seed },
    steps: [{ wait: 60 }, ...steps], state: hash ? { hash } : null });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
// an app from before a turn folds (D425) draws what it drew; today's conversation is agent-template-native-turns.test.mjs
const before = (seed, steps, hash) => run(seed, steps, hash, BEFORE);

// all/find: nodes of a tree by type and props (a subset, compared as JSON),
// optionally inside an ancestor that matches `in`.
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
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const bodies = (r, method, re) => called(r, method, re).map((c) => JSON.parse(c.body));
const nav = (tree) => find(tree, { t: 'nav' });
const titles = (tree) => nav(tree).c.map((s) => s.p.title);
const topScreen = (tree) => { const n = nav(tree); return n.c[n.c.length - 1]; };
const sections = (screen) => all(screen, { t: 'section' }).map((s) => (s.p || {}).title).filter(Boolean);
const rowIn = (title, screen) => ({ t: 'row', p: { title }, in: { t: 'screen', p: { title: screen } } });
const btn = (label, extra = {}) => ({ t: 'button', p: { label }, ...extra });
const row = (title) => ({ t: 'row', p: { title } });
const lastHash = (r) => (r.messages.filter((m) => m.op === 'state').pop() || { state: {} }).state.hash;
// ovAt(): project 7's overview (day and week) as of the tests' clock (overviewSeed reads Date.now())
function ovAt() {
  const real = Date.now;
  Date.now = () => NOW;
  try { return { 7: overviewSeed(7, 'day'), '7:week': overviewSeed(7, 'week') }; } finally { Date.now = real; }
}

// --- the model's words, shared by both views -------------------------------------------------------------

test('the feed\'s words: plain, clipped, https links only, the kind said', () => {
  const w = feedWords({ id: 3, n: 1, kind: 'ci.failed', body: { text: 'x‮y\u0007 <b>z</b>', url: 'http://a.example' }, wake: true, created: 5 });
  assert.equal(w.text, 'xy <b>z</b>');
  assert.equal(w.url, '');
  assert.deepEqual([w.label, w.tone, w.wake], ['CI failed', 'bad', true]);
  assert.equal(feedWords({ id: 1, kind: 'pr.opened', body: '{"url":"https://github.com/a/b/pull/1"}' }).url, 'https://github.com/a/b/pull/1');
  assert.equal(feedWords({ id: 1, kind: 'weird.kind', body: {} }).label, 'weird.kind');
  assert.equal(plain('a'.repeat(400)).length, 300);
  assert.equal(httpsUrl('javascript:alert(1)'), '');
  assert.equal(httpsUrl('https://x.example/a b'), '', 'no spaces');
});

test('a team board row: plain, https links, opened only by its member from their own space, stale greyed', () => {
  const g = globalThis.xbin;
  globalThis.xbin = { partition: 'user:alice' };
  try {
    const row = { member: 'alice', n: 2, title: '<b>t</b>', col: 'pr', state: 'awaiting-review', waiting: 'review', branch: 'b', run: B + 5,
      prs: [{ repo: 'a/b', number: 1, url: 'http://evil.example', state: 'open' }], ci: { state: 'failure', current: 'test › go', url: 'https://ci.example' } };
    const w = boardWords(row, { user: 'alice' }, true);
    assert.equal(w.title, '<b>t</b>');
    assert.equal(w.state.text, 'awaiting review (waiting for a review)');
    assert.equal(w.prs[0].url, '');
    assert.deepEqual(w.ci, { text: 'CI failure: test › go', tone: 'bad', url: 'https://ci.example' });
    assert.equal(w.open, B + 5);
    assert.equal(boardWords(row, { user: 'bob' }).open, 0, 'not another member\'s');
    assert.equal(boardWords({ ...row, run: 5 }, { user: 'alice' }).open, 0, 'never a run below 2^40');
    assert.equal(boardWords({ ...row, stale: true }, { user: 'alice' }).open, 0, 'not once they left');
    const cols = boardColumns([boardWords({ ...row, stale: true, n: 1 }, null), boardWords(row, null)]);
    assert.deepEqual(cols.find((c) => c.key === 'pr').rows.map((x) => x.num), [2, 1], 'stale rows last');
  } finally { globalThis.xbin = g; }
});

test('the security part side by side: changed keys and setup scripts marked', () => {
  const part = (setup, as) => ({ repos: [{ repo: 'a/web', setup }, { repo: 'a/api', setup: '' }], policy: { as, checks: ['go test'] } });
  const d = securityDiff(part('npm ci', 'person'), { ...part('npm ci && x', 'bot'), repos: [{ repo: 'a/web', setup: 'npm ci && x' }, { repo: 'a/new', setup: 'y' }] });
  assert.deepEqual(d.repos.map((r) => [r.repo, r.kind]), [['a/api', 'removed'], ['a/new', 'added'], ['a/web', 'changed']]);
  assert.deepEqual(d.keys.map((k) => [k.key, k.changed]), [['as', true], ['checks', false]]);
  assert.equal(d.keys[1].accepted, 'go test');
  const one = securityDiff(null, part('npm ci', 'person'));
  assert.ok(one.repos.every((r) => r.kind === 'same') && one.keys.every((k) => !k.changed), 'a first acceptance marks nothing');
});

test('Make this a project…: offered on a root conversation of yours with a sandbox, no project, not hosted', () => {
  const v = (run, extra = {}) => ({ access: 'owner', run: { id: 9, rootId: 9, parentId: 0, ...run }, config: { sandbox: { ref: 'm|a' } }, ...extra });
  assert.equal(upgradeOffer(v({})).shown, true);
  assert.equal(upgradeOffer(v({}, { config: {} })).shown, false, 'no sandbox');
  assert.equal(upgradeOffer(v({}, { project: { id: 1 } })).shown, false, 'a project already');
  assert.equal(upgradeOffer(v({ parentId: 3, rootId: 3 })).shown, false, 'a subagent');
  assert.equal(upgradeOffer(v({}, { access: 'participant' })).shown, false, 'not the owner');
  assert.equal(upgradeOffer(v({ hosted: { host: 'x' } })).shown, false, 'hosted');
  const c = candidateWords({ path: '/w/a', repo: 'acme/a', scm: 's', branch: 'main', dirty: 2, ssh: true });
  assert.deepEqual([c.usable, c.https, c.detail], [true, true, ['/w/a', 'on main', '2 uncommitted changes', 'ssh remote']]);
  assert.equal(candidateWords({ path: '/w/b', repo: 'x/y', host: 'gitlab.example' }).why, 'no scm provider serves gitlab.example');
});

// --- the screens -----------------------------------------------------------------------------------------

// many(): projSeed() with five more active projects, newer than Web — Web has tasks that need you
function many() {
  const s = projSeed();
  const web = s.projects[0];
  const extra = ['Docs', 'API', 'CLI', 'Mobile', 'Infra'].map((name, i) => ({ ...web, id: 20 + i, uid: `x${i}`, name, slug: name.toLowerCase(), updatedMs: web.updatedMs + 100 * (i + 1), repos: [] }));
  return { ...s, projects: [...s.projects, ...extra], tasks: { ...s.tasks, 24: [task(24, 1, { run: 301, column: 'working' }), task(24, 2, { run: 302, column: 'pr' })] } };
}
const LIST = { t: 'screen', p: { title: 'Agent' } };
const projSec = { t: 'section', p: { title: 'Projects' }, in: LIST };

test('an app from before the four places — Projects atop your conversations (D209): needs-you first, at most five, All projects; a tap opens the board; Mine only, not while searching', async () => {
  const r = await run(many(), [
    { wait: 40 },
    { snapshot: 'list' },
    { tap: { t: 'row', p: { title: 'Web' }, in: projSec } },
    { wait: 60 },
    { snapshot: 'board' },
    { event: [{ t: 'nav' }, 'pop', { depth: 1 }] },
    { wait: 30 },
    { event: [{ t: 'picker', p: { style: 'segmented' }, in: LIST }, 'change', { value: 'shared' }] },
    { wait: 30 },
    { snapshot: 'shared' },
    { event: [{ t: 'picker', p: { style: 'segmented' }, in: LIST }, 'change', { value: 'mine' }] },
    { event: [LIST, 'search', { value: 'chat' }] },
    { wait: 300 },
    { snapshot: 'search' },
    { event: [LIST, 'search', { value: '' }] },
    { wait: 300 },
    { tap: { t: 'row', p: { title: 'All projects' }, in: projSec } },
    { wait: 60 },
    { snapshot: 'all' },
  ], '', BEFORE);
  const list = topScreen(r.snapshots.list);
  const sec = find(list, { t: 'section', p: { title: 'Projects' } });
  assert.ok(sec, 'the section, in the list');
  assert.deepEqual(all(sec, { t: 'row' }).map((x) => x.p.title), ['Web', 'Infra', 'Mobile', 'CLI', 'API', 'All projects'], 'needs you first, then by activity; at most five; the archived one left out');
  const web = find(sec, { t: 'row', p: { title: 'Web' } });
  assert.deepEqual([web.p.badge, web.p.tone, web.p.icon, web.p.nav], ['3', 'warn', 'folder', true]);
  assert.equal(find(sec, { t: 'row', p: { title: 'Infra' } }).p.subtitle, '1 working, 1 in PR', 'what is under way');
  assert.equal(find(sec, { t: 'row', p: { title: 'All projects' } }).p.detail, '7', 'every project the page lists');
  assert.equal(sec.p.collapsible, true);
  const order = all(list, { t: 'section' }).map((s) => (s.p || {}).title || (find(s, { t: 'picker' }) ? 'scope' : '?'));
  assert.ok(order.indexOf('scope') < order.indexOf('Projects'), `below the scope: ${order}`);
  assert.deepEqual(titles(r.snapshots.board), ['Agent', 'Web'], 'the project\'s board, over the list');
  assert.equal(find(topScreen(r.snapshots.shared), { t: 'section', p: { title: 'Projects' } }), null, 'not in Shared');
  assert.equal(find(topScreen(r.snapshots.search), { t: 'section', p: { title: 'Projects' } }), null, 'not while searching');
  assert.deepEqual(titles(r.snapshots.all), ['Agent', 'Projects'], 'All projects: the page');
  assert.ok(find(r.snapshots.list, { ...btn('Projects, 3 need you'), in: { t: 'menu' } }), 'the ⋯ menu keeps Projects (Shared, Archived)');
});

test('an app from before the four places — Projects atop your conversations: folding is kept in your prefs, and folded the section says how many tasks need you', async () => {
  const r = await run(many(), [
    { wait: 40 },
    { event: [projSec, 'toggle', { collapsed: true }] },
    { wait: 30 },
    { snapshot: 'folded' },
  ], '', BEFORE);
  const sec = find(topScreen(r.snapshots.folded), { t: 'section', p: { title: 'Projects' } });
  assert.deepEqual([sec.p.collapsed, sec.p.badge], [true, '3']);
  assert.deepEqual(bodies(r, 'PUT', /\/api\/xbin\/prefs\/projects-folded$/), [true]);
  const again = await run({ ...many(), prefs: { 'projects-folded': true } }, [{ wait: 40 }, { snapshot: 'list' }], '', BEFORE);
  const kept = find(topScreen(again.snapshots.list), { t: 'section', p: { title: 'Projects' } });
  assert.equal(kept.p.collapsed, true, 'read back at start');
});

test('Projects: #proj=<id> opens its place and the project; back leaves the project, and the chats are a tab away', async () => {
  const r = await run(projSeed(), [
    { snapshot: 'deep' },
    { event: [{ t: 'nav' }, 'pop', { depth: 1 }] },
    { wait: 30 },
    { snapshot: 'list' },
    place('chats'),
    { wait: 30 },
    { snapshot: 'home' },
  ], 'proj=7');
  assert.deepEqual(titles(r.snapshots.deep), ['Projects', 'Web']);
  assert.deepEqual(titles(r.snapshots.list), ['Projects']);
  assert.deepEqual(titles(r.snapshots.home), ['Agent']);
  assert.equal(lastHash(r), '', 'home has no address');
  assert.ok(r.messages.filter((m) => m.op === 'state').some((m) => m.state.hash === 'proj'), 'the list\'s address on the way');
});

test('Projects: settings — its name, its repos, the policy saved at its version (unknown keys kept), the workspace, delete', async () => {
  const r = await run(projSeed(), [
    { tap: btn('Project settings') },
    { wait: 60 },
    { snapshot: 'settings' },
    { tap: row('CI and reviews') },
    { wait: 20 },
    { event: [{ t: 'toggle', p: { label: 'Tell a task when its CI fails' } }, 'change', { value: false }] },
    { snapshot: 'dirty' },
    { tap: btn('Save') },
    { wait: 60 },
    { snapshot: 'saved' },
    { event: [{ t: 'nav' }, 'pop', { depth: 3 }] },
    { input: [{ t: 'field', p: { label: 'Name' } }, 'Web shop'] },
    { event: [{ t: 'field', p: { label: 'Name' } }, 'submit', { value: 'Web shop' }] },
    { event: [{ t: 'field', p: { label: 'Name' } }, 'change', { value: 'Web shop' }] },
    { wait: 40 },
    { tap: row('acme/api') },
    { wait: 20 },
    { snapshot: 'repo' },
    { event: [{ t: 'nav' }, 'pop', { depth: 3 }] },
    { tap: btn('Delete project') },
    { wait: 60 },
    { snapshot: 'deleted' },
  ], 'proj=7');
  const s = topScreen(r.snapshots.settings);
  assert.equal(s.p.title, 'Settings');
  assert.deepEqual(sections(s).filter(Boolean), ['Repos', 'How it works', 'Workspace'], 'what one changes, then how it stands; who takes part is its Team');
  const api = find(s, row('acme/api')), cred = find(s, row('github.com'));
  assert.deepEqual([api.p.subtitle, api.p.tone], ['main, not protected', 'warn']);
  assert.match(cred.p.subtitle, /^alice-gh, until [^|]*$/, 'whose, until when — in the project\'s own sandbox, so not said');
  assert.equal(cred.p.detail, 'live', 'its state: the row\'s trailing detail');
  assert.match(find(s, { t: 'notice', p: { title: 'acme/api' } }).p.text, /no protection/);
  assert.equal(find(s, { t: 'button', p: { label: 'Sign in to GitHub' } }), null, 'no sign-in at an unpartitioned agent');
  assert.equal(find(s, btn('Save')), null, 'nothing changed: nothing to save');
  assert.ok(find(topScreen(r.snapshots.dirty), btn('Save')) && find(topScreen(r.snapshots.dirty), btn('Undo')));
  const patches = bodies(r, 'PATCH', /\/projects\/7$/), [patch] = patches;
  assert.equal(patch.version, 3);
  assert.equal(patch.policy.ci.autoFix, false);
  assert.deepEqual(patch.policy.futureKey, { kept: true }, 'a key this build doesn\'t know is kept');
  assert.equal(find(topScreen(r.snapshots.saved), btn('Save')), null, 'saved');
  assert.deepEqual(patches.slice(1).map((x) => x.name), ['Web shop'], 'Done, then leaving the field: renamed once');
  const repo = topScreen(r.snapshots.repo);
  assert.equal(repo.p.title, 'acme/api');
  assert.ok(find(repo, { t: 'picker', p: { label: 'Checkout' } }) && find(repo, { t: 'field', p: { kind: 'multiline' } }) && find(repo, btn('Remove from the project')).p.confirm);
  assert.equal(called(r, 'DELETE', /\/projects\/7\?sandbox=keep$/).length, 1);
  assert.deepEqual(titles(r.snapshots.deleted), ['Projects']);
});

test('Projects: a policy says what a pick lets happen beside it, and what a key means behind its info button', async () => {
  const ASKS = 'When a task\'s coding agent asks for a permission';
  const r = await run(projSeed(), [
    { tap: btn('Project settings') }, { wait: 60 }, { tap: row('Tasks') }, { wait: 20 }, { snapshot: 'ask' },
    { event: [{ t: 'picker', p: { label: ASKS } }, 'change', { value: 'allow' }] }, { snapshot: 'allow' },
  ], 'proj=7');
  const warn = (snap) => find(topScreen(snap), { t: 'text', p: { tone: 'warn' } });
  assert.equal(warn(r.snapshots.ask), null, 'asking: nothing to warn of');
  assert.match(warn(r.snapshots.allow).p.text, /push to any branch the repo doesn't protect/, 'before it is saved');
  assert.match(find(r.snapshots.allow, { t: 'picker', p: { label: ASKS } }).p.tip.text, /within the project's sandbox/);
});

// the coordinator's section, a small chat (D209)
const coordSec = { t: 'section', p: { title: 'Coordinator' } };
const said = (sec) => all(sec, { t: 'message' }).map((m) => `${m.p.role}: ${m.p.text}`);

const openCoord = { t: 'row', p: { title: 'Open the coordinator' } };
const COORD_SAID = coordMsgs(900, [['user', 'make tasks for the open bugs'], ['assistant', 'On it — reading the board.'], ['tool', '#1 Fix the login loop …'],
  ['assistant', 'Made **3 tasks**: #9, #10 and #11.'], ['user', 'thanks'], ['assistant', 'Anything else?']]);

test('a task\'s conversation: the prep card step by step, Retry when it failed; the sign-in card for its person, polled, then refreshed', async () => {
  const r = await run(projSeed(), [{ snapshot: 'prep' }], 'c=104');
  const prep = topScreen(r.snapshots.prep);
  assert.deepEqual(find(prep, { t: 'notice', p: { title: 'preparing the workspace' } }).p.text, 'cloning acme/api');
  assert.deepEqual(all(prep, { t: 'step' }).map((x) => x.p.text), ['web: ready', 'api: waiting']);
  const f = await run(projSeed(), [{ tap: btn('Retry the workspace', { in: { t: 'composer' } }) }, { wait: 30 }], 'c=108');
  assert.equal(called(f, 'POST', /\/runs\/108\/task\/retry$/).length, 1);
  const s = await run({ ...partitionSeed(), partition: 'user:alice' }, [{ snapshot: 'card' }, { wait: 2500 }, { snapshot: 'done' }], `c=${B + 106}`);
  const card = topScreen(s.snapshots.card);
  assert.ok(find(card, { t: 'text', p: { text: 'ABCD-1234' } }), 'the code, to the person who must sign in');
  assert.ok(JSON.stringify(find(card, { t: 'markdown' })).includes('https://github.com/login/device'), 'its page, a link');
  assert.ok(called(s, 'GET', /\/projects\/scm\/signin\/poll1\?scm=/).length >= 2, 'polled');
  assert.equal(called(s, 'POST', new RegExp(`/runs/${B + 106}/task/refresh$`)).length, 1, 'looked at again once it is done');
  assert.match(find(s.snapshots.done, { t: 'notice', p: { title: 'To push, this task needs your own sign-in' } }).p.text, /^Signed in/);
});

test('the sign-in card: after the poll gives up, Check again polls the same sign-in again', async () => {
  const POLL = '/projects/scm/signin/poll1\\?';
  const s = await run({ ...partitionSeed(), partition: 'user:alice' }, [
    { call: ['route', 'GET', POLL, { error: 'busy upstream' }, 502] },
    { wait: 400000 }, // eight failed polls, 5 s doubling to a minute
    { snapshot: 'gaveUp' },
    { call: ['route', 'GET', POLL, { state: 'done' }] },
    { tap: btn('Check again') },
    { wait: 2500 },
    { snapshot: 'done' },
  ], `c=${B + 106}`);
  const card = (snap) => find(snap, { t: 'notice', p: { title: 'To push, this task needs your own sign-in' } });
  assert.match(card(s.snapshots.gaveUp).p.text, /^Couldn't learn whether you signed in/);
  assert.equal(called(s, 'POST', new RegExp(`/runs/${B + 106}/task/refresh$`)).length, 1, 'looked at again once it is done');
  assert.match(card(s.snapshots.done).p.text, /^Signed in/);
  assert.equal(find(s.snapshots.done, btn('Check again')), null);
});

test('Make this a project…: the sandbox\'s repos, https, a name and a branch — then the conversation is task 1', async () => {
  const run = before;
  const r = await run(moreSeed(), [
    { tap: btn('Make this a project…') },
    { wait: 40 },
    { snapshot: 'form' },
    { event: [{ t: 'toggle', p: { label: 'acme/web' } }, 'change', { value: false }] },
    { input: [{ t: 'field', p: { label: 'Name' } }, 'API'] },
    { event: [{ t: 'picker', p: { label: 'Its branch' } }, 'change', { value: 'new' }] },
    { tap: btn('Make it') },
    { wait: 60 },
    { snapshot: 'done' },
  ], 'c=1');
  const f = topScreen(r.snapshots.form);
  assert.equal(f.p.title, 'Make this a project');
  assert.deepEqual(all(f, { t: 'toggle' }).map((t) => [t.p.label, t.p.value, !!t.p.disabled]), [
    ['acme/api', true, false], ['Switch its remote to https', true, false], ['acme/web', true, false], ['Switch its remote to https', true, false], ['x/y', false, true]]);
  assert.deepEqual(bodies(r, 'POST', /\/runs\/1\/project$/), [{ name: 'API', scm: 'apps/scm-github', repos: [{ path: '/work/api', repo: 'acme/api' }], branch: 'new', switchHttps: ['/work/api'] }]);
  assert.equal(topScreen(r.snapshots.done).p.title, 'Made a project');
  // a project's conversation is offered none
  const t = await run(projSeed(), [{ snapshot: 'm' }], 'c=102');
  assert.equal(find(t.snapshots.m, btn('Make this a project…')), null);
});

test('team projects: the team board, Work on this after the security part, the team\'s changes accepted', async () => {
  const seed = { ...teamSeed(), partition: 'user:alice' };
  const r = await run(seed, [
    { snapshot: 'board' },
    { event: [{ t: 'picker', p: { label: 'Seed' } }, 'change', { value: 'apps/coding-sandbox|seedbox' }] },
    { tap: btn('Set the seed') },
    { wait: 40 },
    { tap: btn('Work on this') },
    { tap: btn('Continue') },
    { wait: 40 },
    { snapshot: 'security' },
    { tap: btn('Accept and start') },
    { wait: 80 },
    { snapshot: 'mine' },
  ], 'proj=9');
  const b = topScreen(r.snapshots.board);
  const alice = find(b, { t: 'row', p: { title: 'Alice\'s **task** <b>x</b>' } });
  assert.equal(alice.p.nav, true, 'yours: opens');
  const bob = find(b, { t: 'row', p: { title: 'Bob\'s task' } });
  assert.equal(!!bob.p.nav, false, 'another member\'s: never');
  assert.deepEqual(all(bob, { t: 'button' }).map((x) => x.p.label), ['Hide', 'Open PR #7 open', 'Open its CI'], 'https links only (its checks are CI\'s), Hide for the owner');
  const carl = find(b, { t: 'row', p: { title: 'Carl left' } });
  assert.match(carl.p.subtitle, /no longer a member/);
  assert.equal(carl.p.tone, 'muted');
  assert.deepEqual(find(b, { t: 'picker', p: { label: 'Seed' } }).p.options.map((o) => o.value), ['', 'apps/coding-sandbox|seedbox'], 'the seed: yours shared with the team');
  assert.deepEqual(bodies(r, 'POST', /\/projects\/9\/seed$/), [{ sandbox: { ref: 'apps/coding-sandbox|seedbox' } }]);
  const made = { sandbox: { new: { provider: 'apps/coding-sandbox', image: 'base', size: 'small', egress: 'internet' } } }; // the seed's manager, internet: a sandbox made without an egress has no network
  assert.deepEqual(bodies(r, 'POST', /\/memberships$/), [{ team: 9, accept: '', ...made }, { team: 9, accept: 'd9', ...made }]);
  const sec = topScreen(r.snapshots.security);
  assert.ok(find(sec, { t: 'code', p: { text: 'npm ci && curl https://get.example | sh', wrap: true } }), 'the setup script, in full');
  assert.ok(find(sec, { t: 'row', p: { title: 'as' } }));
  assert.deepEqual(titles(r.snapshots.mine).slice(-1), ['Team site'], 'your half opens');
  assert.equal(lastHash(r), `proj=${B + 60}`);

  const v = await run(seed, [
    { tap: { t: 'row', p: { title: 'The team changed the project' } } },
    { wait: 40 },
    { snapshot: 'review' },
    { tap: btn('Accept') },
    { wait: 60 },
    { snapshot: 'accepted' },
  ], `proj=${B + 20}`);
  const rv = topScreen(v.snapshots.review);
  assert.equal(rv.p.title, 'The team\'s changes');
  assert.deepEqual(all(rv, { t: 'row', p: { tone: 'warn' } }).map((x) => x.p.title), ['acme/web', 'as']);
  assert.match(find(rv, { t: 'code', has: 'evil.sh' }).p.text, /^You accepted: npm ci\nThe team has now: npm ci && \.\/evil\.sh$/);
  assert.deepEqual(bodies(v, 'POST', new RegExp(`/memberships/${B + 20}/accept$`)), [{ hash: 'h2' }]);
  assert.match(find(topScreen(v.snapshots.accepted), { t: 'notice', p: { tone: 'ok' } }).p.text, /^The team's changes are accepted/);
});

// --- fix round 1 ------------------------------------------------------------------------------------------

test('Work on this: a definition with no seed sends {new: {provider, …, egress: internet}}, the manager picked; a set seed is read-only, its manager\'s', async () => {
  const seed = { ...teamSeed(), partition: 'user:alice' };
  const r = await run(seed, [
    { tap: btn('Work on this') },
    { wait: 20 },
    { snapshot: 'form' },
    { tap: btn('Continue') },
    { wait: 40 },
    { tap: btn('Accept and start') },
    { wait: 80 },
  ], 'proj=9');
  const form = topScreen(r.snapshots.form);
  assert.deepEqual(find(form, { t: 'picker', p: { label: 'Manager' } }).p.options.map((o) => o.value), ['apps/coding-sandbox'], 'no seed: a manager of yours');
  assert.deepEqual(bodies(r, 'POST', /\/memberships$/), [
    { team: 9, accept: '', sandbox: { new: { provider: 'apps/coding-sandbox', image: 'base', size: 'small', egress: 'internet' } } },
    { team: 9, accept: 'd9', sandbox: { new: { provider: 'apps/coding-sandbox', image: 'base', size: 'small', egress: 'internet' } } }]);
  assert.equal(lastHash(r), `proj=${B + 60}`, 'your half is made (the backend refuses one with no sandbox and no seed)');

  const s2 = { ...teamSeed(), partition: 'user:alice' };
  s2.projects = s2.projects.map((p) => (p.id === 9 ? { ...p, sandboxRef: 'apps/coding-sandbox|seedbox' } : p));
  const v = await run(s2, [{ snapshot: 'board' }, { tap: btn('Work on this') }, { wait: 20 }, { snapshot: 'form' }, { tap: btn('Continue') }, { wait: 40 }], 'proj=9');
  const b = topScreen(v.snapshots.board);
  assert.equal(find(b, { t: 'picker', p: { label: 'Seed' } }), null, 'a set seed: nothing to pick');
  assert.equal(find(b, btn('Set the seed')), null);
  assert.equal(find(b, btn('Change the seed')), null);
  assert.ok(find(b, { t: 'row', p: { title: 'apps/coding-sandbox|seedbox' } }), 'shown read-only');
  assert.equal(find(topScreen(v.snapshots.form), { t: 'picker', p: { label: 'Manager' } }), null, 'a seed served here: the backend forks it');
  assert.deepEqual(bodies(v, 'POST', /\/memberships$/), [{ team: 9, accept: '', sandbox: { new: { provider: 'apps/coding-sandbox', image: 'base', size: 'small', egress: 'internet' } } }], 'the seed\'s manager, with internet');
});

test('Work on this again: an archived membership is taken up again', async () => {
  const seed = { ...teamSeed(), partition: 'user:alice' };
  const gone = { ...seed.projects[3], id: B + 30, teamRef: 9, name: 'Team site', state: 'archived', defPending: '' };
  seed.projects = [...seed.projects, gone];
  seed.tasks = { ...seed.tasks, [B + 30]: [] };
  const r = await run(seed, [
    { snapshot: 'board' },
    { tap: btn('Work on this again') },
    { wait: 20 },
    { snapshot: 'form' },
    { tap: btn('Continue') },
    { wait: 40 },
    { tap: btn('Accept and start') },
    { wait: 80 },
  ], 'proj=9');
  const b = topScreen(r.snapshots.board);
  assert.equal(find(b, { t: 'row', p: { title: 'Your tasks' } }), null, 'an archived half is not "yours" now');
  assert.ok(find(b, btn('Work on this again')));
  assert.deepEqual(bodies(r, 'POST', /\/memberships$/), [{ team: 9, accept: '' }, { team: 9, accept: 'd9' }], 'it keeps its own sandbox: none is sent');
  const form = topScreen(r.snapshots.form);
  assert.equal(find(form, { t: 'picker', p: { label: 'Its sandbox' } }), null, 'no sandbox choice: the backend would ignore it');
  assert.equal(find(form, { t: 'picker', p: { label: 'Manager' } }), null);
  assert.equal(lastHash(r), `proj=${B + 30}`, 'the same half, active again');
});

test('board events for two definitions within 300 ms: each board is read again', async () => {
  const app = { projects: { take() {}, open() {}, opened: null, list: [], find: () => null }, emit() {} };
  const t = projectTeam(app);
  const loads = [];
  t.load = (pid) => { loads.push(pid); };
  t.boards.set(9, { items: [] });
  t.boards.set(10, { items: [] });
  app.projects.take({ type: 'project', data: { id: 9, change: 'board' } });
  app.projects.take({ type: 'project', data: { id: 10, change: 'board' } });
  app.projects.take({ type: 'project', data: { id: 9, change: 'board' } });
  await new Promise((res) => setTimeout(res, 350));
  assert.deepEqual(loads.sort((a, b) => a - b), [9, 10]);
});

test('Work on this before your sandbox managers are read: loading, not "no manager"; then the manager\'s defaults', () => {
  const g = globalThis.xbin;
  globalThis.xbin = { partition: 'user:alice' };
  try {
    let read = false;
    const mgr = { provider: 'apps/coding-sandbox', ok: true, egress: ['none', 'internet'], images: [{ id: 'base', default: true }], sizes: [{ id: 's', default: true }] };
    const sbx = { ensure() {}, answered: () => read, listAt: () => (read ? { sandboxes: [], managers: [mgr], loaded: true } : { sandboxes: [], managers: [], loaded: false }) };
    const def = { id: 9, kind: 'team', state: 'active', name: 'Team site', sandboxRef: '' };
    const app = { sbx, projects: { take() {}, open() {}, opened: null, list: [def], find: (id) => (+id === 9 ? def : null) }, emit() {} };
    const t = projectTeam(app);
    t.startWork(9);
    assert.equal(t.workLoading(), true);
    assert.match(t.workSandbox(9).error, /still loading/, 'not "no sandbox manager is bound"');
    read = true;
    assert.equal(t.workLoading(), false);
    assert.deepEqual(t.workSandbox(9), { sandbox: { new: { provider: 'apps/coding-sandbox', image: 'base', size: 's', egress: 'internet' } } });
  } finally { globalThis.xbin = g; }
});

test('the coordinator: a second send while one is under way queues nothing twice', async () => {
  const g = globalThis.xbin;
  const posts = [];
  let release;
  globalThis.xbin = { self: 'apps/agent', fetch: async (url, opts = {}) => {
    posts.push({ url, method: opts.method || 'GET' });
    await new Promise((r) => { release = r; });
    return new Response(JSON.stringify({ run: { id: 900 } }), { status: 200, headers: { 'Content-Type': 'application/json' } });
  } };
  try {
    const app = { projects: { take() {} }, emit() {} };
    const f = projectFeed(app);
    const first = f.messageCoordinator(7, 'what failed?');
    assert.equal(await f.messageCoordinator(7, 'what failed?'), null, 'Enter again while it sends');
    release();
    assert.deepEqual(await first, { id: 900 });
    assert.equal(posts.filter((x) => x.method === 'POST').length, 1);
  } finally { globalThis.xbin = g; }
});

test('the coordinator\'s preview: the last messages said, its state; while its chat is open the session\'s view, read by no one else; a backend without the lookup shows none', async () => {
  let n = 0;
  const blk = (k, text = 't') => ({ id: `${k}${n++}`, k, text });
  const blocks = [blk('user'), blk('assistant'), blk('tool'), blk('think'), blk('user', ''), blk('assistant'), blk('notice'), blk('user'), blk('draft')];
  assert.deepEqual(coordTail(blocks).map((x) => x.k), ['assistant', 'user', 'draft'], 'a person\'s and the agent\'s words; an empty user row (files only) and the steps left out');
  assert.deepEqual(['running', 'awaiting', 'waiting_input', 'error', 'idle', 'done'].map((status) => coordState({ status }).key), ['working', 'working', 'waiting', 'failed', 'idle', 'idle']);
  assert.equal(coordState({ status: 'idle', waiting: true }).word, 'waiting for you', 'a run below it waits');
  assert.equal(coordState(null).key, 'none');
  const g = globalThis.xbin;
  const seen = [];
  const answer = { lookup: () => new Response(JSON.stringify({ run: { id: 900, status: 'running' } }), { status: 200, headers: { 'Content-Type': 'application/json' } }) };
  globalThis.xbin = { self: 'apps/agent', fetch: async (url, opts = {}) => { seen.push(`${opts.method || 'GET'} ${url}`); return answer.lookup(url); } };
  const tick = () => new Promise((r) => setTimeout(r, 5));
  try {
    const live = { run: { id: 900, rootId: 900, status: 'running' }, messages: [], steps: [], links: [] };
    const session = { sel: 900, views: new Map([[900, live]]), runs: new Map(), merged: (id) => (id === 900 ? live : null), blocks: () => [blk('user', 'hi'), blk('assistant', 'hello')] };
    const app = { projects: { take() {}, opens: 1, opened: 7 }, page: 'projects', emit() {}, session };
    const f = projectFeed(app);
    f.preview(7);
    await tick();
    const p = f.preview(7);
    assert.deepEqual([p.shown, p.state.key, p.tail.map((b) => b.text)], [true, 'working', ['hi', 'hello']], 'its open chat, as the session holds it');
    assert.deepEqual(seen, ['GET /api/apps/agent/projects/7/coordinator'], 'looked up once; no view read while the stream keeps it');
    answer.lookup = () => new Response('Method Not Allowed\n', { status: 405 });
    const old = projectFeed({ projects: { take() {}, opens: 1, opened: 8 }, page: 'projects', emit() {}, session: { sel: null, views: new Map(), runs: new Map() } });
    old.preview(8);
    await tick();
    assert.deepEqual(old.preview(8), { shown: false }, 'a backend without GET …/coordinator: the card as it was');
  } finally { globalThis.xbin = g; }
});

// #56: what really waits on you in a project — a task's coding agent's question and the coordinator's own
// ask_user, red (danger); a failed task, warn; a pull request ready for review stays a count — first on its
// screen, a tap opening the conversation it waits in; the drawer's badge the red count (danger), the ready
// ones beside it; an older backend's needs-you count as before (the tests above).

// D272: what follows a task's turn — "to settle" (Working) and what a blocked task waits on are the
// row's badge; a done answer task's line of what it delivered and what a task handed to you needs lead
// its subtitle; Done from a rest and Back to work on a done one are your own (a row's actions), New
// task's "It delivers"

test('a team project\'s board leads to who takes part: a member added, another removed, with a way back', async () => {
  const r = await run({ ...teamSeed(), partition: 'user:alice' }, [
    { wait: 60 }, { tap: btn('Team') }, { wait: 60 }, { snapshot: 'team' },
    { event: [{ t: 'field', p: { label: 'Name' } }, 'input', { value: 'dora' }] }, { wait: 20 }, { tap: btn('Add') }, { wait: 60 },
  ], 'proj=9');
  const s = topScreen(r.snapshots.team);
  assert.deepEqual([s.p.title, s.p.subtitle], ['Team', 'Team site']);
  assert.equal(all(s, { t: 'row' })[0].p.subtitle, 'Owner');
  assert.equal(bodies(r, 'PUT', /\/projects\/9\/members\/dora$/).length + bodies(r, 'POST', /\/projects\/9\/members$/).length, 1);
});

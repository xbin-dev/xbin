// hack/import-model.test.mjs — unit tests for web/import-model.js (D290),
// run by `make js-test`: the Source section of an imported tile in every
// state of ui.md §B2, for a tile manager and for a person with write access
// only; its chip, the admin table's words, the create dialog's card, its
// Follows choices and sentence, and the look-up as typed (a newer look-up's
// answer replaces an older one's; a text that is no address never asks).
process.env.TZ = 'UTC';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as M from '../web/import-model.js';
import { NOW, at, C, STATES, asWriter, item, resolveFolder, resolveRepo, defaults } from './import-fixtures.mjs';

const o = { now: NOW };
const rows = (v) => Object.fromEntries(v.rows.map((r) => [r.id, M.plain(r.parts)]));
const ids = (list) => (list || []).map((a) => a.id);
const H = 60;

test('small words: versions, times, durations, the server\'s clauses', () => {
  assert.equal(M.versionText({ commit: C.cur }), '3f2a1c9');
  assert.equal(M.versionText({ commit: C.cur, tag: 'v1.2.0' }), 'v1.2.0');
  assert.equal(M.ago(at(-3 * H), NOW), '3 hours ago');
  assert.equal(M.ago(at(-1), NOW), '1 minute ago');
  assert.equal(M.ago(at(0), NOW), 'just now');
  assert.equal(M.ago(at(-2 * 24 * H), NOW), '2 days ago');
  assert.equal(M.inTime(at(19 * H), NOW), 'in 19 hours');
  assert.equal(M.inTime(at(18 * H + 59), NOW), 'in 19 hours');
  assert.equal(M.inTime(at(H), NOW), 'in 1 hour');
  assert.equal(M.inTime(at(-5), NOW), 'in a moment');
  assert.equal(M.clock(at(14 * H + 40)), '02:40');
  assert.equal(M.dayMonth('2026-12-04T09:10:00Z', NOW), '4 December');
  assert.equal(M.dayMonth('2025-12-04T09:10:00Z', NOW), '4 December 2025');
  assert.equal(M.exact(at(0)), '2026-12-07 12:00');
  assert.equal(M.span('0s'), 'none');
  assert.equal(M.span('24h'), 'one day');
  assert.equal(M.span('72h0m0s'), '3 days');
  assert.equal(M.span('12h'), '12 hours');
  assert.equal(M.span('30m'), '30 minutes');
  assert.equal(M.clause('Couldn\'t reach github.com.'), 'couldn\'t reach github.com');
  assert.equal(M.clause('SSH key refused'), 'SSH key refused');
  assert.equal(M.who('user:ana'), 'ana');
  assert.equal(M.who('xbind'), 'xbind');
});

test('the repository and its link', () => {
  assert.equal(M.repoText({ spec: 'github.com/acme/tiles/calendar', folder: 'calendar', url: 'https://github.com/acme/tiles' }), 'github.com/acme/tiles');
  assert.equal(M.repoText({ spec: 'github.com/acme/notes', folder: '', url: 'https://github.com/acme/notes' }), 'github.com/acme/notes');
  assert.equal(M.repoText({ spec: 'git@gitlab.example.com:group/repo.git//tiles/cal', folder: 'tiles/cal' }), 'git@gitlab.example.com:group/repo.git');
  assert.equal(M.repoLink({ url: 'https://github.com/acme/tiles.git' }), 'https://github.com/acme/tiles');
  assert.equal(M.repoLink({ url: 'git@github.com:acme/tiles.git' }), 'https://github.com/acme/tiles');
  assert.equal(M.repoLink({ url: 'ssh://git@git.internal/x/y.git' }), '');
});

test('the Source section\'s rows, up to date, as a tile manager', () => {
  const v = M.sourceView(STATES.upToDate(), o);
  assert.deepEqual(rows(v), {
    repo: 'github.com/acme/tiles', folder: 'calendar', follows: 'branch main', version: '3f2a1c9',
    updates: 'Install by themselves, one day after a version is first seen.', checked: '3 hours ago. Next check around 02:40.',
  });
  const r = Object.fromEntries(v.rows.map((x) => [x.id, x]));
  assert.equal(r.repo.href, 'https://github.com/acme/tiles');
  assert.equal(r.version.subject, 'Fix the week view');
  assert.equal(r.version.sub, 'Installed 2 days ago by xbind.');
  assert.equal(r.updates.sub, 'The workspace\'s setting.');
  assert.deepEqual([r.follows.action?.label, r.updates.action?.label, r.checked.action?.label], ['Change…', 'Change…', 'Check for updates']);
  assert.equal(v.box, null);
  assert.equal(v.note, '');
  assert.deepEqual(ids(v.more), ['hold', 'detach']);
  assert.equal(v.more[1].label, 'Stop following this repository…');
});

test('a whole repository has no Folder row; a tile\'s own policy says so', () => {
  const v = M.sourceView(item({ import: { spec: 'github.com/acme/notes', url: 'https://github.com/acme/notes', folder: '', policy: { mode: 'auto', wait: '72h' } },
    effective: { mode: 'auto', wait: '72h', every: '24h' } }), o);
  assert.deepEqual(v.rows.map((r) => r.id), ['repo', 'follows', 'version', 'updates', 'checked']);
  const u = v.rows.find((r) => r.id === 'updates');
  assert.equal(M.plain(u.parts), 'Install by themselves, 3 days after a version is first seen.');
  assert.equal(u.sub, 'This tile\'s own setting.');
});

// every row of ui.md §B2's table, as a tile manager
const TABLE = {
  upToDate: { kind: 'upToDate', box: null },
  installing: { kind: 'installing', text: 'Installing 8c1d2aa…', actions: [] },
  available: { kind: 'available', title: 'An update is available', version: '8c1d2aa', subject: 'Add recurring events',
    text: 'First seen 5 hours ago. It installs by itself in 19 hours.', actions: ['update', 'diff'] },
  waiting: { kind: 'waiting', title: 'An update is available', version: '8c1d2aa', text: 'First seen 5 hours ago. It waits for you.', actions: ['update', 'diff'] },
  review: { kind: 'review', title: 'An update needs a person', text: '8c1d2aa asks for another partition mode.', actions: ['review'] },
  failed: { kind: 'failed', title: 'The update didn\'t go through', text: '8c1d2aa: the backend didn\'t build. main keeps running 3f2a1c9.', actions: ['log', 'retry'] },
  held: { kind: 'held', text: 'Updates are held at 3f2a1c9 since 4 December (rolled back by ana).', actions: ['resume'] },
  pinned: { kind: 'pinned', text: 'Pinned to v1.2.0: it doesn\'t update.', sub: 'Newer tags: v1.3.0, v1.2.1.', actions: ['tags'] },
  checkFailed: { kind: 'checkFailed', text: 'The last check failed 3 hours ago: couldn\'t reach github.com. Next try in 1 hour.', actions: [] },
};
// the same rows for a person with write access only: what stays
const WRITER = { available: ['diff'], waiting: ['diff'], review: [], failed: ['log'], held: [], pinned: [], installing: [], checkFailed: [] };

for (const [name, want] of Object.entries(TABLE)) {
  test(`state ${name}: the box, as a tile manager and as a writer`, () => {
    const v = M.sourceView(STATES[name](), o);
    assert.equal(v.kind, want.kind);
    if (want.box === null) { assert.equal(v.box, null); return; }
    assert.ok(v.box, 'a box');
    if (want.title) assert.equal(v.box.title, want.title);
    if (want.version) assert.equal(v.box.version.text, want.version);
    if (want.subject) assert.equal(v.box.version.subject, want.subject);
    assert.equal(M.plain(v.box.parts), want.text);
    if (want.sub) assert.equal(M.plain(v.box.sub), want.sub);
    assert.deepEqual(ids(v.box.actions), want.actions);
    assert.ok(!M.plain(v.box.parts).includes('·'), 'no middle dot');
    const w = M.sourceView(asWriter(STATES[name]()), o);
    assert.deepEqual(ids(w.box.actions), WRITER[name]);
    assert.equal(w.note, 'A tile manager installs updates and changes these settings.');
    assert.deepEqual(ids(w.more), []);
    assert.deepEqual(w.rows.filter((r) => r.action).map((r) => r.action.id), ['check'], 'Check for updates stays for anyone with write access');
  });
}

test('the primary actions carry what they send', () => {
  const a = M.sourceView(STATES.available(), o).box.actions;
  assert.deepEqual(a.map((x) => [x.id, x.to || x.commit]), [['update', C.next], ['diff', C.next]]);
  assert.equal(M.sourceView(STATES.failed(), o).box.actions.find((x) => x.id === 'retry').to, C.next);
  assert.equal(M.sourceView(STATES.review(), o).box.actions[0].to, C.next);
});

test('installing names the phase it is in, and the update in flight wins', () => {
  const v = M.sourceView(STATES.upToDate(), { ...o, installing: { commit: C.next, phase: 'building' } });
  assert.equal(v.kind, 'installing');
  assert.equal(M.plain(v.box.parts), 'Installing 8c1d2aa…');
  assert.equal(v.box.phase, 'building');
});

test('a newer version after a failed one: the newer one is offered', () => {
  const it = item({ state: { seen: [{ commit: C.newer, seen: at(-H), subject: 'Later' }], failed: { commit: C.next, error: 'x' } }, next: { commit: C.newer, installsAt: at(23 * H) } });
  assert.equal(M.stateOf(it, o), 'available');
});

test('roll back offers the version before, from the item or the deploy log', () => {
  const log = [{ result: 'ok', import: { commit: C.cur } }, { result: 'failed', import: { commit: C.newer } }, { result: 'ok', import: { commit: C.prev } }];
  const prev = M.prevVersion(log, { commit: C.cur });
  assert.deepEqual(prev, { commit: C.prev, tag: '' });
  const v = M.sourceView(STATES.upToDate(), { ...o, prev });
  assert.deepEqual(ids(v.more), ['rollback', 'hold', 'detach']);
  assert.equal(v.more[0].label, 'Roll back to 1e9d0aa…');
  assert.equal(M.prevVersion([], { commit: C.cur }, { previous: { commit: C.prev, tag: 'v1.1.0' } }).tag, 'v1.1.0');
  assert.deepEqual(ids(M.sourceView(STATES.held(), o).more), ['resume', 'detach']);
  assert.deepEqual(ids(M.sourceView(STATES.pinned(), o).more), ['detach']);
});

test('the Checked row: never checked, a pinned import, a check due', () => {
  const r = (it) => M.plain(M.sourceView(it, o).rows.find((x) => x.id === 'checked').parts);
  assert.equal(r(item({ state: { check: {} } })), 'Not checked yet.');
  assert.equal(r(STATES.pinned()), '3 hours ago.');
  assert.equal(r(item({ state: { check: { last: at(-25 * H), next: at(-1) } } })), '1 day ago. Next check any moment now.');
  assert.equal(r(item({ state: { check: { last: at(-H), next: at(30 * H) } } })), '1 hour ago. Next check on 8 December around 18:00.');
  assert.equal(M.sourceView(STATES.pinned(), o).rows.some((x) => x.id === 'updates'), false, 'a pin never updates: no Updates row');
});

test('an older xbind, or no import: nothing', () => {
  assert.equal(M.sourceView(null, o), null);
  assert.equal(M.sourceView({ tile: 'apps/x' }, o), null);
  assert.equal(M.chipView(null, null), null);
});

test('the status bar chip in each state', () => {
  const c = (name) => { const x = M.chipView(STATES[name](), null, o); return [x.icon, x.text, x.version]; };
  assert.deepEqual(c('upToDate'), ['download', 'Imported', '3f2a1c9']);
  assert.deepEqual(c('available'), ['clock', 'Update available', '8c1d2aa']);
  assert.deepEqual(c('waiting'), ['warning', 'Update waiting for you', '8c1d2aa']);
  assert.deepEqual(c('review'), ['warning', 'Update waiting for you', '8c1d2aa']);
  assert.deepEqual(c('failed'), ['error', 'Update failed', '8c1d2aa']);
  assert.deepEqual(c('held'), ['pause', 'Updates held', '3f2a1c9']);
  assert.deepEqual(c('pinned'), ['download', 'Imported', 'v1.2.0']);
  const row = (r) => { const x = M.chipView(null, r); return [x.text, x.version]; };
  assert.deepEqual(row({ spec: 'github.com/acme/tiles/calendar', version: '3f2a1c9' }), ['Imported', '3f2a1c9']);
  assert.deepEqual(row({ spec: 'github.com/acme/tiles/calendar', version: '3f2a1c9', update: true }), ['Update available', '3f2a1c9']);
  assert.deepEqual(row({ spec: 'github.com/acme/tiles/calendar', version: '3f2a1c9', held: true }), ['Updates held', '3f2a1c9']);
});

test('the admin table\'s State words', () => {
  const s = (name) => M.adminState(STATES[name](), NOW).text;
  assert.deepEqual(Object.keys(STATES).map(s), ['Up to date', 'Installing', 'Installs in 19 hours', 'Waiting for a person', 'Waiting for a person', 'Failed', 'Held', 'Pinned', 'Can\'t reach the repository']);
});

test('the Updates form and what it sends', () => {
  const f = M.policyForm(STATES.upToDate(), defaults);
  assert.equal(f.choice, 'default');
  assert.equal(f.options[0].label, 'The workspace\'s setting: install by themselves, one day after a version is first seen');
  assert.deepEqual(f.options.slice(1).map((x) => x.label), ['Install by themselves', 'Tell me, I install them']);
  assert.deepEqual(f.waits.map((w) => w.label), ['none', '1 day', '3 days', '7 days']);
  assert.equal(M.policyForm(STATES.waiting(), defaults).choice, 'notify');
  const own = M.policyForm(item({ import: { policy: { mode: 'auto', wait: '48h' } } }), defaults);
  assert.deepEqual([own.choice, own.waits.find((w) => w.selected).label], ['auto', '2 days']);
  assert.deepEqual(M.policyBody('default'), { mode: '', wait: '' });
  assert.deepEqual(M.policyBody('auto', '72h'), { mode: 'auto', wait: '72h' });
  assert.deepEqual(M.policyBody('notify', '72h'), { mode: 'notify', wait: '' });
});

test('read-only words, an editable deployment\'s name', () => {
  assert.equal(M.plain(M.readonlyParts({ spec: 'github.com/acme/tiles/calendar', version: '3f2a1c9' })), 'Read-only: this is github.com/acme/tiles/calendar at 3f2a1c9.');
  assert.equal(M.plain(M.editableParts('3f2a1c9')), 'A copy of 3f2a1c9 you can change and run beside main. To change main, get your change into the repository.');
  assert.equal(M.editableName(['main']), 'dev');
  assert.equal(M.editableName(['main', 'dev', 'dev2']), 'dev3');
  assert.equal(M.WORDS.nothingHere, 'Nothing to show: this tile\'s code lives in its repository.');
});

test('the create dialog: a folder of a repository', () => {
  const a = resolveFolder(), card = M.foundView(a);
  assert.equal(card.title, 'Calendar');
  assert.deepEqual(card.rows.map((r) => [r.label, r.select ? '<select>' : M.plain(r.parts)]), [
    ['Repository', 'github.com/acme/tiles'], ['Folder', 'calendar'], ['Follows', '<select>'], ['Version', '3f2a1c9'], ['Backend', 'Go'],
    ['Asks for', '2 grants. You approve them after the import.']]);
  const f = M.followOptions(a);
  assert.equal(f.value, 'branch:main');
  assert.deepEqual(f.options.map((x) => x.label), ['branch main', 'version tags (newest v1.3.0)', 'only v1.3.0 (pinned)', 'only v1.2.1 (pinned)', 'only v1.2.0 (pinned)']);
  assert.equal(M.tileName(a, []), 'calendar');
  assert.equal(M.tileName(a, ['apps/calendar', 'apps/calendar-2']), 'calendar-3');
  assert.equal(M.pathFor(a, 'My Calendar'), 'apps/my-calendar');
  assert.equal(M.createSentence(defaults, a.source.follow), 'Updates install by themselves, one day after a version is first seen. Change this in the tile\'s Deploy panel.');
  assert.equal(M.createSentence({ mode: 'auto', wait: '0s' }), 'Updates install by themselves when the repository changes. Change this in the tile\'s Deploy panel.');
  assert.equal(M.createSentence({ mode: 'notify' }), 'You are told about updates and install them yourself. Change this in the tile\'s Deploy panel.');
  assert.equal(M.createSentence(defaults, { kind: 'pin', name: 'v1.2.0' }), 'It is pinned to v1.2.0: it doesn\'t update. Change this in the tile\'s Deploy panel.');
});

test('the create dialog: a whole repository, static, following version tags', () => {
  const a = resolveRepo(), card = M.foundView(a);
  assert.equal(card.title, 'github.com/acme/notes'.split('/').pop());
  assert.deepEqual(card.rows.map((r) => r.label), ['Repository', 'Follows', 'Version', 'Backend', 'Asks for']);
  assert.equal(M.plain(card.rows[2].parts), 'v2.0.1');
  assert.equal(M.plain(card.rows[3].parts), 'none, pages only');
  assert.equal(M.plain(card.rows[4].parts), 'nothing');
  assert.equal(card.notes.length, 1);
  assert.equal(M.followOptions(a).value, 'tags');
  assert.deepEqual(M.followOf('pin:v2.0.0'), { kind: 'pin', name: 'v2.0.0' });
  assert.deepEqual(M.followOf('branch:release/1'), { kind: 'branch', name: 'release/1' });
  assert.equal(M.refOf('tags'), 'latest');
  assert.equal(M.refOf('branch:main'), 'main');
});

test('the create dialog\'s errors', () => {
  assert.equal(M.addressProblem('calendar'), M.WORDS.notAddress);
  assert.equal(M.addressProblem('acme/tiles'), M.WORDS.notAddress);
  assert.equal(M.addressProblem('github.com/acme tiles'), M.WORDS.notAddress);
  for (const ok of ['github.com/acme/tiles/calendar', 'https://example.com/x/repo.git//tiles', 'git@github.com:acme/tiles.git', 'github.com/acme/calendar@v1.2.0']) {
    assert.equal(M.addressProblem(ok), '', ok);
  }
  const e = (status, body) => M.answerOf({ status, body });
  assert.deepEqual(e(200, { tile: null, notATile: 'calendar in github.com/acme/tiles isn\'t a tile: it has no xbin.json or index.html.' }).lines,
    ['calendar in github.com/acme/tiles isn\'t a tile: it has no xbin.json or index.html.']);
  const uses = e(422, { error: 'It can\'t be imported: it uses apps/contacts, which doesn\'t exist in this workspace.\nIt can\'t be imported: it uses svc:mail, which doesn\'t exist in this workspace.' });
  assert.equal(uses.lines.length, 2, 'one line per target');
  assert.equal(e(502, { error: 'Couldn\'t reach github.com/acme/tiles: fatal: repository not found. A private repository needs this host\'s SSH key added to it.' }).state, 'error');
  assert.equal(e(0, null).error, 'No connection to xbind. Try again.');
});

// a fake clock for the look-up's debounce
function clock() {
  let t = 0, id = 0;
  const q = new Map();
  return {
    setTimeout: (fn, ms) => { q.set(++id, { at: t + ms, fn }); return id; },
    clearTimeout: (i) => q.delete(i),
    tick(ms) { t += ms; for (const [i, x] of [...q]) if (x.at <= t) { q.delete(i); x.fn(); } },
  };
}

test('the look-up: 400 ms of quiet, then one request; Enter asks at once', async () => {
  const timers = clock(), asked = [], states = [];
  const L = new M.Lookup({ timers, get: async (t) => { asked.push(t); return { status: 200, body: resolveFolder() }; }, onState: (s) => states.push(s.state) });
  L.input('github.com/acme/t');
  timers.tick(200);
  L.input('github.com/acme/tiles/calendar');
  timers.tick(399);
  assert.deepEqual(asked, []);
  timers.tick(1);
  await new Promise((r) => setImmediate(r));
  assert.deepEqual(asked, ['github.com/acme/tiles/calendar']);
  assert.deepEqual(states, ['busy', 'found']);
  await L.now('github.com/acme/notes');
  assert.deepEqual(asked.at(-1), 'github.com/acme/notes');
});

test('the look-up: a newer look-up replaces an older one\'s answer', async () => {
  const timers = clock(), shown = [];
  let release;
  const slow = new Promise((r) => { release = r; });
  const L = new M.Lookup({ timers, get: async (t, ref, signal) => {
    if (t.endsWith('slow')) { await slow; if (signal?.aborted) throw new Error('aborted'); return { status: 200, body: resolveRepo() }; }
    return { status: 200, body: resolveFolder() };
  }, onState: (s) => { if (s.state !== 'busy') shown.push(s.answer?.source?.spec || s.error); } });
  const first = L.now('github.com/acme/slow');
  await L.now('github.com/acme/tiles/calendar');
  release();
  assert.equal(await first, null, 'the older answer is dropped');
  assert.deepEqual(shown, ['github.com/acme/tiles/calendar']);
});

test('the look-up: no address, no request; an empty field is idle', async () => {
  const timers = clock(), asked = [], states = [];
  const L = new M.Lookup({ timers, get: async (t) => { asked.push(t); return { status: 200, body: {} }; }, onState: (s) => states.push(s) });
  await L.now('calendar');
  assert.deepEqual(asked, []);
  assert.equal(states.at(-1).error, M.WORDS.notAddress);
  L.input('');
  assert.equal(states.at(-1).state, 'idle');
});

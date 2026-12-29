// hack/inbox-model.test.mjs — the notification inbox's state in a page
// (web/inbox-model.js, D347), run by `make js-test`: the counts as xbind
// keeps them; the list, the sweep (?since=) and the event reconciled —
// answers that cross on the wire, an event older than what is held, a
// sweep's reset, the person's own change drawn first and taken back when
// refused, by a row's level (D438: what isn't quiet stands until it is done
// or put away); which rows are new and which aren't (the first list, a
// restore); the panel's three parts and filters; how each row in the history
// ended; where every link form leads, and which place on screen is a row's
// own; the pop-ups: who has one, whole and then a line, three and "N more",
// held back, one being answered.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Inbox, Popups, actOf, countsOf, needsYou, stands, kindOf, partsOf, filterRows, sourcesOf, aboutTitle, select, targetOf, atPlace, saidThere, endedOf, whoOf, ago, cleanRow } from '../web/inbox-model.js';

let n = 0;
const row = (o = {}) => {
  n++;
  return { id: o.id || `n_${String(n).padStart(4, '0')}`, sender: 'tile', source: 'apps/cal', tile: 'apps/cal', title: `t${n}`, body: '', link: 'c/apps/cal/',
    level: 'normal', state: 'unread', created: 1000 + n, updated: 1000 + n, count: 1, seq: n, ...o };
};
const ids = (rows) => rows.map((r) => r.id);

test('counts: what stands on the web, opened or not; quiet left out; needs and badge as xbind keeps them', () => {
  const rows = [
    row({}), row({ level: 'quiet' }), row({ level: 'quiet', state: 'read', needs: true }), row({ opened: 5 }),
    row({ needs: true, level: 'important', away: { app: 9 } }), row({ state: 'dismissed' }), row({ state: 'read' }),
  ].map(cleanRow);
  assert.deepEqual(countsOf(rows), { unread: 3, web: 3, needs: 2, important: 1, app: 2, badge: 3 }, 'one put away on the phone still stands here');
  assert.equal(needsYou(rows), true);
  assert.equal(needsYou(rows.filter((r) => !(r.needs && r.state === 'unread'))), false, 'only a read quiet one waits: no mark');
  assert.deepEqual(rows.map(stands), [true, false, false, true, true, false, false], '(a row that isn\'t quiet and reads "read" was read before D438: over)');
});

test('the bell\'s number is counts.web; an xbind with one state for both surfaces: its unread', () => {
  const ib = new Inbox();
  ib.applyCounts({ counts: { unread: 4, needs: 1, important: 0, badge: 6, web: 4, app: 6 }, seq: 3 });
  assert.equal(ib.counts.web, 4);
  ib.applyCounts({ counts: { unread: 2, needs: 1, important: 0, badge: 2 }, seq: 4 });
  assert.equal(ib.counts.web, 2);
});

test('the first list is held as it is, raises nothing, and its counts and seq are taken', () => {
  const ib = new Inbox();
  const a = row(), b = row({ state: 'read' });
  const out = ib.applyList({ items: [a, b], counts: { unread: 1, needs: 0, important: 0, badge: 1 }, seq: 50 });
  assert.equal(ib.loaded, true);
  assert.deepEqual(out.fresh, [], 'rows already there when the page opens are not new');
  assert.deepEqual(ids(ib.live()), [b.id, a.id], 'newest first');
  assert.equal(ib.seq, 50);
  assert.equal(ib.counts.unread, 1);
});

test('an event newer than what is held asks for a sweep; an older or equal one does not, and older counts are not taken', () => {
  const ib = new Inbox();
  ib.applyList({ items: [], counts: { unread: 0, needs: 0, important: 0, badge: 0 }, seq: 10 });
  assert.equal(ib.applyEvent({ op: 'add', ids: ['x'], counts: { unread: 1, needs: 0, important: 0, badge: 1 }, seq: 11 }), true);
  assert.equal(ib.counts.unread, 1, 'the event carries its counts inline');
  assert.equal(ib.applyEvent({ op: 'state', ids: ['y'], counts: { unread: 7, needs: 0, important: 0, badge: 7 }, seq: 9 }), false, 'out of order: already past it');
  assert.equal(ib.counts.unread, 1, 'counts from an older seq are ignored');
});

test('a sweep adds new rows as fresh, moves rows that left the inbox out, and a collapse into a row is fresh again', () => {
  const ib = new Inbox();
  const a = row({ seq: 5 }), b = row({ seq: 6 });
  ib.applyList({ items: [a, b], seq: 6 });
  const c = row({ seq: 8 });
  let out = ib.applySweep({ items: [{ ...a, state: 'dismissed', seq: 7 }, c], seq: 8, counts: { unread: 2, needs: 0, important: 0, badge: 2 } });
  assert.deepEqual(ids(out.fresh), [c.id], 'the new row is fresh');
  assert.deepEqual(ids(ib.live()), [c.id, b.id], 'the dismissed row left the live list');
  out = ib.applySweep({ items: [{ ...b, count: 2, updated: 2000, seq: 9, title: 'again' }], seq: 9 });
  assert.deepEqual(ids(out.fresh), [b.id], 'a send collapsed into a row (count + 1) is fresh');
  assert.equal(ib.rows.get(b.id).title, 'again');
  out = ib.applySweep({ items: [{ ...a, state: 'unread', count: 2, updated: 2100, seq: 10 }], seq: 10 });
  assert.deepEqual(ids(out.fresh), [a.id], 'a new send brings a dismissed row back, fresh');
  out = ib.applySweep({ items: [{ ...b, count: 2, updated: 2000, seq: 11, state: 'read' }, { ...b, count: 2, state: 'read', seq: 11 }], seq: 11 });
  assert.deepEqual(out.fresh, [], 'read is not fresh');
});

test('answers that cross on the wire: a stale sweep never puts a row back into an older state', () => {
  const ib = new Inbox();
  const a = row({ seq: 3 });
  ib.applyList({ items: [a], seq: 3 });
  // two sweeps from the same cursor: the newer lands first
  ib.applySweep({ items: [{ ...a, state: 'read', seq: 9 }], seq: 9, counts: { unread: 0, needs: 0, important: 0, badge: 0 } });
  const out = ib.applySweep({ items: [{ ...a, state: 'unread', seq: 3 }], seq: 5, counts: { unread: 1, needs: 0, important: 0, badge: 1 } });
  assert.equal(ib.rows.get(a.id).state, 'read', 'the older answer is ignored for the row');
  assert.equal(ib.counts.unread, 0, '…and for the counts');
  assert.equal(out.changed, false);
  assert.equal(ib.seq, 9);
  // a row dismissed (seq 12) then an older answer that still has it live
  ib.applySweep({ items: [{ ...a, state: 'dismissed', seq: 12 }], seq: 12 });
  ib.applySweep({ items: [{ ...a, state: 'read', seq: 9 }], seq: 10 });
  assert.equal(ib.rows.has(a.id), false, 'a row that left stays gone against an older answer');
});

test('a reset sweep lists every live row: held rows it leaves out are gone, rows changed after it stay', () => {
  const ib = new Inbox();
  const a = row({ seq: 1 }), b = row({ seq: 2 }), c = row({ seq: 3 });
  ib.applyList({ items: [a, b, c], seq: 3 });
  ib.applySweep({ items: [{ ...c, state: 'read', seq: 40 }], seq: 40 }); // c changed at 40 (a newer answer)
  const d = row({ seq: 20 });
  const out = ib.applySweep({ reset: true, items: [b, d], seq: 30, counts: { unread: 2, needs: 0, important: 0, badge: 2 } });
  assert.deepEqual(new Set(ids(ib.live())), new Set([b.id, c.id, d.id]), 'a is gone; c (seq 40, newer than the reset) stays; d arrives');
  assert.deepEqual(ids(out.fresh), [d.id]);
});

test('a reconnect: the sweep from the last seq, paged with more, catches up what the events missed', () => {
  const ib = new Inbox();
  const a = row({ seq: 4 });
  ib.applyList({ items: [a], seq: 4 });
  // events lost while the socket was down; the sweep comes in two pages
  const b = row({ seq: 6 }), c = row({ seq: 7, level: 'important' });
  ib.applySweep({ items: [{ ...a, state: 'read', seq: 5 }, b], seq: 6, more: true });
  const out = ib.applySweep({ items: [c], seq: 7, counts: { unread: 2, needs: 0, important: 1, badge: 2 } });
  assert.deepEqual(new Set(ids(ib.live())), new Set([a.id, b.id, c.id]));
  assert.equal(ib.rows.get(a.id).state, 'read');
  assert.deepEqual(ids(out.fresh), [c.id]);
  assert.deepEqual([ib.counts.unread, ib.counts.important, ib.counts.badge], [2, 1, 2]);
});

test('the person\'s own change is drawn at once; an answer from before it does not undo it; a refusal takes it back', () => {
  const ib = new Inbox();
  const a = row({ seq: 2, level: 'quiet' }), b = row({ seq: 3 });
  ib.applyList({ items: [a, b], seq: 3 });
  assert.deepEqual(ib.local([a.id], 'read'), [a.id]);
  assert.equal(ib.rows.get(a.id).state, 'read', 'a quiet one is read once it was opened');
  ib.applySweep({ items: [a], seq: 3 }); // a sweep that left before the change
  assert.equal(ib.rows.get(a.id).state, 'read', 'the same seq is the old state: the drawn change stays');
  ib.applySweep({ items: [{ ...a, state: 'read', seq: 4 }], seq: 4 });
  assert.equal(ib.rows.get(a.id).local, undefined, 'xbind\'s word replaces the drawn change');
  ib.local([b.id], 'dismiss');
  assert.equal(ib.rows.has(b.id), false);
  ib.applySweep({ items: [b], seq: 4 });
  assert.equal(ib.rows.has(b.id), false, 'an older answer still holding it live doesn\'t bring it back');
  ib.revert([b.id]);
  assert.equal(ib.rows.get(b.id).state, 'unread', 'refused: as it was');
  ib.applyHistory({ items: [{ ...row({ level: 'quiet' }), id: 'n_q', state: 'resolved', seq: 1 }, { ...row(), id: 'n_h', state: 'dismissed', away: { web: 7, app: 8 }, seq: 1 }] });
  ib.local(['n_q', 'n_h'], 'restore');
  assert.equal(ib.rows.get('n_q').state, 'read', 'a quiet row comes back read');
  assert.equal(ib.rows.get('n_h').state, 'unread', 'any other stands again');
  assert.deepEqual(ib.rows.get('n_h').away, { web: 0, app: 8 }, '…here: the phone keeps its own');
  assert.equal(ib.history.has('n_h'), false);
});

test('opening one that isn\'t quiet says so and ends nothing; a second opening changes nothing', () => {
  const ib = new Inbox(), a = row({ seq: 2 });
  ib.applyList({ items: [a], seq: 2 });
  assert.deepEqual(ib.local([a.id], 'read', 50), [a.id]);
  assert.deepEqual([ib.rows.get(a.id).state, ib.rows.get(a.id).opened, stands(ib.rows.get(a.id))], ['unread', 50, true]);
  assert.deepEqual(ib.local([a.id], 'read', 60), []);
});

test('history: a page of history rows held apart; a row brought back since is not listed twice', () => {
  const ib = new Inbox();
  const live = row({ seq: 9, state: 'read' });
  ib.applyList({ items: [live], seq: 9 });
  ib.applyHistory({ items: [{ ...live, state: 'dismissed', seq: 5 }, row({ state: 'expired', seq: 4 }), row({ state: 'unread', seq: 3 })], cursor: 'c1' });
  assert.equal(ib.past().length, 1, 'the restored row and a live row are not history');
  assert.equal(ib.historyCursor, 'c1');
  const out = ib.applySweep({ items: [{ ...live, state: 'dismissed', seq: 12 }], seq: 12 });
  assert.equal(out.changed, true);
  assert.equal(ib.history.get(live.id).state, 'dismissed', 'once history is held, a row that leaves the inbox goes there');
});

test('the list: what waits, then what to know, then what is quiet; the last two by source and place, important first', () => {
  const rows = [
    row({ id: 'a', group: { key: 'c=1', title: 'Offsite' }, updated: 10, opened: 11 }),
    row({ id: 'b', group: { key: 'c=1', title: 'Offsite' }, updated: 20 }),
    row({ id: 'c', updated: 5 }),
    row({ id: 'd', source: 'xbin', sender: 'xbin', tile: 'apps/x', group: { key: 'agent/s1', title: 'fix the build' }, needs: true, updated: 1 }),
    row({ id: 'e', source: 'wsagent', sender: 'wsagent', tile: '', group: { key: 'xbin/agent', title: 'Your workspace agent' }, updated: 30, level: 'quiet', state: 'read' }),
    row({ id: 'f', source: 'apps/mail', tile: 'apps/mail', level: 'important', updated: 2 }),
    row({ id: 'g', source: 'xbin', sender: 'xbin', tile: 'apps/x', group: { key: 'agent/s2', title: '' }, updated: 25, level: 'quiet' }),
    row({ id: 'h', needs: true, level: 'quiet', updated: 90 }),
    row({ id: 'i', needs: true, level: 'important', updated: 3 }),
    row({ id: 'j', level: 'quiet', updated: 40, state: 'read' }),
    row({ id: 'k', state: 'read', updated: 41 }),
  ].map(cleanRow);
  const [needs, know, quiet, ...no] = partsOf(rows, { titleOf: (p) => ({ 'apps/cal': 'Calendar' }[p] || '') });
  assert.deepEqual([needs.kind, know.kind, quiet.kind, no], ['needs', 'know', 'quiet', []]);
  assert.deepEqual(ids(needs.rows), ['i', 'h', 'd'], 'what waits is one list, a muted tile\'s too, important first');
  assert.equal(needs.sources, null);
  assert.deepEqual(know.sources.map((s) => s.source), ['apps/mail', 'apps/cal'], 'a source with an important row first');
  const cal = know.sources[1];
  assert.equal(cal.title, 'Calendar');
  const drawn = (s) => s.blocks.map((b) => [b.key, b.title, b.rows.map((x) => [x.row.id, x.place].filter(Boolean).join(' '))]);
  assert.deepEqual(drawn(cal), [['c=1', 'Offsite', ['b', 'a']], ['', '', ['c']]], 'a place with several rows is a block of its own');
  assert.equal(know.sources[0].title, 'mail', 'no title: the path\'s last part');
  assert.deepEqual(quiet.sources.map((s) => [s.source, ids(s.rows)]), [['xbin', ['g']], ['apps/cal', ['k', 'j']], ['wsagent', ['e']]], 'what is quiet: not opened yet first; with it one read before D438');
  assert.deepEqual(drawn(quiet.sources[0]), [['', '', ['g agent/s2']]], 'a place with one row is said beside it; one without a title by its key');
  assert.deepEqual(drawn(quiet.sources[2]), [['', '', ['e']]], '…and not when it is the source\'s own name');
  assert.deepEqual([aboutTitle(rows[3], () => 'Export'), aboutTitle(rows[4], () => 'x')], ['Export', 'Your workspace agent'], 'xbind\'s row about a tile is told by the tile');
  assert.deepEqual(partsOf(rows.filter((r) => kindOf(r) === 'quiet')).map((p) => p.kind), ['quiet'], 'a part with nothing in it isn\'t there');
  assert.deepEqual(sourcesOf(rows, () => '').map((s) => [s.source, s.n]), [['apps/cal', 7], ['apps/mail', 1], ['xbin', 2], ['wsagent', 1]], 'by title: cal, mail, xbin, Your workspace agent');
});

test('filters and selectors', () => {
  const rows = [row({ id: 'u' }), row({ id: 'r', state: 'read' }), row({ id: 'w', needs: true, state: 'read', source: 'xbin', group: { key: 'agent/s' } }), row({ id: 'i', level: 'important', source: 'apps/b' })].map(cleanRow);
  assert.deepEqual(ids(filterRows(rows, { filter: 'needs' })), ['w']);
  assert.deepEqual(ids(filterRows(rows, { filter: 'know' })), ['u', 'i']);
  assert.deepEqual(ids(filterRows(rows, { filter: 'quiet' })), ['r']);
  assert.deepEqual(ids(filterRows(rows, { filter: 'all', source: 'apps/b' })), ['i']);
  assert.deepEqual(ids(select(rows, { source: 'xbin', group: 'agent/s' })), ['w']);
  assert.deepEqual(ids(select(rows, { ids: ['r', 'zz'] })), ['r']);
  assert.equal(select(rows, { all: true }).length, 4);
});

test('where each link form leads, in the shell and as a plain link', () => {
  assert.deepEqual(targetOf({ link: 'c/apps/cal/#c=42', tile: 'apps/cal' }), { kind: 'tile', tile: 'apps/cal', at: 'c=42', href: '/?tile=apps/cal&at=c%3D42' });
  assert.deepEqual(targetOf({ link: 'c/apps/cal/', tile: 'apps/cal' }), { kind: 'tile', tile: 'apps/cal', at: '', href: '/?tile=apps/cal' });
  assert.equal(targetOf({ link: 'c/apps/cal/inbox?x=1#m/7', tile: 'apps/cal' }).at, 'm/7', 'a path inside the tile: its fragment is the place');
  assert.equal(targetOf({ link: 'c/apps/cal/inbox?x=1#m/7', tile: 'apps/cal' }).tile, 'apps/cal', 'the row names its tile');
  assert.equal('query' in targetOf({ link: 'c/apps/cal/inbox?x=1#m/7', tile: 'apps/cal' }), false, 'a query of a path inside it is not its page\'s');
  assert.deepEqual(targetOf({ link: 'c/apps/cal/?order=17&by=a%2Fb#top', tile: 'apps/cal' }), { kind: 'tile', tile: 'apps/cal', at: 'top', query: 'order=17&by=a%2Fb', href: '/?tile=apps/cal&q=order%3D17%26by%3Da%252Fb&at=top' });
  assert.equal(targetOf({ link: 'c/apps/cal?order=17', tile: '' }).query, 'order=17');
  assert.equal(targetOf({ link: 'c/apps/../x/', tile: '' }).kind, 'none', 'dot segments: nothing');
  assert.deepEqual(targetOf({ link: 'agent/s_1-x', tile: 'apps/x' }), { kind: 'session', tile: 'apps/x', session: 's_1-x', href: '/?tile=apps/x&session=s_1-x' });
  assert.equal(targetOf({ link: 'agent/s1', tile: '' }).kind, 'none', 'a session link without its tile');
  assert.deepEqual(targetOf({ link: 'xbin/agent#r=abc123' }), { kind: 'wsagent', review: ['request', 'abc123'], href: '/xbin/agent?request=abc123' });
  assert.deepEqual(targetOf({ link: 'xbin/agent#cs=ff00' }).review, ['changeset', 'ff00']);
  assert.equal(targetOf({ link: 'xbin/agent#cs=ff00' }).href, '/xbin/agent?changes=ff00');
  assert.deepEqual(targetOf({ link: 'xbin/agent#needs' }), { kind: 'wsagent', view: 'needs', href: '/xbin/agent?view=needs' });
  // a conversation (D347): the dock on it; the plain link is the notification's own fragment, which /xbin/agent reads
  assert.deepEqual(targetOf({ link: 'xbin/agent#c=1099511627790' }), { kind: 'wsagent', conversation: '1099511627790', href: '/xbin/agent#c=1099511627790' });
  assert.deepEqual(targetOf({ link: 'xbin/agent#c=k9' }), { kind: 'wsagent', href: '/xbin/agent' }, 'a conversation is digits: anything else is the dock');
  assert.deepEqual(targetOf({ link: 'xbin/partitions' }), { kind: 'page', page: 'partitions', href: '/xbin/partitions' });
  assert.deepEqual(targetOf({ link: 'xbin/partitions', tile: 'apps/notes' }), { kind: 'page', page: 'partitions', href: '/xbin/partitions#tile=apps/notes' }, 'a notice about a tile: the page at its card');
  // a scheduled job: the shell's own link to its Scheduled tab with the job open (route.js ?tile=&job=)
  assert.deepEqual(targetOf({ link: 'agent-jobs/0a1b2c3d4e5f6071', tile: 'apps/crm' }), { kind: 'jobs', tile: 'apps/crm', job: '0a1b2c3d4e5f6071', href: '/?tile=apps/crm&job=0a1b2c3d4e5f6071' });
  assert.equal(targetOf({ link: 'agent-jobs/j7', tile: 'apps/crm' }).kind, 'none', 'not a job id as xbind mints them');
  // the door's notify_user (D343): a tile's row that opens the session it came from
  assert.deepEqual(targetOf({ sender: 'tile', source: 'apps/crm', link: 'agent/s_77', tile: 'apps/crm' }), { kind: 'session', tile: 'apps/crm', session: 's_77', href: '/?tile=apps/crm&session=s_77' });
  assert.equal(targetOf({ link: 'https://evil.example/' }).kind, 'none', 'nothing but the workspace-relative forms');
  assert.equal(targetOf({ link: '' }).kind, 'none');
});

test('somebody else ended a session: the row its own window says as well, and no other', () => {
  const row = { sender: 'xbin', link: 'agent/s1', ref: 'agent:s1:ended', kind: 'agent.turn' };
  assert.equal(saidThere(row), true);
  for (const x of [{ ref: 'agent:s1:turn' }, { ref: 'agent:s2:ended' }, { sender: 'tile' }, { link: 'c/apps/x/' }]) assert.equal(saidThere({ ...row, ...x }), false, JSON.stringify(x));
});

test('a place on screen is a row\'s own only when it is what the row leads to', () => {
  const r = (o) => cleanRow(row(o)), ask = r({ link: 'agent/s9', source: 'xbin', group: { key: 'agent/s9' } });
  assert.equal(atPlace({ source: 'xbin', group: 'agent/s9' }, ask), true, 'the session\'s transcript');
  assert.equal(atPlace({ source: 'apps/cal', group: 'agent/s9' }, ask), false, 'another source\'s rows there');
  assert.equal(atPlace({ link: 'agent/s9' }, ask), true);
  const run = r({ link: 'agent/s9', source: 'xbin', tile: 'apps/x', group: { key: 'agent-jobs/0a1b2c3d' } });
  assert.equal(atPlace({ source: 'xbin', tile: 'apps/x', group: 'agent-jobs/0a1b2c3d' }, run), false, 'the job\'s line in a list, when it leads to the run\'s session');
  assert.equal(atPlace({ source: 'xbin', tile: 'apps/x', group: 'agent-jobs/0a1b2c3d' }, r({ ...run, link: 'agent-jobs/0a1b2c3d' })), true);
  const req = r({ link: 'xbin/agent#r=ff01', sender: 'wsagent', source: 'wsagent' });
  assert.equal(atPlace({ source: 'wsagent' }, req), false, 'the agent\'s dock being open isn\'t the request being there');
  assert.equal(atPlace({ link: 'xbin/agent#r=ff01' }, req), true);
  const at = r({ link: 'c/apps/cal/#c=42' });
  assert.equal(atPlace({ link: 'c/apps/cal/#c=42' }, at), true);
  assert.equal(atPlace({ link: 'c/apps/cal/#c=42&m=7' }, at), true, 'further in there');
  assert.equal(atPlace({ link: 'c/apps/cal/#c=421' }, at), false);
  assert.equal(atPlace({ link: 'c/apps/cal/#c=42' }, r({ link: 'c/apps/cal/' })), false, 'one that names no place in its tile: nobody can say it is seen');
  assert.equal(atPlace({ link: '' }, r({ link: '' })), false);
});

test('pop-ups: everything that isn\'t quiet and wasn\'t put away has one, whatever happens but its end', () => {
  const p = new Popups({ max: 3, ttl: 1000 }), at = (rows, now = 0) => p.shown(rows.map(cleanRow), now).items.map((x) => x.id);
  const normal = row({ id: 'n' }), quiet = row({ id: 'q', level: 'quiet' }), know = row({ id: 'k', opened: 3, updated: 1 });
  assert.deepEqual(at([normal, quiet, know]), ['n', 'k'], 'as a page opens: opened ones too, never a quiet one');
  assert.deepEqual(at([normal, know], 9e9), ['n', 'k'], 'time ends none');
  for (const state of ['dismissed', 'resolved', 'expired', 'read']) assert.deepEqual(at([{ ...normal, state }]), [], state);
  p.held = new Set(['n']);
  assert.deepEqual(at([normal, know]), ['k'], 'its place on screen: held back');
  assert.equal(p.shown([normal, know].map(cleanRow)).more, 0, '…and not counted among the rest');
  p.held = new Set();
  assert.deepEqual(at([normal, know]), ['n', 'k'], '…and there again');
});

test('pop-ups: one that came is whole, then a line; a pointer on them, or a page nobody sees, keeps it whole', () => {
  const p = new Popups({ ttl: 1000 }), r = cleanRow(row({ id: 'n' })), whole = (now) => p.shown([r], now).items[0].whole;
  assert.equal(whole(0), false, 'there when the page opened: a line');
  assert.equal(p.arrive(r, 10), true);
  assert.equal(p.next(), 1010);
  assert.equal(whole(1000), true);
  assert.equal(whole(1010), false);
  assert.equal(p.next(), 0);
  p.arrive(r, 2000);
  p.hold(true, 2100);
  assert.equal(p.next(), 0);
  assert.equal(whole(99_000), true);
  p.arrive({ ...r, id: 'x' }, 99_000);
  p.hold(false, 100_000);
  assert.equal(p.next(), 101_000, 'both have their time again');
  assert.equal(whole(101_000), false);
  assert.equal(p.arrive(cleanRow(row({ level: 'quiet' }))), false);
  p.held = new Set(['n']);
  assert.equal(p.arrive(r), false, 'it came where the person is looking: a line when they leave');
});

test('pop-ups: three at most, important first, then what waits, then the newest; the rest counted', () => {
  const p = new Popups({ max: 3, ttl: 1000 });
  const rows = [row({ id: 'k1', updated: 50 }), row({ id: 'k2', updated: 60 }), row({ id: 'w', needs: true, updated: 5 }), row({ id: 'i', level: 'important', updated: 4 }), row({ id: 'iw', level: 'important', needs: true, updated: 3 }), row({ id: 'q', level: 'quiet' })].map(cleanRow);
  const at = (now = 0) => { const s = p.shown(rows, now); return [...s.items.map((x) => x.id + (x.whole ? '!' : '')), s.more].join(' '); };
  assert.equal(at(), 'iw i w 2');
  p.arrive(rows[0], 0);
  assert.equal(at(1), 'iw i k1! 2', 'one that just came is seen, in the last one\'s place…');
  p.arrive(rows[1], 0);
  assert.equal(at(1), 'iw i k2! 2', '…one of them: the newest');
  assert.equal(at(1000), 'iw i w 2', '…and is one of the rest after');
  p.busy.add('w');
  p.arrive(cleanRow(row({ id: 'i2', level: 'important', updated: 99 })), 1000);
  rows.push(cleanRow(row({ id: 'i2', level: 'important', updated: 99, count: 1 })));
  assert.equal(at(1001), 'iw i2! w 3', 'one the person is answering is taken from them by nothing');
  p.held = new Set(['w']);
  assert.equal(at(1001), 'iw i2! w 3');
  rows.find((r) => r.id === 'w').state = 'resolved';
  p.shown(rows, 5000);
  assert.equal(p.busy.size, 0, 'done: nobody answers it any more');
});

test('how a row in the web\'s history ended', () => {
  const how = (o) => { const e = endedOf(cleanRow(row(o))); return [e.how, e.word]; };
  assert.deepEqual(how({ state: 'resolved', via: 'source' }), ['done', 'Done']);
  assert.deepEqual(how({ state: 'resolved', via: 'device:ph-1' }), ['done', 'Done'], 'its button pressed on the phone');
  assert.deepEqual(how({ state: 'expired', via: 'auto' }), ['expired', 'Expired']);
  assert.deepEqual(how({ state: 'dismissed', via: 'web', away: { web: 5 } }), ['here', 'Dismissed']);
  assert.deepEqual(how({ state: 'dismissed', via: 'device:ph-1', level: 'quiet' }), ['phone', 'On the phone'], 'a quiet one is one for both');
  assert.deepEqual(how({ state: 'dismissed', via: 'device:ph-1', away: { web: 5, app: 6 } }), ['here', 'Dismissed'], 'here, then on the phone');
  assert.equal(endedOf(cleanRow(row({ state: 'dismissed', via: 'device:ph-1', away: { web: 5, app: 6 } }))).about, 'Dismissed here and on the phone');
  assert.deepEqual(how({ state: 'dismissed', via: 'auto', level: 'quiet' }), ['expired', 'Expired'], 'a quiet one\'s week');
  assert.deepEqual(how({ state: 'dismissed', via: 'limit' }), ['expired', 'Expired']);
});

test('a picture comes from xbind\'s own route for that row, or not at all; the name beside it once', () => {
  const pic = (picture, o = {}) => cleanRow(row({ id: 'n_0p6v', picture, ...o })).picture;
  assert.equal(pic('/api/xbin/notifications/n_0p6v/picture?c=3'), '/api/xbin/notifications/n_0p6v/picture?c=3');
  assert.equal(pic('/api/xbin/notifications/n_0p6v/picture'), '/api/xbin/notifications/n_0p6v/picture');
  for (const bad of ['https://evil.example/p.png', '//evil.example/', 'data:image/png;base64,AA', '/api/xbin/notifications/n_other/picture', '/api/xbin/notifications/n_0p6v/picture?c=3&x=1',
    '/api/xbin/notifications/n_0p6v/picture/../../x', '/api/apps/mail/p.png', 7, null]) assert.equal(pic(bad), '', String(bad));
  assert.equal(pic('/api/xbin/notifications/../../api/apps/x/picture', { id: '../../api/apps/x' }), '');
  const who = (title, name) => whoOf(cleanRow(row({ title, person: { name } })));
  assert.equal(who('Lunch on Friday?', 'Ann Smith'), 'Ann Smith');
  assert.equal(who('Ann Smith: lunch on Friday?', 'Ann Smith'), '');
  assert.equal(who('Lunch?', undefined), '');
});

test('ago: a short age, then the date', () => {
  const now = Date.UTC(2026, 11, 16, 12, 0, 0) / 1000;
  assert.equal(ago(now - 10, now), 'now');
  assert.equal(ago(now - 300, now), '5m');
  assert.equal(ago(now - 3 * 3600, now), '3h');
  assert.equal(ago(now - 2 * 86400, now), '2d');
  assert.match(ago(now - 20 * 86400, now), /^Nov 2[56]$/);
  assert.match(ago(now - 400 * 86400, now), /2025$/);
  assert.equal(ago(0, now), '');
});

// ---- a row whose tile is switched off or no longer in the workspace (D351) ----
import { reachOf, tileReach, reachWords, goneOf } from '../web/inbox-model.js';
import { dateWords } from '../web/tile-delete-words.js';
import { parseRoute } from '../workspace-template/shell/route.js';

test('xbind\'s row about a deleted tile opens the admin console at its Deleted tiles row: a fragment with "="', () => {
  const id = 'd20261216T101500Z-0a1b2c3d';
  const r = cleanRow(row({ sender: 'xbin', source: 'xbin', tile: 'apps/gone', group: { key: `xbin/deleted/${id}`, title: 'apps/gone' }, link: `c/tiles/admin/#deleted=${id}` }));
  const t = targetOf(r);
  assert.deepEqual(t, { kind: 'tile', tile: 'tiles/admin', at: `deleted=${id}`, href: `/?tile=tiles/admin&at=deleted%3D${id}` }, 'the link\'s tile, not the row\'s (the deleted one)');
  assert.deepEqual(parseRoute(t.href.slice(1)), { screen: '', tile: 'tiles/admin', at: `deleted=${id}` }, 'the shell\'s link grammar reads it back whole');
  // the admin console is there: no mark, and opening it lands as any tile link does
  const ts = (p) => (p === 'apps/gone' ? { state: 'gone' } : null);
  assert.equal(reachOf(r, ts), null);
});

test('a row\'s tile switched off or gone: the tile its link leads to, the mark, and what opening it says', () => {
  const states = { 'apps/off': { state: 'disabled' }, 'apps/hid': { state: 'hidden' }, 'apps/gone': { state: 'gone' },
    'apps/del': { state: 'gone', at: '2026-12-14T09:00:00Z', wipesAt: '2026-12-21T09:00:00Z' }, 'apps/on': null };
  const ts = (p) => states[p] ?? null;
  const at = (link, tile, extra = {}) => reachOf(cleanRow(row({ link, tile, source: tile, ...extra })), ts);
  assert.equal(at('c/apps/on/#x', 'apps/on'), null, 'a listed tile: nothing');
  assert.deepEqual(at('c/apps/off/#lead/4', 'apps/off'), { tile: 'apps/off', state: 'disabled', at: '', wipesAt: '', wiping: false, opens: true });
  assert.equal(at('c/apps/hid/', 'apps/hid').state, 'hidden');
  assert.deepEqual(at('c/apps/del/#a=1', 'apps/del'), { tile: 'apps/del', state: 'gone', at: '2026-12-14T09:00:00Z', wipesAt: '2026-12-21T09:00:00Z', wiping: false, opens: true });
  assert.equal(at('agent/s_9', 'apps/gone', { sender: 'xbin', source: 'xbin' }).tile, 'apps/gone', 'a session on a gone tile (xbind\'s row)');
  assert.equal(at('agent-jobs/0a1b2c3d4e5f6071', 'apps/off', { sender: 'xbin', source: 'xbin' }).state, 'disabled', 'a job of a switched-off tile');
  assert.deepEqual(at('xbin/partitions', 'apps/gone', { sender: 'xbin', source: 'xbin' }), { tile: 'apps/gone', state: 'gone', at: '', wipesAt: '', wiping: false, opens: false },
    'a notice about a deleted tile\'s partitions: marked, but it opens xbind\'s page, which says what it says');
  assert.equal(at('xbin/agent#needs', '', { sender: 'wsagent', source: 'wsagent' }), null, 'nothing of a tile');
  assert.equal(reachOf(cleanRow(row({ link: 'c/apps/gone/', tile: 'apps/gone' })), null), null, 'no host state (an older shell): nothing is said');
  assert.equal(reachOf(cleanRow(row({ link: 'c/apps/gone/', tile: 'apps/gone' })), () => { throw new Error('x'); }), null, 'a host that throws: nothing');
  assert.equal(tileReach('apps/on', ts), null);
  assert.equal(tileReach('', ts), null);
  assert.equal(tileReach('apps/x', () => ({ state: 'enabled' })), null, 'only the three states count');

  // the dates as every surface of a delete says them (tile-delete-words.js dateWords: "Mon 14 Dec 2026")
  assert.deepEqual(reachWords(at('c/apps/del/', 'apps/del')), { mark: 'deleted', line: `apps/del was deleted on ${dateWords('2026-12-14T09:00:00Z')}; it can be restored until ${dateWords('2026-12-21T09:00:00Z')}.` });
  assert.match(reachWords(at('c/apps/del/', 'apps/del')).line, /^apps\/del was deleted on \w{3} 1[34] Dec 2026; it can be restored until \w{3} 2[01] Dec 2026\.$/);
  assert.deepEqual(reachWords(at('c/apps/gone/', 'apps/gone')), { mark: 'no longer here', line: 'apps/gone is no longer in this workspace, or isn\'t shared with you.' });
  assert.deepEqual(reachWords(at('c/apps/off/', 'apps/off')),
    { mark: 'switched off', line: 'apps/off is switched off (disabled): an admin enables it again in the admin console. Its terminals and agent sessions keep working.' });
  assert.equal(reachWords({ tile: 'apps/del', state: 'gone', at: '2026-12-14T09:00:00Z', wipesAt: '2026-12-21T09:00:00Z', wiping: true }).line,
    `apps/del was deleted on ${dateWords('2026-12-14T09:00:00Z')}.`, 'a wipe running: no restore offered');
  assert.deepEqual(reachWords(null), { mark: '', line: '' });
  // a host's record → its answer: the commit's time, the wipe's own once it has one
  assert.deepEqual(goneOf(null), { state: 'gone' });
  assert.deepEqual(goneOf({ at: 'a', committed: 'c', wipesAt: 'w', wipe: { at: 'w2', state: 'wiping' } }), { state: 'gone', at: 'c', wipesAt: 'w2', wiping: true });
  assert.deepEqual(goneOf({ at: 'a', wipesAt: 'w' }), { state: 'gone', at: 'a', wipesAt: 'w', wiping: false });
});

test('a deleted tile\'s rows stay listed, grouped under it, titled by its path, and filtered as any other', () => {
  const rows = [row({ source: 'apps/gone', tile: 'apps/gone', link: 'c/apps/gone/#x', group: { key: 'k', title: 'Lead 4' } }), row({ source: 'apps/gone', tile: 'apps/gone', state: 'read' })].map(cleanRow);
  const ib = new Inbox();
  ib.applyList({ items: rows, counts: countsOf(rows), seq: 99 });
  assert.equal(ib.live().length, 2, 'nothing drops a row whose tile is gone');
  const [know, quiet] = partsOf(ib.live(), { titleOf: () => '' });
  assert.deepEqual(know.sources.map((s) => [s.source, s.title, s.tile]), [['apps/gone', 'gone', 'apps/gone']], 'no title known: its last part (the heading shows the path beside it)');
  assert.equal(quiet.rows.length, 1);
});

// a tile's buttons (D423)
test('buttons: taken whole and well-formed or not at all; never anything but how they look', () => {
  const ok = [{ id: 'archive', label: 'Archive', icon: 'archive', call: { path: '/api/x' }, path: '/api/x' }, { id: 'reply', label: 'Reply…', input: { button: 'Send' } },
    { id: 'del', label: 'Delete', destructive: true }, { id: 'see', label: 'See', open: 'c/apps/cal/#m' }];
  const r = cleanRow(row({ actions: ok }));
  assert.deepEqual(r.actions, [
    { id: 'archive', label: 'Archive', icon: 'archive', destructive: false, open: '', input: null },
    { id: 'reply', label: 'Reply…', icon: '', destructive: false, open: '', input: { placeholder: '', button: 'Send' } },
    { id: 'del', label: 'Delete', icon: '', destructive: true, open: '', input: null },
    { id: 'see', label: 'See', icon: '', destructive: false, open: 'c/apps/cal/#m', input: null }]);
  for (const bad of [undefined, 'x', [...ok, ok[0]], [ok[0], ok[0]], [ok[0], { id: 'x' }], [{ id: '', label: 'x' }], [{ id: 'x', label: ' ' }], [null]]) {
    assert.deepEqual(cleanRow(row({ actions: bad })).actions, []);
  }
  assert.equal(cleanRow(row({ acted: { action: 'a', state: 'exploded' } })).acted, null);
});

test('buttons: what a row says of a press, here or elsewhere, and only of the send it was of', () => {
  const at = (acted, o = {}) => cleanRow(row({ actions: [{ id: 'archive', label: 'Archive' }], acted, ...o }));
  assert.deepEqual(actOf(at(undefined)), { busy: '', why: '', did: '' });
  assert.deepEqual(actOf(at({ action: 'archive', state: 'running', via: 'device:ph' })), { busy: 'archive', why: '', did: '' });
  assert.deepEqual(actOf(at({ action: 'archive', state: 'failed', why: 'cal answered 500.' })), { busy: '', why: 'cal answered 500.', did: '' });
  assert.deepEqual(actOf(at({ action: 'archive', state: 'done' }, { state: 'resolved' })), { busy: '', why: '', did: 'Archive' });
  const failed = at({ action: 'archive', state: 'failed', why: 'cal answered 500.' }, { count: 2 });
  assert.equal(actOf(failed, { busy: 'archive', why: '', count: 2 }).busy, 'archive', 'pressed again here');
  assert.equal(actOf(failed, { busy: 'archive', why: '', count: 2 }).why, '');
  assert.equal(actOf(failed, { busy: '', why: 'cal is switched off', count: 2 }).why, 'cal is switched off', 'a refusal here is the newest word');
  assert.equal(actOf(failed, { busy: '', why: 'cal is switched off', count: 1 }).why, 'cal answered 500.', 'of an earlier send: not said');
});

test('buttons: a press done takes the row out; a failure keeps it and raises no new popup', () => {
  const ib = new Inbox();
  const a = row({ seq: 5, actions: [{ id: 'archive', label: 'Archive' }] });
  ib.applyList({ items: [a], seq: 5 });
  let out = ib.applySweep({ items: [{ ...a, seq: 6, acted: { action: 'archive', state: 'failed', why: 'x' } }], seq: 6 });
  assert.deepEqual(out.fresh, []);
  assert.equal(ib.live()[0].acted.state, 'failed');
  ib.put({ ...a, seq: 8, state: 'resolved', acted: { action: 'archive', state: 'done' } });
  assert.deepEqual(ib.live(), []);
});

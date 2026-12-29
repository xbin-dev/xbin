// hack/several.test.mjs — a session on several tiles as the window knows it
// (web/several.js, web/several-live.js, the Agent tab's web/agent-diffs.js and
// the kit's groupFiles): whose tab is where, what it is called, what the list
// of tiles offers, which tile a call is about, what each tile changed and is
// doing. What it looks like is the harness's severalTiles pass.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as M from '../web/several.js';
import { changesOf, TileStates } from '../web/several-live.js';
import { whyLine } from '../web/build-why.js';
import { placeOf } from '../web/several-place.js';
import { needs } from '../web/agent-chrome-words.js';
import { groupFiles } from '../web/chat/tools.js';
import { FileDiffs, inlinePart, diffURL } from '../web/agent-diffs.js';
import { tabsFrom, claimTab } from '../web/term-sessions.js';
import { homeSetWords } from '../web/agent-signins.js';

const SIX = ['apps/orders', 'apps/invoices', 'apps/shop', 'apps/stock', 'crm/leads', 'lib/items'];

test('the set: the first tile first, the others sorted, each once', () => {
  assert.deepEqual(M.setOf('apps/orders', ['apps/shop', 'apps/invoices', 'apps/orders', 'apps/shop', '', null]), ['apps/orders', 'apps/invoices', 'apps/shop']);
  assert.deepEqual(M.setOf('apps/orders', []), ['apps/orders']);
});

test('its tab is in the first tile\'s window; in the others\' it is a row; one on a single tile says nothing of it', () => {
  const one = { id: 'a', cwd: 'apps/shop' }, six = { id: 'b', cwd: 'apps/orders', tiles: SIX }, own = { id: 'c', cwd: 'apps/shop', tiles: ['apps/shop', 'apps/orders'] };
  assert.deepEqual(M.splitRows([one, six, own], 'apps/shop'), { own: [one, own], guests: [six] });
  assert.deepEqual(M.splitRows([six], 'apps/orders'), { own: [six], guests: [] });
  assert.deepEqual(M.splitRows(null, 'apps/orders'), { own: [], guests: [] });
  assert.equal(M.isGuest({ tiles: ['apps/orders'] }, 'apps/shop'), false);
  assert.equal(M.isGuest(six, 'apps/other'), false, 'a tile that is none of its');
  assert.equal(M.firstOf(six), 'apps/orders');
  assert.equal(M.firstOf(one), 'apps/shop');
  assert.deepEqual(M.tilesFields(one), {});
  assert.deepEqual(M.tilesFields({ tiles: ['x'] }), {});
});

test('an event of it is heard in the other tiles\' windows too, and nowhere else', () => {
  const e = { type: 'term', component: 'apps/orders', data: { op: 'status', id: 'b', tiles: SIX } };
  assert.equal(M.eventHere(e, 'apps/shop'), true);
  assert.equal(M.eventHere(e, 'apps/orders'), false, 'its own window hears it by its component');
  assert.equal(M.eventHere(e, 'apps/other'), false);
  assert.equal(M.eventHere({ ...e, data: { op: 'status', id: 'b' } }, 'apps/shop'), false);
  assert.equal(M.eventHere(null, 'apps/shop'), false);
});

test('a listing\'s tiles are on the tab, through a guess, a claim and a restart; a tab of one tile has no such member', () => {
  const row = { id: 's1', cwd: 'apps/orders', kind: 'agent', provider: 'claude', tiles: SIX };
  assert.deepEqual(tabsFrom([row], [])[0].tiles, SIX);
  assert.ok(!('tiles' in tabsFrom([{ ...row, tiles: undefined }], [])[0]));
  const starting = { key: 'k', ref: 'r', id: null, kind: 'agent', provider: 'claude', tiles: SIX };
  const [guess] = tabsFrom([row], [starting]);
  assert.deepEqual([guess.id, guess.key, guess.tiles], ['s1', 'k', SIX]);
  assert.deepEqual(claimTab([guess], 'k', 's1')[0].tiles, SIX);
  // restarted on one tile less: the listing's word, not the tab's
  assert.deepEqual(tabsFrom([{ ...row, tiles: SIX.slice(0, 2) }], [{ ...starting, id: 's1' }])[0].tiles, SIX.slice(0, 2));
});

test('its words: figures, no "·"', () => {
  assert.equal(M.setName(SIX), 'orders and 5 more');
  assert.equal(M.setName(['apps/orders']), 'orders');
  assert.deepEqual([M.setShort(SIX), M.setShort(['apps/orders'])], ['orders +5', 'orders']);
  assert.deepEqual([M.tilesWord(1), M.tilesWord(6)], ['1 tile', '6 tiles']);
  assert.deepEqual([M.worksOn(2), M.worksOn(6)], ['works here and on 1 more tile', 'works here and on 5 more tiles']);
  assert.equal(M.listWords(SIX, 3), 'apps/orders\napps/invoices\napps/shop\nand 3 more');
  assert.ok(![M.setName(SIX), M.worksOn(6), M.listWords(SIX)].some((s) => s.includes('·')));
});

test('short names: the end of the path that is nobody else\'s', () => {
  const n = M.shortNames(['apps/orders', 'crm/shop', 'team/shop', 'team/a/shop', 'shop']);
  assert.deepEqual([...n.values()], ['orders', 'crm/shop', 'team/shop', 'a/shop', 'shop']);
});

const VIEW = { tiles: [
  { tile: 'apps/orders', name: 'Orders', can: true }, // (the first: never in its own list)
  { tile: 'apps/shop', name: 'Shop', can: true, calls: true, near: true, others: ['bob', 'carol', 'dan'] },
  { tile: 'apps/stock', name: 'Stock', can: true, calls: true, calledBy: true, near: true },
  { tile: 'lib/items', name: 'Items', can: true, calledBy: true, others: ['bob'], trusted: true },
  { tile: 'apps/vault', name: 'Vault', can: false, why: "your account doesn't have terminal access to this tile", near: true, calls: true },
  { tile: 'zoo/x', can: true },
], last: ['apps/orders', 'lib/items', 'apps/vault', 'gone/tile'] };

test('the list: neighbours first as xbind says, the ticked ones lead, one that can\'t be had stays, one no longer listed can be taken out', () => {
  assert.deepEqual(M.pickerRows(VIEW, 'apps/orders').map((r) => r.tile), ['apps/shop', 'apps/stock', 'lib/items', 'apps/vault', 'zoo/x']);
  const on = M.pickerRows(VIEW, 'apps/orders', ['zoo/x', 'gone/tile']);
  assert.deepEqual(on.map((r) => r.tile), ['zoo/x', 'gone/tile', 'apps/shop', 'apps/stock', 'lib/items', 'apps/vault']);
  assert.equal(on[1].can, false);
  assert.equal(on[0].name, 'x', 'a name it has not is the end of its path');
  assert.deepEqual(M.pickerRows(null, 'apps/orders'), []);
});

test('one press each, those that tick something, never one that can\'t be had', () => {
  assert.deepEqual(M.presses(VIEW, 'apps/orders').map((p) => [p.label, ...p.tiles]), [
    ['Last time', 'lib/items'], ['Calls it', 'apps/shop', 'apps/stock'], ['It calls', 'apps/stock', 'lib/items'], ['Same folder', 'apps/shop', 'apps/stock']]);
  assert.deepEqual(M.presses({ tiles: [], last: [] }, 'x'), []);
  assert.equal(M.allOn(['a', 'b'], ['a']), true);
  assert.equal(M.allOn(['a'], ['a', 'b']), false);
  assert.equal(M.allOn(['a'], []), false);
});

test('what a row says beside its name', () => {
  assert.deepEqual(VIEW.tiles.map(M.relation), ['', 'calls it', 'both ways', 'called by it', 'calls it', '']);
  assert.deepEqual(VIEW.tiles.map(M.othersWord), ['', 'bob +2', '', 'bob', '', '']);
  assert.equal(M.whyShort(VIEW.tiles[4].why), 'no terminal access');
  assert.equal(M.whyShort("there is no such tile, or your account doesn't have terminal access to it"), 'no terminal access');
  assert.equal(M.whyShort('something new'), 'something new');
  assert.equal(M.whyShort(''), 'not available');
});

test('the search: every word, in the name, the path, what it is to this one, who edits it', () => {
  const rows = M.pickerRows(VIEW, 'apps/orders'), of = (q) => rows.filter((r) => M.matches(r, q)).map((r) => r.tile);
  assert.deepEqual(of('SHOP'), ['apps/shop']);
  assert.deepEqual(of('apps st'), ['apps/stock']);
  assert.deepEqual(of('bob'), ['apps/shop', 'lib/items']);
  assert.deepEqual(of('calls it'), ['apps/shop', 'apps/vault']);
  assert.deepEqual(of('  '), rows.map((r) => r.tile));
  assert.deepEqual(of('nothing'), []);
});

test('ticks: in and out, 50 with the first at most, what doesn\'t fit stays out and is said', () => {
  assert.deepEqual(M.tick(['a'], ['b', 'a'], true), { ticked: ['a', 'b'], full: false });
  assert.deepEqual(M.tick(['a', 'b'], ['b'], false), { ticked: ['a'], full: false });
  const many = Array.from({ length: 48 }, (_, i) => `t${i}`);
  const r = M.tick(many, ['x', 'y'], true);
  assert.deepEqual([r.ticked.length, r.ticked.at(-1), r.full], [M.MOST - 1, 'x', true]);
  assert.equal(M.sameSet(['a', 'b'], ['b', 'a']), true);
  assert.equal(M.sameSet(['a'], ['a', 'b']), false);
});

test('the keyboard: the arrows walk the rows from the search field, which keeps Home and End', () => {
  assert.equal(M.step(5, -1, 'ArrowDown'), 0);
  assert.equal(M.step(5, 4, 'ArrowDown'), 4);
  assert.equal(M.step(5, -1, 'ArrowUp'), 4);
  assert.equal(M.step(5, 0, 'ArrowUp'), 0);
  assert.equal(M.step(30, 2, 'PageDown'), 10);
  assert.equal(M.step(5, 2, 'Home'), -1);
  assert.equal(M.step(0, -1, 'ArrowDown'), -1);
});

test('chips: one line, whole ones only, room for the one that says how many more', () => {
  assert.equal(M.fitChips([50, 50, 50], 158, 4), 3);
  assert.equal(M.fitChips([50, 50, 50], 157, 4, 40), 2);
  assert.equal(M.fitChips([50, 50, 50], 60, 4, 40), 0);
  assert.equal(M.fitChips([], 60), 0);
});

test('which tile a call is about: by the path, wherever the workspace lies; a relative one starts in the first', () => {
  const at = (...p) => M.tileOfPaths(SIX, p);
  assert.equal(at('/home/x/ws/apps/shop/main.go'), 'apps/shop');
  assert.equal(at('/home/x/ws/apps/shop'), 'apps/shop');
  assert.equal(at('main.go', 'web/index.html'), 'apps/orders');
  assert.equal(at('../shop/main.go'), 'apps/shop');
  assert.equal(at('lib/items/API.md'), 'lib/items');
  assert.equal(at('main.go', '../shop/main.go'), '', 'two of them');
  assert.equal(at('/tmp/x'), '');
  assert.equal(at(), '');
  assert.equal(at('/ws/apps/shopping/x.go'), '', 'a name that only begins like one');
  assert.equal(M.tileOfPaths(['apps/a', 'apps/a/b'], ['/ws/apps/a/b/c.js']), 'apps/a/b', 'the longest');
  const cmd = (s) => M.tilesInText(SIX, s);
  assert.deepEqual(cmd('cd ../shop && go test ./...'), ['apps/shop']);
  assert.deepEqual(cmd('grep -rn items /ws/apps/shop /ws/lib/items/'), ['apps/shop', 'lib/items']);
  assert.deepEqual(cmd('go test ./...'), []);
});

test('a command that is asked for: what it names and where it runs; naming none, it may write in all', () => {
  const at = (s) => M.commandTiles(SIX, s);
  assert.deepEqual(at('printf a > note.txt; printf b > ../shop/note.txt'), ['apps/orders', 'apps/shop']);
  assert.deepEqual(at('cd ../shop && go test ./... > ../stock/log'), ['apps/shop', 'apps/stock']);
  assert.deepEqual(at("cd '/ws/lib/items'; make"), ['lib/items']);
  assert.deepEqual(at('cd /tmp && cp /ws/apps/shop/x .'), ['apps/shop']);
  assert.deepEqual(at('make release'), []);
});

test('why a shell on several tiles was refused, for a socket that is told nothing', () => {
  assert.equal(M.refusedTile(VIEW, ['apps/orders', 'apps/vault']), "apps/vault: your account doesn't have terminal access to this tile");
  assert.equal(M.refusedTile(VIEW, ['apps/orders', 'apps/shop']), '');
  assert.equal(M.refusedTile(null, ['apps/orders']), '');
});

const tool = (rec) => ({ kind: 'tool', rec: { diffs: [], ...rec } });
const F = (tile, path, add = 1, del = 0) => ({ tile, path, status: 'modified', add, del });

test('the lines each tile changed: the last turn that changed something; while one runs, what its calls said', () => {
  const old = { kind: 'changes', turn: 1, set: { files: [F('apps/orders', 'a.go', 9)] } };
  const last = { kind: 'changes', turn: 2, set: { files: [F('apps/orders', 'a.go', 3, 1), F('apps/shop', 'a.go', 2), F('apps/shop', 'b.go', 4, 4)] } };
  const done = changesOf([old, last, { kind: 'user' }, { kind: 'turn' }], SIX);
  assert.deepEqual([...done.by], [['apps/orders', { files: 1, add: 3, del: 1 }], ['apps/shop', { files: 2, add: 6, del: 4 }]]);
  assert.equal(done.block, last);
  const runs = changesOf([last, { kind: 'user' }, tool({ changed: { files: [F('apps/stock', 'x', 5)] } }), tool({ diffs: [{ path: '/ws/lib/items/i.py', add: 1, del: 2 }] }), tool({ diffs: [{ path: 'main.go', add: 1, del: 0 }] })], SIX);
  assert.deepEqual([...runs.by.keys()].sort(), ['apps/orders', 'apps/stock', 'lib/items']);
  assert.equal(runs.sofar, true);
  assert.equal(runs.block, null, 'its files are the turn\'s to show, once it has ended');
  // a turn that changed nothing leaves the one before it in sight; its own calls end at the turn's end
  assert.equal(changesOf([last, { kind: 'user' }, tool({}), { kind: 'turn' }], SIX).block, last);
  assert.equal(changesOf([tool({ changed: { files: [F('apps/stock', 'x', 5)] } }), { kind: 'turn' }, tool({ changed: { files: [F('apps/shop', 'x', 1)] } })], SIX).by.size, 1);
  assert.equal(changesOf([], SIX).by.size, 0);
});

test('which tile a card is about: what it changed, else what it names; a request says how many a command may reach', () => {
  const row = { tiles: SIX }, call = (rec) => ({ kind: 'tool', rec: { locations: [], diffs: [], rawInput: null, ...rec } }), perm = (tool) => ({ kind: 'perm', tool });
  assert.deepEqual(placeOf(row, call({ kind: 'read', rawInput: { file_path: '/ws/lib/items/API.md' } })), { name: 'items', title: 'lib/items' });
  assert.deepEqual(placeOf(row, call({ kind: 'edit', diffs: [{ path: '../shop/a.go' }] })), { name: 'shop', title: 'apps/shop' });
  assert.deepEqual(placeOf(row, call({ kind: 'execute', rawInput: { command: 'cat ../shop/a' }, changed: { files: [F('apps/stock', 'a'), F('apps/orders', 'b')] } })), { name: '2 tiles', title: 'apps/stock\napps/orders' });
  assert.equal(placeOf(row, call({ kind: 'execute', rawInput: { command: 'make' } })), null);
  assert.equal(placeOf(row, call({ kind: 'read', rawInput: { file_path: '/tmp/x' } })), null);
  assert.deepEqual(placeOf(row, perm({ kind: 'execute', command: 'make', rawInput: { command: 'make' } })), { name: '6 tiles', title: SIX.join('\n') });
  assert.equal(placeOf(row, perm({ kind: 'execute', command: 'cd ../shop && make', rawInput: {} })).name, 'shop');
  assert.deepEqual(placeOf(row, perm({ kind: 'execute', command: 'cp a ../shop/a', rawInput: {} })), { name: '2 tiles', title: 'apps/orders\napps/shop' }, 'the one it runs in counts');
  assert.equal(placeOf(row, perm({ kind: 'edit', rawInput: { file_path: 'main.go' } })).name, 'orders');
  assert.equal(placeOf(row, { kind: 'user' }), null);
  for (const one of [{}, { tiles: null }, { tiles: ['apps/x'] }, null]) assert.equal(placeOf(one, perm({ kind: 'execute', command: 'make' })), null, 'a session on one tile says nothing');
  assert.equal(placeOf({ tiles: ['a/x', 'crm/shop', 'team/shop'] }, call({ kind: 'read', rawInput: { file_path: '/ws/team/shop/a' } })).name, 'team/shop', 'two of one name: the end of the path that tells them apart');
});

test('what waits for the person says it by its tiles', () => {
  const rows = needs({ requests: [], changesets: [], sessions: [{ id: 's', cwd: 'apps/orders', tiles: SIX, providerName: 'Claude Code', pending: 1, created: '2026-12-29T10:00:00Z' }] });
  assert.equal(rows[0].title, 'Orders and 5 more: Claude Code asks permission');
});

test('a change set by tile; one of a session on one tile is one group that names none', () => {
  const g = groupFiles({ files: [F('apps/orders', 'a'), F('apps/shop', 'b', 2, 2), F('apps/orders', 'c', 4)] });
  assert.deepEqual(g.map((x) => [x.tile, x.files.length, x.add, x.del]), [['apps/orders', 2, 5, 0], ['apps/shop', 1, 2, 2]]);
  assert.deepEqual(groupFiles({ files: [{ path: 'a', add: 1, del: 0 }] }).map((x) => x.tile), ['']);
  assert.deepEqual(groupFiles(null), []);
});

test('a file\'s diff: its own tile\'s, never another\'s of the same path', async () => {
  const parts = [{ path: 'main.go', text: 'one' }];
  assert.equal(inlinePart(parts, false, 'main.go', 'apps/shop').text, 'one');
  assert.equal(inlinePart(parts, false, 'main.go', 'apps/shop', true), null, 'two tiles have it: nobody says whose this is');
  assert.equal(inlinePart([...parts, { path: 'apps/shop/main.go', text: 'two' }], false, 'main.go', 'apps/shop', true).text, 'two');
  assert.equal(diffURL('s1', { turn: 2 }, 'main.go', 'apps/shop'), '/api/xbin/term/sessions/s1/diff?turn=2&path=main.go&tile=apps%2Fshop');
  assert.equal(diffURL('s1', { turn: 2 }, 'main.go'), '/api/xbin/term/sessions/s1/diff?turn=2&path=main.go');
  const asked = [];
  const d = new FileDiffs({ fetch: async (u) => { asked.push(u); return { ok: true, text: async () => u, headers: { get: () => '' } }; } });
  const set = { files: [F('apps/orders', 'main.go'), F('apps/shop', 'main.go')], patch: { text: 'diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-a\n+b\n', truncated: false } };
  const get = (c) => d.get({ session: 's1', live: true }, { key: 'k' }, set, c, { turn: 2 });
  assert.equal(get(set.files[0]).state, 'loading');
  assert.equal(get(set.files[1]).state, 'loading');
  await new Promise((r) => setImmediate(r));
  assert.match(get(set.files[0]).text, /tile=apps%2Forders/);
  assert.match(get(set.files[1]).text, /tile=apps%2Fshop/);
  assert.equal(asked.length, 2);
});

test('what a tile is doing: the build, a failure with its words, another agent, the hold, live', () => {
  const s = new TileStates(SIX), of = (t, w) => s.of(t, w).key;
  assert.equal(of('apps/shop'), 'live');
  s.listing([{ path: 'apps/shop', backend: { state: 'failed' } }, { path: 'apps/stock', backend: { state: 'building' } }, { path: 'x', backend: { state: 'failed' } }]);
  assert.deepEqual([of('apps/shop'), of('apps/stock'), s.worst()], ['failed', 'building', 'failed']);
  assert.equal(s.event({ type: 'build-start', component: 'apps/shop' }), true);
  assert.equal(of('apps/shop'), 'building');
  s.listing([{ path: 'apps/shop', backend: { state: 'failed' } }]);
  assert.equal(of('apps/shop'), 'building', 'an event is newer than a listing');
  s.event({ type: 'backend-starting', component: 'apps/shop' });
  assert.equal(of('apps/shop'), 'starting');
  s.event({ type: 'build-error', component: 'apps/shop', text: 'build failed:\n# shop/backend\n./main.go:3: undefined: x\nmore' }); // as xbind says it
  assert.deepEqual([s.of('apps/shop').word, s.of('apps/shop').title], ['failed', './main.go:3: undefined: x']);
  s.event({ type: 'build-ok', component: 'apps/shop' }); s.event({ type: 'build-ok', component: 'apps/stock' });
  assert.deepEqual([of('apps/shop'), s.worst()], ['live', '']);
  // the hold: this session's own turn is one of the sessions while it runs
  s.event({ type: 'hold', component: 'apps/shop', data: { held: true, changed: 2, sessions: 1 } });
  assert.deepEqual([of('apps/shop', true), of('apps/shop', false)], ['held', 'other']);
  assert.match(s.of('apps/shop', true).title, /^2 files saved, live when the turn ends$/);
  s.event({ type: 'hold', component: 'apps/shop', data: { held: true, changed: 2, sessions: 2 } });
  assert.equal(of('apps/shop', true), 'other');
  s.hold('apps/shop', { held: false, changed: 0, sessions: 0, liveReload: '' });
  assert.equal(of('apps/shop'), 'paused');
  // a failure nobody here heard of, its old version serving: only the hold's answer says it, whichever answer comes first
  const none = [{ path: 'apps/orders' }], broken = { liveReload: 'main', failed: './main.go:3: undefined: x\nmore' };
  for (const order of [[() => s.listing(none), () => s.hold('apps/orders', broken)], [() => s.hold('apps/orders', broken), () => s.listing(none)]]) {
    for (const go of order) go();
    assert.deepEqual([s.of('apps/orders').key, s.of('apps/orders').title, s.worst()], ['failed', './main.go:3: undefined: x', 'failed']);
  }
  s.event({ type: 'hold', component: 'apps/orders', data: { held: true, changed: 1, sessions: 1 } });
  assert.equal(of('apps/orders'), 'failed', 'a hold event says nothing of builds');
  s.event({ type: 'build-start', component: 'apps/orders' });
  assert.equal(of('apps/orders'), 'building');
  s.event({ type: 'build-ok', component: 'apps/orders' });
  s.hold('apps/orders', broken);
  assert.equal(of('apps/orders'), 'live', 'the events are newer than an answer under way');
  assert.equal(s.event({ type: 'build-ok', component: 'apps/other' }), false);
  assert.equal(s.event({ type: 'pr', component: 'apps/shop' }), false);
  s.set(['apps/orders', 'apps/stock']);
  assert.equal(s.hold('apps/shop', {}), false, 'no tile of its any more');
});

test('why it does not build or start, in one line: the first that says something', () => {
  for (const [text, want] of [
    ['build failed:\n# counter/backend\nbackend/main.go:17:2: undefined: thing\nbackend/main.go:19:2: more', 'backend/main.go:17:2: undefined: thing'],
    ['build failed:\ngo: downloading github.com/x/y v1.2.3\nbackend/main.go:8:2: no required module provides package github.com/x/z', 'backend/main.go:8:2: no required module provides package github.com/x/z'],
    ['build failed:\nentry backend/main.go not found (set "entry" in xbin.json)', 'entry backend/main.go not found (set "entry" in xbin.json)'],
    ['\n  exit status 2\nmore', 'exit status 2'],
    ['the build failed: no memory', 'the build failed: no memory'],
    ['build failed:\n', 'build failed:'],
    ['', ''], [undefined, ''],
    ['build failed:\n' + 'x'.repeat(300), 'x'.repeat(200)], ['x'.repeat(199) + '🙂🙂', 'x'.repeat(199) + '🙂'],
  ]) assert.equal(whyLine(text), want);
});

test('the home question for several tiles: one row each, everyone who can change it, one answer', () => {
  const qs = [{ tile: 'apps/shop', at: 'shop', basis: 'b1', ownerKind: 'you', editors: ['bob', 'carol'], names: { bob: 'Bob B' }, through: { carol: 'apps' }, allowed: true },
    { tile: 'crm/leads', at: 'leads', basis: 'b2', ownerKind: 'org', owner: 'sales', editors: ['ann', 'dan', 'eve', 'fay'], past: ['gus'], pastAdmins: ['gus'], allowed: true }];
  const w = homeSetWords(qs);
  assert.deepEqual(w.facts.map((f) => [f.label, ...f.chips]), [['shop', 'bob (Bob B)', 'carol through apps'], ['leads', 'org sales', 'ann', 'dan']]);
  assert.equal(w.more, 3);
  assert.equal(w.showAll, 'Show all 8');
  assert.equal(w.trust.label, 'Trust these 2 tiles');
  const all = homeSetWords(qs, true);
  assert.deepEqual([all.more, all.facts[1].chips.length, all.facts[1].chips.at(-1)], [0, 6, 'gus (was a workspace admin)']);
  assert.equal(homeSetWords(qs.slice(0, 1)).trust.label, 'Trust shop');
  const off = homeSetWords([qs[0], { ...qs[1], allowed: false, forbidden: 'Your host switched it off' }]);
  assert.deepEqual([off.trust.label, off.forbidden], ['', 'Your host switched it off.']);
  assert.equal(w.fresh.line, 'Nothing from your home is visible to them');
  assert.match(homeSetWords(qs, false, true).fresh.line, /^Nothing .* them\. The agent starts anew and is told what was said$/, 'a running conversation: what a fresh home means for it');
  assert.ok(!JSON.stringify([w, all, off]).includes('·'));
});

test('the app\'s ports are held to these words (node native/tools/several-words.mjs)', async () => {
  const { FILES, text } = await import('../native/tools/several-words.mjs');
  for (const k of Object.keys(FILES)) assert.equal(readFileSync(FILES[k], 'utf8'), text[k](), 'run: node native/tools/several-words.mjs');
  const start = await import('../native/tools/several-start-words.mjs'), file = 'native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/several-start-words.json';
  assert.equal(readFileSync(new URL(`../${file}`, import.meta.url), 'utf8'), start.text(), `run: node native/tools/several-start-words.mjs > ${file}`);
});

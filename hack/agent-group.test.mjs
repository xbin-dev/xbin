// hack/agent-group.test.mjs — the workspace agent's requests that wait at
// once as one approval (web/agent-group-words.js over the chat kit's
// permgroup.js): which requests go in, what starts ticked or held, the
// standing choices, what each button sends. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { groupable, groupOf, lineOf, groupView, onceBody, standingBody, readsWeb, GROUP, INLINE_MAX } from '../web/agent-group-words.js';
import { ARM_MS } from '../web/chat/permgroup.js';

let n = 0;
const call = (tile, method, target, body = '', extra = {}) => ({ id: `r${++n}`, state: 'pending', kind: 'call', tile, method, target, body, bodyShown: true, bodySize: body.length,
  preview: { tile: { path: tile, name: tile.split('/').pop() } }, ...extra });
// ten calls on one tile, three on another
const thirteen = () => {
  n = 0;
  const mail = Array.from({ length: 10 }, (_, i) => call('apps/mail', 'POST', `/api/apps/mail/drafts/${i < 3 ? 'send' : i}`, `{"n":${i}}`));
  const notes = [call('apps/notes', 'PUT', '/api/apps/notes/a', '{}'), call('apps/notes', 'PUT', '/api/apps/notes/b', '{}'), call('apps/notes', 'DELETE', '/api/apps/notes/c')];
  return [...mail, ...notes];
};

test('what goes in: pending tile calls whose body is text; every other kind and a binary body keep their own sheet', () => {
  const rs = thirteen();
  const odd = [{ ...call('apps/x', 'POST', '/api/apps/x/y'), kind: 'session' }, { ...call('apps/x', 'POST', '/a'), kind: 'message' }, { ...call('apps/x', 'POST', '/a'), kind: 'mcp' },
    { ...call('apps/x', 'POST', '/a'), kind: 'web' }, { ...call('apps/x', 'POST', '/a'), kind: 'template' }, { ...call('apps/x', 'POST', '/a'), kind: 'end' },
    call('apps/x', 'POST', '/api/apps/x/b', '', { bodyBinary: true }),
    { ...call('apps/x', 'POST', '/a'), state: 'approved' }, call('', 'POST', '/api/xbin/x')];
  for (const r of odd) assert.equal(groupable(r), false, JSON.stringify(r));
  assert.equal(groupOf([...rs, ...odd]).length, 13);
  assert.deepEqual(groupOf([rs[0], ...odd]), [], 'one plain request is its own sheet');
});

test('what starts ticked: a short body is on the line; a longer one holds the line until it is opened; hidden characters warn', () => {
  const long = call('apps/mail', 'POST', '/api/apps/mail/x', 'a'.repeat(INLINE_MAX + 1));
  const multi = call('apps/mail', 'POST', '/api/apps/mail/y', 'a\nb');
  const hidden = call('apps/mail', 'POST', '/api/apps/mail/z', 'ok', { summary: 'send ‮it' });
  const short = call('apps/mail', 'POST', '/api/apps/mail/s', '{"a":1}');
  assert.equal(lineOf(short).hold, '');
  assert.ok(lineOf(long).hold && lineOf(multi).hold);
  assert.equal(lineOf(long, true).hold, '', 'opened: its whole body is on screen');
  const st = {};
  let v = groupView([short, long, multi, hidden], st, 0);
  const by = Object.fromEntries(v.rows.map((r) => [r.pid, r]));
  assert.equal(by[short.id].ticked, true);
  assert.equal(by[long.id].ticked, false); assert.ok(by[long.id].held);
  assert.equal(by[hidden.id].ticked, false); assert.match(by[hidden.id].caution, /hidden characters/);
  st.ticks[long.id] = true; // a tick on a held line does nothing
  v = groupView([short, long, multi, hidden], st, ARM_MS * 2);
  assert.ok(!v.allow.pids.includes(long.id));
  st.open[long.id] = true; // opened: it may be allowed, and Allow waits again
  v = groupView([short, long, multi, hidden], st, ARM_MS * 2 + 1);
  assert.equal(v.allow.armed, false);
  v = groupView([short, long, multi, hidden], st, ARM_MS * 4);
  assert.deepEqual(v.allow.pids, [short.id, long.id]);
});

test('the standing choices: "this exact action" for the same call twice or more, "every change to <tile>" for a tile twice or more', () => {
  const rs = thirteen(), st = {};
  let v = groupView(rs, st, 0);
  assert.equal(v.standing.length, 1);
  assert.deepEqual(v.standing[0].pids, ['r1', 'r2', 'r3']);
  assert.equal(v.standing[0].via.pid, 'r1');
  assert.deepEqual(v.tiles.map((t) => [t.tile, t.count, t.via]), [['apps/mail', 10, 'r1'], ['apps/notes', 3, 'r11']]);
  assert.equal(v.tiles[0].armed, false);
  v = groupView(rs, st, ARM_MS);
  assert.equal(v.tiles[0].armed, true);
  assert.equal(v.allow.count, 13);
  // a late arrival on a tile: its choice and Allow wait again; it is marked new
  rs.push(call('apps/notes', 'PUT', '/api/apps/notes/d', '{}'));
  v = groupView(rs, st, ARM_MS + 10);
  assert.equal(v.rows.at(-1).late, true);
  assert.equal(v.allow.armed, false);
  assert.equal(v.tiles[1].armed, false);
  assert.equal(v.tiles[0].armed, true, 'the other tile\'s choice stands');
});

test('the tail of the burst the group came with is not late: the dock follows the kit\'s rule (it shares its model; this keeps it so)', () => {
  // thirteen filed at once, drawn over a few frames: the last a frame after the twelve, or a breath before ARM_MS, is not new
  for (const at of [1016, 1000 + ARM_MS - 1]) {
    const rs = thirteen(), st = {};
    groupView(rs.slice(0, 12), st, 1000);
    const v = groupView(rs, st, at);
    assert.equal(v.rows.filter((r) => r.late).length, 0, `the thirteenth at +${at - 1000} ms`);
    assert.equal(v.rows[12].armed, false, 'it arms on its own clock all the same');
  }
  const rs = thirteen(), st = {};
  groupView(rs.slice(0, 12), st, 1000);
  assert.equal(groupView(rs, st, 1000 + ARM_MS).rows[12].late, true, 'once the group\'s first lines could be answered, it is');
});

test('what each button sends: the sheet\'s own bodies, the whole text seen', () => {
  const r = call('apps/mail', 'POST', '/api/apps/mail/send', '{"a":1}');
  assert.deepEqual(onceBody(r), { grant: 'once', knows: ['seen-text'], seen: { textLen: 7 } });
  assert.deepEqual(standingBody(r, 'call'), { grant: 'always', scope: 'call', knows: ['seen-text'], seen: { textLen: 7 } });
  assert.deepEqual(standingBody(r, 'tile', 'hour'), { grant: 'hour', scope: 'tile', knows: ['seen-text'], seen: { textLen: 7 } });
  const none = call('apps/notes', 'DELETE', '/api/apps/notes/c');
  assert.deepEqual(onceBody(none), { grant: 'once' });
  assert.equal(GROUP.allow(0), 'Tick one to allow');
  assert.equal(GROUP.deny(3, false), 'Deny 3');
  assert.equal(GROUP.deny(0, false), 'Deny all');
});

test('a call asked after the conversation read the web: in the group under the banner, its line marked, and a standing choice that covers it goes through it', () => {
  const rs = thirteen();
  const web = (r) => ({ ...r, preview: { ...r.preview, readWeb: true } });
  rs[4] = web(rs[4]); // a mail call that read the web (not the repeated one)
  rs[2] = web(rs[2]); // the third "send": the repeated call holds one that read the web
  const st = {};
  let v = groupView(rs, st, 0);
  assert.equal(v.lines.length, 13, 'it goes in');
  assert.equal(v.readWeb, true, 'the group shows the READ_WEB banner');
  assert.deepEqual(v.lines.filter((l) => readsWeb(l.req)).map((l) => l.pid), ['r3', 'r5']);
  assert.equal(v.standing[0].via.pid, 'r3', '"this exact action" goes through the line that read the web');
  assert.equal(v.tiles[0].via, 'r3', 'so does the tile\'s choice');
  assert.equal(v.tiles[1].via, 'r11', 'a tile with no such line: its first');
  assert.equal(groupView(thirteen(), {}, 0).readWeb, false, 'no line read the web: no banner');
  // the only line that read the web is held: the choices that cover it wait to be offered
  const held = thirteen();
  held[0] = { ...held[0], body: 'a\nb', preview: { ...held[0].preview, readWeb: true } };
  v = groupView(held, {}, 0);
  assert.equal(v.standing.length, 0);
  assert.deepEqual(v.tiles.map((t) => t.tile), ['apps/notes']);
});

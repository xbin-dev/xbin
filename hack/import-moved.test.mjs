// hack/import-moved.test.mjs — a repository that moved (D297, as the review
// of 2026-12-07 left it), web/import-moved.js through web/import-model.js:
// the Source section's box while an import's address redirects (and once
// the old address answers by itself again), for a tile manager and for
// someone who may not follow it; that it outranks every other state; the
// chip, the admin table, the lines after the acts; the dialogs' line under
// Repository when what was typed redirects; and that a host a far end named
// never gets the one-click Allow (finding 2).
process.env.TZ = 'UTC';
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as M from '../web/import-model.js';
import { NOW, at, C, STATES, asWriter, item, resolveFolder } from './import-fixtures.mjs';

const OLD = 'github.com/acme/tiles/calendar', NEW = 'github.com/acme/tiles-new/calendar';
const moved = (over = {}) => ({ to: NEW, url: 'https://github.com/acme/tiles-new', since: '2026-12-04T09:10:00Z', from: 'https://github.com/acme/tiles', ...over });
const box = (it, opts = {}) => M.sourceView(it, { now: NOW, ...opts }).box;
const noDot = (s) => assert.ok(!/·/.test(s), `no middle dot: ${s}`);

test('moved: the box says where it answers now, and a tile manager gets Follow it there', () => {
  const it = item({ state: { moved: moved() } });
  assert.equal(M.stateOf(it, { now: NOW }), 'moved');
  const b = box(it);
  assert.equal(b.kind, 'moved');
  assert.equal(b.tone, 'warn');
  assert.equal(b.title, 'The repository moved');
  assert.equal(M.plain(b.parts), `${OLD} answers at ${NEW} now. Updates wait until you follow it there.`);
  assert.deepEqual(b.parts[0], { mono: OLD });
  assert.deepEqual(b.parts[2], { mono: NEW });
  assert.deepEqual(b.actions, [{ id: 'followMoved', label: 'Follow it there', primary: true, to: NEW }]);
  // the Repository row says nothing more: the box says it
  assert.equal(M.sourceView(it, { now: NOW }).rows.find((r) => r.id === 'repo').sub, undefined);
  // someone who may not change the import's settings: the words, no button
  const w = box(asWriter(it));
  assert.deepEqual(w.actions, []);
  assert.equal(M.plain(w.parts), `${OLD} answers at ${NEW} now. Updates wait until a tile manager follows it there.`);
  for (const x of [b, w]) noDot(M.plain(x.parts) + x.title + x.actions.map((a) => a.label).join());
});

test('moved, and the old address answers by itself again: Follow <new> or Stay with <old>', () => {
  const it = item({ state: { moved: moved({ again: true }) } });
  const b = box(it);
  assert.equal(b.kind, 'moved');
  assert.equal(b.tone, 'warn');
  assert.equal(b.title, 'Its old address answers again');
  assert.equal(M.plain(b.parts), `${OLD} redirected to ${NEW} since 4 December and now answers by itself again: someone else may hold that name now. Look at the repository before updates resume.`);
  assert.deepEqual([b.parts[0], b.parts[2]], [{ mono: OLD }, { mono: NEW }]);
  assert.equal(b.title2, '2026-12-04 09:10');
  assert.deepEqual(b.actions, [{ id: 'followMoved', label: `Follow ${NEW}`, to: NEW }, { id: 'stayMoved', label: `Stay with ${OLD}` }]);
  assert.deepEqual(box(asWriter(it)).actions, [], 'no button for someone who may not follow it');
  // a since of another year says the year; none at all, no "since"
  assert.match(M.plain(box(item({ state: { moved: moved({ again: true, since: '2025-11-30T10:00:00Z' }) } })).parts), / since 30 November 2025 and now/);
  assert.match(M.plain(box(item({ state: { moved: moved({ again: true, since: '' }) } })).parts), new RegExp(`redirected to ${NEW.replace(/[./]/g, '\\$&')} and now answers`));
  noDot(M.plain(b.parts) + b.title + b.actions.map((a) => a.label).join());
});

test('moved comes first: nothing installs from an address that redirects, whatever else the item says', () => {
  const m = { moved: moved() };
  for (const [name, mk] of Object.entries(STATES)) {
    const base = mk();
    const it = { ...base, state: { ...base.state, ...m } };
    assert.equal(M.stateOf(it, { now: NOW }), 'moved', name);
    assert.equal(box(it).kind, 'moved', name);
  }
  // an install the panel knows of doesn't outrank it either
  assert.equal(M.stateOf(item({ state: m }), { now: NOW, installing: { commit: C.next } }), 'moved');
  // an older xbind's answer, or a state.moved that names nothing: as before
  assert.equal(M.stateOf(item({ state: { moved: {} } }), { now: NOW }), 'upToDate');
  assert.equal(M.stateOf(STATES.held(), { now: NOW }), 'held');
});

test('moved: the chip asks for a person, the admin table says Moved, the line after a check', () => {
  const it = item({ state: { moved: moved() } });
  const chip = M.chipView(it, null, { now: NOW });
  assert.equal(chip.text, 'Repository moved');
  assert.equal(chip.tone, 'warn');
  assert.equal(chip.icon, 'warning');
  assert.equal(chip.version, '3f2a1c9');
  assert.equal(chip.title, `${OLD} answers at ${NEW} now: updates wait until a tile manager follows it there.`);
  assert.equal(M.chipView(item({ state: { moved: moved({ again: true }) } }), null, { now: NOW }).title,
    `${OLD} answers by itself again: a tile manager looks at it before updates resume.`);
  assert.deepEqual(M.adminState(it, NOW), { text: 'Moved', tone: 'warn' });
  assert.equal(M.checkedSaid(it, { now: NOW }), `Checked: it answers at ${NEW} now.`);
  assert.equal(M.checkedSaid(item({ state: { moved: moved({ again: true }) } }), { now: NOW }), `Checked: ${OLD} answers by itself again.`);
  for (const s of [chip.text, chip.title, M.checkedSaid(it, { now: NOW })]) noDot(s);
});

test('the acts\' lines: followed, stayed, refused because it answers somewhere else again, and create\'s 409', () => {
  assert.equal(M.followedLine(NEW), `Updates come from ${NEW} now.`);
  assert.equal(M.stayedLine(OLD), `Staying with ${OLD}: updates resume.`);
  assert.equal(M.movedAgainLine('github.com/acme/tiles-3/calendar'), 'It answers at github.com/acme/tiles-3/calendar now: look at it again.');
  assert.equal(M.movedAgainLine(''), 'It answers at another address now: look at it again.');
  assert.equal(M.createMovedLine(), 'The repository changed since you looked: the card shows what it names now. Import it again to import that.');
  for (const s of [M.followedLine(NEW), M.stayedLine(OLD), M.movedAgainLine(NEW), M.createMovedLine()]) noDot(s);
});

test('a look-up that followed a redirect: the card\'s line under Repository, from what was typed to where it is', () => {
  assert.deepEqual(M.movedFromParts(OLD, NEW), [{ mono: OLD }, ' answers at ', { mono: NEW }, ' now.']);
  assert.deepEqual(M.movedFromParts('', NEW), []);
  const a = resolveFolder({ source: { ...resolveFolder().source, spec: NEW, url: 'https://github.com/acme/tiles-new' }, movedFrom: OLD });
  const repo = M.foundView(a).rows[0];
  assert.equal(repo.label, 'Repository');
  assert.equal(M.plain(repo.parts), 'github.com/acme/tiles-new');
  assert.equal(M.plain(repo.sub), `${OLD} answers at ${NEW} now.`);
  assert.equal(M.foundView(resolveFolder()).rows[0].sub, undefined, 'nothing typed redirected: no line');
  assert.equal(M.foundView(resolveFolder({ movedTo: 'https://github.com/acme/x' })).rows[0].sub, undefined, 'the old field is gone: never read');
  assert.equal(M.movedToParts, undefined, 'movedToParts is gone');
  noDot(M.plain(repo.sub));
});

// finding 2: the one click is for a host the person typed — a host a page or a redirect named never gets it
const NAMED = 'The page at go.example.org/tiles names its repository at 127.0.0.1:8080/acme/tiles, which is this server itself: xbind doesn\'t go there. A workspace admin who trusts 127.0.0.1 can add it to the hosts imports may reach, in the admin console, and look again.';
const HOP = 'https://git.example.org/acme/tiles redirects to 10.0.0.5, which is inside this server\'s network: xbind doesn\'t go there. A workspace admin who trusts 10.0.0.5 can add it to the hosts imports may reach, in the admin console, and look again.';
test('a host a far end named: no Allow button, no line, from the marker or from a recorded sentence', () => {
  assert.equal(M.allowsOneClick('private-host'), true);
  for (const m of ['named-host', 'insecure', 'busy', '', undefined]) assert.equal(M.allowsOneClick(m), false, String(m));
  assert.equal(M.hostToAllow({ error: NAMED, marker: 'named-host', host: '127.0.0.1' }, true), '');
  assert.equal(M.hostToAllow({ error: HOP, marker: 'named-host', host: '10.0.0.5' }, true), '');
  assert.equal(M.hostToAllow({ error: NAMED, marker: 'private-host', host: '127.0.0.1' }, true), '127.0.0.1', 'the marker decides');
  for (const s of [NAMED, HOP]) {
    assert.equal(M.hostToAllow(s, true), '', s);
    assert.equal(M.adminLine(s, true), '', s);
    assert.equal(M.privateHost(s), false, s);
  }
  // recorded by a check or a fetch: the Source section's row and box carry neither allow nor hint
  const fetching = item({ state: { fetch: { error: NAMED, failures: 1, next: at(60) } } });
  const row = M.sourceView(fetching, { now: NOW, admin: true }).rows.find((r) => r.id === 'fetch');
  assert.equal(row.allow, undefined);
  assert.equal(row.hint, undefined);
  const failedCheck = item({ state: { check: { last: at(-60), next: at(60), error: HOP, failures: 1 } } });
  const b = box(failedCheck, { admin: true });
  assert.equal(b.kind, 'checkFailed');
  assert.equal(b.allow, undefined);
  assert.equal(b.hint, undefined);
});

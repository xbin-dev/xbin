// hack/home-people.test.mjs — the home question of a start on several tiles
// on its approval (web/agent-signins.js homePeopleWords, D441): the people who
// can change the tiles, each once with what they can change, since each tile
// has its row above; and what holds the trust back where a name is in no row.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { homePeopleWords, homeSetWords } from '../web/agent-signins.js';

const q = (tile, editors, x = {}) => ({ tile, at: tile.split('/').pop(), basis: `b:${tile}`, ownerKind: 'you', editors, names: { mia: 'Mia', bob: 'Bob Tran' }, allowed: true, ...x });
const FOUR = [q('apps/orders', ['mia']), q('apps/returns', ['mia']), q('apps/shop', ['bob', 'mia']), q('apps/stock', ['bob', 'carol', 'dan', 'mia'])];

test('each person once, with the tiles they can change; nobody hidden, so trusting is not held back', () => {
  const w = homePeopleWords(FOUR);
  assert.deepEqual(w.facts.map((f) => [f.label, ...f.chips]), [['mia (Mia)', 'all of them'], ['bob (Bob Tran)', 'shop', 'stock'], ['carol', 'stock'], ['dan', 'stock']]);
  assert.deepEqual([w.more, w.trust.label], [0, 'Trust these 4 tiles']);
});

test('an owner, a way in, who could before, a tile of the workspace', () => {
  const w = homePeopleWords([q('apps/a', ['org-ana'], { ownerKind: 'org', owner: 'fin', ownerName: 'Finance', through: { 'org-ana': 'org fin' }, past: ['gus'], pastAdmins: ['gus'] }), q('apps/b', [], { ownerKind: 'workspace' })]);
  assert.deepEqual(w.facts.map((f) => [f.label, ...f.chips]), [['org fin (Finance)', 'a'], ['org-ana', 'a through org fin'], ['gus (was a workspace admin)', 'a'], ['the workspace', 'b']]);
});

test('past six people the rest are asked for first, counted once', () => {
  const many = [q('apps/a', ['p1', 'p2', 'p3', 'p4', 'p5', 'p6', 'p7', 'p8']), q('apps/b', ['p1', 'p2'])];
  const w = homePeopleWords(many), all = homePeopleWords(many, true);
  assert.deepEqual([w.facts.length, w.more, w.showAll, all.facts.length, all.more], [6, 2, 'Show all 8', 8, 0]);
});

test('asked by tile (the start screen): a name that another row shows holds nothing back', () => {
  const w = homeSetWords(FOUR);
  assert.deepEqual(w.facts.map((f) => f.chips.length), [1, 1, 2, 4]);
  assert.deepEqual([w.more, w.facts[3].chips.at(-1)], [0, '+1'], 'mia is on screen; the row says that there is one more');
  assert.equal(homeSetWords([q('apps/stock', ['bob', 'carol', 'dan', 'eve'])]).more, 1, 'one nobody sees does');
});

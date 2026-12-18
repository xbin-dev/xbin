// hack/screen-layout.test.mjs — xbind's own screen writer (D362,
// internal/screenlayout) held to the shell's and the mobile editor's rules,
// run by `make js-test`. The vectors are written by the Go package
// (internal/screenlayout/testdata/vectors.json; its TestVectorsGolden fails
// when they are out of date):
//   - every Tiled tree xbind writes is one tiling.js leaves as it is:
//     normalise(clean(tree), tiledPaths(tiles)) is the same tree — the
//     shell draws exactly what the line showed;
//   - clean() and readingOrder() read a screen as the Go port reads it;
//   - every layout xbind writes passes mobile-screens.js writerProblems,
//     and its phone cards are the editor's own (cardsOf, withCards).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { clean, normalise, leaves, MAX_LEAVES } from '../workspace-template/shell/tiling.js';
import { readingOrder } from '../workspace-template/shell/mobile-order.js';
import { writerProblems, cardsOf, withCards, isMobileScreen } from '../web/mobile-screens.js';

const V = JSON.parse(readFileSync(new URL('../internal/screenlayout/testdata/vectors.json', import.meta.url), 'utf8'));

// shell-tiled.js tiledPaths (that module imports lit, so it is restated here, as it is there)
const reading = (a, b) => (a.y ?? 0) - (b.y ?? 0) || (a.x ?? 0) - (b.x ?? 0) || (a.path < b.path ? -1 : a.path > b.path ? 1 : 0);
const tiledPaths = (tiles) => (tiles ?? []).filter((o) => o?.path && !o.float).sort(reading).map((o) => o.path);

test('a Tiled tree xbind writes is the tree the shell draws', () => {
  assert.ok(V.tiled.length >= 8);
  for (const v of V.tiled) {
    const tree = v.screen.arrange.tiling;
    assert.equal(JSON.stringify(tree), JSON.stringify(v.tree), `${v.name}: the screen carries the tree`);
    const drawn = normalise(clean(tree), tiledPaths(v.screen.tiles));
    assert.equal(JSON.stringify(drawn), JSON.stringify(tree), `${v.name}: normalise(clean(tree), tiles) changes it`);
    assert.ok(leaves(tree).length <= MAX_LEAVES);
    assert.equal(v.screen.mode, 'tiled', v.name);
    for (const t of v.screen.tiles) assert.ok([t.x, t.y, t.w, t.h].every(Number.isFinite), `${v.name}: ${t.path} has a canvas place`);
  }
});

test('clean() reads a stored tree as the Go port does', () => {
  for (const v of V.clean) assert.deepEqual(clean(v.in), v.out, JSON.stringify(v.in));
});

test('the reading order is the shell\'s', () => {
  for (const v of V.order) assert.deepEqual(readingOrder(v.screen), v.order, v.name);
});

test('every layout xbind writes keeps the writer rules', () => {
  assert.ok(V.layouts.length >= 2);
  for (const v of V.layouts) {
    assert.deepEqual(writerProblems(v.layout), [], v.name);
    for (const s of v.layout.screens.filter(isMobileScreen)) {
      // the editor reads its cards back as written, and writing them again changes nothing
      const cards = cardsOf(s);
      assert.deepEqual(cards.map((c) => c.path), s.tiles.map((t) => t.path), `${v.name}: ${s.id}'s card order`);
      assert.deepEqual(withCards(s, cards).tiles.map(({ path, x, y, w, h, mobile }) => ({ path, x, y, w, h, mobile })),
        s.tiles.map(({ path, x, y, w, h, mobile }) => ({ path, x, y, w, h, mobile })), `${v.name}: ${s.id} is as withCards writes it`);
    }
  }
});

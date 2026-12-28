// hack/tile-pins.test.mjs — the shell's tile pins (workspace-template/shell/
// tile-pins.js, D437): what is read of a stored list, adding, moving and
// removing, the place a drag shows against the one the drop makes, and a pin's
// window inside its area.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readPins, place, remove, setBox, slotAt, shifts, beforeAt, fit, covered, firstBox, DEF_W, DEF_H, MIN_W, EDGE } from '../workspace-template/shell/tile-pins.js';

const P = (...l) => l.map((path) => ({ path }));
const names = (l) => l.map((p) => p.path).join('');

test('what is stored is read defensively, and what isn\'t known is kept', () => {
  for (const side of [undefined, null, {}, { pins: null }, { pins: 'x' }, { pins: { path: 'a' } }]) assert.deepEqual(readPins(side), []);
  assert.deepEqual(readPins({ pins: [null, 3, 'a', {}, { path: '' }, { path: 7 }, { path: 'a', later: { k: 1 } }, { path: 'a', x: 1, y: 1 },
    { path: 'b', x: 10, y: 20, w: 300, h: 200 }, { path: 'c', x: 10, w: 300, h: '200' }, { path: 'd', x: NaN, y: 1, w: 0, h: 5 }, { path: 'e', w: 300, h: 200 }] }),
  [{ path: 'a', later: { k: 1 } }, { path: 'b', x: 10, y: 20, w: 300, h: 200 }, { path: 'c' }, { path: 'd' }, { path: 'e', w: 300, h: 200 }]);
});

test('added at a place or at the end, moved with what it remembers, removed', () => {
  const l = [{ path: 'a', x: 1, y: 2, w: 300, h: 300 }, ...P('b', 'c')];
  assert.equal(names(place(l, 'd')), 'abcd');
  assert.equal(names(place(l, 'd', 'a')), 'dabc');
  assert.equal(names(place(l, 'd', 'gone')), 'abcd');
  assert.deepEqual(place(l, 'a', 'c'), [{ path: 'b' }, l[0], { path: 'c' }]);
  assert.equal(place(l, 'a', 'a'), l);
  assert.equal(place(l, 'a', 'b'), l, 'where it is already: nothing to save');
  assert.equal(place(l, 'c'), l);
  assert.equal(names(remove(l, 'b')), 'ac');
  assert.deepEqual(setBox(l, 'b', { x: 5, y: 6, w: 7, h: 8, z: 9 })[1], { path: 'b', x: 5, y: 6, w: 7, h: 8 });
});

test('a drag shows the order its drop makes, from outside and among the pins', () => {
  const step = 30, l = P('a', 'b', 'c', 'd'), paths = l.map((p) => p.path);
  for (const what of ['n', ...paths]) for (let x = -50; x < 260; x += 7) {
    const from = paths.indexOf(what), at = slotAt(from < 0 ? 5 : 4, x, step), dx = shifts(4, from, at);
    const seen = paths.map((p, i) => ({ p, x: i + dx[i] })), all = from < 0 ? [...seen, { p: what, x: at }] : seen;
    assert.equal(new Set(all.map((s) => s.x)).size, all.length, `two pins in one place: ${what} at ${x}`);
    assert.equal(all.sort((p, q) => p.x - q.x).map((s) => s.p).join(''), names(place(l, what, beforeAt(paths, what, at))), `${what} at ${x}`);
    // the place is the one under the pointer
    if (x >= 0 && x < all.length * step) assert.equal(all[Math.floor(x / step)].p, what);
  }
  assert.equal(slotAt(1, 400, step), 0, 'the first pin of all');
});

test('a pin not drawn keeps its place in the list', () => {
  const l = P('a', 'gone', 'b', 'c'), drawn = ['a', 'b', 'c'];
  assert.deepEqual(place(l, 'c', beforeAt(drawn, 'c', 1)).map((p) => p.path), ['a', 'gone', 'c', 'b']);
  assert.deepEqual(place(l, 'n', beforeAt(drawn, 'n', 0)).map((p) => p.path), ['n', 'a', 'gone', 'b', 'c']);
});

const A = { x: 0, y: 40, w: 1600, h: 960 };
const inside = (b, a) => b.x >= a.x + EDGE && b.y >= a.y + EDGE && b.x + b.w <= a.x + a.w - EDGE && b.y + b.h <= a.y + a.h - EDGE;
test('a window is inside its area, whatever was kept', () => {
  assert.deepEqual(fit({ x: 100, y: 100, w: 480, h: 560 }, A), { x: 100, y: 100, w: 480, h: 560 });
  for (const a of [A, { x: 0, y: 40, w: 1000, h: 660 }, { x: 0, y: 72, w: 821, h: 300 }, { x: 0, y: 40, w: 200, h: 120 }]) for (const x of [-9000, -20, 300.4, 9000]) for (const y of [-9000, 0, 500, 9000]) for (const w of [1, 480, 5000]) for (const h of [1, 560, 5000]) {
    const b = fit({ x, y, w, h }, a);
    assert.ok(inside(b, a), JSON.stringify([a, x, y, w, h, b]));
    assert.ok(b.w >= Math.min(MIN_W, a.w - 2 * EDGE) && Object.values(b).every(Number.isInteger));
  }
});

test('it opens under its pin; another there, beside it; no room, a step off', () => {
  const one = firstBox(1000, A);
  assert.deepEqual(one, { x: 1000, y: 40 + EDGE, w: DEF_W, h: DEF_H });
  assert.equal(firstBox(1300, A).x, 1600 - EDGE - DEF_W);
  const two = firstBox(1030, A, [one]);
  assert.equal(two.x, 1000 - EDGE - DEF_W);
  const three = firstBox(1060, A, [one, two]);
  assert.equal(three.x, two.x - EDGE - DEF_W);
  assert.equal(three.y, one.y);
  const four = firstBox(1090, A, [one, two, three]);
  assert.deepEqual([four.x, four.y], [EDGE, three.y + 28], 'a step off the front one, inside');
  assert.ok(!covered(one, [two, three]) && covered(one, [{ x: 900, y: 0, w: 600, h: 900 }]) && !covered(one, []));
  assert.deepEqual(firstBox(900, A, [{ x: 20, y: 500, w: 400, h: 300 }]).x, 900, 'one elsewhere is in nobody\'s way');
  assert.deepEqual(firstBox(700, A, [], { w: 300, h: 200 }), { x: 700, y: 48, w: 300, h: 200 }, 'the size it had');
});

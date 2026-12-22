// The pure half of the maximized window (D397): workspace-template/shell/win-state.js.
// `make js-test`; the browser half is the harness's maxWindow pass.
import test from 'node:test';
import assert from 'node:assert/strict';
import * as W from '../workspace-template/shell/win-state.js';

test('the store: tiles only, anything malformed left out, at most 100 screens', () => {
  assert.deepEqual(W.parseStore(null), {});
  assert.deepEqual(W.parseStore('not json'), {});
  assert.deepEqual(W.parseStore('[1]'), {});
  assert.deepEqual(W.parseStore(JSON.stringify({ a: { max: 'tile:apps/x', min: ['tile:apps/y', 7, 'spawn:1'] }, b: { max: 'spawn:9' }, c: null, d: { max: 3, min: 'x' } })),
    { a: { max: 'tile:apps/x', min: ['tile:apps/y'] } });
  assert.equal(W.storeText({ a: { max: 'spawn:9', min: [] }, b: { max: '', min: ['tile:x'] } }), '{"b":{"max":"","min":["tile:x"]}}', 'a pop-out does not outlive the page');
  const many = Object.fromEntries(Array.from({ length: 120 }, (_, i) => [`s${i}`, { max: 'tile:a', min: [] }]));
  const kept = Object.keys(JSON.parse(W.storeText(many)));
  assert.equal(kept.length, 100);
  assert.equal(kept.at(-1), 's119', 'the latest are kept');
});

test('maximize, restore, minimize, bring back', () => {
  let v = W.minimize(W.NONE, 'tile:a');
  assert.deepEqual(v, { max: '', min: ['tile:a'] });
  v = W.maximize(v, 'tile:a');
  assert.deepEqual(v, { max: 'tile:a', min: [] }, 'maximized is not minimized');
  assert.deepEqual(W.minimize(v, 'tile:a'), { max: '', min: ['tile:a'] }, 'minimizing the maximized window leaves the screen');
  assert.deepEqual(W.minimize(v, 'tile:b'), { max: 'tile:a', min: ['tile:b'] });
  assert.deepEqual(W.restore(v), { max: '', min: [] });
  assert.deepEqual(W.bringBack({ max: '', min: ['tile:a', 'tile:b'] }, 'tile:a'), { max: '', min: ['tile:b'] });
});

test('prune: what closed is forgotten, so it opens as any other next time', () => {
  const tiles = [{ path: 'a' }, { path: 'f', float: { x: 0 } }], spawns = [{ id: 's1' }];
  const v = { max: 'tile:a', min: ['tile:f'] };
  assert.equal(W.prune(v, tiles, spawns), v, 'nothing gone: the same object');
  assert.deepEqual(W.prune({ max: 'tile:gone', min: ['tile:a', 'tile:f'] }, tiles, spawns), { max: '', min: ['tile:f'] }, 'a pinned-back tile is not minimized');
  assert.equal(W.prune({ max: 'spawn:s1', min: [] }, tiles, spawns).max, 'spawn:s1');
  assert.equal(W.prune({ max: 'spawn:s2', min: [] }, tiles, spawns).max, '');
});

test('a pop-out: hidden under a maximized window, except one opened over it', () => {
  assert.equal(W.spawnShown({ id: '1' }, ''), true);
  assert.equal(W.spawnShown({ id: '1', min: true }, ''), false);
  assert.equal(W.spawnShown({ id: '1', over: '' }, 'tile:a'), false);
  assert.equal(W.spawnShown({ id: '1', over: 'tile:a' }, 'tile:a'), true);
  assert.equal(W.spawnShown({ id: '1', over: 'tile:a' }, 'tile:b'), false);
  assert.equal(W.spawnShown({ id: '1', over: 'tile:a', min: true }, 'tile:a'), false);
  assert.equal(W.spawnShown({ id: '1' }, 'spawn:1'), true);
});

test('the switcher\'s keys', () => {
  const k = ['a', 'b', 'c'];
  assert.deepEqual([W.stepTab(k, 'a', 'ArrowRight'), W.stepTab(k, 'c', 'ArrowRight'), W.stepTab(k, 'a', 'ArrowLeft'), W.stepTab(k, 'b', 'Home'), W.stepTab(k, 'b', 'End')], ['b', 'a', 'c', 'a', 'c']);
  assert.deepEqual([W.stepTab(k, 'a', 'Home'), W.stepTab(k, 'a', 'x'), W.stepTab(['a'], 'a', 'ArrowRight'), W.stepTab(k, 'z', 'End')], [null, null, null, null]);
});

test('a narrow title bar: terminal, tile admin, pin, minimize, in that order; maximize, the menu and close stay', () => {
  const have = ['term', 'adm', 'pin', 'stays', 'min', 'stays', 'stays'];
  assert.deepEqual(W.folded(7 * 28, have), []);
  assert.deepEqual(W.folded(7 * 28 - 1, have), ['term']);
  assert.deepEqual(W.folded(5 * 28, have), ['term', 'adm']);
  assert.deepEqual(W.folded(4 * 28, have), ['term', 'adm', 'pin']);
  assert.deepEqual(W.folded(-50, have), ['term', 'adm', 'pin', 'min'], 'never more than those');
  assert.deepEqual(W.folded(3 * 28, ['term', 'stays', 'stays', 'stays']), ['term'], 'a control the bar has not is no step');
});

test('a double click is two presses at one spot on one bar', () => {
  const a = { key: 'k', t: 1000, x: 10, y: 10 };
  assert.equal(W.doublePress(a, { ...a, t: 1300 }), true);
  assert.equal(W.doublePress(null, a), false);
  assert.equal(W.doublePress(a, { ...a, t: 1600 }), false);
  assert.equal(W.doublePress(a, { ...a, t: 1100, x: 40 }), false);
  assert.equal(W.doublePress(a, { ...a, t: 1100, key: 'other' }), false);
});

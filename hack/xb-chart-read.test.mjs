// What a finger held on a chart reads (web/xb/chart-read.js): the reference
// renderer's; the app's ChartModel.columns and nearest hold to the same cases
// (ContentModelTests.columnsAndTheNearestOne).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { columns, nearest } from '../web/xb/chart-read.js';

test('chart: the moments from left to right, each with every series\' value', () => {
  assert.deepEqual(columns([{ name: 'a', pts: [[3, 30], [1, 10]] }, { name: 'b', pts: [[2, 5], [3, 6]] }], 'number'),
    [{ x: 1, ys: [10, null] }, { x: 2, ys: [null, 5] }, { x: 3, ys: [30, 6] }]);
  assert.deepEqual(columns([{ name: 'n', pts: [['30', 1], ['1', 2]] }], 'category').map((c) => c.x), ['30', '1'], 'categories keep their places');
  assert.deepEqual(columns([], 'time'), []);
});

test('chart: the place nearest to the finger', () => {
  assert.equal(nearest([10, null, 40, 70], 26), 2);
  assert.equal(nearest([10, 20], 15), 0, 'between two: the first');
  assert.deepEqual([nearest([10, 20], -99), nearest([10, 20], 999)], [0, 1]);
  assert.deepEqual([nearest([], 1), nearest([undefined], 1)], [-1, -1]);
});

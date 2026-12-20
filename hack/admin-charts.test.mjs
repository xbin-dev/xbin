// hack/admin-charts.test.mjs — the admin console's samples as <bx-chart>
// buckets (workspace-template/tiles/admin/tabs/chart-model.js, D389): one
// grid for a tab, a point a bucket (a sampler's jitter never leaves a gap),
// null where nothing was sampled, sums a bucket, the point under a cursor.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { gridOf, spanGrid, bucketsOf, sumBuckets, pointAt } from '../workspace-template/tiles/admin/tabs/chart-model.js';

const T = 1766253600000; // ms

test('gridOf: one grid over every series, from the oldest point', () => {
  const a = [{ t: T }, { t: T + 2000 }, { t: T + 4010 }];
  const b = [{ t: T + 3990 }, { t: T + 6000 }];
  assert.deepEqual(gridOf([a, b], 2), { t0: T / 1000, step: 2, n: 4 });
  assert.deepEqual(gridOf([[], null], 2), { t0: 0, step: 2, n: 0 });
  assert.deepEqual(gridOf([[{ t: T }]], 2), { t0: T / 1000, step: 2, n: 1 });
});

test('spanGrid: a window from its start to its end', () => {
  assert.deepEqual(spanGrid(T, T + 3600e3, 60), { t0: T / 1000, step: 60, n: 61 });
  assert.deepEqual(spanGrid(T, T, 2), { t0: T / 1000, step: 2, n: 1 });
});

test('bucketsOf: a point a bucket, jitter kept apart, null where nothing was sampled', () => {
  const g = { t0: T / 1000, step: 2, n: 6 };
  const pts = [{ t: T, v: 1 }, { t: T + 2100, v: 2 }, { t: T + 3100, v: 3 }, { t: T + 8000, v: 5 }];
  // 2.1 s rounds to bucket 1, 3.1 s to bucket 2 (1.55 buckets)
  assert.deepEqual(bucketsOf(pts, g, (p) => p.v), [1, 2, 3, null, 5, null]);
  // two points rounding to one bucket: the earlier moves back when it can
  assert.deepEqual(bucketsOf([{ t: T + 1900, v: 7 }, { t: T + 2400, v: 8 }], g, (p) => p.v), [7, 8, null, null, null, null]);
  // …else the later goes on
  assert.deepEqual(bucketsOf([{ t: T, v: 1 }, { t: T + 1900, v: 7 }, { t: T + 2400, v: 8 }], g, (p) => p.v), [1, 7, 8, null, null, null]);
  // outside the grid: left out; no time: left out
  assert.deepEqual(bucketsOf([{ t: T - 4000, v: 1 }, { t: T + 20000, v: 2 }, { v: 3 }, null], g, (p) => p.v), [null, null, null, null, null, null]);
  // a zero is a value, not a gap
  assert.deepEqual(bucketsOf([{ t: T, v: 0 }], g, (p) => p.v), [0, null, null, null, null, null]);
});

test('sumBuckets: what is there, a bucket; null where none has a value', () => {
  assert.deepEqual(sumBuckets([[1, null, 2, null], [3, 4, null, null]], 4), [4, 4, 2, null]);
  assert.deepEqual(sumBuckets([], 2), [null, null]);
});

test('pointAt: the point a cursor stands on, within a bucket of it', () => {
  const pts = [{ t: T }, { t: T + 2000 }, { t: T + 4000 }];
  assert.equal(pointAt(pts, T / 1000, 2), 0);
  assert.equal(pointAt(pts, T / 1000 + 2, 2), 1);
  assert.equal(pointAt(pts, T / 1000 + 3, 2), 2); // its middle, 4 s, is the third point
  assert.equal(pointAt(pts, T / 1000 + 10, 2), -1, 'nothing near');
  assert.equal(pointAt(pts, null, 2), -1);
  assert.equal(pointAt([], T / 1000, 2), -1);
});

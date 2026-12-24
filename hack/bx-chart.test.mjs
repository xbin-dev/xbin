// <bx-chart>'s arithmetic (web/bx-chart-model.js, D389): the units' words,
// the scales, the bucket under a time, gaps, stacking, the time axis' labels,
// and the two helpers the Runtime view picks its requests unit with. The
// element itself is driven in a browser by hack/bx-chart-page.test.mjs.
//
//   node --test hack/bx-chart.test.mjs
process.env.TZ = 'UTC'; // the axis' labels are local time: these are UTC's

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  UNITS, formatValue, formatTime, nearestTenUnit, rescale, niceTop, yTicks, domainOf, stackValues, bucketAt,
  bucketWords, timeTicks, crossesDay, spanWords, geometry, runsOf, linePath, areaPath, barPath, bandPath, latestOf, placeTip,
} from '../web/bx-chart-model.js';
import * as chart from '../web/bx-chart.js';

const KB = 1024, MB = KB * 1024, GB = MB * 1024;

test('bx-chart.js exports what tiles may import, the same functions as the model', () => {
  assert.deepEqual(Object.keys(chart).sort(), ['BxChart', 'UNITS', 'formatTime', 'formatValue', 'nearestTenUnit', 'rescale']);
  assert.equal(chart.formatValue, formatValue);
  assert.equal(chart.formatTime, formatTime);
  assert.equal(chart.nearestTenUnit, nearestTenUnit);
  assert.equal(chart.rescale, rescale);
  assert.deepEqual(UNITS, ['bytes', 'percent', 'cores', 'count', 'ms', 'per-s', 'per-min', 'per-h', 'bytes-per-s']);
});

test('formatValue: no value is a dash, in every unit', () => {
  for (const u of [...UNITS, 'nonsense']) {
    for (const v of [null, undefined, NaN, Infinity, -Infinity, '12']) assert.equal(formatValue(u, v), '—', `${u} ${v}`);
  }
});

test('formatValue: bytes in 1024s, the tier chosen after rounding', () => {
  const cases = [[0, '0 B'], [1, '1 B'], [512, '512 B'], [1023, '1023 B'], [1023.6, '1 KB'], [1024, '1 KB'],
    [1536, '1.5 KB'], [10 * KB, '10 KB'], [10.04 * KB, '10 KB'], [999 * KB, '999 KB'], [1.25 * MB, '1.3 MB'],
    [768 * MB, '768 MB'], [1.5 * GB, '1.5 GB'], [1024 * GB, '1 TB'], [0.5, '0.5 B'], [-2048, '-2 KB'], [0.0001, '<0.001 B']];
  for (const [v, want] of cases) assert.equal(formatValue('bytes', v), want, `bytes ${v}`);
  assert.equal(formatValue('bytes-per-s', 3.4 * MB), '3.4 MB/s');
  assert.equal(formatValue('bytes-per-s', 0), '0 B/s');
});

test('formatValue: percent, cores, count', () => {
  const pct = [[0, '0%'], [4.25, '4.3%'], [42, '42%'], [42.4, '42%'], [99.6, '100%'], [250, '250%'], [0.05, '0.05%'], [1500, '1.5k%']];
  for (const [v, want] of pct) assert.equal(formatValue('percent', v), want, `percent ${v}`);
  const cores = [[0, '0 cores'], [1, '1 core'], [0.996, '1 core'], [0.25, '0.25 cores'], [1.5, '1.5 cores'], [0.004, '0.004 cores'],
    [12.4, '12 cores'], [0.0004, '<0.001 cores']];
  for (const [v, want] of cores) assert.equal(formatValue('cores', v), want, `cores ${v}`);
  const count = [[0, '0'], [3, '3'], [2.5, '2.5'], [999, '999'], [999.6, '1k'], [1000, '1k'], [1234, '1.2k'], [12345, '12k'],
    [999960, '1M'], [2.5e9, '2.5G'], [-1500, '-1.5k'], [0.25, '0.25']];
  for (const [v, want] of count) assert.equal(formatValue('count', v), want, `count ${v}`);
  assert.equal(formatValue('nonsense', 1234), '1.2k', 'an unknown unit is a count');
});

test('formatValue: ms climbs to s, min and h', () => {
  const cases = [[0, '0 ms'], [0.4, '0.4 ms'], [12, '12 ms'], [999, '999 ms'], [999.6, '1 s'], [1500, '1.5 s'], [59000, '59 s'],
    [59600, '1 min'], [90000, '1.5 min'], [3600000, '1 h'], [5400000, '1.5 h']];
  for (const [v, want] of cases) assert.equal(formatValue('ms', v), want, `ms ${v}`);
  assert.deepEqual([0.0005, -0.0005, -0.5, -999.6].map((v) => formatValue('ms', v)), ['<0.001 ms', '-<0.001 ms', '-0.5 ms', '-1 s'], 'less than a tier is not the last one');
});

test('formatValue: the rates', () => {
  assert.equal(formatValue('per-s', 12), '12/s');
  assert.equal(formatValue('per-s', 0.05), '0.05/s');
  assert.equal(formatValue('per-min', 1234), '1.2k/min');
  assert.equal(formatValue('per-h', 0), '0/h');
});

test('nearestTenUnit: the unit whose average is nearest 10 on a log scale; ties go to the finer', () => {
  assert.equal(nearestTenUnit(10), 'per-s');
  assert.equal(nearestTenUnit(100), 'per-s');     // 100/s is a decade off; 6000/min more
  assert.equal(nearestTenUnit(2), 'per-s');       // 2/s against 120/min
  assert.equal(nearestTenUnit(1), 'per-min');     // 1/s against 60/min: 0.78 decades nearer
  assert.equal(nearestTenUnit(1 / 6), 'per-min'); // 10/min
  assert.equal(nearestTenUnit(10 / 3600), 'per-h');
  assert.equal(nearestTenUnit(1e-6), 'per-h');
  // the tie between per-s and per-min: a·60a = 100, a = sqrt(100/60)
  const tie = Math.sqrt(100 / 60);
  assert.equal(nearestTenUnit(tie), 'per-s');
  assert.equal(nearestTenUnit(tie * 0.999), 'per-min');
  assert.equal(nearestTenUnit(tie * 1.001), 'per-s');
  // between per-min and per-h: 60a·3600a = 100
  const tie2 = Math.sqrt(100 / (60 * 3600));
  assert.equal(nearestTenUnit(tie2), 'per-min');
  assert.equal(nearestTenUnit(tie2 * 0.999), 'per-h');
  for (const v of [0, -3, NaN, null, undefined, Infinity]) assert.equal(nearestTenUnit(v), 'per-s', String(v));
});

test('rescale: bucket counts as a rate, nulls kept', () => {
  assert.deepEqual(rescale([10, 0, null, 25], 10, 'per-s'), [1, 0, null, 2.5]);
  assert.deepEqual(rescale([10, null], 10, 'per-min'), [60, null]);
  assert.deepEqual(rescale([1, 3], 300, 'per-h'), [12, 36]);
  assert.deepEqual(rescale([7200], 7200, 'per-s'), [1]);
  const src = [1, 2, null];
  const same = rescale(src, 10, 'count');
  assert.deepEqual(same, src);
  assert.notEqual(same, src, 'a copy');
  assert.deepEqual(rescale(null, 10, 'per-s'), []);
  assert.deepEqual(rescale([NaN, 'x'], 10, 'per-s'), [null, null]);
});

test('niceTop and yTicks: a top whose half is round, two or three gridlines', () => {
  const cases = [[0, 1], [-1, 1], [NaN, 1], [1, 1], [1.2, 1.5], [1.6, 2], [2.1, 3], [3.5, 4], [4.2, 5], [5.5, 6], [7, 8], [8.5, 10],
    [42, 50], [0.07, 0.08], [101, 150], [990, 1000]];
  for (const [m, want] of cases) assert.ok(Math.abs(niceTop(m, 'count') - want) < 1e-9, `niceTop(${m}) = ${niceTop(m, 'count')}, want ${want}`);
  // bytes: nice in the unit's own tier
  assert.equal(niceTop(1.3 * GB, 'bytes'), 1.5 * GB);
  assert.equal(niceTop(700 * MB, 'bytes'), 800 * MB);
  assert.equal(niceTop(1000 * MB, 'bytes'), 1000 * MB);
  assert.equal(niceTop(1100 * KB, 'bytes-per-s'), 1.5 * MB);
  assert.deepEqual(yTicks(1.5 * GB, 'bytes', 120), [0, 0.75 * GB, 1.5 * GB]);
  assert.equal(formatValue('bytes', 0.75 * GB), '768 MB');
  assert.deepEqual(yTicks(10, 'count', 120), [0, 5, 10]);
  assert.deepEqual(yTicks(3, 'count', 120), [0, 3], 'a count is never split in halves');
  assert.deepEqual(yTicks(3, 'per-s', 120), [0, 1.5, 3]);
  assert.deepEqual(yTicks(10, 'count', 64), [0, 10], 'a short plot has two');
  assert.deepEqual(yTicks(10, 'count', 72), [0, 5, 10]);
});

test('domainOf: the stacked top sets the scale; a ceiling shares it only within four times', () => {
  const stacks = stackValues([{ values: [1, 2, null] }, { stack: 'a', values: [3, null, 1] }, { stack: 'a', values: [4, 5, 1] }], 3);
  assert.deepEqual(domainOf(stacks, 'count'), { top: 8, max: 7, ceilingOn: false });
  assert.deepEqual(domainOf(stacks, 'count', { value: 20 }), { top: 20, max: 7, ceilingOn: true });
  assert.deepEqual(domainOf(stacks, 'count', { value: 40 }), { top: 8, max: 7, ceilingOn: false });
  const zero = stackValues([{ values: [0, 0, null] }], 3);
  assert.deepEqual(domainOf(zero, 'bytes', { value: 2 * GB }), { top: 2 * GB, max: 0, ceilingOn: true });
  assert.deepEqual(domainOf(zero, 'bytes'), { top: 1, max: 0, ceilingOn: false });
});

test('stackValues: a stack sits on what came before it; a gap adds nothing and is drawn as none', () => {
  const s = stackValues([
    { id: 'ok', stack: 'r', values: [5, 3, null, 2] },
    { id: 'err', stack: 'r', values: [1, null, 4, 0] },
    { id: 'dur', values: [9, 8] },
  ], 4);
  assert.deepEqual(s[0], { lo: [0, 0, 0, 0], hi: [5, 3, null, 2] });
  assert.deepEqual(s[1], { lo: [5, 3, 0, 2], hi: [6, null, 4, 2] });
  assert.deepEqual(s[2], { lo: [0, 0, 0, 0], hi: [9, 8, null, null] }, 'a short series is null after its end');
});

test('bucketAt: the bucket that holds a time, none outside', () => {
  assert.equal(bucketAt(1000, 10, 6, 1000), 0);
  assert.equal(bucketAt(1000, 10, 6, 1009.9), 0);
  assert.equal(bucketAt(1000, 10, 6, 1010), 1);
  assert.equal(bucketAt(1000, 10, 6, 1059), 5);
  assert.equal(bucketAt(1000, 10, 6, 1060), -1);
  assert.equal(bucketAt(1000, 10, 6, 999), -1);
  assert.equal(bucketAt(1000, 10, 0, 1000), -1);
  assert.equal(bucketAt(1000, 0, 6, 1000), -1);
  assert.equal(bucketAt(1000, 10, 6, null), -1);
  // charts of one group line up by time: a 10 s chart's bucket at 1h-chart
  // time, in a 5-minute chart and in a 10 s chart that starts 8 s earlier
  const t = 1766253600 + 37 * 10, mid = t + 5;
  assert.equal(bucketAt(1766253600, 300, 288, mid), 1);
  assert.equal(bucketAt(1766253600 - 8, 10, 360, mid), 38); // [T+372, T+382): its middle 2 s off, 37's 8 s
  assert.equal(bucketAt(1766253600 + 2, 10, 360, mid), 37);
});

test('runsOf and the paths: no line across a gap, never a zero for a null', () => {
  assert.deepEqual(runsOf([1, 2, null, null, 3, undefined, 4, 5]), [[0, 1], [4, 4], [6, 7]]);
  assert.deepEqual(runsOf([]), []);
  assert.deepEqual(runsOf([null]), []);
  const g = geometry(100, 50, 10, 10); // slot 10 px, y: 49 at 0, 1 at 10
  assert.equal(g.slot, 10);
  assert.equal(g.x(0), 5);
  assert.equal(g.y(0), 49);
  assert.equal(g.y(10), 1);
  const line = linePath([0, 10, null, 5, 5], g);
  assert.equal(line, 'M5 49L15 1M35 25L45 25');
  assert.equal(line.match(/M/g).length, 2, 'two runs, two subpaths');
  // a value alone between gaps is drawn across its slot
  assert.equal(linePath([null, 5, null], g), 'M10 25H20');
  const area = areaPath([0, 0, 0, 0], [10, null, 5, 5], g);
  assert.equal(area, 'M0 1H10V49H0ZM25 25L35 25L35 49L25 49Z');
  assert.equal(linePath([null, null], g), '');
  assert.equal(areaPath([0, 0], [null, null], g), '');
});

test('barPath: a bar a bucket with air between, a pixel at least, none for null or zero', () => {
  const g = geometry(100, 50, 10, 10);
  const d = barPath([0, 0, 0, 0], [10, null, 0, 0.01], g);
  assert.equal(d, 'M0.5 1h9V49h-9ZM30.5 48h9V49h-9Z');
  // stacked: the second series' bars start a pixel above where the first ends
  assert.equal(barPath([5], [10], geometry(10, 50, 1, 10)), 'M0.5 1h9V24h-9Z');
  // never wider than 24 px
  assert.equal(barPath([0], [10], geometry(100, 50, 1, 10)), 'M38 1h24V49h-24Z');
  // 4 px a slot is the narrowest with air
  assert.equal(barPath([0], [10], geometry(4, 50, 1, 10)), 'M0.5 1h3V49h-3Z');
});

test('barPath: under 4 px a slot, a run is one stepped area, the same shape the bars have', () => {
  // a step a bucket, no seams: one subpath for the run
  assert.equal(barPath([0, 0, 0, 0], [10, 10, 10, 10], geometry(10, 50, 4, 10)),
    'M0 1H2.5V1H5V1H7.5V1H10V49H7.5V49H5V49H2.5V49H0Z');
  assert.equal(barPath([0], [10], geometry(3, 50, 1, 10)), 'M0 1H3V49H0Z');
  // under a pixel a slot
  assert.equal(barPath([0, 0], [10, 10], geometry(1, 50, 2, 10)), 'M0 1H0.5V1H1V49H0.5V49H0Z');
  // a gap ends the run; a stacked zero has no height; a value on a stack starts a pixel above it
  const g = geometry(8, 50, 4, 10);
  assert.equal(barPath([0, 0, 2, 0], [3, null, 2, 5], g), 'M0 34.6H2V49H0ZM4 38.4H6V25H8V49H6V38.4H4Z');
  // a small value is a pixel high, as a bar's is
  assert.equal(barPath([0, 0], [0.01, 0], g), 'M0 48H2V49H4V49H2V49H0Z');
  // the same tops as the bars at any width: the shape doesn't change with the width
  const lo = [0, 0, 0, 0, 0, 0], hi = [3, 7, 1, 0, 9, 4];
  const tops = (d) => [...d.matchAll(/(?:M[\d.]+ |V)([\d.]+)/g)].map((m) => Number(m[1])).filter((y) => y < 49);
  const wide = barPath(lo, hi, geometry(600, 50, 6, 10)), narrow = barPath(lo, hi, geometry(18, 50, 6, 10));
  assert.equal(wide.match(/M/g).length, 5);
  assert.equal(narrow.match(/M/g).length, 1);
  assert.deepEqual(tops(narrow), tops(wide));
});

test('placeTip: beside the line, inside the box, clear of every label', () => {
  const box = { w: 150, h: 80, bw: 600, bh: 170, top: 24 };
  assert.deepEqual(placeTip({ ...box, x: 100 }, []), { left: 112, top: 24, hide: [] });
  assert.deepEqual(placeTip({ ...box, x: 550 }, []), { left: 388, top: 24, hide: [] }, 'left of the line at the right edge');
  // the ceiling's words at the top right: the tooltip turns to the other side…
  const ceil = { left: 480, right: 600, top: 24, bottom: 40, below: true };
  assert.deepEqual(placeTip({ ...box, x: 300 }, [ceil]), { left: 312, top: 24, hide: [] });
  assert.deepEqual(placeTip({ ...box, x: 400 }, [ceil]), { left: 238, top: 24, hide: [] });
  // …or goes under them when neither side is clear
  const wide = { left: 300, right: 600, top: 24, bottom: 40, below: true };
  assert.deepEqual(placeTip({ ...box, x: 560 }, [wide]), { left: 398, top: 42, hide: [] });
  // a y value at the left: the tooltip right of a line near it is clear of it
  const yl = { left: 0, right: 60, top: 25, bottom: 41, below: true };
  assert.deepEqual(placeTip({ ...box, x: 20 }, [yl]), { left: 32, top: 43, hide: [] });
  // nowhere clear: the first place, and what it covers steps aside
  const xl = { left: 100, right: 150, top: 100, bottom: 116 };
  const all = { left: 0, right: 600, top: 0, bottom: 120, below: false };
  assert.deepEqual(placeTip({ ...box, bh: 120, x: 100 }, [xl, all, yl]), { left: 112, top: 24, hide: [0, 1] });
  // a box too small for it: kept inside as far as it goes
  assert.deepEqual(placeTip({ ...box, x: 100, bw: 120, bh: 60 }, []), { left: 0, top: 0, hide: [] });
});

test('bandPath: shaded where above 0, slot edge to slot edge', () => {
  const g = geometry(100, 50, 10, 1);
  assert.equal(bandPath([0, 0.5, 1, 0, null, 0.2], g, 50), 'M10 0H30V50H10ZM50 0H60V50H50Z');
  assert.equal(bandPath(null, g, 50), '');
});

test('latestOf: the last value there is', () => {
  assert.equal(latestOf([1, 2, null]), 1);
  assert.equal(latestOf([null, null]), -1);
  assert.equal(latestOf(undefined), -1);
  assert.equal(latestOf([0]), 0);
});

// 2025-12-20 18:00:00 UTC (a Saturday), a round hour
const T = 1766253600;

test('timeTicks: HH:MM over an hour, as many as fit', () => {
  const narrow = timeTicks(T, 10, 360, 320);
  const wide = timeTicks(T, 10, 360, 1600);
  for (const k of [...narrow, ...wide]) assert.match(k.text, /^\d\d:\d\d$/, k.text);
  assert.deepEqual(narrow.map((k) => k.text), ['18:00', '18:15', '18:30', '18:45', '19:00']);
  assert.deepEqual(wide.map((k) => k.text).slice(0, 4), ['18:00', '18:05', '18:10', '18:15']);
  assert.equal(wide.length, 13);
  assert.deepEqual([narrow[0].align, narrow[2].align, narrow[4].align], ['start', 'middle', 'end']);
  assert.equal(narrow[2].x, 160);
  // never closer than a label and its air
  for (const set of [narrow, wide]) for (let i = 1; i < set.length; i++) assert.ok(set[i].x - set[i - 1].x >= 6 * 8 + 24);
});

test('timeTicks: HH:MM over a day, the day itself at midnight', () => {
  const t0 = T - 18 * 3600 + 7 * 60; // 00:07 on the 20th, 288 buckets of 5 minutes
  const ticks = timeTicks(t0 + 6 * 3600, 300, 288, 1000);
  for (const k of ticks) assert.match(k.text, /^(\d\d:\d\d|\d{1,2} [A-Z][a-z]{2})$/, k.text);
  assert.ok(ticks.some((k) => k.text === '21 Dec'), `the midnight is its day: ${ticks.map((k) => k.text)}`);
  assert.ok(!ticks.some((k) => k.text === '00:00'));
  const narrow = timeTicks(t0, 300, 288, 320);
  assert.deepEqual(narrow.map((k) => k.text), ['06:00', '12:00', '18:00', '21 Dec']);
});

test('timeTicks: day and month over 30 days', () => {
  const t0 = T - 30 * 86400;
  const wide = timeTicks(t0, 7200, 360, 1600);
  const narrow = timeTicks(t0, 7200, 360, 320);
  for (const k of [...wide, ...narrow]) assert.match(k.text, /^\d{1,2} (Nov|Dec)$/, k.text);
  assert.equal(narrow.length, 4);
  assert.deepEqual(narrow.map((k) => k.text), ['24 Nov', '1 Dec', '8 Dec', '15 Dec'], 'Mondays');
  assert.deepEqual(wide.slice(0, 3).map((k) => k.text), ['22 Nov', '24 Nov', '26 Nov']);
});

test('timeTicks: seconds where labels come closer than a minute; nothing for nothing', () => {
  const ticks = timeTicks(T, 2, 90, 1600); // three minutes at 2 s
  assert.ok(ticks.length > 3);
  for (const k of ticks) assert.match(k.text, /^\d\d:\d\d:\d\d$/, k.text);
  assert.deepEqual(timeTicks(T, 10, 0, 1000), []);
  assert.deepEqual(timeTicks(T, 10, 360, 0), []);
});

test('formatTime: the charts\' clock, the same as their tooltip\'s', () => {
  assert.equal(formatTime(T + 10, 2), '18:00:10');
  assert.equal(formatTime(T + 10, 10), '18:00:10');
  assert.equal(formatTime(T + 70, 60), '18:01');
  assert.equal(formatTime(T + 70, 300, true), '20 Dec, 18:01');
  assert.equal(formatTime(T, 2, true), '20 Dec, 18:00:00');
  assert.equal(formatTime(T + 10), '18:00:10', 'a second by default');
  assert.equal(formatTime(T + 10, 10), bucketWords(T + 10, 10, false), 'what the tooltip says of a bucket under a minute');
  for (const v of [null, undefined, NaN]) assert.equal(formatTime(v, 2), '—');
});

test('bucketWords, crossesDay, spanWords', () => {
  assert.equal(bucketWords(T + 10, 10, false), '18:00:10');
  assert.equal(bucketWords(T, 300, false), '18:00–18:05');
  assert.equal(bucketWords(T, 300, true), '20 Dec, 18:00–18:05');
  assert.equal(bucketWords(T, 7200, false), '20 Dec, 18:00–20:00');
  assert.equal(crossesDay(T, 3600), false);
  assert.equal(crossesDay(T, 6 * 3600 + 1), true);
  assert.equal(spanWords(3600), '1 hour');
  assert.equal(spanWords(86400), '24 hours');
  assert.equal(spanWords(30 * 86400), '30 days');
  assert.equal(spanWords(180), '3 minutes');
  assert.equal(spanWords(1), '1 second');
});

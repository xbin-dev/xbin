// The admin console's gauges of the server's figures (GET /capacity), their
// numbers and words without a browser: workspace-template/tiles/admin/tabs/
// capacity-model.js. Run by `make js-test`.
process.env.TZ = 'UTC';

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { gauges } from '../workspace-template/tiles/admin/tabs/capacity-model.js';

const DAY = 86400, AT = 1767110400; // 2025-12-30 16:00 UTC
const fig = (now, today, high, more = {}) => ({ now, today: { high: today, at: AT - 3600 }, days30: { high, at: AT - 5 * DAY }, ...more });
const CAP = {
  at: AT, since: AT - 90 * DAY,
  people: fig(3, 5, 12, { limit: 128, capsHit: { today: 0, days30: 0 } }),
  backends: fig(14, 15, 22),
  volumes: fig(40, 41, 44),
  fuseMounts: fig(50, 51, 54, { limit: 1000 }),
  requests: fig(120, 400, 900),
  memory: fig(2 * 2 ** 30, 3 * 2 ** 30, 4 * 2 ** 30, { limit: 16 * 2 ** 30, inUse: 8 * 2 ** 30 }),
};
const by = (cap) => Object.fromEntries(gauges(cap).map((g) => [g.id, g]));

test('a gauge a figure: what is now, the high as a mark, the limit as the end', () => {
  const g = by(CAP);
  assert.deepEqual(gauges(CAP).map((x) => x.id), ['people', 'volumes', 'requests', 'memory']);
  assert.deepEqual([g.people.now, g.people.of], ['3', '128']);
  assert.equal(g.people.fill, 3 / 128);
  assert.equal(g.people.mark, 12 / 128);
  assert.equal(g.people.open, false);
  assert.equal(g.people.tone, '');
  assert.deepEqual(g.people.highs.map((h) => h.words), ['5 today', '12 in 30 d']);
  assert.match(g.people.highs[1].title, /Dec 25/, 'when it was, for whoever points at it');
});

test('without a limit the end is open, and the high stands before it', () => {
  const g = by(CAP).requests;
  assert.equal(g.of, '');
  assert.equal(g.open, true);
  assert.ok(g.mark > 0.6 && g.mark < 0.95, `the mark at ${g.mark}`);
  assert.ok(Math.abs(g.fill / g.mark - 120 / 900) < 1e-9, 'both on one scale');
  // how many people fit follows from the memory unless somebody set a number: xbind sends no limit then
  const people = by({ ...CAP, people: { ...fig(194, 194, 194), capsHit: { today: 0, days30: 0 } } }).people;
  assert.deepEqual([people.of, people.open, people.tone, people.markTone], ['', true, '', '']);
  const none = by({ ...CAP, requests: fig(0, 0, 0) }).requests;
  assert.deepEqual([none.now, none.fill, none.mark], ['0', 0, null], 'nothing yet: no mark');
});

test('what others take of the same limit is the pale part: other programs\' mounts, the rest of the server\'s memory', () => {
  const g = by(CAP);
  assert.deepEqual([g.volumes.now, g.volumes.of], ['40', '1,000'], 'the volumes, against the limit of FUSE mounts');
  assert.equal(g.volumes.fill, 40 / 1000);
  assert.ok(Math.abs(g.volumes.rest - 10 / 1000) < 1e-9, 'ten mounts of other programs');
  assert.equal(g.volumes.mark, 44 / 1000);
  assert.match(g.volumes.title, /mount_max/);
  assert.deepEqual([g.memory.now, g.memory.of], ['2.0 GB', '16.0 GB']);
  assert.equal(g.memory.fill, 2 / 16);
  assert.equal(g.memory.rest, 6 / 16);
  assert.match(g.memory.title, /8\.0 GB/, 'what the whole server takes');
});

test('the tone says how near: amber from 80 %, red at the end; a past high marks itself', () => {
  const tone = (cap, id) => by(cap)[id].tone;
  const people = (now, high) => ({ ...CAP, people: { ...fig(now, high, high, { limit: 128 }), capsHit: { today: 0, days30: 0 } } });
  assert.equal(tone(people(102, 102), 'people'), '');
  assert.equal(tone(people(103, 103), 'people'), 'warn');
  assert.equal(tone(people(122, 122), 'people'), 'bad');
  const past = by(people(10, 110)).people;
  assert.deepEqual([past.tone, past.markTone], ['', 'warn'], 'it is far from it now, and was near');
  // the mounts of others fill the same limit
  assert.equal(tone({ ...CAP, fuseMounts: fig(900, 900, 900, { limit: 1000 }) }, 'volumes'), 'warn');
  // the server's memory runs out whoever takes it
  assert.equal(tone({ ...CAP, memory: { ...CAP.memory, inUse: 15.5 * 2 ** 30 } }, 'memory'), 'bad');
});

test('past the limit (one that was lowered, or people\'s versions changing over) nothing leaves the bar', () => {
  const g = by({ ...CAP, people: { ...fig(9, 20, 20, { limit: 8 }), capsHit: { today: 0, days30: 0 } },
    memory: { ...CAP.memory, inUse: 40 * 2 ** 30 } });
  assert.deepEqual([g.people.fill, g.people.mark], [1, 1]);
  assert.equal(g.memory.fill + g.memory.rest, 1);
});

test('how often there was no room is said where it happened', () => {
  assert.equal(by(CAP).people.hits, null);
  const a = by({ ...CAP, people: { ...CAP.people, capsHit: { today: 3, days30: 17, at: AT - 60 } } }).people.hits;
  assert.deepEqual([a.words, a.tone], ['no room 17×', 'warn']);
  assert.match(a.title, /3 today/);
  const old = by({ ...CAP, people: { ...CAP.people, capsHit: { today: 0, days30: 17, at: AT - 9 * DAY } } }).people.hits;
  assert.equal(old.tone, '', 'none today');
});

test('a history younger than thirty days says how long it is', () => {
  const words = (since) => by({ ...CAP, since }).people.highs.map((h) => h.words);
  // since is the beginning of a day of the server's, wherever the browser is
  assert.deepEqual(words(AT - 16 * 3600 - 2 * DAY), ['5 today', '12 in 3 d']);
  assert.deepEqual(words(AT - 16 * 3600), ['5 today'], 'it began today');
  assert.deepEqual(words(undefined), ['5 today']);
});

test('no separator glyph, no sentence; an answer of a later xbind with more in it, and one that lacks a figure', () => {
  for (const g of gauges(CAP)) {
    const seen = [g.label, g.now, g.of, ...g.highs.map((h) => h.words)].join(' ');
    assert.doesNotMatch(seen + g.title, /·|—/);
    assert.ok(g.label.split(' ').length <= 3, g.label);
    assert.ok(g.aria.length > 0);
  }
  assert.equal(gauges({ ...CAP, later: { now: 1 } }).length, 4);
  assert.deepEqual(gauges({ at: AT, people: CAP.people }).map((g) => g.id), ['people']);
  assert.deepEqual(gauges(null), []);
});

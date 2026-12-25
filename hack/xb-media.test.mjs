// What `files`, `player` and `map` compute (web/xb/media-format.js, D419),
// held to native/spec/media-vectors.json as the app is (MediaModelTests).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileKind, fileIcon, fileWord, sizeWords, playTime, nextRate, rateWords, mapFit, mapPlace, mapMarkers } from '../web/xb/media-format.js';
import { ICONS } from '../web/xb/vocab.js';

const v = JSON.parse(readFileSync(new URL('../native/spec/media-vectors.json', import.meta.url)));

test('a file: its kind by the media type, else by the extension; its icon and word', () => {
  for (const x of v.kinds) {
    const k = fileKind(x.name, x.mime);
    assert.deepEqual([k, fileIcon(k), fileWord(k)], [x.kind, x.icon, x.word], `${x.name} ${x.mime}`);
    assert.ok(ICONS[x.icon], x.icon);
  }
});

test('sizes, times and speeds in words', () => {
  for (const x of v.sizes) assert.equal(sizeWords(x.bytes), x.words, String(x.bytes));
  for (const x of v.times) assert.equal(playTime(x.seconds), x.words, String(x.seconds));
  for (const x of v.rates) assert.deepEqual([nextRate(x.rate), rateWords(x.rate)], [x.next, x.words]);
});

test("a map's frame holds every place, with room round them", () => {
  const near = (a, b, e, what) => assert.ok(Math.abs(a - b) <= e, `${what}: ${a} for ${b}`);
  for (const x of v.maps) {
    const fit = mapFit(x.markers);
    if (!x.fit) { assert.equal(fit, null); continue; }
    for (const k of ['x', 'y', 'w', 'h']) near(fit[k], x.fit[k], 1e-8, `${x.about} ${k}`);
    mapMarkers(x.markers).forEach((m, i) => {
      const p = mapPlace(fit, m, 320, 160);
      near(p.x, x.points[i][0], 0.01, x.about); near(p.y, x.points[i][1], 0.01, x.about);
      assert.ok(p.x > 0 && p.x < 320 && p.y > 0 && p.y < 160, `${x.about}: inside`);
    });
  }
});

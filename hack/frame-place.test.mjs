// hack/frame-place.test.mjs — where in its page a tile's frame is
// (web/frame-place.js): a link's ?query beside what the frame's URL has, and
// never one of xbind's own names.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cleanQuery, withQuery, visit, cleanHash } from '../web/frame-place.js';

test("a link's query: its own names, bounded, nothing that ends it", () => {
  assert.equal(cleanQuery('?order=17&by=a%2Fb'), 'order=17&by=a%2Fb');
  assert.equal(cleanQuery('order=17#top'), 'order=17');
  assert.equal(cleanQuery('a=1\n&frame=x&%66rame=y&xbin_ticket=z&xbin-appearance=dark&b'), 'a=1&b', "xbind's names go");
  assert.equal(cleanQuery('x'.repeat(5000)).length, 2048);
  assert.equal(cleanQuery(undefined), '');
});

test('it goes beside what the frame loads with', () => {
  assert.equal(withQuery('/c/apps/x/', 'order=17'), '/c/apps/x/?order=17');
  assert.equal(withQuery('/c/apps/x/?frame=t', 'order=17'), '/c/apps/x/?frame=t&order=17');
  assert.equal(withQuery('/c/apps/x/', ''), '/c/apps/x/');
});

test('visit: loaded anew at the place, or first there', () => {
  let loads = 0;
  const f = { _frame: null, _renavigate() { loads++; } };
  visit(f, '?order=17', '#top');
  assert.deepEqual([f._query, f._loc, loads], ['order=17', 'top', 0], 'no frame yet: its first load goes there');
  f._frame = {};
  visit(f, 'order=18', '');
  assert.deepEqual([f._query, f._loc, loads], ['order=18', '', 1]);
  assert.equal(cleanHash('#a\u0000b'), 'ab');
});

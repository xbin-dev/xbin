// hack/home-several.test.mjs — the home chip of a session on several tiles
// (web/home-several.js): which of its tiles keep the person's home out, and
// what its dialog says of them.
import test from 'node:test';
import assert from 'node:assert/strict';
import { keepOut, homeSetTip, homeSetAboutWords } from '../web/home-several.js';
import { shortNames } from '../web/several.js';

const TILES = ['apps/orders', 'apps/shop', 'crm/shop'], NAMES = shortNames(TILES);
const own = { mode: 'own' }, trusted = { mode: 'own', trusted: true };
const fresh = (tile, x = {}, trust = {}) => ({ mode: 'fresh', choice: 'fresh', ...x, trust: { tile, basis: `b:${tile}`, ownerKind: 'you', editors: ['bob'], allowed: true, ...trust } });

test('the tiles that keep it out: not the person\'s own, nor one they trust', () => {
  assert.deepEqual(keepOut([own, fresh('apps/shop'), trusted], NAMES).map((q) => [q.tile, q.at]), [['apps/shop', 'apps/shop']]);
  assert.deepEqual(keepOut([fresh('apps/orders'), own, fresh('crm/shop')], NAMES).map((q) => q.at), ['orders', 'crm/shop']);
  assert.deepEqual(keepOut([own, trusted, {}], NAMES), []);
});

test('its dialog lists them as the question does, and its one press is for all of them', () => {
  const w = homeSetAboutWords([own, fresh('apps/shop'), fresh('crm/shop', {}, { ownerKind: 'org', owner: 'crm', editors: [] })], { mode: 'fresh' }, TILES);
  assert.equal(w.title, 'Your home on these tiles: fresh');
  assert.equal(w.intro, 'Others can change 2 of the 3 tiles');
  assert.deepEqual(w.facts.map((f) => [f.label, f.chips]), [['apps/shop', ['bob']], ['crm/shop', ['org crm']]]);
  assert.equal(w.trust.label, 'Trust these 2 tiles');
  assert.deepEqual(w.ask.map((q) => [q.tile, q.basis]), [['apps/shop', 'b:apps/shop'], ['crm/shop', 'b:crm/shop']]);
  assert.equal(w.basis, 'b:apps/shop b:crm/shop');
  assert.equal(w.trusted, 'Trusted. New sessions on these 3 tiles have your real home; open ones keep theirs');
  assert.equal(w.forget, ''); // the first tile is the person's: its fresh home isn't said
});

test('one of them only, all of them, and the fresh home it runs on: the first tile\'s', () => {
  const one = homeSetAboutWords([own, fresh('apps/shop'), trusted], { mode: 'fresh' }, TILES);
  assert.deepEqual([one.intro, one.trust.label], ['Others can change 1 of the 3 tiles', 'Trust apps/shop']);
  const all = homeSetAboutWords([fresh('apps/orders', { fresh: { id: 'h1', tile: 'apps/orders' } }), fresh('apps/shop', { fresh: { id: 'h2' } }), fresh('crm/shop')], { mode: 'fresh', confined: true, netInstead: 'internet' }, TILES);
  assert.equal(all.intro, 'Others can change all 3 tiles');
  assert.deepEqual([all.forget, all.row.id], ['Forget the home on orders', 'h1']);
  assert.equal(all.lines.length, 3);
  assert.match(all.lines[1], /^Until you trust these tiles/);
});

test('trust switched off for one of them: no press, and why', () => {
  const w = homeSetAboutWords([own, fresh('apps/shop'), fresh('crm/shop', {}, { allowed: false, forbidden: 'Your host switched trusting off' })], { mode: 'fresh' }, TILES);
  assert.equal(w.trust, null);
  assert.equal(w.forbidden, 'Your host switched trusting off.');
});

test('trusted since: nothing keeps it out of the next one', () => {
  const w = homeSetAboutWords([own, trusted, trusted], { mode: 'fresh' }, TILES);
  assert.deepEqual([w.title, w.trust, w.lines], ['Your home on these tiles: yours', null, ['This session keeps the fresh home; new ones have your real home']]);
  assert.deepEqual(w.facts, [{ key: 'tiles', label: 'Tiles', chips: ['orders', 'apps/shop', 'crm/shop'] }]);
});

test('the chip\'s tip speaks of the tiles; where all are the person\'s it is one tile\'s', () => {
  assert.match(homeSetTip({ mode: 'fresh' }).tip, /^Nothing from your home is visible to these tiles/);
  assert.match(homeSetTip({ mode: 'fresh', confined: true }).tip, /confined like a member's until you trust them/);
  assert.match(homeSetTip(trusted).tip, /^You trust these tiles/);
  assert.deepEqual(homeSetTip(own), {});
  for (const w of [homeSetTip({ mode: 'fresh' }), homeSetAboutWords([fresh('apps/orders'), own, own], { mode: 'fresh' }, TILES)]) assert.doesNotMatch(JSON.stringify(w), /·/);
});

// hack/side-model.test.mjs — what the sidebar's sections list (D405):
// workspace-template/shell/side-model.js, pure (`make js-test`).
import test from 'node:test';
import assert from 'node:assert/strict';
import { groupSections, sectionOfItem, itemsFor, itemId, folderSections, screenGroups, byName, matches, secState, withSec, views, pullOut, putBack, mobileTabIds, orderTabs, ownerLabel } from '../workspace-template/shell/side-model.js';

test('a folder shows in the sections it holds something of, an empty one where it was made', () => {
  const fs = [
    { id: 'a', items: ['apps/x', '#screen:s1'] },
    { id: 'b', items: [] , for: 'mobile' },
    { id: 'c', items: [] },
    { id: 'd', items: [] }, { id: 'e', parent: 'd', items: ['#mobile:m1'] },
    { id: 'f', items: ['#later:z'] }, // an item of a kind this shell doesn't know
  ];
  const got = Object.fromEntries([...folderSections(fs)].map(([k, v]) => [k, [...v].sort().join()]));
  assert.deepEqual(got, { a: 'screens,tiles', b: 'mobile', c: 'tiles', d: 'mobile', e: 'mobile', f: 'tiles' });
  assert.deepEqual(itemsFor(fs[0], 'tiles'), ['apps/x']);
  assert.deepEqual(itemsFor(fs[0], 'screens'), ['#screen:s1']);
  assert.deepEqual(['apps/a', '#orgscreen:o', '#mobile:m'].map(sectionOfItem), ['tiles', 'screens', 'mobile']);
  assert.equal(itemId('#screen:a:b'), 'a:b');
  assert.equal(itemId('apps/a'), 'apps/a');
});
test('a tab group shows where its screens are of, and so does a folder it is filed in (D434)', () => {
  const web = { tabs: [{ kind: 'personal' }, { kind: 'org' }] }, both = { tabs: [{ kind: 'mobile' }, { kind: 'org' }] };
  assert.deepEqual([groupSections(web), groupSections(both)], [['screens'], ['screens', 'mobile']]);
  const fs = [{ id: 'a', items: ['#tabs:g'] }, { id: 'b', items: ['#tabs:h', 'apps/x'] }, { id: 'c', items: ['#tabs:gone'], for: 'screens' }];
  const got = Object.fromEntries([...folderSections(fs, new Map([['#tabs:g', web], ['#tabs:h', both]]))].map(([k, v]) => [k, [...v].sort().join()]));
  assert.deepEqual(got, { a: 'screens', b: 'mobile,screens,tiles', c: 'screens' }, 'one that isn\'t in the sidebar counts for nothing');
});
test('folders that name each other as parents end', () => {
  const m = folderSections([{ id: 'a', parent: 'b', items: [] }, { id: 'b', parent: 'a', items: ['#screen:s'] }]);
  assert.equal(m.size, 2);
});
test('screens: mine outside my folders, then each organisation, in the order of the memberships', () => {
  const g = screenGroups([{ id: '1' }, { id: '2' }], [{ id: '3', org: 'zeta' }, { id: '4', org: 'alpha' }, { id: '5', org: 'gone' }], new Set(['2']), ['alpha', 'zeta', 'empty']);
  assert.deepEqual(g.map((x) => [x.key, x.items.map((i) => i.s.id).join()]), [['mine', '1'], ['org:alpha', '4'], ['org:zeta', '3'], ['org:gone', '5']]);
  assert.deepEqual(['mine', 'workspace', 'org:alpha'].map(ownerLabel), ['Mine', 'Workspace', 'alpha']);
});
test('names: case and accents aside, 2 before 10', () => {
  assert.deepEqual(byName(['b10', 'B2', 'Éa', 'ea', 'a'], (x) => x), ['a', 'B2', 'b10', 'Éa', 'ea']);
});
test('the filter: every word, in any of a row\'s texts', () => {
  assert.ok(matches('', 'x'));
  assert.ok(matches('ops crm', 'apps/crm', 'Ops board'));
  assert.ok(!matches('ops zzz', 'apps/crm', 'Ops board'));
  assert.ok(!matches('a', undefined, ''));
});
test('how the sections were left', () => {
  assert.deepEqual(secState({}, 'tiles'), { closed: false, az: false, h: 0 });
  assert.equal(secState({}, 'sys').closed, true);
  const side = { width: 224, ...withSec({ sec: { tiles: { az: true } } }, 'tiles', { closed: true }) };
  assert.deepEqual(side.sec.tiles, { az: true, closed: true });
});
test('the switcher: all three in it at first; pulled out and put back; never empty', () => {
  assert.deepEqual(views({}), { tabs: ['tiles', 'screens', 'mobile'], tab: 'tiles', split: [] });
  assert.equal(views({ tab: 'nope' }).tab, 'tiles');
  let side = { tab: 'screens' };
  side = { ...side, ...pullOut(side, 'screens') }; // the one shown: the switcher goes on to another
  assert.deepEqual(views(side), { tabs: ['tiles', 'mobile'], tab: 'tiles', split: ['screens'] });
  assert.equal(pullOut(side, 'screens'), null);
  side = { ...side, ...pullOut(side, 'mobile') };
  assert.deepEqual(views(side), { tabs: ['tiles'], tab: 'tiles', split: ['screens', 'mobile'] });
  assert.equal(pullOut(side, 'tiles'), null, 'the last stays');
  side = { ...side, ...putBack(side, 'mobile') };
  assert.deepEqual(views(side), { tabs: ['tiles', 'mobile'], tab: 'mobile', split: ['screens'] });
  assert.equal(views({ sec: { tiles: { split: true }, screens: { split: true }, mobile: { split: true } } }).tabs.length, 1, 'a layout that says all three');
});
test('tabs: the mobile ones that exist, once; the person\'s order, the rest after', () => {
  assert.deepEqual(mobileTabIds({ mobileTabs: ['a', 'gone', 'a', 'b'] }, [{ id: 'a' }, { id: 'b' }]), ['a', 'b']);
  assert.deepEqual(mobileTabIds({ mobileTabs: 'junk' }, [{ id: 'a' }]), []);
  assert.deepEqual(orderTabs([{ id: 'x' }, { id: 'y' }, { id: 'z' }], ['z', 'nope', 'x', 'z']).map((t) => t.id), ['z', 'x', 'y']);
});

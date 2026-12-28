// hack/tab-groups.test.mjs — tab groups (D434): workspace-template/shell/tab-groups.js, pure (`make js-test`).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readGroups, groupOf, freeName, gather, strip, place, make, hit, landing, preview, EDGE } from '../workspace-template/shell/tab-groups.js';

const G = (id, tabs, x = {}) => ({ id, name: id.toUpperCase(), tabs, ...x });
const show = ({ ids, groups }) => `${ids.join('')} ${groups.map((g) => `${g.id}[${g.tabs.join('')}]`).join(' ')}`.trim();
// a strip drawn from a word: 'a (g b c) d' unfolded, 'a <g b c> d' folded; every box 100 px, from 10
function draw(words) {
  const out = [];
  let on = '', open = true, l = 10;
  for (const w of words.split(' ')) {
    const m = /^([(<]?)(\w+)([)>]?)$/.exec(w);
    if (m[1]) { on = m[2]; open = m[1] === '('; out.push({ kind: 'group', id: m[2], in: '', open, l, w: 100 }); l += 100; } else if (!on || open) { out.push({ kind: 'tab', id: m[2], in: on, l, w: 100 }); l += 100; }
    if (m[3]) on = '';
  }
  return out;
}
const at = (boxes, id, f) => { const b = boxes.find((x) => x.id === id); return b.l + b.w * f; };

test('what is stored is read well formed', () => {
  assert.deepEqual(readGroups(undefined), []);
  assert.deepEqual(readGroups({ tabGroups: 'x' }), []);
  const got = readGroups({ tabGroups: [null, { id: 'g', name: ' ', tabs: ['a', 'a', 3, 'b'], later: 1 }, { id: 'g', tabs: ['z'] }, { id: 'h', name: 'H', tabs: ['b'] }, { id: 'i', name: 'I', tabs: ['b', 'c'] }] });
  assert.deepEqual(got, [{ id: 'g', name: 'Group', tabs: ['a', 'b'], later: 1 }, { id: 'i', name: 'I', tabs: ['c'] }], 'one group an id, one group a tab, none empty, what it does not know kept');
  assert.equal(groupOf(got, 'c').id, 'i');
  assert.equal(freeName([G('x', ['a'], { name: 'Group 1' }), G('y', ['b'], { name: 'Group 3' })]), 'Group 2');
});
test('a group\'s tabs stand together, where the first of them is, in its own order', () => {
  assert.equal(gather([...'abcd'], [G('g', ['d', 'b'])]).join(''), 'adbc');
  assert.equal(gather([...'abcd'], [G('g', ['c', 'gone', 'a'])]).join(''), 'cabd');
  const s = strip([...'abcd'].map((id) => ({ id })), [G('g', ['d', 'shut', 'b'])]);
  assert.deepEqual(s.map((u) => u.tab?.id ?? `${u.group.id}:${u.tabs.map((t) => t.id).join('')}`), ['a', 'g:db', 'c']);
});
test('moving a tab: among the others, into a group, out of it; an emptied group goes', () => {
  const m = { ids: [...'abcde'], groups: [G('g', ['b', 'c'])] };
  assert.equal(show(place(m, { tab: 'a' }, { before: { tab: 'e' }, group: '' })), 'bcdae g[bc]');
  assert.equal(show(place(m, { tab: 'e' }, { before: { group: 'g' }, group: '' })), 'aebcd g[bc]');
  assert.equal(show(place(m, { tab: 'a' }, { before: { tab: 'c' }, group: 'g' })), 'bacde g[bac]', 'from the left: the group stays put');
  assert.equal(show(place(m, { tab: 'e' }, { before: null, group: 'g' })), 'abced g[bce]');
  assert.equal(show(place(m, { tab: 'b' }, { before: null, group: '' })), 'acdeb g[c]');
  assert.equal(show(place(m, { tab: 'c' }, { before: { tab: 'b' }, group: 'g' })), 'acbde g[cb]');
  const one = { ids: [...'ab'], groups: [G('g', ['b'])] };
  assert.equal(show(place(one, { tab: 'b' }, { before: null, group: 'g' })), 'ab g[b]', 'onto its own place');
  assert.equal(show(place(one, { tab: 'b' }, { before: { tab: 'a' }, group: '' })), 'ba');
});
test('moving a group takes its tabs along, its closed ones too', () => {
  const m = { ids: [...'abcde'], groups: [G('g', ['b', 'c']), G('h', ['d'])] };
  assert.equal(show(place(m, { group: 'g' }, { before: null, group: '' })), 'adebc g[bc] h[d]');
  assert.equal(show(place(m, { group: 'h' }, { before: { group: 'g' }, group: '' })), 'adbce g[bc] h[d]');
  assert.equal(show(place(m, { group: 'g' }, { before: { tab: 'a' }, group: '' })), 'bcade g[bc] h[d]');
});
test('a new group stands where the tab dropped on was', () => {
  const m = { ids: [...'abcd'], groups: [G('g', ['d'])] };
  assert.equal(show(make(m, G('n', ['c', 'a']), 'c')), 'bcad g[d] n[ca]');
  assert.equal(show(make(m, G('n', ['a', 'd']), 'a')), 'adbc n[ad]', 'its tab leaves the group it was in, which was all it had');
  assert.equal(show(make({ ids: [...'ab'], groups: [] }, G('n', ['b', 'a']), 'b')), 'ba n[ba]');
});

test('the middle three quarters of a tab group, its edges are places beside it', () => {
  const b = draw('a b c'), d = { tab: 'a' };
  assert.equal(EDGE, 0.125);
  assert.deepEqual(hit(b, at(b, 'b', 0.12), d), { before: { tab: 'b' }, group: '' });
  assert.deepEqual(hit(b, at(b, 'b', 0.13), d), { on: { tab: 'b' }, group: '' });
  assert.deepEqual(hit(b, at(b, 'b', 0.87), d), { on: { tab: 'b' }, group: '' });
  assert.deepEqual(hit(b, at(b, 'b', 0.88), d), { before: { tab: 'c' }, group: '' });
  assert.deepEqual(hit(b, at(b, 'c', 0.95), d), { before: null, group: '' });
  assert.deepEqual(hit(b, 900, d), { before: null, group: '' });
  assert.deepEqual(hit(b, 0, { tab: 'c' }), { before: { tab: 'a' }, group: '' });
  assert.equal(hit(b, at(b, 'a', 0.5), d), null, 'over itself: nothing');
  assert.deepEqual(hit(b, at(b, 'a', 0.95), { tab: 'b' }), { before: { tab: 'c' }, group: '' }, 'beside its own place: the place it has');
  assert.deepEqual(hit([], 5, d), { before: null, group: '' });
});
test('an unfolded group: its head, its tabs, the way in and out', () => {
  const b = draw('a (g b c) d'), d = { tab: 'a' };
  assert.deepEqual(hit(b, at(b, 'g', 0.05), d), { before: { group: 'g' }, group: '' });
  assert.deepEqual(hit(b, at(b, 'g', 0.5), d), { on: { group: 'g' }, group: 'g' });
  assert.deepEqual(hit(b, at(b, 'g', 0.95), d), { before: { tab: 'b' }, group: 'g' });
  assert.deepEqual(hit(b, at(b, 'b', 0.05), d), { before: { tab: 'b' }, group: 'g' });
  assert.deepEqual(hit(b, at(b, 'b', 0.5), d), { on: { tab: 'b' }, group: 'g' });
  assert.deepEqual(hit(b, at(b, 'c', 0.95), d), { before: null, group: 'g' }, 'the last one\'s far edge is still inside');
  assert.deepEqual(hit(b, at(b, 'd', 0.05), d), { before: { tab: 'd' }, group: '' }, 'the next one\'s near edge is outside');
  const own = { tab: 'b', from: 'g' };
  assert.deepEqual(hit(b, at(b, 'c', 0.4), own), { before: { tab: 'c' }, group: 'g' }, 'among its own: halves, nothing to group');
  assert.deepEqual(hit(b, at(b, 'c', 0.6), own), { before: null, group: 'g' });
  assert.deepEqual(hit(b, at(b, 'g', 0.5), { tab: 'c', from: 'g' }), { before: { tab: 'b' }, group: 'g' });
  assert.deepEqual(hit(b, at(b, 'g', 0.05), own), { before: { group: 'g' }, group: '' }, 'out at the left');
});
test('a folded group is one tab; a group dragged goes beside things, never into them', () => {
  const f = draw('a <g b c> d');
  assert.equal(f.length, 3);
  assert.deepEqual(hit(f, at(f, 'g', 0.95), { tab: 'a' }), { before: { tab: 'd' }, group: '' });
  assert.deepEqual(hit(f, at(f, 'g', 0.5), { tab: 'a' }), { on: { group: 'g' }, group: 'g' });
  const b = draw('a (g b c) (h d e) z');
  assert.deepEqual(hit(b, at(b, 'a', 0.4), { group: 'g' }), { before: { tab: 'a' }, group: '' });
  assert.equal(hit(b, at(b, 'c', 0.4), { group: 'g' }), null);
  assert.deepEqual(hit(b, at(b, 'd', 0.4), { group: 'g' }), { before: { group: 'h' }, group: '' }, 'the other group\'s left half');
  assert.deepEqual(hit(b, at(b, 'd', 0.6), { group: 'g' }), { before: { tab: 'z' }, group: '' }, 'its right half');
  assert.deepEqual(hit(b, at(b, 'a', 0.6), { group: 'h' }), { before: { group: 'g' }, group: '' });
});
test('a drop onto a group\'s tab comes after it, onto the group at its end', () => {
  const g = G('g', ['b', 'c']);
  assert.deepEqual(landing({ on: { tab: 'b' }, group: 'g' }, g), { before: { tab: 'c' }, group: 'g' });
  assert.deepEqual(landing({ on: { tab: 'c' }, group: 'g' }, g), { before: null, group: 'g' });
  assert.deepEqual(landing({ on: { group: 'g' }, group: 'g' }, g), { before: null, group: 'g' });
  assert.deepEqual(landing({ before: null, group: '' }, null), { before: null, group: '' });
});
// what the preview shows is the order the drop makes: every place of every drag, against place()
test('the preview is the order the drop makes', () => {
  const groups = [G('g', ['b', 'c'], { open: true }), G('h', ['e'], { open: true })], ids = [...'abcdef'];
  const boxes = draw('a (g b c) d (h e) f');
  const seen = (list, gs) => strip(list.map((id) => ({ id })), gs).flatMap((u) => (u.tab ? [u.tab.id] : [u.group.id, ...u.tabs.map((t) => t.id)])).join('');
  let n = 0;
  for (const drag of [...ids.map((tab) => ({ tab, from: groupOf(groups, tab)?.id ?? '' })), { group: 'g' }, { group: 'h' }]) {
    for (let x = 0; x < 960; x += 3) {
      const to = hit(boxes, x, drag);
      if (!to || to.on) { assert.deepEqual(preview(boxes, drag, to).dx, boxes.map(() => 0)); continue; }
      const { dx } = preview(boxes, drag, to), now = boxes.map((b, i) => ({ id: b.id, l: b.l + dx[i] })).sort((p, q) => p.l - q.l);
      assert.deepEqual(now.map((b) => b.l), boxes.map((b) => b.l), 'no gap, nothing over another');
      const after = place({ ids, groups }, drag, to);
      const gone = groups.filter((g) => !after.groups.some((y) => y.id === g.id)).map((g) => g.id); // a group emptied by it: its head goes with the drop
      assert.equal(now.map((b) => b.id).filter((id) => !gone.includes(id)).join(''), seen(after.ids, after.groups), JSON.stringify({ drag, to }));
      n++;
    }
  }
  assert.ok(n > 1000);
  const p = preview(boxes, { tab: 'new' }, { before: { tab: 'c' }, group: 'g' }, 80);
  assert.deepEqual([p.ghost, p.dx.join()], [310, '0,0,0,80,80,80,80,80'], 'a screen from the sidebar: a gap as wide as its tab');
});

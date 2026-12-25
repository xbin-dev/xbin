// A list's rows by key (D419, native/spec/tree.md §6 "Rows by key"): the
// wire names rows by wire keys, the tile by its own — `selected`, `select`
// and `move` are translated by the runtime (web/xb/rt-lists.js) — and a
// dropped row's order: the shadow follows the app's, a tile that refuses it
// puts the row back, a patch that crossed the drop is repaired. And the
// days a `separator` says (kit-vectors.json `day`; the app answers the same).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const { html, repeat, createRuntime } = await import(new URL('../web/xb-native.js', import.meta.url).href);
const { fullCaps } = await import('/vendor/xb/vocab.js');
const { applyOps, cloneJSON } = await import('/vendor/xb/rt-diff.js');
const L = await import('/vendor/xb/rt-lists.js');
const K = await import('/vendor/xb/kit-format.js');

function mk() {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false, caps: fullCaps() });
  let app = null; // the app's copy of the tree, as patches make it
  let n = 0;
  const take = () => { for (const m of msgs.splice(0)) { if (m.op === 'mount') app = cloneJSON(m.root); else if (m.op === 'patch') applyOps(app, m.ops); if (m.n) n = m.n; } return app; };
  return { rt, msgs, take, seq: () => n, show: (v) => { rt.render(v); return rt.flush(); } };
}
const keys = (n) => (n.c || []).map((c) => c.k);

test('a row\'s own key: key=, else its repeat item\'s — whatever the keys hold, and beside a heading of the same item', () => {
  const { show, take, rt } = mk();
  const heard = [];
  const ids = ['a:b', '<x.1:y@h>', '7'];
  const view = (sel) => html`<list selecting selected=${sel} @select=${(e) => heard.push(e.keys)}>
    <row key="top.1:2" title="Pinned"/>
    ${repeat(ids, (x) => x, (x, i) => html`${i === 1 ? html`<separator text="New"/>` : null}<row title=${x}/>`)}
    <section title="S">${repeat([1, 2], (x) => x, (x) => html`<row key=${`s-${x}`} title=${x}/>`)}</section>
  </list>`;
  show(view(['a:b', 's-2', 'gone']));
  const list = take();
  const rows = L.rowsOf(list);
  assert.equal(rows.length, 6);
  assert.deepEqual(list.p.selected, [rows[1].k, rows[5].k, 'gone'], 'the tile\'s keys became wire keys; one without a row stayed');
  rt.xbn.event(list.k, 'select', { keys: [...rows.map((r) => r.k), 'gone'] });
  assert.deepEqual(heard, [['top.1:2', 'a:b', '<x.1:y@h>', '7', 's-1', 's-2', 'gone']]);
  assert.equal(show(view(['top.1:2', 'a:b', '<x.1:y@h>', '7', 's-1', 's-2', 'gone'])), null, 'the tile takes the choice: nothing goes back');
  assert.deepEqual(show(view([])).ops, [['set', list.k, { selected: [] }]], '…clears it: a set');
});

test('a row without a key of its own is named by its wire key', () => {
  const { show, take, rt } = mk();
  let heard;
  show(html`<list selected=${[]} @select=${(e) => { heard = e.keys; }}><row title="A"/>${[1, 2].map((x) => html`<row title=${x}/>`)}</list>`);
  const list = take();
  rt.xbn.event(list.k, 'select', { keys: keys(list) });
  assert.deepEqual(heard, keys(list));
});

test('a dropped row: the shadow follows; taking the order sends nothing, refusing it puts the row back', () => {
  const { show, take, rt, seq } = mk();
  let order = ['a', 'b', 'c', 'd'], heard;
  const view = () => html`<list reorder @move=${(e) => { heard = [e.key, e.before]; }}>${repeat(order, (x) => x, (x) => html`<row title=${x}/>`)}</list>`;
  show(view());
  const list = take();
  const [a, , c] = keys(list);
  L.moveRow(list, a, c); // what the app does at once
  assert.equal(rt.xbn.event(list.k, 'move', { key: a, before: c }, seq()), true);
  assert.deepEqual(heard, ['a', 'c']);
  order = ['b', 'a', 'c', 'd'];
  assert.equal(show(view()), null, 'the tile took it');
  L.moveRow(list, a, null);
  rt.xbn.event(list.k, 'move', { key: a, before: null }, seq());
  assert.deepEqual(heard, ['a', null]);
  const back = show(view()); // the tile keeps [b a c d]
  assert.deepEqual(back.ops.map((o) => o[0]), ['move']);
  take();
  assert.deepEqual(list.c.map((r) => r.p.title), ['b', 'a', 'c', 'd']);
});

test('a row of a section moves within it', () => {
  const { show, take, rt } = mk();
  const heard = [];
  show(html`<list reorder @move=${(e) => heard.push([e.key, e.before])}><section title="One">${repeat(['a', 'b'], (x) => x, (x) => html`<row title=${x}/>`)}</section>
    <section title="Two">${repeat(['c'], (x) => x, (x) => html`<row title=${x}/>`)}</section></list>`);
  const list = take();
  const [one, two] = list.c;
  assert.equal(L.moveRow(list, one.c[0].k, two.c[0].k), null, 'never into another section');
  assert.equal(L.moveRow(list, one.c[0].k, null), one);
  assert.deepEqual(one.c.map((r) => r.p.title), ['b', 'a']);
  rt.xbn.event(list.k, 'move', { key: one.c[1].k, before: null });
  assert.deepEqual(heard, [['a', null]]);
});

test('a patch that crossed a drop: the order is said again, and both sides agree', () => {
  const { show, take, msgs, rt, seq } = mk();
  let order = ['a', 'b', 'c', 'd'];
  const view = () => html`<list reorder @move=${(e) => { const o = order.filter((x) => x !== e.key); const i = e.before === null ? o.length : o.indexOf(e.before); order = [...o.slice(0, i), e.key, ...o.slice(i)]; }}>${
    repeat(order, (x) => x, (x) => html`<row title=${x}/>`)}</list>`;
  show(view());
  const list = take();
  const at = seq();
  const key = Object.fromEntries(list.c.map((r) => [r.p.title, r.k]));
  L.moveRow(list, key.d, key.a); // the person drops d on top, while
  order = ['a', 'x', 'b', 'c', 'd']; // …a row arrives and its patch is under way
  show(view());
  rt.xbn.event(list.k, 'move', { key: key.d, before: key.a }, at);
  assert.equal(msgs.length, 2, 'the row\'s patch, then the order');
  take();
  assert.deepEqual(list.c.map((r) => r.p.title), ['d', 'a', 'x', 'b', 'c']);
  assert.equal(show(view()), null, 'the tile\'s own order is the same');
  // the row itself went meanwhile: the tile hears nothing, the order is mended all the same
  const now = seq();
  L.moveRow(list, key.a, null);
  order = ['d', 'x', 'b', 'c'];
  show(view());
  assert.equal(rt.xbn.event(list.k, 'move', { key: key.a, before: null }, now), false);
  take();
  assert.deepEqual(list.c.map((r) => r.p.title), order);
});

test('dropBefore: the next row from where it was let go; undefined where nothing changes', () => {
  const g = { c: [{ k: 'a', t: 'row' }, { k: 's', t: 'separator' }, { k: 'b', t: 'row' }, { k: 'c', t: 'row' }] };
  assert.equal(L.dropBefore(g, 'c', 0), 'a');
  assert.equal(L.dropBefore(g, 'c', 1), 'b', 'over a separator: before the row after it');
  assert.equal(L.dropBefore(g, 'a', 4), null);
  assert.equal(L.dropBefore(g, 'a', 1), undefined);
  assert.equal(L.dropBefore(g, 'a', 2), undefined);
  assert.equal(L.dropBefore(g, 'c', 4), undefined);
  assert.equal(L.dropBefore(g, 'zz', 0), undefined);
});

test('day vectors: Today, Yesterday, the weekday within a week, else the date — in the reader\'s zone, new at midnight', () => {
  const v = JSON.parse(readFileSync(new URL('../native/spec/kit-vectors.json', import.meta.url), 'utf8')).day;
  assert.ok(v.length >= 14);
  for (const x of v) {
    assert.equal(K.dayText(x.at, x.now, 'en-US', x.tz), x.text, JSON.stringify(x));
    if (x.next !== undefined) assert.equal(K.nextDay(x.now, x.tz), x.next, `midnight after ${JSON.stringify(x)}`);
  }
  assert.equal(K.dayText('nothing', 0, 'en-US', 'UTC'), '');
});

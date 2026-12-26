// The control kit's second round (D350, the gaps real cards found): the
// shared vectors it adds (kit-vectors.json clock, slots, cards;
// action-vectors.json link — the Swift side answers the same), soft props
// (an app below their revision does without them: the runtime leaves them
// out of its tree and fills a time slot's words itself, never `unsupported`),
// agenda rows' actions, the link action's feature, and the card's text scale.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { installHooks } from './xbn/hooks.mjs';

installHooks();
const XB = new URL('../web/xb-native.js', import.meta.url).href;
const { html, createRuntime } = await import(XB);
const { fullCaps } = await import('/vendor/xb/vocab.js');
const K = await import('/vendor/xb/kit-format.js');
const A = await import('/vendor/xb/actions.js');

const spec = (f) => JSON.parse(readFileSync(new URL(`../native/spec/${f}`, import.meta.url), 'utf8'));
const BOX = { span: 2, rows: 3, cols: 4, width: 167, height: 104 };
const caps = (prims = {}, features = null, extra = {}) => {
  const c = fullCaps();
  return { ...c, prims: { ...c.prims, ...prims }, features: features ?? [...c.features, 'widget', 'cards'], card: BOX, ...extra };
};
function mk(c, opts = {}) {
  const msgs = [];
  const rt = createRuntime({ post: (m) => msgs.push(m), schedule: () => {}, log: false, caps: c, ...opts });
  return { rt, msgs };
}
const problems = (msgs) => msgs.filter((m) => m.op === 'error' || (m.op === 'diag' && m.level !== 'info'));

test('kit vectors: the clock, a label\'s time slot, a card\'s box at a text size', () => {
  const v = spec('kit-vectors.json');
  assert.ok(v.clock.length >= 10 && v.slots.length >= 4 && v.cards.length >= 4);
  for (const x of v.clock) assert.equal(K.clock(x.at, x.hour12, x.tz), x.text, JSON.stringify(x));
  for (const x of v.slots) assert.equal(K.fillTime(x.text, x.time), x.filled, JSON.stringify(x));
  for (const x of v.cards) assert.deepEqual(K.cardBox(x.spec, x.width, x.textScale), x.box, JSON.stringify(x));
});

test('action vectors: a link opens only an https page, its host named; every refusal refuses', () => {
  const v = spec('action-vectors.json');
  const links = v.actions.filter((x) => x.action && typeof x.action === 'object' && 'link' in x.action);
  assert.ok(links.filter((x) => x.refused).length >= 20, 'the refusals: schemes, userinfo, controls, length, relative');
  for (const x of links) {
    const r = A.checkAction(x.action, { self: v.self, valued: !!x.valued });
    if (x.refused) assert.ok(r.error, `${x.about}: refused`);
    else assert.deepEqual(r.ok, x.ok, x.about);
  }
  assert.equal(A.checkLink('h'.repeat(9)).error, 'https only (no other scheme, no relative URL)');
});

test('timeText: hour12 puts a time on the kit\'s own clock; absent, the locale\'s', () => {
  const at = Date.parse('2026-09-21T14:05:00Z');
  assert.equal(K.timeText({ at, format: 'time', hour12: false }, at, 'en-US', 'UTC'), '14:05');
  assert.equal(K.timeText({ at, format: 'time', hour12: true }, at, 'en-GB', 'UTC'), '2:05 PM');
  assert.equal(K.timeText({ at, format: 'datetime', hour12: false }, at, 'en-US', 'UTC'), 'Sep 21, 14:05');
  assert.equal(K.timeText({ at, format: 'time' }, at, 'en-GB', 'UTC'), '14:05', 'the locale\'s 24-hour clock');
  assert.equal(K.timeText({ at }, at + 4 * 60000, 'en-US', 'UTC'), '4 min ago');
  assert.equal(K.timeText({ at }, at, 'en-US', 'UTC', 'time').replace(/\s/g, ' '), '2:05 PM', 'a fallback format');
});

const ROW3 = html`<stack>
  <row title=${'Standup at {time}'} titleAt=${'2026-09-21T15:00:00Z'} titleFormat="time" hour12=${false}
       subtitle="a long subtitle" titleLines=${1} subtitleLines=${2} detailAt=${'2026-09-21T14:03:20Z'}/>
  <stat label="Needs you" value=${3} valueTone="warn"/>
  <time at=${'2026-09-21T14:03:20Z'} format="time" hour12=${false}/>
  <button labelAt=${'2026-09-21T14:30:00Z'} hour12=${false}>${'Hold {time}'}</button>
</stack>`;

test('soft props ride the wire to an app that has their revision', () => {
  const { rt, msgs } = mk(caps());
  rt.widget(ROW3);
  rt.flush();
  assert.deepEqual(problems(msgs), []);
  const [row, stat, time, button] = msgs.find((m) => m.op === 'mount' && m.target === 'widget').root.c;
  assert.deepEqual(row.p, { title: 'Standup at {time}', titleAt: '2026-09-21T15:00:00Z', titleFormat: 'time', hour12: false,
    subtitle: 'a long subtitle', titleLines: 1, subtitleLines: 2, detailAt: '2026-09-21T14:03:20Z' });
  assert.deepEqual(stat.p, { label: 'Needs you', value: '3', valueTone: 'warn' });
  assert.deepEqual(time.p, { at: '2026-09-21T14:03:20Z', format: 'time', hour12: false });
  assert.deepEqual(button.p, { label: 'Hold {time}', labelAt: '2026-09-21T14:30:00Z', hour12: false });
});

test('an app below a soft prop\'s revision gets the tree it always got: the prop left out, a time slot\'s words filled in, nothing unsupported', () => {
  const { rt, msgs } = mk(caps({ row: 2, stat: 1, time: 1, button: 3 }));
  const now = Date.parse('2026-09-21T14:13:20Z');
  const realNow = Date.now;
  Date.now = () => now;
  try { rt.widget(ROW3); rt.flush(); } finally { Date.now = realNow; }
  assert.deepEqual(problems(msgs), [], 'no unsupported: the card that app shows is its own');
  const [row, stat, time, button] = msgs.find((m) => m.op === 'mount' && m.target === 'widget').root.c;
  assert.deepEqual(row.p, { title: `Standup at ${K.clock('2026-09-21T15:00:00Z', false)}`, subtitle: 'a long subtitle', detail: '10 min ago' });
  assert.deepEqual(stat.p, { label: 'Needs you', value: '3' });
  assert.deepEqual(time.p, { at: '2026-09-21T14:03:20Z', format: 'time' });
  assert.deepEqual(button.p, { label: `Hold ${K.clock('2026-09-21T14:30:00Z', false)}` });
});

test('a row\'s own detail wins over the runtime\'s words for an older app', () => {
  const { rt, msgs } = mk(caps({ row: 2 }));
  rt.widget(html`<row title="Build" detail="running" detailAt=${1790000000000}/>`);
  rt.flush();
  assert.deepEqual(msgs.find((m) => m.op === 'mount' && m.target === 'widget').root.p, { title: 'Build', detail: 'running' });
});

test('a newer value of a soft prop: an app below it does without the prop, and has it from its revision on', () => {
  const menu = (rev) => {
    const { rt, msgs } = mk(caps({ actions: rev }));
    rt.render(html`<screen><transcript><message text="a"><actions menu="foot"><button label="Copy" copy="a"/></actions></message></transcript></screen>`);
    rt.flush();
    assert.deepEqual(problems(msgs), []);
    return msgs.find((m) => m.op === 'mount').root.c[0].c[0].c[0].p;
  };
  assert.equal(menu(3), undefined, 'its ⋯, as ever');
  assert.deepEqual(menu(4), { menu: 'foot' });
});

test('a non-soft prop of a newer revision is still unsupported (the card\'s "update the app")', () => {
  const { rt, msgs } = mk(caps({ button: 2 }));
  rt.widget(html`<button size="s" labelAt=${1790000000000}>${'Hold {time}'}</button>`);
  rt.flush();
  assert.deepEqual(msgs.filter((m) => m.op === 'error').map((m) => m.message), ['the app does not support <button> size (rev 3)']);
});

test('agenda: its lines\' actions are checked as a kv\'s; a broken one is dropped; an app without agenda shows its standard card', () => {
  const { rt, msgs } = mk(caps(), { self: 'apps/cal' });
  rt.widget(html`<agenda hour12=${false} rows=${[
    { at: '2026-09-21T15:00:00Z', title: 'Design review', action: { open: 'day=2026-09-21' } },
    { label: 'All day', title: 'Offsite', action: { call: { path: '/api/apps/other/x' } } },
  ]}/>`);
  rt.flush();
  assert.deepEqual(msgs.filter((m) => m.op === 'diag').map((m) => m.code), ['bad-action']);
  const root = msgs.find((m) => m.op === 'mount' && m.target === 'widget').root;
  assert.deepEqual(root.p.rows[1], { label: 'All day', title: 'Offsite' });
  assert.deepEqual(A.actionOf(root, { index: 0 }), { open: 'day=2026-09-21' });

  const noAgenda = caps();
  delete noAgenda.prims.agenda;
  const old = mk(noAgenda);
  old.rt.widget(html`<agenda rows=${[{ at: 1, title: 'x' }]}/>`);
  old.rt.flush();
  assert.deepEqual(old.msgs.filter((m) => m.op === 'error').map((m) => m.message), ['the app does not support <agenda>']);
});

test('a link action needs the app\'s action.link; with it the action rides the wire as written', () => {
  const link = { link: 'https://github.com/acme/api/pull/142' };
  const { rt, msgs } = mk(caps(), { self: 'apps/gh' });
  rt.widget(html`<button action=${link}>Open on GitHub</button>`);
  rt.flush();
  assert.deepEqual(problems(msgs), []);
  assert.deepEqual(msgs.find((m) => m.op === 'mount' && m.target === 'widget').root.p.action, link);
  assert.equal(rt.native.supports('action.link'), true);

  const old = mk(caps({}, ['chart.area', 'markdown.tables', 'chart.donut', 'chart.stackedBar', 'widget', 'cards']), { self: 'apps/gh' });
  assert.equal(old.rt.native.supports('action.link'), false);
  old.rt.widget(html`<button action=${link}>Open on GitHub</button>`);
  old.rt.flush();
  assert.deepEqual(old.msgs.filter((m) => m.op === 'error').map((m) => m.message), ['the app does not support <button> action link (action.link)']);

  const bad = mk(caps(), { self: 'apps/gh' });
  bad.rt.widget(html`<kv rows=${[{ label: 'x', value: 'y', action: { link: 'javascript:alert(1)' } }]}/>`);
  bad.rt.flush();
  assert.deepEqual(bad.msgs.filter((m) => m.op === 'diag').map((m) => m.code), ['bad-action']);
});

test('the card\'s box carries the text scale and the grown box; xbn.card keeps them current', () => {
  const box = K.cardBox('2x3', 390, 1);
  const { rt } = mk(caps({}, null, { card: box }));
  assert.equal(rt.native.card.textScale, 1);
  assert.equal(rt.native.card.grownHeight, 104);
  const heard = [];
  rt.native.on('card', (b) => heard.push([b.textScale, b.grownRows, b.grownHeight]));
  assert.equal(rt.xbn.card(K.cardBox('2x3', 390, 1.353)), true);
  assert.deepEqual(heard, [[1.353, 4, 156]]);
  assert.equal(rt.xbn.card({ ...K.cardBox('2x3', 390), textScale: -1, grownRows: 'x' }), true, 'no scale: the box without it');
  assert.equal(rt.native.card.textScale, undefined);
});

test('soft events (D419): an app below one never sends it, and is told nothing; one that is not soft is unsupported', () => {
  const LIST = html`<list reorder @move=${() => {}} @more=${() => {}}><row key="a" title="A"/></list>`;
  const now = mk(caps());
  now.rt.render(LIST);
  now.rt.flush();
  assert.deepEqual(problems(now.msgs), []);
  assert.deepEqual(now.msgs.find((m) => m.op === 'mount').root.e, ['move', 'more']);
  const old = mk(caps({ list: 2 }));
  old.rt.render(LIST);
  old.rt.flush();
  assert.deepEqual(problems(old.msgs), []);
  const root = old.msgs.find((m) => m.op === 'mount').root;
  assert.deepEqual([root.e, root.p], [['more'], undefined]);
  const menu = mk(caps({ menu: 2 }));
  menu.rt.render(html`<menu label="Send" @tap=${() => {}}><button>Later</button></menu>`);
  menu.rt.flush();
  assert.deepEqual(menu.msgs.filter((m) => m.op === 'error').map((m) => m.message), ['the app does not support <menu> @tap (rev 3)']);
});

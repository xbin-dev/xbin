// hack/agent-switch.test.mjs — the Agent tab's sign-in menu (D361,
// web/agent-switch-words.js), run by `make js-test`: what each option says,
// that the server's `ok` alone decides what can be chosen, the words said
// before a switch that can't keep the conversation — and the Swift port's
// vectors are fresh.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { SWITCH, switchMenu } from '../web/agent-switch-words.js';
import switchWords, { CASES } from '../native/tools/switch-words.mjs';

const NOW = switchWords.now;
const menu = (i) => switchMenu(CASES[i].switch, { provider: CASES[i].provider, now: NOW });

test('the one in use is ticked; a refused or expired one is shown and not choosable', () => {
  const m = menu(0);
  const by = Object.fromEntries(m.rows.map((r) => [r.use, r]));
  assert.equal(by.si_1.checked, true);
  assert.equal(by.si_1.note, SWITCH.inUse);
  assert.deepEqual([by.si_3.disabled, by.si_3.note], [true, SWITCH.states.refused]);
  assert.deepEqual([by.si_4.disabled, by.si_4.note], [true, SWITCH.states.expired]);
  assert.equal(by.si_2.disabled, false);
  assert.equal(m.note, '', 'a conversation that resumes needs no warning');
});

test('a sign-in that waits for trust carries the question; nothing else decides', () => {
  const t = menu(0).rows.find((r) => r.use === 'si_5');
  assert.equal(t.disabled, false);
  assert.equal(t.trust.tile, 'apps/crm');
  assert.equal(t.note, SWITCH.states.trust);
  const off = switchMenu({ options: [{ use: 'si_x', source: 'saved', name: 'X', ok: false, state: 'trust', trust: { tile: 'a', allowed: false } }] });
  assert.equal(off.rows[0].disabled, true, 'trusting switched off: not choosable');
  const flipped = switchMenu({ options: [{ use: 'si_x', source: 'saved', name: 'X', ok: true }, { use: 'si_y', source: 'saved', name: 'Y', ok: false }] });
  assert.deepEqual(flipped.rows.map((r) => r.disabled), [false, true], "the server's ok decides");
});

test('the plan and its binding meter come from the usage snapshot', () => {
  const rows = menu(0).rows;
  assert.equal(rows[0].plan, 'Claude subscription');
  assert.deepEqual(rows[0].meter, { label: '5-hour limit', amount: '87%', tone: 'warn' });
  const home = rows.find((r) => r.use === 'home');
  assert.equal(home.label, "Claude Code's own login");
  assert.equal(home.plan, 'Claude Max');
});

test('the workspace models row is left out where the workspace does not offer them', () => {
  assert.equal(menu(0).rows.some((r) => r.use === 'connector'), false);
  assert.equal(menu(1).rows.some((r) => r.use === 'connector'), true);
});

test('a switch that cannot keep the conversation says so first; a busy turn is said', () => {
  const m = menu(1);
  assert.equal(m.note, SWITCH.fresh);
  assert.equal(m.busy, true);
  assert.equal(menu(1).rows.find((r) => r.use === 'si_6').note, SWITCH.states['home-first']);
});

test('a sub-agent is not switched here: no rows, the reason', () => {
  const m = menu(3);
  assert.deepEqual(m.rows, []);
  assert.match(m.fixed, /sub-agent setting/);
});

test('an older xbind answers no switch: no menu', () => {
  assert.equal(menu(4), null);
});

test('no "·" separators in the words', () => {
  assert.equal(JSON.stringify(SWITCH).includes('·'), false);
  assert.equal(JSON.stringify(CASES.map((c, i) => menu(i))).includes('·'), false);
});

test('the Swift port vectors are fresh (node native/tools/switch-words.mjs)', () => {
  const file = JSON.parse(readFileSync(new URL('../native/ios/Packages/XbinCore/Tests/XbinCoreTests/Resources/switch-words.json', import.meta.url), 'utf8'));
  assert.deepEqual(file, JSON.parse(JSON.stringify(switchWords)));
});

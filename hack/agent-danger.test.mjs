// The rules of a plan's lines that disable or delete a tile on xbin's review
// (web/agent-danger-words.js, D353): never preticked, never chosen by
// anything but their own confirmation — the tile's path typed exactly, or
// a tick naming the tile —, a typo holding the red button back, the
// approve's confirm carrying the path of each confirmed line and nothing
// else; and the review's element keeping those rules (bx-agent-changes.js).
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

const D = await import('../web/agent-danger-words.js');
const P = await import('../web/agent-plan-words.js');

const del = (n, tile, o = {}) => ({ n, kind: 'tile.delete', args: { tile }, line: `Delete the tile ${tile}`, ...o });
const off = (n, tile, o = {}) => ({ n, kind: 'tile.disable', args: { tile }, line: `Disable the tile ${tile}`, ...o });
const bind = (n) => ({ n, kind: 'binding.set', args: {}, line: `Bind ${n}` });
const plan = (items, o = {}) => ({ id: 'p', plan: true, state: 'proposed', agent: 'xbin/wsagent', items, ...o });

test('never preticked: the plan\'s other lines are, the danger line is not — whatever it carries', () => {
  const cs = plan([del(1, 'apps/old'), bind(2), off(3, 'apps/x'), { n: 4, kind: 'grant.add', args: {}, line: 'Let a use b', admin: true }]);
  assert.deepEqual(P.planTicks(cs), [2]);
  assert.deepEqual(P.planTicks({ ...cs, from: 'bob' }), [2, 4], 'a request from another person ticks its admin lines — never a danger line (xbind makes none there)');
  for (const k of D.DANGER_KINDS) assert.ok(P.PLAN_KINDS.includes(k) && P.NEWER_KINDS.includes(k), `${k}: drawn, and named in an Apply's knows`);
});

test('chosen only by its own confirmation: the exact path, a tick naming the tile', () => {
  const cs = plan([del(1, 'apps/old'), bind(2), off(3, 'apps/x')]);
  const ticks = P.planTicks(cs);
  assert.deepEqual(D.dangerChosen(cs, ticks, {}), [2]);
  assert.deepEqual(D.dangerChosen(cs, [1, 2, 3], {}), [2], 'a tick never chooses a danger line');
  for (const typo of ['apps/ol', 'apps/old ', ' apps/old', 'APPS/OLD', '/apps/old', 'apps/old/', 'apps/oId']) {
    assert.equal(D.dangerConfirmed(cs.items[0], typo), false, typo);
  }
  assert.deepEqual(D.dangerChosen(cs, ticks, { 1: 'apps/old' }), [1, 2]);
  assert.deepEqual(D.dangerBody(cs, { 1: 'apps/old', 3: 'apps/x' }), { 1: 'apps/old', 3: 'apps/x' });
  assert.deepEqual(D.dangerBody(cs, { 1: 'apps/ol', 3: '' }), {});
  assert.equal(D.dangerArmed(cs, { 1: 'apps/ol', 3: 'apps/x' }), false, 'a typo holds the red button back, even beside a confirmed line');
  assert.equal(D.dangerArmed(cs, { 3: 'apps/x' }), true);
  assert.equal(D.dangerConfirmed({ ...cs.items[0], blocked: 'no' }, 'apps/old'), false, 'a blocked line is never confirmed');
  assert.deepEqual(D.dangerOf({ ...cs, from: 'bob' }), [], 'never on a request from another person');
  assert.deepEqual(D.dangerOf({ ...cs, state: 'applied' }), [], 'nor on a decided set');
  assert.deepEqual(D.dangerOf(plan([off(1, 'apps/a'), del(2, 'apps/b')])).map((it) => it.n), [2, 1], 'a delete first');
});

test('the words: a plain headline, the button saying what it does, Decline', () => {
  const cs = plan([del(1, 'apps/old'), bind(2)]);
  assert.equal(D.DANGER.heading(cs), 'The workspace agent wants to DELETE the tile apps/old');
  assert.equal(D.DANGER.type(cs.items[0]), 'Type apps/old to delete it');
  assert.equal(D.DANGER.button(cs, { 1: 'apps/old' }, 1), 'Delete apps/old, and apply 1 other change');
  assert.equal(D.DANGER.button(plan([off(1, 'apps/a'), off(2, 'apps/b')]), { 1: 'apps/a', 2: 'apps/b' }), 'Disable apps/a and apps/b');
  assert.equal(D.DANGER.decline, 'Decline');
  assert.ok(!/·/.test(Object.values(D.DANGER).filter((v) => typeof v === 'string').join(' ')), 'no middot');
  const done = del(1, 'apps/old', { result: 'applied', out: { id: 'd1', tile: 'apps/old', wipesAt: '2026-12-23T09:00:00Z' } });
  assert.equal(D.dangerText(done), 'Deleted. It is held until 2026-12-23 09:00 UTC; until then its managers restore it from Deleted tiles (/xbin/deleted), a workspace admin also from the admin console, or with bx tile restore d1.');
});

test('the review keeps the rules: Enter declines, never presses the red button; the red button is disabled until confirmed and sits in the line, not in the foot', () => {
  const src = fs.readFileSync(new URL('../web/bx-agent-changes.js', import.meta.url), 'utf8');
  const ui = fs.readFileSync(new URL('../web/agent-danger.js', import.meta.url), 'utf8');
  assert.match(src, /matches\('button\[data-apply\], button\[data-danger-go\]'\)\) \{ e\.preventDefault\(\); return; \}/);
  assert.match(src, /e\.preventDefault\(\); this\._reject\(e\); return; \/\/ a review that disables or deletes a tile: Enter declines/);
  assert.match(ui, /data-danger-go \?disabled=\$\{!o\.button\.ready \|\| o\.busy\}/, 'disabled — out of the Tab order — until confirmed');
  assert.match(src, /class="primary decline" data-reject data-decline/, 'Decline at the foot\'s end, the primary');
  assert.doesNotMatch(ui, /animation:(?!\s*none)|@keyframes|transition:(?!\s*none)/, 'the frame never moves');
});

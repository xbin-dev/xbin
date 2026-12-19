// hack/chat-permgroup.test.mjs — several permission requests of a session
// as one approval (web/chat/permgroup.js): which requests group, what
// starts ticked, what Allow, Deny and an "always" answer and when they
// are armed, and a late arrival. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ARM_MS, permGroup, groupable, groupState, allowAnswer, denyAnswer, alwaysOf, lineWords, allowLabel, settledWords, ruleWords } from '../web/chat/permgroup.js';

const OPTS = [{ optionId: 'once', name: 'Allow once', kind: 'allow_once' }, { optionId: 'always', name: 'Always allow', kind: 'allow_always' }, { optionId: 'no', name: 'Reject', kind: 'reject_once' }];
let n = 0;
const perm = (title, kind = 'execute', extra = {}) => ({ kind: 'perm', k: String(++n), pid: 'p' + n, tool: { title, kind }, options: OPTS, rule: { kind, title }, by: null, ...extra });

// the permset agent's ten (sdk/acp/acptest permset)
const ten = () => {
  n = 0;
  return [perm('npm test'), perm('Edit src/app.js', 'edit'), perm('npm test'), perm('Edit src/style.css', 'edit'), perm('go vet ./...'), perm('npm test'),
    perm('Edit README.md', 'edit'), perm('rm -rf build', 'execute', { defaultToNo: true, description: 'Deletes the build folder and everything in it.' }),
    perm('Fetch https://example.com/api', 'fetch'), perm('npm run lint')];
};

test('which requests group: two or more plain ones; a plan, an only-always and an only-raising one stay out', () => {
  const ps = ten();
  const plan = { ...perm('Ready to code?', 'switch_mode'), plan: { text: 'x' } };
  const onlyAlways = perm('ls', 'execute', { options: [{ optionId: 'a', kind: 'allow_always' }, { optionId: 'no', kind: 'reject_once' }] });
  const raises = perm('ls', 'execute', { options: [{ optionId: 'bypass', kind: 'allow_once', explicit: true }, { optionId: 'no', kind: 'reject_once' }] });
  const bare = perm('ls', 'execute', { options: [] }); // the host's decisions: allow_once
  const answered = { ...perm('done'), by: 'user:a', optionId: 'once' };
  const g = permGroup([...ps, plan, onlyAlways, raises, bare, answered]);
  assert.equal(g.lines.length, 11);
  assert.deepEqual(g.out, [plan, onlyAlways, raises]);
  assert.ok(g.lines.includes(bare));
  assert.equal(groupable(plan), false);
  assert.equal(groupable({ ...perm('x', 'switch_mode') }), false, 'a mode switch, even without plan text');
  // one plain request is its own card, as today
  assert.deepEqual(permGroup([ps[0], plan]), { lines: [], out: [ps[0], plan] });
  assert.deepEqual(allowAnswer(bare), { decision: 'allow_once' });
  assert.deepEqual(denyAnswer(bare), { decision: 'reject_once' });
  assert.deepEqual(allowAnswer(ps[0]), { optionId: 'once' });
  assert.deepEqual(denyAnswer(ps[0]), { optionId: 'no' });
  assert.equal(allowAnswer(raises), null);
  assert.equal(alwaysOf({ ...ps[0], rule: null }), null, 'no rule to scope it: no always');
});

test('everything starts ticked but a line the agent marks to refuse; Allow arms ARM_MS after the group shows', () => {
  const ps = ten(), st = {};
  let s = groupState(ps, st, 1000);
  assert.equal(s.rows.length, 10);
  assert.deepEqual(s.rows.filter((r) => !r.ticked).map((r) => r.what), ['rm -rf build']);
  assert.equal(s.rows[7].caution, 'Deletes the build folder and everything in it.');
  assert.equal(s.allow.count, 9);
  assert.equal(allowLabel(s.allow), 'Allow 9');
  assert.equal(s.unticked, 1);
  assert.equal(s.allow.armed, false);
  assert.deepEqual(s.allow.pids, [], 'nothing is allowed before it is armed');
  assert.equal(s.armsAt, 1000 + ARM_MS);
  s = groupState(ps, st, 1000 + ARM_MS - 1);
  assert.equal(s.allow.armed, false);
  s = groupState(ps, st, 1000 + ARM_MS);
  assert.equal(s.allow.armed, true);
  assert.deepEqual(s.allow.pids, ['p1', 'p2', 'p3', 'p4', 'p5', 'p6', 'p7', 'p9', 'p10']);
  assert.equal(s.armsAt, null);
  assert.equal(s.rows.some((r) => r.late), false);
});

test('untick two: Allow answers eight, waits again for ARM_MS after the change; the two keep waiting', () => {
  const ps = ten(), st = {};
  groupState(ps, st, 0);
  st.ticks.p8 = true; // the person ticks the warned one…
  st.ticks.p2 = false; st.ticks.p4 = false; // …and unticks two
  let s = groupState(ps, st, 5000);
  assert.equal(s.allow.count, 8);
  assert.equal(s.allow.armed, false, 'what Allow stands for changed: it waits again');
  s = groupState(ps, st, 5000 + ARM_MS);
  assert.deepEqual(s.allow.pids, ['p1', 'p3', 'p5', 'p6', 'p7', 'p8', 'p9', 'p10']);
  assert.equal(s.unticked, 2);
  // with nothing ticked Allow answers nothing
  for (const p of ps) st.ticks[p.pid] = false;
  s = groupState(ps, st, 9000);
  s = groupState(ps, st, 9000 + ARM_MS);
  assert.equal(s.allow.armed, false);
  assert.equal(allowLabel(s.allow), 'Tick one to allow');
});

test('a late eleventh joins ticked, marked new and unarmed; Allow waits again and never takes it before it is armed', () => {
  const ps = ten(), st = {};
  groupState(ps, st, 0);
  let s = groupState(ps, st, 2000);
  assert.equal(s.allow.armed, true);
  const late = perm('git status');
  ps.push(late);
  s = groupState(ps, st, 2100); // a click on its way lands now
  const row = s.rows.at(-1);
  assert.equal(row.late, true);
  assert.equal(row.ticked, true);
  assert.equal(row.armed, false);
  assert.equal(s.allow.count, 10);
  assert.equal(s.allow.armed, false);
  assert.deepEqual(s.allow.pids, [], 'the click allows nothing: neither the ten it was aimed at nor the newcomer');
  assert.equal(s.deny.count, 10, 'Deny takes only what was on screen');
  assert.ok(!s.deny.pids.includes(late.pid));
  assert.equal(s.armsAt, 2100 + ARM_MS);
  s = groupState(ps, st, 2100 + ARM_MS);
  assert.equal(s.allow.armed, true);
  assert.ok(s.allow.pids.includes(late.pid));
  assert.equal(s.rows.at(-1).late, true, 'it stays marked new');
});

test('the tail of the burst the group came with is not late: the lines that join before anything could be answered', () => {
  // ten asked at once, drawn over a few frames on a loaded machine: nine at 1000, the tenth at 1016 and at 1599 —
  // a frame later, a breath before ARM_MS — is not "new" (it was marked for good: agentGroup, "npm run lint")
  for (const at of [1016, 1000 + ARM_MS - 1]) {
    const ps = ten(), st = {};
    groupState(ps.slice(0, 9), st, 1000);
    const s = groupState(ps, st, at);
    assert.equal(s.rows.filter((r) => r.late).length, 0, `the tenth at +${at - 1000} ms`);
    assert.equal(s.rows[9].armed, false, 'it arms on its own clock all the same');
  }
  // one that joins once the group's first lines could be answered is
  const ps = ten(), st = {};
  groupState(ps.slice(0, 9), st, 1000);
  assert.equal(groupState(ps, st, 1000 + ARM_MS).rows[9].late, true);
});

test('the person attention coming back re-arms everything', () => {
  const ps = ten(), st = {};
  groupState(ps, st, 0);
  st.settledAt = 4000; // the window was behind another; focused again now
  let s = groupState(ps, st, 4100);
  assert.equal(s.allow.armed, false);
  assert.equal(s.deny.count, 0);
  assert.equal(s.standing[0].armed, false);
  s = groupState(ps, st, 4000 + ARM_MS);
  assert.equal(s.allow.armed, true);
});

test('the standing choices: one "always" per rule two or more lines share, through its first line', () => {
  const ps = ten(), st = {};
  let s = groupState(ps, st, 0);
  assert.equal(s.standing.length, 1);
  const a = s.standing[0];
  assert.deepEqual(a.pids, ['p1', 'p3', 'p6']);
  assert.deepEqual(a.via, { pid: 'p1', optionId: 'always', name: 'Always allow' });
  assert.equal(a.words, '‘npm test’');
  assert.equal(a.armed, false);
  s = groupState(ps, st, ARM_MS);
  assert.equal(s.standing[0].armed, true);
  // a fourth "npm test" arrives: the choice covers it too, and waits again
  ps.push(perm('npm test'));
  s = groupState(ps, st, 1000);
  assert.equal(s.standing[0].count, 4);
  assert.equal(s.standing[0].armed, false);
  // a rule no line offers an always for is not offered
  const noAlways = ten().map((p) => ({ ...p, options: p.options.filter((o) => o.kind !== 'allow_always') }));
  assert.equal(groupState(noAlways, {}, 0).standing.length, 0);
});

test('the words: a line as a single approval says it; a rule answer names the rule', () => {
  const ps = ten();
  assert.deepEqual(lineWords(ps[0]), { verb: 'run a command', what: 'npm test' });
  assert.deepEqual(lineWords(ps[1]), { verb: 'edit a file', what: 'Edit src/app.js' });
  assert.equal(ruleWords({ kind: 'execute', title: '' }), 'every request to run a command');
  assert.equal(ruleWords({ kind: 'edit', title: '' }), 'every edit');
  assert.equal(settledWords({ by: 'auto', byRule: { kind: 'edit', title: '' } }), 'your ‘Always allow’ for every edit');
  assert.equal(settledWords({ by: 'auto', byRule: { kind: 'execute', title: 'npm test' } }), 'your ‘Always allow’ for ‘npm test’');
  assert.equal(settledWords({ by: 'auto' }), '', 'an older xbind names no rule');
  assert.equal(settledWords({ by: 'user:a', byRule: { kind: 'execute', title: 'x' } }), '');
});

// xbin Agent's edits declare their "always" kind-wide: the rule has no title
// (sdk/acp RuleFor), so every waiting edit shares it — one standing choice
// for them all, worded "every edit", never one file's title.
test('a rule of a whole kind: the edits waiting share one "always", worded as every edit', () => {
  n = 0;
  const wide = (title) => perm(title, 'edit', { rule: { kind: 'edit', title: '' } });
  const ps = [wide('Write a.txt'), perm('./flaky.sh'), wide('Edit b.txt'), perm('git commit'), wide('Write c.txt')];
  const s = groupState(ps, {}, ARM_MS);
  assert.equal(s.standing.length, 1, 'the commands share no rule: each is its own words');
  assert.deepEqual(s.standing[0].pids, ['p1', 'p3', 'p5']);
  assert.equal(s.standing[0].words, 'every edit');
});

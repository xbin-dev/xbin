// hack/trace-detect-mini.test.mjs — each detector (web/trace/detect/) on
// small hand-built trajectories (hack/trace-mini.mjs): a positive for every
// rule, the negatives next to it (what must NOT fire), and the same story
// told by a source with less truth — a detector that cannot know says
// nothing. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mini } from './trace-mini.mjs';
import { validate } from '../web/trace/model/validate.js';
import { DETECTORS, runDetectors } from '../web/trace/detect/index.js';

const MIN = 60000;
const def = (id) => DETECTORS.find((d) => d.id === id);
/** Run one detector; its findings (each checked against the contract's shape). */
async function find(id, spec) {
  const r = await runDetectors(mini(spec), [def(id)], () => {}, { yield: async () => {} });
  assert.deepEqual(r.errors, [], `${id} threw`);
  for (const f of r.findings) assert.deepEqual(validate('Finding', f), [], f.id);
  return Object.assign(r.findings, { skipped: r.skipped });
}
const calls = (n, f = () => ({})) => Array.from({ length: n }, (_, i) => ({ in: 10000 + i * 100, cached: 9000, ...f(i + 1) }));
const tool = (call, name, args, result, extra = {}) => ({ kind: 'tool', call, name, args, result, ...extra });

test('tool-loop: the same call with the same answer, an alternation, the same answer to other arguments', async () => {
  const parts = { fail: { kind: 'msg.tool', text: '--- FAIL: TestX\n'.repeat(20) }, ok: { kind: 'msg.tool', text: 'ok' }, a: { kind: 'msg.tool', text: 'A' }, b: { kind: 'msg.tool', text: 'B' },
    r1: { kind: 'msg.tool', text: 'one' }, r2: { kind: 'msg.tool', text: 'two' }, r3: { kind: 'msg.tool', text: 'three' } };
  const same = await find('tool-loop', { parts, calls: calls(6), steps: [1, 2, 3].map((n) => tool(n, 'shell', { cmd: 'go test' }, '@fail')) });
  assert.equal(same.length, 1);
  assert.deepEqual([same[0].data.rule, same[0].severity, same[0].calls], ['same', 'warn', [1, 3]]);
  assert.deepEqual(same[0].refs, ['tool:t1', 'tool:t2', 'tool:t3', `part:${mini({ parts }).hash('fail')}`]);
  const eight = await find('tool-loop', { parts, calls: calls(8), steps: [1, 2, 3, 4, 5, 6, 7, 8].map((n) => tool(n, 'shell', { cmd: 'go test' }, '@fail')) });
  assert.deepEqual([eight.length, eight[0].severity, eight[0].data.count], [1, 'bad', 8]);
  const alt = await find('tool-loop', { parts, calls: calls(4), steps: [tool(1, 'edit', { p: 1 }, '@a'), tool(2, 'shell', { c: 1 }, '@b'), tool(3, 'edit', { p: 1 }, '@a'), tool(4, 'shell', { c: 1 }, '@b')] });
  assert.deepEqual(alt.map((f) => f.data.rule), ['alternate']);
  const other = await find('tool-loop', { parts, calls: calls(3), steps: [1, 2, 3].map((n) => tool(n, 'shell', { cmd: `go test -run X${n}` }, '@fail')) });
  assert.deepEqual(other.map((f) => [f.data.rule, f.severity]), [['result', 'info']]);
  // not loops: answers that change, a short answer to other arguments, repeats spread out
  assert.equal((await find('tool-loop', { parts, calls: calls(3), steps: [tool(1, 'shell', { c: 1 }, '@r1'), tool(2, 'shell', { c: 1 }, '@r2'), tool(3, 'shell', { c: 1 }, '@r3')] })).length, 0);
  assert.equal((await find('tool-loop', { parts, calls: calls(3), steps: [1, 2, 3].map((n) => tool(n, 'cat', { f: n }, '@ok')) })).length, 0);
  assert.equal((await find('tool-loop', { parts, calls: calls(13), steps: [1, 7, 13].map((n) => tool(n, 'shell', { cmd: 'go test' }, '@fail')) })).length, 0);
  // an event log: the same loop, over tool calls, naming no call
  const acp = await find('tool-loop', { source: 'acp', parts, steps: [1, 2, 3].map((n) => tool(n, 'shell', { cmd: 'go test' }, '@fail')) });
  assert.deepEqual([acp.length, acp[0].calls], [1, null]);
});

test('result-cut: a cut result not read on; read on, it is not', async () => {
  const parts = { big: { kind: 'msg.tool', text: 'line\n'.repeat(50) + '…[1200 bytes elided — output truncated; narrow the query/read a range if you need the middle]…\ntail' }, ok: { kind: 'msg.tool', text: 'ok' } };
  const pos = await find('result-cut', { parts, calls: calls(4), steps: [tool(1, 'shell', { cmd: 'go test -v' }, '@big', { cut: true }), tool(2, 'read_file', { path: 'a.go' }, '@ok')] });
  assert.equal(pos.length, 1);
  assert.match(pos[0].data.marker, /bytes elided/);
  assert.deepEqual(pos[0].calls, [1, 1]);
  for (const next of [tool(2, 'read_file', { path: '/tmp/out', offset: 16384 }, '@ok'), tool(3, 'shell', { cmd: 'go test -v | tail -50' }, '@ok'), tool(2, 'message_get', { seq: 4 }, '@ok')]) {
    assert.equal((await find('result-cut', { parts, calls: calls(4), steps: [tool(1, 'shell', { cmd: 'go test -v' }, '@big', { cut: true }), next] })).length, 0, JSON.stringify(next.args));
  }
  // too late to count as reading on
  assert.equal((await find('result-cut', { parts, calls: calls(6), steps: [tool(1, 'shell', { c: 1 }, '@big', { cut: true }), tool(5, 'read_file', { offset: 1 }, '@ok')] })).length, 1);
  assert.equal((await find('result-cut', { parts, calls: calls(2), steps: [tool(1, 'shell', { c: 1 }, '@big')] })).length, 0, 'not cut');
  assert.equal((await find('result-cut', { source: 'acp', parts, steps: [tool(0, 'shell', { c: 1 }, '@big', { cut: true })] }))[0].calls, null);
});

test('compaction-lost: a prohibition folded away, a standing order, a pinned request cut; kept ones are not', async () => {
  const parts = {
    ask: { kind: 'msg.user', text: 'Fix the parser bug. Never run migrations on the production database. From now on write the test first.' },
    sum: { kind: 'sys.summary', text: '# Summary\nThe person asked to fix the parser bug; the agent found it in lexer.go.' },
    sumKeep: { kind: 'sys.summary', text: '# Summary\nFix the parser bug. The person said never to run migrations on the production database, and to write the test first from now on.' },
    task: { kind: 'sys.task', text: '# Task\nFix the parser bug.\n' },
    taskCut: { kind: 'sys.task', text: '# Task\n[#1 · user · 2026-01-05 09:00Z]\nFix the parser…\n… [cut — 1200 more characters: message_get {"seq": 1}]\n' },
  };
  const story = (summary, task = '@task', source) => ({
    source, parts,
    calls: [{ in: 30000, recipe: [['@task', 100]] }, { in: 31000, recipe: [['@task', 100]] }, { in: 9000, purpose: 'compact' }, { in: 8000, recipe: [[task, 100], [summary, 200]] }],
    steps: [{ kind: 'msg', role: 'user', msg: 'm1', part: '@ask' }, { kind: 'compaction', id: 'c1', folded: ['m1', 'm2'], summary, before: 2, after: 4, reason: source === 'connector' ? 'inferred' : 'budget' }],
  });
  const pos = await find('compaction-lost', story('@sum'));
  assert.equal(pos.length, 1);
  assert.equal(pos[0].severity, 'bad', 'a prohibition lost is bad');
  assert.deepEqual(pos[0].data.sentences.map((x) => x.sentence), ['Never run migrations on the production database.', 'From now on write the test first.']);
  assert.ok(['cmp:c1', 'msg:m1'].every((r) => pos[0].refs.includes(r)) && !pos[0].possible);
  assert.deepEqual(pos[0].calls, [2, 4]);
  // the summary says them: nothing lost
  assert.equal((await find('compaction-lost', story('@sumKeep'))).length, 0);
  // the pinned request cut by the task block's caps
  const cut = await find('compaction-lost', story('@sumKeep', '@taskCut'));
  assert.deepEqual(cut.map((f) => [f.severity, f.title]), [['warn', 'A pinned request was cut by the task block\'s caps']]);
  // through the connector the fold is inferred: possible
  assert.ok((await find('compaction-lost', story('@sum', '@task', 'connector')))[0].possible);
  // an event log has no folds and no calls: it says nothing
  const acp = await find('compaction-lost', { ...story('@sum'), source: 'acp' });
  assert.deepEqual([acp.length, acp.skipped[0]?.id], [0, 'compaction-lost']);
});

test('contradicted: a later sentence negating an instruction, a note changed again and again — possibly', async () => {
  const parts = {
    a: { kind: 'msg.user', text: 'Always run the tests with -race before you commit.' }, b: { kind: 'msg.user', text: 'Don\'t run the tests with -race, it is too slow.' },
    main: { kind: 'msg.user', text: 'Never push to the main branch; open a pull request instead.' }, push: { kind: 'msg.user', text: 'Push the branch so CI runs it.' },
    v1: { kind: 'sys.notes', text: 'port: 8080' }, v2: { kind: 'sys.notes', text: 'port: 9090' }, v3: { kind: 'sys.notes', text: 'port: 7070' },
  };
  const msg = (id, part) => ({ kind: 'msg', role: 'user', msg: id, part });
  const pos = await find('contradicted', { parts, calls: calls(4), steps: [msg('m1', '@a'), msg('m2', '@b')] });
  assert.equal(pos.length, 1);
  assert.ok(pos[0].possible && pos[0].severity === 'info' && pos[0].refs.includes('msg:m1') && pos[0].refs.includes('msg:m2'));
  assert.deepEqual(pos[0].data.words, ['run', 'test', '-race']);
  const notes = await find('contradicted', { parts, calls: calls(4), steps: ['@v1', '@v2', '@v3'].map((p) => ({ kind: 'memory', key: 'port', part: p })) });
  assert.deepEqual(notes.map((f) => [f.data.rule, f.data.values, f.possible]), [['note', 3, true]]);
  // not contradictions: another branch pushed; one value written three times
  assert.equal((await find('contradicted', { parts, calls: calls(4), steps: [msg('m1', '@main'), msg('m2', '@push')] })).length, 0);
  assert.equal((await find('contradicted', { parts, calls: calls(4), steps: [1, 2, 3].map(() => ({ kind: 'memory', key: 'port', part: '@v1' })) })).length, 0);
  // an event log holds the person's words too
  assert.equal((await find('contradicted', { source: 'acp', parts, steps: [msg('m1', '@a'), msg('m2', '@b')] }))[0].calls, null);
});

test('retry-storm: retries and holds close together, many attempts, long holds; spread out they are not', async () => {
  const hold = (at, call) => ({ kind: 'hold', call, ms: 20000, reason: 'rate limit', at });
  const t = Date.UTC(2026, 0, 5, 9, 0, 0);
  const storm = await find('retry-storm', { calls: calls(3), steps: [hold(t + 1000, 1), hold(t + 30000, 1), { kind: 'retry', call: 2, reason: 'replay refused', at: t + 90000 }] });
  assert.deepEqual(storm.map((f) => [f.data.holds, f.data.retries, f.severity]), [[2, 1, 'warn']]);
  const many = await find('retry-storm', { calls: calls(3, (n) => (n === 2 ? { attempts: 5 } : n === 3 ? { held: 11 * MIN } : {})), steps: [] });
  assert.deepEqual(many.map((f) => [f.calls[0], f.severity]), [[2, 'warn'], [3, 'bad']]);
  // healthy: three retries over twenty minutes; three attempts; thirty seconds held
  assert.equal((await find('retry-storm', { calls: calls(3, () => ({ attempts: 3, held: 30000 })), steps: [hold(t, 1), hold(t + 10 * MIN, 2), hold(t + 20 * MIN, 3)] })).length, 0);
  // an event log: no calls, no retries — nothing, and no error
  assert.equal((await find('retry-storm', { source: 'acp', steps: [] })).length, 0);
});

test('growth-no-progress: the prompt fills with repeats; new results or words are progress', async () => {
  const parts = { same: { kind: 'msg.tool', text: 'x'.repeat(4000) }, ...Object.fromEntries(Array.from({ length: 9 }, (_, i) => [`r${i}`, { kind: 'msg.tool', text: `result ${i}` }])) };
  const grow = (i) => ({ in: 10000 + i * 1000, cached: 9000 });
  const story = (result, extra = []) => ({ parts, calls: calls(9, grow), steps: [...Array.from({ length: 8 }, (_, i) => tool(i + 1, 'cat', { f: 'big.log' }, result(i))), ...extra] });
  const pos = await find('growth-no-progress', story(() => '@same'));
  assert.equal(pos.length, 1);
  assert.deepEqual([pos[0].data.from, pos[0].data.to], [2, 9], 'from the call the last new result entered');
  assert.equal((await find('growth-no-progress', story((i) => `@r${i}`))).length, 0, 'every result new');
  const said = { kind: 'msg', role: 'assistant', msg: 'a1', at: Date.UTC(2026, 0, 5, 9, 0, 0) + 5 * 10000 + 2500 };
  assert.equal((await find('growth-no-progress', story(() => '@same', [said]))).length, 0, 'a word to the person breaks it');
  assert.equal((await find('growth-no-progress', { ...story(() => '@same'), calls: calls(9, (i) => ({ in: 10000 + i * 100 })) })).length, 0, 'grew too little');
  assert.equal((await find('growth-no-progress', { ...story(() => '@same'), source: 'acp' })).skipped[0].id, 'growth-no-progress');
});

test('step-cap, waited: a cap or max_turn_requests; a wait past ten minutes, not one under it', async () => {
  const cap = await find('step-cap', { calls: calls(3), steps: [{ kind: 'cap', call: 3, reason: 'turn requests (6)' }, { kind: 'turnEnd', stopReason: 'max_turn_requests' }] });
  assert.deepEqual(cap.map((f) => [f.calls, f.refs.length]), [[[3, 3], 3]]);
  const acp = await find('step-cap', { source: 'acp', steps: [{ kind: 'turnEnd', stopReason: 'max_turn_requests' }] });
  assert.deepEqual(acp.map((f) => f.calls), [null]);
  assert.equal((await find('step-cap', { steps: [{ kind: 'turnEnd', stopReason: 'end_turn' }] })).length, 0);
  const steps = [tool(1, 'shell', { c: 'push' }, null, { id: 'tp', approval: 2 }), { kind: 'approval', tool: 'tp', ms: 12 * MIN, outcome: 'allow_once', by: 'ana' },
    { kind: 'ask', ms: 11 * MIN, text: 'Which database?' }, { kind: 'ask', ms: 9 * MIN, text: 'Quick one' }, { kind: 'ask', ms: 30 * MIN, text: 'sub', ref: 'session:s2' }];
  const w = await find('waited', { calls: calls(2), steps });
  assert.deepEqual(w.map((f) => [f.data.kind, f.severity]), [['approval', 'info'], ['ask', 'info']]);
  assert.deepEqual(w[0].calls, [1, 1]);
  assert.ok(w[0].refs.includes('tool:tp'));
});

test('tight-compaction, window-unknown: budgets that do not hold; windows that were guesses', async () => {
  const cmp = (id, before, f = {}) => ({ kind: 'compaction', id, before, after: before + 1, ...f });
  const tight = await find('tight-compaction', { calls: calls(30), steps: [cmp('c1', 5, { tight: true, overheadTokens: 30000 }), cmp('c2', 10), cmp('c3', 12), cmp('c4', 13, { reason: 'asked' }), cmp('c5', 25)] });
  assert.deepEqual(tight.map((f) => f.data.compaction || `${f.data.first}+${f.data.second}`), ['c1', 'c2+c3']);
  const inferred = await find('tight-compaction', { source: 'connector', calls: calls(30), steps: [cmp('c1', 5, { reason: 'inferred' }), cmp('c2', 6, { reason: 'inferred' })] });
  assert.ok(inferred[0].possible);
  const none = await find('window-unknown', { calls: calls(2), window: null, steps: [] });
  assert.deepEqual(none.map((f) => [f.severity, f.data.from]), [['info', 'unknown']]);
  const guessed = await find('window-unknown', { calls: calls(9), window: { tokens: 128000, from: 'assumed' }, steps: [cmp('c1', 5, { windowFrom: 'assumed' })] });
  assert.deepEqual(guessed.map((f) => [f.severity, f.refs]), [['warn', ['cmp:c1']]]);
  assert.equal((await find('window-unknown', { calls: calls(2), steps: [cmp('c1', 1)] })).length, 0, 'listed');
  assert.equal((await find('window-unknown', { source: 'connector', calls: calls(2), window: null, steps: [] })).length, 0, 'a coding agent\'s window is its own');
});

test('cache-miss: the prefix unchanged but read much less, with its likely cause; a break, a small shortfall, an unknown count are not misses', async () => {
  const parts = { sys: { kind: 'sys.base', text: 'base' }, notes: { kind: 'sys.notes', text: 'notes v1' }, notes2: { kind: 'sys.notes', text: 'notes v2' },
    ...Object.fromEntries(Array.from({ length: 6 }, (_, i) => [`m${i}`, { kind: 'msg.user', text: `message ${i}` }])) };
  const rec = (n, notes = '@notes') => [['@sys', 2000], [notes, 100], ...Array.from({ length: n }, (_, i) => [`@m${i}`, 3000])];
  // call 4 sends call 3's prompt unchanged and more, but the provider read only the base prompt
  const story = (f = () => ({})) => ({ parts, calls: [1, 2, 3, 4].map((n) => ({ in: 2100 + n * 3000, cached: n === 4 ? 1024 : 2048 + (n - 1) * 3000, recipe: rec(n), ...f(n) })), steps: [] });
  const pos = await find('cache-miss', story());
  assert.equal(pos.length, 1);
  assert.deepEqual([pos[0].calls, pos[0].refs, pos[0].severity, pos[0].data.cause, pos[0].data.cached], [[3, 4], ['call:4', 'call:3'], 'warn', 'unknown', 1024]);
  assert.ok(pos[0].data.could >= 11000 && pos[0].data.missed === pos[0].data.could - 1024, `could ${pos[0].data.could}, missed ${pos[0].data.missed}`);
  assert.match(pos[0].text, /not known/);
  const late = await find('cache-miss', story((n) => (n === 4 ? { at: 3 * 10000 + 8 * MIN } : {})));
  assert.deepEqual([late[0].data.cause, late[0].severity], ['gap', 'info']);
  assert.match(late[0].text, /likely the gap: it came \d+ minutes after/);
  assert.equal((await find('cache-miss', story((n) => (n === 4 ? { recipe: rec(4, '@notes2') } : {})))).length, 0, 'the notes changed: a break, not a miss');
  assert.equal((await find('cache-miss', story((n) => (n === 4 ? { cached: 9000 } : {})))).length, 0, 'about what could be read: within the slack');
  assert.equal((await find('cache-miss', story((n) => (n === 4 ? { cached: null } : {})))).length, 0, 'cached not known');
  assert.equal((await find('cache-miss', story((n) => (n === 4 ? { purpose: 'title' } : {})))).length, 0, 'a titler\'s call is not the conversation');
  assert.equal((await find('cache-miss', { ...story(), source: 'acp' })).skipped[0].id, 'cache-miss');
});

test('cache-collapse: names the earliest part that changed; a compaction, a pause, an unstable prefix are not collapses', async () => {
  const parts = { sys: { kind: 'sys.base', text: 'base' }, notes: { kind: 'sys.notes', text: 'notes v1' }, notes2: { kind: 'sys.notes', text: 'notes v2' },
    ...Object.fromEntries(Array.from({ length: 6 }, (_, i) => [`m${i}`, { kind: 'msg.user', text: `message ${i}` }])) };
  const rec = (n, notes = '@notes') => [['@sys', 2000], [notes, 100], ...Array.from({ length: n }, (_, i) => [`@m${i}`, 1000])];
  const story = (f = () => ({})) => ({ parts, calls: [1, 2, 3, 4].map((n) => ({ in: 3000 + n * 1000, cached: n === 4 ? 0 : 2000 + n * 900, recipe: rec(n, n === 4 ? '@notes2' : '@notes'), ...f(n) })), steps: [] });
  const pos = await find('cache-collapse', story());
  assert.equal(pos.length, 1);
  const m = mini(story());
  assert.deepEqual(pos[0].refs, ['call:4', `part:${m.hash('notes2')}`, `part:${m.hash('notes')}`, 'call:3']);
  assert.equal(pos[0].data.entry, 3, 'the notes, after the base and their literal');
  assert.equal((await find('cache-collapse', story((n) => (n === 4 ? { flags: 8 } : {})))).length, 0, 'right after a compaction');
  assert.equal((await find('cache-collapse', story((n) => (n === 4 ? { at: 3 * 10000 + 6 * MIN } : {})))).length, 0, 'after the cache expired');
  assert.equal((await find('cache-collapse', story((n) => (n === 2 ? { cached: 100 } : {})))).length, 0, 'no stable prefix before it');
  assert.equal((await find('cache-collapse', story((n) => (n === 4 ? { in: 2000 } : {})))).length, 0, 'the prompt shrank: another prompt');
  assert.equal((await find('cache-collapse', story((n) => (n === 3 ? { cached: null } : {})))).length, 0, 'cached not known');
  assert.equal((await find('cache-collapse', { ...story(), source: 'acp' })).skipped[0].id, 'cache-collapse');
});

test('big-part: one part most of a large prompt; small prompts and modest shares are not', async () => {
  const parts = { sys: { kind: 'sys.base', text: 'base' }, log: { kind: 'msg.tool', text: 'log' }, log2: { kind: 'msg.tool', text: 'log2' } };
  const pos = await find('big-part', { parts, calls: [{ in: 5000, recipe: [['@sys', 5000]] }, { in: 20000, recipe: [['@sys', 5000], ['@log', 9000], ['@log2', 6000]] }, { in: 21000, recipe: [['@sys', 5000], ['@log', 9000], ['@log2', 6000]] }], steps: [] });
  assert.deepEqual(pos.map((f) => [f.data.kind, f.data.share, f.severity, f.calls]), [['msg.tool', 0.45, 'info', [2, 2]]]);
  const warn = await find('big-part', { parts, calls: [{ in: 20000, recipe: [['@sys', 4000], ['@log2', 4000], ['@log', 12000]] }], steps: [] });
  assert.deepEqual(warn.map((f) => f.severity), ['warn']);
  assert.equal((await find('big-part', { parts, calls: [{ in: 6000, recipe: [['@sys', 1000], ['@log', 5000]] }], steps: [] })).length, 0, 'under 8,000 tokens');
  assert.equal((await find('big-part', { parts, calls: [{ in: 20000, recipe: [['@sys', 5000], ['@log', 5000], ['@log2', 5000]] }], steps: [] })).length, 0, '25%');
});

test('stub-reread, tool-error-repeat: a stub read back three times; the same error three times', async () => {
  const parts = { body: { kind: 'msg.tool', text: 'the result' }, e1: { kind: 'msg.tool', text: 'error: exit status 1 at 12:00:01 (pid 4411)' },
    e2: { kind: 'msg.tool', text: 'error: exit status 1 at 12:03:59 (pid 4502)' }, e3: { kind: 'msg.tool', text: 'error: exit status 1 at 12:07:13 (pid 4633)' }, other: { kind: 'msg.tool', text: 'permission denied' } };
  const reads = (n) => Array.from({ length: n }, (_, i) => tool(i + 2, 'message_get', { id: 'm5' }, '@body'));
  const pos = await find('stub-reread', { parts, calls: calls(6), steps: [{ kind: 'compaction', id: 'c1', masked: ['m5', 'm7'], before: 1, after: 2 }, ...reads(3)] });
  assert.deepEqual(pos.map((f) => [f.data.reads, f.data.msg, f.data.compaction]), [[3, 'm5', 'c1']]);
  assert.equal((await find('stub-reread', { parts, calls: calls(6), steps: reads(2) })).length, 0);
  const fail = (n, part) => tool(n, 'shell', { cmd: `make ${n}` }, part, { status: 'failed' });
  const err = await find('tool-error-repeat', { parts, calls: calls(6), steps: [fail(1, '@e1'), fail(2, '@e2'), fail(3, '@e3')] });
  assert.deepEqual(err.map((f) => [f.data.count, f.severity]), [[3, 'warn']], 'digits and ids folded');
  assert.equal((await find('tool-error-repeat', { parts, calls: calls(6), steps: [fail(1, '@e1'), fail(2, '@other'), fail(3, '@e3')] })).length, 0);
  const events = await find('tool-error-repeat', { calls: calls(6), steps: [1, 2, 3].map((n) => ({ kind: 'error', call: n, text: `upstream 502 after ${n}s` })) });
  assert.deepEqual(events.map((f) => f.data.count), [3]);
  assert.equal((await find('tool-error-repeat', { source: 'acp', parts, steps: [fail(0, '@e1'), fail(0, '@e2'), fail(0, '@e3')] }))[0].calls, null);
});

test('switch: events say it; without them a lasting move on the same prompt; a side call or a side task is no switch', async () => {
  const ev = await find('switch', { calls: calls(4), steps: [{ kind: 'switch', call: 2, reason: 'model', from: 'a', to: 'b' }, { kind: 'switch', call: 3, reason: 'replay', from: 'sent back', to: 'left out' }] });
  assert.deepEqual(ev.map((f) => [f.data.reason, f.severity]), [['model', 'info'], ['replay', 'warn']]);
  const model = (seq) => (n) => ({ model: seq[n - 1], in: seq[n - 1] === 'side' ? 900 : 10000 + n * 100 });
  const lasting = await find('switch', { source: 'connector', calls: calls(6, model(['a', 'a', 'b', 'b', 'b', 'b'])), steps: [] });
  assert.deepEqual(lasting.map((f) => [f.data.from, f.data.to, f.calls[0]]), [['a', 'b', 3]]);
  assert.equal((await find('switch', { source: 'connector', calls: calls(5, model(['a', 'a', 'b', 'a', 'a'])), steps: [] })).length, 0, 'one call on another model');
  assert.equal((await find('switch', { source: 'connector', calls: calls(6, model(['a', 'a', 'side', 'side', 'a', 'a'])).map((c) => (c.model === 'side' ? { ...c, model: 'b' } : c)), steps: [] })).length, 0, 'a side task on a small prompt');
});

test('sub-run: never delivered, failed before it delivered, stuck on its person; the healthy ones are not', async () => {
  const run = (id, f = {}) => ({ id, parent: 'r1', depth: 1, class: 'research', title: `Sub ${id}`, origin: '', status: 'done', outcome: 'found it', link: { mode: 'fg', state: 'done', label: '' }, spawnedBy: '', calls: 1, first: 2, last: 2, ...f });
  const root = { id: 'r1', parent: '', depth: 0, class: 'coding', title: 'Mini', origin: '', status: 'done', outcome: '', link: null, spawnedBy: '', calls: 4, first: 1, last: 4 };
  const sess = (id, status) => ({ id, provider: 'codex', parent: '', toolCallId: '', tile: 'apps/x', llm: 'connector', title: `Sess ${id}`, status, history: '' });
  const f = await find('sub-run', {
    calls: calls(4), runs: [root, run('r2'), run('r3'), run('r4', { status: 'error' }), run('r5', { status: 'running' })],
    sessions: [sess('s1', 'error'), sess('s2', 'done')],
    steps: [{ kind: 'deliver', ref: 'run:r3' }, { kind: 'ask', ms: 15 * MIN, text: 'which db?', ref: 'session:s2', outcome: 'working' }, { kind: 'ask', ms: 2 * MIN, text: 'quick', ref: 'session:s2', outcome: 'working' },
      { kind: 'ask', ms: 1 * MIN, text: 'never answered', ref: 'session:s3' }, { kind: 'approval', run: 'r2', tool: 'x', ms: 20 * MIN, outcome: 'allow_once' }],
  });
  assert.deepEqual(f.map((x) => x.id), ['f-sub-run-run-r2', 'f-sub-run-run-r4', 'f-sub-run-session-s1', 'f-sub-run-wait-2', 'f-sub-run-wait-4', 'f-sub-run-wait-5']);
  assert.equal(f.find((x) => x.id === 'f-sub-run-run-r4').severity, 'bad');
  // a live trajectory: an unanswered question may still be answered
  const live = await find('sub-run', { status: 'running', calls: calls(1), steps: [{ kind: 'ask', ms: 1 * MIN, text: 'q', ref: 'session:s3' }] });
  assert.equal(live.length, 0);
});

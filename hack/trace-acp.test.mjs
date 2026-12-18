// hack/trace-acp.test.mjs — a tile agent session's event log as a
// trajectory (web/trace/model/from-acp.js, acp-fold.js; D354), run by
// `make js-test`:
//   - every shared transcript (sdk/acp/testdata/transcripts) reads back in
//     the contract's shapes (strict), every read in its bounds;
//   - a live session's events appended one by one give the same answers as
//     the whole log at once (no rebuild), and watchers hear of each;
//   - each event kind lands where the contract says, at its truth
//     (approvals and their waits, questions, plans, the usage curve and the
//     compactions it shows, modes, model switches, cancels, caps, errors,
//     notices, sub-agents, ids used again);
//   - the detectors run on it and say only what an event log can know.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { fromAcpLog } from '../web/trace/model/from-acp.js';
import { validate } from '../web/trace/model/validate.js';
import { LIMITS } from '../web/trace/model/shapes.js';
import { runDetectors } from '../web/trace/detect/index.js';

const DIR = new URL('../sdk/acp/testdata/transcripts/', import.meta.url);
const FIXTURES = readdirSync(DIR).filter((f) => /^[a-z-]+\.json$/.test(f)).map((f) => JSON.parse(readFileSync(new URL(f, DIR), 'utf8')));
const T0 = Date.UTC(2026, 0, 1, 0, 0, 0);
const MIN = 60000;
const ok = (shape, v, what) => assert.deepEqual(validate(shape, v), [], `${what}: ${shape}`);
const size = (v) => Buffer.byteLength(JSON.stringify(v));
const errOf = (fn) => { try { fn(); } catch (e) { return e.body; } throw new Error('no refusal'); };

/** Every read of a source, checked: shapes (strict), bounds, refusals. */
function checkAll(src, what) {
  const h = src.sync.head();
  ok('Head', h, what);
  assert.equal(h.source, 'acp');
  assert.equal(h.truth, 'unknown');
  const st = src.sync.steps({ limit: LIMITS.steps });
  ok('StepsPage', st, what);
  assert.ok(size(st) <= LIMITS.answer);
  for (const s of st.items) assert.ok(['acp', 'inferred'].includes(s.truth), `${what}: step ${s.seq} is ${s.truth}`);
  const hashes = [...new Set(st.items.flatMap((s) => [s.part, s.result]).filter(Boolean))];
  for (let i = 0; i < hashes.length; i += LIMITS.hashes) {
    const p = src.sync.parts({ hashes: hashes.slice(i, i + LIMITS.hashes) });
    ok('PartsAnswer', p, what);
    assert.deepEqual(p.missing, [], `${what}: every part a step names is served`);
  }
  ok('CallsPage', src.sync.calls({}), what);
  ok('SearchAnswer', src.sync.search({ q: 'e' }), what);
  ok('AnalysesPage', src.sync.analyses({}), what);
  for (const [read, code] of [['call', 'unsupported'], ['body', 'unsupported'], ['findings', 'unsupported'], ['analyse', 'forbidden'], ['analysis', 'not_found']]) {
    const e = errOf(() => src.sync[read]({ n: 1, id: 'a1', kind: 'why', target: {} }));
    ok('TraceError', e, `${what} ${read}`);
    assert.equal(e.code, code);
  }
  return { h, st };
}

test('every shared transcript reads back in the contract\'s shapes', () => {
  assert.ok(FIXTURES.length >= 9);
  for (const fx of FIXTURES) {
    const src = fromAcpLog(fx.events, { id: `s-${fx.name}`, provider: 'claude', tile: 'apps/x' });
    const { h, st } = checkAll(src, fx.name);
    assert.equal(h.rev, fx.events.length);
    assert.equal(h.totals.steps, st.total);
    // what the fixture holds is in the timeline
    const types = new Set(fx.events.map((e) => e.type));
    const kinds = new Set(st.items.map((s) => s.kind));
    if (types.has('tool.call')) assert.ok(kinds.has('tool'), fx.name);
    if (types.has('permission.request')) assert.ok(kinds.has('approval'), fx.name);
    if (types.has('elicitation.request')) assert.ok(kinds.has('ask'), fx.name);
    if (types.has('plan')) assert.ok(kinds.has('plan'), fx.name);
    if (types.has('turn.end')) assert.equal(st.items.filter((s) => s.kind === 'turnEnd').length, fx.events.filter((e) => e.type === 'turn.end').length, fx.name);
    // tool ids are unique, an id used again is a call of its own
    const ids = st.items.filter((s) => s.kind === 'tool').map((s) => s.id);
    assert.equal(new Set(ids).size, ids.length, `${fx.name}: ${ids}`);
  }
  const reuse = FIXTURES.find((f) => f.name === 'id-reuse');
  const tools = fromAcpLog(reuse.events, { id: 's' }).sync.steps({}).items.filter((s) => s.kind === 'tool');
  assert.deepEqual(tools.map((t) => t.id), ['chatty', 'chatty~2']);
  assert.notEqual(tools[0].result, tools[1].result, 'each call its own output');
  // an id used again in a later turn, its first call never finished: still a call of its own (the chat kit's rule)
  const open = fromAcpLog([
    { seq: 1, ts: T0, type: 'tool.call', data: { id: 'x', kind: 'execute', title: 'a', status: 'in_progress' } },
    { seq: 2, ts: T0 + 1, type: 'turn.end', data: { turn: 1, stopReason: 'cancelled' } },
    { seq: 3, ts: T0 + 2, type: 'tool.call', data: { id: 'x', kind: 'execute', title: 'b', status: 'in_progress' } },
  ], { id: 's' }).sync.steps({}).items.filter((s) => s.kind === 'tool');
  assert.deepEqual(open.map((t) => [t.id, t.name, t.status]), [['x', 'a', 'in_progress'], ['x~2', 'b', 'in_progress']]);
});

test('appended one event at a time, a live session gives what the whole log gives', () => {
  for (const fx of FIXTURES) {
    const live = fromAcpLog([], { id: 'live', provider: 'codex' });
    let heard = 0;
    const off = live.watch(() => { heard++; });
    for (let i = 0; i < fx.events.length; i++) {
      live.push(fx.events[i]);
      if (i % 5 === 4 || i === fx.events.length - 1) {
        const whole = fromAcpLog(fx.events.slice(0, i + 1), { id: 'live', provider: 'codex' });
        assert.deepEqual(live.sync.steps({ limit: LIMITS.steps }), whole.sync.steps({ limit: LIMITS.steps }), `${fx.name} after ${i + 1} events`);
        assert.deepEqual(live.sync.head(), whole.sync.head(), `${fx.name} head after ${i + 1}`);
        checkAll(live, `${fx.name} live ${i + 1}`);
      }
    }
    off();
    live.push({ seq: 999, ts: T0, type: 'notice', data: { text: 'after' } });
    assert.equal(heard, fx.events.length, 'one head per push while watched');
  }
});

/** A log written by hand: [ms after T0, type, data]. */
const log = (rows) => rows.map(([ms, type, data], i) => ({ seq: i + 1, ts: T0 + ms, type, data }));

test('each event lands where the contract says', async () => {
  const events = log([
    [0, 'status', { status: 'idle', agent: { name: 'claude-code-acp', version: '2' }, currentMode: 'default', options: [{ id: 'model', category: 'model', currentValue: 'sonnet' }] }],
    [100, 'message.delta', { role: 'user', text: 'Fix the build.' }],
    [200, 'message.delta', { role: 'agent', text: 'Looking ', messageId: 'a1' }],
    [210, 'message.delta', { role: 'agent', text: 'at it.', messageId: 'a1' }],
    [300, 'tool.call', { id: 'b1', kind: 'execute', title: 'make', rawInput: { command: 'make' }, status: 'pending' }],
    [310, 'permission.request', { pid: 'p1', toolCall: { id: 'b1', title: 'make' }, options: [{ optionId: 'ok', name: 'Allow', kind: 'allow_once' }] }],
    [310 + 12 * MIN, 'permission.resolved', { pid: 'p1', optionId: 'ok', by: 'user:ana' }],
    [13 * MIN, 'tool.update', { id: 'b1', status: 'completed', output: 'error: x\n…[3000 bytes elided — output truncated; narrow the query/read a range if you need the middle]…\n' }],
    [13 * MIN + 100, 'status', { status: 'running', usage: { used: 50000, size: 200000, cost: { amount: 0.12, currency: 'USD' } } }],
    [13 * MIN + 200, 'message.delta', { role: 'user', text: 'Also keep the old flag.', steered: true }],
    [13 * MIN + 300, 'plan', { entries: [{ content: 'Fix the build', status: 'in_progress' }, { content: 'Run the tests', status: 'pending' }] }],
    [13 * MIN + 400, 'status', { status: 'running', currentMode: 'acceptEdits' }],
    [13 * MIN + 500, 'status', { status: 'running', options: [{ id: 'model', category: 'model', currentValue: 'opus' }] }],
    [13 * MIN + 600, 'status', { status: 'running', usage: { used: 20000, size: 200000 } }],
    [13 * MIN + 700, 'tool.call', { id: 'xa-compact-9', kind: 'other', title: 'Compacted the conversation', status: 'completed', content: [{ type: 'content', content: { type: 'text', text: 'Compacted on request. 4 earlier messages summarized.' } }] }],
    [13 * MIN + 800, 'status', { status: 'running', usage: { used: 8000, size: 200000 } }],
    [13 * MIN + 900, 'tool.call', { id: 'xa-note-3', kind: 'other', title: 'retrying', status: 'completed', content: [{ type: 'content', content: { type: 'text', text: 'retrying the turn after a 502' } }] }],
    [14 * MIN, 'elicitation.request', { eid: 'e1', message: 'Which database?' }],
    [14 * MIN + 30000, 'elicitation.resolved', { eid: 'e1', action: 'accept', by: 'user:ana' }],
    [15 * MIN, 'tool.call', { id: 'sp1', kind: 'other', name: 'agent_spawn', title: 'agent_spawn', rawInput: { task: 'Run the integration tests' }, status: 'in_progress' }],
    [15 * MIN + 100, 'subagent', { id: 'sess-k1', toolCallId: 'sp1', label: 'Integration tests', harness: 'codex', harnessName: 'Codex', state: 'starting', turn: 0, runsOn: 'connector', filesKnown: false }],
    [16 * MIN, 'subagent', { id: 'sess-k1', state: 'needs', needs: 'approval', turn: 1, harness: 'codex', label: 'Integration tests', runsOn: 'connector', filesKnown: false }],
    [31 * MIN, 'subagent', { id: 'sess-k1', state: 'working', turn: 1, harness: 'codex', label: 'Integration tests', runsOn: 'connector', filesKnown: false }],
    [32 * MIN, 'message.delta', { role: 'user', text: 'The sub-agent answered: 41 passed.', from: 'subagent', child: 'sess-k1' }],
    [32 * MIN + 100, 'notice', { text: 'The workspace\'s LLM connector serves this session.', info: true }],
    [33 * MIN, 'turn.end', { turn: 1, stopReason: 'max_turn_requests' }],
    [34 * MIN, 'message.delta', { role: 'user', text: 'Go on.' }],
    [35 * MIN, 'turn.end', { turn: 2, stopReason: 'cancelled' }],
    [36 * MIN, 'turn.end', { turn: 3, stopReason: 'error', error: 'upstream 502' }],
    [36 * MIN + 1, 'status', { status: 'error', detail: 'upstream 502' }],
    [37 * MIN, 'status', { status: 'idle', title: 'Fix the build' }],
  ]);
  const src = fromAcpLog(events, { id: 'sess-1', provider: 'claude', tile: 'apps/web' });
  const { h, st } = checkAll(src, 'hand-written');
  const steps = st.items;
  const kinds = steps.map((s) => s.kind);
  assert.deepEqual(kinds, ['msg', 'msg', 'tool', 'approval', 'usage', 'steer', 'plan', 'mode', 'switch', 'compaction', 'usage', 'compaction', 'usage', 'note', 'ask',
    'tool', 'spawn', 'ask', 'msg', 'deliver', 'notice', 'cap', 'turnEnd', 'msg', 'cancel', 'turnEnd', 'error', 'turnEnd']);
  const get = (k, i = 0) => steps.filter((s) => s.kind === k)[i];
  // messages: coalesced, their text a part
  const said = get('msg', 1);
  assert.equal(said.role, 'assistant');
  assert.equal(src.sync.parts({ hashes: [said.part] }).parts[0].text, 'Looking at it.');
  assert.equal(get('steer').msg.length > 0, true);
  // the tool, its approval and its wait, its cut output
  const make = get('tool');
  assert.deepEqual([make.id, make.name, make.status, make.cut, make.approval, make.call], ['b1', 'make', 'completed', true, get('approval').seq, 0]);
  assert.deepEqual([get('approval').ms, get('approval').outcome, get('approval').by, get('approval').tool], [12 * MIN, 'allow_once', 'user:ana', 'b1']);
  assert.match(make.argsPreview, /"command":"make"/);
  // the context curve, the compactions it shows
  assert.deepEqual(steps.filter((s) => s.kind === 'usage').map((s) => [s.used, s.size]), [[50000, 200000], [20000, 200000], [8000, 200000]]);
  assert.equal(get('usage').cost, 0.12);
  assert.deepEqual([get('compaction').reason, get('compaction').truth, get('compaction').id], ['inferred', 'inferred', 'acp-cmp-1'], 'the context fell 60%: inferred');
  assert.deepEqual([get('compaction', 1).reason, get('compaction', 1).truth, get('compaction', 1).id], ['asked', 'acp', 'xa-compact-9'], 'xbin Agent\'s card, and no inferred one beside it');
  assert.equal(get('note').text, 'retrying the turn after a 502');
  assert.deepEqual([get('mode').from, get('mode').to], ['default', 'acceptEdits']);
  assert.deepEqual([get('switch').reason, get('switch').from, get('switch').to, get('switch').call], ['model', 'sonnet', 'opus', 0]);
  assert.match(get('plan').text, /\[in_progress\] Fix the build\n\[pending\] Run the tests/);
  assert.deepEqual([get('ask').ms, get('ask').outcome, get('ask').text], [30000, 'accept', 'Which database?']);
  // the sub-agent: spawned by its call, waited on its person, delivered
  assert.deepEqual([get('spawn').ref, get('spawn').tool], ['session:sess-k1', 'sp1']);
  assert.equal(get('tool', 1).spawned, 'session:sess-k1');
  assert.deepEqual([get('ask', 1).ref, get('ask', 1).ms, get('ask', 1).outcome, get('ask', 1).tool], ['session:sess-k1', 15 * MIN, 'working', 'sp1']);
  assert.equal(get('deliver').ref, 'session:sess-k1');
  assert.deepEqual(h.sessions, [{ id: 'sess-k1', provider: 'codex', parent: 'sess-1', toolCallId: 'sp1', tile: 'apps/web', llm: 'connector', title: 'Integration tests', status: 'running', history: '' }]);
  // the turns' ends
  assert.deepEqual(steps.filter((s) => s.kind === 'turnEnd').map((s) => s.stopReason), ['max_turn_requests', 'cancelled', 'error']);
  assert.equal(steps.filter((s) => s.kind === 'error').length, 1, 'a turn\'s error and the status after it: one error');
  // the head
  assert.deepEqual([h.title, h.agent.name, h.agent.model, h.models, h.status, h.totals.cost, h.totals.compactions, h.kind], ['Fix the build', 'Claude Code', 'opus', ['sonnet', 'opus'], 'idle', 0.12, 2, 'session']);
  assert.equal(h.notes[0].code, 'harness.hidden');
  // the detectors on it
  const r = await runDetectors(src, undefined, () => {}, { yield: async () => {} });
  assert.deepEqual(r.errors, []);
  assert.deepEqual(r.skipped.map((x) => x.id).sort(), ['big-part', 'cache-break-repeat', 'cache-collapse', 'cache-miss', 'compaction-lost', 'growth-no-progress']);
  assert.deepEqual(r.findings.map((f) => f.detector).sort(), ['result-cut', 'step-cap', 'sub-run', 'switch', 'waited']);
  for (const f of r.findings) { ok('Finding', f, f.id); assert.equal(f.calls, null); }
});

test('a wait still open lasts until now; the message being written is served as it stands', () => {
  const events = log([
    [0, 'message.delta', { role: 'user', text: 'Deploy it.' }],
    [1000, 'tool.call', { id: 't', kind: 'execute', title: 'deploy', status: 'pending' }],
    [2000, 'permission.request', { pid: 'p', toolCall: { id: 't', title: 'deploy' }, options: [] }],
  ]);
  const src = fromAcpLog(events, { id: 's', now: T0 + 2000 + 20 * MIN });
  const ap = src.sync.steps({}).items.find((s) => s.kind === 'approval');
  assert.deepEqual([ap.ms, ap.outcome], [20 * MIN, '']);
  const live = fromAcpLog([], { id: 's' });
  live.push({ seq: 1, ts: T0, type: 'message.delta', data: { role: 'agent', text: 'Half a sen', messageId: 'x' } });
  const m1 = live.sync.steps({}).items[0];
  assert.equal(live.sync.parts({ hashes: [m1.part] }).parts[0].text, 'Half a sen');
  live.push({ seq: 2, ts: T0 + 10, type: 'message.delta', data: { role: 'agent', text: 'tence.', messageId: 'x' } });
  const m2 = live.sync.steps({}).items[0];
  assert.equal(live.sync.parts({ hashes: [m2.part] }).parts[0].text, 'Half a sentence.');
  assert.equal(live.sync.head().totals.parts, 0, 'an open message\'s part is served, not kept');
  ok('StepsPage', live.sync.steps({}), 'open');
});

test('a history entry: its times, its kind, an ended sub-agent that failed', async () => {
  const fx = FIXTURES.find((f) => f.name === 'tools');
  const events = [...fx.events, { seq: 900, ts: fx.events.at(-1).ts + 1000, type: 'subagent', data: { id: 'sess-z', label: 'Lint', harness: 'claude', state: 'starting', turn: 0, runsOn: 'signin' } },
    { seq: 901, ts: fx.events.at(-1).ts + 2000, type: 'subagent', data: { id: 'sess-z', label: 'Lint', harness: 'claude', state: 'ended', error: 'it crashed', turn: 1, runsOn: 'signin' } }];
  const src = fromAcpLog(events, { id: 'h-1', provider: 'gemini', name: 'Cards', created: '2026-01-01T00:00:00Z', ended: '2026-01-01T01:00:00Z' });
  const h = src.sync.head();
  assert.deepEqual([h.kind, h.status, h.t1, h.title, h.agent.name, h.caps.watch], ['history', 'done', Date.parse('2026-01-01T01:00:00Z'), 'Cards', 'Gemini CLI', false]);
  assert.deepEqual(h.sessions.map((s) => [s.id, s.llm, s.status]), [['sess-z', 'own', 'error']]);
  const r = await runDetectors(src, undefined, () => {}, { yield: async () => {} });
  assert.ok(r.findings.some((f) => f.detector === 'sub-run' && f.refs.includes('session:sess-z')));
});

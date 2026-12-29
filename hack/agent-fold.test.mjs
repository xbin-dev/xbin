// hack/agent-fold.test.mjs — the Agent tab's incremental fold (web/agent-fold.js,
// D124), run by `make js-test`: it must build exactly the blocks the old
// whole-log fold built (kept below as the reference), keep block identity and
// keys stable as events arrive, and bump a block's version only when it (or a
// block nested in it) changed.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { Fold, blockOf, cached, foldStatus, newStatus, llmHint, llmLabel } from '../web/agent-fold.js';
import { newTool, foldTool } from '../web/agent-tools.js';
import { changeSet } from '../web/chat/tools.js';

// bx-agent's _blocks() before D124, verbatim but for `this._events` — and what
// the fold keeps since for the chat kit (D224): a call's change set on its
// record too, a question's mode and url; and for sub-agents (D345): who sent a
// message (from) and the sub-agent it is about (child), such a message never
// merged, and the subagent events on their spawn call or a card of their own;
// and for a log that starts in the middle of a sub-agent's work: its card, made
// from what is known, and a gap's seqs
function refFold(events) {
  const blocks = [];
  const tools = new Map();
  const byId = new Map();
  const perms = new Map();
  const asks = new Map();
  const subs = new Map();
  let plan = null, cur = null, turn = 0;
  const boxOf = (id) => {
    if (id && !byId.has(id)) {
      const t = newTool(id);
      foldTool(t, { title: 'Sub-agent', status: 'in_progress', subagent: true });
      tools.set(turn + '/' + id, t); byId.set(id, t); blocks.push(t);
    }
    return id ? byId.get(id) : null;
  };
  for (const e of events) {
    const d = e.data || {};
    if (cur && cur.kind === 'thought' && e.type !== 'thought.delta' && e.type !== 'status' && e.type !== 'files.changed') { cur.t1 = e.ts || cur.t1; cur.done = true; }
    switch (e.type) {
      case 'message.delta': case 'thought.delta': {
        const box = boxOf(d.parent);
        const into = box && box.children ? box : null;
        const list = into ? into.children : blocks;
        let c = into ? into.cur : cur;
        if (c && c.kind === 'thought' && e.type !== 'thought.delta') { c.t1 = e.ts || c.t1; c.done = true; }
        if (e.type === 'thought.delta') {
          if (c && c.kind === 'thought') { c.text += d.text || ''; c.t1 = e.ts || c.t1; }
          else { c = { kind: 'thought', text: d.text || '', t0: e.ts || 0, t1: e.ts || 0, done: false }; list.push(c); }
        } else {
          const role = d.role || 'agent';
          if (c && c.kind === 'msg' && c.role === role && c.mid === (d.messageId || '') && !c.files && !d.attachments && (c.from || '') === (d.from || '') && !c.child && !d.child) c.text += d.text || '';
          else { c = { kind: 'msg', role, mid: d.messageId || '', text: d.text || '', files: d.attachments, ...(d.from ? { from: String(d.from) } : {}), ...(d.child ? { child: String(d.child) } : {}) }; list.push(c); }
        }
        if (into) into.cur = c; else cur = c;
        break;
      }
      case 'tool.call': case 'tool.update': {
        const tkey = turn + '/' + d.id;
        let t = tools.get(tkey);
        const box = boxOf(d.parent);
        const into = box && box.children && box !== t ? box : null;
        if (into) { if (into.cur && into.cur.kind === 'thought') into.cur.done = true; into.cur = null; } else cur = null;
        if (!t) { t = newTool(d.id); t.t0 = e.ts || 0; tools.set(tkey, t); (into ? into.children : blocks).push(t); }
        foldTool(t, d);
        byId.set(d.id, t);
        if (t.children && t.status !== 'pending' && t.status !== 'in_progress') {
          for (const ch of t.children) if (ch.kind === 'thought') ch.done = true;
        }
        break;
      }
      case 'files.changed': {
        const f = { changes: d.changes || [], patch: d.patch || null };
        if (d.toolCallId) { const t = tools.get(turn + '/' + d.toolCallId) || byId.get(d.toolCallId); if (t) { t.files = f; t.rec.changed = changeSet(d); } break; }
        const blk = { kind: 'changes', turn: d.turn, ...f };
        const at = blocks.findLastIndex((b) => b.kind === 'turn' && b.turn === d.turn);
        if (at >= 0) blocks.splice(at, 0, blk); else blocks.push(blk);
        break;
      }
      case 'plan':
        cur = null;
        if (!plan) { plan = { kind: 'plan', entries: [] }; blocks.push(plan); }
        plan.entries = d.entries || [];
        break;
      case 'permission.request': {
        cur = null;
        const p = { kind: 'perm', pid: d.pid, tool: d.toolCall || {}, options: d.options || [], rule: d.rule || null, meta: d.meta || null, by: null, optionId: null };
        const asked = p.tool.id ? byId.get(p.tool.id) : null; // (D224: the request names its call's label, the call says it waits)
        if (asked) { p.label = asked.label || ''; asked.perm = d.pid; }
        perms.set(d.pid, p); blocks.push(p);
        break;
      }
      case 'elicitation.request': {
        cur = null;
        const q = { kind: 'ask', eid: d.eid, toolCallId: d.toolCallId || '', message: d.message || '', mode: d.mode === 'url' ? 'url' : 'form', url: d.url || '', schema: d.schema || null, action: null, by: null, content: null };
        asks.set(d.eid, q); blocks.push(q);
        break;
      }
      case 'elicitation.resolved': { const q = asks.get(d.eid); if (q) { q.action = d.action; q.by = d.by; q.content = d.content || null; } break; }
      case 'permission.resolved': {
        const p = perms.get(d.pid);
        if (p) { p.by = d.by; p.optionId = d.optionId; const asked = p.tool.id ? byId.get(p.tool.id) : null; if (asked && asked.perm === d.pid) asked.perm = ''; }
        break;
      }
      case 'turn.end':
        if (cur && cur.kind === 'thought') cur.done = true;
        cur = null; plan = null;
        turn = (d.turn || turn) + 0.5;
        blocks.push({ kind: 'turn', turn: d.turn, stopReason: d.stopReason, usage: d.usage, error: d.error });
        break;
      case 'gap': cur = null; blocks.push({ kind: 'gap', ...(d.from ? { from: d.from, to: d.to } : {}) }); break;
      case 'subagent': { // D345: onto its agent_spawn call, else a card of its own where its first event is
        const t = d.toolCallId ? byId.get(d.toolCallId) : null;
        if (t) { t.sub = { ...(t.sub || {}), ...d }; break; }
        const b = subs.get(d.id);
        if (b) { b.d = { ...b.d, ...d }; break; }
        const nb = { kind: 'sub', d };
        subs.set(d.id, nb); blocks.push(nb);
        break;
      }
    }
  }
  return blocks;
}

const strip = (blocks) => JSON.parse(JSON.stringify(blocks, (k, v) => (['key', 'v', 'up', '$memo', 'cur'].includes(k) ? undefined : v)));

let seq = 0;
const ev = (type, data, ts) => ({ seq: ++seq, ts: ts ?? seq * 100, type, data });
const synthetic = () => {
  seq = 0;
  return [
    ev('status', { status: 'running', currentMode: 'default', commands: [{ name: 'review' }], options: [{ id: 'model', type: 'select', options: [] }] }),
    ev('message.delta', { role: 'user', text: 'fix it' }),
    ev('thought.delta', { text: 'hmm ' }), ev('thought.delta', { text: 'let me see' }),
    ev('status', { detail: 'thinking' }),
    ev('message.delta', { role: 'agent', messageId: 'm1', text: 'On ' }), ev('message.delta', { role: 'agent', messageId: 'm1', text: 'it.' }),
    ev('plan', { entries: [{ content: 'a', status: 'pending' }] }),
    ev('tool.call', { id: 't1', title: 'Edit x', kind: 'edit', status: 'pending', content: [{ type: 'diff', path: 'x', oldText: 'a\n', newText: 'b\n' }] }),
    ev('permission.request', { pid: 'p1', toolCall: { title: 'Edit x' }, options: [{ optionId: 'ok', kind: 'allow_once' }] }),
    ev('permission.resolved', { pid: 'p1', by: 'user:me', optionId: 'ok' }),
    ev('tool.update', { id: 't1', status: 'completed' }),
    ev('files.changed', { toolCallId: 't1', changes: [{ path: 'x', status: 'modified', add: 1, del: 1 }] }),
    ev('plan', { entries: [{ content: 'a', status: 'completed' }] }),
    ev('tool.call', { id: 'sub', title: 'Task', kind: 'think', status: 'in_progress', subagent: true, rawInput: { prompt: 'look' } }),
    ev('thought.delta', { parent: 'sub', text: 'inner' }),
    ev('message.delta', { parent: 'sub', role: 'agent', text: 'found' }),
    ev('tool.call', { id: 'r1', parent: 'sub', title: 'Read y', kind: 'read', status: 'in_progress' }),
    ev('tool.update', { id: 'r1', parent: 'sub', status: 'completed' }),
    ev('tool.update', { id: 'sub', status: 'completed' }),
    ev('tool.call', { id: 'run', title: 'ls', kind: 'execute', status: 'in_progress' }),
    ev('tool.update', { id: 'run', outputDelta: 'a\n' }), ev('tool.update', { id: 'run', outputDelta: 'b\n', status: 'completed', exitCode: 0 }),
    ev('elicitation.request', { eid: 'e1', message: 'which?', schema: { type: 'object', properties: {} } }),
    ev('elicitation.resolved', { eid: 'e1', action: 'accept', by: 'user:me', content: {} }),
    ev('turn.end', { turn: 1, stopReason: 'end_turn', usage: { used: 10, size: 100 } }),
    ev('files.changed', { turn: 1, changes: [{ path: 'x', status: 'modified' }], patch: { text: '--- a/x\n+++ b/x\n' } }), // spliced before turn 1's marker
    ev('status', { status: 'idle', login: { needed: false } }),
    ev('message.delta', { role: 'user', text: 'again' }),
    ev('tool.call', { id: 't1', title: 'Edit x again', kind: 'edit', status: 'in_progress' }), // the agent reuses an id in turn 2
    ev('tool.update', { id: 't1', status: 'failed' }),
    ev('gap', {}),
    ev('thought.delta', { text: 'late' }),
    ev('turn.end', { turn: 2, stopReason: 'cancelled' }),
    ev('status', { status: 'idle', modes: [{ id: 'plan' }] }),
  ];
};

const fixtureDir = new URL('../native/ios/Packages/XbinAgent/Tests/XbinAgentTests/Fixtures/', import.meta.url);
const fixtures = () => readdirSync(fixtureDir).filter((f) => f.endsWith('.json')).map((f) => {
  const d = JSON.parse(readFileSync(new URL(f, fixtureDir), 'utf8'));
  const events = Array.isArray(d.events) ? d.events : (d.events && d.events.events) || [];
  return [f, events];
}).filter(([, e]) => e.length);

const logs = () => [['synthetic', synthetic()], ...fixtures()];

test('folds to exactly the blocks the whole-log fold built', () => {
  for (const [name, events] of logs()) {
    assert.deepEqual(strip(new Fold(events).blocks), strip(refFold(structuredClone(events))), name);
  }
});

test('incremental: every prefix matches, block identity and keys stay stable', () => {
  for (const [name, events] of logs()) {
    const f = new Fold();
    const keyOf = new Map();
    events.forEach((e, i) => {
      f.push(e);
      assert.deepEqual(strip(f.blocks), strip(refFold(structuredClone(events.slice(0, i + 1)))), `${name} after event ${i}`);
      const all = [];
      const walk = (bs) => { for (const b of bs) { all.push(b); if (b.children) walk(b.children); } };
      walk(f.blocks);
      for (const b of all) {
        if (keyOf.has(b)) assert.equal(b.key, keyOf.get(b), `${name}: a block's key changed`);
        else keyOf.set(b, b.key);
      }
      assert.equal(new Set(all.map((b) => b.key)).size, all.length, `${name}: keys are unique`);
    });
  }
});

test('a version moves only when its block (or a nested one) changed', () => {
  const events = synthetic();
  const f = new Fold();
  let prev = new Map();
  for (const e of events) {
    const before = new Map([...prev].map(([b]) => [b, JSON.stringify(strip([b]))]));
    f.push(e);
    const now = new Map();
    const walk = (bs) => { for (const b of bs) { now.set(b, b.v); if (b.children) walk(b.children); } };
    walk(f.blocks);
    for (const [b, v] of prev) {
      const changed = JSON.stringify(strip([b])) !== before.get(b);
      if (changed) assert.ok(b.v > v, `${e.type}: a changed ${b.kind} kept its version`);
      else assert.equal(b.v, v, `${e.type}: an unchanged ${b.kind} bumped its version`);
    }
    prev = now;
  }
});

test('the status digest matches a scan of the log', () => {
  for (const [name, events] of logs()) {
    const st = new Fold(events).st;
    let status = '', detail = '', why = '', mode = '', options = null, modes = null, commands = null, last = null, usage = null, queue = [];
    for (const e of events) {
      const d = e.data || {};
      if (e.type === 'queue') queue = d.items || [];
      if (e.type === 'status') {
        if (d.status && d.status !== status && !d.detail) detail = ''; // a detail goes with the status it came with
        if (d.status) status = d.status;
        detail = d.detail || detail;
        why = d.why || why;
        if (d.currentMode) mode = d.currentMode;
        if (Array.isArray(d.options)) options = d.options;
        if (Array.isArray(d.modes)) modes = d.modes;
        if (Array.isArray(d.commands)) commands = d.commands;
        last = d;
      }
      if (e.type === 'turn.end' && d.usage) usage = d.usage;
    }
    assert.deepEqual({ ...st }, { status, detail, currentMode: mode, why, options, modes, commands, last, usage, queue, restart: null, to: '' }, name);
  }
});

test('reset refolds; lastSeq tracks the newest event', () => {
  const events = synthetic();
  const f = new Fold(events.slice(0, 5));
  assert.equal(f.lastSeq, 5);
  f.reset(events);
  assert.equal(f.lastSeq, events.length);
  assert.deepEqual(strip(f.blocks), strip(refFold(structuredClone(events))));
});

test('cached memoizes per version', () => {
  const b = { v: 0 };
  let calls = 0;
  const fn = () => ++calls;
  assert.equal(cached(b, 'md', fn), 1);
  assert.equal(cached(b, 'md', fn), 1);
  b.v++;
  assert.equal(cached(b, 'md', fn), 2);
  assert.equal(cached(b, 'other', fn), 3);
  assert.equal(cached({}, 'x', fn), 4); // no version: computes
  assert.equal(cached({}, 'x', fn), 5);
});

// D130: the server coalesces a call's bare output chunks ({id, outputDelta,
// parent?}) into one update; folding the merged run gives the same blocks
test('coalesced output chunks fold like the chunks', () => {
  for (const [name, events] of logs()) {
    const merged = [];
    const bare = (e) => e.type === 'tool.update' && Object.keys(e.data || {}).every((k) => ['id', 'outputDelta', 'parent'].includes(k)) && typeof e.data.outputDelta === 'string';
    for (const e of events) {
      const p = merged[merged.length - 1];
      if (bare(e) && p && bare(p) && p.data.id === e.data.id && p.data.parent === e.data.parent) p.data = { ...p.data, outputDelta: p.data.outputDelta + e.data.outputDelta };
      else merged.push(structuredClone(e));
    }
    const keyless = (bs) => JSON.parse(JSON.stringify(strip(bs), (k, v) => (k === 'key' ? undefined : v)));
    assert.deepEqual(keyless(new Fold(merged).blocks), keyless(new Fold(events).blocks), name);
  }
  const chunks = [{ seq: 1, type: 'tool.call', data: { id: 'x', status: 'in_progress' } }, ...[2, 3, 4].map((s) => ({ seq: s, type: 'tool.update', data: { id: 'x', outputDelta: `l${s}\n` } }))];
  assert.equal(new Fold(chunks).blocks[0].output, 'l2\nl3\nl4\n');
  assert.equal(new Fold([chunks[0], { seq: 2, type: 'tool.update', data: { id: 'x', outputDelta: 'l2\nl3\nl4\n' } }]).blocks[0].output, 'l2\nl3\nl4\n');
});

// D130: block keys are seqs, so a fold that starts at a turn (a page the
// server cut, after its state header) builds the same blocks, same keys, as
// the whole-log fold does from there — over the captured sessions too
test('a fold from a turn start and the state before it equals the whole fold', () => {
  for (const [name, events] of logs()) {
    const whole = new Fold(events);
    for (let i = 1; i < events.length; i++) {
      const e = events[i];
      if (e.type !== 'message.delta' || e.data?.role !== 'user' || e.data?.parent) continue;
      const pre = new Fold(events.slice(0, i));
      const last = events.slice(0, i).reverse().find((x) => x.type === 'status');
      const status = last ? { ...last.data } : null;
      if (status) for (const k of ['status', 'detail', 'currentMode', 'options', 'modes', 'commands']) if (pre.st[k]) status[k] = pre.st[k];
      const end = events.slice(0, i).reverse().find((x) => x.type === 'turn.end');
      const tail = new Fold().seed({ status, usage: pre.st.usage, turn: end ? end.data.turn : 0 });
      for (const x of events.slice(i)) tail.push(x);
      assert.deepEqual(strip([...pre.blocks, ...tail.blocks]), strip(whole.blocks), `${name}: cut before ${i}`);
      assert.deepEqual([...pre.blocks, ...tail.blocks].map((b) => b.key), whole.blocks.map((b) => b.key), `${name}: keys at a cut before ${i}`);
      for (const k of ['status', 'detail', 'currentMode', 'options', 'modes', 'commands', 'usage']) assert.deepEqual(tail.st[k], whole.st[k], `${name}: st.${k} after a cut before ${i}`);
    }
  }
});

// D174: a `notice` (xbin's own line — the session's start moved the tile's
// layer to a new base) is a block of its own, keyed by its seq like any
// other; the status digest doesn't take it
test('a notice is a block of its own', () => {
  const f = new Fold([
    { seq: 1, ts: 10, type: 'notice', data: { text: 'xbin: moved' } },
    { seq: 2, ts: 20, type: 'status', data: { status: 'idle' } },
    { seq: 3, ts: 30, type: 'message.delta', data: { role: 'user', text: 'hi' } },
  ]);
  assert.deepEqual(f.blocks.map((b) => [b.kind, b.text]), [['notice', 'xbin: moved'], ['msg', 'hi']]);
  assert.equal(f.st.status, 'idle');
  assert.equal(f.st.detail, '');
});

// A restart that waits for the turn's end is the session's, said by its events: what waits, that nothing does any
// more, and which session took its place. The new one's line about the conversation before it is a press.
test('a restart that waits, and what a session goes on from', () => {
  const f = new Fold([{ seq: 1, ts: 1, type: 'thought.delta', data: { text: 'hm' } },
    { seq: 2, ts: 2, type: 'restart', data: { waits: { at: 2, tiles: ['a', 'b'] } } }]);
  assert.deepEqual([f.st.restart.tiles, f.st.to, f.blocks.length, f.blocks[0].done], [['a', 'b'], '', 1, false]);
  f.push({ seq: 3, ts: 3, type: 'restart', data: {} });
  assert.equal(f.st.restart, null);
  f.push({ seq: 4, ts: 4, type: 'restart', data: { to: 's2' } });
  assert.deepEqual([f.st.restart, f.st.to], [null, 's2']);
  f.push({ seq: 5, ts: 5, type: 'notice', data: { text: 'Goes on.', from: 's1' } });
  const b = blockOf(f.blocks.at(-1));
  assert.deepEqual([b.from, b.action.label], ['s1', 'Goes on.']);
});

// D197: a message the running turn took mid-turn (steered) is a bubble of
// its own — never merged into the prompt before it — and the `queue` event
// (the messages held for the turn's end) is status, not a row: it neither
// adds a block nor ends a thought; the digest keeps its items.
test('steered messages and the queue', () => {
  const f = new Fold([
    { seq: 1, ts: 10, type: 'message.delta', data: { role: 'user', text: 'do it' } },
    { seq: 2, ts: 20, type: 'message.delta', data: { role: 'user', text: 'and the tests', steered: true } },
    { seq: 3, ts: 30, type: 'thought.delta', data: { text: 'hm' } },
    { seq: 4, ts: 40, type: 'queue', data: { items: [{ id: 'q1', text: 'later', at: 40 }] } },
    { seq: 5, ts: 50, type: 'thought.delta', data: { text: ' ok' } },
  ]);
  assert.deepEqual(f.blocks.map((b) => [b.kind, b.text, !!b.steered]), [['msg', 'do it', false], ['msg', 'and the tests', true], ['thought', 'hm ok', false]]);
  assert.equal(f.blocks[2].done, false, 'a queue event does not end the thought');
  assert.deepEqual(f.st.queue.map((q) => q.id), ['q1']);
  f.push({ seq: 6, ts: 60, type: 'queue', data: { items: [], sent: ['q1'] } });
  assert.deepEqual(f.st.queue, []);
});

test('a notice that names who serves the model calls moves the digest (D226)', () => {
  const st = newStatus();
  foldStatus(st, { type: 'notice', data: { text: 'the layer moved' } });
  assert.equal(st.llm, undefined);
  foldStatus(st, { type: 'notice', data: { text: 'Model calls go through…', llm: 'connector' } });
  assert.equal(st.llm, 'connector');
  const f = new Fold().reset([{ seq: 1, type: 'notice', data: { text: 'Model calls go through…', llm: 'connector' } }]);
  assert.equal(f.st.llm, 'connector');
  assert.equal(f.blocks[0].kind, 'notice');
  assert.equal(llmLabel(f.st).text, 'on the workspace connector');
  foldStatus(st, { type: 'notice', data: { text: '… is offered to the agent …', llm: 'connector', offered: true } });
  assert.equal(st.llmOffered, true);
  assert.equal(llmLabel(st).text, 'offered: workspace connector');
  const g = new Fold().seed({ llm: 'connector', llmOffered: true });
  assert.equal(llmLabel(g.st).text, 'offered: workspace connector');
  assert.equal(llmLabel(new Fold().seed({ llm: 'connector' }).st).text, 'on the workspace connector');
  assert.equal(llmLabel(new Fold().seed({ llm: 'own' }).st), null);
  assert.equal(llmLabel(newStatus()), null);
});

test('the launcher says "on" the connector only where the rule holds a session to it (D226)', () => {
  assert.equal(llmHint({ llm: { use: 'connector', connector: true, forced: true } }), 'on the workspace connector');
  assert.equal(llmHint({ llm: { use: 'connector', connector: true } }), 'offered: workspace connector');
  assert.equal(llmHint({ llm: { use: 'own-first', connector: true } }), 'your sign-in, else offered: workspace connector');
  assert.equal(llmHint({ llm: { use: 'own' } }), 'your sign-in');
  assert.equal(llmHint({ llm: { use: 'unavailable', forced: true } }), "can't run here");
  assert.equal(llmHint({ id: 'claude' }), '');
});

// D329: a session whose coding agent ended before it answered says why on its last status — the digest keeps it
// (the ended state draws it), and a later status without one doesn't clear it
test('the status digest keeps why a session ended at its start', () => {
  const st = newStatus();
  assert.equal(st.why, '');
  foldStatus(st, { type: 'status', data: { status: 'starting' } });
  foldStatus(st, { type: 'status', data: { status: 'exited', detail: 'the agent process ended' } });
  assert.equal(st.why, '');
  const why = "the coding agent's process exited with status 1 before it answered xbin; what it wrote: Error: Config file at /h/.config/opencode/opencode.json is not valid JSON(C): | … | --- End ---";
  foldStatus(st, { type: 'status', data: { status: 'exited', why } });
  foldStatus(st, { type: 'status', data: { status: 'exited' } });
  assert.equal(st.why, why);
  assert.equal(st.detail, 'the agent process ended');
});

// A failed turn's error stayed on the Agent tab's status line while the next turn ran ("running … rpc -32603:
// Internal error: this demo's request budget (300) is used up"): a detail goes with the status it came with.
test('the status digest drops a detail when the status moves on without one', () => {
  const st = newStatus();
  const err = "rpc -32603: Internal error: this demo's request budget (300) is used up";
  foldStatus(st, { type: 'status', data: { status: 'idle' } });
  foldStatus(st, { type: 'status', data: { status: 'running' } });
  foldStatus(st, { type: 'status', data: { status: 'error', detail: err } });
  assert.equal(st.detail, err);
  foldStatus(st, { type: 'status', data: { status: 'error', commands: [] } }); // a partial update: the same status again
  assert.equal(st.detail, err, 'the same status without a detail leaves it');
  foldStatus(st, { type: 'status', data: { status: 'running' } }); // the person fixed it and sent the next message
  assert.equal(st.detail, '', 'a new turn runs: the failed one\'s error is not its');
  foldStatus(st, { type: 'status', data: { status: 'idle' } });
  assert.equal(st.detail, '');
  foldStatus(st, { type: 'status', data: { status: 'exited', detail: 'the agent process ended' } });
  assert.equal(st.detail, 'the agent process ended', 'a status that brings its own detail has it');
  // a page's state header seeds the digest the same way
  const seeded = new Fold().seed({ status: { status: 'error', detail: err } });
  assert.equal(seeded.st.detail, err);
  seeded.push({ seq: 9, ts: 1, type: 'status', data: { status: 'running' } });
  assert.equal(seeded.st.detail, '');
});


// D334: a prompt the person's workspace agent sent says so (from), and one of xbin's preset words its name
// (preset): a bubble of its own, never merged with the person's own words next to it; the kit's line on it
test('a prompt the workspace agent sent, in xbin\'s preset words', () => {
  const f = new Fold([
    { seq: 1, ts: 10, type: 'message.delta', data: { role: 'user', text: 'Goal: an export', from: 'agent' } },
    { seq: 2, ts: 20, type: 'turn.end', data: { turn: 1, stopReason: 'error', error: 'rpc -32603' } },
    { seq: 3, ts: 30, type: 'message.delta', data: { role: 'user', text: 'Your last turn stopped with an error: «rpc -32603».', from: 'agent', preset: 'resume' } },
    { seq: 4, ts: 40, type: 'message.delta', data: { role: 'user', text: 'and mine' } },
  ]);
  const msgs = f.blocks.filter((b) => b.kind === 'msg');
  assert.deepEqual(msgs.map((b) => [b.text, b.from || '', b.preset || '']), [['Goal: an export', 'agent', ''],
    ['Your last turn stopped with an error: «rpc -32603».', 'agent', 'resume'], ['and mine', '', '']]);
});

// D345: a sub-agent's state in its parent's log (xbind's subagent event)
// folds into the spawn call's card — the call its toolCallId names — or a
// card of its own; later events update it in place; the kit draws it as an
// agent block (the working mark while it works, the needs-you mark while it
// waits for its person, the answer's first lines once it is done). A
// sub-agent's result sent into the parent's conversation is a bubble of its
// own, never merged into the next one.
test('subagent events fold into the spawn call\'s card, or one of their own', async () => {
  const { blockOf } = await import('../web/agent-fold.js');
  const f = new Fold([
    { seq: 1, type: 'tool.call', data: { id: 'call1', title: 'mcp__xbin__agent_spawn', kind: 'other', status: 'in_progress', rawInput: { task: 'Fix the parser', label: 'Parser' } } },
    { seq: 2, type: 'subagent', data: { id: 'c1', toolCallId: 'call1', label: 'Parser', harness: 'claude', harnessName: 'Claude Code', state: 'starting', turn: 0 } },
    { seq: 3, type: 'subagent', data: { id: 'c2', label: 'Docs', harnessName: 'Codex', state: 'working', turn: 1, task: 'Write the docs' } },
  ]);
  assert.equal(f.blocks.length, 2);
  let card = blockOf(f.blocks[0]);
  assert.equal(card.kind, 'agent');
  assert.deepEqual([card.title, card.provider, card.state, card.phase, card.task, card.ref], ['Parser', 'Claude Code', 'running', 'starting', 'Fix the parser', 'c1']);
  const own = blockOf(f.blocks[1]);
  assert.deepEqual([own.kind, own.title, own.state, own.task, own.ref], ['agent', 'Docs', 'running', 'Write the docs', 'c2']);
  const v = f.blocks[0].v;
  f.push({ seq: 4, type: 'subagent', data: { id: 'c1', toolCallId: 'call1', state: 'needs', needs: 'question', turn: 1 } });
  assert.ok(f.blocks[0].v > v, 'the card moved');
  card = blockOf(f.blocks[0]);
  assert.deepEqual([card.state, card.needs, card.title], ['approval', 'needs you: a question', 'Parser']);
  f.push({ seq: 5, type: 'subagent', data: { id: 'c1', toolCallId: 'call1', state: 'idle', stop: 'end_turn', turn: 1, answer: 'Fixed: the lexer kept a stale token.', filesKnown: true, files: 2 } });
  card = blockOf(f.blocks[0]);
  assert.deepEqual([card.state, card.answer], ['done', 'Fixed: the lexer kept a stale token.']);
  f.push({ seq: 6, type: 'subagent', data: { id: 'c2', state: 'idle', stop: 'cancelled', turn: 1 } });
  assert.equal(blockOf(f.blocks[1]).state, 'stopped');
  assert.equal(f.blocks.length, 2, 'updates make no new cards');
  // two results in a row stay two bubbles
  f.push({ seq: 7, type: 'message.delta', data: { role: 'user', text: '[xbin, not the person] Sub-agent c1 …', from: 'subagent', child: 'c1' } });
  f.push({ seq: 8, type: 'message.delta', data: { role: 'user', text: '[xbin, not the person] Sub-agent c2 …', from: 'subagent', child: 'c2' } });
  const msgs = f.blocks.filter((b) => b.kind === 'msg');
  assert.equal(msgs.length, 2);
  assert.deepEqual(msgs.map((m) => [m.from, m.child]), [['subagent', 'c1'], ['subagent', 'c2']]);
});

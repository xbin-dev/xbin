// hack/chat-workflow.test.mjs — a workflow's view in words and numbers
// (web/chat/workflow-model.js, D411), the sub-agents that are a line each
// (blocks.js markCrowd), and how a session's events carry both (tools.js
// mergeTool through agent-fold.js), run by `make js-test`. What the card
// draws is driven in a browser: hack/ui-harness workflowCard.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as W from '../web/chat/workflow-model.js';
import { markCrowd, crowded, CROWD } from '../web/chat/blocks.js';
import { Fold, blockOf } from '../web/agent-fold.js';
import { fixtures, subagentEvents } from '../builtin-templates/agent/test/workflow-fixtures.mjs';

const NOW = 1798060000;
const F = fixtures(NOW);
const facts = (v) => W.headFacts(v).map((f) => `${f.id}:${f.text}${f.tone ? '/' + f.tone : ''}`);

test('the line says how far it is, what went wrong and what it cost', () => {
  assert.deepEqual(facts(F.small.view), ['waiting:1 waiting for you/warn', 'done:2 of 6 agents', 'failed:1 failed/bad', 'tokens:197k tokens']);
  assert.deepEqual(facts(F.big.view), ['waiting:1 waiting for you/warn', 'done:34 of 60 agents', 'failed:4 failed/bad', 'large:large workflow/warn', 'tokens:1.8M of 2M tokens/warn']);
  assert.deepEqual(facts(F.canceled.view), ['done:34 of 60 agents', 'failed:4 failed/bad', 'large:large workflow', 'tokens:1.8M of 2M tokens'], 'nothing waits in one that is over');
  assert.deepEqual(facts(F.failed.view), ['done:0 of 3 agents', 'failed:3 failed/bad', 'tokens:152k tokens']);
  const whole = { state: 'done', phases: [{ title: 'A', agents: [{ run: 1, state: 'done' }, { run: 2, state: 'reused' }] }] };
  assert.deepEqual(facts(whole), ['done:2 agents'], 'all of them answered: just how many; a reused one answered');
  assert.deepEqual(facts({ state: 'running', tokens: 2500000, budget: 3000000 }), ['tokens:2.5M of 3M tokens/warn'], 'near its limit it is said');
  assert.deepEqual(['2999999', '3000000'].map((tokens) => facts({ state: 'running', tokens, budget: 0, warn: 3000000 })), [['tokens:3M tokens'], ['large:large workflow/warn', 'tokens:3M tokens']], 'no limit: past the soft one it is large');
  assert.match(W.headFacts({ state: 'running', tokens: 3200000, warn: 3000000 })[0].title, /^3.200.000 tokens: past the 3.000.000 set for this warning$/);
  assert.deepEqual(facts({ state: 'running' }), [], 'nothing yet: nothing said');
  // a view that lists fewer agents than there are says its own figures
  assert.deepEqual(facts({ state: 'running', agents: 300, done: 120, failed: 2, phases: [{ title: 'A', agents: [{ state: 'running' }] }] }), ['done:120 of 300 agents', 'failed:2 failed/bad']);
});

test('phases: in order, their counts, what state each is in', () => {
  const big = W.phasesOf(F.big.view);
  assert.deepEqual(big.map((p) => [p.title, p.state, W.phaseWords(p, F.big.view).text, W.phaseWords(p, F.big.view).failed]),
    [['Inventory', 'done', '1 of 1', ''], ['Move', 'running', '24 of 38', '3 failed'], ['Verify', 'running', '9 of 21', '1 failed'], ['Report', 'none', 'not started', '']]);
  assert.equal(W.phaseTitle(big[1], F.big.view), 'Move: 38 agents, 1 waiting for you, 7 running, 3 failed, 20 done, 4 reused, 3 queued');
  assert.equal(W.phaseWords(W.phasesOf(F.failed.view)[1], F.failed.view).text, 'not reached');
  assert.equal(big[1].ended, 0, 'one with agents at work has not ended');
  assert.equal(big[0].ended - big[0].started, 38);
  assert.deepEqual(W.phasesOf({ phases: [{ title: '', agents: [] }, { title: '', agents: [{ state: 'done' }] }] }).map((p) => p.title), ['Agents'], 'agents before any phase() are named; an empty one without a name is not drawn');
  assert.deepEqual(W.phasesOf(null), []);
  assert.deepEqual(W.phasesOf({ phases: [null, { title: 'x' }] }).map((p) => [p.title, p.state]), [['x', 'none']], 'a view with parts missing draws what it has');
});

test('an agent\'s state: one nobody knows is at work while the workflow is, and nothing is at work once it is over', () => {
  assert.equal(W.agentState({ state: 'thinking' }, { state: 'running' }), 'running');
  assert.equal(W.agentState({ state: 'running' }, { state: 'failed' }), 'canceled');
  assert.equal(W.agentState({ state: 'reused' }, { state: 'done' }), 'reused');
  assert.equal(W.stateOf({ state: 'paused' }), 'running');
  assert.equal(W.agentWords(F.small.view.phases[1].agents[1], F.small.view), 'A second start reuses the first one\'s buffer: waiting for you, a fork, bash: go test -race ./..., 3 steps, 14k tokens');
});

test('figures: tokens and clocks', () => {
  assert.deepEqual([0, 840, 1234, 9949, 9950, 48210, 999499, 999500, 1234567, 12.4e6].map(W.tokenWords), ['', '840', '1.2k', '9.9k', '10k', '48k', '999k', '1M', '1.2M', '12M']);
  assert.deepEqual([0, 8.9, 161, 3729, -5].map(W.clock), ['0:00', '0:08', '2:41', '1:02:09', '0:00']);
  assert.equal(W.spent({ started: 0 }, NOW), null);
  assert.equal(W.spent({ started: NOW + 3, ended: 0 }, NOW), 0, 'a server\'s clock ahead of ours is not a negative time');
  assert.equal(W.stepWords(1), '1 step');
});

test('lanes: an agent keeps its row, a new one takes the first that came free, a row nobody takes closes', () => {
  assert.deepEqual(W.lanes([], ['a', 'b', 'c']), ['a', 'b', 'c']);
  assert.deepEqual(W.lanes(['a', 'b', 'c'], ['a', 'c', 'd']), ['a', 'd', 'c']);
  assert.deepEqual(W.lanes(['a', 'b', 'c'], ['c']), ['c']);
  assert.deepEqual(W.lanes(['a', 'b'], ['b', 'c', 'd']), ['c', 'b', 'd']);
  assert.deepEqual(W.lanes(null, []), []);
});

test('what it came to, in a line', () => {
  assert.equal(W.resultOf(F.done.view).gist, 'holds: 2, refuted: 1, notReviewed: 1');
  assert.equal(W.resultOf(F.big.view).gist, '');
  assert.equal(W.resultOf({ result: 'null' }).text, '', 'a script that returned nothing came to nothing');
  assert.equal(W.gistOf('# Done\n\nAll **38** moved.'), 'Done All 38 moved.');
  assert.equal(W.gistOf(['a.go', 'b.go']), '2 items: a.go, b.go');
  assert.equal(W.gistOf([]), 'an empty list');
  assert.equal(W.gistOf({ verdict: 'It holds.', evidence: ['x', 'y'], more: { a: 1, b: 2 }, none: null }), 'verdict: It holds., evidence: 2, more: 2 fields');
  assert.ok(W.gistOf('word '.repeat(200)).length <= 220);
  assert.equal(W.resultOf({ result: '{"cut":"at its lim' }).value, undefined, 'a result cut at its limit is a text');
});

test('an answer kept as the JSON string it is reads as its words, cut or not', () => {
  assert.equal(W.answerOf({ answer: '"It holds.\\nLine 2"' }), 'It holds.\nLine 2');
  assert.equal(W.answerOf({ answer: '"cut in the mid' }), 'cut in the mid');
  assert.equal(W.answerOf({ answer: '"cut in an escape \\u00' }), 'cut in an escape ');
  assert.equal(W.answerOf({ answer: '"cut after a slash \\' }), 'cut after a slash ');
  assert.equal(W.answerOf({ answer: 'plain' }), 'plain');
  assert.equal(W.answerOf({ answer: '"One" and "two" differ' }), '"One" and "two" differ');
  assert.deepEqual([W.answerOf({}), W.answerOf({ answer: '' })], [undefined, '']);
  assert.equal(W.resultOf({ result: '"All 38 moved."' }).gist, 'All 38 moved.');
});

test('its arguments to read, and a tree\'s node in a line', () => {
  assert.equal(W.argsText('{"files":["a.go"]}'), '{\n  "files": [\n    "a.go"\n  ]\n}');
  assert.deepEqual([W.argsText('just words'), W.argsText(['a']), W.argsText(''), W.argsText(undefined)], ['just words', '[\n  "a"\n]', '', '']);
  assert.equal(W.countWords({ agents: 60, done: 34, running: 10, queued: 12, failed: 4 }), '34 of 60 agents, 10 at work, 12 queued, 4 without an answer');
  assert.equal(W.countWords({ agents: 2, done: 2, running: 0, queued: 0, failed: 0 }), '2 of 2 agents');
  assert.equal(W.countWords(null), '');
});

test('a script\'s name is read off its text', () => {
  assert.equal(W.scriptName(F.big.script), 'migrate-handlers');
  assert.equal(W.scriptName('export const meta = {"name": "x"}'), '', 'a quoted key is not looked for: no guess');
  assert.equal(W.scriptName('const name = "no"; export const meta = { description: "d", name: `the \\`one\\`` }'), 'the `one`');
  assert.equal(W.scriptName(''), '');
});

test('an event\'s view over the detail held: answers, script and arguments stay while they hold', () => {
  const { detail, view } = F.small;
  const next = JSON.parse(JSON.stringify(view));
  next.phases[1].agents[0].state = 'done';
  const m = W.mergeDetail(detail, next);
  assert.equal(m.script, detail.script);
  assert.deepEqual(m.args, detail.args);
  assert.equal(m.phases[0].agents[0].answer, detail.phases[0].agents[0].answer);
  assert.equal(m.phases[1].agents[0].answer, undefined, 'one that has answered since: its answer is not held yet');
  assert.equal(W.mergeDetail(null, view), view);
  assert.equal(W.mergeDetail({ id: 99, script: 'x' }, view), view, 'another workflow\'s detail is none of its');
});

test('a session\'s events carry the view and a sub-agent\'s figures: the latest wins, a reload folds the same', () => {
  const ev = (seq, type, data) => ({ seq, ts: seq * 1000, type, data });
  const mid = { ...F.small.view, tokens: 1 };
  const log = [ev(1, 'tool.call', { id: 'w', kind: 'other', name: 'workflow', title: 'workflow', status: 'in_progress', rawInput: { script: F.small.script }, workflow: mid }),
    ev(2, 'tool.update', { id: 'w', workflow: F.small.view }), ev(3, 'tool.update', { id: 'w', status: 'completed', content: [{ type: 'content', content: { type: 'text', text: 'done' } }], workflow: F.done.view })];
  const f = new Fold(log.slice(0, 2));
  const at = blockOf(f.blocks[0]);
  assert.deepEqual(at.rec.workflow, F.small.view);
  f.push(log[2]);
  const b = blockOf(f.blocks[0]);
  assert.ok(b.v > at.v, 'the row is drawn again');
  assert.deepEqual(b.rec.workflow, F.done.view);
  assert.deepEqual(blockOf(new Fold(log).blocks[0]).rec.workflow, b.rec.workflow, 'a log read again folds the same');
  assert.equal(b.kind, 'tool', 'no kind of its own: an older page draws the call');
  assert.equal(b.children, null, 'its agents are not cards');
  // a sub-agent's figures: each event says what it knows
  const s = new Fold(subagentEvents(3));
  assert.deepEqual(blockOf(s.blocks[1]).rec.stats, { steps: 5, tokens: 16400 });
  s.push(ev(99, 'tool.update', { id: 's1', stats: { tokens: 20000 } }));
  assert.deepEqual(blockOf(s.blocks[1]).rec.stats, { steps: 5, tokens: 20000 });
});

test('sub-agents started together are a line each: three or more in a row, whatever became of them', () => {
  const agent = (k) => ({ k, kind: 'agent' }), tool = (k) => ({ k, kind: 'tool', children: null }), sub = (k) => ({ k, kind: 'tool', children: [] }), say = (k) => ({ k, kind: 'assistant' });
  const which = (bs) => { markCrowd(bs); return bs.filter(crowded).map((b) => b.k).join(); };
  assert.equal(CROWD, 3);
  assert.equal(which([agent('a'), agent('b')]), '');
  assert.equal(which([agent('a'), sub('b'), agent('c')]), 'a,b,c');
  assert.equal(which([agent('a'), say('t'), agent('b'), say('u'), agent('c')]), 'a,b,c', 'what the agent says between two starts does not part them');
  assert.equal(which([agent('a'), agent('b'), tool('x'), agent('c'), agent('d')]), '', 'work of its own between them does');
  assert.equal(which([tool('x'), tool('y'), tool('z')]), '', 'calls are no sub-agents');
  const bs = [agent('a'), agent('b')];
  markCrowd(bs); bs.push(agent('c')); markCrowd(bs);
  assert.ok(crowded(bs[0]), 'a third makes them a group');
});

test('the words keep to the workspace\'s: no middot, no exclamation', () => {
  const text = readFileSync(new URL('../web/chat/workflow-model.js', import.meta.url), 'utf8');
  const say = (o) => Object.values(o).flatMap((x) => (typeof x === 'string' ? [x] : typeof x === 'function' ? [x(7)] : say(x)));
  for (const w of say(W.WF)) assert.doesNotMatch(w, /[·!]/, w);
  assert.ok(!/lit-all|document\./.test(text.replace(/\/\*[\s\S]*?\*\//g, '')), 'pure');
});

// hack/agent-strays.test.mjs — a page that starts in the middle of a
// sub-agent's work (a card longer than what xbind reads for one page is cut
// all the same): what the sub-agents say goes into a card for each, never
// into the conversation, and the card takes its name from the call's own
// page once that is here (web/agent-fold.js strays, web/agent-pages.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Fold, blockOf } from '../web/agent-fold.js';
import { Transcript } from '../web/agent-pages.js';

let seq = 0;
const ev = (type, data) => ({ seq: ++seq, ts: seq * 10, type, data });

// two sub-agents at once, their thoughts word by word; the page's cut lands between
function log() {
  seq = 0;
  const say = (id, i) => [ev('thought.delta', { parent: id, text: `${id}${i} ` })];
  const out = [
    ev('message.delta', { role: 'user', text: 'audit' }),
    ev('tool.call', { id: 'a', title: 'Sub-agent: stores', label: 'stores', kind: 'other', status: 'in_progress', subagent: true, rawInput: { description: 'stores', prompt: 'read them' } }),
    ev('tool.call', { id: 'b', title: 'Sub-agent: helpers', kind: 'other', status: 'in_progress', subagent: true }),
    ...say('a', 0), ...say('b', 0),
  ];
  const cut = seq + 1;
  for (let i = 1; i < 4; i++) out.push(...say('a', i), ...say('b', i));
  out.push(ev('tool.call', { id: 'a-1', parent: 'a', title: 'ls', kind: 'execute', status: 'completed' }),
    ev('message.delta', { role: 'agent', text: 'both work' }),
    ev('tool.update', { id: 'a', status: 'completed', content: [{ type: 'content', content: { type: 'text', text: 'six findings' } }] }));
  return { out, cut };
}
const pages = ({ out, cut }) => new Transcript(async (q) => {
  const before = Number(new URLSearchParams(q).get('before') || 0);
  return before ? { events: out.filter((e) => e.seq < cut), hasOlder: false } : { events: out.filter((e) => e.seq >= cut), hasOlder: true, next: seq, state: {} };
});
const texts = (b) => (b.children || []).map((c) => (c.kind === 'tool' ? c.title : c.text));

test('sub-agents whose calls are on an earlier page have a card each', async () => {
  const l = log(), tx = pages(l);
  await tx.openTail();
  const [a, b, said, ...more] = tx.blocks();
  assert.equal(more.length, 0);
  assert.deepEqual([a.kind, a.id, a.title, a.status], ['tool', 'a', 'Sub-agent', 'completed']);
  assert.deepEqual([b.kind, b.id, b.title, b.status], ['tool', 'b', 'Sub-agent', 'in_progress']);
  assert.deepEqual([texts(a), texts(b)], [['a1 a2 a3 ', 'ls'], ['b1 b2 b3 ']], 'each its own thoughts');
  assert.equal(said.text, 'both work');
  assert.equal(blockOf(a).rec.subagent, true);
  const all = tx.blocks().flatMap((x) => [x.key, ...(x.children || []).map((c) => c.key)]);
  assert.equal(new Set(all).size, all.length, 'a key is one block’s');
});

test('a card takes its name when its call’s page loads, and keeps it when that page is let go', async () => {
  const l = log(), tx = pages(l);
  await tx.openTail();
  const card = (id) => tx.blocks().findLast((b) => b.kind === 'tool' && b.id === id);
  const a = card('a'), key = a.key, v = a.v;
  await tx.loadOlder();
  assert.equal(card('a'), a);
  assert.deepEqual([a.title, a.label, a.rawInput.prompt, a.status], ['Sub-agent: stores', 'stores', 'read them', 'completed']);
  assert.ok(a.v > v, 'drawn again');
  assert.equal(card('b').title, 'Sub-agent: helpers');
  tx.keep(tx.segs[0].fold.blocks.length, tx.blocks().length, false); // the reader is at the bottom
  assert.equal(tx.segs.length, 1);
  tx._refold(tx.segs[0]); // a late event
  tx._changed();
  assert.deepEqual([card('a').title, card('a').key], ['Sub-agent: stores', key]);
});

test('the live tail goes on in the same card', async () => {
  const l = log(), tx = pages(l);
  await tx.openTail();
  tx.apply([ev('thought.delta', { parent: 'b', text: 'more' }), ev('tool.update', { id: 'b', status: 'failed' })]);
  const b = tx.blocks().filter((x) => x.id === 'b');
  assert.equal(b.length, 1);
  assert.equal(texts(b[0]).at(-1), 'b1 b2 b3 more');
  assert.equal(b[0].status, 'failed');
});

test('the whole log has no such card', () => {
  const f = new Fold(log().out);
  assert.equal(f.strays.size, 0);
  assert.deepEqual(f.blocks.map((b) => b.kind), ['msg', 'tool', 'tool', 'msg']);
});

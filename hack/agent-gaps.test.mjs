// hack/agent-gaps.test.mjs — events the server no longer had when a page
// asked for them (its ring moved past them), as web/agent-pages.js keeps
// them: a gap stands where they are missing and nowhere else, whatever order
// the answers come in, and through every refold of its segment.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Transcript } from '../web/agent-pages.js';

const ev = (seq) => ({ seq, ts: seq, type: 'tool.call', data: { id: `t${seq}`, title: 'read', status: 'completed' } });
const evs = (...seqs) => seqs.map(ev);
const range = (a, b) => Array.from({ length: b - a + 1 }, (_, i) => a + i);

// a page that has read seq 1
const opened = async () => { const tx = new Transcript(async () => ({ events: evs(1), next: 1 })); await tx.openTail(); return tx; };

// what the transcript draws: a seq for an event's card, 'a-b' for a gap
const drawn = (tx) => tx.blocks().map((b) => (b.kind === 'gap' ? `${b.from}-${b.to}` : b.key));

// every range of 1..last without an event is a gap at its place, and no other gap is there
function check(tx, last, note) {
  const have = new Set(tx.blocks().filter((b) => b.kind !== 'gap').map((b) => b.key));
  const want = [];
  for (let s = 1; s <= last; s++) {
    if (have.has(s)) want.push(s);
    else { let e = s; while (e < last && !have.has(e + 1)) e++; want.push(`${s}-${e}`); s = e; }
  }
  assert.deepEqual(drawn(tx), want, note);
}

test('an answer cut by the ring, then a late one: the gap keeps its place, and shrinks', async () => {
  const tx = await opened(); // (the order the fuzz found first)
  tx.apply(evs(2)); tx.apply(evs(3));
  tx.apply(evs(...range(7, 11)), true);
  assert.deepEqual(drawn(tx), [1, 2, 3, '4-6', 7, 8, 9, 10, 11]);
  tx.apply(evs(...range(6, 10)), true); // asked before, answered after: a refold
  assert.deepEqual(drawn(tx), [1, 2, 3, '4-5', 6, 7, 8, 9, 10, 11]);
  const gap = tx.blocks().find((b) => b.kind === 'gap');
  tx.apply(evs(...range(5, 9)));
  assert.equal(tx.blocks().find((b) => b.kind === 'gap').key, gap.key, 'its key is the first event it lacks');
  tx.apply(evs(4));
  assert.deepEqual(drawn(tx), range(1, 11), 'it goes when all of it came');
});

test('a late answer in the middle of a gap leaves one on each side', async () => {
  const tx = await opened();
  tx.apply(evs(...range(12, 16)), true);
  tx.apply(evs(...range(6, 8)), true);
  assert.deepEqual(drawn(tx), [1, '2-5', 6, 7, 8, '9-11', 12, 13, 14, 15, 16]);
});

test('no gap where nothing is missing, nor for a number the log itself lacks', async () => {
  const tx = await opened();
  tx.apply(evs(2, 3, 4));
  tx.apply(evs(3, 4, 5, 6), true); // cut for its cursor, but the page has what was before
  assert.deepEqual(drawn(tx), range(1, 6));
  tx.apply(evs(8, 9)); // 7 is not in the log: no answer said it was lost
  tx.apply(evs(9, 10), true);
  assert.deepEqual(drawn(tx), [1, 2, 3, 4, 5, 6, 8, 9, 10]);
});

test('the hole a kept log says is a gap of its page, and a late event of it is taken', async () => {
  const hole = { seq: 4, type: 'gap', data: { from: 4, to: 6 } };
  const tx = new Transcript(async () => ({ events: [...evs(1, 2, 3), hole, ...evs(7, 8)], hasOlder: false, next: 8 }));
  await tx.openTail();
  assert.deepEqual(drawn(tx), [1, 2, 3, '4-6', 7, 8]);
  tx.apply(evs(4, 5));
  assert.deepEqual(drawn(tx), [1, 2, 3, 4, 5, '6-6', 7, 8]);
});

test('whatever order the answers come in, what is missing is said, and only that', async () => {
  const rng = (s) => () => ((s = (s * 1103515245 + 12345) & 0x7fffffff) / 0x7fffffff);
  const CAP = 5, N = 40;
  for (let seed = 1; seed <= 1500; seed++) {
    const r = rng(seed), tx = await opened();
    let head = 1;
    const ask = () => { const since = tx.lastSeq, first = Math.max(1, head - CAP + 1); return { events: evs(...range(Math.max(first, since + 1), head)), cut: first > since + 1 }; };
    const live = [], flight = [];
    const see = (e) => { if (e.seq === tx.lastSeq + 1) tx.apply([e]); else if (e.seq > tx.lastSeq) flight.push(ask()); };
    while (head < N || live.length || flight.length) {
      const x = r();
      if (x < 0.5 && head < N) { head++; if (r() < 0.8) live.push(ev(head)); }
      else if (x < 0.75 && live.length) see(live.shift());
      else if (flight.length) { const [a] = flight.splice(Math.floor(r() * flight.length), 1); tx.apply(a.events, a.cut); }
      else if (live.length) see(live.shift());
    }
    const a = ask();
    tx.apply(a.events, a.cut);
    check(tx, N, `seed ${seed}`);
  }
});

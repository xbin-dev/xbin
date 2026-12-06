// hack/code-save.test.mjs — web/code-save.js, when the tile window's editor
// writes a file (D286), run by `make js-test` on a fake clock: the debounce
// and its ceiling, writes that never overlap, an edit during a write written
// after it, flush() at once and waiting for what is out, the base each write
// carries, a conflict that stops writing until the person chooses, a failed
// write tried again (and said so), autosave off, and the words.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { SaveMachine, saveWords, tabNote, SAVE } from '../web/code-save.js';

// a clock whose timers run when the test moves time
function clock() {
  let now = 0, id = 0;
  const due = new Map();
  return {
    timers: { now: () => now, set: (f, ms) => { due.set(++id, { at: now + ms, f }); return id; }, clear: (h) => { due.delete(h); } },
    async tick(ms) {
      const end = now + ms;
      for (;;) {
        const next = [...due.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!next) break;
        now = next[1].at; due.delete(next[0]); next[1].f();
        await flushMicro();
      }
      now = end;
      await flushMicro();
    },
    pending: () => due.size,
  };
}
const flushMicro = async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); };

// a server: each put returns a promise the test settles
function server() {
  const calls = [];
  return {
    calls,
    put: (text, base) => new Promise((resolve) => calls.push({ text, base, resolve })),
    last: () => calls[calls.length - 1],
  };
}

function setup(opts = {}) {
  const c = clock(), s = server();
  let text = opts.text ?? 'a';
  const states = [];
  const m = new SaveMachine({ put: s.put, text: () => text, base: 'r0', timers: c.timers, onChange: (x) => states.push(x.state), ...opts });
  return { c, s, m, states, type: (t) => { text = t; m.edited(); } };
}

test('a write about a second after the last keystroke, carrying the base; then Saved', async () => {
  const { c, s, m, type } = setup();
  type('ab'); await c.tick(500);
  type('abc'); await c.tick(SAVE.delay - 1);
  assert.equal(s.calls.length, 0, 'typing resets the wait');
  assert.equal(m.state, 'dirty');
  await c.tick(1);
  assert.equal(s.calls.length, 1);
  assert.deepEqual([s.last().text, s.last().base], ['abc', 'r0']);
  assert.equal(m.state, 'saving');
  s.last().resolve({ rev: 'r1' }); await flushMicro();
  assert.equal(m.state, 'saved');
  assert.equal(m.base, 'r1');
  assert.equal(saveWords(m).text, 'Saved');
  assert.equal(tabNote(m), '');
});

test('a long run of typing is written at the latest MAX_WAIT after its first edit', async () => {
  const { c, s, type } = setup();
  for (let t = 0; t < SAVE.maxWait + 2000; t += 300) { type('x' + t); await c.tick(300); }
  assert.ok(s.calls.length >= 1, 'written while the person kept typing');
});

test('writes never overlap; an edit during a write is written after it, with the new base', async () => {
  {
    // an edit just before the write lands waits its own second
    const { c, s, m, type } = setup();
    type('one'); await c.tick(SAVE.delay);
    type('two');
    s.calls[0].resolve({ rev: 'r1' }); await flushMicro();
    assert.equal(m.state, 'dirty');
    assert.equal(s.calls.length, 1);
    await c.tick(SAVE.delay);
    assert.deepEqual([s.calls.length, s.calls[1].base], [2, 'r1']);
  }
  const { c, s, m, type } = setup();
  type('one'); await c.tick(SAVE.delay);
  assert.equal(s.calls.length, 1);
  type('two'); await c.tick(SAVE.delay * 3);
  assert.equal(s.calls.length, 1, 'nothing more while the first is out');
  s.calls[0].resolve({ rev: 'r1' }); await flushMicro();
  assert.equal(s.calls.length, 2, 'its wait ran out while the first was out: written as soon as that landed');
  assert.equal(m.state, 'saving');
  assert.deepEqual([s.calls[1].text, s.calls[1].base], ['two', 'r1']);
  s.calls[1].resolve({ rev: 'r2' }); await flushMicro();
  assert.equal(m.state, 'saved');
});

test('flush() writes at once, and waits for what is out before the next', async () => {
  const { s, m, type } = setup();
  type('one');
  const p1 = m.flush();
  assert.equal(s.calls.length, 1, 'at once');
  type('two');
  let done = false;
  const p2 = m.flush().then(() => { done = true; });
  await flushMicro();
  assert.equal(s.calls.length, 1, 'never two out at once');
  s.calls[0].resolve({ rev: 'r1' }); await flushMicro();
  assert.equal(s.calls.length, 2, 'the flushed edit goes right after');
  assert.equal(done, false, 'flush() waits for it too');
  s.calls[1].resolve({ rev: 'r2' }); await p1; await p2;
  assert.equal(done, true);
  assert.equal(m.state, 'saved');
  assert.equal(await m.flush(), 'saved', 'nothing to write: settles at once');
});

test('a conflict stops the writing until the person chooses; keep mine writes over the disk\'s rev', async () => {
  const { c, s, m, type } = setup();
  type('mine'); await c.tick(SAVE.delay);
  s.last().resolve({ conflict: 'changed', rev: 'rDisk' }); await flushMicro();
  assert.equal(m.state, 'conflict');
  assert.deepEqual(m.conflict, { kind: 'changed', rev: 'rDisk' });
  assert.equal(saveWords(m).text, 'Changed on disk');
  assert.equal(tabNote(m), 'conflict');
  type('mine, more'); await c.tick(SAVE.delay * 5);
  await m.flush();
  assert.equal(s.calls.length, 1, 'no write while in conflict, not even a flush');
  const kept = m.keepMine('rDisk');
  assert.equal(s.calls.length, 2);
  assert.deepEqual([s.last().text, s.last().base], ['mine, more', 'rDisk']);
  s.last().resolve({ rev: 'r3' }); await kept;
  assert.equal(m.state, 'saved');
  assert.equal(m.conflict, null);
});

test('take theirs: the editor holds the disk\'s text; loaded(rev) makes it clean at that rev', async () => {
  const { c, s, m, type } = setup();
  type('mine'); await c.tick(SAVE.delay);
  s.last().resolve({ conflict: 'changed', rev: 'rDisk' }); await flushMicro();
  m.loaded('rDisk');
  assert.equal(m.state, 'clean');
  assert.equal(m.base, 'rDisk');
  assert.equal(m.dirty, false);
  type('next'); await c.tick(SAVE.delay);
  assert.equal(s.last().base, 'rDisk');
});

test('a failed write is tried again by itself, and says so; an edit takes over the retry', async () => {
  const { c, s, m, type } = setup();
  type('x'); await c.tick(SAVE.delay);
  s.last().resolve({ error: 'no connection', retry: true }); await flushMicro();
  assert.equal(m.state, 'error');
  assert.match(saveWords(m).text, /^Not saved: no connection\. Trying again in 2 s$/);
  assert.equal(tabNote(m), 'not saved');
  await c.tick(SAVE.retry[0]);
  assert.equal(s.calls.length, 2, 'retried after the first wait');
  s.last().resolve({ error: 'no connection', retry: true }); await flushMicro();
  assert.match(saveWords(m).text, /in 5 s/, 'the wait grows');
  type('xy'); await c.tick(SAVE.delay);
  assert.equal(s.calls.length, 3);
  await c.tick(SAVE.retry[1]);
  assert.equal(s.calls.length, 3, 'the old retry timer was dropped');
  s.last().resolve({ rev: 'r1' }); await flushMicro();
  assert.equal(m.state, 'saved');
});

test('a thrown put is a failure to retry; a refusal that won\'t pass waits for the person', async () => {
  const c = clock();
  let n = 0;
  const m = new SaveMachine({ put: () => { n++; return n === 1 ? Promise.reject(new Error('offline')) : Promise.resolve({ error: 'the file is over 512 KiB', retry: false }); }, text: () => 't', base: 'r0', timers: c.timers });
  m.edited(); await m.flush();
  assert.equal(m.state, 'error');
  assert.equal(m.error, 'offline');
  await c.tick(SAVE.retry[0]);
  assert.equal(n, 2);
  assert.equal(m.retryIn(), 0);
  assert.match(saveWords(m).text, /over 512 KiB\. Ctrl\+S tries again$/);
  await c.tick(60000);
  assert.equal(n, 2, 'not tried again by itself');
  await m.flush();
  assert.equal(n, 3, 'Ctrl+S tries again');
});

test('autosave off: only flush() writes; turning it on writes what waits', async () => {
  const { c, s, m, type } = setup({ autosave: false });
  assert.equal(saveWords(m).text, 'Autosave off');
  type('x'); await c.tick(SAVE.maxWait * 2);
  assert.equal(s.calls.length, 0);
  assert.equal(saveWords(m, { mod: 'Cmd' }).text, 'Unsaved — Cmd+S saves');
  m.setAutosave(true); await c.tick(0);
  assert.equal(s.calls.length, 1);
  s.last().resolve({ rev: 'r1' }); await flushMicro();
  m.setAutosave(false);
  type('y'); await c.tick(SAVE.delay * 3);
  assert.equal(s.calls.length, 1);
  m.flush();
  assert.equal(s.calls.length, 2);
});

test('creating: base "" and a refusal that the file exists is a conflict of its own', async () => {
  const c = clock(), s = server();
  const m = new SaveMachine({ put: s.put, text: () => 'new', base: '', timers: c.timers });
  m.edited(); m.flush();
  assert.equal(s.last().base, '');
  s.last().resolve({ conflict: 'exists', rev: 'rX' }); await flushMicro();
  assert.equal(m.state, 'conflict');
  assert.equal(saveWords(m).text, 'Created elsewhere too');
});

test('dispose ends the timers and lets every flush go', async () => {
  const { c, m, type } = setup();
  type('x');
  const p = m.flush();
  m.dispose();
  assert.equal(await p, 'saving');
  assert.equal(c.pending(), 0);
});

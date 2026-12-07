// hack/import-model-canonical.test.mjs — sources as Go names modules (D297):
// web/import-canonical.js canonicalSource against the table the Go rule is
// held to (internal/gitsrc/testdata/canonical.json; canonical_test.go
// proves Parse reads every short form as it reads what was typed), the line
// the field says it with, the caret, the look-up that shapes the field on a
// paste at once and when typing pauses; and the quiet line of a repository
// that moved.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as M from '../web/import-model.js';
import { NOW, item, resolveFolder } from './import-fixtures.mjs';

const { vectors } = JSON.parse(readFileSync(new URL('../internal/gitsrc/testdata/canonical.json', import.meta.url), 'utf8'));

test('the short form is the server\'s, for every row of the shared table', () => {
  assert.ok(vectors.length >= 40);
  for (const v of vectors) {
    assert.equal(M.canonicalSource(v.in), v.out, `${JSON.stringify(v.in)}${v.why ? ` (left alone: ${v.why})` : ''}`);
    // a short form is one: shown again, it stays
    assert.equal(M.canonicalSource(v.out), v.out, `${JSON.stringify(v.out)} is a fixed point`);
  }
});

test('the short form: what it leaves alone', () => {
  for (const t of ['', '   ', 'github.com', 'acme/tiles', 'https://github.com/acme/tiles x', 'https://github.com/a\u200bcme/tiles',
    '-https://github.com/acme/tiles', '~/src/tiles', 'C:\\src\\tiles', './tiles', 'fd::3', 'https://github.com:x/acme/tiles',
    'https://github.com/acme/tiles.git@../x', 'https://github.com/acme/tiles.git/%2e%2e/x', 'https://github.com/acme/-tiles.git',
    'https://example.org/x/.git', 'git+ssh://example.org/x.git', `https://example.org/${'a/'.repeat(1100)}x.git`]) {
    assert.equal(M.canonicalSource(t), t, JSON.stringify(t));
  }
  assert.equal(M.canonicalSource(null), '');
});

test('the line under the field, and the way back for git://', () => {
  assert.equal(M.shortLine('https://github.com/acme/tiles.git', 'github.com/acme/tiles').text, 'Shown the short way: github.com/acme/tiles');
  assert.equal(M.shortLine('https://github.com/acme/tiles.git', 'github.com/acme/tiles').keep, undefined);
  const g = M.shortLine('git://example.org/x/repo.git', 'example.org/x/repo.git');
  assert.equal(g.text, 'Shown the short way, fetched over https: example.org/x/repo.git');
  assert.equal(g.keep, 'Keep git://');
  assert.equal(M.shortLine('github.com/a/b', 'github.com/a/b'), null);
  for (const v of vectors) assert.ok(!/·/.test(M.shortLine(v.in, v.out)?.text || ''));
});

test('the caret: at the end when it was there, else where it was, less the scheme that went', () => {
  const b = 'https://github.com/acme/tiles.git', a = 'github.com/acme/tiles';
  assert.equal(M.caretAfter(b, a, b.length), a.length);
  assert.equal(M.caretAfter(b, a, 8 + 6), 6); // after "github"
  assert.equal(M.caretAfter(b, a, 3), 0); // inside the scheme
  assert.equal(M.caretAfter(b, a, undefined), a.length);
  assert.equal(M.caretAfter(`  ${b}`, a, 2 + 8 + 10), 10);
  assert.equal(M.caretAfter('github.com/acme/tiles/', 'github.com/acme/tiles', 5), 5);
});

// timers a test drives by hand
function clock() {
  let t = 0, id = 0;
  const q = new Map();
  return {
    now: () => t,
    timers: { setTimeout: (f, ms) => { q.set(++id, { f, at: t + ms }); return id; }, clearTimeout: (i) => q.delete(i) },
    async run(ms) {
      t += ms;
      for (const [i, e] of [...q].sort((x, y) => x[1].at - y[1].at)) if (e.at <= t && q.has(i)) { q.delete(i); e.f(); }
      await new Promise((r) => setImmediate(r));
    },
  };
}

test('the look-up shapes the field: at once on a paste, after the pause when typed, and asks for what the field shows', async () => {
  const c = clock(), asked = [], shaped = [];
  const lk = new M.Lookup({
    timers: c.timers, now: c.now,
    get: async (t) => { asked.push(t); return { status: 200, body: { tile: { title: 'x' }, source: { spec: t } } }; },
    onState: () => {},
    shape: (t) => { shaped.push(t); return M.canonicalSource(t); },
  });
  lk.input('https://github.com/acme/tiles.git', { paste: true });
  assert.deepEqual(shaped, ['https://github.com/acme/tiles.git'], 'a paste is shaped before anything waits');
  await c.run(0);
  assert.deepEqual(asked, ['github.com/acme/tiles']);
  lk.input('https://codeberg.org/acme/x.git/cal');
  assert.equal(shaped.length, 1, 'typing isn\'t shaped per keystroke');
  await c.run(700);
  assert.deepEqual(shaped.slice(1), ['https://codeberg.org/acme/x.git/cal']);
  assert.deepEqual(asked.slice(1), ['codeberg.org/acme/x/cal']);
  // a shape that answers nothing leaves the text as typed
  const lk2 = new M.Lookup({ timers: c.timers, now: c.now, get: async (t) => { asked.push(t); return { status: 404, body: {} }; }, onState: () => {}, shape: () => '' });
  lk2.input('github.com/a/b', { paste: true });
  await c.run(0);
  assert.equal(asked.at(-1), 'github.com/a/b');
});

test('a repository that moved: one line under the found card\'s Repository, the Source section\'s box (hack/import-moved.test.mjs)', () => {
  // a look-up whose typed address redirects answers where the repository is, and what was typed
  const src = { ...resolveFolder().source, spec: 'github.com/acme/tiles-2/calendar', url: 'https://github.com/acme/tiles-2' };
  const card = M.foundView(resolveFolder({ source: src, movedFrom: 'github.com/acme/tiles/calendar' }));
  assert.equal(M.plain(card.rows[0].parts), 'github.com/acme/tiles-2');
  assert.equal(M.plain(card.rows[0].sub), 'github.com/acme/tiles/calendar answers at github.com/acme/tiles-2/calendar now.');
  assert.deepEqual(card.rows[0].sub[2], { mono: 'github.com/acme/tiles-2/calendar' });
  assert.equal(M.foundView(resolveFolder()).rows[0].sub, undefined);
  // an imported tile's address that redirects: the box, and nothing under Repository
  const moved = item({ state: { moved: { to: 'github.com/acme/tiles-2/calendar', url: 'https://github.com/acme/tiles-2', since: '2026-12-07T10:00:00Z', from: 'https://github.com/acme/tiles' } } });
  const v = M.sourceView(moved, { now: NOW });
  assert.equal(v.kind, 'moved');
  assert.equal(v.rows.find((r) => r.id === 'repo').sub, undefined);
  assert.equal(M.plain(v.box.parts), 'github.com/acme/tiles/calendar answers at github.com/acme/tiles-2/calendar now. Updates wait until you follow it there.');
  // the old fields are gone: an answer that still carries one says nothing of it
  assert.equal(M.sourceView(item({ movedTo: 'https://github.com/acme/tiles-2' }), { now: NOW }).rows.find((r) => r.id === 'repo').sub, undefined);
  for (const p of [card.rows[0].sub, v.box.parts]) assert.ok(!/·/.test(M.plain(p)));
});

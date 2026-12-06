// hack/code-buffers.test.mjs — web/code-buffers.js, the open files of a tile
// window as the assistant sees them (D286), run by `make js-test`: one
// registry per component, read() of an open file (unsaved text, the
// proposal applied) and of one that isn't (absent, binary, truncated), a
// proposal for a file with no editor waiting for its tab and handed over
// when it opens, a second proposal replacing the first, the window's hold
// letting a closed tab's file go, the inline provider.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Buffers, buffersFor, setInlineProvider, inlineProvider } from '../web/code-buffers.js';

// a fake editor's adapter
function adapter(path, text, { rev = 'r1', views = 1 } = {}) {
  const a = {
    path, views, text: () => text, rev: () => rev, released: 0, proposals: [],
    pendingText: null,
    info: () => ({ dirty: text !== 'saved', pending: a.pendingText != null }),
    cursorInfo: () => ({ selection: { from: 0, to: 2, text: text.slice(0, 2) }, cursor: { offset: 2, line: 1, col: 3 } }),
    propose: (content, label) => { a.pendingText = content; a.proposals.push(label); return Promise.resolve({ accepted: 'all' }); },
    proposedText: () => a.pendingText ?? text,
    release: () => { a.released++; },
  };
  return a;
}

// a fake server for GET /api/xbin/code/file
function server(files) {
  const asked = [];
  const f = async (url) => {
    asked.push(url);
    const u = new URL(url, 'http://x');
    const file = u.searchParams.get('file');
    const v = files[file];
    if (v === undefined) return { ok: false, status: 404, json: async () => ({ error: 'not found' }) };
    if (v === 403) return { ok: false, status: 403, json: async () => ({ error: 'no code access' }) };
    return { ok: true, status: 200, json: async () => v };
  };
  f.asked = asked;
  return f;
}

test('one registry per component on the page', () => {
  assert.equal(buffersFor('apps/a'), buffersFor('apps/a'));
  assert.notEqual(buffersFor('apps/a'), buffersFor('apps/b'));
});

test('read: an open file is its text, unsaved edits and all; with proposed, its proposal applied', async () => {
  const b = new Buffers('apps/x', { fetch: server({}) });
  const a = adapter('main.go', 'package main // typed');
  const opened = [];
  b.setOpener((p) => opened.push(p));
  b.attach(a);
  assert.deepEqual(await b.read('main.go'), { content: 'package main // typed', rev: 'r1' });
  await b.propose('main.go', 'package main\n');
  assert.deepEqual(await b.read('main.go', { proposed: true }), { content: 'package main\n', rev: 'r1' });
  assert.deepEqual(opened, ['main.go'], 'its tab comes forward');
  assert.deepEqual(b.open(), [{ path: 'main.go', dirty: true, pending: true }]);
});

test('read: a file with no editor comes from the server; missing, binary and large say so', async () => {
  const f = server({ 'a.txt': { path: 'a.txt', content: 'hi', rev: 'abc' }, 'b.bin': { path: 'b.bin', binary: true, size: 9 }, 'c.log': { path: 'c.log', truncated: true, size: 900000 }, 'no.txt': 403 });
  const b = new Buffers('apps/x y', { fetch: f });
  assert.deepEqual(await b.read('a.txt'), { content: 'hi', rev: 'abc' });
  assert.match(f.asked[0], /component=apps%2Fx%20y&file=a.txt$/);
  assert.deepEqual(await b.read('gone.txt'), { absent: true });
  assert.deepEqual(await b.read('b.bin'), { binary: true, size: 9 });
  assert.deepEqual(await b.read('c.log'), { truncated: true, size: 900000 });
  await assert.rejects(b.read('no.txt'), /no code access/);
});

test('a proposal for a file with no editor opens its tab and waits; the editor takes it when it opens', async () => {
  const b = new Buffers('apps/x', { fetch: server({ 'new.go': undefined }) });
  const opened = [];
  b.setOpener((p) => opened.push(p));
  let changes = 0;
  const off = b.on('change', () => changes++);
  const p = b.propose('/new.go', 'package x\n', { label: 'add x' });
  assert.deepEqual(opened, ['new.go'], 'the tab is asked for (a leading slash dropped)');
  assert.ok(b.waiting('new.go'));
  assert.deepEqual(b.open(), [{ path: 'new.go', dirty: false, pending: true }]);
  assert.deepEqual(await b.read('new.go', { proposed: true }), { content: 'package x\n', rev: '' }, 'a new file, proposed');
  assert.deepEqual(await b.read('new.go'), { absent: true });
  const a = adapter('new.go', '');
  b.attach(a);
  assert.deepEqual(a.proposals, ['add x'], 'handed to the editor');
  assert.deepEqual(await p, { accepted: 'all' });
  assert.ok(!b.waiting('new.go'));
  assert.ok(changes >= 2);
  off();
});

test('a second proposal for a waiting file replaces the first', async () => {
  const b = new Buffers('apps/x', { fetch: server({}) });
  const p1 = b.propose('a.go', 'one');
  const p2 = b.propose('a.go', 'two');
  assert.deepEqual(await p1, { accepted: 'none', replaced: true });
  const a = adapter('a.go', '');
  b.attach(a);
  assert.equal(a.pendingText, 'two');
  assert.deepEqual(await p2, { accepted: 'all' });
});

test('active is the file last focused, with its selection and cursor; detach forgets it', () => {
  const b = new Buffers('apps/x', { fetch: server({}) });
  assert.equal(b.active(), null);
  const off = b.attach(adapter('a.go', 'abcdef'));
  b.attach(adapter('b.go', 'zz'));
  b.focused('a.go');
  assert.deepEqual(b.active(), { path: 'a.go', selection: { from: 0, to: 2, text: 'ab' }, cursor: { offset: 2, line: 1, col: 3 } });
  off();
  assert.equal(b.active(), null);
  assert.deepEqual(b.open().map((x) => x.path), ['b.go']);
});

test('the window\'s hold lets a closed tab\'s file go once no view shows it', () => {
  const b = new Buffers('apps/x', { fetch: server({}) });
  const shown = adapter('a.go', 'x', { views: 1 }), bg = adapter('b.go', 'x', { views: 0 }), kept = adapter('c.go', 'x', { views: 0 });
  b.attach(shown); b.attach(bg); b.attach(kept);
  b.hold(['c.go']);
  assert.deepEqual([shown.released, bg.released, kept.released], [0, 1, 0]);
  assert.ok(b.held('c.go') && !b.held('a.go'));
});

test('bad proposals are refused', async () => {
  const b = new Buffers('apps/x', { fetch: server({}) });
  await assert.rejects(b.propose('', 'x'), /no path/);
  await assert.rejects(b.propose('a', null), /not text/);
  assert.throws(() => b.on('nope', () => {}), /no event/);
});

test('the inline provider is one per page; every registry hears it change', () => {
  const b = buffersFor('apps/inline');
  let n = 0;
  const off = b.on('change', () => n++);
  const fn = async function* () { yield 'x'; };
  setInlineProvider(fn);
  assert.equal(inlineProvider(), fn);
  setInlineProvider(null);
  assert.equal(inlineProvider(), null);
  assert.equal(n, 2);
  off();
});

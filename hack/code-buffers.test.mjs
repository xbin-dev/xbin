// hack/code-buffers.test.mjs — web/code-buffers.js, the open files of a tile
// window as the assistant sees them (D286), run by `make js-test`: one
// registry per component, read() of an open file (unsaved text, the
// proposal applied) and of one that isn't (absent, binary, truncated), a
// proposal for a file with no editor waiting for its tab and handed over
// when it opens, a second proposal replacing the first, the window's hold
// letting a closed tab's file go (and a proposal still waiting for it), a
// proposal the file can't take refused before anything is staged (`staged`),
// the inline provider.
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

// a fake server for GET /api/xbin/code/file (and /code/tree: {writable: tree})
function server(files, { tree = true } = {}) {
  const asked = [];
  const f = async (url) => {
    asked.push(url);
    const u = new URL(url, 'http://x');
    if (u.pathname.endsWith('/code/tree')) return { ok: true, status: 200, json: async () => ({ files: [], writable: tree }) };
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
  await p.staged;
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
  b.setOpener(() => true);
  const p1 = b.propose('a.go', 'one');
  await p1.staged;
  const p2 = b.propose('a.go', 'two');
  await p2.staged;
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
  await assert.rejects(b.propose('a', null).staged, /not text/);
  assert.throws(() => b.on('nope', () => {}), /no event/);
});

test('a proposal the file can\'t take is refused before anything is staged, in words', async () => {
  const f = server({ 'ro.go': { path: 'ro.go', content: 'x', rev: 'r', writable: false }, 'b.bin': { path: 'b.bin', binary: true, size: 9 },
    'big.log': { path: 'big.log', truncated: true, size: 900000 }, 'ok.go': { path: 'ok.go', content: 'x', rev: 'r', writable: true } });
  const b = new Buffers('apps/x', { fetch: f });
  await assert.rejects(b.propose('ok.go', 'y').staged, /no editor is open for apps\/x/, 'no window: nothing to show it in');
  const opened = [];
  b.setOpener((p) => { opened.push(p); return true; });
  const ro = b.propose('ro.go', 'y');
  await assert.rejects(ro.staged, /ro\.go is read-only for you: changing this tile's files needs terminal level on the tile/);
  await assert.rejects(ro, /read-only/, 'the decision rejects too');
  await assert.rejects(b.propose('b.bin', 'y').staged, /binary/);
  await assert.rejects(b.propose('big.log', 'y').staged, /over 512 KiB/);
  assert.deepEqual(opened, [], 'no tab opened for a refused proposal');
  assert.deepEqual(b.open(), [], 'nothing waits');
  // a new file: the tree says whether this person may write the tile
  const nb = new Buffers('apps/y', { fetch: server({}, { tree: false }) });
  nb.setOpener(() => true);
  await assert.rejects(nb.propose('new.go', 'x').staged, /new\.go can't be made: you may not change this tile's files/);
  // an open file: its editor refuses at once (a read-only buffer), within the stage
  const a = adapter('ed.go', 'x');
  a.propose = () => Promise.reject(new Error('ed.go is read-only for you'));
  b.attach(a);
  await assert.rejects(b.propose('ed.go', 'y').staged, /read-only/);
  // and takes it: staged resolves while the decision waits for the person
  const ok = b.propose('ok.go', 'y');
  await ok.staged;
  assert.ok(b.waiting('ok.go') && opened.includes('ok.go'));
  // the window says it couldn't open the tab: refused, nothing left waiting
  const full = new Buffers('apps/z', { fetch: f });
  full.setOpener(() => false);
  await assert.rejects(full.propose('ok.go', 'y').staged, /no room for another tab/);
  assert.ok(!full.waiting('ok.go'));
});

test('a proposal still waiting when its tab closes resolves closed', async () => {
  const b = new Buffers('apps/x', { fetch: server({}) });
  b.setOpener(() => true);
  const p = b.propose('gone.go', 'x');
  await p.staged;
  b.hold(['gone.go']);
  assert.ok(b.waiting('gone.go'), 'its tab is there: it waits');
  b.hold([]);
  assert.deepEqual(await p, { accepted: 'none', closed: true });
  assert.ok(!b.waiting('gone.go'));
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

test('a new file where the tile\'s files can\'t be read: refused, nothing staged', async () => {
  for (const [tree, want] of [
    [{ ok: false, status: 500, json: async () => ({ error: 'the disk is gone' }) }, /the disk is gone/],
    [{ ok: false, status: 403, json: async () => { throw new Error('no JSON'); } }, /no code access for apps\/x/],
    [{ ok: true, status: 200, json: async () => { throw new Error('no JSON'); } }, /error 200/],
  ]) {
    const missing = server({});
    const b = new Buffers('apps/x', { fetch: async (url) => (url.includes('/code/tree') ? tree : missing(url)) });
    const opened = [];
    b.setOpener((p) => opened.push(p));
    await assert.rejects(b.propose('new.go', 'x').staged, want);
    assert.ok(!b.waiting('new.go') && !opened.length);
  }
  // an xbind whose tree doesn't say writable: as before
  const old = new Buffers('apps/x', { fetch: server({}, { tree: undefined }) });
  old.setOpener(() => true);
  await old.propose('new.go', 'x').staged;
  assert.ok(old.waiting('new.go'));
});

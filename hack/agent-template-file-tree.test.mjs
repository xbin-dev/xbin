// hack/agent-template-file-tree.test.mjs — a conversation's files as a tree
// (builtin-templates/agent/model/file-tree.js), for the web's panel and the
// app's screen.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { fileTree, hasDirs, toggled, MANY, FEW } from '../builtin-templates/agent/model/file-tree.js';

const files = (...paths) => paths.map((path, i) => ({ path, bytes: i + 1 }));
const say = (rows) => rows.map((r) => `${'  '.repeat(r.depth)}${r.dir ? `${r.open ? 'v' : '>'} ${r.name} (${r.files.length})` : r.name}`).join('\n');

test('directories first, by name, numbers as numbers', () => {
  assert.equal(say(fileTree(files('notes.md', 'src/b.js', 'src/a.js', 'src/lib/x.js', 'day 10.txt', 'day 9.txt', 'Assets/logo.png'))), [
    'v Assets (1)', '  logo.png', 'v src (3)', '  v lib (1)', '    x.js', '  a.js', '  b.js', 'day 9.txt', 'day 10.txt', 'notes.md'].join('\n'));
});

test('a chain of single directories is one row; its path is whole', () => {
  const rows = fileTree(files('reports/2026/q3/a.md', 'reports/2026/q3/b.md', 'x/y/1.md', 'x/2.md'));
  assert.equal(say(rows), ['v reports/2026/q3 (2)', '  a.md', '  b.md', 'v x (2)', '  v y (1)', '    1.md', '  2.md'].join('\n'));
  assert.deepEqual(rows.filter((r) => r.dir).map((r) => r.dir), ['reports/2026/q3/', 'x/', 'x/y/']);
  assert.deepEqual([rows[0].files, rows[0].bytes], [['reports/2026/q3/a.md', 'reports/2026/q3/b.md'], 3]);
});

test('closed and opened by the reader, kept as the list changes', () => {
  let s = { shut: new Set(), open: new Set() };
  const list = files('src/a.js', 'src/lib/x.js', 'n.md');
  s = toggled(s, fileTree(list, s)[0]);
  assert.equal(say(fileTree(list, s)), '> src (2)\nn.md');
  assert.equal(say(fileTree([...list, { path: 'src/new.js' }], s)), '> src (3)\nn.md');
  s = toggled(s, fileTree(list, s)[0]);
  assert.equal(say(fileTree(list, s)), 'v src (2)\n  v lib (1)\n    x.js\n  a.js\nn.md');
});

test('many files: a large directory starts closed, a small one open, and what the reader did counts', () => {
  const list = files(...Array.from({ length: MANY }, (_, i) => `data/${i}.csv`), ...Array.from({ length: FEW }, (_, i) => `docs/${i}.md`));
  const rows = fileTree(list);
  assert.deepEqual(rows.filter((r) => r.dir).map((r) => [r.dir, r.open]), [['data/', false], ['docs/', true]]);
  assert.equal(fileTree(list, toggled({ shut: new Set(), open: new Set() }, rows[0])).length, MANY + FEW + 2);
});

test('odd paths and none: nothing is lost', () => {
  assert.deepEqual(fileTree(null), []);
  const list = files('/etc/x', 'a//b.txt', 'c/', 'é.md', 'constructor/__proto__/z');
  assert.deepEqual(fileTree(list).filter((r) => r.file).map((r) => r.file.path).sort(), list.map((f) => f.path).sort());
  assert.equal(hasDirs(files('a', 'b')), false);
  assert.equal(hasDirs(list), true);
});

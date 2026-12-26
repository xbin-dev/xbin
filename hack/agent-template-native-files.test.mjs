// hack/agent-template-native-files.test.mjs — the agent template's files in
// the app: the tree and what picks, searches and filters it (model/files.js),
// a folder of pictures, deleting with Undo, one file read, written, saved
// over and against a change that came meanwhile, its versions
// (model/patch.js), memory edited in place, and one tool call taken apart
// (model/call.js). Rendered in node against the fake backend, as
// hack/agent-template-native.test.mjs does. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { runNative } from './xbn/node.mjs';
import { TODAY, PHONE, OLD } from './agent-template-native-caps.mjs';

registerHooks({ resolve: (spec, ctx, next) => (spec.startsWith('/vendor/') ? { url: new URL('../web/' + spec.slice(8), import.meta.url).href, shortCircuit: true } : next(spec, ctx)) });
const F = await import('../builtin-templates/agent/model/files.js');
const P = await import('../builtin-templates/agent/model/patch.js');
const C = await import('../builtin-templates/agent/model/call.js');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 11, 26, 12), now = NOW / 1000;
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };
const f = (path, bytes = 640, extra = {}) => ({ path, bytes, version: 1, updated: now - 60, ...extra });
const png = (path, extra = {}) => f(path, 90000, { mime: 'image/png', binary: true, w: 1600, h: 900, sha256: 'ab12cd34ef56aa', ...extra });
const FILES = [f('notes.md'), f('reports/2026/q3.html', 18432, { mime: 'text/html', version: 4 }), f('reports/2026/q3.xlsx', 41000, { mime: 'application/vnd.ms-excel', binary: true })];
const seed = ({ files = FILES, routes = [], view = {} } = {}) => ({ me: ME, runs: [{ id: 1, title: 'plan the quarter', status: 'idle', activityMs: NOW, readMs: NOW }],
  views: { 1: { access: 'owner', run: { id: 1, title: 'plan the quarter', status: 'idle', parentId: 0, rootId: 1 }, files, memory: {}, ...view } },
  routes: [['GET', '/runs/1/files$', files], ['PUT', '/prefs/files-flat$', {}], ['GET', '/prefs/files-flat$', false], ['DELETE', '/runs/1/file\\?.*undo=1$', { ok: 'true', undo: 'u1' }], ['POST', '/runs/1/file/restore$', { path: 'x', version: 1 }], ...routes] });
async function run(s, steps, { caps = TODAY, nav = ['files'], calls } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed: s, ...(calls ? { calls } : {}) }, steps: [{ wait: 20 }, ...steps],
    state: { hash: 'c=1', nav: [{ kind: 'chat', run: 1 }, ...nav.map((k) => (typeof k === 'string' ? { kind: k, run: 1 } : { run: 1, ...k }))] } });
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.sent = ((r.extra && r.extra.calls) || []).filter((c) => c.method !== 'GET' && !/\/runs\/1\/read$/.test(c.url)).map((c) => [c.method, decodeURIComponent(c.url.replace(/^.*?\/runs\/1/, '')), c.body ? JSON.parse(c.body) : null]);
  r.did = (what) => r.messages.filter((m) => m.op === 'call' && m.what === what).map((m) => m.args);
  return r;
}
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v)) && (q.has == null || JSON.stringify(n.p || {}).includes(q.has));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const top = (tree) => { const n = find(tree, { t: 'nav' }); return n.c[n.c.length - 1]; };
const rows = (tree) => all(top(tree), { t: 'row' }).map((x) => x.p);
const button = (label, more = {}) => ({ tap: { t: 'button', p: { label }, ...more } });
const DIR = { t: 'row', p: { title: 'reports/2026' } };

// --- the rules ------------------------------------------------------------------------------------

test('what a file is, the filters, a search, the rows of a folder of pictures', () => {
  assert.deepEqual(['a.PNG', 'x/y.tsx', 'r.htm', 'n.txt', 'd.csv', 'p.pdf', 'v.mov', 's.m4a', 'Makefile'].map((path) => F.kindOf({ path })), ['picture', 'code', 'page', 'writing', 'table', 'document', 'film', 'sound', 'writing']);
  assert.equal(F.kindOf({ path: 'blob', binary: true }), 'file');
  assert.equal(F.kindOf({ path: 'x.png', mime: 'image/svg+xml' }), 'code', 'an SVG is source, never drawn');
  const some = [png('s/1.png'), png('s/10.png'), png('s/2.png'), f('a/b.go'), f('a/c.go'), f('z.md'), f('y.md'), f('orders.csv')];
  assert.deepEqual(F.filtersOf(some).map((x) => [x.value, x.n]), [['pictures', 3], ['documents', 3], ['code', 2]]);
  assert.deepEqual([F.filtersOf(some.slice(0, 7)).length, F.filtersOf(some.slice(0, 3)).length], [0, 0], 'none while there is nothing to lose');
  assert.deepEqual(F.hits([f('orders/x.md'), f('a/orders.csv'), f('b.md')], 'ORDERS').map((x) => x.path), ['a/orders.csv', 'orders/x.md'], 'its own name first');
  assert.deepEqual(F.hits([f('a/q3 report.md'), f('a/q2.md')], 'a q3').map((x) => x.path), ['a/q3 report.md'], 'every word');
  const names = (o) => F.filesRows(some, o).rows.map((r) => (r.grid ? `${r.name}: ${r.grid.map((x) => x.path).join(' ')}` : r.name));
  assert.deepEqual(names({ grids: true }), ['a', 'b.go', 'c.go', 's: s/1.png s/2.png s/10.png', 'orders.csv', 'y.md', 'z.md'], 'pictures alone, by their number');
  assert.deepEqual(names({}).slice(0, 6), ['a', 'b.go', 'c.go', 's', '1.png', '2.png'], 'without grids: rows');
  assert.deepEqual(F.filesRows(some, { filter: 'code' }).rows.map((r) => [r.name, r.where]), [['b.go', 'a'], ['c.go', 'a']]);
  assert.equal(F.filesRows([...some, f('s/read.me')], { grids: true }).rows.some((r) => r.grid), false, 'a folder of other things too is rows');
});

test('the Tab key: what the file\'s own lines are indented by, else what files of its name are', () => {
  assert.deepEqual([F.indentOf('a:\n  - b\n    - c'), F.indentOf('if x:\n    y\n        z', 'a.js'), F.indentOf('{\n\ta\n  b'), F.indentOf('/*\n * a\n */\n')], ['  ', '    ', '\t', '  '], 'a comment\'s star is no indent');
  assert.deepEqual(['main.go', 'x/Makefile', 'a.py', 'a.mjs', ''].map((n) => F.indentOf('', n)), ['\t', '\t', '    ', '  ', '  ']);
});

test('a new file\'s path; a table; who wrote a version', () => {
  const has = [f('a.md')];
  assert.deepEqual(['', ' ./b.md ', 'a.md', 'a b.md', '/x', 'a/../b', 'x'.repeat(129)].map((p) => F.pathProblem(p, has)),
    ['', '', 'There is one already', 'Letters, digits, . _ - and / only', 'Letters, digits, . _ - and / only', 'Letters, digits, . _ - and / only', 'At most 128 characters']);
  const t = F.tableOf('id,name,"to,tal"\n1,"A | ""B""\nC",12.50\n2,D,-3\n', 'x.csv');
  assert.deepEqual(t, { source: '| id | name | to,tal |\n| ---: | --- | ---: |\n| 1 | A \\| "B" C | 12.50 |\n| 2 | D | -3 |', rows: 2, cut: false });
  assert.equal(F.tableOf('just a line of words'), null);
  assert.equal(F.tableOf(`a;b\n${'1;2\n'.repeat(500)}`).cut, true);
  assert.deepEqual([{ kind: 'person', by: 'admin' }, { kind: 'person', by: 'bob' }, { kind: 'tool', tool: 'file_write' }, { kind: 'sandbox', box: 'api' }, null].map((s) => F.whoWrote(s, 'admin')), ['You', 'bob', 'The agent', 'From the sandbox api', '']);
  assert.deepEqual([F.meanwhile({ base: 3 }, { version: 3 }), F.meanwhile({ base: 3 }, { version: 5 }), F.meanwhile({ base: 3 }, null), F.meanwhile({ base: 0 }, null)], [null, { version: 5, gone: false }, { version: 0, gone: true }, null]);
});

test('a diff of two texts: hunks with three lines around each change, whole and in order', () => {
  const a = Array.from({ length: 30 }, (_, i) => `line ${i + 1}`), b = [...a];
  b[4] = 'five'; b.splice(20, 1); b.push('more');
  const { patch, add, del } = P.patchOf(a.join('\n'), b.join('\n'));
  assert.deepEqual([add, del], [2, 2]);
  assert.deepEqual(patch.split('\n').filter((l) => l.startsWith('@@')), ['@@ -2,7 +2,7 @@', '@@ -18,7 +18,6 @@', '@@ -28,3 +27,4 @@']);
  // the patch applied to the one is the other
  const out = []; let at = 0;
  for (const l of patch.trimEnd().split('\n')) {
    const h = /^@@ -(\d+)/.exec(l);
    if (h) { while (at < +h[1] - 1) out.push(a[at++]); } else if (l[0] === '+') out.push(l.slice(1)); else { assert.equal(a[at], l.slice(1)); if (l[0] === ' ') out.push(a[at]); at++; }
  }
  while (at < a.length) out.push(a[at++]);
  assert.deepEqual(out, b);
  assert.deepEqual(P.patchOf('x\n', 'x\n'), { patch: '', add: 0, del: 0 });
  assert.deepEqual([P.patchOf('', 'x\ny').patch, P.patchOf('x', '').patch], ['@@ -0,0 +1,2 @@\n+x\n+y\n', '@@ -1,1 +0,0 @@\n-x\n']);
  const big = (n, w) => Array.from({ length: n }, (_, i) => `${w}${i}`).join('\n');
  const t = performance.now();
  assert.equal(P.patchOf(big(3000, 'a'), big(3000, 'b')).add, 3000);
  assert.ok(performance.now() - t < 2000, 'two texts with nothing in common don\'t build a table of all of it');
});

// --- the screen ---------------------------------------------------------------------------------------

test('Files: the tree, each with when and how much; a folder folds; no ⋯ on a row; a swipe shares, the other deletes with Undo', async () => {
  const r = await run(seed(), [{ snapshot: 'open' }, { tap: DIR }, { snapshot: 'shut' }, button('Share as zip', { in: DIR }), button('Delete', { in: DIR }), { wait: 20 }, { snapshot: 'gone' }, { undo: true }, { wait: 20 }]);
  assert.deepEqual(rows(r.snapshots.open).map((p) => [p.title, p.level, p.open, p.icon, p.subtitle, p.detailAt]), [['reports/2026', 0, true, 'folder', undefined, undefined],
    ['q3.html', 1, undefined, 'globe', '18 KB, version 4', (now - 60) * 1000], ['q3.xlsx', 1, undefined, 'doc', '40 KB', (now - 60) * 1000], ['notes.md', 0, undefined, 'doc', '640 B', (now - 60) * 1000]],
  'a directory that holds only another is one row with it, directories first');
  assert.deepEqual(rows(r.snapshots.shut).map((p) => [p.title, p.open, p.detail]), [['reports/2026', false, '2 files'], ['notes.md', undefined, undefined]]);
  for (const a of all(top(r.snapshots.open), { t: 'actions' })) assert.equal(a.p.menu, 'press');
  const swipes = all(find(r.snapshots.open, { t: 'row', p: { title: 'notes.md' } }), { t: 'actions' });
  assert.deepEqual(swipes.map((a) => [a.p.edge, a.p.full, a.c.filter((x) => x.t === 'button' && x.p.place !== 'menu').map((x) => x.p.label)]), [['leading', true, ['Share']], [undefined, true, ['Delete']]]);
  assert.equal(find(top(r.snapshots.open), { t: 'button', p: { label: 'Delete' } }).p.confirm, undefined, 'nothing asked: it can be taken back');
  assert.equal(find(top(r.snapshots.open), { t: 'section', in: { t: 'list' } }).p.footer, '3 files, 59 KB');
  assert.deepEqual(r.did('share'), [{ file: '/api/apps/agent/runs/1/zip?path=reports%2F2026%2Fq3.html&path=reports%2F2026%2Fq3.xlsx&name=run-1-files.zip' }]);
  assert.deepEqual(r.sent, [['DELETE', '/file?path=reports/2026/q3.html&undo=1', null], ['DELETE', '/file?path=reports/2026/q3.xlsx&undo=1', null], ['POST', '/file/restore', { undo: 'u1' }], ['POST', '/file/restore', { undo: 'u1' }]]);
  assert.deepEqual(r.did('toast').map((t) => t.text), ['Deleted 2 files']);
  assert.deepEqual([top(r.snapshots.open).p.subtitle, top(r.snapshots.open).p.searchPlaceholder], ['plan the quarter', 'Search files']);
});

test('Files: picking with the app\'s own circles: a folder is what it holds; Share as one zip and Delete at the foot', async () => {
  const list = { t: 'list', p: { selecting: true } };
  const r = await run(seed(), [
    button('Select'), { snapshot: 'none' },
    { event: [list, 'select', { keys: ['reports/2026/q3.html'] }] }, { snapshot: 'part' },
    { event: [list, 'select', { keys: ['reports/2026/q3.html', 'dir:reports/2026/'] }] }, { snapshot: 'whole' },
    { event: [list, 'select', { keys: ['reports/2026/q3.html', 'reports/2026/q3.xlsx'] }] }, { snapshot: 'off' },
    { event: [list, 'select', { keys: ['notes.md', 'reports/2026/q3.html'] }] },
    button('Share as zip'), button('All'), button('Share as zip'), button('Delete', { in: { t: 'screen', p: { title: '3 selected' } } }), { wait: 20 }, { snapshot: 'done' },
  ]);
  // (the app is told its own keys for the rows; what they end in is ours)
  const picked = (s) => { const p = find(top(r.snapshots[s]), { t: 'list' }).p; return { ...p, selected: p.selected.map((k) => /(dir:)?(reports|notes).*$/.exec(k)[0]) }; };
  assert.deepEqual([top(r.snapshots.none).p.title, picked('none').selecting, picked('none').selected], ['Select files', true, []]);
  const foot = find(top(r.snapshots.none), { t: 'toolbar', p: { place: 'bottom' } });
  assert.deepEqual(foot.c.map((b) => [b.p.label, b.p.disabled]), [['Share as zip', true], ['Delete', true]], 'nothing picked, nothing to do');
  assert.equal(all(top(r.snapshots.none), { t: 'actions' }).length, 0, 'a row\'s own actions step aside');
  assert.deepEqual(picked('part').selected, ['reports/2026/q3.html']);
  assert.deepEqual(picked('whole').selected, ['reports/2026/q3.html', 'reports/2026/q3.xlsx', 'dir:reports/2026/'], 'the folder takes what it holds');
  assert.equal(top(r.snapshots.whole).p.title, '2 selected');
  assert.deepEqual(picked('off').selected, [], 'and lets it go');
  assert.deepEqual(r.did('share').map((a) => a.file.split('/zip?')[1]), ['path=notes.md&path=reports%2F2026%2Fq3.html&name=run-1-files.zip', 'name=run-1-files.zip'], 'every file is the backend\'s all');
  assert.equal(r.sent.filter(([m]) => m === 'DELETE').length, 3);
  assert.equal(top(r.snapshots.done).p.title, 'Files');
});

test('Files in an app of before: boxes of its own, the actions over the list, a delete that asks, names stepped in', async () => {
  const R = { t: 'row', p: { title: '\u2003q3.html' } };
  const r = await run(seed({ routes: [] }), [{ snapshot: 'tree' }, button('Select'), { tap: { t: 'row', p: { title: 'notes.md' } } }, { tap: { t: 'row', p: { title: 'reports/2026' } } }, { snapshot: 'some' }, { tap: R }, { snapshot: 'two' }, button('Delete', { in: { t: 'screen', p: { title: '2 selected' } } }), { wait: 20 }], { caps: OLD });
  assert.deepEqual(rows(r.snapshots.tree).map((p) => [p.title, p.icon, p.detail]), [['reports/2026', 'expand', undefined], ['\u2003q3.html', 'globe', '18 KB'], ['\u2003q3.xlsx', 'doc', '40 KB'], ['notes.md', 'doc', '640 B']]);
  assert.deepEqual(rows(r.snapshots.some).map((p) => p.icon), ['check-square', 'check-square', 'check-square', 'check-square']);
  assert.deepEqual(rows(r.snapshots.two).map((p) => p.icon), ['minus-square', 'square', 'check-square', 'check-square']);
  assert.equal(find(top(r.snapshots.two), { t: 'toolbar', p: { place: 'bottom' } }), null);
  assert.deepEqual(find(top(r.snapshots.two), { t: 'button', p: { label: 'Delete' } }).p.confirm, { title: 'Delete 2 files?', label: 'Delete', destructive: true });
  assert.equal(r.sent.filter(([m]) => m === 'DELETE').length, 2);
});

test('Files: a search, a kind, pictures as a grid; one list is the person\'s pick', async () => {
  const many = [...FILES, png('shots/home.png'), png('shots/orders.png'), png('shots/error.png'), f('src/a.go'), f('src/b.go')], screen = { t: 'screen', p: { title: 'Files' } }, chips = { t: 'picker', p: { style: 'chips' } };
  const r = await run(seed({ files: many }), [{ snapshot: 'all' }, { event: [screen, 'search', { value: 'orders' }] }, { snapshot: 'found' }, { event: [screen, 'search', { value: 'zebra' }] }, { snapshot: 'none' }, button('Show all'),
    { event: [chips, 'change', { value: 'pictures' }] }, { snapshot: 'pictures' }, { event: [chips, 'change', { value: 'all' }] }, button('Show one list'), { wait: 10 }, { snapshot: 'flat' }, button('Select'), { snapshot: 'picking' }]);
  const folder = find(r.snapshots.all, { t: 'row', p: { title: 'shots' } });
  assert.deepEqual(find(folder, { t: 'files' }).p.files.map((x) => [x.name, x.low.replace(/^.*?\/runs\/1/, ''), x.src.replace(/^.*?\/runs\/1/, '')])[0], ['error.png', '/thumb?path=shots%2Ferror.png&v=1&sha=ab12cd34ef56&w=256&fmt=auto', '/raw?path=shots%2Ferror.png&v=1&sha=ab12cd34ef56'], 'small copies there, the picture when it is opened');
  assert.deepEqual(find(top(r.snapshots.all), chips).p.options.map((o) => [o.label, o.badge]), [['All', '8'], ['Pictures', '3'], ['Documents', '3'], ['Code', '2']]);
  assert.deepEqual(rows(r.snapshots.found).map((p) => [p.title, p.subtitle]), [['orders.png', 'shots, 88 KB']], 'where it is, once it is out of its folder');
  assert.equal(find(top(r.snapshots.none), { t: 'empty' }).p.title, 'No file is called that');
  assert.deepEqual([all(top(r.snapshots.pictures), { t: 'row' }).length, find(top(r.snapshots.pictures), { t: 'files' }).p.style], [0, 'grid']);
  assert.equal(rows(r.snapshots.flat).length, 8);
  assert.deepEqual(r.sent.filter(([m]) => m === 'PUT').map(([, , b]) => b), [true], 'kept for the next time');
  assert.equal(all(top(r.snapshots.picking), { t: 'files' }).length, 0, 'picking: every picture its own row');
});

test('Files: a picture\'s row shows it, small; every file beside it keeps the column, elsewhere none has one', async () => {
  const some = [f('n/c.md'), f('a/b.md'), png('a/shot.png'), png('a/old.webp', { mime: 'image/webp' })];
  const r = await run(seed({ files: some }), [{ snapshot: 'is' }]);
  const pic = Object.fromEntries(rows(r.snapshots.is).map((x) => [x.title, x.picture]));
  assert.deepEqual([pic.a, pic['b.md'], pic['c.md']], [undefined, {}, undefined]);
  assert.match(pic['shot.png'].src, /\/thumb\?.*w=128/, 'a copy, never the file');
  assert.ok(!pic['old.webp'].src || /\/thumb/.test(pic['old.webp'].src), 'one the backend makes no copy of keeps its icon');
  assert.ok(rows(r.snapshots.is).every((x) => x.icon), 'the icon stands where the picture can\'t');
  assert.ok(rows((await run(seed(), [])).tree).every((x) => x.picture === undefined));
});

test('opening one: words here, a page in the reader, the rest in the app\'s own viewer among its like', async () => {
  const some = [f('a.md'), f('big.log', 5e6, { mime: 'text/plain', binary: true }), png('p/1.png'), png('p/2.png'), f('p/x.pdf', 9000, { mime: 'application/pdf', binary: true }), f('r.html', 300, { mime: 'text/html' })];
  const open = (title) => [{ tap: { t: 'row', p: { title } } }, { wait: 10 }, { snapshot: title }, { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }];
  const s = seed({ files: some, routes: [['GET', '/runs/1/file\\?path=a.md$', { path: 'a.md', content: '# hi', version: 1 }], ['GET', '/runs/1/file\\?path=r.html$', { path: 'r.html', content: '<p>r</p>', version: 1 }]] });
  const r = await run(s, [...open('a.md'), ...open('r.html'), { tap: { t: 'row', p: { title: '2.png' } } }, { tap: { t: 'row', p: { title: 'big.log' } } }]);
  assert.equal(find(top(r.snapshots['a.md']), { t: 'markdown' }) != null, true, 'markdown as it reads');
  assert.ok(find(top(r.snapshots['r.html']), { t: 'canvas' }));
  const [pic, log] = r.did('preview');
  assert.deepEqual([pic.files.map((x) => x.name), pic.index], [['1.png', '2.png'], 1], 'pictures among pictures, at the one tapped');
  assert.deepEqual([log.files.map((x) => x.name), log.index], [['x.pdf', 'big.log'], 1], 'five megabytes of text: fetched by the app when it is opened, never through the view');
  assert.ok(!((r.extra || {}).calls || []).some((c) => /big\.log/.test(c.url)));
});

test('a conversation one may only read: opened and shared, nothing to change', async () => {
  const r = await run(seed({ view: { access: 'viewer' } }), [{ snapshot: 'open' }]);
  const labels = new Set(all(top(r.snapshots.open), { t: 'button' }).map((b) => b.p.label));
  for (const no of ['New file', 'Delete', 'Photos', 'Ask about it']) assert.ok(!labels.has(no), no);
  for (const yes of ['Select', 'Share', 'Copy its path']) assert.ok(labels.has(yes), yes);
});

test('a thousand files: shut folders, and no more rows than show', async () => {
  const files = Array.from({ length: 1000 }, (_, i) => f(`src/pkg${i % 40}/f${i}.go`));
  const r = await run(seed({ files }), [{ snapshot: 'open' }]);
  assert.ok(rows(r.snapshots.open).length <= 41, String(rows(r.snapshots.open).length));
  assert.ok(JSON.stringify(top(r.snapshots.open)).length < 60000, 'a small tree for the app to draw');
});

// --- one file ---------------------------------------------------------------------------------------------

const PLAN = [['GET', '/runs/1/file\\?path=notes.md$', { path: 'notes.md', content: 'one\ntwo\n', version: 3, bytes: 8, updated: now - 60, source: { kind: 'tool' } }]];
const FIELD = { t: 'field', p: { kind: 'multiline' } };
const type = (value) => ({ event: [FIELD, 'input', { value }] });

test('a file: read first; Edit has the caret; Save once something differs; saved, and it can be taken back', async () => {
  const r = await run(seed({ routes: [...PLAN, ['PUT', '/runs/1/file$', { path: 'notes.md', version: 4, bytes: 9 }]] }), [{ snapshot: 'read' }, button('Edit'), { snapshot: 'edit' }, type('one\ntwo!\n'), { snapshot: 'typed' }, type('one\ntwo\n'), { snapshot: 'same' }, type('one\ntwo!\n'),
    button('Save'), { wait: 20 }, { snapshot: 'saved' }, { undo: 'Saved' }, { wait: 20 }], { nav: ['files', { kind: 'file', path: 'notes.md' }] });
  assert.equal(find(top(r.snapshots.read), { t: 'markdown' }).p.tokens != null, true);
  assert.equal(find(top(r.snapshots.read), { t: 'field' }), null);
  const edit = find(top(r.snapshots.edit), FIELD).p;
  assert.deepEqual([edit.value, edit.plain, edit.maxLines, edit.caret, !!edit.focus, edit.format], ['one\ntwo\n', true, 0, 'start', true, 'markdown']);
  const off = (s) => find(top(r.snapshots[s]), { t: 'button', p: { label: 'Save' } }).p.disabled === true;
  assert.deepEqual([off('edit'), off('typed'), off('same')], [true, false, true]);
  assert.deepEqual(r.sent, [['PUT', '/file', { path: 'notes.md', content: 'one\ntwo!\n', version: 3 }], ['PUT', '/file', { path: 'notes.md', content: 'one\ntwo\n', version: 4 }]], 'the version it began from; Undo writes what was there');
  assert.ok(find(top(r.snapshots.saved), { t: 'button', p: { label: 'Edit' } }));
});

test('code is written in fixed-width type with the keys a phone hides; words are not', async () => {
  const seedOf = (path, text) => seed({ files: [f(path, text.length)], routes: [['GET', '/runs/1/file\\?', { path, version: 1, content: text, access: 'rw' }]] });
  const edit = [{ wait: 40 }, button('Edit'), { wait: 10 }];
  const go = await run(seedOf('main.go', 'func main() {\n\tprintln()\n}\n'), [...edit, button('Tab'), { snapshot: 'tab' }, button('('), { snapshot: 'pair' }], { nav: ['files', { kind: 'file', path: 'main.go' }] });
  const field = (t) => find(top(t), { t: 'field', p: { kind: 'multiline' } });
  assert.equal(field(go.tree).p.mono, true);
  assert.deepEqual([field(go.snapshots.tab).p.insert.text, field(go.snapshots.pair).p.insert.text, field(go.snapshots.pair).p.insert.after], ['\t', '(', ')']);
  assert.notEqual(field(go.snapshots.tab).p.insert.id, field(go.snapshots.pair).p.insert.id);
  assert.ok(all(field(go.tree), { t: 'button' }).every((b) => b.p.spoken || b.p.icon), 'each key is read out by its name');
  const md = await run(seedOf('plan.md', '# Plan\n'), edit, { nav: ['files', { kind: 'file', path: 'plan.md' }] });
  assert.deepEqual([!!field(md.tree).p.mono, all(field(md.tree), { t: 'button' }).map((b) => b.p.label)], [false, ['Add a file']]);
});

test('a file: what is typed is kept when one leaves, says so in the list, and is there again', async () => {
  const r = await run(seed({ routes: PLAN }), [button('Edit'), type('mine'), { event: [{ t: 'nav' }, 'pop', { depth: 3 }] }, { wait: 500 }, { snapshot: 'list' }, { tap: { t: 'row', p: { title: 'notes.md' } } }, { wait: 10 }, { snapshot: 'back' },
    button('Drop the changes'), { snapshot: 'dropped' }, { undo: true }, { snapshot: 'again' }], { nav: ['files', { kind: 'file', path: 'notes.md' }] });
  assert.deepEqual(find(r.snapshots.list, { t: 'row', p: { title: 'notes.md' } }).p.chips, [{ text: 'Not saved', tone: 'warn' }]);
  assert.equal(find(top(r.snapshots.back), FIELD).p.value, 'mine');
  assert.equal(find(top(r.snapshots.dropped), FIELD), null);
  assert.equal(find(top(r.snapshots.again), FIELD).p.value, 'mine');
  assert.deepEqual(r.sent, []);
});

test('a file written meanwhile: said with the three ways on, and neither side is lost', async () => {
  const later = [['PUT', '/runs/1/file$', { error: 'version conflict: you edited v3 but the file is now v5' }, 409], ['GET', '/runs/1/files$', FILES.map((x) => (x.path === 'notes.md' ? { ...x, version: 5 } : x))],
    ['GET', '/runs/1/file\\?path=notes.md&v=5$', { path: 'notes.md', content: 'one\ntheirs\n', version: 5 }]];
  const start = [button('Edit'), type('one\nmine\n'), button('Save'), { wait: 20 }, { snapshot: 'said' }];
  const r = await run(seed({ routes: [...PLAN, ...later] }), [...start, button('Compare'), { wait: 20 }, { snapshot: 'compare' }, { event: [{ t: 'nav' }, 'pop', { depth: 4 }] },
    { call: ['route', 'PUT', '/runs/1/file$', { path: 'notes.md', version: 6, bytes: 9 }] }, button('Keep mine'), { wait: 20 }, { snapshot: 'kept' }], { nav: ['files', { kind: 'file', path: 'notes.md' }] });
  const n = find(top(r.snapshots.said), { t: 'notice' });
  assert.deepEqual([n.p.title, n.c.map((b) => b.p.label)], ['Version 5 came while you were writing', ['Compare', 'Keep mine', 'Take it']]);
  assert.equal(find(top(r.snapshots.said), FIELD).p.value, 'one\nmine\n', 'what was typed stands');
  assert.equal(find(top(r.snapshots.compare), { t: 'diff' }).p.patch, '@@ -1,2 +1,2 @@\n one\n-theirs\n+mine\n');
  assert.deepEqual(r.sent.at(-1), ['PUT', '/file', { path: 'notes.md', content: 'one\nmine\n', version: 5 }], 'over what is there now, as asked');
  assert.equal(find(top(r.snapshots.kept), { t: 'notice' }), null);
  const t = await run(seed({ routes: [...PLAN, ...later] }), [...start, button('Take it'), { wait: 20 }, { snapshot: 'took' }, { undo: true }, { snapshot: 'mine' }], { nav: ['files', { kind: 'file', path: 'notes.md' }] });
  assert.equal(find(top(t.snapshots.took), FIELD), null);
  assert.equal(find(top(t.snapshots.mine), FIELD).p.value, 'one\nmine\n');
});

test('the agent writes the file on the screen: it reads the new one by itself; while somebody types, it is said instead', async () => {
  const wrote = { call: ['push', { type: 'message', run: 1, root: 1, data: { id: 50, runId: 1, seq: 50, role: 'tool', name: 'file_edit', toolCallId: 'x', content: 'edited notes.md', created: now } }] };
  const next = { call: ['route', 'GET', '/runs/1/files$', FILES.map((x) => (x.path === 'notes.md' ? { ...x, version: 4 } : x))] };
  const read = { call: ['route', 'GET', '/runs/1/file\\?path=notes.md$', { path: 'notes.md', content: 'three', version: 4, bytes: 5 }] };
  const view = { messages: [{ id: 1, runId: 1, seq: 1, role: 'user', content: 'go', created: now - 9 }] }, nav = ['files', { kind: 'file', path: 'notes.md' }];
  const r = await run(seed({ routes: PLAN, view }), [next, read, wrote, { wait: 400 }, { snapshot: 'read' }], { nav });
  assert.ok(JSON.stringify(top(r.snapshots.read)).includes('Version 4'));
  const e = await run(seed({ routes: PLAN, view }), [button('Edit'), type('mine'), next, read, wrote, { wait: 400 }, { snapshot: 'typing' }], { nav });
  assert.equal(find(top(e.snapshots.typing), { t: 'notice' }).p.title, 'Version 4 came while you were writing');
  assert.equal(find(top(e.snapshots.typing), FIELD).p.value, 'mine');
});

test('a new file: a name that can stand, said as it is typed; saved, it is that file', async () => {
  const name = (value) => ({ event: [{ t: 'field', p: { label: 'Name' } }, 'input', { value }] });
  const r = await run(seed({ routes: [['PUT', '/runs/1/file$', { path: 'a/new.md', version: 1, bytes: 2 }]] }), [button('New file'), { snapshot: 'new' }, name('notes.md'), { snapshot: 'taken' }, name('a/new.md'), type('hi'), { snapshot: 'ready' }, button('Save'), { wait: 20 }, { snapshot: 'saved' }]);
  const save = (s) => find(top(r.snapshots[s]), { t: 'button', p: { label: 'Save' } }).p.disabled === true;
  assert.ok(find(top(r.snapshots.new), { t: 'field', p: { label: 'Name' } }).p.focus, 'the caret in its name');
  assert.deepEqual([save('new'), save('taken'), save('ready')], [true, true, false]);
  assert.equal(find(top(r.snapshots.taken), { t: 'field', p: { label: 'Name' } }).p.error, 'There is one already');
  assert.deepEqual(r.sent, [['PUT', '/file', { path: 'a/new.md', content: 'hi', version: 0 }]]);
  assert.deepEqual([top(r.snapshots.saved).p.title, top(r.snapshots.saved).p.subtitle], ['new.md', 'a']);
});

test('versions: who and when; one against what is there now, and back with Undo', async () => {
  const routes = [...PLAN, ['GET', '/runs/1/file/versions\\?path=notes.md$', { path: 'notes.md', version: 3, versions: [{ version: 3, bytes: 8, updated: now - 60, source: { kind: 'tool' } }, { version: 2, bytes: 4, updated: now - 600, source: { kind: 'person', by: 'admin' } }] }],
    ['GET', '/runs/1/file\\?path=notes.md&v=2$', { path: 'notes.md', content: 'one\n', version: 2 }], ['PUT', '/runs/1/file$', { path: 'notes.md', version: 4 }]];
  const r = await run(seed({ routes }), [button('Versions'), { wait: 10 }, { snapshot: 'list' }, { tap: { t: 'row', p: { title: 'You' } } }, { wait: 10 }, { snapshot: 'two' }, button('Put back'), { wait: 20 }, { snapshot: 'after' }, { undo: true }, { wait: 20 }], { nav: ['files', { kind: 'file', path: 'notes.md' }] });
  assert.deepEqual(rows(r.snapshots.list).map((p) => [p.title, p.subtitle, p.badge, p.detailAt]), [['The agent', 'Version 3, 8 B', 'Current', (now - 60) * 1000], ['You', 'Version 2, 4 B', undefined, (now - 600) * 1000]]);
  assert.equal(find(top(r.snapshots.two), { t: 'diff' }).p.patch, '@@ -1,1 +1,2 @@\n one\n+two\n');
  assert.equal(top(r.snapshots.after).p.title, 'Versions');
  assert.deepEqual(r.sent.map(([, , b]) => b), [{ path: 'notes.md', content: 'one\n', version: 3 }, { path: 'notes.md', content: 'one\ntwo\n', version: 4 }]);
});

test('a document: its versions in the ⋯, an earlier one shown and named, Share, what it links to', async () => {
  const doc = (v, words) => ({ path: 'reports/2026/q3.html', content: `<p>${words}</p>`, version: v });
  const routes = [['GET', '/runs/1/file\\?path=reports%2F2026%2Fq3.html$', doc(4, 'now')], ['GET', '/runs/1/file\\?path=reports%2F2026%2Fq3.html&v=2$', doc(2, 'then')],
    ['GET', '/runs/1/file/versions\\?', { version: 4, versions: [{ version: 4, bytes: 9, updated: now }, { version: 2, bytes: 9, updated: now - 99, source: { kind: 'person', by: 'bob' } }] }]];
  const r = await run(seed({ routes }), [{ tap: { t: 'row', p: { title: 'q3.html' } } }, { wait: 20 }, { snapshot: 'now' }, button('Version 2, bob'), { wait: 20 }, { snapshot: 'then' }, button('Share', { in: { t: 'screen', p: { title: 'q3.html' } } })]);
  assert.deepEqual([top(r.snapshots.now).p.subtitle, top(r.snapshots.then).p.subtitle], ['Version 4', 'Version 2 of 4']);
  assert.ok(find(top(r.snapshots.then), { t: 'canvas' }).p.html.includes('<p>then</p>'));
  assert.deepEqual(all(find(top(r.snapshots.now), { t: 'menu', p: { label: 'Versions' } }), { t: 'button' }).map((b) => [b.p.label, b.p.icon]), [['Version 4, now', 'check'], ['Version 2, bob', undefined]]);
  assert.deepEqual(r.did('share'), [{ file: '/api/apps/agent/runs/1/dl/reports/2026/q3.html' }]);
});

// --- memory ------------------------------------------------------------------------------------------------

test('memory: a row opens in place with the caret, leaving it saves, a delete goes at once; both can be taken back', async () => {
  const view = { memory: { bank: 'opens at nine', goal: 'one page' } }, routes = [['PUT', '/runs/1/memory$', {}], ['DELETE', '/runs/1/memory\\?', {}]], GOAL = { t: 'row', p: { title: 'goal' } }, BANK = { t: 'row', p: { title: 'bank' } };
  const r = await run(seed({ view, routes }), [{ tap: GOAL }, { snapshot: 'open' }, { event: [{ t: 'field' }, 'input', { value: 'half a page' }] }, { tap: BANK }, { wait: 10 }, { snapshot: 'next' }, { undo: 'Saved' }, { wait: 10 },
    button('Done'), button('Delete', { in: BANK }), { wait: 10 }, { snapshot: 'deleted' }, { undo: true }, { wait: 10 }, { snapshot: 'back' },
    button('Add'), { event: [{ t: 'field', p: { label: 'Key' } }, 'input', { value: 'tone' }] }, { event: [{ t: 'field', p: { kind: 'multiline' } }, 'input', { value: 'plain' }] }, button('Done'), { wait: 10 }], { nav: ['memory'] });
  assert.ok(find(find(r.snapshots.open, GOAL), { t: 'field' }).p.focus);
  assert.equal(find(find(r.snapshots.next, BANK), { t: 'field' }).p.value, 'opens at nine', 'the next one opens as this one is saved');
  assert.deepEqual(rows(r.snapshots.deleted).map((p) => p.title), ['goal']);
  assert.deepEqual(rows(r.snapshots.back).map((p) => [p.title, p.subtitle]), [['bank', 'opens at nine'], ['goal', 'one page']]);
  assert.deepEqual(r.sent, [['PUT', '/memory', { key: 'goal', value: 'half a page' }], ['PUT', '/memory', { key: 'goal', value: 'one page' }], ['DELETE', '/memory?key=bank', null], ['PUT', '/memory', { key: 'bank', value: 'opens at nine' }], ['PUT', '/memory', { key: 'tone', value: 'plain' }]]);
});

// --- one tool call --------------------------------------------------------------------------------------------

const block = (name, args, result, extra = {}) => ({ k: 'tool', id: 'c1', name, args: JSON.stringify(args), result, state: 'done', headline: 'x', created: now, ...extra });
test('a call taken apart: facts, a command, an edit, an answer\'s status and its values', () => {
  const http = C.callOf(block('xbin_call', { method: 'GET', path: '/api/x?open=1', note: 'why this call is made, in a sentence that is longer than fits beside its label', headers: { A: 1 }, summary: 's' }, 'HTTP 404 Not Found\n{"error":"no such invoice"}'));
  assert.deepEqual(http.asked.map((p) => p.kind), ['kv', 'lines', 'json']);
  assert.deepEqual(http.asked[0].rows, [{ label: 'Method', value: 'GET' }, { label: 'Path', value: '/api/x?open=1' }]);
  assert.deepEqual([http.says, http.state.tone, http.got[0].value], [{ text: 'HTTP 404 Not Found', tone: 'danger' }, 'danger', { error: 'no such invoice' }], 'it ran, and was refused: no tick');
  const sh = C.callOf(block('bash', { command: 'make', timeout_s: 9 }, 'out\n[exit 1 · 14s · job 3]', { outcome: { text: 'exit 1, 14s, job 3', tone: 'bad' } })); // theme-ok: the backend's tool text
  assert.deepEqual([sh.asked, sh.got, sh.state.tone], [[{ kind: 'text', text: 'make', code: true }, { kind: 'kv', rows: [{ label: 'Timeout (s)', value: '9' }] }], [{ kind: 'text', text: 'out', code: true }], 'danger'], 'the footer is said once, above');
  const edit = C.callOf(block('file_edit', { path: 'a.py', old_string: 'x = 1', new_string: 'x = 2' }, 'edited'));
  assert.deepEqual(edit.asked, [{ kind: 'diff', files: [{ path: 'a.py', status: 'modified', add: 1, del: 1 }], patch: '@@ -1,1 +1,1 @@\n-x = 1\n+x = 2\n' }]);
  assert.deepEqual(C.callOf(block('js_eval', { code: 'a\nb' }, '', { state: 'running' })).got, []);
  assert.equal(C.callOf(block('note', { text: 'a\nb' }, 'ok')).asked[0].code, false, 'words are set as words');
  assert.equal(C.callOf(block('x', {}, 'error: no', { state: 'error' })).got[0].text, 'no');
});

test('a value as a tree: small ones open, large ones shut and in pieces, a long text on demand', () => {
  const rows_ = C.jsonRows([{ id: 7, name: 'Acme', open: false, lines: [] }]);
  assert.deepEqual(rows_.map((r) => [r.level, r.name, r.open, r.text]), [[0, '1', true, undefined], [1, 'id', undefined, '7'], [1, 'name', undefined, 'Acme'], [1, 'open', undefined, 'false'], [1, 'lines', undefined, 'none']]);
  const many = Array.from({ length: 5000 }, (_, i) => ({ title: `Order ${i}`, a: { b: i }, long: 'w '.repeat(300) }));
  const t = { turned: new Set(), limits: new Map() }, first = C.jsonRows(many, t);
  assert.equal(first.length, C.ENTRIES + 1);
  assert.deepEqual([first[0].open, first[0].words, first[0].n, first.at(-1).more], [false, 'Order 0', '3 fields', { of: '', n: 200, left: 4950 }]);
  t.turned.add('/0');
  const open = C.jsonRows(many, t);
  assert.deepEqual([open[1].name, open[3].long, open[3].words.length], ['title', true, 161]);
  t.turned.add('/0/long');
  assert.equal(C.jsonRows(many, t)[3].words.length, 600);
  assert.deepEqual(C.cut('x\n'.repeat(10), 100), { text: 'x\n'.repeat(10), left: 0 });
  const c = C.cut(`${'line of words\n'.repeat(20000)}`, 20000);
  assert.ok(c.text.length <= 20000 && c.text.endsWith('words') && c.text.length + c.left === 280000);
});

test('one call in full: how it went, asked, answer; a value as text when that is wanted; a long text a piece at a time', async () => {
  const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } }), msg = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: now - 60, ...extra });
  const view = { messages: [msg(1, 'user', 'go'), msg(2, 'assistant', '', { toolCalls: [call('a', 'xbin_call', { method: 'GET', path: '/x' }), call('b', 'bash', { command: 'cat log' })] }),
    msg(3, 'tool', 'HTTP 200\n[{"id":17,"vendor":"Acme"}]', { toolCallId: 'a', name: 'xbin_call' }), msg(4, 'tool', `${'a line of the log\n'.repeat(12000)}[exit 0 · 1s · job 4]`, { toolCallId: 'b', name: 'bash' })] }; // theme-ok: the backend's tool text
  const open = (id) => ({ call: ['openScreen', { kind: 'call', run: 1, id }] }), more = { t: 'button', has: 'Show more' };
  const r = await run(seed({ view }), [open('ca'), { snapshot: 'tree' }, { event: [{ t: 'section', p: { title: 'Answer' } }, 'more', {}] }, { snapshot: 'text' }, { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, open('cb'), { snapshot: 'log' }, { tap: more }, { snapshot: 'more' }], { nav: [] });
  const tree = top(r.snapshots.tree);
  assert.deepEqual([rows(r.snapshots.tree)[0].title, rows(r.snapshots.tree)[0].icon, rows(r.snapshots.tree)[0].detailAt], ['HTTP 200', 'check-circle', (now - 60) * 1000]);
  assert.deepEqual(find(tree, { t: 'kv' }).p.rows.map((x) => x.value), ['GET', '/x']);
  assert.deepEqual(rows(r.snapshots.tree).slice(1).map((p) => [p.level, p.title, p.open, p.detail]), [[0, '1', true, '2 fields'], [1, 'id', undefined, '17'], [1, 'vendor', undefined, 'Acme']]);
  assert.equal(find(top(r.snapshots.text), { t: 'code' }).p.text, '[{"id":17,"vendor":"Acme"}]');
  const len = (s) => find(find(top(r.snapshots[s]), { t: 'section', p: { title: 'Answer' } }), { t: 'code' }).p.text.length;
  assert.ok(len('log') <= 20000 && len('more') > 50000 && len('more') <= 60000, 'never the 216 000 characters at once');
  assert.ok(find(top(r.snapshots.log), { t: 'button', p: { label: 'Copy the answer' } }).p.copy.length > 200000, 'all of it copies');
  assert.ok(PHONE);
});

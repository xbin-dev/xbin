// hack/agent-template-native-settings.test.mjs — the agent's settings in the
// app (D413, D414; native/settings.js): a sheet over the page with the web's
// pages, names and icons (model/settings.js), each change saved by itself
// (model/config-store.js), nothing explained in the open; and a
// conversation's files as the tree of their directories (native/tools.js
// filesTpl, model/file-tree.js). Rendered in node like
// hack/agent-template-native.test.mjs. Run by `make js-test`.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { FULL, PHONE, OLD } from './agent-template-native-caps.mjs';
import { PAGES, CONFIG, FIELDS } from '../builtin-templates/agent/model/settings.js';

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);
const now = Math.floor(NOW / 1000);
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };

async function run(seed, steps, { state = null, caps = PHONE } = {}) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-stub.mjs', seed }, steps, state });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}
function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url)).map((c) => (c.body ? JSON.parse(c.body) : null));
const SHEET = { t: 'sheet', p: { title: 'Settings' } };
const sheetNav = (t) => find(t, { t: 'nav', in: SHEET });
const top = (t) => { const n = sheetNav(t); return n && n.c[n.c.length - 1]; };
const texts = (n, out = []) => { for (const k of ['text', 'footer', 'subtitle', 'hint']) if (n.p && n.p[k]) out.push(`${n.t}.${k}: ${n.p[k]}`); (n.c || []).forEach((c) => texts(c, out)); return out; };

const CFG = () => ({ models: { general: 'apps/llm-gw|default/deepseek/deepseek-v4.1-flash-1214' }, system: 'be brief', tokenBudget: 0, maxIters: 5, toolTimeout: 30, subagents: true, approve: false, reasoningEffort: '', features: { recall: false } });
const seedOf = (extra = {}) => ({ me: ME, runs: [{ id: 1, title: 'plan the quarter', status: 'running', activityMs: NOW - 1000 }],
  views: { 1: { access: 'owner', run: { id: 1, title: 'plan the quarter', status: 'running', rootId: 1 }, messages: [{ id: 1, runId: 1, seq: 1, role: 'user', content: 'plan it', created: now }], ...extra.view } },
  config: CFG(), routes: [
    ['GET', '/models$', { defaultModel: 'apps/llm-gw|default/moonshot/kimi-k3', providers: [{ path: 'apps/llm-gw', ok: true }, { path: 'apps/openrouter', ok: false, error: '401: the key was refused' }],
      data: [{ id: 'default/deepseek/deepseek-v4.1-flash-1214', ref: 'apps/llm-gw|default/deepseek/deepseek-v4.1-flash-1214', provider: 'apps/llm-gw' }, { id: 'default/moonshot/kimi-k3', ref: 'apps/llm-gw|default/moonshot/kimi-k3', provider: 'apps/llm-gw' }] }],
    ['GET', '/features$', { keys: ['files', 'recall', 'threads', 'workflow', 'forks', 'scripts', 'judge', 'streaming', 'brandnew'], features: {} }],
    ...(extra.routes || [])] });
const GO = [{ tap: { t: 'button', p: { label: 'Settings' } } }];

test('the settings are a sheet over the page: the web\'s pages with their icons, the brake while something runs; Close, and the page is where it was', async () => {
  const r = await run(seedOf(), [
    { wait: 20 }, { snapshot: 'chat' },
    ...GO, { snapshot: 'open' },
    { tap: { t: 'row', p: { title: 'Limits' } } }, { wait: 20 }, { snapshot: 'limits' },
    { event: [{ t: 'nav', in: SHEET }, 'pop', { depth: 1 }] }, { snapshot: 'back' },
    { event: [SHEET, 'dismiss', {}] }, { snapshot: 'closed' },
  ], { state: { hash: 'c=1' }, caps: { ...FULL, width: 'regular' } });
  assert.equal(find(r.snapshots.chat, SHEET), null);
  const list = top(r.snapshots.open);
  assert.deepEqual(all(list, { t: 'row' }).map((x) => [x.p.title, x.p.icon]), PAGES.map((p) => [p.title, p.native || p.icon]));
  assert.ok(find(list, { t: 'button', p: { label: 'Stop all' } }), 'a sheet covers the page\'s brake: it is here too');
  assert.ok(find(list, { t: 'button', p: { label: 'Close' }, in: { t: 'toolbar' } }));
  const under = (t) => JSON.stringify(find(t, { t: 'split' }));
  assert.equal(under(r.snapshots.open), under(r.snapshots.chat), 'the conversation stays drawn behind it');
  assert.equal(top(r.snapshots.limits).p.title, 'Limits');
  assert.equal(sheetNav(r.snapshots.back).c.length, 1);
  assert.equal(find(r.snapshots.closed, SHEET), null);
  assert.equal(under(r.snapshots.closed), under(r.snapshots.chat), 'and is where it was');
  assert.equal(r.messages.filter((m) => m.op === 'state').pop().state.hash, 'c=1');
});

test('Limits: every field of the table by its name, its default, its tip; a number is saved when it is left, alone; one refused says why and keeps what was typed', async () => {
  const steps = { t: 'field', p: { label: 'Model calls per turn' } };
  const r = await run(seedOf(), [
    ...GO, { tap: { t: 'row', p: { title: 'Limits' } } }, { wait: 20 }, { snapshot: 'open' },
    { input: [steps, '900'] }, { snapshot: 'typing' },
    { event: [steps, 'change', { value: '900' }] }, { snapshot: 'refused' },
    { input: [steps, '200'] }, { event: [steps, 'change', { value: '200' }] }, { wait: 20 }, { snapshot: 'saved' },
    { wait: 2500 }, { snapshot: 'later' },
  ]);
  const page = top(r.snapshots.open);
  const fields = CONFIG.limits.flatMap((g) => g.fields);
  const few = (f) => typeof f.def === 'number' && f.max > 0 && f.max <= 32; // a figure of a few is stepped, the rest typed
  assert.deepEqual([...all(page, { t: 'field' }), ...all(page, { t: 'stepper' })].map((f) => f.p.label), [...fields.filter((f) => !few(f)), ...fields.filter(few)].map((f) => f.label + (f.unit ? `, ${f.unit}` : '')));
  assert.deepEqual([find(page, { t: 'stepper', p: { label: 'Whole agent' } }).p.value, find(page, { t: 'stepper', p: { label: 'Depth' } }).p.max], [8, 8], 'its default stands there');
  assert.deepEqual(all(page, { t: 'section' }).map((s) => s.p.title), CONFIG.limits.map((g) => g.title));
  assert.ok(all(page, { t: 'field' }).every((f) => f.p.inline), 'a line each');
  assert.equal(find(page, steps).p.value, '40', 'maxIters 5, the old way of saying it: eight times that');
  assert.deepEqual(find(page, { t: 'field', p: { label: 'Per conversation' } }).p.tip, { text: FIELDS.maxSpawn.tip, doc: '/docs/agent-settings.md#limits' });
  assert.deepEqual(find(page, { t: 'section', p: { title: 'Subagents' } }).p.tip, { text: FIELDS.maxDepth.tip, doc: '/docs/agent-settings.md#limits' }, 'a stepper has no tip: its group does');
  assert.deepEqual(texts(page), [], 'nothing explained in the open');
  assert.equal(find(top(r.snapshots.typing), steps).p.value, '900', 'a paint for something else doesn\'t take what is typed');
  assert.equal(find(top(r.snapshots.refused), steps).p.error, '1 to 500');
  assert.equal(find(top(r.snapshots.refused), steps).p.value, '900');
  assert.deepEqual(called(r, 'PATCH', /\/config$/), [{ maxTurnSteps: 200, maxIters: 0 }], 'the one change alone (the old key goes with it); the refused one never went');
  assert.deepEqual(called(r, 'PUT', /\/config$/), [], 'never the whole config');
  assert.equal(find(top(r.snapshots.saved), { t: 'section', p: { title: 'Conversation' } }).p.badge, 'saved');
  assert.equal(find(top(r.snapshots.later), { t: 'section', p: { title: 'Conversation' } }).p.badge, undefined);
});

test('what is being typed when the sheet goes is saved, as when its field is left', async () => {
  const r = await run(seedOf(), [
    ...GO, { tap: { t: 'row', p: { title: 'Instructions' } } }, { wait: 20 },
    { input: [{ t: 'field' }, 'be very brief'] },
    { event: [SHEET, 'dismiss', {}] }, { wait: 20 },
  ]);
  assert.deepEqual(called(r, 'PATCH', /\/config$/), [{ system: 'be very brief' }]);
  assert.equal(find(r.tree, SHEET), null);
});

test('Models: a picker per use by the short name, whose default it is, the providers and which one doesn\'t answer', async () => {
  const code = { t: 'picker', p: { label: 'Code' } };
  const r = await run(seedOf(), [
    ...GO, { tap: { t: 'row', p: { title: 'Models' } } }, { wait: 20 }, { snapshot: 'open' },
    { event: [code, 'change', { value: 'apps/llm-gw|default/moonshot/kimi-k3' }] }, { wait: 20 }, { snapshot: 'picked' },
  ]);
  const page = top(r.snapshots.open);
  assert.deepEqual(all(page, { t: 'picker' }).map((x) => x.p.label), ['Conversations', 'Code', 'Memory', 'Vision', 'Effort']);
  assert.deepEqual(find(page, code).p.options.map((o) => o.label), ['As conversations', 'deepseek-v4.1-flash', 'kimi-k3']);
  assert.equal(find(page, code).p.style, 'sheet', 'a list with a search: a workspace has hundreds');
  assert.deepEqual(all(page, { t: 'section', p: { title: 'Providers' } })[0].c.map((x) => [x.p.title, x.p.tone, x.p.subtitle]), [['apps/llm-gw', 'ok', undefined], ['apps/openrouter', 'danger', '401: the key was refused']]);
  assert.deepEqual(called(r, 'PATCH', /\/config$/), [{ models: { code: 'apps/llm-gw|default/moonshot/kimi-k3' } }]);
  assert.equal(find(top(r.snapshots.picked), code).p.value, 'apps/llm-gw|default/moonshot/kimi-k3');
});

test('a figure is stepped and saved at once; a form that saves by a button of its own holds the sheet while something is typed in it', async () => {
  const add = { t: 'field', p: { label: 'Address' } };
  const r = await run(seedOf({ routes: [['GET', '/mcp/servers$', { servers: [], personal: true, canGlobal: true, errors: [] }]] }), [
    ...GO, { tap: { t: 'row', p: { title: 'Limits' } } }, { wait: 20 }, { event: [{ t: 'stepper', p: { label: 'Depth' } }, 'change', { value: 4 }] }, { wait: 20 },
    { event: [{ t: 'nav', in: SHEET }, 'pop', { depth: 1 }] }, { tap: { t: 'row', p: { title: 'MCP' } } }, { wait: 20 }, { snapshot: 'mcp' }, { tap: { t: 'button', p: { label: 'Add an MCP server' } } }, { snapshot: 'add' },
    { input: [add, 'https://x.example/mcp'] }, { snapshot: 'typed' },
  ]);
  assert.deepEqual(called(r, 'PATCH', /\/config$/), [{ maxDepth: 4 }]);
  assert.equal(find(top(r.snapshots.mcp), { t: 'empty' }), null, 'no "None yet"');
  const held = (n) => [!!find(r.snapshots[n], SHEET).p.hold, !!find(top(r.snapshots[n]), { t: 'button', p: { label: 'Add' } }).p.disabled];
  assert.deepEqual([held('add'), held('typed')], [[false, true], [true, false]]);
});

test('Features: the groups; what needs subagents waits for them; a refused switch goes back and says why; one the table lacks is under Other', async () => {
  const recall = { t: 'toggle', p: { label: 'Recall' } };
  const r = await run(seedOf({ routes: [['PATCH', '/config$', { error: 'the config is read-only here' }, 403]] }), [
    ...GO, { tap: { t: 'row', p: { title: 'Features' } } }, { wait: 20 }, { snapshot: 'open' },
    { event: [recall, 'change', { value: true }] }, { wait: 20 }, { snapshot: 'refused' },
  ]);
  const page = top(r.snapshots.open);
  assert.deepEqual(all(page, { t: 'section' }).map((s) => s.p.title), ['Subagents', 'Checks', 'Tools', 'Chat', 'Other']);
  assert.equal(find(page, recall).p.value, false);
  assert.equal(find(page, { t: 'toggle', p: { label: 'brandnew' } }).p.value, true);
  assert.equal(find(top(r.snapshots.refused), recall).p.value, false);
  assert.equal(find(top(r.snapshots.refused), { t: 'section', p: { title: 'Tools' } }).p.badge, 'not saved');
  assert.ok(texts(top(r.snapshots.refused)).includes('text.text: the config is read-only here'));
});

test('someone who isn\'t a manager has their own MCP servers, in the same sheet', async () => {
  const r = await run(seedOf({}), [{ wait: 10 }]);
  assert.ok(r);
  const s = seedOf(); s.me = { ...ME, manager: false, user: 'carol' };
  const m = await run(s, [{ tap: { t: 'button', p: { label: 'MCP servers' } } }, { wait: 20 }, { snapshot: 'open' }, { tap: { t: 'button', p: { label: 'Close' }, in: SHEET } }]);
  assert.deepEqual(sheetNav(m.snapshots.open).c.map((x) => x.p.title), ['MCP']);
  assert.equal(find(m.tree, SHEET), null);
});

// --- a conversation's files -------------------------------------------------------------------------

const FILES = [
  { path: 'notes.md', bytes: 640, version: 1 },
  { path: 'reports/2026/q3.html', mime: 'text/html', bytes: 18432, version: 4 },
  { path: 'reports/2026/q3.xlsx', mime: 'application/vnd.ms-excel', bytes: 41000, version: 1, binary: true },
];
const files = (steps, opts = {}) => run(seedOf({ view: { files: FILES, ...opts.view }, routes: [['GET', '/runs/1/files$', FILES], ['GET', '/prefs/files-flat$', !!opts.flat], ['PUT', '/prefs/files-flat$', {}], ['DELETE', '/runs/1/file\\?', {}]] }),
  [{ tap: { t: 'button', p: { label: 'Files 3' } } }, { wait: 20 }, ...steps], { state: { hash: 'c=1' }, caps: opts.caps || PHONE });
const screen = (t) => { const n = find(t, { t: 'nav' }); return n.c[n.c.length - 1]; };
const rows = (t) => all(screen(t), { t: 'row' }).map((x) => [x.p.title, x.p.level ?? null, x.p.open ?? null, x.p.icon, x.p.detail ?? null]);
const DIR = { t: 'row', p: { title: 'reports/2026' } };

test('files: the tree of their directories; a directory folds, says how many it holds when shut, shares as a zip and goes whole', async () => {
  const r = await files([
    { snapshot: 'open' }, { tap: DIR }, { snapshot: 'shut' },
    { tap: { t: 'button', p: { label: 'Delete' }, in: DIR } }, { wait: 20 },
  ]);
  assert.deepEqual(rows(r.snapshots.open), [['reports/2026', 0, true, 'folder', null], ['q3.html', 1, null, 'globe', '18 KB'], ['q3.xlsx', 1, null, 'file', '40 KB'], ['notes.md', 0, null, 'doc', '640 B']],
    'a directory that holds only another is one row with it, directories first');
  assert.deepEqual(rows(r.snapshots.shut), [['reports/2026', 0, false, 'folder', '2 files'], ['notes.md', 0, null, 'doc', '640 B']]);
  assert.deepEqual(all(find(r.snapshots.open, DIR), { t: 'button' }).map((b) => b.p.label), ['Share as zip', 'Delete']);
  assert.deepEqual(find(r.snapshots.open, { t: 'button', p: { label: 'Delete' }, in: DIR }).p.confirm, { title: 'Delete 2 files?', label: 'Delete', destructive: true, message: 'reports/2026/' });
  assert.deepEqual(r.calls.filter((c) => c.method === 'DELETE').map((c) => decodeURIComponent(c.url.split('path=')[1])), ['reports/2026/q3.html', 'reports/2026/q3.xlsx']);
  assert.equal(screen(r.snapshots.open).p.subtitle, 'plan the quarter');
  assert.deepEqual(texts(screen(r.snapshots.open)), ['screen.subtitle: plan the quarter'], 'nothing explained');
});

test('files, Select: a directory picks what it holds, and says when it is part of it', async () => {
  const r = await files([
    { tap: { t: 'button', p: { label: 'Select' } } }, { snapshot: 'none' },
    { tap: { t: 'row', p: { title: 'q3.html' } } }, { snapshot: 'part' },
    { tap: DIR }, { snapshot: 'whole' }, { tap: DIR }, { snapshot: 'off' },
  ]);
  const boxes = (s) => rows(r.snapshots[s]).map((x) => x[3]);
  assert.deepEqual(boxes('none'), ['square', 'square', 'square', 'square']);
  assert.deepEqual(boxes('part'), ['minus-square', 'check-square', 'square', 'square']);
  assert.deepEqual(boxes('whole'), ['check-square', 'check-square', 'check-square', 'square']);
  assert.equal(screen(r.snapshots.whole).p.title, '2 selected');
  assert.deepEqual(boxes('off'), ['square', 'square', 'square', 'square']);
});

test('files: one list instead, the person\'s pick, from the ⋯; an app before the tree\'s rows steps the names in', async () => {
  const r = await files([{ tap: { t: 'button', p: { label: 'Show one list' } } }, { wait: 10 }, { snapshot: 'flat' }]);
  assert.deepEqual(rows(r.snapshots.flat).map((x) => x.slice(0, 2)), [['notes.md', null], ['q3.html', null], ['q3.xlsx', null]]);
  assert.equal(all(screen(r.snapshots.flat), { t: 'row' })[1].p.subtitle, 'reports/2026/');
  assert.deepEqual(called(r, 'PUT', /files-flat$/), [true]);
  assert.ok(find(r.snapshots.flat, { t: 'button', p: { label: 'Show directories' } }));
  const kept = await files([{ snapshot: 's' }], { flat: true });
  assert.equal(rows(kept.snapshots.s).length, 3, 'kept');
  const old = await files([{ snapshot: 's' }], { caps: OLD });
  assert.deepEqual(rows(old.snapshots.s).map((x) => [x[0], x[1], x[3]]), [['reports/2026', null, 'expand'], ['\u2003q3.html', null, 'globe'], ['\u2003q3.xlsx', null, 'file'], ['notes.md', null, 'doc']]);
});

test('files of a conversation one may only read: opened and shared, never changed', async () => {
  const r = await files([{ snapshot: 'open' }], { view: { access: 'viewer', files: FILES } });
  assert.deepEqual([...new Set(all(screen(r.snapshots.open), { t: 'button' }).map((b) => b.p.label))], ['Select', 'Show one list', 'Share as zip', 'Render', 'Share']);
});

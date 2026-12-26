// native-shots-files.mjs — screenshots of what is pushed over a conversation
// in the app: its files (the tree, a folder of pictures, a search, picking),
// one file read, written and its versions, a document, memory, skills, one
// tool call in full, recent media, sandboxes, ports and terminals — full,
// empty, still loading and failing. As native-shots.mjs (which draws the
// conversation and the lists): native.js in node against backend.mjs's STUB,
// the trees drawn by the reference renderer. LOOK at the pictures.
//
//   PLAYWRIGHT_DIR=~/lcad-wasm node test/native-shots-files.mjs [--out dir] [--only name,…] [--texts default,large] [--schemes light,dark] [--size WxH] [--sheet]
import { mkdirSync, writeFileSync, rmSync } from 'node:fs';
import { join, dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { tmpdir } from 'node:os';

const here = dirname(fileURLToPath(import.meta.url));
const TPL = join(here, '..'), ROOT = resolve(TPL, '..', '..');
const { runNative } = await import(join(ROOT, 'hack/xbn/node.mjs'));
const { FULL } = await import(join(ROOT, 'hack/agent-template-native-caps.mjs'));
const argv = process.argv.slice(2);
const opt = (name, dflt) => { const i = argv.indexOf(name); return i >= 0 ? argv[i + 1] : dflt; };
const OUT = resolve(opt('--out', join(tmpdir(), 'agent-native-shots-files'))), only = opt('--only', '');
const SIZE = opt('--size', '390x844'), wide = Number(SIZE.split('x')[0]) >= 700;

const NOW = Date.UTC(2026, 8, 21, 12), now = Math.floor(NOW / 1000), MIN = 60, HOUR = 3600, DAY = 86400;
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };
// a stand-in for a picture (the fixture page can't load the tile's): each its own colours
const svg = (n) => { const h = (n * 67) % 360; return 'data:image/svg+xml,' + encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="200"><defs><linearGradient id="g" x2="1" y2="1"><stop offset="0" stop-color="hsl(${h} 45% 66%)"/><stop offset="1" stop-color="hsl(${(h + 40) % 360} 50% 34%)"/></linearGradient></defs><rect width="320" height="200" fill="url(#g)"/><rect x="24" y="28" width="${90 + (n * 37) % 120}" height="14" rx="4" fill="#fff" opacity=".85"/><rect x="24" y="56" width="272" height="8" rx="4" fill="#fff" opacity=".5"/><rect x="24" y="110" width="80" height="64" rx="6" fill="#fff" opacity=".35"/><rect x="120" y="110" width="${80 + (n * 23) % 100}" height="64" rx="6" fill="#fff" opacity=".35"/></svg>`); };

const call = (id, name, args) => ({ id, type: 'function', function: { name, arguments: JSON.stringify(args) } });
const msg = (id, role, content, extra = {}) => ({ id, runId: 1, seq: id, role, content, created: now - 600 + id * 5, ...extra });
const row = (path, bytes, ago, extra = {}) => ({ path, bytes, version: 1, created: now - ago - 60, updated: now - ago, ...extra });
const png = (path, bytes, ago, w = 1600, h = 900, extra = {}) => row(path, bytes, ago, { mime: 'image/png', binary: true, w, h, sha256: 'abcdef0123456789', ...extra });
const FILES = [
  row('brief.pdf', 184320, 3 * DAY, { mime: 'application/pdf', binary: true, source: { kind: 'upload' } }),
  row('data/orders-2026.csv', 48210, 2 * HOUR, { version: 4, mime: 'text/csv' }), row('data/customers.csv', 9120, 5 * HOUR), row('data/raw/export-2026-09-20.jsonl', 61200, 5 * HOUR),
  row('q3-report.html', 28311, 4 * MIN, { mime: 'text/html', version: 3 }), row('notes/plan.md', 2104, 12 * MIN, { version: 6 }), row('notes/questions-for-the-people-who-run-the-warehouse-in-the-north.md', 640, DAY),
  row('notes/todo.md', 220, 9 * DAY), row('scripts/clean_orders.py', 3811, 40 * MIN, { version: 2 }), row('scripts/totals.sql', 540, 40 * MIN),
  ...[['shots/home.png', 1600, 900], ['shots/orders.png', 1600, 900], ['shots/orders-narrow.png', 780, 1688], ['shots/settings.png', 1600, 900], ['shots/error.png', 1200, 800]].map(([p, w, h], i) => png(p, 212000 + i * 31000, 25 * MIN + i * 40, w, h)),
  row('warehouse-walkthrough.mp4', 48 << 20, 6 * DAY, { mime: 'video/mp4', binary: true, source: { kind: 'upload' } }),
];
const PLAN = '# Third quarter\n\nInvoices first, then the two vendor contracts.\n\n1. **Close the open invoices**: 3 left, 12 400 in total\n2. Renegotiate with Acme and Globex\n3. Hire for the platform team\n\n> The bank needs two days for a transfer above 5 000.\n\n| Vendor | Seats | Per seat |\n|---|---:|---:|\n| Acme | 40 | 12.00 |\n| Globex | 40 | 14.00 |\n\nSee [the report](../q3-report.html).\n';
const PY = 'import csv\nimport sys\nfrom collections import defaultdict\n\n\ndef totals(path):\n    """Open orders by vendor, in euros."""\n    by = defaultdict(float)\n    with open(path, newline="") as f:\n        for row in csv.DictReader(f):\n            if row["state"] != "open":\n                continue\n            by[row["vendor"]] += float(row["total"])\n    return dict(sorted(by.items(), key=lambda kv: -kv[1]))\n\n\nif __name__ == "__main__":\n    for vendor, total in totals(sys.argv[1]).items():\n        print(f"{vendor:<24}{total:>12.2f}")\n';
const CSV = 'id,vendor,state,total,due\n' + Array.from({ length: 40 }, (_, i) => `${1700 + i},${['Acme', 'Globex', 'Initech', '"Hooli, Inc."'][i % 4]},${i % 3 ? 'paid' : 'open'},${(420 + i * 131.5).toFixed(2)},2026-10-${String(1 + (i % 28)).padStart(2, '0')}`).join('\n') + '\n';
const REPORT = '<style>h1{font:600 26px system-ui}table{width:100%}td,th{padding:6px 8px;border-bottom:1px solid #ddd;text-align:left}</style><h1>Q3 in one page</h1><p>Orders are up 14 percent on the quarter before. Three invoices are open.</p><table><tr><th>Vendor</th><th>Orders</th><th>Open</th></tr><tr><td>Acme</td><td>214</td><td>2</td></tr><tr><td>Globex</td><td>131</td><td>1</td></tr></table><p><a href="data/orders-2026.csv">The orders</a></p><img src="https://evil.example/p.png">';
const contents = { 'notes/plan.md': PLAN, 'scripts/clean_orders.py': PY, 'data/orders-2026.csv': CSV, 'q3-report.html': REPORT, 'notes/todo.md': '- call the bank\n', 'scripts/totals.sql': 'select 1;\n' };
const quoted = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const fileRoutes = (files) => [
  ...Object.entries(contents).map(([path, content]) => ['GET', `/runs/1/file\\?path=${quoted(encodeURIComponent(path))}$`, { ...(files.find((f) => f.path === path) || { path, version: 1, bytes: content.length, updated: now }), content, source: { kind: 'tool', tool: 'file_write' } }]),
  ['GET', '/runs/1/file\\?path=notes%2Fplan\\.md&v=4$', { path: 'notes/plan.md', version: 4, content: PLAN.replace('3 left, 12 400 in total', '5 left').replace('3. Hire for the platform team\n', ''), updated: now - DAY }],
  ['GET', '/runs/1/file/versions\\?path=notes%2Fplan\\.md$', { path: 'notes/plan.md', version: 6, versions: [
    { version: 6, bytes: 2104, updated: now - 12 * MIN, source: { kind: 'tool', tool: 'file_edit' } }, { version: 5, bytes: 1988, updated: now - 2 * HOUR, source: { kind: 'person', by: 'admin' } },
    { version: 4, bytes: 1701, updated: now - DAY, source: { kind: 'tool', tool: 'file_write' } }, { version: 3, bytes: 1540, updated: now - DAY - HOUR, source: { kind: 'person', by: 'carol' } }, { version: 2, bytes: 300, updated: now - 2 * DAY }] }],
  ['GET', '/runs/1/file/versions\\?path=q3-report\\.html$', { path: 'q3-report.html', version: 3, versions: [3, 2, 1].map((version, i) => ({ version, bytes: 2000, updated: now - i * HOUR, source: { kind: 'tool', tool: 'render_html' } })) }],
  ['DELETE', '/runs/1/file\\?path=', { ok: 'true', undo: 'u1' }], ['POST', '/runs/1/file/restore$', { path: 'x', version: 1 }],
];

const LOG = Array.from({ length: 400 }, (_, i) => `2026-09-21T11:${String(20 + (i % 40)).padStart(2, '0')}:07Z  worker ${i % 8}  order ${1700 + i}  ${i % 17 ? 'ok' : 'retry: 502 from the warehouse'}`).join('\n');
const INVOICES = JSON.stringify([{ id: 17, vendor: 'Acme', total: 4200, due: '2026-10-01', paid: false, lines: [{ sku: 'SEAT-40', n: 40, each: 105 }], note: 'Reminder sent twice; the contact there is on leave until the first of October, so call the office instead.' },
  { id: 18, vendor: 'Globex', total: 3100, due: '2026-10-04', paid: false, lines: [{ sku: 'SLA-24', n: 1, each: 3100 }] }, { id: 21, vendor: 'Acme', total: 5100, due: '2026-10-12', paid: false, lines: [] }]);
const shown = (path, i, w = 1600, h = 900) => ({ path, version: 1, mime: 'image/png', bytes: 212000 + i * 9000, w, h, sha: 'abcdef012345' });
const MESSAGES = [
  msg(1, 'user', 'Clean up the orders, then a one-page report.'),
  msg(2, 'assistant', '', { toolCalls: [call('c1', 'xbin_call', { method: 'GET', path: '/api/apps/books/invoices?open=1', headers: { Accept: 'application/json' }, summary: 'Look up the open invoices' }),
    call('c2', 'bash', { command: 'cd /work/api && go test ./... 2>&1 | tail -40', timeout_s: 120, summary: 'Run the tests' }),
    call('c3', 'file_edit', { path: 'scripts/clean_orders.py', old_string: '            if row["state"] != "open":\n                continue\n', new_string: '            if row["state"] not in ("open", "late"):\n                continue\n', summary: 'Count late orders too' }),
    call('c4', 'bash', { command: 'cat worker.log', summary: 'Read the worker\'s log' }), ...['home', 'orders', 'orders-narrow', 'settings', 'error', 'orders', 'home'].map((n, i) => call(`v${i}`, 'file_view', { path: `shots/${n}.png` }))] }),
  msg(3, 'tool', `HTTP 200\n${INVOICES}`, { toolCallId: 'c1', name: 'xbin_call' }),
  msg(4, 'tool', '--- FAIL: TestGet (0.01s)\n    store_test.go:41: got nil, want ErrNotFound\nFAIL\nFAIL\texample.com/api/internal\t0.412s\n[exit 1 · 14s · job 3]', { toolCallId: 'c2', name: 'bash' }), // theme-ok: the backend's tool text
  msg(5, 'tool', 'edited scripts/clean_orders.py (1 replacement)', { toolCallId: 'c3', name: 'file_edit' }),
  msg(6, 'tool', `${LOG}\n${LOG}\n${LOG}\n${LOG}\n${LOG}\n${LOG}\n[exit 0 · 1s · job 4]`, { toolCallId: 'c4', name: 'bash' }), // theme-ok: the backend's tool text
  ...['home', 'orders', 'orders-narrow', 'settings', 'error', 'orders', 'home'].map((n, i) => msg(7 + i, 'tool', `shots/${n}.png`, { toolCallId: `v${i}`, name: 'file_view', images: [shown(`shots/${n}.png`, i, ...(n === 'orders-narrow' ? [780, 1688] : [1600, 900]))] })),
  msg(20, 'assistant', 'The report is ready: [q3-report.html](q3-report.html).'),
];
const MEMORY = { bank: 'The bank opens at nine. Transfers above 5 000 take two days.', goal: 'A plan for the third quarter that the team agrees on, on one page.', vendors: 'acme, globex',
  style: 'Short sentences. Numbers first. No adjectives about how good something is; say what it does and what it costs, and leave the judgement to the reader. Tables where there are more than three figures.' };

const MGR = 'apps/coding-sandbox';
const CODING = { id: 'coding', name: 'Coding', icon: 'box', toolsets: ['sandbox', 'web', 'files'], managers: 'all', sandboxEgress: ['none', 'internet'] };
const box = (id, extra = {}) => ({ ref: `${MGR}|${id}`, provider: MGR, manager: 'Coding sandboxes', id, name: id, state: 'running', egress: 'none', visibility: 'private', owner: { user: 'admin' }, mine: true, canUse: true, canManage: true, canEdit: true, workdir: '/work',
  caps: ['exec', 'files', 'tar', 'archive', 'tty'], image: { id: 'go', title: 'Go' }, size: { id: 'small', memMiB: 2048, vcpus: 2, diskGiB: 20 }, lastActive: NOW - 60000, ...extra });
const GIB = 1073741824;
const SANDBOXES = [box('api', { boundTo: [1], diskBytes: 7.2 * GIB, usage: { at: NOW - 20000, cpuPct: 63.5, memBytes: 1.4 * GIB, memMaxBytes: 2 * GIB, pids: 41 } }),
  box('web', { egress: 'internet', diskBytes: 18.6 * GIB, usage: { at: NOW - 20000, cpuPct: 0.4, memBytes: 0.3 * GIB, memMaxBytes: 2 * GIB, pids: 6 }, lastActive: NOW - 40 * 60000 }),
  box('docs', { state: 'stopped', diskBytes: 2.1 * GIB, lastActive: NOW - 5 * 3600000 }), box('ml-train', { state: 'archived', egress: 'internet', image: { id: 'base', title: 'Debian' }, lastActive: NOW - 9 * 86400000 }),
  box('team-box', { mine: false, owner: { user: 'carol' }, visibility: 'team', canManage: false, canEdit: false, state: 'starting', boundTo: [3, 5] })];
const bound = (id, cwd = '/work') => ({ ref: `${MGR}|${id}`, name: id, cwd, manager: 'Coding sandboxes', egress: 'none', by: 'admin' });

const seed = (o = {}) => {
  const files = o.files || FILES;
  return { me: ME, runs: [{ id: 1, title: 'Clean up the orders', status: 'idle', activityMs: NOW - 60000, readMs: NOW }],
    views: { 1: { access: o.access || 'owner', class: CODING, config: { sandbox: bound('api', '/work/api'), attached: [bound('api', '/work/api'), bound('web')] }, memory: o.memory || MEMORY, files: files.map((f) => ({ path: f.path })), run: { id: 1, title: 'Clean up the orders', status: 'idle', parentId: 0, rootId: 1 }, messages: o.messages || MESSAGES, steps: [{ id: 1, kind: 'render', detail: JSON.stringify({ path: 'q3-report.html', version: 3, links: [{ href: 'data/orders-2026.csv', path: 'data/orders-2026.csv' }] }), created: now - 3600 }] } },
    sandboxes: o.sandboxes || SANDBOXES, sbxManagers: [{ provider: MGR, title: 'Coding sandboxes', ok: true, caps: ['exec', 'files', 'tar', 'tty', 'ports'], egress: ['none', 'internet'], images: [{ id: 'go', title: 'Go', default: true }, { id: 'base', title: 'Debian' }], sizes: [{ id: 'small', memMiB: 2048, vcpus: 2, diskGiB: 20, default: true }, { id: 'large', memMiB: 8192, vcpus: 8, diskGiB: 80 }], limits: {} }],
    routes: [...fileRoutes(files), ['GET', '/runs/1$', { memory: o.memory || MEMORY }], ['GET', '/runs/1/files$', files],
      ['GET', '/skills$', o.skills || [{ name: 'weekly-report', description: 'How the Monday report is put together: which figures, in what order, and who gets it.', content: '# Monday\n\nOrders first.', updated: now - 3 * DAY }, { name: 'release-notes', description: 'Turn merged pull requests into notes people read.', content: 'x', owner: 'carol', updated: now - 40 * DAY }]],
      ['GET', '/runs/1/ports$', { previews: [{ sandbox: 'api', name: 'api', port: 8080, path: '/', ok: true, status: 200, contentType: 'text/html', ms: 14 }, { sandbox: 'api', name: 'api', port: 5173, path: '/app', ok: false, refusal: 'not-listening', error: 'connection refused' }] }],
      ['GET', '/runs/1/ports/api/8080', { ok: true, status: 200, contentType: 'text/html', ms: 11, path: '/' }],
      ['GET', '/runs/1/asks$', { asks: [{ id: 1, seq: 1, source: 'human', who: 'admin', text: 'Clean up the orders, then a one-page report.', at: now - 600, live: true }, { id: 2, seq: 2, source: 'human', who: 'admin', text: 'Late orders count as open too.', at: now - 60, live: true }] }], ...(o.routes || [])] }; // (a scene's own last: they win)
};

const at = (...kinds) => ({ hash: 'c=1', nav: [{ kind: 'chat', run: 1 }, ...kinds.map((k) => (typeof k === 'string' ? { kind: k, run: 1 } : { run: 1, ...k }))] });
const tap = (t, p, extra = {}) => ({ tap: { t, p, ...extra } }), ev = (t, p, type, payload = {}) => ({ event: [{ t, p }, type, payload] });
const push = (entry) => ({ call: ['openScreen', entry] });
const fail = (re, status = 502) => [['GET', re, { error: 'the workspace is starting up: try again' }, status]];
const callId = (id) => ({ kind: 'call', run: 1, id: `c${id}` });
const LISTS = { t: 'list' };
void LISTS;
const SCENES = {
  files: [at('files'), []],
  'files-filter': [at('files'), [ev('picker', { style: 'chips' }, 'change', { value: 'pictures' })]],
  'files-pictures-between': [at('files'), [], { files: FILES.filter((f) => !/orders|error/.test(f.path)).concat(row('shots/what-they-show.md', 700, 20 * MIN)) }],
  'files-search': [at('files'), [ev('screen', { title: 'Files' }, 'search', { value: 'orders' })]],
  'files-search-none': [at('files'), [ev('screen', { title: 'Files' }, 'search', { value: 'zebra' })]],
  'files-picking': [at('files'), [tap('button', { label: 'Select' }), ev('list', { selecting: true }, 'select', { keys: ['dir:data/', 'brief.pdf'] })]],
  'files-deleted': [at('files'), [tap('button', { label: 'Delete' }, { in: { t: 'row', p: { title: 'brief.pdf' } } })]],
  'files-empty': [at('files'), [], { files: [] }],
  'files-loading': [at('files'), [], { routes: [['GET', '/runs/1/files$', null, 'never']] }],
  'files-failed': [at('files'), [], { routes: fail('/runs/1/files$') }],
  'files-viewer': [at('files'), [], { access: 'viewer' }],
  'files-thousand': [at('files'), [], { files: Array.from({ length: 1000 }, (_, i) => row(`src/pkg${String(i % 40).padStart(2, '0')}/file-${i}.go`, 900 + i, i * 60)) }],
  'file-markdown': [at('files', { kind: 'file', path: 'notes/plan.md' }), []],
  'file-code': [at('files', { kind: 'file', path: 'scripts/clean_orders.py' }), []],
  'file-code-edit': [at('files', { kind: 'file', path: 'scripts/clean_orders.py' }), [tap('button', { label: 'Edit' })]],
  'file-table': [at('files', { kind: 'file', path: 'data/orders-2026.csv' }), []],
  'file-edit': [at('files', { kind: 'file', path: 'notes/plan.md' }), [tap('button', { label: 'Edit' }), ev('field', { kind: 'multiline' }, 'input', { value: PLAN.replace('three', '3') + '\nAsk Dana first.\n' })]],
  'file-moved': [at('files', { kind: 'file', path: 'notes/plan.md' }), [tap('button', { label: 'Edit' }), ev('field', { kind: 'multiline' }, 'input', { value: PLAN + '\nAsk Dana first.\n' }),
    { call: ['route', 'PUT', '/runs/1/file$', { error: 'version conflict: you edited v6 but the file is now v7' }, 409] }, { call: ['route', 'GET', '/runs/1/files$', FILES.map((f) => (f.path === 'notes/plan.md' ? { ...f, version: 7 } : f))] }, tap('button', { label: 'Save' })]],
  'file-new': [at('files'), [tap('button', { label: 'New file' }), ev('field', { label: 'Name' }, 'input', { value: 'notes/plan.md' })]],
  'file-loading': [at('files', { kind: 'file', path: 'notes/plan.md' }), [], { routes: [['GET', '/runs/1/file\\?', null, 'never']] }],
  versions: [at('files', { kind: 'file', path: 'notes/plan.md' }), [tap('button', { label: 'Versions' })]],
  'version-changes': [at('files', { kind: 'file', path: 'notes/plan.md' }), [tap('button', { label: 'Versions' }), tap('row', null, { has: 'Version 4' })]],
  document: [at('files'), [tap('row', { title: 'q3-report.html' })]],
  memory: [at('memory'), []],
  'memory-edit': [at('memory'), [tap('row', { title: 'goal' })]],
  'memory-add': [at('memory'), [tap('button', { label: 'Add' })]],
  'memory-empty': [at('memory'), [], { memory: {} }],
  skills: [{ nav: [{ kind: 'skills' }] }, []],
  skill: [{ nav: [{ kind: 'skills' }] }, [tap('row', { title: 'weekly-report' })]],
  task: [at('task'), []],
  'call-json': [at(), [push(callId('c1'))]],
  'call-json-open': [at(), [push(callId('c1')), tap('row', { title: '1' }), tap('row', { title: 'lines' })]],
  'call-command': [at(), [push(callId('c2'))]],
  'call-edit': [at(), [push(callId('c3'))]],
  'call-long': [at(), [push(callId('c4'))]],
  'call-picture': [at(), [push({ kind: 'call', run: 1, id: 'cv1' })]],
  media: [at(), [push({ kind: 'media', run: 1, filter: 'all' })]],
  'media-one': [at(), [push({ kind: 'media', run: 1, filter: 'all' }), { event: [{ t: 'files' }, 'open', { id: 'cv3:0' }] }]],
  sandboxes: [{ hash: 'c=1', nav: [{ kind: 'chat', run: 1 }, { kind: 'sandboxes' }] }, [{ wait: 50 }]],
  'sandboxes-empty': [{ hash: 'c=1', nav: [{ kind: 'chat', run: 1 }, { kind: 'sandboxes' }] }, [{ wait: 50 }], { sandboxes: [] }],
  'sandbox-one': [{ hash: 'c=1', nav: [{ kind: 'chat', run: 1 }, { kind: 'sandboxes' }] }, [{ wait: 50 }, tap('row', { title: 'api' })]],
  'sandbox-here': [at(), [{ wait: 50 }, push({ kind: 'sandbox' })]],
  'sandbox-new': [at(), [{ wait: 50 }, push({ kind: 'sandboxNew', f: {}, bind: true })]],
  'sandbox-share': [at(), [{ wait: 50 }, push({ kind: 'sandboxShare', ref: `${MGR}|api`, f: {} })]],
  ports: [at(), [{ wait: 50 }, push({ kind: 'ports', run: 1, ref: `${MGR}|api`, name: 'api' }), { wait: 50 }]],
  live: [at(), [{ wait: 50 }, push({ kind: 'live', run: 1, det: { sandbox: 'api', name: 'api', port: 8080, path: '/' } }), { wait: 50 }]],
  terminal: [at(), [{ wait: 50 }, push({ kind: 'sandbox' }), tap('row', { title: 'Terminal' })]],
  terminals: [at(), [{ wait: 50 }, push({ kind: 'sandbox' }), tap('row', { title: 'Terminal' }), tap('button', { label: 'New shell' })]],
};

const treesDir = join(OUT, 'trees');
rmSync(treesDir, { recursive: true, force: true });
mkdirSync(treesDir, { recursive: true });
let n = 0;
const pic = (src) => (typeof src === 'string' && /\/(thumb|raw)\?/.test(src) ? svg([...src.replace(/&w=\d+/, '')].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 9973, 7)) : src);
const pictures = (x) => { if (x && typeof x === 'object') { const p = x.p || {}; if (x.t === 'image') { p.src = pic(p.src); delete p.low; } if (p.picture && p.picture.src) p.picture.src = pic(p.picture.src); if (Array.isArray(p.files)) for (const f of p.files) if (/^image/.test(f.mime || '')) { f.src = pic(f.src); if (f.low) f.low = pic(f.low); } for (const c of x.c || []) pictures(c); } return x; };
let bad = 0;
await Promise.all(Object.entries(SCENES).map(async ([name, [state, steps, change]]) => {
  if (only && !only.split(',').some((o) => (o.endsWith('$') ? name === o.slice(0, -1) : name.startsWith(o)))) return;
  n++;
  let r;
  try {
    r = await runNative({ caps: { ...FULL, width: wide ? 'regular' : 'compact' }, entry: join(TPL, 'native.js'), data: { now: NOW, self: 'apps/agent', setup: join(here, 'native-stub.mjs'), seed: seed(change) }, steps: [{ wait: 50 }, ...steps, { wait: 100 }], state });
  } catch (e) { bad++; console.error(`${name}: ${String(e.message).split('\n')[0]}`); return; }
  const problems = [...r.errors.map((e) => e.message), ...r.diagnostics.filter((d) => d.level !== 'info').map((d) => d.message)];
  if (problems.length) { bad++; console.error(`${name}: ${problems.join('; ')}`); }
  writeFileSync(join(treesDir, `ag-${name}.json`), JSON.stringify({ v: 1, root: pictures(r.tree.root) }));
}));
console.log(`${n} scenes`);
const shots = spawnSync(process.execPath, [join(ROOT, 'native/tools/shots.mjs'), '--trees', treesDir, '--only', 'ag-', '--out', join(OUT, 'png'), '--texts', opt('--texts', 'default'), '--schemes', opt('--schemes', 'light,dark'), '--size', SIZE, ...(argv.includes('--sheet') ? ['--sheet'] : [])], { stdio: 'inherit' });
if (shots.status) console.error(`shots.mjs exited ${shots.status}`);
process.exit(bad ? 1 : 0);

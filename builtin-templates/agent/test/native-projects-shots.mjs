// native-projects-shots.mjs — pictures of the native view's Projects, runs
// and workflows, as native-shots.mjs draws the rest (the same options): a
// project with weeks of work in it (projects-full.mjs), each screen full,
// empty, loading and failing.
//
//   PLAYWRIGHT_DIR=~/lcad-wasm node test/native-projects-shots.mjs [--out dir] [--only a,b] [--texts default,large] [--size WxH] [--full]
import { mkdirSync, writeFileSync, rmSync } from 'node:fs';
import { join, dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { tmpdir } from 'node:os';

const here = dirname(fileURLToPath(import.meta.url)), TPL = join(here, '..'), ROOT = resolve(TPL, '..', '..');
const { runNative } = await import(join(ROOT, 'hack/xbn/node.mjs'));
const { FULL } = await import(join(ROOT, 'hack/agent-template-native-caps.mjs'));
const { installHooks } = await import(join(ROOT, 'hack/xbn/hooks.mjs'));
installHooks();
const { fullSeed } = await import('./projects-full.mjs');
const { teamSeed } = await import('./projects-more-stub.mjs');
const { fixtures } = await import('./workflow-fixtures.mjs');

const argv = process.argv.slice(2);
const opt = (name, dflt) => { const i = argv.indexOf(name); return i >= 0 ? argv[i + 1] : dflt; };
const OUT = resolve(opt('--out', join(tmpdir(), 'agent-projects-shots'))), only = opt('--only', ''), size = opt('--size', '390x844');
const NOW = Date.UTC(2026, 8, 21, 14, 13), SEC = NOW / 1000;
// (the clock shots.mjs draws with)
const F = fixtures(SEC);

const tap = (m) => ({ tap: m }), W = (ms = 80) => ({ wait: ms });
const btn = (label) => ({ t: 'button', p: { label } });
const row = (title) => ({ t: 'row', p: { title } });
const chip = (value) => ({ event: [{ t: 'picker', p: { style: 'chips' }, in: { t: 'screen', p: { title: 'Storefront' } } }, 'change', { value }] });
const full = (x = {}) => () => fullSeed(NOW, x);

const ROOTRUN = { id: 9, rootId: 9, parentId: 0, title: 'Move the handlers', status: 'running' };
const flowSeed = (detail) => () => ({ me: { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 }, runs: [ROOTRUN],
  views: { 9: { access: 'owner', run: ROOTRUN, messages: [{ id: 1, runId: 9, seq: 1, role: 'user', content: 'Move every handler to the new router', created: SEC - 1400 },
    { id: 2, runId: 9, seq: 2, role: 'assistant', content: '', created: SEC - 1390, toolCalls: [{ id: 'w1', type: 'function', function: { name: 'workflow', arguments: JSON.stringify({ script: detail.script }) } }] },
    { id: 3, runId: 9, seq: 3, role: 'tool', content: `workflow #${detail.id} started`, toolCallId: 'w1', name: 'workflow', created: SEC - 1389 }],
  links: [{ id: 1, parentId: 9, childId: detail.id, toolCallId: 'w1', mode: 'bg', state: 'running', label: '', result: '', created: SEC - 1389, child: { id: detail.id, parentId: 9, rootId: 9, status: 'awaiting', engine: 'workflow' } }] } },
  routes: [['GET', `/runs/${detail.id}/workflow$`, detail], ['GET', '/runs/9/tree$', { root: 9, nodes: tree(), totals: { nodes: 9, byStatus: { running: 3, blocked: 1, done: 4, error: 1 }, promptTokens: 1210000, completionTokens: 81000, llmCalls: 214 } }]] });
function tree() {
  const n = (id, parentId, depth, title, status, o = {}) => ({ id, parentId, depth, title, status, created: SEC - 1400 + id, updated: SEC - 30, promptTokens: 40000 * (id % 7 + 1), completionTokens: 2000 * id, ...o });
  return [n(9, 0, 0, 'Move the handlers', 'running', { now: 'Wait for the workflow' }), n(31, 9, 1, 'migrate-handlers', 'running', { engine: 'workflow', workflow: { name: 'migrate-handlers', state: 'running', agents: 60, done: 33, failed: 4, running: 9, queued: 14 } }),
    n(12, 9, 1, 'Read the router\'s documentation', 'done', { result: 'Three things change.' }), n(13, 9, 1, 'Which handlers need a session', 'running', { now: 'Read internal/auth/session.go' }), n(14, 13, 2, 'Look at the tests for sessions', 'running', { now: 'grep "TestSession"' }),
    n(15, 9, 1, 'Write the change log', 'blocked', { blockReason: 'dep', blockedOn: [31], promptTokens: 0, completionTokens: 0 }), n(16, 9, 1, 'Measure the old router', 'error', { result: 'The benchmark did not build: undefined: mux.Handler' }), n(17, 9, 1, 'List the routes', 'done'), n(18, 9, 1, 'Find who calls the old API', 'done')];
}

const TASK = 'proj=7';
const open = (title) => [W(), tap(row(title)), W(120)];
const SCENES = {
  projects: ['proj', [W(120)], full()],
  'projects-empty': ['proj', [W(120)], () => ({ ...fullSeed(NOW), projects: [], needs: [] })],
  board: [TASK, [W(200)], full()],
  'board-done': [TASK, [W(120), { event: [{ t: 'section', p: { title: 'Done' } }, 'toggle', { collapsed: false }] }, W()], full()],
  'board-empty': [TASK, [W(120)], () => { const s = fullSeed(NOW, { needs: [], coordinator: {} }); s.tasks = { ...s.tasks, 7: [] }; s.routes[0] = ['GET', '/projects/7/needs$', { items: [] }]; return s; }],
  'board-loading': ['proj', [W(120), { call: ['hold', '/projects/7/'] }, tap(row('Storefront')), W(60)], full()],
  'board-failing': ['proj', [W(120), { call: ['route', 'GET', '/projects/7(/tasks.*)?$', { error: 'the agent is restarting' }, 503] }, tap(row('Storefront')), W(120)], full()],
  feed: [TASK, [W(), chip('feed'), W(120)], () => ({ ...fullSeed(NOW), prefs: { 'project-seen': { 7: 36 } } })],
  wiki: [TASK, [W(), chip('wiki'), W(120)], full()],
  'wiki-page': [TASK, [W(), chip('wiki'), W(120), tap(row('Start here')), W(120)], full()],
  team: [TASK, [W(), chip('team'), W(120)], full()],
  'new-task': [TASK, [W(), tap(btn('New task')), W(60), { input: [{ t: 'field', p: { kind: 'multiline' } }, 'Show how many are left when fewer than five are in stock.\nOnly on the product page.'] }, W(60)], full()],
  issues: [TASK, [W(), tap(btn('Tasks from issues')), W(120), { event: [{ t: 'list', p: { selecting: true } }, 'select', { keys: ['acme/web#11'] }] }, W(60)], full()],
  'task-ready': [TASK, [...open('Prices in cents, everywhere'), W(200)], full()],
  'task-running': [TASK, [...open('Move the checkout\'s address form to the new validation rules and keep the old error texts'), W(200)], full()],
  'task-failed': [TASK, [...open('Dark mode for the checkout'), W(200)], full()],
  'task-next': [TASK, [...open('Translate the receipts'), W(200)], full()],
  change: [TASK, [...open('Prices in cents, everywhere'), W(100), tap(row('total.ts')), W(120)], full()],
  'change-files': [TASK, [...open('Prices in cents, everywhere'), W(100), tap(row('total.ts')), W(120), tap(btn('All files')), W(60)], full()],
  'send-back': [TASK, [W(), { tap: { t: 'button', p: { label: 'Send back' }, in: row('Dark mode for the checkout') } }, W(60)], full()],
  job: [TASK, [...open('Dark mode for the checkout'), W(200), tap(row('unit tests (node 22)')), W(120)], () => { const s = fullSeed(NOW); s.routes.push(['GET', '/ci/jobs/2/log', { text: LOG, bytes: LOG.length, from: 0, complete: true, truncated: true, url: '' }],
    ['GET', '/ci/checks/2/annotations', { items: [{ path: 'src/checkout/total.test.tsx', startLine: 41, endLine: 41, level: 'failure', title: '', message: 'expected rgb(255, 255, 255) to have a contrast of 4.5 with rgb(196, 196, 196), got 1.7' }], next: '' }]); return s; }],
  status: [TASK, [W(), tap(btn('Status')), W(120)], full()],
  settings: [TASK, [W(), tap(btn('Project settings')), W(120)], full()],
  'settings-tasks': [TASK, [W(), tap(btn('Project settings')), W(120), tap(row('Tasks')), W()], full()],
  'settings-repo': [TASK, [W(), tap(btn('Project settings')), W(120), tap(row('acme/api')), W()], full()],
  'task-chat': [TASK, [W(), tap(row('Clean up the staging database')), W(120)], full()],
  'task-chat-asks': ['c=119', [W(120)], full()],
  'task-chat-ready': [TASK, [...open('Prices in cents, everywhere'), tap({ t: 'row', p: { icon: 'chat' } }), W(120)], full()],
  'new-project': ['proj', [W(), tap(btn('New project')), W(150), { event: [{ t: 'list', p: { selecting: true } }, 'select', { keys: ['acme/web'] }] }, W(60)], full()],
  'new-project-more': ['proj', [W(), tap(btn('New project')), W(150), { event: [{ t: 'list', p: { selecting: true } }, 'select', { keys: ['acme/web'] }] }, W(60), tap({ t: 'row', p: { icon: 'sliders' } }), W(60)], full()],
  runs: ['c=9', [W(120), tap({ t: 'button', p: { icon: 'branch' } }), W(120)], flowSeed({ ...F.big.detail, id: 31 })],
  'team-board': ['proj=9', [W(200)], () => ({ ...teamSeed(), partition: 'user:alice' })],
  'team-review': ['proj', [W(160), tap(row('Docs site')), W(200)], () => ({ ...teamSeed(), partition: 'user:alice' })],
  'flow-card': ['c=9', [W(200)], flowSeed({ ...F.big.detail, id: 31 })],
  flow: ['c=9', [W(120), { event: [{ t: 'toolcard' }, 'open', {}] }, W(120)], flowSeed({ ...F.big.detail, id: 31 })],
  'flow-small': ['c=9', [W(120), { event: [{ t: 'toolcard' }, 'open', {}] }, W(120)], flowSeed(F.small.detail)],
  'flow-done': ['c=9', [W(120), { event: [{ t: 'toolcard' }, 'open', {}] }, W(120)], flowSeed(F.done.detail)],
  'flow-failed': ['c=9', [W(120), { event: [{ t: 'toolcard' }, 'open', {}] }, W(120)], flowSeed(F.failed.detail)],
};
const LOG = [...Array.from({ length: 30 }, (_, i) => ` ✓ src/cart/${['total', 'voucher', 'line', 'store'][i % 4]}.test.ts (${3 + i} tests) ${12 + i * 3}ms`), '', ' FAIL  src/checkout/total.test.tsx > the total can be read on the dark page',
  'AssertionError: expected rgb(255, 255, 255) to have a contrast of 4.5 with rgb(196, 196, 196), got 1.7', '    at src/checkout/total.test.tsx:41:22', '', ' Tests  2 failed | 309 passed (311)', '##[error]Process completed with exit code 1.'].join('\n');

const trees = join(OUT, 'trees');
rmSync(trees, { recursive: true, force: true });
mkdirSync(trees, { recursive: true });
let bad = 0;
const playing = (fn) => fn().catch((e) => ({ fatal: e.message || String(e) })); // a step that finds nothing: said, the rest go on
for (const [name, [hash, steps, seed]] of Object.entries(SCENES)) {
  if (only && !only.split(',').some((o) => name === o || (o.endsWith('*') && name.startsWith(o.slice(0, -1))))) continue;
  const compact = Number(size.split('x')[0]) < 700;
  const r = await playing(() => runNative({ caps: { ...FULL, width: compact ? 'compact' : 'regular' }, entry: join(TPL, 'native.js'), data: { now: NOW, self: 'apps/agent', setup: join(here, 'native-projects-stub.mjs'), seed: seed() },
    steps: [...steps, W(200)], state: { hash } }));
  if (r.fatal) { bad++; console.error(`${name}: ${String(r.fatal).split('\n')[0]}`); continue; }
  const problems = [...r.errors.map((e) => e.message), ...r.diagnostics.filter((d) => d.level !== 'info').map((d) => d.message)];
  if (problems.length) { bad++; console.error(`${name}: ${problems.join('; ')}`); }
  writeFileSync(join(trees, `${name}.json`), JSON.stringify({ v: 1, root: r.tree.root }));
}
const shots = spawnSync(process.execPath, [join(ROOT, 'native/tools/shots.mjs'), '--fixtures', trees, '--trees', trees, '--out', join(OUT, 'png'), '--texts', opt('--texts', 'default'), '--schemes', opt('--schemes', 'light,dark'), '--size', size,
  ...(argv.includes('--full') ? ['--full'] : [])], { stdio: 'inherit' });
process.exit(bad || shots.status ? 1 : 0);

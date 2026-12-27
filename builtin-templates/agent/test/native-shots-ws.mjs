// native-shots-ws.mjs — a workspace agent's conversation in the app, drawn
// by the reference renderer (as native-shots.mjs draws the template's): the
// seeds of the web page's own fake backend, a turn at work, one done.
//
//   PLAYWRIGHT_DIR=~/lcad-wasm node test/native-shots-ws.mjs --out <dir> [--only name] [--texts default,large] [--size WxH]
import { mkdirSync, writeFileSync } from 'node:fs';
import { join, dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';

const here = dirname(fileURLToPath(import.meta.url)), ROOT = resolve(here, '../../..');
const { run, talking, seedOf, app } = await import(join(ROOT, 'hack/agent-template-ws-run.mjs'));
const { msg, call } = await import('./ws-stub.mjs');
const { SCENES: COMPACTED } = await import('./compacted-seeds.mjs');
const argv = process.argv.slice(2), opt = (n, d) => { const i = argv.indexOf(n); return i >= 0 ? argv[i + 1] : d; };
const OUT = resolve(opt('--out', 'ws-shots')), size = opt('--size', '390x844'), wide = Number(size.split('x')[0]) >= 700;

const none = { requests: [], agents: [], briefs: [], plan: [], refusals: [] };
const turn = (live) => {
  const c = (id, name, args) => call(id, name, args);
  const m = [msg(1, 'user', 'Which orders are late, and is anybody working on it?'),
    msg(2, 'assistant', 'I will look at what holds them first.', { toolCalls: [c('a', 'workspace_map', { filter: 'orders' })] }), msg(3, 'tool', 'This session: 3 tiles in 2 orgs connected', { toolCallId: 'a', name: 'workspace_map' }),
    msg(4, 'assistant', '', { toolCalls: [c('b', 'tile_api_doc', { tile: 'sales/orders' }), c('d', 'tile_call', { tile: 'sales/orders', method: 'GET', path: '/late' })] }), msg(5, 'tool', 'GET /late', { toolCallId: 'b', name: 'tile_api_doc' }), msg(6, 'tool', '[{"id":17}]', { toolCallId: 'd', name: 'tile_call' }),
    msg(7, 'assistant', '', { toolCalls: [c('e', 'tile_agents', {})] }), msg(8, 'tool', live ? '(running…)' : 'one works on sales/orders', { toolCallId: 'e', name: 'tile_agents' })];
  if (!live) m.push(msg(9, 'assistant', 'Three orders are late:\n\n- **17**, Acme, by nine days\n- **21**, Globex, by four\n- **30**, Initech, by two\n\nThe agent of **Orders** is on the first: it found that the export stopped on Tuesday.'));
  return { messages: m };
};
// two turns summarised as the person asked, in the second the last answer came; then what became of a request
const T1 = Math.floor(Date.now() / 1000) - 600, m = (id, role, content, x = {}) => ({ id, seq: id, runId: 1, role, content, created: T1 + id, ...x });
const look = (id, x) => [m(id, 'assistant', '', { toolCalls: [call('k' + id, 'workspace_map', {})], ...x }), m(id + 1, 'tool', '3 tiles', { toolCallId: 'k' + id, name: 'workspace_map', ...x })];
const past = { compacted: true };
const summarised = { messages: [m(1, 'user', 'What tiles do I have?', past), ...look(2, past), m(4, 'assistant', 'You have 43 tiles connected in this session, among them Orders and Invoices.', past), m(5, 'user', 'And which of them keeps the orders?'), ...look(6),
  m(8, 'assistant', 'Orders does, in Sales.'), m(20, 'user', 'Set the note in Note to "allowed once"'), m(21, 'assistant', 'I have asked to set the note. Nothing has changed yet.'),
  m(30, 'user', '[workspace updates — 15:25 — xbin and tile agents reporting, not your person]\nrequest 1: approved, and it ran'), m(31, 'assistant', 'Done — you approved it, and it ran.')],
  steps: [{ id: 5, runId: 1, seq: 4, kind: 'compaction', detail: JSON.stringify({ messages: 4, reason: 'asked' }), created: T1 + 8 }], summaries: [{ step: 5, id: 1, uptoSeq: 4, messages: 4, at: T1 + 8, text: 'They asked what tiles there are.' }] };
const SCENES = {
  summarised: [seedOf({ cards: { 1: none }, views: { 1: summarised } }), []],
  talking: [talking(), []],
  done: [seedOf({ cards: { 1: none }, views: { 1: turn(false) } }), []],
  live: [seedOf({ cards: { 1: none }, views: { 1: { ...turn(true), run: { id: 1, status: 'running' } } } }), []],
  empty: [seedOf(), []],
  ...Object.fromEntries(Object.entries(COMPACTED).map(([k, v]) => [`compacted-${k}`, [seedOf({ cards: { 1: none }, views: { 1: v() } }), []]])), // a compaction's line in each of its states
  open: [seedOf({ cards: { 1: none }, views: { 1: turn(false) } }), [{ event: { k: { t: 'steps' }, type: 'toggle', payload: { open: true } } }]],
};
const trees = join(OUT, 'trees');
mkdirSync(trees, { recursive: true });
for (const [name, [seed, steps]] of Object.entries(SCENES).filter(([n]) => n.startsWith(opt('--only', '')))) {
  const r = await run(seed, [...steps, { wait: 200 }], { caps: app(wide ? 'regular' : 'compact') });
  writeFileSync(join(trees, `ws-${name}.json`), JSON.stringify({ v: 1, root: r.tree.root }));
}
const s = spawnSync(process.execPath, [join(ROOT, 'native/tools/shots.mjs'), '--fixtures', join(OUT, 'none'), '--trees', trees, '--out', join(OUT, 'png'), '--texts', opt('--texts', 'default'), '--schemes', 'light,dark', '--size', size], { stdio: 'inherit' });
process.exit(s.status || 0);

// native-shots-auto.mjs — screenshots of the Automations place in the app: the
// list (full, one kind, empty, loading, failing), a schedule, a watcher, a
// trigger and a channel in each of their states, their forms, the settings'
// pages, and the tile's card at its sizes. As native-shots.mjs (the
// conversation and the lists): native.js in node against backend.mjs's STUB,
// the trees drawn by the reference renderer. LOOK at the pictures.
//
//   PLAYWRIGHT_DIR=~/lcad-wasm node test/native-shots-auto.mjs [--out dir] [--only name,…] [--texts default,large] [--schemes light,dark] [--size WxH] [--sheet]
import { mkdirSync, writeFileSync, rmSync } from 'node:fs';
import { join, dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { spawnSync } from 'node:child_process';
import { tmpdir } from 'node:os';

process.env.TZ = 'UTC'; // the person's clock, which a cron line's words depend on, and the pictures' (native/tools/shots.mjs)
const here = dirname(fileURLToPath(import.meta.url));
const TPL = join(here, '..'), ROOT = resolve(TPL, '..', '..');
const { runNative } = await import(join(ROOT, 'hack/xbn/node.mjs'));
const { FULL, OLD } = await import(join(ROOT, 'hack/agent-template-native-caps.mjs'));
const argv = process.argv.slice(2);
const opt = (name, dflt) => { const i = argv.indexOf(name); return i >= 0 ? argv[i + 1] : dflt; };
const OUT = resolve(opt('--out', join(tmpdir(), 'agent-native-shots-auto'))), only = opt('--only', '');
const SIZE = opt('--size', '390x844'), wide = Number(SIZE.split('x')[0]) >= 700;

const NOW = Date.UTC(2026, 8, 21, 14, 13, 20), now = NOW / 1000, MIN = 60, HOUR = 3600, DAY = 86400; // (what the pictures' clock says)
const ME = { kind: 'user', user: 'admin', level: 'terminal', manager: true, halted: false, epochMs: 0 };
const sched = (id, name, cron, goal, o = {}) => ({ kind: 'schedule', id, name, access: 'owner', owner: 'admin', visibility: 'private', enabled: true, mode: 'isolated', runs: 12, lastStatus: 'ok', lastRunAt: now - DAY, config: { cron, goal, toolset: 'private', class: 'internal' }, ...o });
const last = (text, ago, run = 40) => ({ run, text, ms: NOW - ago * 1000 });
const AUTOS = [
  sched(1, 'Morning digest', '0 9 * * 1-5', 'Summarise what changed overnight in the repositories, the calendar and my mail. Three lines each, what needs me first. Link what you mention.', { next: now + 18.777778 * HOUR, lastRunAt: now - 5.2 * HOUR, unread: 1, last: last('Three pull requests wait for you. The Globex contract came back signed, and Friday’s review moved to 14:00.', 5.2 * HOUR) }),
  sched(2, 'Overdue invoices', '0 */2 * * *', 'Find invoices past their date.', { next: now + 106.666667 * MIN, lastRunAt: now - 73 * MIN, last: last('Two are overdue: Acme 4 200, Initech 960.', 73 * MIN), runs: 214 }),
  sched(3, 'Nightly import', '0 3 * * *', 'Import yesterday’s orders and flag anything unusual.', { next: now + 12.777778 * HOUR, lastRunAt: now - 11.2 * HOUR, lastStatus: 'error: the warehouse answered 502 three times', last: last('Imported 318 orders.', 35 * HOUR), runs: 31 }),
  sched(4, 'Quarterly report for the people who run the warehouse in the north, with every figure compared', '0 8 1 1,4,7,10 *', 'Write it.', { next: now + 9.7 * DAY, lastRunAt: 0, lastStatus: '', runs: 0 }),
  sched(5, 'Release notes', 'CRON_TZ=America/New_York 0 9 * * 5', 'Collect what was merged.', { next: now + 3.95 * DAY, visibility: 'team', state: 'running', lastRunAt: now - 40, last: last('v2.3 has 14 changes.', 7 * DAY) }),
  { ...sched(6, 'Price of ACME', '*/15 * * * *', 'Watch the price of ACME. Tell me when it is below 100.', { next: now + 1.7 * MIN, lastRunAt: now - 13 * MIN, last: last('It fell to 104, the lowest this month.', 3 * HOUR), runs: 1, currentRun: 61, mode: '' }), kind: 'watcher' },
  { ...sched(7, 'Certificate expiry', '0 7 * * 1', 'x', { access: 'oversee', owner: 'bob', config: undefined, summary: '0 7 * * 1', next: now + 6.6 * DAY, lastRunAt: now - 7 * HOUR, runs: 0 }), kind: 'watcher' },
  sched(8, 'Weekly plan', '0 17 * * 0', 'Plan the week.', { enabled: false, lastRunAt: now - 15 * DAY, last: last('Four meetings, two of them could be a message.', 15 * DAY) }),
  { kind: 'trigger', id: 6, name: 'Deploys', access: 'owner', owner: 'admin', visibility: 'private', enabled: true, runs: 4, mode: 'isolated', lastRunAt: now - 600, lastStatus: 'ok', summary: 'a push from apps/webhooks (deploy…), a new run each time', last: last('v2.3.1 went out, no errors in the first ten minutes.', 540),
    config: { name: 'Deploys', source: 'push', sourceRef: 'apps/webhooks', match: 'deploy', toolset: 'web', class: 'web', dataClass: 'public', goal: 'Check the {{topic}} deploy and say what changed.', mode: 'isolated', maxPerHour: 30 } },
  { kind: 'trigger', id: 9, name: 'Meeting briefs', access: 'owner', owner: 'admin', visibility: 'private', enabled: true, runs: 0, mode: 'isolated', attention: 1, lastStatus: 'needs-grant: add {"target": "res:apps/calendar/bus", "role": "reader"} to uses', summary: 'an event on res:apps/calendar/bus',
    config: { source: 'bus', sourceRef: 'res:apps/calendar/bus', match: '', toolset: 'private', class: 'internal', dataClass: 'private', goal: 'Brief me before each meeting.', mode: 'isolated', maxPerHour: 30 } },
  { kind: 'channel', id: 5, name: 'Acme Slack', access: 'owner', owner: 'admin', visibility: 'team', enabled: true, runs: 9, mode: 'active', attention: 2, summary: 'Acme on slack, via apps/slack-bridge', last: last('The invoice is on its way.', 22 * MIN),
    config: { adapter: 'apps/slack-bridge', platform: 'slack', accountName: 'Acme', botName: 'agentbot', connected: true, lastSeen: now - 20 * MIN, pendingPeers: 2, failedDeliveries: 1, policy: { dm: { policy: 'pairing' }, privateLane: true, groups: { policy: 'allowlist', allow: ['C0123', 'C0456'] } } } },
  { kind: 'channel', id: 7, name: 'Support on Telegram', access: 'owner', owner: 'admin', visibility: 'team', enabled: true, runs: 2, mode: 'active', summary: 'Support on telegram, via apps/telegram-bridge', last: last('We open at nine.', 3 * DAY),
    config: { adapter: 'apps/telegram-bridge', platform: 'telegram', accountName: 'Support', connected: false, lastSeen: now - 9 * HOUR, pendingPeers: 0, failedDeliveries: 0, policy: {} } },
];
const CLAIM = { kind: 'channel', id: 8, name: 'globex on discord', access: 'claim', enabled: false, runs: 0, mode: 'unclaimed', attention: 1, summary: 'Globex on discord, via apps/discord-bridge', config: { adapter: 'apps/discord-bridge', platform: 'discord', accountName: 'Globex', connected: true, lastSeen: now - 60 } };
const run = (id, ago, o = {}) => ({ id, title: '⏱ Morning digest', status: 'idle', activityMs: NOW - ago * 1000, access: 'owner', origin: 'schedule', ...o });
const said = (text) => ({ last: { role: 'assistant', text, ms: NOW } });
const RUNS = {
  1: [run(40, 5.2 * HOUR, { unread: true, ...said('Three pull requests wait for you. The Globex contract came back signed, and Friday’s review moved to 14:00.') }), run(39, 29.2 * HOUR, said('Quiet night. One failed build on main, fixed at 02:10.')),
    run(38, 3.2 * DAY, { status: 'error', result: 'llm-gw: 502 bad gateway' }), run(37, 4.2 * DAY, said('Five new mails, none urgent.')), run(36, 5.2 * DAY, said('Dana asks for the Q3 figures by Thursday.'))],
  3: [run(41, 11.2 * HOUR, { title: '⏱ Nightly import', status: 'error', result: 'the warehouse answered 502 three times' }), run(42, 35 * HOUR, { title: '⏱ Nightly import', ...said('Imported 318 orders.') })],
  5: [run(51, 22 * MIN, { title: 'Dana', origin: 'channel', ...said('The invoice is on its way.') }), run(52, 5 * HOUR, { title: 'general', origin: 'channel', ...said('The build is green again.') })],
  6: [run(61, 540, { title: '⚡ Deploys', origin: 'trigger', ...said('v2.3.1 went out, no errors in the first ten minutes.') }), run(62, 26 * HOUR, { title: '⚡ Deploys', origin: 'trigger', ...said('v2.3.0 went out; one retry in the importer.') })],
};
const ROUTES = [
  ['GET', '/triggers/unmatched$', { items: [{ from: 'apps/webhooks', name: 'release', count: 3, at: now - 2 * HOUR }] }],
  ['GET', '/triggers/6/events$', { events: [{ eventId: 'e1', topic: 'deploy.prod', at: now - 600, accepted: true, runId: 61 }, { eventId: 'e2', topic: 'deploy.staging', at: now - 700, accepted: false, reason: 'rate' }, { eventId: 'e3', topic: 'deploy.prod', at: now - 26 * HOUR, accepted: true, runId: 62 }] }],
  ['GET', '/triggers/9/events$', { events: [] }],
  ['GET', '/channels/\\d+/peers$', { peers: [] }],
  ['GET', '/channels/\\d+/sessions$', { sessions: [] }],
  ['GET', '/channels/\\d+/outbox', { items: [] }],
  ['GET', '/channels/5/peers$', { peers: [{ peerId: 'U777', name: 'Ann Lee', state: 'pending', codeExpires: now + 48 * MIN }, { peerId: 'U778', state: 'pending', codeExpires: now + 12 * MIN },
    { peerId: 'U100', name: 'Dana Fox', state: 'allowed', trusted: true, xbinUser: 'dana', linkedAt: now - 9 * DAY }, { peerId: 'U101', name: 'Marek', state: 'allowed' }, { peerId: 'U102', name: 'spam bot', state: 'blocked' }] }],
  ['GET', '/channels/5/sessions$', { sessions: [{ key: 'chan:5:dm:U100', runId: 51, lastIn: now - 22 * MIN }] }],
  ['GET', '/channels/5/outbox\\?state=failed$', { items: [{ id: 3, kind: 'answer', body: { text: 'Here is the offer you asked for, with the discount applied to all forty seats.' }, error: 'channel_not_found' }] }],
  ['GET', '/config$', { models: { general: 'apps/llm|qwen3-32b', code: 'apps/llm|qwen3-coder' }, system: 'Be brief. Say what you did.', tokenBudget: 200000, maxIters: 40, toolTimeout: 120, subagents: true, approve: true, features: {} }],
  ['GET', '/features$', { keys: ['files', 'docs', 'repl', 'vision', 'skills', 'streaming', 'titles', 'parallelTools', 'judge', 'watcher'] }],
  ['GET', '/models$', { data: [{ id: 'qwen3-32b', ref: 'apps/llm|qwen3-32b', provider: 'apps/llm' }, { id: 'qwen3-coder', ref: 'apps/llm|qwen3-coder', provider: 'apps/llm' }, { id: 'claude-opus-5-6', ref: 'apps/claude|claude-opus-5-6', provider: 'apps/claude' }], providers: [{ path: 'apps/llm', ok: true }, { path: 'apps/claude', ok: false, error: 'connection refused' }] }],
  ['GET', '/mcp/servers$', { personal: true, canGlobal: true, errors: [], servers: [{ id: '1', name: 'Linear', url: 'https://mcp.linear.app/mcp', scope: 'personal', auth: 'oauth', signedIn: true, state: 'ok', canEdit: true, tools: ['a', 'b', 'c'] }, { id: '2', name: 'Docs', url: 'https://docs.example/mcp', scope: 'global', auth: 'oauth', signedIn: false, state: 'signin', canEdit: true, tools: [] }] }],
];
const seed = (o = {}) => ({ me: ME, runs: [], views: {}, needs: [], automations: AUTOS, autoZone: 'UTC', autoRuns: RUNS, ...o, routes: [...ROUTES, ...(o.routes || [])] });

const tap = (label, o = {}) => ({ tap: { t: 'button', p: { label }, ...o } });
const ev = (t, p, name, payload) => ({ event: [{ t, p }, name, payload] });
const kind = (value) => ({ event: [{ t: 'picker', p: { style: 'chips' }, in: { t: 'screen', p: { title: 'Automations' } } }, 'change', { value }] });
const repeats = (value) => ev('picker', { label: 'Repeats' }, 'change', { value });
const auto = (at) => ({ hash: at ? `auto=${at}` : 'auto' });
const SCENES = {
  list: [auto(), []],
  'list-kind': [auto(), [kind('schedule')]],
  'list-one': [auto(), [], { automations: AUTOS.slice(1, 2), routes: [['GET', '/triggers/unmatched$', { items: [] }]] }],
  'list-many': [auto(), [], { automations: [...Array.from({ length: 24 }, (_, i) => ({ ...AUTOS[i % 7], id: 100 + i, name: `${AUTOS[i % 7].name} ${i + 1}`, next: now + (i * 977) % 90000 })), CLAIM] }],
  'list-empty': [auto(), [], { automations: [], routes: [['GET', '/triggers/unmatched$', { items: [] }]] }],
  'list-loading': [auto(), [], { hang: ['/automations$'] }],
  'list-zone': [auto(), [], { autoZone: 'Europe/Warsaw' }],
  'list-failing': [auto(), [], { routes: [['GET', '/automations$', { error: 'the agent is restarting' }, 503]] }],
  'list-old': [auto(), [], { caps: OLD }],
  schedule: [auto('schedule:1'), []],
  'schedule-failed': [auto('schedule:3'), []],
  'schedule-running': [auto('schedule:5'), []],
  'schedule-new-one': [auto('schedule:4'), []],
  watcher: [auto('watcher:6'), []],
  'watcher-others': [auto('watcher:7'), []],
  trigger: [auto('trigger:6'), []],
  'trigger-grant': [auto('trigger:9'), []],
  channel: [auto('channel:5'), []],
  'channel-lost': [auto('channel:7'), []],
  'channel-claim': [auto('channel:8'), [], { automations: [CLAIM] }],
  'channel-claiming': [auto('channel:8'), [tap('Claim…')], { automations: [CLAIM] }],
  'channel-people': [auto('channel:5'), [{ tap: { t: 'row', p: { title: 'People' } } }]],
  'channel-rules': [auto('channel:5'), [tap('Rules', { in: { t: 'toolbar' } })]],
  'channel-connect': [auto(), [tap('Channel')]],
  'form-new': [auto(), [tap('Schedule')]],
  'form-week': [auto(), [tap('Schedule'), ev('field', { kind: 'multiline' }, 'input', { value: 'Post the standup.' }), repeats('week'), ev('picker', { label: 'Days' }, 'select', { values: [1, 3, 5] })]],
  'form-minutes': [auto(), [tap('Watcher'), repeats('minutes')]],
  'form-month': [auto(), [tap('Schedule'), repeats('month')]],
  'form-custom': [auto('schedule:4'), [tap('Edit', { in: { t: 'toolbar' } })]],
  'form-custom-wrong': [auto('schedule:4'), [tap('Edit', { in: { t: 'toolbar' } }), ev('field', { label: 'Cron' }, 'input', { value: '0 25 * * *' })]],
  'form-zone': [auto('schedule:5'), [tap('Edit', { in: { t: 'toolbar' } })]],
  'form-old': [auto(), [tap('Schedule')], { caps: OLD }],
  'trigger-new': [auto(), [tap('Trigger')]],
  'trigger-clash': [auto('trigger:6'), [tap('Edit', { in: { t: 'toolbar' } }), ev('picker', { label: 'Takes' }, 'change', { value: 'private' })]],
  settings: [{}, [tap('Settings')]],
  'settings-models': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'Models' } } }, { wait: 50 }]],
  'settings-instructions': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'Instructions' } } }, { wait: 50 }]],
  'settings-limits': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'Limits' } } }, { wait: 50 }]],
  'settings-features': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'Features' } } }, { wait: 50 }]],
  'settings-classes': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'Classes' } } }, { wait: 50 }]],
  'settings-mcp': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'MCP' } } }, { wait: 50 }]],
  'settings-mcp-add': [{}, [tap('Settings'), { tap: { t: 'row', p: { title: 'MCP' } } }, { wait: 50 }, tap('Add an MCP server')]],
};

const treesDir = join(OUT, 'trees');
rmSync(treesDir, { recursive: true, force: true });
mkdirSync(treesDir, { recursive: true });
let n = 0, bad = 0;
await Promise.all(Object.entries(SCENES).map(async ([name, [state, steps, change = {}]]) => {
  if (only && !only.split(',').some((o) => (o.endsWith('$') ? name === o.slice(0, -1) : name.startsWith(o)))) return;
  n++;
  const { caps = FULL, ...more } = change;
  let r;
  try {
    r = await runNative({ caps: { ...caps, width: wide ? 'regular' : 'compact' }, entry: join(TPL, 'native.js'), data: { now: NOW, self: 'apps/agent', setup: join(here, 'native-stub.mjs'), seed: seed(more) },
      steps: [{ wait: 80 }, ...steps, { wait: 100 }], state });
  } catch (e) { bad++; console.error(`${name}: ${String(e.message).split('\n')[0]}`); return; }
  const problems = [...r.errors.map((e) => e.message), ...r.diagnostics.filter((d) => d.level !== 'info').map((d) => d.message)];
  if (problems.length) { bad++; console.error(`${name}: ${problems.join('; ')}`); }
  writeFileSync(join(treesDir, `au-${name}.json`), JSON.stringify({ v: 1, root: r.tree.root }));
}));
console.log(`${n} scenes`);
const shots = spawnSync(process.execPath, [join(ROOT, 'native/tools/shots.mjs'), '--fixtures', join(OUT, 'none'), '--trees', treesDir, '--out', join(OUT, 'png'), '--texts', opt('--texts', 'default'), '--schemes', opt('--schemes', 'light,dark'), '--size', SIZE, ...(argv.includes('--sheet') ? ['--sheet'] : [])], { stdio: 'inherit' });
if (shots.status) console.error(`shots.mjs exited ${shots.status}`);
process.exit(bad ? 1 : 0);

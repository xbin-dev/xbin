// The native views of the builtin tiles (builtin-tiles/<tile>/native): what
// they say (each tile's pure model.js) and what they do (native.js run in
// node, hack/xbn/node.mjs, against a scripted backend). How they look is
// native/fixtures/tile-*'s; the modules they share with the pages are
// tile-js.test.mjs's.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE } from './agent-template-native-caps.mjs';
import { SEP } from '../builtin-tiles/chat/chat-core.js';
import { Chat } from '../builtin-tiles/chat/chat-core.js';
import * as CH from '../builtin-tiles/chat/model.js';
import * as WH from '../builtin-tiles/webhooks/model.js';
import * as EG from '../builtin-tiles/egress-approver/model.js';
import * as GW from '../builtin-tiles/llm-gw/model.js';
import * as TR from '../builtin-tiles/traefik/model.js';
import * as S3 from '../builtin-tiles/s3-archiver/model.js';
import * as PM from '../builtin-tiles/prometheus-viewer/model.js';
import * as SB from '../builtin-tiles/sandbox-terminal/model.js';
import { termPage, termOf } from '../builtin-tiles/sandbox-terminal/sbxterm.js';
import { parseProm, histKey } from '../builtin-tiles/prometheus-viewer/prom.js';

const NOW = Date.parse('2026-12-26T14:00:00Z');
const file = (tile, f = 'native.js') => new URL(`../builtin-tiles/${tile}/${f}`, import.meta.url).pathname;
const run = async (tile, data, steps = [], more = {}) => {
  const r = await runNative({ entry: file(tile), data: { self: `apps/${tile}`, now: NOW, tz: 'UTC', locale: 'en-US', ...data }, steps, store: true, ...more });
  assert.deepEqual([r.errors, r.unmatched, r.diagnostics.filter((d) => d.level !== 'info')], [[], [], []]);
  return r;
};
const nodes = (n, out = []) => { if (n) { out.push(n); for (const c of n.c || []) nodes(c, out); } return out; };
const all = (r, t, p = {}) => nodes(r.tree.root).filter((n) => n.t === t && Object.entries(p).every(([k, v]) => n.p?.[k] === v));
const tap = (select) => ({ event: { select, type: 'tap', payload: {} } });
const posts = (r) => r.requests.filter((q) => q.method !== 'GET').map((q) => [q.method, q.url.replace(/^\/api\/apps\/[^/]+/, ''), q.body]);

// ── webhooks ────────────────────────────────────────────────────────────────
const hooks = [{ id: 'h1', name: 'gh', auth: 'hmac', topicFrom: 'header:X-GitHub-Event', enabled: true }, { id: 'h2', name: 'deploy', auth: 'token', enabled: true }];
test('webhooks: a delivery in words', () => {
  assert.deepEqual([202, 401, 404, 503, 503].map((status, i) => WH.state({ status, result: ['delivered to apps/agent, apps/b', '', 'no trigger takes it on apps/agent', 'try again: apps/agent (503)', 'not bound to an agent'][i] }).text),
    ['Delivered to agent, b', 'Refused: wrong token or signature', 'No trigger takes it on agent', 'Not delivered: agent didn\'t take it', 'Not delivered: no agent is connected']);
  const st = { hooks, deliveries: [{ id: 'a', at: 100, hook: 'h1', topic: 'gh/pull_request', status: 202, summary: 'opened: X' }, { id: 'b', at: 200, hook: 'h2', topic: 'deploy', status: 401, count: 3 }, { id: 'c', at: 300, hook: 'gone', topic: 'old/x', status: 202 }] };
  assert.deepEqual(WH.rows(st).map((r) => [r.id, r.title, r.text]), [['c', 'X', ''], ['b', 'deploy', ''], ['a', 'Pull request', 'opened: X']]);
  assert.deepEqual(WH.chips(st).map((c) => c.value), ['all', 'failed', 'h1', 'h2']);
  assert.deepEqual(WH.chips({ hooks, deliveries: [st.deliveries[0]] }), [], 'one kind of row: no filters');
  assert.deepEqual(WH.rows(st, 'failed').map((r) => r.id), ['b']);
});
test('webhooks: names, addresses, what runs', () => {
  assert.deepEqual(['', 'ok', 'a b', 'a/b', 'gh', 'x'.repeat(61)].map((n) => WH.nameProblem(n, hooks)), ['', '', 'No spaces or slashes', 'No spaces or slashes', 'There is one with this name', 'At most 60 characters']);
  assert.equal(WH.address({ host: '' }, hooks[0]), '', 'not public: no address to give');
  assert.equal(WH.withToken(WH.address({ host: 'h.example' }, hooks[1]), 's'), 'https://h.example/hook/h2?token=s');
  const t = { 'apps/agent': [{ name: 'all', match: '' }, { name: 'prs', match: 'gh/pull_request' }, { name: 'start', match: 'g', enabled: false }, { name: 'other', match: 'ghost' }] };
  assert.deepEqual(WH.takers(t, hooks[0]).map((x) => [x.name, x.only, x.on]), [['all', '', true], ['prs', 'pull request', true], ['start', '', false]]);
  assert.deepEqual(WH.takers(t, { ...hooks[0], agent: 'apps/b' }), []);
  assert.deepEqual(WH.setup({ agents: [], host: '' }, 'apps/w').map((s) => s.id), ['agent', 'host']);
});
test('webhooks: an endpoint is made, its secret held until it is copied; a delivery is sent again', async () => {
  const st = { hooks, deliveries: [{ id: 'd1', at: NOW / 1000 - 60, hook: 'h2', topic: 'deploy', status: 503, result: 'try again: apps/agent', kept: true }], agents: [{ provider: 'apps/agent' }], host: 'h.example', mayChange: true };
  const made = { id: 'h3', name: 'ci', auth: 'token', enabled: true };
  const routes = { 'GET /api/apps/webhooks/hooks': [{ json: st }, { json: { ...st, hooks: [...hooks, made] } }], 'GET /api/apps/webhooks/agent-triggers': { json: {} }, 'POST /api/apps/webhooks/hooks': { json: { hook: made, secret: 'S3CRET' } },
    'POST /api/apps/webhooks/deliveries/d1/again': { json: { delivery: { id: 'd2', status: 202, result: 'delivered to apps/agent' } } } };
  const r = await run('webhooks', { routes }, [tap('button[label="New endpoint"]'), { snapshot: 'new' },
    { event: { select: 'field[label=Name]', type: 'input', payload: { value: 'ci' } } }, { snapshot: 'named' }, tap('button[label=Create]')]);
  assert.equal(all({ tree: r.snapshots.new }, 'button', { label: 'Create' })[0].p.disabled, true);
  assert.equal(all({ tree: r.snapshots.named }, 'button', { label: 'Create' })[0].p.disabled, false);
  assert.deepEqual(posts(r), [['POST', '/hooks', { name: 'ci', auth: 'token', agent: '', eventIdFrom: '', topicFrom: '' }]]);
  const sheet = all(r, 'sheet', { title: 'ci' })[0];
  assert.equal(sheet.p.hold, true);
  assert.ok(nodes(sheet).some((n) => n.t === 'code' && n.p.text === 'https://h.example/hook/h3?token=S3CRET'));
  assert.ok(!JSON.stringify(r.store).includes('S3CRET') && !JSON.stringify(r.messages.filter((m) => m.op === 'state')).includes('S3CRET'), 'a secret is kept nowhere');
  const again = await run('webhooks', { routes }, [tap('actions button[label="Send again"]')]);
  assert.deepEqual(posts(again), [['POST', '/deliveries/d1/again', null]].map(([a, b]) => [a, b, posts(again)[0][2]]));
  assert.equal(again.calls.find((c) => c.what === 'toast').args.text, 'Delivered to agent');
});
test('webhooks: what is sent is kept only where someone switched it on, and erased after a question', async () => {
  const d = { id: 'd1', at: NOW / 1000 - 60, hook: 'h2', topic: 'deploy', status: 202, result: 'delivered to apps/agent', size: 90, kept: false };
  const st = { hooks, deliveries: [d], agents: [{ provider: 'apps/agent' }], host: 'h', keep: false, mayChange: true };
  const row = (x, s = st) => WH.unkept(s, { d: { ...d, ...x } });
  assert.deepEqual([row({}), row({ status: 401 }), row({}, { ...st, mayChange: false }), row({}, { ...st, keep: true }), row({ size: 70000 }, { ...st, keep: true })],
    [{ why: '', offer: true }, { why: '', offer: false }, { why: '', offer: false }, { why: '', offer: false }, { why: 'Over 64 KB', offer: false }]);
  assert.deepEqual([row({ kept: true }), row({}, { ...st, keep: true, mayChange: false })], [null, null], 'it is here; whether it is isn\'t a reader\'s to know');
  const routes = (keep) => ({ 'GET /api/apps/webhooks/hooks': [{ json: { ...st, keep } }, { json: { ...st, keep: !keep } }], 'GET /api/apps/webhooks/agent-triggers': { json: {} }, 'PUT /api/apps/webhooks/config': { json: { keep: !keep } } });
  const on = await run('webhooks', { routes: routes(false), hash: '#d=d1' }, [{ snapshot: 'off' }, tap('button[label="Keep what comes in"]')]);
  assert.equal(all({ tree: on.snapshots.off }, 'row', { title: 'Not kept' }).length, 1);
  assert.equal(all({ tree: on.snapshots.off }, 'button', { label: 'Send again' }).length, 0, 'nothing to send');
  assert.deepEqual(posts(on), [['PUT', '/config', { keep: true }]]);
  assert.equal(all(on, 'button', { label: 'Keep what comes in' }).length, 0, 'done: not offered again');
  const off = { event: { select: 'toggle[label="Keep what comes in"]', type: 'change', payload: { value: false } } };
  assert.deepEqual(posts(await run('webhooks', { routes: routes(true), calls: { choose: 'cancel' } }, [off])), [], 'asked first');
  assert.deepEqual(posts(await run('webhooks', { routes: routes(true), calls: { choose: 'yes' } }, [off])), [['PUT', '/config', { keep: false }]]);
});
test('webhooks: someone who may only look changes nothing', async () => {
  const st = { hooks, deliveries: [{ id: 'd1', at: NOW / 1000, hook: 'h2', topic: 'deploy', status: 202, result: 'delivered to apps/agent' }], agents: [{ provider: 'apps/agent' }], host: 'h', mayChange: false };
  const r = await run('webhooks', { routes: { 'GET /api/apps/webhooks/hooks': { json: st }, 'GET /api/apps/webhooks/agent-triggers': { json: {} } }, hash: '#h=h1' });
  for (const label of ['New endpoint', 'Keep what comes in', 'Send again', 'Send a test', 'New secret', 'Remove endpoint', 'Turn off']) assert.equal(all(r, 'button', { label }).length, 0, label);
  assert.equal(all(r, 'toggle')[0].p.disabled, true);
});

// ── egress-approver ─────────────────────────────────────────────────────────
const asks = { ip: '203.0.113.7', name: 'api.shop.example', rdns: 'x.cdn.example', ports: ['tcp/443', 'udp/443', 'tcp/8443', 'tcp/9000'], tries: 14, tiles: 2, lastSeen: NOW, firstSeen: NOW - 9e5, bytesOut: 1536, bytesIn: 0 };
test('egress: what asks, in words; a name nobody looked up is never the title', () => {
  assert.deepEqual([EG.title(asks), EG.asks(asks), EG.often(asks)], ['api.shop.example', '203.0.113.7, HTTPS, ports 8443, 9000', 'Tried 14 times by 2 tiles']);
  const bare = { ip: '203.0.113.8', rdns: 'github.com', ports: ['tcp/22'], tries: 1, tiles: 1 };
  assert.deepEqual([EG.title(bare), EG.asks(bare), EG.often(bare)], ['203.0.113.8', 'github.com, SSH', '']);
  assert.equal(EG.traffic(asks), '1.5 KB out, 0 B in');
  const st = { pending: [asks], approved: [bare], denied: [] };
  assert.deepEqual(Object.values(EG.lists(st, { query: 'ssh' })).map((l) => l.length), [0, 1, 0]);
  assert.deepEqual(EG.moved(st, asks.ip, 'approved', 5).approved.map((v) => [v.ip, v.until]), [[asks.ip, 5], [bare.ip, undefined]]);
  assert.deepEqual(['timeout', 'rdap 404 Not Found'].map((error) => EG.owner({ rdap: { error } })), [{ rows: [], error: 'The registry didn\'t answer' }, { rows: [], error: 'Not known' }]);
});
test('egress: allowed for an hour by one tap, and Undo puts it back', async () => {
  const st = { pending: [asks], approved: [], denied: [], clients: 1, egressReady: true, tell: false };
  const ok = { json: { ok: true } };
  const r = await run('egress-approver', { calls: { toast: 'action' }, routes: { 'GET /api/apps/egress-approver/state': { json: st }, 'POST /api/apps/egress-approver/approve': ok, 'POST /api/apps/egress-approver/forget': ok, 'PUT /api/apps/egress-approver/tell': ok } },
    [tap('button[label="For an hour"]'), tap('button[label="Turn on"]')]);
  assert.deepEqual(posts(r), [['POST', '/approve', { ip: asks.ip, seconds: 3600 }], ['POST', '/forget', { ip: asks.ip }], ['PUT', '/tell', { on: true }]]);
  assert.equal(r.calls.find((c) => c.what === 'toast').args.text, 'Allowed for an hour: api.shop.example');
  const metas = r.messages.filter((m) => m.op === 'meta');
  assert.ok(JSON.stringify(metas).includes('"needs"'), 'the tile says that something waits');
});

test('egress: who may only open the tile sees what asks, and no way to answer', async () => {
  const known = { ip: '203.0.113.9', name: 'old.example', rdns: '', ports: ['tcp/443'], lastSeen: NOW, firstSeen: NOW - 9e5, bytesOut: 1, bytesIn: 1 };
  const st = { pending: [asks], approved: [known], denied: [{ ...known, ip: '203.0.113.10', name: 'bad.example' }], clients: 1, egressReady: false, tell: false };
  const routes = (mayDecide) => ({ routes: { 'GET /api/apps/egress-approver/state': { json: { ...st, mayDecide } }, [`GET /api/apps/egress-approver/detail?ip=${asks.ip}`]: { json: { rdap: {} } } } });
  const open = [{ event: { select: `row[title="${asks.name}"]`, type: 'tap', payload: {} } }];
  const words = (r) => nodes(r.tree.root).filter((n) => n.t === 'button').map((n) => n.p.label);
  const on = await run('egress-approver', routes(true), open), off = await run('egress-approver', routes(false), open);
  for (const w of ['Allow', 'For an hour', 'Block', 'Remove rule', 'Ask me on my phone', 'Turn on']) {
    assert.ok(words(on).includes(w), w);
    assert.ok(!words(off).includes(w), `not ${w}`);
  }
  assert.deepEqual([...new Set(words(off))], ['Copy address']);
  assert.equal(all(off, 'menu').length, 0);
  assert.equal(all(off, 'screen', { title: 'Egress' })[0].p.subtitle, 'View only');
  assert.equal(all(off, 'row', { title: asks.name }).length, 1);
  assert.ok(!JSON.stringify(off.messages.filter((m) => m.op === 'meta')).includes('"needs"'), 'nothing waits for them');
});

// ── llm-gw ──────────────────────────────────────────────────────────────────
test('llm-gw: figures, days, providers, failures', () => {
  assert.deepEqual([0, 999, 9999, 48210, 2.2e6, 81e9].map(GW.count), ['0', '999', '9,999', '48.2K', '2.2M', '81B']);
  assert.deepEqual([0, 0.004, 3.549, 1234567].map(GW.money), ['$0.00', 'under $0.01', '$3.55', '$1,234,567']);
  const o = { today: '2026-12-02', days: [{ day: '2026-11-30', cost: 1.5, reqs: 3, tokIn: 5, tokOut: 5 }, { day: '2026-12-02', cost: 0.25, reqs: 1, tokIn: 1, tokOut: 1 }] };
  assert.deepEqual(GW.series(o, 'cost', 4), { points: [['29', 0], ['30', 1.5], ['1', 0], ['2', 0.25]], sum: '$1.75' }, 'also the days nothing was asked on');
  assert.deepEqual(GW.figures({ days: [{ day: 'x', cost: 0, reqs: 1 }] }), ['reqs', 'tokens'], 'no price: no money');
  assert.equal(GW.state({ name: 'a', hasToken: false }, null).word, 'No key');
  assert.equal(GW.state({ name: 'a', hasToken: true, last: {} }, { a: 'GET https://x/v1/models: 401 Unauthorized: {}' }).word, 'Refused the key');
  assert.equal(GW.state({ name: 'a', hasToken: true, last: { ok: 5, fail: 9 } }, {}).word, 'Last call failed');
  assert.equal(GW.state({ name: 'a', hasToken: true, last: { ok: 9, fail: 5 } }, {}).ok, true);
  assert.deepEqual(['GET u: dial tcp: lookup x: no such host', 'GET u: 502 Bad Gateway: x', 'GET u: EOF', 'no API token configured'].map(GW.why), ['No such host', 'Its own error (502)', 'Doesn\'t answer', 'No key']);
  assert.deepEqual(GW.problem({ kind: 'quota', backend: 'b', model: 'm', count: 12, code: 'insufficient_quota' }).times, '12 times');
  const g = GW.models([{ id: 'fast', alias_of: 'o/x' }, { id: 'o/x', backend: 'o' }, { id: 'o/y', backend: 'o' }], { preferred: { agent: 'fast' } }, '');
  assert.deepEqual(g.map((x) => [x.title, x.rows.map((m) => m.name)]), [['Aliases', ['fast']], ['o', ['x', 'y']]]);
  assert.deepEqual(g[0].rows[0].uses, ['Agents']);
  assert.deepEqual([GW.backendProblem({ name: 'Open AI' }), GW.backendProblem({ name: 'a', baseURL: 'api.x' }, []), GW.backendProblem({ name: 'a' }, ['a'])].map((p) => Object.keys(p)), [['name'], ['baseURL'], ['name']]);
});

// ── traefik ─────────────────────────────────────────────────────────────────
test('traefik: what fails first, then by when certificates end', () => {
  const D = 864e5, c = (h, left, o = {}) => ({ hosts: [h], until: NOW + left * D + 1000, from: NOW - 1e9, issuer: 'LE', ...o });
  const st = { running: true, settings: { email: 'a@b.cz' }, routes: ['good', 'later', 'soon', 'none', 'bad', 'over', 'test'].map((h) => ({ host: h, component: 'apps/x', slot: 'web' })),
    certs: [c('later', 80), c('good', 40), c('soon', 3), c('over', -2), c('test', 80, { test: true })], troubles: [{ host: 'bad', text: 'x: DNS problem: NXDOMAIN', at: NOW, count: 2 }, { text: 'bind: address already in use', at: NOW }] };
  assert.deepEqual(TR.routes(st, NOW).map((r) => [r.host, r.state.word]), [['bad', 'No certificate'], ['over', 'Certificate has ended'], ['none', 'Waits for a certificate'], ['soon', 'Ends in 3 days'], ['test', 'Test certificate'], ['good', ''], ['later', '']]);
  assert.equal(TR.overall(st, NOW).title, '5 of 7 sites not right');
  assert.equal(TR.overall({ ...st, running: false, error: 'traefik exited' }, NOW).text, 'The port is taken', 'what it said last is why');
  assert.equal(TR.overall({ running: true, settings: {}, routes: [] }, NOW).fix, 'email');
  const note = 'TLS is OFF until you set an ACME email in settings'; // the tile's own, also while traefik is starting
  assert.deepEqual([note, 'exec: "traefik": executable file not found in $PATH', ''].map((error) => TR.overall({ running: false, error, settings: {}, routes: [] }, NOW).title), ['HTTPS is off', 'Not running', 'HTTPS is off']);
  assert.equal(TR.overall({ running: false, error: '', settings: { email: 'a@b.c' }, routes: [] }, NOW).title, 'Not running');
  assert.deepEqual([note, 'acme: error: 400 :: urn:ietf:params:acme:error:invalidContact :: contact email has forbidden domain'].map(TR.why), ['It failed', 'The account email isn\'t accepted']);
  assert.equal(TR.overall({ running: true, settings: { noTls: true }, routes: st.routes, certs: [] }, NOW).ok, true);
  const up = { running: true, settings: { email: 'a@b.c' }, routes: [] };
  assert.deepEqual([{ version: '3.1.7', wanted: '3.8.3' }, { version: '3.8.3', wanted: '' }, {}].map((v) => { const o = TR.overall({ ...up, ...v }, NOW); return [o.title, o.text]; }),
    [['Up, with Traefik 3.1.7', '3.8.3 isn\'t installed yet'], ['Up, with HTTPS', ''], ['Up, with the old Traefik', 'The update isn\'t installed yet']]);
  assert.deepEqual(TR.loose(st).length, 1);
  assert.deepEqual([TR.mode({ noTls: true }), TR.mode({ staging: true }), TR.mode({})], ['plain', 'staging', 'https']);
  assert.deepEqual(TR.settingsOf('staging', ' a@b.cz '), { email: 'a@b.cz', staging: true, noTls: false });
  assert.deepEqual([TR.emailOK('https', ''), TR.emailOK('plain', ''), TR.emailOK('https', 'a@b.cz')], [false, true, true]);
});

// ── s3-archiver ─────────────────────────────────────────────────────────────
test('s3: sizes, how often, late, why it failed', () => {
  assert.deepEqual([0, 900, 1536, 13 * 1048576, 4.31 * 2 ** 30].map(S3.size), ['0 B', '900 B', '1.5 KB', '13 MB', '4.3 GB']);
  assert.deepEqual([0, 3700, 86000, 43200, 6.9 * 86400, 30 * 86400, 600].map(S3.often), ['', 'About every hour', 'About every day', 'About every 12 hours', 'About every week', 'About every month', 'About every 10 minutes']);
  assert.equal(S3.late({ every: 86400, last: NOW - 2 * 864e5 }, NOW), false);
  assert.equal(S3.late({ every: 86400, last: NOW - 3 * 864e5 }, NOW), true);
  assert.equal(S3.late({ every: 0, last: 0 }, NOW), false, 'one backup is no rhythm');
  assert.deepEqual(['s3 put x: 403 Forbidden: AccessDenied', 's3 put x: 404: NoSuchBucket', 'dial tcp: connection refused', 's3-archiver is not configured', '403: SignatureDoesNotMatch', 'odd'].map(S3.why),
    ['The key may not write here', 'No such bucket', 'Can\'t be reached', 'Not set up yet', 'The bucket refuses the key', 'It failed']);
  assert.deepEqual(S3.versions([{ version: 'b', time: '2026-12-02T00:00:00Z', size: 3e6 }, { version: 'a', time: '2026-12-01T00:00:00Z', size: 1e6 }]).map((v) => v.delta), ['+1.9 MB', '']);
  assert.ok(S3.problem({ endpoint: 's3.example', bucket: '' }).endpoint && S3.problem({ endpoint: '', bucket: 'My Bucket' }).bucket);
});
test('s3: saving puts the config, then the keys into the vault, then asks the bucket', async () => {
  const A = '/api/apps/s3-archiver', V = '/api/xbin/vault/apps/s3-archiver';
  const r = await run('s3-archiver', { hash: '#settings', routes: { [`GET ${A}/overview`]: { json: { configured: true, mayChange: true, bucket: 'b', tiles: [], failures: [], bytes: 0 } }, [`GET ${A}/overview?fresh=1`]: { json: { configured: true, mayChange: true, bucket: 'b', tiles: [], failures: [], bytes: 0 } },
    [`GET ${A}/config`]: { json: { config: { endpoint: 'https://s3.example', bucket: 'b', region: 'r', prefix: '' }, hasCreds: true } }, [`PUT ${A}/config`]: { json: { ok: true } }, [`PUT ${V}/secretKey`]: { json: {} }, [`POST ${A}/check`]: { json: { ok: true, bucket: 'b' } } } },
  [{ snapshot: 'before' }, { event: { select: 'field[label="Secret key"]', type: 'input', payload: { value: 'hush' } } }, tap('button[label=Save]')]);
  assert.equal(all({ tree: r.snapshots.before }, 'button', { label: 'Save' })[0].p.disabled, true, 'nothing to save yet');
  assert.deepEqual(r.requests.filter((q) => q.method !== 'GET').map((q) => `${q.method} ${q.url}`), [`PUT ${A}/config`, `PUT ${V}/secretKey`, `POST ${A}/check`]);
  assert.equal(all(r, 'field', { label: 'Secret key' })[0].p.value, '', 'the key leaves the field');
  assert.ok(!JSON.stringify(r.store).includes('hush'));
  assert.equal(all(r, 'notice')[0].p.title, 'b answers');
});

// ── prometheus-viewer ───────────────────────────────────────────────────────
test('prometheus: names, units and figures as a person reads them', () => {
  assert.deepEqual([[48210, ''], [1536, 'bytes'], [0.32, 'seconds'], [5400, 'seconds'], [0.61, 'ratio'], [12.345, 'usd'], [0.000123, ''], [NaN, '']].map(([v, u]) => PM.figure(v, u)), ['48.2K', '1.5 KB', '320 ms', '90 min', '61%', '$12.35', '0.000123', 'No value']);
  assert.deepEqual([2.2, 0.333, 0.001, 0].map((v) => PM.each(v, '')), ['2.2/s', '20/min', '3.6/h', '0']);
  assert.deepEqual(PM.name('llmgw_tokens_in_total', 'llmgw_'), { title: 'Tokens in', unit: '' });
  assert.deepEqual(PM.name('process_resident_memory_bytes'), { title: 'Process resident memory', unit: 'bytes' });
  assert.equal(PM.prefixOf(['a_x', 'a_y', 'b_z']), 'a_');
  assert.equal(PM.prefixOf(['a_x', 'b_z']), '');
});
test('prometheus: a histogram is one metric with its average, a counter its rate; colours stay with their series', () => {
  const page = (n) => `# TYPE h_seconds histogram\nh_seconds_bucket{le="1"} 1\nh_seconds_sum ${n * 3}\nh_seconds_count ${n * 2}\n# TYPE c_total counter\nc_total{b="x"} ${n * 6}\nc_total{b="y"} ${n * 60}\n# TYPE start_time_seconds gauge\nstart_time_seconds 1790000000\n`;
  const hist = new Map();
  const real = Date.now; Date.now = () => 10 * 3000 + 1;
  try {
    let cat;
    for (let i = 1; i <= 10; i++) {
      const ms = parseProm(page(i));
      for (const m of ms.values()) for (const s of m.samples) (hist.get(histKey(0, s.key)) ?? hist.set(histKey(0, s.key), []).get(histKey(0, s.key))).push({ t: i * 3000, v: s.value });
      cat = PM.catalogue(ms, 0, 'apps/x');
    }
    assert.deepEqual(cat.map((m) => [m.name, m.how, m.unit]), [['c_total', 'rate', ''], ['h_seconds', 'mean', 'seconds'], ['start_time_seconds', 'value', 'moment']]);
    assert.deepEqual(PM.row(cat[0], hist), { text: '22/s', who: '2 together', per: { k: 1, word: 's' } });
    assert.equal(PM.row(cat[1], hist).text, '1.5 s');
    assert.equal(PM.row(cat[2], hist).at, 1790000000000);
    const g = PM.graph(cat[0], hist);
    assert.deepEqual(g.series.map((s) => [s.name, s.points.length, s.points[0][1]]), [['x', 9, 2], ['y', 9, 20]], 'in the order they are exported');
    assert.deepEqual(PM.graph(cat[0], hist, { total: true }).series[0].points.at(-1)[1], 60);
    const many = { ...cat[0], series: [cat[0].series[0]] };
    hist.set(histKey(0, many.series[0].key), Array.from({ length: 1200 }, (_, i) => ({ t: i, v: i })));
    assert.ok(PM.line(many, many.series[0], hist).length <= 90, 'thinned to what a phone can show');
  } finally { Date.now = real; }
  assert.deepEqual(PM.labelsOf([{ labels: { a: '1', b: 'x' } }, { labels: { a: '1', b: 'y' } }]), ['x', 'y'], 'what all have in common says nothing');
});

// ── sandbox-terminal ────────────────────────────────────────────────────────
test('sandbox-terminal: what runs first; a terminal page names its terminal', () => {
  const r = (name, state, running = []) => ({ name, state, stateLabel: state, running, owner: 'you', visibility: 'private', facts: ['private', 'owner: you', 'from apps/agent', 'Debian', 'internet'], open: { ok: true, why: '' }, provider: 'apps/cs', workdir: '/work', login: name });
  assert.deepEqual(SB.order([r('a', 'archived'), r('b', 'stopped'), r('c', 'running'), r('d', 'running', [1])]).map((x) => x.name), ['d', 'c', 'b', 'a']);
  assert.equal(SB.row(r('d', 'running', [1, 2])).state, 'Running, 2 terminals');
  assert.deepEqual(SB.facts(r('d', 'running')).map((f) => f.label), ['For', 'Starts in', 'Image', 'Network', 'Shared by', 'Manager']);
  assert.deepEqual(termOf(`#${termPage('apps/cs#eu|sb 1', 'e/2').split('#').slice(1).join('#')}`), { provider: 'apps/cs#eu', id: 'sb 1', eid: 'e/2' });
  assert.equal(termOf('#x=1'), null);
  assert.deepEqual(['', 'h', 'h:22', '[::1]:22', 'a b', 'http://h'].map(SB.addressOK), [true, true, true, true, false, false]);
});

// ── chat ────────────────────────────────────────────────────────────────────
const u = (id, text) => ({ id, role: 'user', text, at: id * 1000 }), a = (id, text, o = {}) => ({ id, role: 'assistant', text, think: '', at: id * 1000, ms: 500, ...o }), t = (id, o = {}) => ({ id, role: 'tool', label: 'search_issues', state: 'ok', args: '{}', at: id * 1000, ms: 200, ...o });
test('chat: the work between two texts is one line, and nothing moves as it streams', () => {
  const steps = [[u(1, 'q')], [u(1, 'q'), a(2, '', { streaming: true })], [u(1, 'q'), a(2, '', { streaming: true, think: 'hm', thinking: true })], [u(1, 'q'), a(2, 'Let me look.', { streaming: true, think: 'hm' })],
    [u(1, 'q'), a(2, 'Let me look.', { think: 'hm' }), t(3, { state: 'running' })], [u(1, 'q'), a(2, 'Let me look.', { think: 'hm' }), t(3)], [u(1, 'q'), a(2, 'Let me look.', { think: 'hm' }), t(3), a(4, 'Seven.', { streaming: true })]];
  const ids = steps.map((h) => CH.blocks(h, true).map((b) => b.id));
  for (let i = 1; i < ids.length; i++) assert.deepEqual(ids[i].slice(0, ids[i - 1].length), ids[i - 1], `what was drawn stays where it was (${i})`);
  assert.deepEqual(ids.at(-1), ['u1', 'w2', 't2', 'w3', 't4']);
  const done = CH.blocks([u(1, 'q'), t(3), t(4, { state: 'error', label: 'get' }), a(5, 'Seven.')], false);
  assert.deepEqual(done.map((b) => [b.kind, b.last ?? null, b.failed ?? null]), [['user', null, null], ['work', null, true], ['text', true, null]]);
  assert.equal(done[2].ms, 4500, 'from the question to the last word');
  assert.deepEqual(CH.work(done[1]), { title: 'Search issues and 1 more', detail: '2 calls' });
  assert.equal(CH.work(CH.blocks([u(1, 'q'), a(2, '', { think: 'x', ms: 3400 })], false)[1]).title, 'Thought for 3 s');
});
test('chat: what went wrong, and what is kept', () => {
  assert.deepEqual(CH.how({ errorKind: 'error', error: 'Error: 429: {"error":{"message":"Slow down"}}' }), { tone: 'danger', title: 'The model is over its limit', text: 'Slow down', act: 'again' });
  assert.deepEqual(CH.how({ errorKind: 'truncated', error: 'x' }).act, 'on');
  assert.deepEqual(CH.model({ value: `0${SEP}openai/gpt-5`, label: 'openai/gpt-5 — apps/gw' }), { value: `0${SEP}openai/gpt-5`, id: 'openai/gpt-5', name: 'gpt-5', alias: '', from: 'apps/gw' });
  assert.equal(CH.model({ value: `0${SEP}fast`, label: 'fast → openai/gpt-5 — apps/gw' }).alias, 'openai/gpt-5');
  assert.deepEqual(CH.summary([u(1, '**Hi** there'), a(2, 'See [this](http://x) `now`')]), { title: 'Hi there', last: 'See this now', at: 2500 });
  assert.equal(CH.summary([]), null);
  assert.equal(CH.quoted('a\nb', 'x '), 'x\n\n> a\n> b\n\n');
});
test('chat-core: asked again, taken back to edit, and brought back', async () => {
  const answers = ['one', 'two', 'three', 'four'];
  const seen = [];
  const fetch = async (url, o) => { seen.push(JSON.parse(o.body).messages.map((m) => m.content)); return new Response(`data: ${JSON.stringify({ choices: [{ delta: { content: answers.shift() }, finish_reason: 'stop' }] })}\n\ndata: [DONE]\n\n`, { headers: { 'content-type': 'text/event-stream' } }); };
  const c = new Chat({ llm: { url: '/api/llm' }, fetch });
  c.setModel(`0${SEP}m`);
  assert.equal(c.again(), false, 'nothing was asked');
  c.send('q1'); await c.running;
  c.send('q2'); await c.running;
  assert.equal(c.again(), true); await c.running;
  assert.deepEqual(seen.at(-1), ['q1', 'one', 'q2'], 'its first answer is gone');
  assert.deepEqual(c.history.map((x) => x.text), ['q1', 'one', 'q2', 'three']);
  const b = c.back(c.history[2].id);
  assert.deepEqual([b.text, c.history.length, c.messages.length], ['q2', 2, 2]);
  c.load(b.was);
  assert.deepEqual([c.history.length, c.messages.length], [4, 4]);
  c.send('q3'); await c.running;
  assert.ok(new Set(c.history.map((x) => x.id)).size === 6, 'ids stay apart');
  assert.equal(c.back(999), null);
});
test('chat: what is asked while it answers waits in the box; a chat deleted can come back', async () => {
  const data = (d, f = null) => ({ data: { choices: [{ index: 0, delta: d, finish_reason: f }] } });
  const routes = { 'GET /api/llm/v1/models': { json: { data: [{ id: 'm' }] } }, 'POST /api/llm/v1/chat/completions': [{ sse: [data({ content: 'First' }), { ...data({}, 'stop'), after: 2000 }] }, { sse: [data({ content: 'Second' }), data({}, 'stop')] }] };
  const send = (value) => ({ event: { select: 'composer', type: 'send', payload: { value } } });
  const r = await run('chat', { iface: { llm: { endpoints: [{ url: '/api/llm', provider: 'apps/gw' }] } }, routes, calls: { toast: 'action' } }, [send('a question of mine'), { wait: 500 }, send('and another'), { snapshot: 'queued' }, { wait: 3000 }, { snapshot: 'both' }, tap('menu button[label="Delete chat"]'), { wait: 100 }]);
  assert.ok(all({ tree: r.snapshots.queued }, 'button', { label: 'and another' }).length === 1);
  assert.deepEqual(all({ tree: r.snapshots.both }, 'message').map((m) => m.p.text ?? ''), ['a question of mine', 'First', 'and another', 'Second']);
  assert.deepEqual(r.store.chats.map((c) => c.title), ['a question of mine'], 'Undo brought it back');
  assert.equal(r.requests.filter((q) => q.url.endsWith('/chat/completions')).length, 2);
});

// ── examples/calendar on an iPad ────────────────────────────────────────────
test('the calendar beside its day (an iPad): New event is over the list, whose bottom bar has no room for it', async () => {
  const at = async (width) => {
    const r = await runNative({ entry: new URL('../examples/calendar/native.js', import.meta.url).pathname, steps: [], store: true, ...(width ? { caps: { ...PHONE, width } } : {}),
      data: { self: 'apps/calendar', now: NOW, tz: 'UTC', locale: 'en-US', routes: { 'GET /api/apps/calendar/events': { json: { events: [] } } } } });
    const bars = nodes(r.tree.root).filter((n) => n.t === 'toolbar');
    return bars.map((b) => [b.p?.place ?? 'top', nodes(b).filter((n) => n.t === 'button').map((n) => n.p.label)]);
  };
  assert.deepEqual(await at(''), [['bottom', ['Today', 'New event']]]);
  assert.deepEqual(await at('regular'), [['top', ['New event']], ['bottom', ['Today']]]);
});

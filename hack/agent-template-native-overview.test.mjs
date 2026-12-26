// hack/agent-template-native-overview.test.mjs — how a project goes, on the
// agent template's native view (D214, API-projects.md §Projects in the UI):
// the Status screen behind the project's ⋯ — what works and waits, what was
// spent, what the coordinator is after and what wakes it, the tokens over a
// day or a week, the repos at their provider, how full the sandbox is; the
// reads while it is on top; what apps with less, and a backend without the
// overview, get. Over the browser tests' stubs (test/native-projects-stub.mjs).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { runNative } from './xbn/node.mjs';
import { PHONE, BEFORE } from './agent-template-native-caps.mjs';
import { installHooks } from './xbn/hooks.mjs';

installHooks(); // /vendor/<name> as xbind serves it: the kit the template's models import (web/<name>)
const { moreSeed, overviewSeed } = await import('../builtin-templates/agent/test/projects-more-stub.mjs');
const { coordPlaceholder } = await import('../builtin-templates/agent/model/project-overview.js');

const TPL = new URL('../builtin-templates/agent/', import.meta.url).pathname;
const NOW = Date.UTC(2026, 8, 21, 12);

// ovAt(): project 7's overview (day and week) as of the tests' clock (overviewSeed reads Date.now())
function ovAt(edit = (o) => o) {
  const real = Date.now;
  Date.now = () => NOW;
  try { return { 7: edit(overviewSeed(7, 'day')), '7:week': edit(overviewSeed(7, 'week')) }; } finally { Date.now = real; }
}
const seedOf = (extra = {}) => ({ ...moreSeed(), overview: ovAt(), ...extra });

async function run(seed, steps = [], caps = PHONE) {
  const r = await runNative({ caps, entry: TPL + 'native.js', data: { now: NOW, self: 'apps/agent', setup: TPL + 'test/native-projects-stub.mjs', seed },
    steps: [{ wait: 60 }, ...steps], state: { hash: 'proj=7' } });
  assert.equal(r.fatal, null);
  assert.deepEqual(r.errors, [], 'no runtime errors');
  assert.deepEqual(r.diagnostics.filter((d) => d.level !== 'info'), [], 'no diagnostics');
  assert.deepEqual(r.messages.filter((m) => m.op === 'error'), [], 'nothing the app could not draw');
  r.calls = (r.extra && r.extra.calls) || [];
  return r;
}

function all(root, m, out = [], inside = !m.in) {
  if (!root) return out;
  const hit = (n, q) => (!q.t || n.t === q.t) && Object.entries(q.p || {}).every(([k, v]) => JSON.stringify((n.p || {})[k]) === JSON.stringify(v))
    && (q.has == null || JSON.stringify(n.p || {}).includes(q.has));
  if (inside && hit(root, m)) out.push(root);
  const deeper = inside || hit(root, m.in);
  for (const c of root.c || []) all(c, m, out, deeper);
  return out;
}
const find = (tree, m) => all(tree.root || tree, m)[0] || null;
const called = (r, method, re) => r.calls.filter((c) => c.method === method && re.test(c.url));
const nav = (tree) => find(tree, { t: 'nav' });
const topScreen = (tree) => { const n = nav(tree); return n.c[n.c.length - 1]; };
const OPEN = [{ tap: { t: 'button', p: { label: 'Status' } } }, { wait: 60 }];
const part = (screen, title) => find(screen, { t: 'section', p: { title } });
const facts = (n) => Object.fromEntries(all(n, { t: 'kv' }).flatMap((k) => k.p.rows).map((r) => [r.label, r.value]));
const reads = (r, range = 'day') => called(r, 'GET', new RegExp(`/projects/7/overview\\?range=${range}$`)).length;
const stats = (screen) => all(screen, { t: 'stat' }).map((x) => [x.p.label, x.p.value, x.p.unit, x.p.valueTone]);

test('Status: the figures first, the coordinator, the tokens as a chart, its agents, repos and how full the sandbox is; read once', async () => {
  const r = await run(seedOf(), [...OPEN, { snapshot: 's' }, { tap: { t: 'row', p: { title: 'acme/web' } } }, { wait: 20 }]);
  const s = topScreen(r.snapshots.s);
  assert.deepEqual([s.p.title, s.p.subtitle], ['Status', 'Web']);
  assert.deepEqual(stats(s), [['At work', '2', 'of 3', undefined], ['Need you', '3', undefined, 'warn'], ['Tokens, 24 hours', '1.84 M', undefined, undefined], ['Coding agents say', '$6.40', undefined, undefined]]);
  assert.deepEqual(all(s, { t: 'section' }).map((x) => (x.p || {}).title).filter(Boolean), ['Coordinator', 'Tokens', 'Agents', 'GitHub', 'Sandbox']);
  const co = part(s, 'Coordinator'), now = find(co, { t: 'row' }).p;
  assert.deepEqual([now.title, now.subtitle, now.live, now.detail], ['Working', 'making a task for the flaky upload test', 'agent', 'Claude Opus 5.5']);
  assert.equal(find(co, { t: 'text' }).p.text, 'Triage open bugs into tasks and keep main green; #9 first.', 'what it is after');
  assert.deepEqual([facts(co)['Woken by'], facts(co)['Wakes for'], facts(co)['Turns today']], ['CI failed on #1, 3 m ago', 'CI on #1, review on #42, new issues, your message', '6']);
  const chart = find(part(s, 'Tokens'), { t: 'chart', p: { kind: 'area' } }), b = seedOf().overview[7].tokens.buckets;
  assert.deepEqual(chart.p.series.map((x) => x.name), ['Tasks', 'Coordinator', 'Subagents']);
  assert.equal(chart.p.series[0].points.length, 24);
  assert.equal(chart.p.series[0].points[3][1], b[3].workers + b[3].coordinator + b[3].subagents, 'each line the top of its band');
  assert.deepEqual([facts(part(s, 'Agents'))['Claude Code'], facts(part(s, 'Agents')).Subagents, facts(part(s, 'Agents'))['Finished in 24 hours']], ['4 tasks', '4 at work, 1 waiting', '17, 2 failed']);
  assert.deepEqual(all(part(s, 'GitHub'), { t: 'row' }).map((x) => [x.p.title, x.p.tone, x.p.subtitle, x.p.text]), [['acme/web', 'ok', 'Checks passed on main, 4 merged in 7 days', '2 open pull requests, 9 open issues'], ['acme/api', 'danger', 'Checks failed on main, 1 merged in 7 days', '1 open pull request, 5 open issues']]);
  assert.deepEqual(all(part(s, 'Sandbox'), { t: 'meter' }).map((m) => [m.p.label, m.p.detail]), [['Processor', '63% of one core, 2 cores'], ['Memory', '2.6 GiB of 4 GiB'], ['Disk', '3.1 GiB of 20 GiB']]);
  assert.deepEqual(r.messages.filter((m) => m.op === 'call' && m.what === 'open').map((m) => m.args.url), ['https://github.com/acme/web'], 'a repo opens its page');
  assert.equal(reads(r), 1, 'read once');
});

test('Status: a week reads the week; an app without area charts draws a line each, one without charts the numbers; an older app all of it', async () => {
  const r = await run(seedOf(), [...OPEN, { event: [{ t: 'picker', p: { style: 'segmented' } }, 'change', { value: 'week' }] }, { wait: 30 }, { snapshot: 'week' }]);
  const s = topScreen(r.snapshots.week);
  assert.equal(reads(r, 'week'), 1);
  assert.deepEqual(stats(s)[2].slice(0, 2), ['Tokens, 7 days', '11.6 M']);
  assert.equal(find(s, { t: 'chart', p: { kind: 'area' } }).p.series[0].points.length, 7, 'a point a day');
  const l = await run(seedOf(), [...OPEN, { snapshot: 's' }], { ...PHONE, features: PHONE.features.filter((f) => f !== 'chart.area') });
  assert.equal(find(topScreen(l.snapshots.s), { t: 'chart', p: { height: 'm' } }).p.series[0].points[3][1], seedOf().overview[7].tokens.buckets[3].workers, 'each its own, not stacked');
  const noChart = { ...PHONE, prims: { ...PHONE.prims } };
  delete noChart.prims.chart;
  const t = await run(seedOf(), [...OPEN, { snapshot: 's' }], noChart);
  assert.equal(find(topScreen(t.snapshots.s), { t: 'chart' }), null);
  assert.equal(facts(part(topScreen(t.snapshots.s), 'Tokens')).Tasks, '1.21 M');
  await run(seedOf(), OPEN, BEFORE);
});

test('Status: the coordinator idle — what wakes it, and what its person asked it last', async () => {
  const idle = ovAt((o) => ({ ...o, coordinator: { ...o.coordinator, state: 'idle', run: { id: 900, status: 'idle' }, goal: { text: 'fix the flaky test', by: 'you' } } }));
  const r = await run(seedOf({ overview: idle }), [...OPEN, { snapshot: 's' }]);
  const co = part(topScreen(r.snapshots.s), 'Coordinator');
  assert.deepEqual([find(co, { t: 'row' }).p.title, find(co, { t: 'row' }).p.live, find(co, { t: 'text' }).p.text], ['Idle', undefined, 'fix the flaky test']);
});

test('the overview is read while Status is on top — every minute, on its project\'s events — not while covered or gone, and not for the tasks\' list', async () => {
  const event = { call: ['push', { type: 'project', run: 0, root: 0, data: { id: 7, change: 'coordinator' } }] };
  const list = await run(seedOf(), [{ wait: 61000 }, event, { wait: 700 }]);
  assert.equal(reads(list), 0, 'the list says it without');
  const shown = await run(seedOf(), [...OPEN, { wait: 61000 }, event, { wait: 700 }]);
  assert.equal(reads(shown), 3, 'first, after a minute, after its event');
  const back = await run(seedOf(), [...OPEN, { event: [{ t: 'nav' }, 'pop', { depth: 2 }] }, { wait: 125000 }, event, { wait: 700 }, { snapshot: 'back' }]);
  assert.equal(topScreen(back.snapshots.back).p.title, 'Web');
  assert.equal(reads(back), 1, 'gone: nothing is read for it');
});

test('a backend without the overview, one that fails: said, and tried again when asked', async () => {
  const old = await run(seedOf({ noOverview: true }), [...OPEN, { snapshot: 's' }, { wait: 61000 }]);
  assert.ok(find(topScreen(old.snapshots.s), { t: 'empty' }));
  assert.equal(called(old, 'GET', /\/projects\/7\/overview/).length, 1, 'asked once');
  const bad = await run(seedOf(), [{ call: ['route', 'GET', '/projects/7/overview', { error: 'restarting' }, 503] }, ...OPEN, { snapshot: 's' }]);
  const n = find(topScreen(bad.snapshots.s), { t: 'notice' });
  assert.equal(n.p.text, 'Couldn\'t read it: restarting');
  assert.ok(find(n, { t: 'button', p: { label: 'Try again' } }));
});

test('the composer\'s words come from the model, the same on a phone and a wide screen (D414)', () => {
  assert.equal(coordPlaceholder(), 'Message the coordinator…');
});

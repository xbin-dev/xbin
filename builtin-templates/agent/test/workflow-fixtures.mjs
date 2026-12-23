// workflow-fixtures.mjs — workflows as the engine says them (API.md
// "Workflows"; the view of plans/agent-fanout.md §4), for whoever draws one:
// the browser scripts here, hack/chat-workflow.test.mjs, the harness pass
// workflowCard, and the app's parity file (native/tools/agent-parity.mjs
// writes them to workflow-views.json). Not a script.
//
// fixtures(now) → {small, big, done, failed, canceled}: each {view, detail,
// script}: `view` as a stream event carries it (no answers), `detail` as
// GET /runs/{id}/workflow does. The same `now` (seconds), the same output.

const SCRIPTS = {
  small: `export const meta = {
  name: 'review',
  description: 'Review the change',
  phases: [{ title: 'Find' }, { title: 'Check', detail: 'refute each finding' }],
}

const FINDINGS = {
  type: 'object',
  required: ['items'],
  properties: { items: { type: 'array', items: { type: 'object', required: ['claim', 'line'] } } },
}

phase('Find')
const found = await parallel(args.files.map((f) => () =>
  agent(\`Review \${f} for faults that change what it does.\`, { label: f, schema: FINDINGS })))

const claims = found.filter(Boolean).flatMap((r) => r.items)
log(\`\${claims.length} findings\`)

phase('Check')
return pipeline(claims, (c) => agent(\`Try to refute: \${c.claim}\`, { label: c.claim, phase: 'Check', fork: true }))
`,
  big: `export const meta = {
  name: 'migrate-handlers',
  description: 'Move every handler to the new router',
  phases: [{ title: 'Inventory' }, { title: 'Move' }, { title: 'Verify', detail: 'build and test each package' }, { title: 'Report' }],
}

phase('Inventory')
const list = await agent('List the handlers…', { schema: HANDLERS })
phase('Move')
const moved = await parallel(list.items.map((h) => () => agent(\`Move \${h.path}…\`, { label: h.path })))
phase('Verify')
await parallel(PACKAGES.map((p) => () => agent(\`Build and test \${p}…\`, { label: p })))
phase('Report')
return agent('Summarise…')
`,
};

const ago = (now, s) => now - s;
let run = 0;
const ag = (label, state, o = {}) => ({ run: state === 'queued' || state === 'reused' ? 0 : ++run, label, state, fork: false, steps: 0, tokens: 0, last: '', started: 0, ended: 0, ...o });

const count = (v) => {
  const all = v.phases.flatMap((p) => p.agents), n = (...s) => all.filter((a) => s.includes(a.state)).length;
  return { ...v, agents: all.length, queued: n('queued'), running: n('running', 'waiting'), done: n('done', 'reused'), failed: n('failed'), tokens: all.reduce((t, a) => t + a.tokens, 0) };
};
const bare = (v) => {
  const { script, args, ...rest } = v;
  return { ...rest, phases: v.phases.map((p) => ({ ...p, agents: p.agents.map(({ answer, ...a }) => a) })) };
};

function small(now) {
  run = 100;
  const t = ago(now, 161);
  return count({
    id: 12, name: 'review', description: 'Review the change', state: 'running',
    phases: [
      { title: 'Find', detail: '', agents: [
        ag('main.go', 'done', { steps: 9, tokens: 48210, last: 'read main.go', started: t + 2, ended: t + 43, answer: '{"items":[{"claim":"The timeout is never cleared when the caller goes away","line":212},{"claim":"A second start reuses the first one\'s buffer","line":88}]}' }),
        ag('router.go', 'done', { steps: 6, tokens: 31090, last: 'read router.go', started: t + 2, ended: t + 37, answer: '{"items":[{"claim":"A path with an encoded slash reaches the wrong handler","line":140}]}' }),
        ag('store/migrate.go', 'failed', { steps: 14, tokens: 72400, last: 'grep "ALTER TABLE"', started: t + 2, ended: t + 96, answer: 'The model provider answered 529 three times.' }),
      ] },
      { title: 'Check', detail: 'refute each finding', agents: [
        ag('The timeout is never cleared when the caller goes away', 'running', { fork: true, steps: 5, tokens: 21870, last: 'go test ./internal/proxy -run TestTimeout -count=20', started: t + 98 }),
        ag('A second start reuses the first one\'s buffer', 'waiting', { fork: true, steps: 3, tokens: 14020, last: 'bash: go test -race ./...', started: t + 98 }),
        ag('A path with an encoded slash reaches the wrong handler', 'running', { fork: true, steps: 2, tokens: 9300, last: 'read internal/router/match.go', started: t + 99 }),
      ] },
    ],
    log: [{ at: t + 1, text: '3 files' }, { at: t + 96, text: 'store/migrate.go: no answer (The model provider answered 529 three times.)' }, { at: t + 97, text: '3 findings' }],
    budget: 3000000, started: t, ended: 0, result: '', error: '', script: SCRIPTS.small, args: '{"files":["main.go","router.go","store/migrate.go"]}',
  });
}

const DIRS = ['accounts', 'billing', 'calendar', 'channels', 'exports', 'grants', 'health', 'imports', 'invoices', 'keys', 'links', 'mail', 'members', 'notes', 'orders', 'orgs', 'policies', 'presence', 'prices', 'projects', 'quotas', 'reports', 'roles', 'routes', 'search', 'sessions', 'settings', 'shares', 'storage', 'tasks', 'tokens', 'traces', 'uploads', 'usage', 'users', 'webhooks', 'widgets', 'zones'];
const LASTS = ['edit handler.go: mux.HandleFunc → router.Handle', 'go build ./...', 'read handler_test.go', 'go test ./... -run TestRoutes', 'grep "HandleFunc("', 'read middleware.go'];

function big(now) {
  run = 200;
  const t = ago(now, 1284);
  const states = (i) => (i < 4 ? 'reused' : i === 11 || i === 19 || i === 23 ? 'failed' : i < 27 ? 'done' : i === 29 ? 'waiting' : i < 35 ? 'running' : 'queued');
  const move = DIRS.map((d, i) => {
    const s = states(i), st = t + 40 + Math.floor(i / 7) * 190 + i * 3;
    const live = s === 'running' || s === 'waiting';
    return ag(`internal/${d}/handler.go`, s, {
      steps: s === 'queued' || s === 'reused' ? 0 : 6 + (i * 7) % 23, tokens: s === 'queued' || s === 'reused' ? 0 : 18000 + (i * 7919) % 61000,
      last: s === 'queued' || s === 'reused' ? '' : LASTS[i % LASTS.length], started: s === 'queued' || s === 'reused' ? 0 : live ? now - 20 - i * 3 : st, ended: s === 'queued' || live || s === 'reused' ? 0 : st + 60 + (i * 13) % 150,
      ...(live || s === 'queued' ? {} : { answer: s === 'failed' ? 'It ran out of steps before its tests passed.' : `Moved ${1 + i % 5} routes. Tests pass.` }),
    });
  });
  return count({
    id: 31, name: 'migrate-handlers', description: 'Move every handler to the new router', state: 'running',
    phases: [
      { title: 'Inventory', detail: '', agents: [ag('list the handlers', 'done', { steps: 18, tokens: 96400, last: 'grep "HandleFunc("', started: t + 1, ended: t + 39, answer: '{"items":["internal/accounts/handler.go","internal/billing/handler.go"],"total":38}' })] },
      { title: 'Move', detail: '', agents: move },
      { title: 'Verify', detail: 'build and test each package', agents: DIRS.slice(0, 21).map((d, i) => ag(d, i < 9 ? 'done' : i === 9 ? 'failed' : i < 12 ? 'running' : 'queued', {
        steps: i < 12 ? 3 + i % 4 : 0, tokens: i < 12 ? 9000 + i * 811 : 0, last: i < 12 ? `go test ./internal/${d}/...` : '', started: i < 12 ? now - 300 + i * 20 : 0, ended: i < 10 ? now - 260 + i * 20 : 0,
        ...(i < 10 ? { answer: i === 9 ? 'TestPolicies/default fails: want 403, got 404.' : 'Builds. 41 tests pass.' } : {}) })) },
      { title: 'Report', detail: '', agents: [] },
    ],
    log: [
      { at: t + 1, text: 'resumes workflow #27: its first 4 answers are reused' }, { at: t + 39, text: '38 handlers in 38 packages' },
      ...[11, 19, 23].map((i) => ({ at: t + 400 + i * 20, text: `internal/${DIRS[i]}/handler.go: no answer (It ran out of steps before its tests passed.)` })),
      { at: now - 90, text: 'keys: no answer (TestPolicies/default fails: want 403, got 404.)' }, { at: now - 41, text: '24 moved, 11 to go' },
    ],
    budget: 3000000, started: t, ended: 0, result: '', error: '', script: SCRIPTS.big, args: '',
  });
}

function done(now) {
  const v = small(now), t = ago(now, 1900), off = t - v.started;
  const shift = (a) => ({ ...a, state: a.state === 'failed' ? 'failed' : 'done', started: a.started + off, ended: (a.ended || a.started + 74) + off, answer: a.answer || (a.label.startsWith('A second') ? 'Refuted. The buffer is allocated per start (proxy.go:91).' : 'Holds. **Reproduced** with `go test -run TestTimeout -count=20`: 3 of 20 runs leave the timer.\n\n- `proxy.go:212` stops it only on success\n- the caller\'s context is not watched') });
  return count({
    ...v, id: 9, state: 'done', phases: v.phases.map((p) => ({ ...p, agents: p.agents.map(shift) })), log: [...v.log.map((l) => ({ ...l, at: l.at + off })), { at: t + 214, text: '2 of 3 findings hold' }],
    started: t, ended: t + 215,
    result: JSON.stringify({ holds: ['The timeout is never cleared when the caller goes away (main.go:212)', 'A path with an encoded slash reaches the wrong handler (router.go:140)'], refuted: 1, notReviewed: ['store/migrate.go'] }),
  });
}

function failed(now) {
  const v = small(now), t = ago(now, 700), off = t - v.started;
  const [find] = v.phases;
  const agents = find.agents.map((a) => ({ ...a, state: 'failed', started: a.started + off, ended: a.ended + off, answer: 'The model provider answered 529 three times.' }));
  return count({
    ...v, id: 10, state: 'failed', phases: [{ ...find, agents }, { title: 'Check', detail: 'refute each finding', agents: [] }], log: [{ at: t + 1, text: '3 files' }, ...agents.map((a) => ({ at: a.ended, text: `${a.label}: no answer (The model provider answered 529 three times.)` }))],
    started: t, ended: t + 97, error: 'TypeError: Cannot read property \'items\' of null at script:19:44',
  });
}

function canceled(now) {
  const v = big(now), end = now - 500, off = end - now;
  return count({
    ...v, id: 14, state: 'canceled', started: v.started + off, ended: end,
    phases: v.phases.map((p) => ({ ...p, agents: p.agents.map((a) => ({ ...a, state: ['running', 'waiting', 'queued'].includes(a.state) ? 'canceled' : a.state, started: a.started ? a.started + off : 0, ended: a.started ? (a.ended ? a.ended + off : end) : 0 })) })),
    log: [...v.log.map((l) => ({ ...l, at: l.at + off })), { at: end, text: 'stopped by you' }],
  });
}

/** fixtures(now): every workflow, by name (see above). */
export function fixtures(now = Math.floor(Date.now() / 1000)) {
  const out = {};
  for (const [name, make] of Object.entries({ small, big, done, failed, canceled })) {
    const detail = make(now);
    out[name] = { view: bare(detail), detail, script: detail.script };
  }
  return out;
}

/** subagents(n): n sub-agents started at once, as a session's tool.call and tool.update events say them (stats, one a fork): what a crowd of them reads like. */
export function subagentEvents(n = 8, seq = 1) {
  const tasks = ['Read the scheduler', 'Read the store', 'Find who calls Settle', 'Compare the two parsers', 'Look for a leak in the pool', 'List the open routes', 'Check the migrations', 'Draw the icon', 'Read the docs on limits', 'Time the slow tests'];
  const out = [];
  const ev = (type, data) => out.push({ seq: seq++, ts: 1798060000000 + seq * 1000, type, data });
  for (let i = 0; i < n; i++) ev('tool.call', { id: 's' + i, kind: 'other', title: tasks[i % tasks.length], name: 'subagent_spawn', label: tasks[i % tasks.length], status: 'in_progress', subagent: true, rawInput: { description: tasks[i % tasks.length], prompt: `${tasks[i % tasks.length]} and say what you found, with file and line.`, ...(i === 2 ? { fork: true } : {}) } });
  for (let i = 0; i < n; i++) {
    for (let k = 0; k < 2 + i % 3; k++) ev('tool.call', { id: `s${i}-${k}`, parent: 's' + i, kind: k % 2 ? 'search' : 'read', title: k % 2 ? `grep "Settle(" internal/` : `Read internal/pool/pool_${k}.go`, status: k % 2 || k < 1 + i % 3 ? 'completed' : 'in_progress' });
    ev('tool.update', { id: 's' + i, stats: { steps: 3 + i * 2, tokens: 9100 + i * 7300 } });
  }
  return out;
}

/**
 * sessionEvents(now): a session of xbin Agent as xbind logs it
 * (docs/protocol/agents.md): three sub-agents at once — one of them a fork,
 * one that fails — with what each did under its call and its `stats`, then a
 * workflow whose call carries its view at each update, and what came of it.
 */
export function sessionEvents(now) {
  const F = fixtures(now), out = [];
  let ts = (now - 400) * 1000;
  const ev = (type, data, ms = 900) => { ts += ms; out.push({ seq: out.length + 1, ts, type, data }); };
  const text = (t) => [{ type: 'content', content: { type: 'text', text: t } }];
  ev('status', { status: 'running', agent: { name: 'xbin Agent' }, currentMode: 'auto' });
  ev('message.delta', { role: 'user', text: 'Review my change, thoroughly.' });
  ev('message.delta', { role: 'agent', messageId: 'm1', text: 'Three things to know first.' });
  const subs = [['a', 'Read the diff', false], ['b', 'What did we agree on limits?', true], ['c', 'Run the slow tests', false]];
  for (const [id, label, fork] of subs) ev('tool.call', { id, kind: 'other', name: 'subagent_spawn', title: label, label, status: 'in_progress', subagent: true, rawInput: { description: label, prompt: `${label}.`, ...(fork ? { fork: true } : {}) } }, 20);
  ev('tool.call', { id: '21-1', parent: 'a', kind: 'read', title: 'Read main.go', status: 'completed', locations: [{ path: 'main.go' }] });
  ev('message.delta', { role: 'agent', messageId: '21-m', parent: 'a', text: 'Three files change.' });
  ev('tool.update', { id: 'a', stats: { steps: 2, tokens: 9120 } });
  ev('tool.update', { id: 'b', status: 'completed', content: text('At most 8 at once.'), stats: { steps: 1, tokens: 410 } });
  ev('tool.call', { id: '23-1', parent: 'c', kind: 'execute', name: 'bash', title: 'go test -tags slow ./...', status: 'failed', rawInput: { command: 'go test -tags slow ./...' }, exitCode: 1 });
  ev('tool.update', { id: 'c', status: 'failed', content: text('The build fails: undefined: Settle.'), stats: { steps: 4, tokens: 15800 } });
  ev('tool.update', { id: 'a', status: 'completed', content: text('main.go, router.go and store/migrate.go.'), stats: { steps: 3, tokens: 12040 } });
  ev('message.delta', { role: 'agent', messageId: 'm2', text: 'I will review each file, then try to refute what comes up.' });
  const v = F.small.view, first = { ...v, phases: [{ ...v.phases[0], agents: v.phases[0].agents.map((a, i) => ({ ...a, state: i ? 'running' : 'queued', run: i ? a.run : 0, ended: 0, started: i ? a.started : 0 })) }, { ...v.phases[1], agents: [] }], agents: 3, done: 0, failed: 0, running: 2, queued: 1, tokens: 2100, log: v.log.slice(0, 1) };
  ev('tool.call', { id: 'w', kind: 'other', name: 'workflow', title: 'Workflow review', label: 'Review each file, then try to refute what comes up', status: 'in_progress', rawInput: { summary: 'Review each file, then try to refute what comes up', script: F.small.script, args: JSON.parse(F.small.detail.args) }, workflow: first, content: text('Workflow review: 0 of 3 agents, Find') });
  ev('tool.update', { id: 'w', workflow: v, content: text('Workflow review: 2 of 6 agents, 1 failed, Check') });
  ev('tool.update', { id: 'w', status: 'completed', workflow: { ...F.done.view, id: v.id }, content: text('Workflow review: done, 5 of 6 agents, 1 failed') });
  ev('message.delta', { role: 'agent', messageId: 'm3', text: 'Two findings hold; store/migrate.go still needs a reviewer.' });
  ev('turn.end', { turn: 1, stopReason: 'end_turn', usage: { used: 41200, size: 200000 } });
  ev('status', { status: 'idle' });
  return out;
}

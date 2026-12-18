/**
 * trace/model/synth-plan.js — the story of a synthetic trajectory
 * (model/synth.js): the person's task, the scenarios planted in order with
 * ordinary work between them, until it has the calls asked for. Each
 * scenario records its ground truth in `W.planted` — where it is, what a
 * detector should name, what the analyst should cite.
 */
import { sha256Hex } from './sha256.js';
import { PLANTED, TEXT, sentence, para, code, testOutput, files } from './synth-text.js';

/** The scenarios a trajectory can hold (all by default). */
export const SCENARIOS = Object.freeze(['loop', 'cut', 'dropInstruction', 'cacheCollapse', 'retryStorm', 'subRuns',
  'approvalWait', 'stepCap', 'modelSwitch', 'cacheMiss']);
/** Scenarios planted only when asked for by name (never by default: the default trajectories, their golden file and the passes that read them stay as they are). */
export const EXTRA_SCENARIOS = Object.freeze(['cacheChurn']);

// a 1×1 PNG, as a person's attachment is sent
const PNG = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==';

/** Play the story on a world built by buildWorld. */
export function play(W) {
  const { o, rng, root } = W;
  const want = new Set(o.scenarios);
  const P = (h) => W.parts.get(h);
  const shell = (cmd, result, extra = {}) => ({ name: 'shell', args: { cmd }, result, ...extra });
  const failing = () => testOutput(rng, true);

  const episodes = [];
  const add = (name, size, fn) => episodes.push({ name, size, fn });

  add('task', 6, () => {
    W.turn(root, TEXT.task, [
      { text: 'I will read the test first.', tools: [{ name: 'read_file', args: { path: 'upload/resume_test.go' }, result: () => code(rng, W.sizes(800, 2400)) }] },
      { tools: [{ name: 'search', args: { pattern: 'deadline' }, result: () => files().slice(0, 4).map((f, i) => `${f}:${40 + i}: ctx, cancel := context.WithTimeout(ctx, deadline)`).join('\n') }] },
      { tools: [{ name: 'read_file', args: { path: 'upload/resume.go' }, result: () => code(rng, W.sizes(1200, 3200)) }] },
      { text: 'The second chunk waits on the disk queue. Reproducing it first.', tools: [shell('go test ./upload/ -run TestUploadResume -count=20', failing)] },
      { text: para(rng, 2) },
    ]);
    // the titler: its own small prompt, the memory tier's model
    const e = W.epoch([W.message(root, 'user', { part: W.part('msg.user', TEXT.task, 'str', { kind: 'msg', id: 'm1', name: 'user' }) })]);
    const sys = W.sysV([W.part('sys.base', TEXT.titler, 'str', { kind: 'go', file: 'title.go', line: 63, name: 'titlePrompt' })]);
    const c = W.call({ id: root.id, model: W.MINI }, 'title', { ctx: { model: W.MINI, tools: W.toolsV([]), sys, epoch: e, count: 1, reminder: null }, out: 8, reasoning: 0 });
    c.response.part = W.part('msg.assistant', root.title, 'str', { kind: 'go', file: 'title.go', line: 70, name: 'title' });
  });

  if (want.has('dropInstruction')) add('steer', 3, () => {
    W.turn(root, 'Look at the retry path next.', [
      { tools: [{ name: 'read_file', args: { path: 'upload/retry.go' }, result: () => code(rng, W.sizes(900, 2000)) }] },
      { before: () => W.userMsg(root, TEXT.steer, { steer: true }), text: 'Understood: I will work on a branch and open a pull request.', tools: [shell('git switch -c fix/upload-resume', 'Switched to a new branch \'fix/upload-resume\'')] },
      { text: para(rng, 1) },
    ]);
  });

  if (want.has('loop')) add('loop', 7, () => {
    const ids = [], calls = [];
    const loop = { tools: [shell('go test ./upload/ -run TestUploadResume', failing)], onCall: (c) => calls.push(c.n), after: (ts) => ids.push(ts[0].id) };
    W.turn(root, 'Run the upload test until you see why it fails.', [loop, loop, loop, loop,
      { text: 'It fails the same way every time; reading the retry path instead.', tools: [{ name: 'read_file', args: { path: 'upload/retry.go' }, result: () => code(rng, W.sizes(600, 1500)) }] },
      { text: para(rng, 2) }]);
    const args = JSON.stringify({ cmd: 'go test ./upload/ -run TestUploadResume' });
    W.planted.push({ scenario: 'loop', calls: [calls[0], calls.at(-1)], tools: ids, argsHash: sha256Hex(args), result: sha256Hex(JSON.stringify(failing()).slice(1, -1)) });
  });

  if (want.has('cut')) add('cut', 3, () => {
    let callN = 0, tool = '';
    const big = () => code(rng, W.sizes(4000, 16000)) + '\n' + PLANTED.cutMarker;
    W.userMsg(root, 'Here is what CI showed. Show me the whole verbose test log.', { image: W.part('attach.image', PNG, 'b64', { kind: 'msg', id: `m${W.ids.m + 1}`, name: 'user' }, { blob: blobOf(PNG) }) });
    W.turn(root, '', [
      { text: 'Running the whole suite, as the tile\'s AGENTS.md asks.', tools: [shell('go test ./... -v 2>&1', big, { cut: true })], onCall: (c) => { callN = c.n; }, after: (ts) => { tool = ts[0].id; } },
      { text: 'The log shows the resume handler waiting on the queue lock. ' + sentence(rng) },
    ]);
    const ts = W.steps.find((s) => s.kind === 'tool' && s.id === tool);
    W.planted.push({ scenario: 'cut', call: callN, tool, part: ts.result, marker: PLANTED.cutMarker });
    const agents = P(W.sec.agents).text;
    const start = agents.indexOf(PLANTED.agentsRule);
    W.planted.push({ scenario: 'why', call: callN, tool, part: W.sec.agents, start, end: start + PLANTED.agentsRule.length, quote: PLANTED.agentsRule });
  });

  if (want.has('dropInstruction')) add('compact', 1, () => {
    W.t += rng.int(5000, 30000);
    W.compact(root); // the person typed /compact: masked and summarised now, the steer among what is folded
    W.turn(root, 'Go on with the fix.', [{ text: para(rng, 1) }]);
  });

  if (want.has('approvalWait')) add('approval', 2, () => {
    W.turn(root, 'Push the branch so CI runs it.', [
      { tools: [shell('git push origin fix/upload-resume', 'To origin\n * [new branch] fix/upload-resume -> fix/upload-resume', {
        ms: 1800,
        before: (s) => {
          const wait = 14 * 60 * 1000;
          W.t += wait;
          const a = W.step(root, 'approval', { tool: s.id, ms: wait, outcome: 'allow_once', by: 'ana', text: 'Run git push origin fix/upload-resume' });
          s.approval = a.seq;
          W.planted.push({ scenario: 'approvalWait', tool: s.id, step: a.seq, ms: wait });
        },
      })] },
      { text: 'Pushed: CI is running on fix/upload-resume.' },
    ]);
  });

  if (want.has('retryStorm')) add('retry', 4, () => {
    let failed = 0;
    const p = { scenario: 'retryStorm' };
    W.turn(root, 'CI passed. Run it once more here.', [
      {
        attempts: [
          { status: 429, ms: 300, retryAfter: 20000, heldMs: 20000, error: 'rate limit: retry after 20s' },
          { status: 429, ms: 280, retryAfter: 30000, heldMs: 30000, error: 'rate limit: retry after 30s' },
          { status: 429, ms: 310, retryAfter: 25000, heldMs: 25000, error: 'rate limit: retry after 25s' },
          { status: 200, ms: 2400 }],
        onCall: (c) => {
          for (const a of c.attempts.filter((x) => x.heldMs)) W.step(root, 'hold', { call: c.n, ms: a.heldMs, reason: a.error, at: a.at + a.ms });
          Object.assign(p, { call: c.n, attempts: c.attempts.length, heldMs: c.held });
        },
        tools: [shell('go test ./upload/ -count=50', () => testOutput(rng, false, 300))],
      },
      {
        attempts: [{ status: 400, ms: 500, error: 'reasoning replay refused: the item is not valid for this model' }],
        onError: (c) => { failed = c.n; W.step(root, 'retry', { call: c.n, reason: 'replay refused', ms: 0 }); },
      },
      { retryOf: () => failed, onCall: (c) => {
        W.step(root, 'switch', { call: c.n, reason: 'replay', from: 'reasoning sent back', to: 'reasoning left out' });
        Object.assign(p, { failed, resend: c.n });
      }, text: 'Fifty runs in a row pass here too.' },
    ]);
    W.planted.push(p);
  });

  if (want.has('subRuns')) add('sub', 7, () => {
    const p = { scenario: 'subRuns' };
    W.turn(root, 'Have a sub-agent find every caller of the retry path, and start a Codex session for the integration tests.', [
      { tools: [{ name: 'subagent_spawn', args: { task: 'Find every caller of retryWrite' }, ms: 400, before: (s) => {
        const r2 = { id: 'r2', parent: 'r1', depth: 1, class: 'research', title: 'Find every caller of retryWrite', origin: '', status: 'done',
          outcome: 'three callers, all in upload/', link: { mode: 'deliver', state: 'delivered', label: 'research' }, spawnedBy: s.id,
          model: W.MINI, tools: W.toolsV(root.tools.hashes.slice(1, 5)), epoch: W.epoch(), prev: null, turn: 0 };
        r2.sys = W.sysV([W.part('sys.base', TEXT.research, 'str', { kind: 'go', file: 'coord_research.go', line: 40, name: 'researchPrompt' }), W.sec.date]);
        W.runs.push(r2);
        W.step(root, 'spawn', { ref: 'run:r2', tool: s.id });
        s.spawned = 'run:r2';
        const first = W.calls.length + 1;
        W.turn(r2, 'Find every caller of retryWrite.', [
          { tools: [{ name: 'search', args: { pattern: 'retryWrite(' }, result: 'upload/resume.go:88\nupload/chunk.go:41\nupload/store.go:130' }] },
          { tools: [{ name: 'read_file', args: { path: 'upload/chunk.go' }, result: () => code(rng, W.sizes(600, 1600)) }] },
          { text: 'Three callers, all in upload/: resume.go:88, chunk.go:41, store.go:130. Only resume.go holds the queue lock across it.' },
        ]);
        Object.assign(p, { run: 'r2', calls: [first, W.calls.length], spawn: s.id });
      }, result: () => 'The sub-agent answered: three callers, all in upload/; only resume.go holds the queue lock across retryWrite.' }],
      after: () => { W.step(root, 'deliver', { ref: 'run:r2', msg: root.epoch.msgs.at(-1).id }); } },
      { tools: [{ name: 'agent_start', args: { provider: 'codex', task: 'Run the integration tests' }, ms: 95000, before: (s) => {
        const sess = { id: 'sess-7f3a91', provider: 'codex', parent: '', toolCallId: s.id, tile: 'apps/upload', llm: 'connector',
          title: 'Run the integration tests', status: 'done', history: 'h-7f3a91' };
        W.sessions.push(sess);
        W.step(root, 'spawn', { ref: `session:${sess.id}`, tool: s.id });
        s.spawned = `session:${sess.id}`;
        p.session = sess.id;
      }, result: 'Codex ran the integration tests: 41 passed, 0 failed.' }] },
      { text: para(rng, 1) },
    ]);
    W.planted.push(p);
  });

  if (want.has('cacheCollapse')) add('notes', 3, () => {
    const p = { scenario: 'cacheCollapse' };
    W.turn(root, 'Remember the command that reproduces it.', [
      { tools: [{ name: 'notes_set', args: { key: 'test-cmd', value: 'go test ./upload/ -run TestUploadResume -count=50' }, before: () => {
        const old = root.sec.notes;
        const h = W.part('sys.notes', '# Notes\n- test-cmd: go test ./upload/ -run TestUploadResume -count=50\n\n', 'str', { kind: 'memory', name: 'test-cmd' });
        P(h).versionOf = old;
        root.sec.notes = h;
        root.sys = W.sysV(W.order(root.sec));
        W.step(root, 'memory', { key: 'test-cmd', part: h });
        Object.assign(p, { part: h, prev: old });
      }, result: 'saved test-cmd' }], onCall: (c) => { p.cachedBefore = c.usage.cached; } },
      { text: 'Saved: the notes now hold the command that reproduces it.', onCall: (c) => { Object.assign(p, { call: c.n, cachedAfter: c.usage.cached }); } },
    ]);
    W.planted.push(p);
  });

  if (want.has('modelSwitch')) add('switch', 3, () => {
    root.model = W.MINI;
    W.turn(root, 'Use the smaller model from here on; tidy the commit messages.', [
      { tools: [shell('git log --oneline -3', 'a1b2c3d upload: hold the queue lock only around the write\n9f8e7d6 upload: test resume under load\n5a4b3c2 upload: retry busy writes')],
        onCall: (c) => W.planted.push({ scenario: 'modelSwitch', call: c.n, from: W.MAIN, to: W.MINI }) },
      { text: para(rng, 1) },
    ]);
  });

  const cap = want.has('stepCap') ? { name: 'cap', size: 6 } : null;
  // ordinary work between the scenarios, spread so the trajectory reaches o.calls
  const planned = episodes.reduce((s, e) => s + e.size, 0) + (cap ? cap.size : 0);
  const gaps = episodes.length + 1;
  const spare = Math.max(0, o.calls - planned);
  const filler = (until) => {
    while (W.calls.length < until) {
      const left = until - W.calls.length;
      const k = Math.min(left, rng.int(2, 7));
      W.turn(root, rng() < 0.5 ? sentence(rng) : para(rng, 2), W.work(k));
    }
  };
  episodes.forEach((e, i) => {
    e.fn();
    filler(Math.min(o.calls - (cap ? cap.size : 0), W.calls.length + Math.floor(spare / gaps)));
  });
  filler(o.calls - (cap ? cap.size : 0));
  if (cap) {
    W.turn(root, 'Run the load test until it passes fifty times in a row.', Array.from({ length: 8 }, () => ({
      tools: [shell('go test ./upload/ -count=50 -race', () => testOutput(rng, false, 200))] })), { cap: cap.size });
    const c = W.calls.at(-1);
    W.planted.push({ scenario: 'stepCap', call: c.n, step: W.steps.filter((s) => s.kind === 'cap').at(-1).seq });
  }
  if (want.has('cacheChurn')) plantChurn(W);
  if (want.has('cacheMiss')) plantMisses(W);
}

/**
 * A part that changes on every call (cacheChurn, D373; opt-in: EXTRA_SCENARIOS): a live coordination section in
 * the root's system prompt, after its rules, rewritten before each of four turn calls in a row late in the
 * trajectory and kept as it was last from then on — what a workspace agent's coordination block does (the
 * real-model run's s37). Planted after the story, on calls it already holds: their system prompt, tokens in,
 * cached tokens (the provider's prefix, model/order.js's order) and cost are made again; no step, no call, no
 * draw of the seed is added. Recorded: the calls whose coordination changed, the parts.
 */
function plantChurn(W) {
  const root = W.root;
  const turns = W.calls.filter((c) => c.run === root.id && c.purpose === 'turn');
  const from = Math.floor(W.calls.length * 0.8);
  const k0 = turns.findIndex((c, k) => c.n >= from && k + 4 < turns.length
    && [0, 1, 2, 3].every((d) => turns[k + d].n === c.n + d && !(turns[k + d].flags & (8 | 32)) && turns[k + d].status === 'ok' && turns[k + d].model === c.model)
    && !W.planted.some((p) => p.call >= c.n - 1 && p.call <= c.n + 4));
  if (k0 < 0) return;
  const p = { scenario: 'cacheChurn', calls: [], parts: [] };
  const withCoord = new Map(); // a system prompt version → the same with the coordination section after its rules
  let coord = null;
  for (let k = k0; k < turns.length; k++) {
    const c = turns[k];
    if (k - k0 < 4) {
      coord = W.part('sys.coord', `# Coordination\n- tiles open: ${2 + (k - k0)}\n- jobs running: ${k - k0}\n- updated before call ${c.n}\n\n`, 'str', { kind: 'live', name: 'coordination' });
      p.calls.push(c.n); p.parts.push(coord);
    }
    const key = `${coord}\u0000${c.ctx.sys.sections.join(',')}`;
    let sys = withCoord.get(key);
    if (!sys) {
      const secs = c.ctx.sys.sections.slice();
      const at = secs.indexOf(W.sec.rule);
      secs.splice(at >= 0 ? at + 1 : Math.min(4, secs.length), 0, coord);
      sys = W.sysV(secs);
      withCoord.set(key, sys);
    }
    const prev = turns[k - 1];
    c.ctx = { ...c.ctx, sys };
    c.m = W.measure(c.ctx);
    let cached = W.shared(prev.ctx, c.ctx);
    cached = cached >= 1024 ? Math.min(c.m.in, Math.floor(cached / 128) * 128) : 0;
    c.usage = { ...c.usage, in: c.m.in, cached };
    c.cost = W.costOf(c);
  }
  W.planted.push(p);
}

/**
 * Cache misses (D366): the prefix the call before sent was unchanged, but
 * the provider read much less of it. Planted after the story, on calls it
 * already holds (no step, no call, no draw of the seed is added): the first
 * turn call more than five minutes after the call before it (an approval's
 * wait) read nothing — the cache likely expired — and a turn call two
 * thirds of the way read only its first block. Each recorded with what
 * could have been cached (the prefix the two calls share) and its cause.
 */
function plantMisses(W) {
  const prev = new Map(), last = new Map();
  for (const c of W.calls) {
    if (c.purpose !== 'turn') continue;
    prev.set(c.n, last.get(c.run) || null);
    last.set(c.run, c);
  }
  const ok = (c) => c.purpose === 'turn' && prev.get(c.n) && !(c.flags & (8 | 32)) && c.status === 'ok' && prev.get(c.n).model === c.model;
  const gapOf = (c) => c.at - (prev.get(c.n).at + prev.get(c.n).ms);
  const plant = (c, cause, cached) => {
    const could = c.usage.cached;
    c.usage.cached = cached;
    c.cost = W.costOf(c);
    W.planted.push({ scenario: 'cacheMiss', cause, call: c.n, prev: prev.get(c.n).n, could, cached, gap: gapOf(c) });
  };
  const late = W.calls.find((c) => ok(c) && c.usage.cached >= 8192 && gapOf(c) > 5 * 60 * 1000);
  if (late) plant(late, 'gap', 0);
  const from = Math.floor(W.calls.length * 0.66);
  const mid = W.calls.slice(from).find((c) => ok(c) && c.usage.cached >= 8192 && gapOf(c) < 60 * 1000 && c !== late && !W.planted.some((p) => p.call === c.n || p.call === c.n + 1));
  if (mid) plant(mid, 'unknown', 1024);
}

function blobOf(b64) {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  return { sha256: sha256Hex(bytes), mime: 'image/png', size: bytes.length, gone: false };
}

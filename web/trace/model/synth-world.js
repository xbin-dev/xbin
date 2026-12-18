/**
 * trace/model/synth-world.js — the world a synthetic trajectory is read
 * from (model/synth.js serves it): runs, calls, content-addressed parts,
 * the timeline, and the ground truth of every scenario planted in it.
 * Pure and seeded: the same options make the same world, byte for byte.
 *
 * A call's context is {model, tools, sys, epoch, count, reminder}: a tool
 * list and a system prompt (each a version, replaced when it changes), the
 * first `count` messages of an epoch (an append-only message list; a
 * compaction starts a new one), and the reminder on the last message. So
 * calls share their prefixes the way requests do, nothing is copied per
 * call, and the recipe — the body's bytes, in order — is made on demand.
 */
import { sha256Hex, utf8Len } from './sha256.js';
import { PART_GROUP } from './shapes.js';
import { rngOf, PLANTED, TEXT, sentence, para, toolResult, toolDef, toolNames, files, jsonInside } from './synth-text.js';

const MAIN = 'gpt-5.1';
const MINI = 'gpt-5.1-mini';
const PRICE = { [MAIN]: [1.25, 0.125, 10], [MINI]: [0.25, 0.025, 2] }; // USD per 1M: in, cached in, out
const WINDOW = 400000;

const tok = (n) => Math.max(1, Math.ceil(n / 4));

/** Build the world: see synth() for the options. */
export function buildWorld(o) {
  const W = {
    o, rng: rngOf(o.seed), parts: new Map(), calls: [], steps: [], runs: [], sessions: [], planted: [], drops: [],
    t: o.t0, ids: { m: 0, call: 0, c: 0, st: 0, resp: 0, rs: 0 }, flavor: o.flavor,
  };
  const rng = W.rng;
  const sizes = (lo, hi) => Math.max(40, Math.round(rng.int(lo, hi) * o.scale));
  const id = (k, p) => `${p}${++W.ids[k]}`;
  const advance = (lo, hi) => { W.t += rng.int(lo, hi); return W.t; };

  // ---- parts ---------------------------------------------------------------------------
  /** A part from its text (enc str: JSON-escaped as sent; json: the JSON as sent; b64: base64 as sent). */
  function part(kind, text, enc = 'str', source = { kind: 'unknown' }, extra = {}) {
    const bytes = enc === 'str' ? jsonInside(text) : text;
    const h = sha256Hex(bytes);
    if (!W.parts.has(h)) {
      const units = enc === 'b64' ? 0 : text.length;
      W.parts.set(h, { h, kind, enc, bytes, blen: utf8Len(bytes), text: enc === 'b64' ? '' : text, units,
        tokens: enc === 'b64' ? 765 : tok(enc === 'json' ? utf8Len(bytes) : units), source, versionOf: null, blob: null, ...extra });
    }
    return h;
  }
  W.part = part;
  const P = (h) => W.parts.get(h);

  // ---- messages, versions, epochs ------------------------------------------------------
  const conn = o.flavor === 'connector';
  /** A message: its recipe entries (a lit is a string, a part {h}), the closing literal apart (the reminder goes before it). */
  function message(run, role, f) {
    const m = { id: f.id || id('m', 'm'), role, run: run.id, head: [], close: '', toolCallId: f.toolCallId || '' };
    if (conn) { // the connector splits a message as one element, whole
      const obj = role === 'tool' ? { role, tool_call_id: f.toolCallId, content: P(f.part).text }
        : role === 'assistant' ? { role, content: f.part ? P(f.part).text : null, ...(f.calls ? { tool_calls: JSON.parse(P(f.calls).bytes) } : {}) }
          : { role, content: P(f.part).text };
      const kind = role === 'tool' ? (P(f.part).kind === 'msg.stub' ? 'msg.stub' : 'msg.tool') : `msg.${role}`;
      m.head = [',', { h: part(kind, JSON.stringify(obj), 'json', { kind: 'msg', id: m.id, name: role }) }];
      m.textPart = f.part;
    } else if (role === 'tool') {
      m.head = [`,{"role":"tool","tool_call_id":"${f.toolCallId}","content":"`, { h: f.part }];
      m.close = '"}';
    } else if (role === 'assistant') {
      m.head = [',{"role":"assistant"'];
      if (f.reasoning) m.head.push(',"reasoning":"', { h: f.reasoning }, '"');
      if (f.part) m.head.push(',"content":"', { h: f.part }, '"'); else m.head.push(',"content":null');
      if (f.calls) m.head.push(',"tool_calls":', { h: f.calls });
      m.close = '}';
    } else {
      m.head = [`,{"role":"${role}","content":"`, { h: f.part }];
      if (f.image) m.head.push('","image":"', { h: f.image });
      m.close = '"}';
    }
    m.textPart = f.part || null;
    sum(m);
    return m;
  }
  /** A message's totals: bytes, literal bytes, part tokens, part entries, tokens per group. */
  function sum(m) {
    m.blen = 0; m.lit = 0; m.tok = 0; m.np = 0; m.g = {};
    for (const e of [...m.head, m.close]) {
      if (typeof e === 'string') { const n = utf8Len(e); m.blen += n; m.lit += n; continue; }
      const p = P(e.h);
      m.blen += p.blen; m.tok += p.tokens; m.np++;
      const g = PART_GROUP[p.kind];
      m.g[g] = (m.g[g] || 0) + p.tokens;
    }
  }
  /** A tool list version. */
  function toolsV(hashes) {
    const v = { hashes, entries: [] };
    hashes.forEach((h, i) => { if (i) v.entries.push(','); v.entries.push({ h }); });
    v.set = new Set(hashes);
    const m = { head: v.entries, close: '' };
    sum(m);
    return Object.assign(v, { blen: m.blen, lit: m.lit, tok: m.tok, np: m.np, g: m.g });
  }
  /** A system prompt version: its sections, as one message (the first; no leading comma). */
  function sysV(sections) {
    const v = { sections };
    if (conn) {
      const text = sections.map((h) => P(h).text).join('');
      v.msg = { head: [{ h: part('harness.system', JSON.stringify({ role: 'system', content: text }), 'json', { kind: 'harness', name: 'codex' }) }], close: '' };
    } else {
      v.msg = { head: ['{"role":"system","content":"', ...sections.map((h) => ({ h }))], close: '"}' };
    }
    sum(v.msg);
    v.set = new Set(v.msg.head.filter((e) => typeof e !== 'string').map((e) => e.h));
    return v;
  }
  /** An epoch: an append-only message list with prefix sums. */
  function epoch(msgs = []) {
    const e = { msgs: [], first: new Map(), sums: [{ blen: 0, lit: 0, tok: 0, np: 0, g: {} }], calls: [] };
    for (const m of msgs) push(e, m);
    return e;
  }
  function push(e, m) {
    const i = e.msgs.length;
    e.msgs.push(m);
    for (const x of m.head) if (typeof x !== 'string' && !e.first.has(x.h)) e.first.set(x.h, i);
    const s = e.sums[i];
    const g = { ...s.g };
    for (const [k, v] of Object.entries(m.g)) g[k] = (g[k] || 0) + v;
    e.sums.push({ blen: s.blen + m.blen, lit: s.lit + m.lit, tok: s.tok + m.tok, np: s.np + m.np, g });
  }
  W.push = push;

  /** The envelope before the tools, and between the tools and the messages. */
  const envHead = (model) => conn
    ? `{"model":${JSON.stringify(model)},"stream":true,"tools":[`
    : `{"model":${JSON.stringify(model)},"stream":true,"stream_options":{"include_usage":true},"tools":[`;
  const envMid = '],"messages":[';
  const envTail = ']}';
  W.env = { envHead, envMid, envTail };

  /** A context's totals, without making its recipe. */
  function measure(ctx) {
    const s = ctx.epoch.sums[ctx.count];
    let lit = utf8Len(envHead(ctx.model)) + utf8Len(envMid) + utf8Len(envTail) + ctx.tools.lit + ctx.sys.msg.lit + s.lit;
    let tk = ctx.tools.tok + ctx.sys.msg.tok + s.tok;
    let np = ctx.tools.np + ctx.sys.msg.np + s.np;
    let blen = lit + (ctx.tools.blen - ctx.tools.lit) + (ctx.sys.msg.blen - ctx.sys.msg.lit) + (s.blen - s.lit);
    const g = { ...ctx.tools.g };
    for (const src of [ctx.sys.msg.g, s.g]) for (const [k, v] of Object.entries(src)) g[k] = (g[k] || 0) + v;
    if (ctx.reminder) {
      const p = P(ctx.reminder);
      tk += p.tokens; np++; blen += p.blen;
      g[PART_GROUP[p.kind]] = (g[PART_GROUP[p.kind]] || 0) + p.tokens;
    }
    const litTokens = Math.ceil(lit / 4);
    return { in: tk + litTokens, litTokens, blen, np, g };
  }
  W.measure = measure;
  W.shared = (a, b) => shared(a, b);

  /**
   * Tokens of the longest prefix two contexts share — what a provider's prompt cache would hold. In the order a
   * provider reads the request (model/order.js), not the body's: the system prompt, then the tools, then the
   * conversation (this body sends the tools first; revision 4's first cut walked the body's order).
   */
  function shared(a, b) {
    if (!a || a.model !== b.model) return 0;
    let t = tok(utf8Len(envHead(b.model)));
    const walk = (xs, ys, cost) => {
      let i = 0;
      for (; i < Math.min(xs.length, ys.length) && xs[i] === ys[i]; i++) t += cost(xs[i]);
      return i === xs.length && i === ys.length;
    };
    if (!walk(a.sys.sections, b.sys.sections, (h) => P(h).tokens)) return t;
    if (!walk(a.tools.hashes, b.tools.hashes, (h) => P(h).tokens)) return t;
    const n = Math.min(a.count, b.count);
    let i = 0;
    for (; i < n && a.epoch.msgs[i] === b.epoch.msgs[i]; i++) t += a.epoch.msgs[i].tok + (i < a.count - 1 ? tok(a.epoch.msgs[i].lit) : 0);
    return t; // the last message of `a` carried its reminder after its text: its text is shared, the JSON closing it is not
  }

  // ---- the agent and its runs ----------------------------------------------------------
  const go = (name, line) => ({ kind: 'go', file: 'tile_prompt.go', line, name });
  const sec = {
    base: part('sys.base', TEXT.base, 'str', go('tileBasePrompt', 85)),
    cls: part('sys.class', TEXT.classLine, 'str', { kind: 'class', id: 'coding' }),
    task: part('sys.task', `# Task\n${TEXT.task}\n\n`, 'str', { kind: 'ask', id: 'ask1' }),
    rule: part('sys.rule', TEXT.rule, 'str', { kind: 'go', file: 'asks.go', line: 300, name: 'reminderRule' }),
    date: part('sys.date', `Today's date (UTC): ${new Date(o.t0).toISOString().slice(0, 10)}\n\n`, 'str', { kind: 'go', file: 'context.go', line: 39, name: 'dateLine' }),
    sandbox: part('sys.sandbox', TEXT.sandbox, 'str', { kind: 'live', name: 'sandbox' }),
    agents: part('instr.file', TEXT.agentsMd, 'str', { kind: 'file', file: 'apps/upload/AGENTS.md', sha256: sha256Hex(TEXT.agentsMd) }),
    mcp: part('mcp.instr', TEXT.mcp, 'str', { kind: 'mcp', name: 'docs' }),
    notes: part('sys.notes', '# Notes\n- test-cmd: go test ./upload/\n\n', 'str', { kind: 'memory', name: 'test-cmd' }),
    skills: part('sys.skills', TEXT.skills, 'str', { kind: 'skill', name: 'go-test' }),
  };
  W.sec = sec;
  const tools = toolsV(toolNames().map((n) => part(conn ? 'harness.tools' : 'tool.def', toolDef(n), 'json',
    n === 'notes_set' || n === 'message_get' ? { kind: 'tool', name: n, origin: 'builtin', file: 'tools.go', line: 95 }
      : n === 'web_fetch' ? { kind: 'tool', name: n, origin: 'mcp', id: 'docs' } : { kind: 'tool', name: n, origin: 'builtin' })));
  const order = (s) => [s.base, s.cls, s.task, s.rule, s.date, s.sandbox, s.agents, s.mcp, s.notes, s.skills, ...(s.summary ? [s.summary] : [])];
  const root = {
    id: 'r1', parent: '', depth: 0, class: 'coding', title: 'Fix the flaky upload test', origin: '', status: 'done',
    outcome: 'TestUploadResume holds under -count=50; the fix is on branch fix/upload-resume', link: null, spawnedBy: '',
    model: MAIN, tools, sec: { ...sec }, epoch: epoch(), prev: null, turn: 0,
  };
  root.sys = sysV(order(root.sec));
  W.runs.push(root);
  W.root = root;

  // ---- the timeline ----------------------------------------------------------------------
  function step(run, kind, f = {}) {
    const s = { seq: W.steps.length + 1, at: W.t, run: run.id, kind, truth: 'exact', ...f };
    W.steps.push(s);
    return s;
  }
  W.step = step;

  function userMsg(run, text, opt = {}) {
    if (W.steps.length) W.t += opt.steer ? rng.int(2000, 20000) : rng.int(20000, 240000); // the person reading, then writing
    const h = part('msg.user', text, 'str', { kind: 'msg', id: `m${W.ids.m + 1}`, name: 'user' });
    const m = message(run, 'user', { part: h, image: opt.image });
    push(run.epoch, m);
    if (opt.steer) step(run, 'steer', { msg: m.id, part: h, by: 'ana' });
    else step(run, 'msg', { role: 'user', msg: m.id, part: h, by: 'ana' });
    return m;
  }

  // ---- calls -----------------------------------------------------------------------------
  /**
   * One model call on a run's context as it stands: its measures, usage,
   * cost and timing. `ctx` overrides pieces (the summariser's own).
   */
  function call(run, purpose, f = {}) {
    if (purpose === 'turn' && run === root) maybeCompact(run);
    const ctx = f.ctx || { model: run.model, tools: run.tools, sys: run.sys, epoch: run.epoch, count: run.epoch.msgs.length,
      reminder: purpose === 'turn' && !conn ? reminder(run) : null };
    const m = measure(ctx);
    const prev = purpose === 'turn' ? run.prev : null;
    let cached = shared(prev, ctx);
    cached = cached >= 1024 ? Math.min(m.in, Math.floor(cached / 128) * 128) : 0;
    if (purpose === 'turn') run.prev = ctx;
    const outTok = f.out ?? rng.int(40, 900);
    const reasoning = f.reasoning ?? (rng() < 0.4 ? rng.int(30, 600) : 0);
    const at = advance(200, 2500);
    const ttftMs = rng.int(250, 1800);
    const ms = ttftMs + rng.int(400, 7000);
    const n = W.calls.length + 1;
    const flags = (run.flagNext || 0) | (f.flags || 0);
    run.flagNext = 0;
    const c = {
      n, run: run.id, purpose, at, ms, ttftMs, model: ctx.model, served: '', via: 'connector', wire: 'chat', effort: purpose === 'turn' ? 'medium' : '',
      params: { stream: true, max_output_tokens: 32000 }, usage: { in: m.in, out: outTok + reasoning, cached, reasoning },
      cost: 0, status: 'ok', error: '', attempts: [{ at, status: 200, ms, ttftMs, retryAfter: null, heldMs: 0, error: '' }],
      held: 0, retryOf: 0, step: `j${++W.ids.st}`, ctx, m, flags,
      response: { msg: '', finish: 'stop', responseId: `resp_${(++W.ids.resp).toString(16).padStart(8, '0')}`, part: null, reasoning: null, toolCalls: [] },
    };
    if (f.attempts) applyAttempts(c, f.attempts);
    c.cost = costOf(c);
    W.calls.push(c);
    ctx.epoch.calls.push(c);
    W.t = c.at + c.ms;
    if (run.lastModel && run.lastModel !== c.model && purpose === 'turn') {
      c.flags |= 32;
      step(run, 'switch', { call: n, reason: 'model', from: run.lastModel, to: c.model });
    }
    if (purpose === 'turn') run.lastModel = c.model;
    return c;
  }
  function costOf(c) {
    const [pi, pc, po] = PRICE[c.model];
    return Math.round(((c.usage.in - (c.usage.cached || 0)) * pi + (c.usage.cached || 0) * pc + c.usage.out * po)) / 1e6;
  }
  function applyAttempts(c, list) {
    let at = c.at;
    c.attempts = list.map((a) => {
      const x = { at, status: a.status, ms: a.ms, ttftMs: a.status === 200 ? c.ttftMs : null, retryAfter: a.retryAfter ?? null, heldMs: a.heldMs || 0, error: a.error || '' };
      at += a.ms + (a.heldMs || 0);
      return x;
    });
    c.held = c.attempts.reduce((s, a) => s + a.heldMs, 0);
    c.ms = at - c.at;
    c.flags |= (c.held ? 2 : 0) | (c.attempts.length > 1 ? 4 : 0);
    const last = c.attempts.at(-1);
    if (last.status !== 200) { c.status = 'error'; c.error = last.error; c.response.finish = ''; c.ttftMs = null; c.usage = { in: c.usage.in, out: 0, cached: c.usage.cached, reasoning: 0 }; }
  }
  function reminder(run) {
    return part('msg.reminder', `\n\n[reminder] The task: ${TEXT.task.slice(0, 72)}… Open asks: ${run.turn}.`, 'str',
      { kind: 'go', file: 'asks.go', line: 321, name: 'reminderText' });
  }

  /** The answer of a call: its text, its tool calls (each run and answered), appended to the run's transcript. */
  function answer(run, c, f) {
    const text = f.text ? part('msg.assistant', f.text, 'str', { kind: 'msg', id: `m${W.ids.m + 1}`, name: 'assistant' }) : null;
    const rs = c.usage.reasoning ? part('reasoning.opaque', `rs_${sha256Hex(`${o.seed}:${c.n}`).slice(0, 48)}`, 'str', { kind: 'msg', id: `m${W.ids.m + 1}` }) : null;
    const calls = (f.tools || []).map((t) => ({ ...t, id: `call_${++W.ids.call}` }));
    const callsH = calls.length ? part('msg.calls', JSON.stringify(calls.map((t) => ({ id: t.id, type: 'function',
      function: { name: t.name, arguments: JSON.stringify(t.args) } }))), 'json', { kind: 'msg', id: `m${W.ids.m + 1}` }) : null;
    const m = message(run, 'assistant', { part: text, calls: callsH, reasoning: conn ? null : rs });
    push(run.epoch, m);
    c.response.msg = m.id;
    c.response.part = text;
    c.response.reasoning = rs;
    c.response.toolCalls = calls.map((t) => t.id);
    c.response.finish = calls.length ? 'tool_calls' : 'stop';
    if (text) step(run, 'msg', { role: 'assistant', msg: m.id, part: text });
    for (const t of calls) runTool(run, c, t);
    return calls;
  }
  function runTool(run, c, t) {
    const args = JSON.stringify(t.args);
    const s = step(run, 'tool', { id: t.id, call: c.n, name: t.name, argsHash: sha256Hex(args), argsPreview: args.slice(0, 240),
      result: null, status: 'completed', ms: 0, job: t.name === 'shell' ? `job${W.ids.call}` : '', approval: 0, cut: !!t.cut, spawned: null });
    if (t.before) t.before(s);
    W.t += t.ms ?? rng.int(150, 9000);
    s.ms = W.t - s.at;
    const resultText = typeof t.result === 'function' ? t.result() : t.result;
    s.result = part('msg.tool', resultText, 'str', { kind: 'msg', id: `m${W.ids.m + 1}`, name: 'tool' });
    if (t.status) s.status = t.status;
    const m = message(run, 'tool', { toolCallId: t.id, part: s.result });
    push(run.epoch, m);
    s.$msg = m;
    return s;
  }

  // ---- compaction ------------------------------------------------------------------------
  /** Compact when the context passes the budget — or now, as the person asked (`/compact`: always summarises). */
  function maybeCompact(run, asked = false) {
    const ctx = { model: run.model, tools: run.tools, sys: run.sys, epoch: run.epoch, count: run.epoch.msgs.length, reminder: null };
    const before = measure(ctx).in;
    if (before <= o.budget && !asked) return;
    W.t += rng.int(300, 1500);
    const msgs = run.epoch.msgs;
    const toolIdx = msgs.map((m, i) => (m.role === 'tool' && P(m.textPart).kind === 'msg.tool' ? i : -1)).filter((i) => i >= 0);
    const masking = new Set(toolIdx.slice(0, Math.max(0, toolIdx.length - 4)));
    const masked = [], stubs = [];
    let saved = 0;
    let next = msgs.map((m, i) => {
      if (!masking.has(i)) return m;
      const old = P(m.textPart);
      const text = `[masked: ${old.tokens} tokens of tool output; message_get ${m.id} reads it again]`;
      const h = part('msg.stub', text, 'str', { kind: 'msg', id: m.id, name: 'tool' });
      const s = message(run, 'tool', { id: m.id, toolCallId: m.toolCallId, part: h });
      masked.push(m.id); stubs.push(h); saved += m.tok - s.tok;
      return s;
    });
    run.epoch = epoch(next);
    const cmp = { id: id('c', 'c'), step: `j${++W.ids.st}`, reason: asked ? 'asked' : 'budget', budget: o.budget,
      budgetFrom: `the agent's configured token budget (${o.budget})`, window: WINDOW, windowFrom: 'listed', promptTokens: before,
      overheadTokens: run.tools.tok + run.sys.msg.tok, tight: false, savedTokens: saved || null, summaryTokens: null,
      masked, folded: [], stubs, summary: null, summaryCall: 0, before: W.calls.length, after: 0 };
    const afterMask = measure({ ...ctx, epoch: run.epoch, count: run.epoch.msgs.length }).in;
    if (asked || afterMask > o.budget * 0.75) fold(run, cmp);
    run.flagNext = (run.flagNext || 0) | 8;
    run.pendingCmp = step(run, 'compaction', cmp);
  }
  W.compact = (run) => maybeCompact(run, true);
  function fold(run, cmp) {
    const msgs = run.epoch.msgs;
    let cut = Math.max(1, msgs.length - 6);
    while (cut > 1 && msgs[cut].role === 'tool') cut--;
    const folded = msgs.slice(0, cut);
    const turns = new Set(folded.filter((m) => m.role === 'user').map((m) => m.id)).size;
    const sumText = `The person asked to fix the flaky TestUploadResume (it times out on the CI box) and to make the fix hold ` +
      `under go test -count=50. Over ${turns} requests and ${folded.length} messages the agent read upload/resume.go and ` +
      `upload/store.go, ran the upload tests, and found the second chunk waits on the disk queue while a retry holds its lock. ` +
      `Open: the retry path in upload/retry.go. ${sentence(rng, 8)}`;
    // the summariser's own call: its prompt, the folded messages, the memory tier's model, no tools
    const sumRun = { id: run.id, model: MINI, tools: toolsV([]), sys: sysV([part('sys.base', TEXT.summariser, 'str', { kind: 'go', file: 'compact.go', line: 743, name: 'summarisePrompt' })]) };
    const e = epoch([...folded, message(run, 'user', { part: part('msg.user', 'Summarise the conversation above.', 'str', { kind: 'go', file: 'compact.go', line: 750, name: 'summariseAsk' }) })]);
    const c = call(sumRun, 'compact', { ctx: { model: MINI, tools: sumRun.tools, sys: sumRun.sys, epoch: e, count: e.msgs.length, reminder: null }, out: tok(sumText.length), reasoning: 0 });
    c.response.part = part('msg.assistant', sumText, 'str', { kind: 'msg', id: `${cmp.id}.summary` });
    const sumH = part('sys.summary', `# Summary\n${sumText}\n\n`, 'str', { kind: 'summary', id: cmp.id });
    const old = run.sec.summary;
    run.sec.summary = sumH;
    if (old) P(sumH).versionOf = old;
    run.sys = sysV(order(run.sec));
    run.epoch = epoch(msgs.slice(cut));
    Object.assign(cmp, { folded: folded.map((m) => m.id), summary: sumH, summaryCall: c.n, summaryTokens: P(sumH).tokens });
    const steer = folded.find((m) => m.role === 'user' && P(m.textPart).text.includes(PLANTED.instruction));
    if (steer && !W.planted.some((p) => p.scenario === 'dropInstruction')) {
      W.planted.push({ scenario: 'dropInstruction', compaction: cmp.id, msg: steer.id, part: steer.textPart, sentence: PLANTED.instruction, summary: sumH });
    }
  }

  // ---- turns -----------------------------------------------------------------------------
  const pickTool = () => {
    const name = rng.pick(['read_file', 'read_file', 'search', 'shell', 'shell', 'write_file', 'list_dir']);
    const f = rng.pick(files());
    const args = name === 'shell' ? { cmd: rng.pick(['go test ./upload/', 'go vet ./...', 'git diff --stat', 'go build ./...']) }
      : name === 'search' ? { pattern: rng.pick(['deadline', 'retry', 'chunk offset', 'busy']) } : { path: f };
    return { name, args, result: () => toolResult(rng, name, sizes(200, 3000)) };
  };
  /** A turn: the person's message, then calls until the agent's last word (or a cap). */
  function turn(run, userText, scripts, opt = {}) {
    run.turn++;
    if (userText) userMsg(run, userText, opt);
    let k = 0;
    for (const s of scripts) {
      if (s.before) s.before();
      const c = call(run, 'turn', { attempts: s.attempts });
      if (s.retryOf) { c.retryOf = s.retryOf(); c.flags |= 1; }
      if (run.pendingCmp) { run.pendingCmp.after = c.n; run.pendingCmp = null; }
      if (s.onCall) s.onCall(c);
      if (c.status === 'error') { if (s.onError) s.onError(c); continue; }
      const calls = answer(run, c, s);
      if (s.after) s.after(calls);
      k++;
      if (opt.cap && k >= opt.cap) {
        step(run, 'cap', { call: c.n, reason: `turn requests (${opt.cap})` });
        step(run, 'turnEnd', { stopReason: 'max_turn_requests' });
        return;
      }
    }
    step(run, 'turnEnd', { stopReason: 'end_turn' });
  }
  const work = (n) => Array.from({ length: n }, (_, i) => (i === n - 1 ? { text: para(rng, rng.int(1, 3)) }
    : { text: rng() < 0.4 ? sentence(rng) : '', tools: [pickTool()] }));
  W.turn = turn; W.work = work; W.call = call; W.answer = answer; W.userMsg = userMsg; W.message = message;
  W.costOf = costOf;
  W.epoch = epoch; W.sysV = sysV; W.toolsV = toolsV; W.order = order; W.MAIN = MAIN; W.MINI = MINI; W.sizes = sizes;
  return W;
}
